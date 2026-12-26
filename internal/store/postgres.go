package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/LC-crypto-max/agora/internal/crypto"
	"github.com/LC-crypto-max/agora/internal/model"
	"github.com/LC-crypto-max/agora/internal/ranking"
)

type PostgresStore struct {
	pool          *pgxpool.Pool
	cipher        *crypto.Box
	pgTrgmEnabled atomic.Bool
}

func NewPostgresStore(ctx context.Context, dsn string) (*PostgresStore, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse postgres dsn: %w", err)
	}
	cfg.MaxConns = 15
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	return &PostgresStore{pool: pool, cipher: &crypto.Box{}}, nil
}

func (s *PostgresStore) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

func (s *PostgresStore) Close() {
	s.pool.Close()
}

func (s *PostgresStore) CreateUser(ctx context.Context, user *model.User) error {
	username := strings.TrimSpace(user.Username)
	plainEmail := strings.ToLower(strings.TrimSpace(user.Email))
	plainBio := strings.TrimSpace(user.Bio)

	encEmail, err := s.enc(plainEmail)
	if err != nil {
		return err
	}
	encBio, err := s.enc(plainBio)
	if err != nil {
		return err
	}
	emailHash := s.emailBlindIndex(plainEmail)

	err = s.pool.QueryRow(ctx, `
		INSERT INTO users (username, email, email_hash, display_name, bio, role, password_hash)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, xp, checkin_streak, trust_level, created_at, updated_at
	`, username,
		encEmail,
		emailHash,
		strings.TrimSpace(user.DisplayName),
		encBio,
		defaultRole(user.Role),
		user.PasswordHash,
	).Scan(&user.ID, &user.XP, &user.CheckInStreak, &user.TrustLevel, &user.CreatedAt, &user.UpdatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return ErrConflict
		}
		return err
	}
	user.Username = username
	user.Email = plainEmail
	user.Bio = plainBio
	return nil
}

func (s *PostgresStore) GetUserByID(ctx context.Context, id int64) (*model.User, error) {
	return s.scanUser(s.pool.QueryRow(ctx, `
		SELECT u.id, u.username, u.email, u.email_verified, u.email_verified_at, u.display_name, u.bio, u.role, u.is_banned, u.banned_reason, u.banned_at,
		       u.password_hash, u.xp, u.checkin_streak, u.last_checkin_date, u.trust_level, u.created_at, u.updated_at,
		       (SELECT COUNT(*) FROM posts p WHERE p.author_id = u.id),
		       (SELECT COUNT(*) FROM comments c WHERE c.author_id = u.id AND NOT c.is_deleted)
		FROM users u
		WHERE u.id = $1
	`, id))
}

func (s *PostgresStore) GetUserByUsername(ctx context.Context, username string) (*model.User, error) {
	return s.scanUser(s.pool.QueryRow(ctx, `
		SELECT u.id, u.username, u.email, u.email_verified, u.email_verified_at, u.display_name, u.bio, u.role, u.is_banned, u.banned_reason, u.banned_at,
		       u.password_hash, u.xp, u.checkin_streak, u.last_checkin_date, u.trust_level, u.created_at, u.updated_at,
		       (SELECT COUNT(*) FROM posts p WHERE p.author_id = u.id),
		       (SELECT COUNT(*) FROM comments c WHERE c.author_id = u.id AND NOT c.is_deleted)
		FROM users u
		WHERE LOWER(u.username) = LOWER($1)
	`, strings.TrimSpace(username)))
}

func (s *PostgresStore) GetUserByLogin(ctx context.Context, login string) (*model.User, error) {
	trimmed := strings.TrimSpace(login)
	emailHash := s.emailBlindIndex(trimmed)
	return s.scanUser(s.pool.QueryRow(ctx, `
		SELECT u.id, u.username, u.email, u.email_verified, u.email_verified_at, u.display_name, u.bio, u.role, u.is_banned, u.banned_reason, u.banned_at,
		       u.password_hash, u.xp, u.checkin_streak, u.last_checkin_date, u.trust_level, u.created_at, u.updated_at,
		       0, 0
		FROM users u
		WHERE LOWER(u.username) = LOWER($1)
		   OR ($2 <> '' AND u.email_hash = $2)
		   OR LOWER(u.email) = LOWER($1)
		LIMIT 1
	`, trimmed, emailHash))
}

func (s *PostgresStore) scanUser(row pgx.Row) (*model.User, error) {
	var u model.User
	err := row.Scan(
		&u.ID, &u.Username, &u.Email, &u.EmailVerified, &u.EmailVerifiedAt, &u.DisplayName, &u.Bio, &u.Role,
		&u.IsBanned, &u.BannedReason, &u.BannedAt,
		&u.PasswordHash, &u.XP, &u.CheckInStreak, &u.LastCheckInDate, &u.TrustLevel,
		&u.CreatedAt, &u.UpdatedAt, &u.PostCount, &u.CommentCount,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if u.Email, err = s.dec(u.Email); err != nil {
		return nil, err
	}
	if u.Bio, err = s.dec(u.Bio); err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *PostgresStore) UpdateUserProfile(ctx context.Context, userID int64, displayName, bio string) error {
	encBio, err := s.enc(strings.TrimSpace(bio))
	if err != nil {
		return err
	}
	ct, err := s.pool.Exec(ctx, `
		UPDATE users
		SET display_name = $2, bio = $3, updated_at = NOW()
		WHERE id = $1
	`, userID, strings.TrimSpace(displayName), encBio)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) UpdateUserPassword(ctx context.Context, userID int64, passwordHash string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	ct, err := tx.Exec(ctx, `
		UPDATE users
		SET password_hash = $2, updated_at = NOW()
		WHERE id = $1
	`, userID, passwordHash)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1`, userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) UpdateUserRole(ctx context.Context, userID int64, role string) error {
	ct, err := s.pool.Exec(ctx, `
		UPDATE users
		SET role = $2, updated_at = NOW()
		WHERE id = $1
	`, userID, defaultRole(role))
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) SetUserBanned(ctx context.Context, userID int64, banned bool, reason string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var ct pgconn.CommandTag
	if banned {
		ct, err = tx.Exec(ctx, `
			UPDATE users
			SET is_banned = TRUE, banned_reason = $2, banned_at = NOW(), updated_at = NOW()
			WHERE id = $1
		`, userID, strings.TrimSpace(reason))
	} else {
		ct, err = tx.Exec(ctx, `
			UPDATE users
			SET is_banned = FALSE, banned_reason = '', banned_at = NULL, updated_at = NOW()
			WHERE id = $1
		`, userID)
	}
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	if banned {
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) ListUsers(ctx context.Context, limit int) ([]model.User, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, u.username, u.email, u.display_name, u.bio, u.role, u.is_banned, u.banned_reason, u.banned_at,
		       u.xp, u.checkin_streak, u.last_checkin_date, u.trust_level, u.created_at, u.updated_at,
		       (SELECT COUNT(*) FROM posts p WHERE p.author_id = u.id),
		       (SELECT COUNT(*) FROM comments c WHERE c.author_id = u.id AND NOT c.is_deleted)
		FROM users u
		ORDER BY u.created_at ASC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []model.User
	for rows.Next() {
		var u model.User
		if err := rows.Scan(
			&u.ID, &u.Username, &u.Email, &u.DisplayName, &u.Bio, &u.Role,
			&u.IsBanned, &u.BannedReason, &u.BannedAt,
			&u.XP, &u.CheckInStreak, &u.LastCheckInDate, &u.TrustLevel,
			&u.CreatedAt, &u.UpdatedAt, &u.PostCount, &u.CommentCount,
		); err != nil {
			return nil, err
		}
		if u.Email, err = s.dec(u.Email); err != nil {
			return nil, err
		}
		if u.Bio, err = s.dec(u.Bio); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

func (s *PostgresStore) CreateSession(ctx context.Context, session *model.Session) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO sessions (token_hash, user_id, user_agent, ip_address, expires_at)
		VALUES ($1, $2, $3, $4, $5)
	`, session.TokenHash, session.UserID, session.UserAgent, session.IPAddress, session.ExpiresAt)
	return err
}

func (s *PostgresStore) GetUserBySessionHash(ctx context.Context, tokenHash string) (*model.User, error) {
	return s.scanUser(s.pool.QueryRow(ctx, `
		SELECT u.id, u.username, u.email, u.email_verified, u.email_verified_at, u.display_name, u.bio, u.role, u.is_banned, u.banned_reason, u.banned_at,
		       u.password_hash, u.xp, u.checkin_streak, u.last_checkin_date, u.trust_level, u.created_at, u.updated_at,
		       0, 0
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.expires_at > NOW() AND NOT u.is_banned
	`, tokenHash))
}

func (s *PostgresStore) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, tokenHash)
	return err
}

func (s *PostgresStore) DeleteUserSessions(ctx context.Context, userID int64) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID)
	return err
}

func (s *PostgresStore) PurgeExpiredSessions(ctx context.Context) (int64, error) {
	ct, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= NOW()`)
	if err != nil {
		return 0, err
	}
	return ct.RowsAffected(), nil
}

func (s *PostgresStore) ListCategories(ctx context.Context) ([]model.Category, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.slug, c.name, c.description, c.sort_order,
		       COUNT(p.id) AS post_count
		FROM categories c
		LEFT JOIN posts p ON p.category_id = c.id
		GROUP BY c.id
		ORDER BY c.sort_order ASC, c.id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var cats []model.Category
	for rows.Next() {
		var c model.Category
		if err := rows.Scan(&c.ID, &c.Slug, &c.Name, &c.Description, &c.SortOrder, &c.PostCount); err != nil {
			return nil, err
		}
		cats = append(cats, c)
	}
	return cats, rows.Err()
}

func (s *PostgresStore) GetCategoryBySlug(ctx context.Context, slug string) (*model.Category, error) {
	var c model.Category
	err := s.pool.QueryRow(ctx, `
		SELECT id, slug, name, description, sort_order
		FROM categories
		WHERE slug = $1
	`, strings.TrimSpace(slug)).Scan(&c.ID, &c.Slug, &c.Name, &c.Description, &c.SortOrder)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &c, nil
}

func (s *PostgresStore) ListPosts(ctx context.Context, filter model.PostFilter) ([]model.Post, int, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}

	where := []string{"1=1"}
	var args []any
	if filter.CategorySlug != "" {
		args = append(args, filter.CategorySlug)
		where = append(where, fmt.Sprintf("c.slug = $%d", len(args)))
	}
	if filter.PostType != "" {
		args = append(args, defaultPostType(filter.PostType))
		where = append(where, fmt.Sprintf("p.post_type = $%d", len(args)))
	}
	if filter.SeriesName != "" {
		args = append(args, strings.TrimSpace(filter.SeriesName))
		where = append(where, fmt.Sprintf("p.series_name = $%d", len(args)))
	}
	if filter.Tag != "" {
		args = append(args, strings.ToLower(strings.TrimSpace(filter.Tag)))
		where = append(where, fmt.Sprintf("p.tags @> ARRAY[$%d]::text[]", len(args)))
	}
	if filter.Unanswered {
		where = append(where, "NOT EXISTS (SELECT 1 FROM comments cm WHERE cm.post_id = p.id AND NOT cm.is_deleted)")
	}
	if filter.Featured {
		where = append(where, "p.is_featured = TRUE")
	}
	if filter.FollowingOnly {
		args = append(args, filter.ViewerID)
		where = append(where, fmt.Sprintf("EXISTS (SELECT 1 FROM user_follows uf WHERE uf.follower_id = $%d AND uf.followee_id = p.author_id)", len(args)))
	}
	if filter.BookmarkedOnly {
		args = append(args, filter.ViewerID)
		where = append(where, fmt.Sprintf("EXISTS (SELECT 1 FROM bookmarks bk WHERE bk.user_id = $%d AND bk.post_id = p.id)", len(args)))
	}

	whereClause := strings.Join(where, " AND ")
	var total int
	countSQL := `SELECT COUNT(*) FROM posts p JOIN categories c ON c.id = p.category_id WHERE ` + whereClause
	if err := s.pool.QueryRow(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	orderBy := "p.is_pinned DESC, p.last_activity_at DESC, p.id DESC"
	switch filter.Sort {
	case "latest":
		orderBy = "p.is_pinned DESC, p.created_at DESC, p.id DESC"
	case "hot":
		orderBy = `p.is_pinned DESC,
			((1.0 + p.like_count * 3.0 + p.comment_count * 2.2 + p.reaction_count * 1.5 + LEAST(LN(1 + GREATEST(p.view_count, 0)), 6.0)
			  + CASE WHEN p.is_featured THEN 8.0 ELSE 0.0 END
			  + CASE WHEN p.post_type = 'article' THEN 3.0 ELSE 0.0 END)
			 / POWER(GREATEST(EXTRACT(EPOCH FROM (NOW() - p.created_at)) / 3600.0, 0.0) + 2.0, 1.45)) DESC,
			p.created_at DESC, p.id DESC`
	case "recommend":
		// Recall top recent/hot pool then re-rank with personalized affinity in Go.
		orderBy = "p.is_pinned DESC, p.is_featured DESC, p.last_activity_at DESC, p.id DESC"
	}

	fetchLimit := limit
	fetchOffset := offset
	if filter.Sort == "recommend" && offset == 0 {
		fetchLimit = 80
	}

	viewerArg := len(args) + 1
	querySQL := fmt.Sprintf(`
		SELECT p.id, p.category_id, c.slug, c.name,
		       p.author_id, u.username, u.display_name, u.role, u.xp, u.trust_level,
		       p.post_type, p.cover_url, p.series_name, p.pro_label, p.con_label, p.bounty_xp, p.bounty_awarded,
		       p.title, p.body, p.tags, p.view_count, p.like_count, p.comment_count,
		       p.bookmark_count, p.reaction_count, p.hot_score,
		       p.is_pinned, p.is_locked, p.is_featured, p.accepted_comment_id,
		       EXISTS (SELECT 1 FROM post_likes pl WHERE pl.post_id = p.id AND pl.user_id = $%d),
		       EXISTS (SELECT 1 FROM bookmarks bk WHERE bk.post_id = p.id AND bk.user_id = $%d),
		       p.created_at, p.updated_at, p.last_activity_at,
		       (SELECT json_build_object('id', cm.id, 'author_display_name', ru.display_name, 'created_at', cm.created_at)
		        FROM comments cm JOIN users ru ON ru.id = cm.author_id
		        WHERE cm.post_id = p.id AND NOT cm.is_deleted ORDER BY cm.created_at DESC, cm.id DESC LIMIT 1)
		FROM posts p
		JOIN categories c ON c.id = p.category_id
		JOIN users u ON u.id = p.author_id
		WHERE %s
		ORDER BY %s
		LIMIT $%d OFFSET $%d
	`, viewerArg, viewerArg, whereClause, orderBy, viewerArg+1, viewerArg+2)
	args = append(args, filter.ViewerID, fetchLimit, fetchOffset)

	rows, err := s.pool.Query(ctx, querySQL, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var posts []model.Post
	for rows.Next() {
		var latest *model.LatestReply
		p, err := s.scanPostRow(rows, &latest)
		p.LatestReply = latest
		if err != nil {
			return nil, 0, err
		}
		posts = append(posts, p)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	if filter.Sort == "recommend" && len(posts) > 1 {
		prof := ranking.RecommendProfile{ViewerID: filter.ViewerID}
		if filter.ViewerID > 0 {
			if followedIDs, err := s.ListFollowedAuthorIDs(ctx, filter.ViewerID); err == nil && len(followedIDs) > 0 {
				prof.FollowedAuthors = make(map[int64]bool, len(followedIDs))
				for _, id := range followedIDs {
					prof.FollowedAuthors[id] = true
				}
			}
			if prefTags, err := s.ListPreferredTags(ctx, filter.ViewerID); err == nil {
				prof.PreferredTags = prefTags
			}
		}
		ranking.SortRecommended(posts, prof, time.Now())
		if len(posts) > limit {
			posts = posts[:limit]
		}
	}
	return posts, total, nil
}

func (s *PostgresStore) GetPostByID(ctx context.Context, id int64, viewerID int64, incrementViews bool) (*model.Post, error) {
	if incrementViews {
		_, _ = s.pool.Exec(ctx, `UPDATE posts SET view_count = view_count + 1 WHERE id = $1`, id)
	}
	row := s.pool.QueryRow(ctx, `
		SELECT p.id, p.category_id, c.slug, c.name,
		       p.author_id, u.username, u.display_name, u.role, u.xp, u.trust_level,
		       p.post_type, p.cover_url, p.series_name, p.pro_label, p.con_label, p.bounty_xp, p.bounty_awarded,
		       p.title, p.body, p.tags, p.view_count, p.like_count, p.comment_count,
		       p.bookmark_count, p.reaction_count, p.hot_score,
		       p.is_pinned, p.is_locked, p.is_featured, p.accepted_comment_id,
		       EXISTS (SELECT 1 FROM post_likes pl WHERE pl.post_id = p.id AND pl.user_id = $2),
		       EXISTS (SELECT 1 FROM bookmarks bk WHERE bk.post_id = p.id AND bk.user_id = $2),
		       p.created_at, p.updated_at, p.last_activity_at
		FROM posts p
		JOIN categories c ON c.id = p.category_id
		JOIN users u ON u.id = p.author_id
		WHERE p.id = $1
	`, id, viewerID)
	p, err := s.scanPostRow(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if rmap, err := s.GetReactionsMap(ctx, "post", []int64{p.ID}, viewerID); err == nil {
		p.Reactions = rmap[p.ID]
	}
	return &p, nil
}

func (s *PostgresStore) CreatePost(ctx context.Context, post *model.Post) error {
	tags := normalizeTags(post.Tags)
	post.Tags = tags
	post.PostType = defaultPostType(post.PostType)
	title := strings.TrimSpace(post.Title)
	body := strings.TrimSpace(post.Body)
	encTitle, err := s.enc(title)
	if err != nil {
		return err
	}
	encBody, err := s.enc(body)
	if err != nil {
		return err
	}
	hot := ranking.HotGravityScore(0, 0, 0, 0, post.IsFeatured, post.PostType, time.Now(), time.Now())
	err = s.pool.QueryRow(ctx, `
		INSERT INTO posts (category_id, author_id, post_type, cover_url, series_name, pro_label, con_label, bounty_xp, title, body, tags, is_pinned, is_featured, hot_score)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		RETURNING id, created_at, updated_at, last_activity_at
	`, post.CategoryID, post.AuthorID, post.PostType, strings.TrimSpace(post.CoverURL), strings.TrimSpace(post.SeriesName),
		strings.TrimSpace(post.ProLabel), strings.TrimSpace(post.ConLabel), post.BountyXP,
		encTitle, encBody, tags, post.IsPinned, post.IsFeatured, hot).
		Scan(&post.ID, &post.CreatedAt, &post.UpdatedAt, &post.LastActivityAt)
	if err != nil {
		return err
	}
	post.Title = title
	post.Body = body
	return nil
}

func (s *PostgresStore) UpdatePost(ctx context.Context, post *model.Post) error {
	tags := normalizeTags(post.Tags)
	post.Tags = tags
	post.PostType = defaultPostType(post.PostType)
	title := strings.TrimSpace(post.Title)
	body := strings.TrimSpace(post.Body)
	encTitle, err := s.enc(title)
	if err != nil {
		return err
	}
	encBody, err := s.enc(body)
	if err != nil {
		return err
	}
	ct, err := s.pool.Exec(ctx, `
		UPDATE posts
		SET category_id = $2, post_type = $3, cover_url = $4, series_name = $5,
		    pro_label = $6, con_label = $7, title = $8, body = $9, tags = $10, updated_at = NOW()
		WHERE id = $1
	`, post.ID, post.CategoryID, post.PostType, strings.TrimSpace(post.CoverURL), strings.TrimSpace(post.SeriesName),
		strings.TrimSpace(post.ProLabel), strings.TrimSpace(post.ConLabel),
		encTitle, encBody, tags)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	post.Title = title
	post.Body = body
	_ = s.RefreshPostHotScore(ctx, post.ID)
	return nil
}

func (s *PostgresStore) SetPostPinned(ctx context.Context, postID int64, pinned bool) error {
	ct, err := s.pool.Exec(ctx, `UPDATE posts SET is_pinned = $2, updated_at = NOW() WHERE id = $1`, postID, pinned)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) SetPostLocked(ctx context.Context, postID int64, locked bool) error {
	ct, err := s.pool.Exec(ctx, `UPDATE posts SET is_locked = $2, updated_at = NOW() WHERE id = $1`, postID, locked)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// BatchAddPostViews atomically flushes buffered view count deltas in a single SQL statement.
func (s *PostgresStore) BatchAddPostViews(ctx context.Context, deltas map[int64]int64) error {
	if len(deltas) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(deltas))
	incs := make([]int64, 0, len(deltas))
	for id, inc := range deltas {
		if id > 0 && inc > 0 {
			ids = append(ids, id)
			incs = append(incs, inc)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE posts p
		SET view_count = p.view_count + v.inc
		FROM UNNEST($1::bigint[], $2::bigint[]) AS v(id, inc)
		WHERE p.id = v.id
	`, ids, incs)
	return err
}

func (s *PostgresStore) DeletePost(ctx context.Context, postID int64) error {
	ct, err := s.pool.Exec(ctx, `DELETE FROM posts WHERE id = $1`, postID)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) TogglePostLike(ctx context.Context, postID, userID int64) (bool, int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts WHERE id = $1)`, postID).Scan(&exists); err != nil {
		return false, 0, err
	}
	if !exists {
		return false, 0, ErrNotFound
	}

	ct, err := tx.Exec(ctx, `DELETE FROM post_likes WHERE post_id = $1 AND user_id = $2`, postID, userID)
	if err != nil {
		return false, 0, err
	}

	var liked bool
	if ct.RowsAffected() > 0 {
		liked = false
	} else {
		if _, err := tx.Exec(ctx, `INSERT INTO post_likes (post_id, user_id) VALUES ($1, $2)`, postID, userID); err != nil {
			return false, 0, err
		}
		liked = true
	}

	var likeCount int
	if err := tx.QueryRow(ctx, `
		UPDATE posts
		SET like_count = (SELECT COUNT(*) FROM post_likes WHERE post_id = $1)
		WHERE id = $1
		RETURNING like_count
	`, postID).Scan(&likeCount); err != nil {
		return false, 0, err
	}

	if err := tx.Commit(ctx); err != nil {
		return false, 0, err
	}
	_ = s.RefreshPostHotScore(ctx, postID)
	return liked, likeCount, nil
}

func (s *PostgresStore) ListPostsByAuthor(ctx context.Context, authorID int64, limit int) ([]model.Post, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		SELECT p.id, p.category_id, c.slug, c.name,
		       p.author_id, u.username, u.display_name, u.role, u.xp, u.trust_level,
		       p.post_type, p.cover_url, p.series_name, p.pro_label, p.con_label, p.bounty_xp, p.bounty_awarded,
		       p.title, p.body, p.tags, p.view_count, p.like_count, p.comment_count,
		       p.bookmark_count, p.reaction_count, p.hot_score,
		       p.is_pinned, p.is_locked, p.is_featured, p.accepted_comment_id,
		       FALSE, FALSE,
		       p.created_at, p.updated_at, p.last_activity_at
		FROM posts p
		JOIN categories c ON c.id = p.category_id
		JOIN users u ON u.id = p.author_id
		WHERE p.author_id = $1
		ORDER BY p.created_at DESC
		LIMIT $2
	`, authorID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var posts []model.Post
	for rows.Next() {
		p, err := s.scanPostRow(rows)
		if err != nil {
			return nil, err
		}
		posts = append(posts, p)
	}
	return posts, rows.Err()
}

func (s *PostgresStore) ListCommentsByPost(ctx context.Context, postID int64) ([]model.Comment, error) {
	return s.ListCommentsFiltered(ctx, model.CommentFilter{PostID: postID, Sort: "asc"})
}

func (s *PostgresStore) GetCommentByID(ctx context.Context, id int64) (*model.Comment, error) {
	var cm model.Comment
	err := s.pool.QueryRow(ctx, `
		SELECT cm.id, cm.post_id, p.title, cm.author_id, u.username, u.display_name, u.role, u.xp, u.trust_level,
		       cm.floor_no, cm.root_comment_id, cm.reply_to_user_id, cm.is_op, cm.like_count, cm.sub_reply_count, cm.is_deleted,
		       cm.body, cm.created_at
		FROM comments cm
		JOIN posts p ON p.id = cm.post_id
		JOIN users u ON u.id = cm.author_id
		WHERE cm.id = $1
	`, id).Scan(
		&cm.ID, &cm.PostID, &cm.PostTitle, &cm.AuthorID,
		&cm.AuthorUsername, &cm.AuthorDisplayName, &cm.AuthorRole, &cm.AuthorXP, &cm.AuthorTrustLevel,
		&cm.FloorNo, &cm.RootCommentID, &cm.ReplyToUserID, &cm.IsOP, &cm.LikeCount, &cm.SubReplyCount, &cm.IsDeleted,
		&cm.Body, &cm.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if cm.PostTitle, err = s.dec(cm.PostTitle); err != nil {
		return nil, err
	}
	if cm.Body, err = s.dec(cm.Body); err != nil {
		return nil, err
	}
	return &cm, nil
}

func (s *PostgresStore) CreateComment(ctx context.Context, comment *model.Comment) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var postAuthorID int64
	var nextFloor int
	err = tx.QueryRow(ctx, `
		SELECT author_id, next_floor_no
		FROM posts WHERE id = $1 FOR NO KEY UPDATE
	`, comment.PostID).Scan(&postAuthorID, &nextFloor)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	isOP := comment.AuthorID == postAuthorID
	comment.IsOP = isOP

	floorNo := 0
	if comment.RootCommentID == nil {
		floorNo = nextFloor + 1
		if _, err := tx.Exec(ctx, `UPDATE posts SET next_floor_no = $2 WHERE id = $1`, comment.PostID, floorNo); err != nil {
			return err
		}
	} else {
		// Validate that the target root comment belongs to the same post and is itself a root floor (max 2 levels).
		var parentPostID int64
		var parentRoot *int64
		var parentDeleted bool
		err := tx.QueryRow(ctx, `
			SELECT post_id, root_comment_id, is_deleted
			FROM comments WHERE id = $1
		`, *comment.RootCommentID).Scan(&parentPostID, &parentRoot, &parentDeleted)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if parentPostID != comment.PostID || parentRoot != nil || parentDeleted {
			return ErrForbidden
		}
	}

	comment.FloorNo = floorNo
	comment.Stance = defaultStance(comment.Stance)
	plainBody := strings.TrimSpace(comment.Body)
	encBody, err := s.enc(plainBody)
	if err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO comments (post_id, author_id, body, floor_no, root_comment_id, reply_to_user_id, is_op, stance)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, created_at
	`, comment.PostID, comment.AuthorID, encBody, floorNo, comment.RootCommentID, comment.ReplyToUserID, isOP, comment.Stance).
		Scan(&comment.ID, &comment.CreatedAt)
	if err != nil {
		return err
	}
	comment.Body = plainBody

	if comment.RootCommentID != nil {
		if _, err := tx.Exec(ctx, `
			UPDATE comments
			SET sub_reply_count = (SELECT COUNT(*) FROM comments WHERE root_comment_id = $1 AND NOT is_deleted)
			WHERE id = $1
		`, *comment.RootCommentID); err != nil {
			return err
		}
	}

	if err := refreshDiscussion(ctx, tx, comment.PostID); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	_ = s.RefreshPostHotScore(ctx, comment.PostID)
	return nil
}

func (s *PostgresStore) DeleteComment(ctx context.Context, commentID int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var postID int64
	var rootID *int64
	var subCount int
	err = tx.QueryRow(ctx, `
		SELECT post_id, root_comment_id, sub_reply_count
		FROM comments WHERE id = $1
	`, commentID).Scan(&postID, &rootID, &subCount)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}

	if rootID == nil && subCount > 0 {
		// Soft-delete root floor that has sub-replies so floor numbers stay intact.
		if _, err := tx.Exec(ctx, `UPDATE comments SET is_deleted = TRUE, body = '' WHERE id = $1`, commentID); err != nil {
			return err
		}
	} else {
		if _, err := tx.Exec(ctx, `DELETE FROM comments WHERE id = $1`, commentID); err != nil {
			return err
		}
		if rootID != nil {
			_, _ = tx.Exec(ctx, `
				UPDATE comments
				SET sub_reply_count = (SELECT COUNT(*) FROM comments WHERE root_comment_id = $1 AND NOT is_deleted)
				WHERE id = $1
			`, *rootID)
		}
	}

	// Clear accepted_comment_id if this comment was the accepted answer.
	_, _ = tx.Exec(ctx, `UPDATE posts SET accepted_comment_id = NULL WHERE id = $1 AND accepted_comment_id = $2`, postID, commentID)

	if err := refreshDiscussion(ctx, tx, postID); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	_ = s.RefreshPostHotScore(ctx, postID)
	return nil
}

func refreshDiscussion(ctx context.Context, tx pgx.Tx, postID int64) error {
	// Serialize refreshes before taking the next READ COMMITTED snapshot.
	if _, err := tx.Exec(ctx, `SELECT id FROM posts WHERE id = $1 FOR NO KEY UPDATE`, postID); err != nil {
		return err
	}
	ct, err := tx.Exec(ctx, `
		UPDATE posts p SET (comment_count, last_activity_at) = (
			SELECT COUNT(*), COALESCE(MAX(created_at), p.created_at)
			FROM comments WHERE post_id = p.id AND NOT is_deleted
		) WHERE p.id = $1
	`, postID)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) ListCommentsByAuthor(ctx context.Context, authorID int64, limit int) ([]model.Comment, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		SELECT cm.id, cm.post_id, p.title, cm.author_id, u.username, u.display_name, u.role, u.xp, u.trust_level,
		       cm.floor_no, cm.root_comment_id, cm.is_op, cm.like_count, cm.body, cm.created_at
		FROM comments cm
		JOIN posts p ON p.id = cm.post_id
		JOIN users u ON u.id = cm.author_id
		WHERE cm.author_id = $1 AND NOT cm.is_deleted
		ORDER BY cm.created_at DESC
		LIMIT $2
	`, authorID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var comments []model.Comment
	for rows.Next() {
		var cm model.Comment
		if err := rows.Scan(
			&cm.ID, &cm.PostID, &cm.PostTitle, &cm.AuthorID,
			&cm.AuthorUsername, &cm.AuthorDisplayName, &cm.AuthorRole, &cm.AuthorXP, &cm.AuthorTrustLevel,
			&cm.FloorNo, &cm.RootCommentID, &cm.IsOP, &cm.LikeCount, &cm.Body, &cm.CreatedAt,
		); err != nil {
			return nil, err
		}
		if cm.PostTitle, err = s.dec(cm.PostTitle); err != nil {
			return nil, err
		}
		if cm.Body, err = s.dec(cm.Body); err != nil {
			return nil, err
		}
		comments = append(comments, cm)
	}
	return comments, rows.Err()
}

func (s *PostgresStore) SearchCandidates(ctx context.Context, rawQuery string, terms []string, categorySlug string, limit int) ([]model.SearchDocument, model.CorpusStats, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}

	if s.EncryptionEnabled() {
		return s.searchCandidatesEncrypted(ctx, rawQuery, terms, categorySlug, limit)
	}

	stats := model.CorpusStats{PgTrgmEnabled: s.pgTrgmEnabled.Load()}
	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*),
		       COALESCE(AVG(GREATEST(char_length(title), 1)), 12),
		       COALESCE(AVG(GREATEST(char_length(body), 1)), 120)
		FROM posts
	`).Scan(&stats.TotalDocs, &stats.AvgTitleLen, &stats.AvgBodyLen)
	stats.AvgCommentLen = 80

	trimmed := strings.TrimSpace(rawQuery)
	if trimmed == "" {
		return nil, stats, nil
	}

	patterns := make([]string, 0, len(terms)+1)
	seen := make(map[string]struct{}, len(terms)+1)
	addPattern := func(t string) {
		t = strings.TrimSpace(t)
		if t == "" {
			return
		}
		if _, ok := seen[t]; ok {
			return
		}
		seen[t] = struct{}{}
		patterns = append(patterns, "%"+escapeLike(t)+"%")
	}
	addPattern(trimmed)
	for _, t := range terms {
		addPattern(t)
	}

	args := []any{trimmed, patterns}
	whereParts := []string{
		`(
			to_tsvector('simple', coalesce(p.title, '') || ' ' || coalesce(p.body, '')) @@ plainto_tsquery('simple', $1)
			OR p.title ILIKE ANY($2)
			OR p.body ILIKE ANY($2)
			OR c.name ILIKE ANY($2)
			OR array_to_string(p.tags, ' ') ILIKE ANY($2)
			OR EXISTS (
				SELECT 1 FROM comments cm
				WHERE cm.post_id = p.id AND NOT cm.is_deleted
				  AND (to_tsvector('simple', coalesce(cm.body, '')) @@ plainto_tsquery('simple', $1) OR cm.body ILIKE ANY($2))
			)
		)`,
	}
	argPos := 3
	if categorySlug != "" {
		whereParts = append(whereParts, fmt.Sprintf("c.slug = $%d", argPos))
		args = append(args, categorySlug)
		argPos++
	}
	args = append(args, limit)

	sqlQuery := fmt.Sprintf(`
		SELECT p.id, p.category_id, c.slug, c.name,
		       p.author_id, u.username, u.display_name, u.role, u.xp, u.trust_level,
		       p.post_type, p.cover_url, p.series_name, p.pro_label, p.con_label, p.bounty_xp, p.bounty_awarded,
		       p.title, p.body, p.tags, p.view_count, p.like_count, p.comment_count,
		       p.bookmark_count, p.reaction_count, p.hot_score,
		       p.is_pinned, p.is_locked, p.is_featured, p.accepted_comment_id,
		       FALSE, FALSE,
		       p.created_at, p.updated_at, p.last_activity_at,
		       COALESCE((SELECT string_agg(cm.body, E'\n') FROM comments cm WHERE cm.post_id = p.id AND NOT cm.is_deleted), '')
		FROM posts p
		JOIN categories c ON c.id = p.category_id
		JOIN users u ON u.id = p.author_id
		WHERE %s
		ORDER BY p.last_activity_at DESC
		LIMIT $%d
	`, strings.Join(whereParts, " AND "), argPos)

	rows, err := s.pool.Query(ctx, sqlQuery, args...)
	if err != nil {
		return nil, stats, err
	}
	defer rows.Close()

	var docs []model.SearchDocument
	for rows.Next() {
		var d model.SearchDocument
		var commentsText string
		p, err := s.scanPostRow(rows, &commentsText)
		if err != nil {
			return nil, stats, err
		}
		d.Post = p
		d.CommentsText = commentsText
		docs = append(docs, d)
	}
	return docs, stats, rows.Err()
}

// searchCandidatesEncrypted decrypts candidate posts & comments in application memory
// and performs case-insensitive bilingual matching so BM25F/BM25/Recent rankers work
// seamlessly while PostgreSQL stores only AES-256-GCM ciphertext.
func (s *PostgresStore) searchCandidatesEncrypted(ctx context.Context, rawQuery string, terms []string, categorySlug string, limit int) ([]model.SearchDocument, model.CorpusStats, error) {
	stats := model.CorpusStats{PgTrgmEnabled: s.pgTrgmEnabled.Load(), AvgTitleLen: 12, AvgBodyLen: 120, AvgCommentLen: 80}
	trimmed := strings.TrimSpace(rawQuery)
	if trimmed == "" {
		return nil, stats, nil
	}

	needles := make([]string, 0, len(terms)+1)
	seen := make(map[string]struct{}, len(terms)+1)
	addNeedle := func(t string) {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" {
			return
		}
		if _, ok := seen[t]; ok {
			return
		}
		seen[t] = struct{}{}
		needles = append(needles, t)
	}
	addNeedle(trimmed)
	for _, t := range terms {
		addNeedle(t)
	}

	whereClause := "1=1"
	var args []any
	if categorySlug != "" {
		args = append(args, categorySlug)
		whereClause = "c.slug = $1"
	}
	const maxScan = 2000
	args = append(args, maxScan)

	sqlQuery := fmt.Sprintf(`
		SELECT p.id, p.category_id, c.slug, c.name,
		       p.author_id, u.username, u.display_name, u.role, u.xp, u.trust_level,
		       p.post_type, p.cover_url, p.series_name, p.pro_label, p.con_label, p.bounty_xp, p.bounty_awarded,
		       p.title, p.body, p.tags, p.view_count, p.like_count, p.comment_count,
		       p.bookmark_count, p.reaction_count, p.hot_score,
		       p.is_pinned, p.is_locked, p.is_featured, p.accepted_comment_id,
		       FALSE, FALSE,
		       p.created_at, p.updated_at, p.last_activity_at,
		       COALESCE((SELECT ARRAY_AGG(cm.body ORDER BY cm.created_at ASC) FROM comments cm WHERE cm.post_id = p.id AND NOT cm.is_deleted), '{}')
		FROM posts p
		JOIN categories c ON c.id = p.category_id
		JOIN users u ON u.id = p.author_id
		WHERE %s
		ORDER BY p.last_activity_at DESC
		LIMIT $%d
	`, whereClause, len(args))

	rows, err := s.pool.Query(ctx, sqlQuery, args...)
	if err != nil {
		return nil, stats, err
	}
	defer rows.Close()

	var docs []model.SearchDocument
	var sumTitle, sumBody, sumComment float64
	scanned := 0

	for rows.Next() {
		var rawComments []string
		p, err := s.scanPostRow(rows, &rawComments)
		if err != nil {
			return nil, stats, err
		}
		decComments := make([]string, 0, len(rawComments))
		for _, rc := range rawComments {
			plain, err := s.dec(rc)
			if err != nil {
				return nil, stats, err
			}
			if plain != "" {
				decComments = append(decComments, plain)
			}
		}
		commentsText := strings.Join(decComments, "\n")

		scanned++
		sumTitle += float64(max(utf8.RuneCountInString(p.Title), 1))
		sumBody += float64(max(utf8.RuneCountInString(p.Body), 1))
		sumComment += float64(max(utf8.RuneCountInString(commentsText), 1))

		if len(docs) >= limit {
			continue
		}

		titleL := strings.ToLower(p.Title)
		bodyL := strings.ToLower(p.Body)
		tagsL := strings.ToLower(strings.Join(p.Tags, " "))
		catL := strings.ToLower(p.CategoryName + " " + p.CategorySlug)
		authorL := strings.ToLower(p.AuthorUsername + " " + p.AuthorDisplayName)
		commentsL := strings.ToLower(commentsText)

		matched := false
		for _, n := range needles {
			if strings.Contains(titleL, n) ||
				strings.Contains(bodyL, n) ||
				strings.Contains(tagsL, n) ||
				strings.Contains(catL, n) ||
				strings.Contains(authorL, n) ||
				strings.Contains(commentsL, n) {
				matched = true
				break
			}
		}
		if matched {
			docs = append(docs, model.SearchDocument{
				Post:         p,
				CommentsText: commentsText,
			})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, stats, err
	}
	if scanned > 0 {
		stats.TotalDocs = scanned
		stats.AvgTitleLen = sumTitle / float64(scanned)
		stats.AvgBodyLen = sumBody / float64(scanned)
		stats.AvgCommentLen = sumComment / float64(scanned)
	}
	return docs, stats, nil
}

func (s *PostgresStore) CreateModerationLog(ctx context.Context, entry *model.ModerationLog) error {
	return s.pool.QueryRow(ctx, `
		INSERT INTO moderation_logs (actor_id, action, target_type, target_id, detail)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, created_at
	`, entry.ActorID, entry.Action, entry.TargetType, entry.TargetID, strings.TrimSpace(entry.Detail)).
		Scan(&entry.ID, &entry.CreatedAt)
}

func (s *PostgresStore) ListModerationLogs(ctx context.Context, limit int) ([]model.ModerationLog, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.pool.Query(ctx, `
		SELECT ml.id, ml.actor_id, u.username, ml.action, ml.target_type, ml.target_id, ml.detail, ml.created_at
		FROM moderation_logs ml
		JOIN users u ON u.id = ml.actor_id
		ORDER BY ml.created_at DESC, ml.id DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var logs []model.ModerationLog
	for rows.Next() {
		var ml model.ModerationLog
		if err := rows.Scan(&ml.ID, &ml.ActorID, &ml.ActorUsername, &ml.Action, &ml.TargetType, &ml.TargetID, &ml.Detail, &ml.CreatedAt); err != nil {
			return nil, err
		}
		logs = append(logs, ml)
	}
	return logs, rows.Err()
}

func (s *PostgresStore) Stats(ctx context.Context) (model.ForumStats, error) {
	var st model.ForumStats
	st.PgTrgmEnabled = s.pgTrgmEnabled.Load()
	err := s.pool.QueryRow(ctx, `
		SELECT
			(SELECT COUNT(*) FROM users),
			(SELECT COUNT(*) FROM posts),
			(SELECT COUNT(*) FROM comments WHERE NOT is_deleted),
			(SELECT COUNT(*) FROM categories)
	`).Scan(&st.UserCount, &st.PostCount, &st.CommentCount, &st.CategoryCount)
	return st, err
}

type postScanner interface {
	Scan(dest ...any) error
}

func (s *PostgresStore) scanPostRow(row postScanner, extra ...any) (model.Post, error) {
	var p model.Post
	dest := []any{
		&p.ID, &p.CategoryID, &p.CategorySlug, &p.CategoryName,
		&p.AuthorID, &p.AuthorUsername, &p.AuthorDisplayName, &p.AuthorRole, &p.AuthorXP, &p.AuthorTrustLevel,
		&p.PostType, &p.CoverURL, &p.SeriesName, &p.ProLabel, &p.ConLabel, &p.BountyXP, &p.BountyAwarded,
		&p.Title, &p.Body, &p.Tags, &p.ViewCount, &p.LikeCount, &p.CommentCount,
		&p.BookmarkCount, &p.ReactionCount, &p.HotScore,
		&p.IsPinned, &p.IsLocked, &p.IsFeatured, &p.AcceptedCommentID,
		&p.LikedByViewer, &p.BookmarkedByViewer,
		&p.CreatedAt, &p.UpdatedAt, &p.LastActivityAt,
	}
	if err := row.Scan(append(dest, extra...)...); err != nil {
		return p, err
	}
	var err error
	if p.Title, err = s.dec(p.Title); err != nil {
		return p, err
	}
	if p.Body, err = s.dec(p.Body); err != nil {
		return p, err
	}
	return p, nil
}

func defaultRole(role string) string {
	if role == model.RoleAdmin {
		return model.RoleAdmin
	}
	return model.RoleMember
}

func defaultPostType(pt string) string {
	switch strings.ToLower(strings.TrimSpace(pt)) {
	case model.PostTypeArticle:
		return model.PostTypeArticle
	case model.PostTypeQuestion:
		return model.PostTypeQuestion
	case model.PostTypeDebate:
		return model.PostTypeDebate
	default:
		return model.PostTypeDiscussion
	}
}

func defaultStance(st string) string {
	switch strings.ToLower(strings.TrimSpace(st)) {
	case model.StancePro:
		return model.StancePro
	case model.StanceCon:
		return model.StanceCon
	default:
		return model.StanceNeutral
	}
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func normalizeTags(raw []string) []string {
	out := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, t := range raw {
		t = strings.ToLower(strings.TrimSpace(t))
		t = strings.TrimPrefix(t, "#")
		if t == "" || len(t) > 24 {
			continue
		}
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
		if len(out) >= 6 {
			break
		}
	}
	return out
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}
