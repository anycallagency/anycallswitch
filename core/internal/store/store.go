// Package store opens MariaDB, applies migrations and creates the first admin.
package store

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"
)

// Default first login. The panel forces a new password on first sign-in.
const (
	DefaultAdminUser     = "root"
	DefaultAdminPassword = "anycallagency"
)

func Open(dsn string) (*sql.DB, error) {
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return nil, fmt.Errorf("database address: %w", err)
	}
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	if cfg.Params == nil {
		cfg.Params = map[string]string{}
	}
	cfg.Params["time_zone"] = "'+00:00'"
	cfg.Params["sql_mode"] = "'STRICT_ALL_TABLES,NO_ENGINE_SUBSTITUTION'"
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, err
	}
	// small server: few connections, recycled often
	db.SetMaxOpenConns(12)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(5 * time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("cannot reach the database: %w", err)
	}
	return db, nil
}

// Migrate applies NNN_name.sql files that have not run yet, in order.
func Migrate(ctx context.Context, db *sql.DB, files fs.FS) ([]string, error) {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INT PRIMARY KEY, applied_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP) ENGINE=InnoDB`); err != nil {
		return nil, err
	}
	done := map[int]bool{}
	rows, err := db.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var v int
		rows.Scan(&v)
		done[v] = true
	}
	rows.Close()

	names, err := fs.Glob(files, "*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	var applied []string
	for _, name := range names {
		num, _, _ := strings.Cut(name, "_")
		v, err := strconv.Atoi(num)
		if err != nil {
			return applied, fmt.Errorf("migration %s: name must start with a number", name)
		}
		if done[v] {
			continue
		}
		body, err := fs.ReadFile(files, name)
		if err != nil {
			return applied, err
		}
		for i, stmt := range splitSQL(string(body)) {
			if _, err := db.ExecContext(ctx, stmt); err != nil {
				return applied, fmt.Errorf("migration %s statement %d: %w", name, i+1, err)
			}
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO schema_migrations (version) VALUES (?)`, v); err != nil {
			return applied, err
		}
		applied = append(applied, name)
	}
	return applied, nil
}

// splitSQL drops "--" comment lines and splits on ";" at line ends.
func splitSQL(body string) []string {
	var out []string
	var cur strings.Builder
	for _, line := range strings.Split(body, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "--") {
			continue
		}
		cur.WriteString(line)
		cur.WriteString("\n")
		if strings.HasSuffix(t, ";") {
			s := strings.TrimSpace(cur.String())
			out = append(out, strings.TrimSuffix(s, ";"))
			cur.Reset()
		}
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		out = append(out, s)
	}
	return out
}

// EnsureAdmin creates root/anycallagency when there are no admins at all.
func EnsureAdmin(ctx context.Context, db *sql.DB) (bool, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM admin_users`).Scan(&n); err != nil {
		return false, err
	}
	if n > 0 {
		return false, nil
	}
	return true, SetAdminPassword(ctx, db, DefaultAdminUser, DefaultAdminPassword, true)
}

// SetAdminPassword creates or resets an admin. mustChange forces a new password at next login.
func SetAdminPassword(ctx context.Context, db *sql.DB, user, password string, mustChange bool) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return err
	}
	mc := 0
	if mustChange {
		mc = 1
	}
	_, err = db.ExecContext(ctx, `INSERT INTO admin_users (username, password_hash, role, must_change_password)
		VALUES (?, ?, 'admin', ?)
		ON DUPLICATE KEY UPDATE password_hash=VALUES(password_hash), must_change_password=VALUES(must_change_password), status='active'`,
		user, string(hash), mc)
	if err == nil {
		db.ExecContext(ctx, `DELETE s FROM sessions s JOIN admin_users a ON a.id=s.user_id WHERE a.username=?`, user)
	}
	return err
}

// Querier is the database or a transaction. Code that runs inside a transaction must ask that
// transaction: a second connection may never come when all others wait for one as well.
type Querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Settings reads the settings table into a map.
func Settings(ctx context.Context, db Querier) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT k, v FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// KeepCustomerIDs makes sure a new customer never gets the id of a deleted one: the money and call history of a
// deleted customer still points at that id. The database remembers the last id by itself, except after a
// restore that sets its counter back.
func KeepCustomerIDs(ctx context.Context, db *sql.DB) error {
	var used, next int64
	if err := db.QueryRowContext(ctx, `SELECT GREATEST(
			COALESCE((SELECT MAX(id) FROM customers),0), COALESCE((SELECT MAX(id) FROM deleted_customers),0),
			COALESCE((SELECT MAX(customer_id) FROM ledger),0), COALESCE((SELECT MAX(customer_id) FROM payments),0),
			COALESCE((SELECT MAX(customer_id) FROM did_orders),0), COALESCE((SELECT MAX(customer_id) FROM cdrs),0)),
		COALESCE((SELECT AUTO_INCREMENT FROM information_schema.TABLES WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='customers'),1)`).
		Scan(&used, &next); err != nil {
		return err
	}
	if next > used {
		return nil // never lower it
	}
	_, err := db.ExecContext(ctx, fmt.Sprintf(`ALTER TABLE customers AUTO_INCREMENT=%d`, used+1))
	return err
}
