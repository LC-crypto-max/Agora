package store

import (
	"context"
	"strings"

	"github.com/LC-crypto-max/agora/internal/model"
)

func (s *PostgresStore) GetUserByIdentity(ctx context.Context, provider, providerUserID string) (*model.User, error) {
	return s.scanUser(s.pool.QueryRow(ctx, `
		SELECT u.id, u.username, u.email, u.email_verified, u.email_verified_at, u.display_name, u.bio, u.role, u.is_banned, u.banned_reason, u.banned_at,
		       u.password_hash, u.xp, u.checkin_streak, u.last_checkin_date, u.trust_level, u.created_at, u.updated_at,
		       0, 0
		FROM user_identities ui
		JOIN users u ON u.id = ui.user_id
		WHERE ui.provider = $1 AND ui.provider_user_id = $2
	`, strings.ToLower(strings.TrimSpace(provider)), strings.TrimSpace(providerUserID)))
}

func (s *PostgresStore) ListUserIdentities(ctx context.Context, userID int64) ([]model.UserIdentity, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, provider, provider_user_id, provider_username, provider_email, avatar_url, created_at, updated_at
		FROM user_identities
		WHERE user_id = $1
		ORDER BY created_at ASC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.UserIdentity
	for rows.Next() {
		var ui model.UserIdentity
		if err := rows.Scan(&ui.ID, &ui.UserID, &ui.Provider, &ui.ProviderUserID, &ui.ProviderUsername, &ui.ProviderEmail, &ui.AvatarURL, &ui.CreatedAt, &ui.UpdatedAt); err != nil {
			return nil, err
		}
		if ui.ProviderEmail, err = s.dec(ui.ProviderEmail); err != nil {
			return nil, err
		}
		out = append(out, ui)
	}
	return out, rows.Err()
}

func (s *PostgresStore) UpsertUserIdentity(ctx context.Context, ident *model.UserIdentity) error {
	plainEmail := strings.TrimSpace(ident.ProviderEmail)
	encEmail, err := s.enc(plainEmail)
	if err != nil {
		return err
	}
	err = s.pool.QueryRow(ctx, `
		INSERT INTO user_identities (user_id, provider, provider_user_id, provider_username, provider_email, avatar_url)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (user_id, provider) DO UPDATE
		SET provider_user_id = EXCLUDED.provider_user_id,
		    provider_username = EXCLUDED.provider_username,
		    provider_email = EXCLUDED.provider_email,
		    avatar_url = EXCLUDED.avatar_url,
		    updated_at = NOW()
		RETURNING id, created_at, updated_at
	`, ident.UserID, strings.ToLower(strings.TrimSpace(ident.Provider)), strings.TrimSpace(ident.ProviderUserID),
		strings.TrimSpace(ident.ProviderUsername), encEmail, strings.TrimSpace(ident.AvatarURL)).
		Scan(&ident.ID, &ident.CreatedAt, &ident.UpdatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return ErrConflict
		}
		return err
	}
	ident.ProviderEmail = plainEmail
	return nil
}

func (s *PostgresStore) DeleteUserIdentity(ctx context.Context, userID int64, provider string) error {
	ct, err := s.pool.Exec(ctx, `
		DELETE FROM user_identities
		WHERE user_id = $1 AND provider = $2
	`, userID, strings.ToLower(strings.TrimSpace(provider)))
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
