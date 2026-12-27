// Package jobs runs the switch's background work once a minute: alarms,
// low-balance emails, moving old call records to the archive, nightly backups
// and session clean-up.
package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/clock"
	"anycall-switch/internal/currency"
	"anycall-switch/internal/money"
	"anycall-switch/internal/notify"
	"anycall-switch/internal/store"
	"anycall-switch/internal/voicemail"
)

type Runner struct {
	DB      *sql.DB
	Notify  *notify.Sender
	Backups *Backups

	lastArchive time.Time
	lastBackup  string
	lastIVR     time.Time
}

// Run ticks once a minute until ctx ends.
func (r *Runner) Run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		r.Tick(ctx, time.Now().UTC())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Tick does one round of work. Each part is protected so one failure does not stop the rest.
func (r *Runner) Tick(ctx context.Context, now time.Time) {
	currency.Changing.Lock()
	set, err := store.Settings(ctx, r.DB)
	if err == nil {
		currency.Load(set) // another way in (a restored backup) may have changed it, and the time zone below
	}
	currency.Changing.Unlock()
	if err != nil {
		log.Printf("jobs: settings: %v", err)
		return
	}
	if err := clock.Set(set["timezone"]); err != nil {
		log.Printf("jobs: %v", err)
	}
	safe := func(name string, fn func() error) {
		defer func() {
			if p := recover(); p != nil {
				log.Printf("jobs: %s panic: %v", name, p)
			}
		}()
		if err := fn(); err != nil {
			log.Printf("jobs: %s: %v", name, err)
		}
	}
	safe("alarms", func() error { return r.Alarms(ctx, now, set) })
	safe("low balance", func() error { return r.LowBalance(ctx) })
	safe("numbers", func() error { return r.Numbers(ctx, now, set) })     // monthly number billing (numbers.go)
	safe("messaging", func() error { return r.Messaging(ctx, now, set) }) // SMS retries, eSIM order checks (messaging.go)
	safe("rates", func() error { return r.ModRates(ctx, now, set) })
	safe("security", func() error { return r.ModSecurity(ctx, now, set) })
	safe("clients", func() error { return r.ModClients(ctx, now, set) })
	safe("dialer", func() error { return r.ModDialer(ctx, now, set) })
	safe("voicemail files", func() error { return voicemail.Collect(ctx, r.DB, now) })
	safe("voicemail", func() error { return r.ModVoicemail(ctx, now, set) }) // mail, retention, unused IVR prompts (voicemail.go)
	safe("system", func() error { return r.ModSystem(ctx, now, set) })
	safe("stir", func() error { return r.ModStir(ctx, now, set) })
	safe("sessions", func() error {
		_, err := r.DB.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < UTC_TIMESTAMP()`)
		if err == nil {
			_, err = r.DB.ExecContext(ctx, `DELETE FROM portal_sessions WHERE expires_at < UTC_TIMESTAMP()`)
		}
		return err
	})
	if now.Sub(r.lastArchive) >= time.Hour {
		r.lastArchive = now
		safe("archive", func() error { return r.Archive(ctx, now, set) })
	}
	if r.Backups != nil {
		hour, _ := strconv.Atoi(set["backup_hour"])
		day := clock.Day(now)
		if backupDue(now, hour) && r.lastBackup != day {
			r.lastBackup = day
			safe("backup", func() error {
				name, err := r.Backups.Create(ctx)
				if err == nil {
					log.Printf("jobs: backup %s written", name)
					keep, _ := strconv.Atoi(set["backup_keep"])
					err = r.Backups.Prune(keep)
				}
				return err
			})
		}
	}
}

// backupDue says whether now is in the hour after the daily backup time, on the switch's own clock. On the
// day the clocks skip that hour the backup runs right after the change.
func backupDue(now time.Time, hour int) bool {
	y, m, d := now.In(clock.Loc()).Date()
	at := time.Date(y, m, d, hour, 0, 0, 0, clock.Loc())
	if first := clock.DayStart(now, 0); at.Before(first) {
		at = first // midnight itself is skipped
	}
	since := now.Sub(at)
	return since >= 0 && since < time.Hour
}

func amount(v float64) string { return currency.Text(money.FromFloat(v), currency.Code()) }

// Archive moves call records older than cdr_archive_days to cdrs_archive and
// deletes everything older than cdr_keep_days.
func (r *Runner) Archive(ctx context.Context, now time.Time, set map[string]string) error {
	archiveDays, _ := strconv.Atoi(set["cdr_archive_days"])
	keepDays, _ := strconv.Atoi(set["cdr_keep_days"])
	if archiveDays > 0 {
		cut := now.AddDate(0, 0, -archiveDays)
		for i := 0; i < 200; i++ { // at most 1M rows an hour, in small steps
			n, err := r.archiveBatch(ctx, cut)
			if err != nil || n < 5000 {
				if err != nil {
					return err
				}
				break
			}
		}
	}
	if keepDays > 0 {
		cut := now.AddDate(0, 0, -keepDays)
		for _, q := range []string{`DELETE FROM cdrs_archive WHERE started_at < ? LIMIT 20000`, `DELETE FROM cdrs WHERE started_at < ? LIMIT 20000`,
			`DELETE FROM cdr_attempts WHERE started_at < ? LIMIT 20000`, `DELETE FROM notifications WHERE created_at < ? LIMIT 20000`} {
			if _, err := r.DB.ExecContext(ctx, q, cut); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *Runner) archiveBatch(ctx context.Context, cut time.Time) (int64, error) {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var maxID sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT MAX(id) FROM (SELECT id FROM cdrs WHERE started_at < ? ORDER BY id LIMIT 5000) t`, cut).Scan(&maxID); err != nil {
		return 0, err
	}
	if !maxID.Valid {
		return 0, nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT IGNORE INTO cdrs_archive SELECT * FROM cdrs WHERE started_at < ? AND id <= ?`, cut, maxID.Int64); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM cdrs WHERE started_at < ? AND id <= ?`, cut, maxID.Int64)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, tx.Commit()
}

// LowBalance emails customers once when their balance drops under their alert level.
func (r *Runner) LowBalance(ctx context.Context) error {
	// re-arm customers who topped up above their level
	if _, err := r.DB.ExecContext(ctx, `UPDATE customers SET low_balance_sent_at=NULL WHERE low_balance_sent_at IS NOT NULL AND balance >= low_balance_alert`); err != nil {
		return err
	}
	rows, err := r.DB.QueryContext(ctx, `SELECT id, name, email, balance, telegram_chat_id, currency FROM customers
		WHERE status='active' AND low_balance_alert > 0 AND balance < low_balance_alert AND low_balance_sent_at IS NULL
		AND (email<>'' OR telegram_chat_id<>'') LIMIT 50`)
	if err != nil {
		return err
	}
	type cust struct {
		id                   int64
		name, email, bal, tg string
		cur                  string
	}
	var list []cust
	for rows.Next() {
		var c cust
		rows.Scan(&c.id, &c.name, &c.email, &c.bal, &c.tg, &c.cur)
		list = append(list, c)
	}
	rows.Close()
	for _, c := range list {
		b, _ := money.Parse(c.bal)
		vars := map[string]string{"name": c.name, "balance": currency.Text(b, c.cur)}
		if c.email != "" {
			r.Notify.Template(ctx, "low_balance", c.email, vars)
		}
		if c.tg != "" {
			r.Notify.Telegram(ctx, c.tg, fmt.Sprintf("Your balance is low: %s. Top up to keep calling.", vars["balance"]))
		}
		r.DB.ExecContext(ctx, `UPDATE customers SET low_balance_sent_at=UTC_TIMESTAMP() WHERE id=?`, c.id)
	}
	return nil
}

func money2(m money.Micro) string {
	s := m.String()
	if i := strings.IndexByte(s, '.'); i >= 0 && len(s) > i+3 {
		s = s[:i+3]
	}
	return s
}

// ---------------------------------------------------------------- alarms

type Alarm struct {
	ID        int64
	Kind      string
	Period    int
	Threshold float64
	MinCalls  int
	CarrierID sql.NullInt64
	Email, TG string
	LastFired sql.NullTime
}

// Alarms checks every active alarm and sends a message when one trips.
// An alarm fires at most once per its period.
func (r *Runner) Alarms(ctx context.Context, now time.Time, set map[string]string) error {
	rows, err := r.DB.QueryContext(ctx, `SELECT id, kind, period_minutes, threshold, min_calls, carrier_id, email, telegram_chat_id, last_fired_at
		FROM alarms WHERE status='active'`)
	if err != nil {
		return err
	}
	var list []Alarm
	for rows.Next() {
		var a Alarm
		var th string
		rows.Scan(&a.ID, &a.Kind, &a.Period, &th, &a.MinCalls, &a.CarrierID, &a.Email, &a.TG, &a.LastFired)
		a.Threshold, _ = strconv.ParseFloat(th, 64)
		list = append(list, a)
	}
	rows.Close()
	for _, a := range list {
		tripped, value, text, err := r.Check(ctx, a, now)
		if err != nil {
			log.Printf("jobs: alarm %d: %v", a.ID, err)
			continue
		}
		r.DB.ExecContext(ctx, `UPDATE alarms SET last_checked_at=?, last_value=? WHERE id=?`, now, value, a.ID)
		if !tripped || (a.LastFired.Valid && now.Sub(a.LastFired.Time) < time.Duration(max(a.Period, 5))*time.Minute) {
			continue
		}
		vars := map[string]string{"alarm": text, "value": value, "time": clock.Text(now), "company": set["company_name"]}
		for _, to := range strings.Split(a.Email, ",") {
			if to = strings.TrimSpace(to); to != "" {
				r.Notify.Template(ctx, "alarm", to, vars)
			}
		}
		if a.TG != "" {
			r.Notify.Telegram(ctx, a.TG, "Alert: "+text+"\nValue: "+value)
		}
		r.DB.ExecContext(ctx, `UPDATE alarms SET last_fired_at=? WHERE id=?`, now, a.ID)
	}
	return nil
}

// Check evaluates one alarm: tripped, the measured value and a sentence for the message.
func (r *Runner) Check(ctx context.Context, a Alarm, now time.Time) (bool, string, string, error) {
	since := now.Add(-time.Duration(max(a.Period, 1)) * time.Minute)
	carrierSQL, args := "", []any{since}
	scope := "all traffic"
	if a.CarrierID.Valid {
		carrierSQL = " AND carrier_id=?"
		args = append(args, a.CarrierID.Int64)
		var name string
		r.DB.QueryRowContext(ctx, `SELECT name FROM carriers WHERE id=?`, a.CarrierID.Int64).Scan(&name)
		scope = "carrier " + name
	}
	period := fmt.Sprintf("the last %d minutes", a.Period)
	switch a.Kind {
	case "asr_below", "acd_below", "no_calls":
		var calls, answered, secs sql.NullInt64
		if err := r.DB.QueryRowContext(ctx, `SELECT COUNT(*), SUM(disposition='ANSWERED'), SUM(billsec) FROM cdrs
			WHERE started_at >= ? AND disposition NOT IN ('ON-NET','NO CREDIT','BLOCKED')`+carrierSQL, args...).Scan(&calls, &answered, &secs); err != nil {
			return false, "", "", err
		}
		switch a.Kind {
		case "no_calls":
			return calls.Int64 == 0, fmt.Sprintf("%d calls", calls.Int64), fmt.Sprintf("No calls for %s (%s).", period, scope), nil
		case "asr_below":
			if calls.Int64 < int64(a.MinCalls) || calls.Int64 == 0 {
				return false, fmt.Sprintf("%d calls (too few to judge)", calls.Int64), "", nil
			}
			asr := float64(answered.Int64) * 100 / float64(calls.Int64)
			return asr < a.Threshold, fmt.Sprintf("ASR %.1f%% over %d calls", asr, calls.Int64),
				fmt.Sprintf("Answer rate fell below %.1f%% in %s (%s).", a.Threshold, period, scope), nil
		default:
			if answered.Int64 < int64(a.MinCalls) || answered.Int64 == 0 {
				return false, fmt.Sprintf("%d answered calls (too few to judge)", answered.Int64), "", nil
			}
			acd := float64(secs.Int64) / float64(answered.Int64)
			return acd < a.Threshold, fmt.Sprintf("ACD %.0f s over %d answered calls", acd, answered.Int64),
				fmt.Sprintf("Average call length fell below %.0f seconds in %s (%s).", a.Threshold, period, scope), nil
		}
	case "carrier_failures":
		var tries, failed sql.NullInt64
		if err := r.DB.QueryRowContext(ctx, `SELECT COUNT(*), SUM(dial_status NOT IN ('ANSWER','BUSY','NOANSWER','CANCEL')) FROM cdr_attempts
			WHERE started_at >= ? AND dial_status<>'SKIPPED' AND carrier_id IS NOT NULL`+carrierSQL, args...).Scan(&tries, &failed); err != nil {
			return false, "", "", err
		}
		if tries.Int64 < int64(a.MinCalls) || tries.Int64 == 0 {
			return false, fmt.Sprintf("%d tries (too few to judge)", tries.Int64), "", nil
		}
		pct := float64(failed.Int64) * 100 / float64(tries.Int64)
		return pct > a.Threshold, fmt.Sprintf("%.1f%% of %d tries failed", pct, tries.Int64),
			fmt.Sprintf("Carrier failures went above %.1f%% in %s (%s).", a.Threshold, period, scope), nil
	case "carrier_balance":
		q := `SELECT name, balance FROM carriers WHERE status='active'`
		var qa []any
		if a.CarrierID.Valid {
			q += " AND id=?"
			qa = append(qa, a.CarrierID.Int64)
		}
		rows, err := r.DB.QueryContext(ctx, q+" ORDER BY balance LIMIT 1", qa...)
		if err != nil {
			return false, "", "", err
		}
		defer rows.Close()
		if !rows.Next() {
			return false, "no carriers", "", nil
		}
		var name, bal string
		rows.Scan(&name, &bal)
		b, _ := strconv.ParseFloat(bal, 64)
		return b < a.Threshold, fmt.Sprintf("%s: %s", name, amount(b)), fmt.Sprintf("Carrier %s balance is under %s.", name, amount(a.Threshold)), nil
	case "failed_logins":
		var n int64
		if err := r.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_log WHERE action IN ('login_failed','portal_login_failed') AND created_at >= ?`, since).Scan(&n); err != nil {
			return false, "", "", err
		}
		return float64(n) > a.Threshold, fmt.Sprintf("%d failed sign-ins", n),
			fmt.Sprintf("More than %.0f failed sign-ins in %s.", a.Threshold, period), nil
	}
	return false, "", "", fmt.Errorf("unknown alarm kind %q", a.Kind)
}
