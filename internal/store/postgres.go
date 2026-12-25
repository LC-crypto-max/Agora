package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/LC-crypto-max/agora/internal/model"
)

type PostgresStore struct {
	pool          *pgxpool.Pool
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
	return &PostgresStore{pool: pool}, nil
}

func (s *PostgresStore) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

func (s *PostgresStore) Close() {
	s.pool.Close()
}

func (s *PostgresStore) CreateUser(ctx context.Context, user *model.User) error {
	err := s.pool.QueryRow(ctx, `
		INSERT INTO users (username, email, display_name, bio, role, password_hash)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, created_at, updated_at
	`, strings.ToLower(strings.TrimSpace(user.Username)),
		strings.ToLower(strings.TrimSpace(user.Email)),
		strings.TrimSpace(user.DisplayName),
		strings.TrimSpace(user.Bio),
		defaultRole(user.Role),
		user.PasswordHash,
	).Scan(&user.ID, &user.CreatedAt, &user.UpdatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return ErrConflict
		}
		return err
	}
	return nil
}

func (s *PostgresStore) GetUserByID(ctx context.Context, id int64) (*model.User, error) {
	return s.scanUser(s.pool.QueryRow(ctx, `
		SELECT u.id, u.username, u.email, u.display_name, u.bio, u.role, u.is_banned, u.banned_reason, u.banned_at,
		       u.password_hash, u.created_at, u.updated_at,
		       (SELECT COUNT(*) FROM posts p WHERE p.author_id = u.id),
		       (SELECT COUNT(*) FROM comments c WHERE c.author_id = u.id)
		FROM users u
		WHERE u.id = $1
	`, id))
}

func (s *PostgresStore) GetUserByUsername(ctx context.Context, username string) (*model.User, error) {
	return s.scanUser(s.pool.QueryRow(ctx, `
		SELECT u.id, u.username, u.email, u.display_name, u.bio, u.role, u.is_banned, u.banned_reason, u.banned_at,
		       u.password_hash, u.created_at, u.updated_at,
		       (SELECT COUNT(*) FROM posts p WHERE p.author_id = u.id),
		       (SELECT COUNT(*) FROM comments c WHERE c.author_id = u.id)
		FROM users u
		WHERE LOWER(u.username) = LOWER($1)
	`, strings.TrimSpace(username)))
}

func (s *PostgresStore) GetUserByLogin(ctx context.Context, login string) (*model.User, error) {
	return s.scanUser(s.pool.QueryRow(ctx, `
		SELECT u.id, u.username, u.email, u.display_name, u.bio, u.role, u.is_banned, u.banned_reason, u.banned_at,
		       u.password_hash, u.created_at, u.updated_at,
		       0, 0
		FROM users u
		WHERE LOWER(u.username) = LOWER($1) OR LOWER(u.email) = LOWER($1)
		LIMIT 1
	`, strings.TrimSpace(login)))
}

func (s *PostgresStore) scanUser(row pgx.Row) (*model.User, error) {
	var u model.User
	err := row.Scan(
		&u.ID, &u.Username, &u.Email, &u.DisplayName, &u.Bio, &u.Role,
		&u.IsBanned, &u.BannedReason, &u.BannedAt,
		&u.PasswordHash, &u.CreatedAt, &u.UpdatedAt, &u.PostCount, &u.CommentCount,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &u, nil
}

func (s *PostgresStore) UpdateUserProfile(ctx context.Context, userID int64, displayName, bio string) error {
	ct, err := s.pool.Exec(ctx, `
		UPDATE users
		SET display_name = $2, bio = $3, updated_at = NOW()
		WHERE id = $1
	`, userID, strings.TrimSpace(displayName), strings.TrimSpace(bio))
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
		       u.created_at, u.updated_at,
		       (SELECT COUNT(*) FROM posts p WHERE p.author_id = u.id),
		       (SELECT COUNT(*) FROM comments c WHERE c.author_id = u.id)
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
			&u.CreatedAt, &u.UpdatedAt, &u.PostCount, &u.CommentCount,
		); err != nil {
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
		SELECT u.id, u.username, u.email, u.display_name, u.bio, u.role, u.is_banned, u.banned_reason, u.banned_at,
		       u.password_hash, u.created_at, u.updated_at,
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
	if filter.Tag != "" {
		args = append(args, strings.ToLower(strings.TrimSpace(filter.Tag)))
		where = append(where, fmt.Sprintf("p.tags @> ARRAY[$%d]::text[]", len(args)))
	}
	if filter.Unanswered {
		where = append(where, "NOT EXISTS (SELECT 1 FROM comments cm WHERE cm.post_id = p.id)")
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
		orderBy = "p.is_pinned DESC, (p.like_count * 3 + p.comment_count * 2 + LEAST(p.view_count / 10, 20)) DESC, p.created_at DESC, p.id DESC"
	}

	viewerArg := len(args) + 1
	querySQL := fmt.Sprintf(`
		SELECT p.id, p.category_id, c.slug, c.name,
		       p.author_id, u.username, u.display_name, u.role,
		       p.title, p.body, p.tags, p.view_count, p.like_count, p.comment_count, p.is_pinned, p.is_locked,
		       EXISTS (SELECT 1 FROM post_likes pl WHERE pl.post_id = p.id AND pl.user_id = $%d),
		       p.created_at, p.updated_at, p.last_activity_at,
		       (SELECT json_build_object('id', cm.id, 'author_display_name', ru.display_name, 'created_at', cm.created_at)
		        FROM comments cm JOIN users ru ON ru.id = cm.author_id
		        WHERE cm.post_id = p.id ORDER BY cm.created_at DESC, cm.id DESC LIMIT 1)
		FROM posts p
		JOIN categories c ON c.id = p.category_id
		JOIN users u ON u.id = p.author_id
		WHERE %s
		ORDER BY %s
		LIMIT $%d OFFSET $%d
	`, viewerArg, whereClause, orderBy, viewerArg+1, viewerArg+2)
	args = append(args, filter.ViewerID, limit, offset)

	rows, err := s.pool.Query(ctx, querySQL, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var posts []model.Post
	for rows.Next() {
		var latest *model.LatestReply
		p, err := scanPostRow(rows, &latest)
		p.LatestReply = latest
		if err != nil {
			return nil, 0, err
		}
		posts = append(posts, p)
	}
	return posts, total, rows.Err()
}

func (s *PostgresStore) GetPostByID(ctx context.Context, id int64, viewerID int64, incrementViews bool) (*model.Post, error) {
	if incrementViews {
		_, _ = s.pool.Exec(ctx, `UPDATE posts SET view_count = view_count + 1 WHERE id = $1`, id)
	}
	row := s.pool.QueryRow(ctx, `
		SELECT p.id, p.category_id, c.slug, c.name,
		       p.author_id, u.username, u.display_name, u.role,
		       p.title, p.body, p.tags, p.view_count, p.like_count, p.comment_count, p.is_pinned, p.is_locked,
		       EXISTS (SELECT 1 FROM post_likes pl WHERE pl.post_id = p.id AND pl.user_id = $2),
		       p.created_at, p.updated_at, p.last_activity_at
		FROM posts p
		JOIN categories c ON c.id = p.category_id
		JOIN users u ON u.id = p.author_id
		WHERE p.id = $1
	`, id, viewerID)
	p, err := scanPostRow(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &p, nil
}

func (s *PostgresStore) CreatePost(ctx context.Context, post *model.Post) error {
	tags := normalizeTags(post.Tags)
	post.Tags = tags
	return s.pool.QueryRow(ctx, `
		INSERT INTO posts (category_id, author_id, title, body, tags, is_pinned)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, created_at, updated_at, last_activity_at
	`, post.CategoryID, post.AuthorID, strings.TrimSpace(post.Title), strings.TrimSpace(post.Body), tags, post.IsPinned).
		Scan(&post.ID, &post.CreatedAt, &post.UpdatedAt, &post.LastActivityAt)
}

func (s *PostgresStore) UpdatePost(ctx context.Context, post *model.Post) error {
	tags := normalizeTags(post.Tags)
	post.Tags = tags
	ct, err := s.pool.Exec(ctx, `
		UPDATE posts
		SET category_id = $2, title = $3, body = $4, tags = $5, updated_at = NOW()
		WHERE id = $1
	`, post.ID, post.CategoryID, strings.TrimSpace(post.Title), strings.TrimSpace(post.Body), tags)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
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
	return liked, likeCount, nil
}

func (s *PostgresStore) ListPostsByAuthor(ctx context.Context, authorID int64, limit int) ([]model.Post, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		SELECT p.id, p.category_id, c.slug, c.name,
		       p.author_id, u.username, u.display_name, u.role,
		       p.title, p.body, p.tags, p.view_count, p.like_count, p.comment_count, p.is_pinned, p.is_locked,
		       FALSE,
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
		p, err := scanPostRow(rows)
		if err != nil {
			return nil, err
		}
		posts = append(posts, p)
	}
	return posts, rows.Err()
}

func (s *PostgresStore) ListCommentsByPost(ctx context.Context, postID int64) ([]model.Comment, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT cm.id, cm.post_id, '', cm.author_id, u.username, u.display_name, u.role, cm.body, cm.created_at
		FROM comments cm
		JOIN users u ON u.id = cm.author_id
		WHERE cm.post_id = $1
		ORDER BY cm.created_at ASC, cm.id ASC
	`, postID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var comments []model.Comment
	for rows.Next() {
		var cm model.Comment
		if err := rows.Scan(
			&cm.ID, &cm.PostID, &cm.PostTitle, &cm.AuthorID,
			&cm.AuthorUsername, &cm.AuthorDisplayName, &cm.AuthorRole,
			&cm.Body, &cm.CreatedAt,
		); err != nil {
			return nil, err
		}
		comments = append(comments, cm)
	}
	return comments, rows.Err()
}

func (s *PostgresStore) GetCommentByID(ctx context.Context, id int64) (*model.Comment, error) {
	var cm model.Comment
	err := s.pool.QueryRow(ctx, `
		SELECT cm.id, cm.post_id, p.title, cm.author_id, u.username, u.display_name, u.role, cm.body, cm.created_at
		FROM comments cm
		JOIN posts p ON p.id = cm.post_id
		JOIN users u ON u.id = cm.author_id
		WHERE cm.id = $1
	`, id).Scan(
		&cm.ID, &cm.PostID, &cm.PostTitle, &cm.AuthorID,
		&cm.AuthorUsername, &cm.AuthorDisplayName, &cm.AuthorRole,
		&cm.Body, &cm.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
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

	err = tx.QueryRow(ctx, `
		INSERT INTO comments (post_id, author_id, body)
		VALUES ($1, $2, $3)
		RETURNING id, created_at
	`, comment.PostID, comment.AuthorID, strings.TrimSpace(comment.Body)).Scan(&comment.ID, &comment.CreatedAt)
	if err != nil {
		return err
	}

	if err := refreshDiscussion(ctx, tx, comment.PostID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) DeleteComment(ctx context.Context, commentID int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var postID int64
	err = tx.QueryRow(ctx, `DELETE FROM comments WHERE id = $1 RETURNING post_id`, commentID).Scan(&postID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}

	if err := refreshDiscussion(ctx, tx, postID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func refreshDiscussion(ctx context.Context, tx pgx.Tx, postID int64) error {
	// Serialize refreshes before taking the next READ COMMITTED snapshot.
	if _, err := tx.Exec(ctx, `SELECT id FROM posts WHERE id = $1 FOR NO KEY UPDATE`, postID); err != nil {
		return err
	}
	ct, err := tx.Exec(ctx, `
		UPDATE posts p SET (comment_count, last_activity_at) = (
			SELECT COUNT(*), COALESCE(MAX(created_at), p.created_at)
			FROM comments WHERE post_id = p.id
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
		SELECT cm.id, cm.post_id, p.title, cm.author_id, u.username, u.display_name, u.role, cm.body, cm.created_at
		FROM comments cm
		JOIN posts p ON p.id = cm.post_id
		JOIN users u ON u.id = cm.author_id
		WHERE cm.author_id = $1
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
			&cm.AuthorUsername, &cm.AuthorDisplayName, &cm.AuthorRole,
			&cm.Body, &cm.CreatedAt,
		); err != nil {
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

	// Recall candidates using PostgreSQL tsvector + ILIKE multi-term matching (accelerated by pg_trgm GIN when enabled)
	// across posts (title, body, tags, category name) and comments.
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
				WHERE cm.post_id = p.id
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
		       p.author_id, u.username, u.display_name, u.role,
		       p.title, p.body, p.tags, p.view_count, p.like_count, p.comment_count, p.is_pinned, p.is_locked,
		       FALSE,
		       p.created_at, p.updated_at, p.last_activity_at,
		       COALESCE((SELECT string_agg(cm.body, E'\n') FROM comments cm WHERE cm.post_id = p.id), '')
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
		if err := rows.Scan(
			&d.Post.ID, &d.Post.CategoryID, &d.Post.CategorySlug, &d.Post.CategoryName,
			&d.Post.AuthorID, &d.Post.AuthorUsername, &d.Post.AuthorDisplayName, &d.Post.AuthorRole,
			&d.Post.Title, &d.Post.Body, &d.Post.Tags, &d.Post.ViewCount, &d.Post.LikeCount, &d.Post.CommentCount, &d.Post.IsPinned, &d.Post.IsLocked,
			&d.Post.LikedByViewer,
			&d.Post.CreatedAt, &d.Post.UpdatedAt, &d.Post.LastActivityAt,
			&d.CommentsText,
		); err != nil {
			return nil, stats, err
		}
		docs = append(docs, d)
	}
	return docs, stats, rows.Err()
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
			(SELECT COUNT(*) FROM comments),
			(SELECT COUNT(*) FROM categories)
	`).Scan(&st.UserCount, &st.PostCount, &st.CommentCount, &st.CategoryCount)
	return st, err
}

type postScanner interface {
	Scan(dest ...any) error
}

func scanPostRow(row postScanner, extra ...any) (model.Post, error) {
	var p model.Post
	dest := []any{
		&p.ID, &p.CategoryID, &p.CategorySlug, &p.CategoryName,
		&p.AuthorID, &p.AuthorUsername, &p.AuthorDisplayName, &p.AuthorRole,
		&p.Title, &p.Body, &p.Tags, &p.ViewCount, &p.LikeCount, &p.CommentCount, &p.IsPinned, &p.IsLocked,
		&p.LikedByViewer,
		&p.CreatedAt, &p.UpdatedAt, &p.LastActivityAt,
	}
	err := row.Scan(append(dest, extra...)...)
	return p, err
}

func defaultRole(role string) string {
	if role == model.RoleAdmin {
		return model.RoleAdmin
	}
	return model.RoleMember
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
