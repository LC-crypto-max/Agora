package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/LC-crypto-max/agora/internal/level"
	"github.com/LC-crypto-max/agora/internal/model"
	"github.com/LC-crypto-max/agora/internal/ranking"
)

func (s *PostgresStore) Pool() *pgxpool.Pool {
	return s.pool
}

func (s *PostgresStore) SetPostFeatured(ctx context.Context, postID int64, featured bool) error {
	ct, err := s.pool.Exec(ctx, `UPDATE posts SET is_featured = $2, updated_at = NOW() WHERE id = $1`, postID, featured)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	_ = s.RefreshPostHotScore(ctx, postID)
	return nil
}

func (s *PostgresStore) SetAcceptedComment(ctx context.Context, postID int64, commentID *int64) error {
	if commentID != nil {
		var exists bool
		err := s.pool.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM comments WHERE id = $1 AND post_id = $2 AND root_comment_id IS NULL AND NOT is_deleted)
		`, *commentID, postID).Scan(&exists)
		if err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
	}
	ct, err := s.pool.Exec(ctx, `UPDATE posts SET accepted_comment_id = $2, updated_at = NOW() WHERE id = $1`, postID, commentID)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	_ = s.RefreshPostHotScore(ctx, postID)
	return nil
}

func (s *PostgresStore) ListSeriesPosts(ctx context.Context, seriesName string) ([]model.Post, error) {
	seriesName = strings.TrimSpace(seriesName)
	if seriesName == "" {
		return nil, nil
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
		WHERE p.series_name = $1
		ORDER BY p.created_at ASC, p.id ASC
		LIMIT 30
	`, seriesName)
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

func (s *PostgresStore) CreatePostRevision(ctx context.Context, rev *model.PostRevision) error {
	encTitle, err := s.enc(rev.Title)
	if err != nil {
		return err
	}
	encBody, err := s.enc(rev.Body)
	if err != nil {
		return err
	}
	return s.pool.QueryRow(ctx, `
		INSERT INTO post_revisions (post_id, editor_id, title, body, summary)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, created_at
	`, rev.PostID, rev.EditorID, encTitle, encBody, strings.TrimSpace(rev.Summary)).
		Scan(&rev.ID, &rev.CreatedAt)
}

func (s *PostgresStore) ListPostRevisions(ctx context.Context, postID int64, limit int) ([]model.PostRevision, error) {
	if limit <= 0 || limit > 30 {
		limit = 15
	}
	rows, err := s.pool.Query(ctx, `
		SELECT r.id, r.post_id, r.editor_id, COALESCE(u.username, ''), COALESCE(u.display_name, '系统'),
		       r.title, r.body, r.summary, r.created_at
		FROM post_revisions r
		LEFT JOIN users u ON u.id = r.editor_id
		WHERE r.post_id = $1
		ORDER BY r.created_at DESC, r.id DESC
		LIMIT $2
	`, postID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.PostRevision
	for rows.Next() {
		var r model.PostRevision
		if err := rows.Scan(&r.ID, &r.PostID, &r.EditorID, &r.EditorUsername, &r.EditorDisplayName, &r.Title, &r.Body, &r.Summary, &r.CreatedAt); err != nil {
			return nil, err
		}
		if r.Title, err = s.dec(r.Title); err != nil {
			return nil, err
		}
		if r.Body, err = s.dec(r.Body); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PostgresStore) RefreshPostHotScore(ctx context.Context, postID int64) error {
	var likes, comments, reactions, views int
	var isFeatured bool
	var postType string
	var createdAt time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT like_count, comment_count, reaction_count, view_count, is_featured, post_type, created_at
		FROM posts WHERE id = $1
	`, postID).Scan(&likes, &comments, &reactions, &views, &isFeatured, &postType, &createdAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	score := ranking.HotGravityScore(likes, comments, reactions, views, isFeatured, postType, createdAt, time.Now())
	_, err = s.pool.Exec(ctx, `UPDATE posts SET hot_score = $2 WHERE id = $1`, postID, score)
	return err
}

func (s *PostgresStore) ListCommentsFiltered(ctx context.Context, filter model.CommentFilter) ([]model.Comment, error) {
	var acceptedID *int64
	_ = s.pool.QueryRow(ctx, `SELECT accepted_comment_id FROM posts WHERE id = $1`, filter.PostID).Scan(&acceptedID)

	rootWhere := "cm.post_id = $1 AND cm.root_comment_id IS NULL"
	if filter.OnlyOP {
		rootWhere += " AND cm.is_op = TRUE"
	}
	if filter.Stance == model.StancePro || filter.Stance == model.StanceCon || filter.Stance == model.StanceNeutral {
		rootWhere += fmt.Sprintf(" AND cm.stance = '%s'", filter.Stance)
	}

	orderBy := "cm.floor_no ASC, cm.created_at ASC, cm.id ASC"
	switch filter.Sort {
	case "desc":
		orderBy = "cm.floor_no DESC, cm.created_at DESC, cm.id DESC"
	case "hot":
		orderBy = "cm.like_count DESC, cm.sub_reply_count DESC, cm.floor_no ASC"
	}

	rootRows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT cm.id, cm.post_id, cm.author_id, u.username, u.display_name, u.role, u.xp, u.trust_level,
		       cm.floor_no, cm.root_comment_id, cm.reply_to_user_id, '', '',
		       cm.is_op, cm.stance, cm.like_count,
		       EXISTS (SELECT 1 FROM comment_likes cl WHERE cl.comment_id = cm.id AND cl.user_id = $2),
		       cm.sub_reply_count, cm.is_deleted, cm.body, cm.created_at
		FROM comments cm
		JOIN users u ON u.id = cm.author_id
		WHERE %s
		ORDER BY %s
	`, rootWhere, orderBy), filter.PostID, filter.ViewerID)
	if err != nil {
		return nil, err
	}
	defer rootRows.Close()

	var roots []model.Comment
	rootIndex := make(map[int64]int)
	var allIDs []int64
	for rootRows.Next() {
		var cm model.Comment
		if err := rootRows.Scan(
			&cm.ID, &cm.PostID, &cm.AuthorID, &cm.AuthorUsername, &cm.AuthorDisplayName, &cm.AuthorRole, &cm.AuthorXP, &cm.AuthorTrustLevel,
			&cm.FloorNo, &cm.RootCommentID, &cm.ReplyToUserID, &cm.ReplyToUsername, &cm.ReplyToDisplayName,
			&cm.IsOP, &cm.Stance, &cm.LikeCount, &cm.LikedByViewer, &cm.SubReplyCount, &cm.IsDeleted, &cm.Body, &cm.CreatedAt,
		); err != nil {
			return nil, err
		}
		if cm.Body, err = s.dec(cm.Body); err != nil {
			return nil, err
		}
		if acceptedID != nil && *acceptedID == cm.ID {
			cm.IsAccepted = true
		}
		rootIndex[cm.ID] = len(roots)
		roots = append(roots, cm)
		allIDs = append(allIDs, cm.ID)
	}
	if err := rootRows.Err(); err != nil {
		return nil, err
	}
	if len(roots) == 0 {
		return roots, nil
	}

	// Fetch sub-replies (楼中楼) in one query without N+1.
	subRows, err := s.pool.Query(ctx, `
		SELECT cm.id, cm.post_id, cm.author_id, u.username, u.display_name, u.role, u.xp, u.trust_level,
		       cm.floor_no, cm.root_comment_id, cm.reply_to_user_id,
		       COALESCE(ru.username, ''), COALESCE(ru.display_name, ''),
		       cm.is_op, cm.like_count,
		       EXISTS (SELECT 1 FROM comment_likes cl WHERE cl.comment_id = cm.id AND cl.user_id = $2),
		       cm.sub_reply_count, cm.is_deleted, cm.body, cm.created_at
		FROM comments cm
		JOIN users u ON u.id = cm.author_id
		LEFT JOIN users ru ON ru.id = cm.reply_to_user_id
		WHERE cm.post_id = $1 AND cm.root_comment_id IS NOT NULL AND NOT cm.is_deleted
		ORDER BY cm.created_at ASC, cm.id ASC
	`, filter.PostID, filter.ViewerID)
	if err != nil {
		return nil, err
	}
	defer subRows.Close()

	for subRows.Next() {
		var sub model.Comment
		if err := subRows.Scan(
			&sub.ID, &sub.PostID, &sub.AuthorID, &sub.AuthorUsername, &sub.AuthorDisplayName, &sub.AuthorRole, &sub.AuthorXP, &sub.AuthorTrustLevel,
			&sub.FloorNo, &sub.RootCommentID, &sub.ReplyToUserID, &sub.ReplyToUsername, &sub.ReplyToDisplayName,
			&sub.IsOP, &sub.LikeCount, &sub.LikedByViewer, &sub.SubReplyCount, &sub.IsDeleted, &sub.Body, &sub.CreatedAt,
		); err != nil {
			return nil, err
		}
		if sub.Body, err = s.dec(sub.Body); err != nil {
			return nil, err
		}
		if sub.RootCommentID != nil {
			if idx, ok := rootIndex[*sub.RootCommentID]; ok {
				roots[idx].SubReplies = append(roots[idx].SubReplies, sub)
				allIDs = append(allIDs, sub.ID)
			}
		}
	}
	if err := subRows.Err(); err != nil {
		return nil, err
	}

	// Attach comment reactions in a single batch query.
	reactMap, err := s.GetReactionsMap(ctx, "comment", allIDs, filter.ViewerID)
	if err == nil {
		for i := range roots {
			roots[i].Reactions = reactMap[roots[i].ID]
			for j := range roots[i].SubReplies {
				roots[i].SubReplies[j].Reactions = reactMap[roots[i].SubReplies[j].ID]
			}
		}
	}

	// When sorting by "hot", refine ties using Wilson lower bound + accepted answer priority.
	if filter.Sort == "hot" {
		sort.SliceStable(roots, func(i, j int) bool {
			if roots[i].IsAccepted != roots[j].IsAccepted {
				return roots[i].IsAccepted
			}
			wi := ranking.WilsonLowerBound(roots[i].LikeCount+roots[i].SubReplyCount, 1)
			wj := ranking.WilsonLowerBound(roots[j].LikeCount+roots[j].SubReplyCount, 1)
			if wi != wj {
				return wi > wj
			}
			return roots[i].FloorNo < roots[j].FloorNo
		})
	}
	return roots, nil
}

func (s *PostgresStore) ToggleCommentLike(ctx context.Context, commentID, userID int64) (bool, int, int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, 0, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var authorID int64
	if err := tx.QueryRow(ctx, `SELECT author_id FROM comments WHERE id = $1 AND NOT is_deleted`, commentID).Scan(&authorID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, 0, 0, ErrNotFound
		}
		return false, 0, 0, err
	}

	ct, err := tx.Exec(ctx, `DELETE FROM comment_likes WHERE comment_id = $1 AND user_id = $2`, commentID, userID)
	if err != nil {
		return false, 0, 0, err
	}
	liked := false
	if ct.RowsAffected() == 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO comment_likes (comment_id, user_id) VALUES ($1, $2)`, commentID, userID); err != nil {
			return false, 0, 0, err
		}
		liked = true
	}

	var count int
	if err := tx.QueryRow(ctx, `
		UPDATE comments
		SET like_count = (SELECT COUNT(*) FROM comment_likes WHERE comment_id = $1)
		WHERE id = $1
		RETURNING like_count
	`, commentID).Scan(&count); err != nil {
		return false, 0, 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, 0, 0, err
	}
	return liked, count, authorID, nil
}

func (s *PostgresStore) ToggleReaction(ctx context.Context, targetType string, targetID, userID int64, emoji string) (bool, []model.ReactionSummary, error) {
	if (targetType != "post" && targetType != "comment") || !model.IsValidReaction(emoji) {
		return false, nil, ErrForbidden
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	if targetType == "post" {
		err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts WHERE id = $1)`, targetID).Scan(&exists)
	} else {
		err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM comments WHERE id = $1 AND NOT is_deleted)`, targetID).Scan(&exists)
	}
	if err != nil {
		return false, nil, err
	}
	if !exists {
		return false, nil, ErrNotFound
	}

	ct, err := tx.Exec(ctx, `
		DELETE FROM reactions
		WHERE target_type = $1 AND target_id = $2 AND user_id = $3 AND emoji = $4
	`, targetType, targetID, userID, emoji)
	if err != nil {
		return false, nil, err
	}
	reacted := false
	if ct.RowsAffected() == 0 {
		if _, err := tx.Exec(ctx, `
			INSERT INTO reactions (target_type, target_id, user_id, emoji)
			VALUES ($1, $2, $3, $4)
		`, targetType, targetID, userID, emoji); err != nil {
			return false, nil, err
		}
		reacted = true
	}

	if targetType == "post" {
		if _, err := tx.Exec(ctx, `
			UPDATE posts
			SET reaction_count = (SELECT COUNT(*) FROM reactions WHERE target_type = 'post' AND target_id = $1)
			WHERE id = $1
		`, targetID); err != nil {
			return false, nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return false, nil, err
	}
	if targetType == "post" {
		_ = s.RefreshPostHotScore(ctx, targetID)
	}
	rmap, err := s.GetReactionsMap(ctx, targetType, []int64{targetID}, userID)
	if err != nil {
		return reacted, nil, err
	}
	return reacted, rmap[targetID], nil
}

func (s *PostgresStore) GetReactionsMap(ctx context.Context, targetType string, targetIDs []int64, viewerID int64) (map[int64][]model.ReactionSummary, error) {
	out := make(map[int64][]model.ReactionSummary, len(targetIDs))
	if len(targetIDs) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT target_id, emoji, COUNT(*)::INT,
		       BOOL_OR(user_id = $3)
		FROM reactions
		WHERE target_type = $1 AND target_id = ANY($2)
		GROUP BY target_id, emoji
	`, targetType, targetIDs, viewerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	counts := make(map[int64]map[string]model.ReactionSummary)
	for rows.Next() {
		var tid int64
		var emoji string
		var cnt int
		var byViewer bool
		if err := rows.Scan(&tid, &emoji, &cnt, &byViewer); err != nil {
			return nil, err
		}
		if counts[tid] == nil {
			counts[tid] = make(map[string]model.ReactionSummary)
		}
		icon, label := model.ReactionMeta(emoji)
		counts[tid][emoji] = model.ReactionSummary{
			Emoji:           emoji,
			Icon:            icon,
			Label:           label,
			Count:           cnt,
			ReactedByViewer: byViewer,
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for _, tid := range targetIDs {
		m := counts[tid]
		list := make([]model.ReactionSummary, 0, len(model.SupportedReactions))
		for _, def := range model.SupportedReactions {
			if existing, ok := m[def.Key]; ok {
				list = append(list, existing)
			} else {
				list = append(list, model.ReactionSummary{
					Emoji: def.Key,
					Icon:  def.Icon,
					Label: def.Label,
				})
			}
		}
		out[tid] = list
	}
	return out, nil
}

func (s *PostgresStore) ToggleBookmark(ctx context.Context, postID, userID int64) (bool, int, error) {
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

	ct, err := tx.Exec(ctx, `DELETE FROM bookmarks WHERE post_id = $1 AND user_id = $2`, postID, userID)
	if err != nil {
		return false, 0, err
	}
	bookmarked := false
	if ct.RowsAffected() == 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO bookmarks (post_id, user_id) VALUES ($1, $2)`, postID, userID); err != nil {
			return false, 0, err
		}
		bookmarked = true
	}

	var count int
	if err := tx.QueryRow(ctx, `
		UPDATE posts
		SET bookmark_count = (SELECT COUNT(*) FROM bookmarks WHERE post_id = $1)
		WHERE id = $1
		RETURNING bookmark_count
	`, postID).Scan(&count); err != nil {
		return false, 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, 0, err
	}
	return bookmarked, count, nil
}

func (s *PostgresStore) ToggleFollow(ctx context.Context, followerID, followeeID int64) (bool, int, error) {
	if followerID == followeeID {
		return false, 0, ErrForbidden
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id = $1)`, followeeID).Scan(&exists); err != nil {
		return false, 0, err
	}
	if !exists {
		return false, 0, ErrNotFound
	}

	ct, err := tx.Exec(ctx, `DELETE FROM user_follows WHERE follower_id = $1 AND followee_id = $2`, followerID, followeeID)
	if err != nil {
		return false, 0, err
	}
	following := false
	if ct.RowsAffected() == 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO user_follows (follower_id, followee_id) VALUES ($1, $2)`, followerID, followeeID); err != nil {
			return false, 0, err
		}
		following = true
	}
	var followers int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM user_follows WHERE followee_id = $1`, followeeID).Scan(&followers); err != nil {
		return false, 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, 0, err
	}
	return following, followers, nil
}

func (s *PostgresStore) GetFollowStats(ctx context.Context, userID, viewerID int64) (int, int, bool, error) {
	var followers, following int
	var followedByViewer bool
	err := s.pool.QueryRow(ctx, `
		SELECT
			(SELECT COUNT(*) FROM user_follows WHERE followee_id = $1),
			(SELECT COUNT(*) FROM user_follows WHERE follower_id = $1),
			EXISTS (SELECT 1 FROM user_follows WHERE follower_id = $2 AND followee_id = $1)
	`, userID, viewerID).Scan(&followers, &following, &followedByViewer)
	return followers, following, followedByViewer, err
}

func (s *PostgresStore) ListFollowedAuthorIDs(ctx context.Context, userID int64) ([]int64, error) {
	if userID <= 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT followee_id FROM user_follows WHERE follower_id = $1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *PostgresStore) ListPreferredTags(ctx context.Context, userID int64) (map[string]float64, error) {
	prefs := make(map[string]float64)
	if userID <= 0 {
		return prefs, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT tag, COUNT(*)::DOUBLE PRECISION AS weight
		FROM (
			SELECT unnest(p.tags) AS tag FROM post_likes pl JOIN posts p ON p.id = pl.post_id WHERE pl.user_id = $1
			UNION ALL
			SELECT unnest(p.tags) AS tag FROM bookmarks b JOIN posts p ON p.id = b.post_id WHERE b.user_id = $1
			UNION ALL
			SELECT unnest(p.tags) AS tag FROM posts p WHERE p.author_id = $1
		) t
		GROUP BY tag
		ORDER BY weight DESC
		LIMIT 15
	`, userID)
	if err != nil {
		return prefs, err
	}
	defer rows.Close()
	for rows.Next() {
		var tag string
		var w float64
		if err := rows.Scan(&tag, &w); err != nil {
			return prefs, err
		}
		prefs[strings.ToLower(tag)] = w * 0.08
	}
	return prefs, rows.Err()
}

func (s *PostgresStore) DailyCheckIn(ctx context.Context, userID int64) (model.CheckInResult, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return model.CheckInResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var xp, streak int
	var lastDate *time.Time
	var isAdmin bool
	var createdAt time.Time
	var postCnt, commentCnt int
	err = tx.QueryRow(ctx, `
		SELECT u.xp, u.checkin_streak, u.last_checkin_date, (u.role = 'admin'), u.created_at,
		       (SELECT COUNT(*) FROM posts WHERE author_id = u.id),
		       (SELECT COUNT(*) FROM comments WHERE author_id = u.id)
		FROM users u
		WHERE u.id = $1
		FOR UPDATE
	`, userID).Scan(&xp, &streak, &lastDate, &isAdmin, &createdAt, &postCnt, &commentCnt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return model.CheckInResult{}, ErrNotFound
		}
		return model.CheckInResult{}, err
	}

	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if lastDate != nil {
		ld := time.Date(lastDate.Year(), lastDate.Month(), lastDate.Day(), 0, 0, 0, 0, time.UTC)
		if ld.Equal(today) {
			lv := level.FromXP(xp)
			return model.CheckInResult{
				AlreadyCheckedIn: true,
				NewXP:            xp,
				Streak:           streak,
				Level:            lv.Level,
				LevelTitle:       lv.Title,
			}, nil
		}
		if ld.Equal(today.AddDate(0, 0, -1)) {
			streak++
		} else {
			streak = 1
		}
	} else {
		streak = 1
	}

	gained := level.CheckInReward(streak)
	newXP := xp + gained
	tl := level.ComputeTrustLevel(newXP, postCnt, commentCnt, createdAt, isAdmin)

	if _, err := tx.Exec(ctx, `
		INSERT INTO user_checkins (user_id, checkin_date, xp_gained, streak)
		VALUES ($1, $2, $3, $4)
	`, userID, today, gained, streak); err != nil {
		return model.CheckInResult{}, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE users
		SET xp = $2, checkin_streak = $3, last_checkin_date = $4, trust_level = $5, updated_at = NOW()
		WHERE id = $1
	`, userID, newXP, streak, today, tl.Level); err != nil {
		return model.CheckInResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return model.CheckInResult{}, err
	}
	lv := level.FromXP(newXP)
	return model.CheckInResult{
		AlreadyCheckedIn: false,
		XPGained:         gained,
		NewXP:            newXP,
		Streak:           streak,
		Level:            lv.Level,
		LevelTitle:       lv.Title,
	}, nil
}

func (s *PostgresStore) AddUserXP(ctx context.Context, userID int64, delta int) (int, error) {
	if delta == 0 {
		return 0, nil
	}
	var newXP int
	var isAdmin bool
	var createdAt time.Time
	var postCnt, commentCnt int
	err := s.pool.QueryRow(ctx, `
		UPDATE users
		SET xp = GREATEST(0, xp + $2), updated_at = NOW()
		WHERE id = $1
		RETURNING xp, (role = 'admin'), created_at,
		          (SELECT COUNT(*) FROM posts WHERE author_id = $1),
		          (SELECT COUNT(*) FROM comments WHERE author_id = $1)
	`, userID, delta).Scan(&newXP, &isAdmin, &createdAt, &postCnt, &commentCnt)
	if err != nil {
		return 0, err
	}
	tl := level.ComputeTrustLevel(newXP, postCnt, commentCnt, createdAt, isAdmin)
	_, _ = s.pool.Exec(ctx, `UPDATE users SET trust_level = $2 WHERE id = $1`, userID, tl.Level)
	return newXP, nil
}

func (s *PostgresStore) ListTopUsersByXP(ctx context.Context, limit int) ([]model.User, error) {
	if limit <= 0 || limit > 20 {
		limit = 5
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, username, display_name, role, xp, checkin_streak, trust_level,
		       (SELECT COUNT(*) FROM posts p WHERE p.author_id = users.id),
		       (SELECT COUNT(*) FROM comments c WHERE c.author_id = users.id)
		FROM users
		WHERE NOT is_banned
		ORDER BY xp DESC, id ASC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var users []model.User
	for rows.Next() {
		var u model.User
		if err := rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.XP, &u.CheckInStreak, &u.TrustLevel, &u.PostCount, &u.CommentCount); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

func (s *PostgresStore) CreateNotification(ctx context.Context, n *model.Notification) error {
	if n.ActorID != nil && *n.ActorID == n.UserID {
		return nil
	}
	plainMsg := strings.TrimSpace(n.Message)
	encMsg, err := s.enc(plainMsg)
	if err != nil {
		return err
	}
	err = s.pool.QueryRow(ctx, `
		INSERT INTO notifications (user_id, actor_id, kind, post_id, comment_id, message)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, created_at
	`, n.UserID, n.ActorID, n.Kind, n.PostID, n.CommentID, encMsg).
		Scan(&n.ID, &n.CreatedAt)
	if err != nil {
		return err
	}
	n.Message = plainMsg
	return nil
}

func (s *PostgresStore) ListNotifications(ctx context.Context, userID int64, limit int) ([]model.Notification, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		SELECT n.id, n.user_id, n.actor_id, COALESCE(u.username, ''), COALESCE(u.display_name, '系统'),
		       n.kind, n.post_id, COALESCE(p.title, ''), n.comment_id, n.message, n.is_read, n.created_at
		FROM notifications n
		LEFT JOIN users u ON u.id = n.actor_id
		LEFT JOIN posts p ON p.id = n.post_id
		WHERE n.user_id = $1
		ORDER BY n.created_at DESC, n.id DESC
		LIMIT $2
	`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []model.Notification
	for rows.Next() {
		var n model.Notification
		if err := rows.Scan(
			&n.ID, &n.UserID, &n.ActorID, &n.ActorUsername, &n.ActorDisplayName,
			&n.Kind, &n.PostID, &n.PostTitle, &n.CommentID, &n.Message, &n.IsRead, &n.CreatedAt,
		); err != nil {
			return nil, err
		}
		if n.PostTitle, err = s.dec(n.PostTitle); err != nil {
			return nil, err
		}
		if n.Message, err = s.dec(n.Message); err != nil {
			return nil, err
		}
		list = append(list, n)
	}
	return list, rows.Err()
}

func (s *PostgresStore) CountUnreadNotifications(ctx context.Context, userID int64) (int, error) {
	var cnt int
	err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND NOT is_read`, userID).Scan(&cnt)
	return cnt, err
}

func (s *PostgresStore) MarkNotificationRead(ctx context.Context, userID, notificationID int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE notifications SET is_read = TRUE WHERE id = $1 AND user_id = $2`, notificationID, userID)
	return err
}

func (s *PostgresStore) MarkAllNotificationsRead(ctx context.Context, userID int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE notifications SET is_read = TRUE WHERE user_id = $1 AND NOT is_read`, userID)
	return err
}

func (s *PostgresStore) CreatePoll(ctx context.Context, postID int64, question string, options []string) (*model.Poll, error) {
	question = strings.TrimSpace(question)
	var cleaned []string
	for _, opt := range options {
		if t := strings.TrimSpace(opt); t != "" {
			cleaned = append(cleaned, t)
		}
	}
	if question == "" || len(cleaned) < 2 {
		return nil, ErrForbidden
	}
	if len(cleaned) > 6 {
		cleaned = cleaned[:6]
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	poll := &model.Poll{PostID: postID, Question: question}
	if err := tx.QueryRow(ctx, `
		INSERT INTO polls (post_id, question)
		VALUES ($1, $2)
		RETURNING id, created_at
	`, postID, question).Scan(&poll.ID, &poll.CreatedAt); err != nil {
		return nil, err
	}
	for i, lbl := range cleaned {
		var opt model.PollOption
		opt.PollID = poll.ID
		opt.Label = lbl
		opt.SortOrder = i + 1
		if err := tx.QueryRow(ctx, `
			INSERT INTO poll_options (poll_id, label, sort_order)
			VALUES ($1, $2, $3)
			RETURNING id
		`, poll.ID, lbl, opt.SortOrder).Scan(&opt.ID); err != nil {
			return nil, err
		}
		poll.Options = append(poll.Options, opt)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return poll, nil
}

func (s *PostgresStore) GetPollByPost(ctx context.Context, postID, viewerID int64) (*model.Poll, error) {
	var poll model.Poll
	err := s.pool.QueryRow(ctx, `
		SELECT id, post_id, question, closes_at, created_at
		FROM polls WHERE post_id = $1
	`, postID).Scan(&poll.ID, &poll.PostID, &poll.Question, &poll.ClosesAt, &poll.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if viewerID > 0 {
		_ = s.pool.QueryRow(ctx, `SELECT option_id FROM poll_votes WHERE poll_id = $1 AND user_id = $2`, poll.ID, viewerID).Scan(&poll.ViewerOptionID)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, poll_id, label, vote_count, sort_order
		FROM poll_options
		WHERE poll_id = $1
		ORDER BY sort_order ASC, id ASC
	`, poll.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var o model.PollOption
		if err := rows.Scan(&o.ID, &o.PollID, &o.Label, &o.VoteCount, &o.SortOrder); err != nil {
			return nil, err
		}
		poll.TotalVotes += o.VoteCount
		poll.Options = append(poll.Options, o)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if poll.TotalVotes > 0 {
		for i := range poll.Options {
			poll.Options[i].Percent = (poll.Options[i].VoteCount * 100) / poll.TotalVotes
		}
	}
	return &poll, nil
}

func (s *PostgresStore) VotePoll(ctx context.Context, pollID, optionID, userID int64) (*model.Poll, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var postID int64
	if err := tx.QueryRow(ctx, `
		SELECT p.post_id
		FROM polls p
		JOIN poll_options o ON o.poll_id = p.id
		WHERE p.id = $1 AND o.id = $2
	`, pollID, optionID).Scan(&postID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO poll_votes (poll_id, option_id, user_id)
		VALUES ($1, $2, $3)
		ON CONFLICT (poll_id, user_id) DO UPDATE SET option_id = EXCLUDED.option_id, created_at = NOW()
	`, pollID, optionID, userID); err != nil {
		return nil, err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE poll_options o
		SET vote_count = (SELECT COUNT(*) FROM poll_votes v WHERE v.option_id = o.id)
		WHERE o.poll_id = $1
	`, pollID); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.GetPollByPost(ctx, postID, userID)
}

func (s *PostgresStore) CreateReport(ctx context.Context, rep *model.Report) error {
	if rep.TargetType != "post" && rep.TargetType != "comment" {
		return ErrForbidden
	}
	plainDetail := strings.TrimSpace(rep.Detail)
	encDetail, err := s.enc(plainDetail)
	if err != nil {
		return err
	}
	err = s.pool.QueryRow(ctx, `
		INSERT INTO reports (reporter_id, target_type, target_id, reason, detail)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, status, created_at
	`, rep.ReporterID, rep.TargetType, rep.TargetID, strings.TrimSpace(rep.Reason), encDetail).
		Scan(&rep.ID, &rep.Status, &rep.CreatedAt)
	if err != nil {
		return err
	}
	rep.Detail = plainDetail
	return nil
}

func (s *PostgresStore) ListOpenReports(ctx context.Context, limit int) ([]model.Report, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.pool.Query(ctx, `
		SELECT r.id, r.reporter_id, u.username, r.target_type, r.target_id,
		       r.reason, r.detail, r.status, r.resolved_by, r.resolved_at, r.created_at
		FROM reports r
		JOIN users u ON u.id = r.reporter_id
		WHERE r.status = 'open'
		ORDER BY r.created_at DESC, r.id DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Report
	for rows.Next() {
		var r model.Report
		if err := rows.Scan(&r.ID, &r.ReporterID, &r.ReporterUsername, &r.TargetType, &r.TargetID, &r.Reason, &r.Detail, &r.Status, &r.ResolvedBy, &r.ResolvedAt, &r.CreatedAt); err != nil {
			return nil, err
		}
		if r.Detail, err = s.dec(r.Detail); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PostgresStore) ResolveReport(ctx context.Context, reportID, resolverID int64, status string) error {
	if status != "resolved" && status != "dismissed" {
		return ErrForbidden
	}
	ct, err := s.pool.Exec(ctx, `
		UPDATE reports
		SET status = $2, resolved_by = $3, resolved_at = NOW()
		WHERE id = $1
	`, reportID, status, resolverID)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
