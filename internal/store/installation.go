package store

import (
	"context"
	"errors"
	"strings"
)

// Prepare binds a database to one environment, preserving the contents of existing categories.
func (s *PostgresStore) Prepare(ctx context.Context, production bool) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `LOCK TABLE forum_installation IN EXCLUSIVE MODE`); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO forum_installation(production)
    SELECT $1::boolean WHERE NOT $1 OR NOT EXISTS (SELECT 1 FROM users)
    ON CONFLICT DO NOTHING`, production); err != nil {
		return err
	}
	var matches bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM forum_installation WHERE production=$1)`, production).Scan(&matches); err != nil {
		return err
	}
	if !matches {
		return errors.New("数据库环境不匹配，首次生产部署请使用独立空库，禁止混用演示账号")
	}
	for _, c := range defaultCategories {
		if _, err = tx.Exec(ctx, `INSERT INTO categories(slug,name,description,sort_order) VALUES($1,$2,$3,$4) ON CONFLICT (slug) DO NOTHING`, c.slug, c.name, c.desc, c.order); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) CheckAdmin(ctx context.Context) error {
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE role='admin')`).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return errors.New("尚无管理员，请先运行 -init-admin 和 -admin-email")
	}
	return nil
}

// BootstrapAdmin never promotes or overwrites an existing account.
func (s *PostgresStore) BootstrapAdmin(ctx context.Context, username, email, hash string) error {
	cleanUsername := strings.TrimSpace(username)
	cleanEmail := strings.ToLower(strings.TrimSpace(email))
	encEmail, err := s.enc(cleanEmail)
	if err != nil {
		return err
	}
	emailHash := s.emailBlindIndex(cleanEmail)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return err
	}
	result, err := tx.Exec(ctx, `INSERT INTO users(username,email,email_hash,display_name,role,password_hash)
    SELECT $1,$2,$3,$1,'admin',$4 WHERE NOT EXISTS (SELECT 1 FROM users WHERE role='admin')
    ON CONFLICT DO NOTHING`, cleanUsername, encEmail, emailHash, hash)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return errors.New("已有管理员或用户名、邮箱已占用，未修改任何账号")
	}
	return tx.Commit(ctx)
}
