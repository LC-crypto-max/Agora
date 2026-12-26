package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/LC-crypto-max/agora/internal/crypto"
)

// SetCipher configures transparent AES-256-GCM at-rest field encryption on PostgresStore.
// Passing nil or an empty Box disables encryption (pass-through mode for local dev).
func (s *PostgresStore) SetCipher(box *crypto.Box) {
	if box == nil {
		box = &crypto.Box{}
	}
	s.cipher = box
}

// EncryptionEnabled reports whether application-layer database encryption is active.
func (s *PostgresStore) EncryptionEnabled() bool {
	return s.cipher != nil && s.cipher.Enabled()
}

func (s *PostgresStore) enc(val string) (string, error) {
	if s.cipher == nil {
		return val, nil
	}
	return s.cipher.Encrypt(val)
}

func (s *PostgresStore) dec(val string) (string, error) {
	if s.cipher == nil {
		return val, nil
	}
	return s.cipher.Decrypt(val)
}

func (s *PostgresStore) emailBlindIndex(email string) string {
	norm := strings.ToLower(strings.TrimSpace(email))
	if norm == "" {
		return ""
	}
	if s.cipher == nil {
		return (&crypto.Box{}).BlindIndex(norm)
	}
	return s.cipher.BlindIndex(norm)
}

// EncryptExistingData idempotently encrypts all legacy plaintext rows across user & content tables
// and backfills deterministic email_hash blind indexes. Safe to re-run multiple times.
func (s *PostgresStore) EncryptExistingData(ctx context.Context) (int, error) {
	if !s.EncryptionEnabled() {
		return 0, errors.New("未配置 AGORA_DATA_KEY，无法执行存量数据加密")
	}

	updated := 0

	// 1. users (email, bio, email_hash)
	{
		rows, err := s.pool.Query(ctx, `SELECT id, email, bio, COALESCE(email_hash, '') FROM users`)
		if err != nil {
			return updated, fmt.Errorf("scan users: %w", err)
		}
		type uRow struct {
			id              int64
			email, bio, hsh string
		}
		var list []uRow
		for rows.Next() {
			var r uRow
			if err := rows.Scan(&r.id, &r.email, &r.bio, &r.hsh); err != nil {
				rows.Close()
				return updated, err
			}
			list = append(list, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return updated, err
		}
		for _, r := range list {
			plainEmail, err := s.dec(r.email)
			if err != nil {
				return updated, fmt.Errorf("decrypt user %d email: %w", r.id, err)
			}
			plainBio, err := s.dec(r.bio)
			if err != nil {
				return updated, fmt.Errorf("decrypt user %d bio: %w", r.id, err)
			}
			wantHash := s.emailBlindIndex(plainEmail)
			needUpdate := (plainEmail != "" && !s.cipher.IsEncrypted(r.email)) ||
				(plainBio != "" && !s.cipher.IsEncrypted(r.bio)) ||
				strings.TrimSpace(r.hsh) != wantHash
			if !needUpdate {
				continue
			}
			encEmail := r.email
			if plainEmail != "" && !s.cipher.IsEncrypted(r.email) {
				encEmail, err = s.enc(strings.ToLower(strings.TrimSpace(plainEmail)))
				if err != nil {
					return updated, err
				}
			}
			encBio := r.bio
			if plainBio != "" && !s.cipher.IsEncrypted(r.bio) {
				encBio, err = s.enc(plainBio)
				if err != nil {
					return updated, err
				}
			}
			if _, err := s.pool.Exec(ctx, `UPDATE users SET email = $2, bio = $3, email_hash = $4 WHERE id = $1`, r.id, encEmail, encBio, wantHash); err != nil {
				return updated, fmt.Errorf("update user %d: %w", r.id, err)
			}
			updated++
		}
	}

	// Helper for single-column encryption
	encryptSingleCol := func(table, col string) error {
		rows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT id, %s FROM %s`, col, table))
		if err != nil {
			return fmt.Errorf("scan %s: %w", table, err)
		}
		type item struct {
			id  int64
			val string
		}
		var list []item
		for rows.Next() {
			var it item
			if err := rows.Scan(&it.id, &it.val); err != nil {
				rows.Close()
				return err
			}
			if it.val != "" && !s.cipher.IsEncrypted(it.val) {
				list = append(list, it)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, it := range list {
			sealed, err := s.enc(it.val)
			if err != nil {
				return err
			}
			if _, err := s.pool.Exec(ctx, fmt.Sprintf(`UPDATE %s SET %s = $2 WHERE id = $1`, table, col), it.id, sealed); err != nil {
				return fmt.Errorf("update %s %d: %w", table, it.id, err)
			}
			updated++
		}
		return nil
	}

	// Helper for two-column encryption
	encryptTwoCols := func(table, col1, col2 string) error {
		rows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT id, %s, %s FROM %s`, col1, col2, table))
		if err != nil {
			return fmt.Errorf("scan %s: %w", table, err)
		}
		type item struct {
			id int64
			v1 string
			v2 string
		}
		var list []item
		for rows.Next() {
			var it item
			if err := rows.Scan(&it.id, &it.v1, &it.v2); err != nil {
				rows.Close()
				return err
			}
			if (it.v1 != "" && !s.cipher.IsEncrypted(it.v1)) || (it.v2 != "" && !s.cipher.IsEncrypted(it.v2)) {
				list = append(list, it)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, it := range list {
			s1, err := s.enc(it.v1)
			if err != nil {
				return err
			}
			s2, err := s.enc(it.v2)
			if err != nil {
				return err
			}
			if _, err := s.pool.Exec(ctx, fmt.Sprintf(`UPDATE %s SET %s = $2, %s = $3 WHERE id = $1`, table, col1, col2), it.id, s1, s2); err != nil {
				return fmt.Errorf("update %s %d: %w", table, it.id, err)
			}
			updated++
		}
		return nil
	}

	// 2-11. All remaining Option B content & private tables
	if err := encryptTwoCols("posts", "title", "body"); err != nil {
		return updated, err
	}
	if err := encryptSingleCol("comments", "body"); err != nil {
		return updated, err
	}
	if err := encryptTwoCols("post_revisions", "title", "body"); err != nil {
		return updated, err
	}
	if err := encryptTwoCols("paragraph_annotations", "quote_text", "body"); err != nil {
		return updated, err
	}
	if err := encryptSingleCol("lounge_messages", "body"); err != nil {
		return updated, err
	}
	if err := encryptSingleCol("notifications", "message"); err != nil {
		return updated, err
	}
	if err := encryptTwoCols("time_capsules", "title", "body"); err != nil {
		return updated, err
	}
	if err := encryptTwoCols("predictions", "title", "description"); err != nil {
		return updated, err
	}
	if err := encryptSingleCol("reports", "detail"); err != nil {
		return updated, err
	}
	if err := encryptSingleCol("user_identities", "provider_email"); err != nil {
		return updated, err
	}

	return updated, nil
}
