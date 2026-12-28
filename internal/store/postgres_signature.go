package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/LC-crypto-max/agora/internal/model"
)

func (s *PostgresStore) SyncPostLinks(ctx context.Context, sourcePostID int64, targetIDs []int64, titleQueries []string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `DELETE FROM post_links WHERE source_post_id = $1`, sourcePostID); err != nil {
		return err
	}

	resolved := make(map[int64]string)
	for _, id := range targetIDs {
		if id <= 0 || id == sourcePostID {
			continue
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts WHERE id = $1)`, id).Scan(&exists); err == nil && exists {
			resolved[id] = fmt.Sprintf("引用 #%d", id)
		}
	}
	if len(titleQueries) > 0 {
		if s.EncryptionEnabled() {
			type titleCandidate struct {
				id    int64
				title string
			}
			var cands []titleCandidate
			cRows, cErr := tx.Query(ctx, `
				SELECT id, title FROM posts
				WHERE id <> $1
				ORDER BY is_featured DESC, like_count DESC, id ASC
				LIMIT 500
			`, sourcePostID)
			if cErr == nil {
				for cRows.Next() {
					var cid int64
					var ctitle string
					if cRows.Scan(&cid, &ctitle) == nil {
						if plain, dErr := s.dec(ctitle); dErr == nil {
							cands = append(cands, titleCandidate{id: cid, title: strings.ToLower(plain)})
						}
					}
				}
				cRows.Close()
			}
			for _, q := range titleQueries {
				q = strings.TrimSpace(q)
				if q == "" {
					continue
				}
				ql := strings.ToLower(q)
				for _, cand := range cands {
					if strings.Contains(cand.title, ql) {
						if _, ok := resolved[cand.id]; !ok {
							resolved[cand.id] = "双链 [[" + q + "]]"
						}
						break
					}
				}
			}
		} else {
			for _, q := range titleQueries {
				q = strings.TrimSpace(q)
				if q == "" {
					continue
				}
				var tid int64
				err := tx.QueryRow(ctx, `
					SELECT id FROM posts
					WHERE id <> $1 AND title ILIKE $2
					ORDER BY is_featured DESC, like_count DESC, id ASC
					LIMIT 1
				`, sourcePostID, "%"+escapeLike(q)+"%").Scan(&tid)
				if err == nil && tid > 0 {
					if _, ok := resolved[tid]; !ok {
						resolved[tid] = "双链 [[" + q + "]]"
					}
				}
			}
		}
	}

	for tid, ctxNote := range resolved {
		if _, err := tx.Exec(ctx, `
			INSERT INTO post_links (source_post_id, target_post_id, context)
			VALUES ($1, $2, $3)
			ON CONFLICT (source_post_id, target_post_id) DO NOTHING
		`, sourcePostID, tid, ctxNote); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) ListPostBacklinks(ctx context.Context, targetPostID int64) ([]model.PostBacklink, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT pl.source_post_id, p.title, p.post_type, c.name, u.display_name, pl.context, pl.created_at
		FROM post_links pl
		JOIN posts p ON p.id = pl.source_post_id
		JOIN categories c ON c.id = p.category_id
		JOIN users u ON u.id = p.author_id
		WHERE pl.target_post_id = $1
		ORDER BY pl.created_at DESC
		LIMIT 20
	`, targetPostID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.PostBacklink
	for rows.Next() {
		var b model.PostBacklink
		if err := rows.Scan(&b.SourcePostID, &b.SourceTitle, &b.SourcePostType, &b.CategoryName, &b.AuthorDisplayName, &b.Context, &b.CreatedAt); err != nil {
			return nil, err
		}
		if b.SourceTitle, err = s.dec(b.SourceTitle); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetKnowledgeGraph(ctx context.Context, limit int) (model.KnowledgeGraph, error) {
	if limit <= 0 || limit > 120 {
		limit = 60
	}
	var graph model.KnowledgeGraph
	rows, err := s.pool.Query(ctx, `
		SELECT p.id, p.title, p.post_type, c.slug, c.name, p.tags, p.series_name,
		       (1 + p.like_count + p.comment_count + p.reaction_count) AS weight
		FROM posts p
		JOIN categories c ON c.id = p.category_id
		ORDER BY p.is_featured DESC, p.last_activity_at DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return graph, err
	}
	defer rows.Close()

	postSet := make(map[int64]bool)
	tagNodes := make(map[string]*model.GraphNode)
	seriesPrev := make(map[string]int64)

	for rows.Next() {
		var id int64
		var title, pt, cslug, cname, series string
		var tags []string
		var weight int
		if err := rows.Scan(&id, &title, &pt, &cslug, &cname, &tags, &series, &weight); err != nil {
			return graph, err
		}
		if title, err = s.dec(title); err != nil {
			return graph, err
		}
		postSet[id] = true
		pid := fmt.Sprintf("post:%d", id)
		graph.Nodes = append(graph.Nodes, model.GraphNode{
			ID:           pid,
			PostID:       id,
			Label:        title,
			Kind:         pt,
			CategorySlug: cslug,
			CategoryName: cname,
			Weight:       weight,
			URL:          fmt.Sprintf("/posts/%d", id),
		})
		for _, t := range tags {
			t = strings.ToLower(strings.TrimSpace(t))
			if t == "" {
				continue
			}
			tid := "tag:" + t
			if tn, ok := tagNodes[tid]; ok {
				tn.Weight++
			} else {
				tagNodes[tid] = &model.GraphNode{
					ID:     tid,
					Label:  "#" + t,
					Kind:   "tag",
					Weight: 1,
					URL:    "/?tag=" + t,
				}
			}
			graph.Edges = append(graph.Edges, model.GraphEdge{Source: pid, Target: tid, Kind: "tag"})
		}
		if series != "" {
			if prevID, ok := seriesPrev[series]; ok {
				graph.Edges = append(graph.Edges, model.GraphEdge{
					Source: fmt.Sprintf("post:%d", prevID),
					Target: pid,
					Kind:   "series",
				})
			}
			seriesPrev[series] = id
		}
	}
	if err := rows.Err(); err != nil {
		return graph, err
	}

	for _, tn := range tagNodes {
		// Include tags connected to at least 1 post (keep graph informative & clean)
		graph.Nodes = append(graph.Nodes, *tn)
	}

	// Add explicit bidirectional [[wikilink]] edges
	lrows, err := s.pool.Query(ctx, `SELECT source_post_id, target_post_id FROM post_links LIMIT 200`)
	if err == nil {
		defer lrows.Close()
		for lrows.Next() {
			var src, dst int64
			if err := lrows.Scan(&src, &dst); err == nil && postSet[src] && postSet[dst] {
				graph.Edges = append(graph.Edges, model.GraphEdge{
					Source: fmt.Sprintf("post:%d", src),
					Target: fmt.Sprintf("post:%d", dst),
					Kind:   "wikilink",
				})
			}
		}
	}
	return graph, nil
}

func (s *PostgresStore) ListParagraphAnnotations(ctx context.Context, postID int64) ([]model.ParagraphAnnotation, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT a.id, a.post_id, a.paragraph_key, a.quote_text, a.author_id,
		       u.username, u.display_name, u.xp, a.body, a.created_at
		FROM paragraph_annotations a
		JOIN users u ON u.id = a.author_id
		WHERE a.post_id = $1
		ORDER BY a.created_at ASC, a.id ASC
	`, postID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.ParagraphAnnotation
	for rows.Next() {
		var a model.ParagraphAnnotation
		if err := rows.Scan(&a.ID, &a.PostID, &a.ParagraphKey, &a.QuoteText, &a.AuthorID, &a.AuthorUsername, &a.AuthorDisplayName, &a.AuthorXP, &a.Body, &a.CreatedAt); err != nil {
			return nil, err
		}
		if a.QuoteText, err = s.dec(a.QuoteText); err != nil {
			return nil, err
		}
		if a.Body, err = s.dec(a.Body); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *PostgresStore) CreateParagraphAnnotation(ctx context.Context, ann *model.ParagraphAnnotation) error {
	plainQuote := strings.TrimSpace(ann.QuoteText)
	plainBody := strings.TrimSpace(ann.Body)
	encQuote, err := s.enc(plainQuote)
	if err != nil {
		return err
	}
	encBody, err := s.enc(plainBody)
	if err != nil {
		return err
	}
	err = s.pool.QueryRow(ctx, `
		INSERT INTO paragraph_annotations (post_id, paragraph_key, quote_text, author_id, body)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, created_at
	`, ann.PostID, strings.TrimSpace(ann.ParagraphKey), encQuote, ann.AuthorID, encBody).
		Scan(&ann.ID, &ann.CreatedAt)
	if err != nil {
		return err
	}
	ann.QuoteText = plainQuote
	ann.Body = plainBody
	return nil
}

func (s *PostgresStore) DeleteParagraphAnnotation(ctx context.Context, annID, actorID int64, isAdmin bool) error {
	var authorID int64
	if err := s.pool.QueryRow(ctx, `SELECT author_id FROM paragraph_annotations WHERE id = $1`, annID).Scan(&authorID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if authorID != actorID && !isAdmin {
		return ErrForbidden
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM paragraph_annotations WHERE id = $1`, annID)
	return err
}

func (s *PostgresStore) StakePostBounty(ctx context.Context, userID, postID int64, bountyXP int) error {
	if bountyXP <= 0 {
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var curXP int
	if err := tx.QueryRow(ctx, `SELECT xp FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&curXP); err != nil {
		return err
	}
	if curXP < bountyXP {
		return ErrForbidden
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET xp = xp - $2, updated_at = NOW() WHERE id = $1`, userID, bountyXP); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE posts SET bounty_xp = $2, bounty_awarded = FALSE WHERE id = $1`, postID, bountyXP); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) AwardPostBounty(ctx context.Context, postID, solverID int64) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var bountyXP int
	var awarded bool
	var authorID int64
	err = tx.QueryRow(ctx, `SELECT bounty_xp, bounty_awarded, author_id FROM posts WHERE id = $1 FOR UPDATE`, postID).
		Scan(&bountyXP, &awarded, &authorID)
	if err != nil {
		return 0, err
	}
	if bountyXP <= 0 || awarded || solverID == authorID {
		return 0, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE posts SET bounty_awarded = TRUE WHERE id = $1`, postID); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET xp = xp + $2, updated_at = NOW() WHERE id = $1`, solverID, bountyXP); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return bountyXP, nil
}
