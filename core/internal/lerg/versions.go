package lerg

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"anycall-switch/internal/clock"
)

// ---------------------------------------------------------------- surcharge versions

// execer is a *sql.DB or a *sql.Tx.
type execer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// NewVersion makes the next draft version of an annexe. With copyLive it starts with the rules of the live version.
func NewVersion(ctx context.Context, db execer, annex int64, note, by string, copyLive bool) (int64, error) {
	var x int
	if err := db.QueryRowContext(ctx, `SELECT 1 FROM surcharge_annexes WHERE id=? FOR UPDATE`, annex).Scan(&x); err != nil {
		return 0, errors.New("that annexe does not exist")
	}
	var next int
	db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version),0)+1 FROM surcharge_versions WHERE annex_id=?`, annex).Scan(&next)
	res, err := db.ExecContext(ctx, `INSERT INTO surcharge_versions (annex_id, version, state, note, created_by) VALUES (?,?,'draft',?,?)`, annex, next, trim(note, 255), trim(by, 64))
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	if copyLive {
		if err := copyRules(ctx, db, LiveVersion(ctx, db, annex), id); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// CopyVersion makes a new draft holding the rules of version from (Duplicate on the Surcharges screen).
func CopyVersion(ctx context.Context, db execer, from int64, by string) (int64, error) {
	var annex int64
	var n int
	if err := db.QueryRowContext(ctx, `SELECT annex_id, version FROM surcharge_versions WHERE id=?`, from).Scan(&annex, &n); err != nil {
		return 0, errors.New("that version does not exist")
	}
	id, err := NewVersion(ctx, db, annex, "Copy of version "+itoa(n), by, false)
	if err != nil {
		return 0, err
	}
	return id, copyRules(ctx, db, from, id)
}

func copyRules(ctx context.Context, db execer, from, to int64) error {
	if from == 0 {
		return nil
	}
	_, err := db.ExecContext(ctx, `INSERT INTO surcharges (annex_id, version_id, name, kind, mode, amount, priority, origin_cc, dest_cc, dest_prefix, npa, nxx,
		jurisdiction, billing_type, effective_from, effective_to, status)
		SELECT annex_id, ?, name, kind, mode, amount, priority, origin_cc, dest_cc, dest_prefix, npa, nxx, jurisdiction, billing_type, effective_from, effective_to, status
		FROM surcharges WHERE version_id=?`, to, from)
	return err
}

// LiveVersion is the published version of an annexe (0: none).
func LiveVersion(ctx context.Context, db execer, annex int64) int64 {
	var id int64
	db.QueryRowContext(ctx, `SELECT id FROM surcharge_versions WHERE annex_id=? AND state='published' ORDER BY version DESC LIMIT 1`, annex).Scan(&id)
	return id
}

// Publish makes a draft the live version; the version that was live is retired. A published version is never edited.
func Publish(ctx context.Context, db execer, id int64, by string) error {
	var annex int64
	var state string
	if err := db.QueryRowContext(ctx, `SELECT annex_id, state FROM surcharge_versions WHERE id=? FOR UPDATE`, id).Scan(&annex, &state); err != nil {
		return errors.New("that version does not exist")
	}
	if state != "draft" {
		return errors.New("only a draft can be published")
	}
	if _, err := db.ExecContext(ctx, `UPDATE surcharge_versions SET state='retired' WHERE annex_id=? AND state='published'`, annex); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `UPDATE surcharge_versions SET state='published', published_at=NOW(), published_by=? WHERE id=?`, trim(by, 64), id); err != nil {
		return err
	}
	Invalidate()
	return nil
}

// dropVersion removes a version an import made. When it was live, the newest retired version goes live again.
func dropVersion(ctx context.Context, db *sql.DB, id int64, by string) error {
	var annex int64
	var state string
	if db.QueryRowContext(ctx, `SELECT annex_id, state FROM surcharge_versions WHERE id=?`, id).Scan(&annex, &state) != nil {
		return nil
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM surcharge_versions WHERE id=?`, id); err != nil {
		return err
	}
	if state == "published" {
		_, err := db.ExecContext(ctx, `UPDATE surcharge_versions SET state='published', published_at=NOW(), published_by=? WHERE annex_id=? AND state='retired'
			ORDER BY version DESC LIMIT 1`, trim(by, 64), annex)
		return err
	}
	return nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

// ---------------------------------------------------------------- dated rates

// DatedStatus is the status a dated rate should have now: scheduled before its start, expired from its end date.
func DatedStatus(from, to string, now time.Time) string {
	day := clock.Day(now)
	switch {
	case from != "" && from > day:
		return "scheduled"
	case to != "" && to <= day:
		return "expired"
	}
	return "active"
}

// SweepDated starts scheduled rates whose day has come and stops active rates whose end date passed.
// A disabled rate is never touched. It returns how many rows changed.
func SweepDated(ctx context.Context, db *sql.DB) (int64, error) {
	var n int64
	today := clock.SQLToday()
	for _, t := range []string{"rates", "npanxx_rates"} {
		for _, q := range []string{
			`UPDATE ` + t + ` SET status='active' WHERE status='scheduled' AND effective_from<=` + today + ` AND (effective_to IS NULL OR effective_to>` + today + `)`,
			`UPDATE ` + t + ` SET status='expired' WHERE status IN ('active','scheduled') AND effective_to IS NOT NULL AND effective_to<=` + today + ``,
			`UPDATE ` + t + ` SET status='scheduled' WHERE status='active' AND effective_from IS NOT NULL AND effective_from>` + today + ``,
		} {
			res, err := db.ExecContext(ctx, q)
			if err != nil {
				return n, err
			}
			c, _ := res.RowsAffected()
			n += c
		}
	}
	if n > 0 {
		Invalidate()
	}
	return n, nil
}

// ---------------------------------------------------------------- worker heartbeat

// SetWorkerSeen records that the background import worker ran (once a minute from the job runner).
func SetWorkerSeen(ctx context.Context, db *sql.DB, now time.Time) {
	db.ExecContext(ctx, `INSERT INTO settings (k, v) VALUES ('rates_worker_seen', ?) ON DUPLICATE KEY UPDATE v=VALUES(v)`, now.Format(time.RFC3339))
}

// WorkerSeen is when the worker last ran (zero: never).
func WorkerSeen(ctx context.Context, db *sql.DB) time.Time {
	var v string
	db.QueryRowContext(ctx, `SELECT v FROM settings WHERE k='rates_worker_seen'`).Scan(&v)
	t, _ := time.Parse(time.RFC3339, v)
	return t
}
