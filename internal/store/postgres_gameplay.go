package store

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/LC-crypto-max/agora/internal/model"
)

func (s *PostgresStore) ListHotTags(ctx context.Context, limit int) ([]model.TagStat, error) {
	if limit <= 0 || limit > 30 {
		limit = 14
	}
	rows, err := s.pool.Query(ctx, `
		SELECT tag, COUNT(*)::INT AS cnt
		FROM (SELECT unnest(tags) AS tag FROM posts) t
		WHERE tag <> ''
		GROUP BY tag
		ORDER BY cnt DESC, tag ASC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.TagStat
	maxCnt := 1
	for rows.Next() {
		var ts model.TagStat
		if err := rows.Scan(&ts.Tag, &ts.Count); err != nil {
			return nil, err
		}
		if ts.Count > maxCnt {
			maxCnt = ts.Count
		}
		out = append(out, ts)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		ratio := float64(out[i].Count) / float64(maxCnt)
		switch {
		case ratio >= 0.8:
			out[i].Size = 4
		case ratio >= 0.55:
			out[i].Size = 3
		case ratio >= 0.3:
			out[i].Size = 2
		default:
			out[i].Size = 1
		}
	}
	return out, nil
}

func (s *PostgresStore) GetUserAchievementStats(ctx context.Context, userID int64) (model.UserAchievementsStats, error) {
	var st model.UserAchievementsStats
	err := s.pool.QueryRow(ctx, `
		SELECT
			(SELECT COUNT(*) FROM posts WHERE author_id = $1),
			(SELECT COUNT(*) FROM comments WHERE author_id = $1 AND NOT is_deleted),
			COALESCE((SELECT checkin_streak FROM users WHERE id = $1), 0),
			(SELECT COUNT(*) FROM posts WHERE author_id = $1 AND is_featured),
			(SELECT COUNT(*) FROM post_links pl JOIN posts p ON p.id = pl.source_post_id WHERE p.author_id = $1),
			(SELECT COUNT(*) FROM comments WHERE author_id = $1 AND stance IN ('pro', 'con') AND NOT is_deleted),
			(SELECT COUNT(*) FROM paragraph_annotations WHERE author_id = $1),
			(SELECT COUNT(*) FROM prediction_bets WHERE user_id = $1)
	`, userID).Scan(
		&st.PostCount, &st.CommentCount, &st.CheckInStreak, &st.FeaturedCount,
		&st.WikiLinkCount, &st.DebateCount, &st.AnnotationCount, &st.PredictionCount,
	)
	return st, err
}

func (s *PostgresStore) ListLoungeMessages(ctx context.Context, limit int) ([]model.LoungeMessage, error) {
	if limit <= 0 || limit > 80 {
		limit = 35
	}
	rows, err := s.pool.Query(ctx, `
		SELECT m.id, m.author_id, u.username, u.display_name, u.xp, m.body, m.is_danmaku, m.color_tone, m.created_at
		FROM lounge_messages m
		JOIN users u ON u.id = m.author_id
		ORDER BY m.created_at DESC, m.id DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var desc []model.LoungeMessage
	for rows.Next() {
		var m model.LoungeMessage
		if err := rows.Scan(&m.ID, &m.AuthorID, &m.AuthorUsername, &m.AuthorDisplayName, &m.AuthorXP, &m.Body, &m.IsDanmaku, &m.ColorTone, &m.CreatedAt); err != nil {
			return nil, err
		}
		if m.Body, err = s.dec(m.Body); err != nil {
			return nil, err
		}
		desc = append(desc, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Reverse to chronological order for chat rendering.
	for i, j := 0, len(desc)-1; i < j; i, j = i+1, j-1 {
		desc[i], desc[j] = desc[j], desc[i]
	}
	return desc, nil
}

func (s *PostgresStore) CreateLoungeMessage(ctx context.Context, msg *model.LoungeMessage) error {
	tone := strings.TrimSpace(msg.ColorTone)
	switch tone {
	case "blue", "emerald", "amber", "pink", "violet":
	default:
		tone = "blue"
	}
	msg.ColorTone = tone
	plainBody := strings.TrimSpace(msg.Body)
	encBody, err := s.enc(plainBody)
	if err != nil {
		return err
	}
	err = s.pool.QueryRow(ctx, `
		INSERT INTO lounge_messages (author_id, body, is_danmaku, color_tone)
		VALUES ($1, $2, $3, $4)
		RETURNING id, created_at
	`, msg.AuthorID, encBody, msg.IsDanmaku, tone).Scan(&msg.ID, &msg.CreatedAt)
	if err != nil {
		return err
	}
	msg.Body = plainBody
	return nil
}

func (s *PostgresStore) ListPredictions(ctx context.Context, viewerID int64, limit int) ([]model.Prediction, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		SELECT pr.id, pr.author_id, u.username, u.display_name,
		       pr.title, pr.description, pr.yes_label, pr.no_label,
		       pr.yes_pool, pr.no_pool, pr.status, pr.closes_at, pr.resolved_at, pr.created_at,
		       (SELECT COUNT(*) FROM prediction_bets b WHERE b.prediction_id = pr.id),
		       COALESCE((SELECT SUM(amount_xp) FROM prediction_bets b WHERE b.prediction_id = pr.id AND b.user_id = $1 AND b.side = 'yes'), 0),
		       COALESCE((SELECT SUM(amount_xp) FROM prediction_bets b WHERE b.prediction_id = pr.id AND b.user_id = $1 AND b.side = 'no'), 0)
		FROM predictions pr
		JOIN users u ON u.id = pr.author_id
		ORDER BY (pr.status = 'open') DESC, (pr.yes_pool + pr.no_pool) DESC, pr.created_at DESC
		LIMIT $2
	`, viewerID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Prediction
	for rows.Next() {
		var p model.Prediction
		if err := rows.Scan(
			&p.ID, &p.AuthorID, &p.AuthorUsername, &p.AuthorDisplayName,
			&p.Title, &p.Description, &p.YesLabel, &p.NoLabel,
			&p.YesPool, &p.NoPool, &p.Status, &p.ClosesAt, &p.ResolvedAt, &p.CreatedAt,
			&p.BetCount, &p.ViewerYesXP, &p.ViewerNoXP,
		); err != nil {
			return nil, err
		}
		if p.Title, err = s.dec(p.Title); err != nil {
			return nil, err
		}
		if p.Description, err = s.dec(p.Description); err != nil {
			return nil, err
		}
		computePredictionStats(&p)
		out = append(out, p)
	}
	return out, rows.Err()
}

func computePredictionStats(p *model.Prediction) {
	p.TotalPool = p.YesPool + p.NoPool
	if p.TotalPool <= 0 {
		p.YesPercent = 50
		p.NoPercent = 50
		return
	}
	p.YesPercent = (p.YesPool * 100) / p.TotalPool
	p.NoPercent = 100 - p.YesPercent
}

func (s *PostgresStore) CreatePrediction(ctx context.Context, pred *model.Prediction) error {
	if strings.TrimSpace(pred.YesLabel) == "" {
		pred.YesLabel = "看好 / 会发生"
	}
	if strings.TrimSpace(pred.NoLabel) == "" {
		pred.NoLabel = "看空 / 不会发生"
	}
	if pred.ClosesAt.IsZero() {
		pred.ClosesAt = time.Now().Add(14 * 24 * time.Hour)
	}
	plainTitle := strings.TrimSpace(pred.Title)
	plainDesc := strings.TrimSpace(pred.Description)
	encTitle, err := s.enc(plainTitle)
	if err != nil {
		return err
	}
	encDesc, err := s.enc(plainDesc)
	if err != nil {
		return err
	}
	err = s.pool.QueryRow(ctx, `
		INSERT INTO predictions (author_id, title, description, yes_label, no_label, closes_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, status, created_at
	`, pred.AuthorID, encTitle, encDesc,
		strings.TrimSpace(pred.YesLabel), strings.TrimSpace(pred.NoLabel), pred.ClosesAt).
		Scan(&pred.ID, &pred.Status, &pred.CreatedAt)
	if err != nil {
		return err
	}
	pred.Title = plainTitle
	pred.Description = plainDesc
	return nil
}

func (s *PostgresStore) PlacePredictionBet(ctx context.Context, predictionID, userID int64, side string, amountXP int) (*model.Prediction, error) {
	if (side != "yes" && side != "no") || amountXP < 5 || amountXP > 500 {
		return nil, ErrForbidden
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status string
	var closesAt time.Time
	if err := tx.QueryRow(ctx, `SELECT status, closes_at FROM predictions WHERE id = $1 FOR UPDATE`, predictionID).Scan(&status, &closesAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if status != "open" || time.Now().After(closesAt) {
		return nil, ErrForbidden
	}

	var curXP int
	if err := tx.QueryRow(ctx, `SELECT xp FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&curXP); err != nil {
		return nil, err
	}
	if curXP < amountXP {
		return nil, ErrForbidden
	}

	if _, err := tx.Exec(ctx, `UPDATE users SET xp = xp - $2, updated_at = NOW() WHERE id = $1`, userID, amountXP); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO prediction_bets (prediction_id, user_id, side, amount_xp)
		VALUES ($1, $2, $3, $4)
	`, predictionID, userID, side, amountXP); err != nil {
		return nil, err
	}
	if side == "yes" {
		if _, err := tx.Exec(ctx, `UPDATE predictions SET yes_pool = yes_pool + $2 WHERE id = $1`, predictionID, amountXP); err != nil {
			return nil, err
		}
	} else {
		if _, err := tx.Exec(ctx, `UPDATE predictions SET no_pool = no_pool + $2 WHERE id = $1`, predictionID, amountXP); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	preds, err := s.ListPredictions(ctx, userID, 50)
	if err != nil {
		return nil, err
	}
	for i := range preds {
		if preds[i].ID == predictionID {
			return &preds[i], nil
		}
	}
	return nil, ErrNotFound
}

func (s *PostgresStore) ResolvePrediction(ctx context.Context, predictionID int64, winnerSide string) (int, error) {
	if winnerSide != "yes" && winnerSide != "no" {
		return 0, ErrForbidden
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status string
	var yesPool, noPool int
	if err := tx.QueryRow(ctx, `SELECT status, yes_pool, no_pool FROM predictions WHERE id = $1 FOR UPDATE`, predictionID).Scan(&status, &yesPool, &noPool); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, err
	}
	if status != "open" {
		return 0, ErrConflict
	}

	nextStatus := "resolved_yes"
	winPool := yesPool
	if winnerSide == "no" {
		nextStatus = "resolved_no"
		winPool = noPool
	}
	totalPool := yesPool + noPool

	if _, err := tx.Exec(ctx, `UPDATE predictions SET status = $2, resolved_at = NOW() WHERE id = $1`, predictionID, nextStatus); err != nil {
		return 0, err
	}

	winnersPaid := 0
	if winPool > 0 && totalPool > 0 {
		rows, err := tx.Query(ctx, `
			SELECT id, user_id, amount_xp
			FROM prediction_bets
			WHERE prediction_id = $1 AND side = $2
		`, predictionID, winnerSide)
		if err != nil {
			return 0, err
		}
		type winBet struct {
			id, userID int64
			amount     int
		}
		var bets []winBet
		for rows.Next() {
			var b winBet
			if err := rows.Scan(&b.id, &b.userID, &b.amount); err != nil {
				rows.Close()
				return 0, err
			}
			bets = append(bets, b)
		}
		rows.Close()

		for _, b := range bets {
			payout := int(math.Round((float64(b.amount) / float64(winPool)) * float64(totalPool)))
			if payout < b.amount {
				payout = b.amount
			}
			if _, err := tx.Exec(ctx, `UPDATE prediction_bets SET payout_xp = $2 WHERE id = $1`, b.id, payout); err != nil {
				return 0, err
			}
			if _, err := tx.Exec(ctx, `UPDATE users SET xp = xp + $2, updated_at = NOW() WHERE id = $1`, b.userID, payout); err != nil {
				return 0, err
			}
			winnersPaid++
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return winnersPaid, nil
}

func (s *PostgresStore) ListTimeCapsules(ctx context.Context, viewerID int64, limit int) ([]model.TimeCapsule, error) {
	if limit <= 0 || limit > 50 {
		limit = 24
	}
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.author_id, u.username, u.display_name, u.xp,
		       c.title, c.body, c.unlock_at, c.witness_count,
		       EXISTS (SELECT 1 FROM capsule_witnesses w WHERE w.capsule_id = c.id AND w.user_id = $1),
		       c.created_at
		FROM time_capsules c
		JOIN users u ON u.id = c.author_id
		ORDER BY (c.unlock_at <= NOW()) DESC, c.unlock_at ASC, c.created_at DESC
		LIMIT $2
	`, viewerID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	now := time.Now()
	var out []model.TimeCapsule
	for rows.Next() {
		var c model.TimeCapsule
		if err := rows.Scan(
			&c.ID, &c.AuthorID, &c.AuthorUsername, &c.AuthorDisplayName, &c.AuthorXP,
			&c.Title, &c.Body, &c.UnlockAt, &c.WitnessCount, &c.WitnessedByViewer, &c.CreatedAt,
		); err != nil {
			return nil, err
		}
		if c.Title, err = s.dec(c.Title); err != nil {
			return nil, err
		}
		if !now.Before(c.UnlockAt) {
			c.IsUnlocked = true
			if c.Body, err = s.dec(c.Body); err != nil {
				return nil, err
			}
		} else {
			c.DaysRemaining = int(math.Ceil(c.UnlockAt.Sub(now).Hours() / 24.0))
			c.Body = "" // Never leak sealed capsule contents before unlock date!
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *PostgresStore) CreateTimeCapsule(ctx context.Context, cap *model.TimeCapsule) error {
	plainTitle := strings.TrimSpace(cap.Title)
	plainBody := strings.TrimSpace(cap.Body)
	encTitle, err := s.enc(plainTitle)
	if err != nil {
		return err
	}
	encBody, err := s.enc(plainBody)
	if err != nil {
		return err
	}
	err = s.pool.QueryRow(ctx, `
		INSERT INTO time_capsules (author_id, title, body, unlock_at)
		VALUES ($1, $2, $3, $4)
		RETURNING id, created_at
	`, cap.AuthorID, encTitle, encBody, cap.UnlockAt).
		Scan(&cap.ID, &cap.CreatedAt)
	if err != nil {
		return err
	}
	cap.Title = plainTitle
	cap.Body = plainBody
	return nil
}

func (s *PostgresStore) ToggleCapsuleWitness(ctx context.Context, capsuleID, userID int64) (bool, int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM time_capsules WHERE id = $1)`, capsuleID).Scan(&exists); err != nil {
		return false, 0, err
	}
	if !exists {
		return false, 0, ErrNotFound
	}
	ct, err := tx.Exec(ctx, `DELETE FROM capsule_witnesses WHERE capsule_id = $1 AND user_id = $2`, capsuleID, userID)
	if err != nil {
		return false, 0, err
	}
	witnessed := false
	if ct.RowsAffected() == 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO capsule_witnesses (capsule_id, user_id) VALUES ($1, $2)`, capsuleID, userID); err != nil {
			return false, 0, err
		}
		witnessed = true
	}
	var count int
	if err := tx.QueryRow(ctx, `
		UPDATE time_capsules
		SET witness_count = (SELECT COUNT(*) FROM capsule_witnesses WHERE capsule_id = $1)
		WHERE id = $1
		RETURNING witness_count
	`, capsuleID).Scan(&count); err != nil {
		return false, 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, 0, err
	}
	return witnessed, count, nil
}
