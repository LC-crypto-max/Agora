package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/LC-crypto-max/agora/internal/model"
)

var (
	ErrInvalidCode = errors.New("验证码无效或已过期")
	ErrTooManyTry  = errors.New("验证码错误次数过多，请重新获取")
)

func (s *PostgresStore) ListBlockedWords(ctx context.Context) ([]model.BlockedWord, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, word, category, action, created_by, created_at
		FROM blocked_words
		ORDER BY created_at DESC, id DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.BlockedWord
	for rows.Next() {
		var bw model.BlockedWord
		if err := rows.Scan(&bw.ID, &bw.Word, &bw.Category, &bw.Action, &bw.CreatedBy, &bw.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, bw)
	}
	return out, rows.Err()
}

func (s *PostgresStore) AddBlockedWord(ctx context.Context, bw *model.BlockedWord) error {
	action := strings.TrimSpace(bw.Action)
	if action != "mask" {
		action = "block"
	}
	cat := strings.TrimSpace(bw.Category)
	if cat == "" {
		cat = "custom"
	}
	word := strings.TrimSpace(bw.Word)
	err := s.pool.QueryRow(ctx, `
		INSERT INTO blocked_words (word, category, action, created_by)
		VALUES ($1, $2, $3, $4)
		RETURNING id, created_at
	`, word, cat, action, bw.CreatedBy).Scan(&bw.ID, &bw.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return ErrConflict
		}
		return err
	}
	bw.Word = word
	bw.Category = cat
	bw.Action = action
	return nil
}

func (s *PostgresStore) DeleteBlockedWord(ctx context.Context, id int64) error {
	ct, err := s.pool.Exec(ctx, `DELETE FROM blocked_words WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) CreateEmailVerificationCode(ctx context.Context, rec *model.EmailVerificationCode) error {
	return s.pool.QueryRow(ctx, `
		INSERT INTO email_verification_codes (email, purpose, user_id, code_hash, expires_at)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, created_at
	`, strings.ToLower(strings.TrimSpace(rec.Email)), rec.Purpose, rec.UserID, rec.CodeHash, rec.ExpiresAt).
		Scan(&rec.ID, &rec.CreatedAt)
}

func (s *PostgresStore) LatestEmailVerificationCodeTime(ctx context.Context, email, purpose string) (time.Time, error) {
	var t time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT created_at
		FROM email_verification_codes
		WHERE LOWER(email) = LOWER($1) AND purpose = $2
		ORDER BY created_at DESC
		LIMIT 1
	`, strings.TrimSpace(email), purpose).Scan(&t)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return time.Time{}, nil
		}
		return time.Time{}, err
	}
	return t, nil
}

func (s *PostgresStore) VerifyAndConsumeEmailCode(ctx context.Context, email, purpose, codeHash string, maxAttempts int) error {
	if maxAttempts <= 0 {
		maxAttempts = 5
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var id int64
	var storedHash string
	var attempts int
	err = tx.QueryRow(ctx, `
		SELECT id, code_hash, attempts
		FROM email_verification_codes
		WHERE LOWER(email) = LOWER($1)
		  AND purpose = $2
		  AND consumed_at IS NULL
		  AND expires_at > NOW()
		ORDER BY created_at DESC, id DESC
		LIMIT 1
		FOR UPDATE
	`, strings.TrimSpace(email), purpose).Scan(&id, &storedHash, &attempts)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidCode
		}
		return err
	}

	if attempts >= maxAttempts {
		return ErrTooManyTry
	}
	if storedHash != codeHash {
		_, _ = tx.Exec(ctx, `UPDATE email_verification_codes SET attempts = attempts + 1 WHERE id = $1`, id)
		_ = tx.Commit(ctx)
		if attempts+1 >= maxAttempts {
			return ErrTooManyTry
		}
		return ErrInvalidCode
	}

	if _, err := tx.Exec(ctx, `UPDATE email_verification_codes SET consumed_at = NOW() WHERE id = $1`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) UpdateUserEmailVerified(ctx context.Context, userID int64, email string) error {
	plainEmail := strings.ToLower(strings.TrimSpace(email))
	encEmail, err := s.enc(plainEmail)
	if err != nil {
		return err
	}
	emailHash := s.emailBlindIndex(plainEmail)
	ct, err := s.pool.Exec(ctx, `
		UPDATE users
		SET email = $2, email_hash = $3, email_verified = TRUE, email_verified_at = NOW(), updated_at = NOW()
		WHERE id = $1
	`, userID, encEmail, emailHash)
	if err != nil {
		if isUniqueViolation(err) {
			return ErrConflict
		}
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) PurgeExpiredEmailCodes(ctx context.Context) (int64, error) {
	ct, err := s.pool.Exec(ctx, `DELETE FROM email_verification_codes WHERE expires_at <= NOW() OR consumed_at IS NOT NULL`)
	if err != nil {
		return 0, err
	}
	return ct.RowsAffected(), nil
}

// RevokeDemoSessions deletes active sessions of seeded demo accounts (@agora.local)
// so default demo accounts are never left signed in or counted as real online users.
func (s *PostgresStore) RevokeDemoSessions(ctx context.Context) (int64, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT s.user_id, u.email
		FROM sessions s
		JOIN users u ON u.id = s.user_id
	`)
	if err != nil {
		return 0, err
	}
	var demoIDs []int64
	for rows.Next() {
		var uid int64
		var rawEmail string
		if err := rows.Scan(&uid, &rawEmail); err != nil {
			rows.Close()
			return 0, err
		}
		plain, decErr := s.dec(rawEmail)
		if decErr != nil {
			plain = rawEmail
		}
		if strings.HasSuffix(strings.ToLower(strings.TrimSpace(plain)), "@agora.local") {
			demoIDs = append(demoIDs, uid)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(demoIDs) == 0 {
		return 0, nil
	}
	ct, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE user_id = ANY($1)`, demoIDs)
	if err != nil {
		return 0, err
	}
	return ct.RowsAffected(), nil
}
