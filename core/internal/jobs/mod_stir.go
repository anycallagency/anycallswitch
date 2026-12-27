package jobs

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"anycall-switch/internal/text"
)

// ModStir runs once per job tick for the stir module: certificate expiry warnings and log trimming.
// Warnings go out once a day at most, at 30, 14, 7, 3 and 1 days left and every day after expiry; for a
// trusted authority at 30, 7 and 1 days.
func (r *Runner) ModStir(ctx context.Context, now time.Time, set map[string]string) error {
	if now.Minute() != 7 { // hourly is plenty
		return nil
	}
	if now.Hour() == 3 {
		r.stirTrim(ctx, `DELETE FROM stir_sign_log WHERE at < NOW() - INTERVAL 30 DAY LIMIT 50000`)
		r.stirTrim(ctx, `DELETE FROM stir_verifications WHERE at < NOW() - INTERVAL 90 DAY LIMIT 50000`)
	}
	today := now.Format("2006-01-02")
	if set["stir_alert_sent"] == today {
		return nil
	}
	rows, err := r.DB.QueryContext(ctx, `SELECT name, not_after, status FROM stir_certs WHERE role='signing' AND status IN ('active','staged') AND not_after IS NOT NULL`)
	if err != nil {
		return err
	}
	var lines []string
	critical := false
	for rows.Next() {
		var name, status string
		var na time.Time
		if err := rows.Scan(&name, &na, &status); err != nil {
			rows.Close()
			return err
		}
		days := int(na.Sub(now).Hours() / 24)
		if status == "staged" && days > 0 {
			continue
		}
		switch {
		case days < 0:
			lines = append(lines, fmt.Sprintf("%s expired on %s. Calls are no longer signed.", name, na.Format("2006-01-02")))
			critical = critical || status == "active"
		case days == 30 || days == 14 || days == 7 || days == 3 || days <= 1:
			lines = append(lines, fmt.Sprintf("%s expires in %d day(s), on %s.", name, days, na.Format("2006-01-02")))
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	var fix []string
	if len(lines) > 0 {
		fix = append(fix, "Replace the certificate on STIR/SHAKEN → Certificates before it expires.")
	}
	ending, err := r.authoritiesEnding(ctx, now)
	if err != nil { // the warnings about our own certificates go out all the same
		log.Printf("stir: trusted authorities: %v", err)
	}
	if len(ending) > 0 {
		lines = append(lines, ending...)
		fix = append(fix, "Add the authority's new certificate on STIR/SHAKEN → Identity Verification before that day.")
	}
	if len(lines) == 0 {
		return nil
	}
	sev := "warning"
	if critical {
		sev = "critical"
	}
	msg := "STIR/SHAKEN certificate: " + strings.Join(lines, " ")
	msg = text.Cut(msg, 500)
	// system_events may not exist on an older schema; the warning still goes by email
	r.DB.ExecContext(ctx, `INSERT INTO system_events (severity, scope, message) VALUES (?, 'stir', ?)`, sev, msg)
	if to := strings.TrimSpace(set["stir_alert_email"]); to != "" && r.Notify != nil {
		body := strings.Join(lines, "\n") + "\n\n" + strings.Join(fix, "\n")
		if err := r.Notify.Email(ctx, to, "STIR/SHAKEN certificate expiry", body); err != nil {
			log.Printf("stir: expiry email: %v", err)
		}
	}
	_, err = r.DB.ExecContext(ctx, `INSERT INTO settings (k, v) VALUES ('stir_alert_sent', ?) ON DUPLICATE KEY UPDATE v=VALUES(v)`, today)
	return err
}

// authoritiesEnding warns about trusted authorities 30, 7 and 1 days before they end.
func (r *Runner) authoritiesEnding(ctx context.Context, now time.Time) ([]string, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT name, not_after FROM stir_cas ORDER BY not_after, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var name string
		var na time.Time
		if err := rows.Scan(&name, &na); err != nil {
			return nil, err
		}
		if days := int(na.Sub(now).Hours() / 24); days == 30 || days == 7 || days == 1 {
			lines = append(lines, fmt.Sprintf("Trusted authority %s ends in %d day(s), on %s. Incoming calls signed under it are not trusted after that.", name, days, na.Format("2006-01-02")))
		}
	}
	return lines, rows.Err()
}

// stirTrim deletes old rows in small steps: with a row per call there can be more than one step's worth a day.
func (r *Runner) stirTrim(ctx context.Context, q string) {
	for i := 0; i < 100; i++ {
		res, err := r.DB.ExecContext(ctx, q)
		if err != nil {
			log.Printf("stir: trim: %v", err)
			return
		}
		if n, _ := res.RowsAffected(); n < 50000 {
			return
		}
	}
}
