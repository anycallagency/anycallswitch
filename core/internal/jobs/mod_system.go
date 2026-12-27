package jobs

// System module jobs: call-recording checks and retention, disk warnings, the
// signup bonus, new-customer and failed-message alerts, ticket auto-close, the
// lead promo mail queue and system-event retention.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"anycall-switch/internal/clock"
	"anycall-switch/internal/money"
	"anycall-switch/internal/notify"
	"anycall-switch/internal/store"
	"anycall-switch/internal/text"
)

// DefaultRecordingDir matches agi.DefaultRecordingDir.
const DefaultRecordingDir = "/var/lib/anycall-switch/recordings"

// ModSystem runs once per job tick for the system module.
func (r *Runner) ModSystem(ctx context.Context, now time.Time, set map[string]string) error {
	var errs []string
	step := func(name string, fn func() error) {
		if err := fn(); err != nil {
			errs = append(errs, name+": "+err.Error())
		}
	}
	step("recordings", func() error { return r.recordingChecks(ctx, now, set) })
	step("retention", func() error { return r.recordingRetention(ctx, now, set) })
	step("disk", func() error { return r.diskWarning(ctx, now, set) })
	step("signup bonus", func() error { return r.signupBonus(ctx, set) })
	step("new customers", func() error { return r.newCustomers(ctx, set) })
	step("failed messages", func() error { return r.failedMessages(ctx, set) })
	step("tickets", func() error { return r.ticketAutoClose(ctx, set) })
	step("lead mail", func() error {
		n, _ := strconv.Atoi(set["lead_send_per_tick"])
		if n <= 0 {
			n = 30
		}
		_, _, err := r.SendLeadMail(ctx, n)
		return err
	})
	step("events", func() error {
		_, err := r.DB.ExecContext(ctx, `DELETE FROM system_events WHERE created_at < UTC_TIMESTAMP() - INTERVAL 90 DAY LIMIT 5000`)
		return err
	})
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

// Event writes a System Events line; critical ones go to Telegram when that alert is on.
func (r *Runner) Event(ctx context.Context, severity, scope, msg string) {
	msg = text.Cut(msg, 500)
	r.DB.ExecContext(ctx, `INSERT INTO system_events (severity, scope, message) VALUES (?,?,?)`, severity, scope, msg)
	if severity == "critical" {
		r.sysAlert(ctx, "events", "Critical: "+msg)
	}
}

func (r *Runner) sysAlert(ctx context.Context, kind, text string) {
	if r.Notify == nil {
		return
	}
	set, err := store.Settings(ctx, r.DB)
	if err != nil || set["telegram_alert_"+kind] != "1" || set["telegram_admin_chat"] == "" || set["telegram_bot_token"] == "" {
		return
	}
	r.Notify.Telegram(ctx, set["telegram_admin_chat"], text)
}

func sysSetSetting(ctx context.Context, db *sql.DB, k, v string) {
	db.ExecContext(ctx, `INSERT INTO settings (k, v) VALUES (?, ?) ON DUPLICATE KEY UPDATE v=VALUES(v)`, k, v)
}

// ---------------------------------------------------------------- recordings

// RecordingDir is where recordings live (written into the settings by the API at start).
func RecordingDir(set map[string]string) string {
	if d := set["recording_dir"]; d != "" {
		return d
	}
	return DefaultRecordingDir
}

// RecordingPath joins a stored relative file name to the recording folder, refusing anything that escapes it.
func RecordingPath(dir, rel string) (string, bool) {
	full := filepath.Join(dir, rel)
	back, err := filepath.Rel(dir, full)
	if err != nil || back == ".." || strings.HasPrefix(back, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return full, true
}

// recordingChecks fills in the call result for new recordings and drops those of unanswered calls.
func (r *Runner) recordingChecks(ctx context.Context, now time.Time, set map[string]string) error {
	dir := RecordingDir(set)
	rows, err := r.DB.QueryContext(ctx, `SELECT id, uniqueid, file, created_at FROM recordings WHERE checked=0 AND created_at < ? ORDER BY id LIMIT 500`,
		now.Add(-2*time.Minute))
	if err != nil {
		return err
	}
	type rec struct {
		id        int64
		uid, file string
		created   time.Time
	}
	var list []rec
	for rows.Next() {
		var x rec
		if err := rows.Scan(&x.id, &x.uid, &x.file, &x.created); err != nil {
			rows.Close()
			return err
		}
		list = append(list, x)
	}
	rows.Close()
	for _, x := range list {
		var disp string
		var billsec int
		err := r.DB.QueryRowContext(ctx, `SELECT disposition, billsec FROM cdrs WHERE uniqueid=? AND started_at BETWEEN ? AND ? ORDER BY id DESC LIMIT 1`,
			x.uid, x.created.Add(-time.Hour), x.created.Add(24*time.Hour)).Scan(&disp, &billsec)
		if err == sql.ErrNoRows {
			if now.Sub(x.created) < 6*time.Hour {
				continue // the call may still be up
			}
			disp = ""
		} else if err != nil {
			return err
		}
		full, okp := RecordingPath(dir, x.file)
		var size int64
		if okp {
			if st, err := os.Stat(full); err == nil {
				size = st.Size()
			}
		}
		// unanswered, or no sound written (a WAV header is 44 bytes)
		if (disp != "" && disp != "ANSWERED") || size <= 44 {
			if okp {
				os.Remove(full)
			}
			r.DB.ExecContext(ctx, `DELETE FROM recordings WHERE id=?`, x.id)
			continue
		}
		r.DB.ExecContext(ctx, `UPDATE recordings SET checked=1, disposition=?, billsec=?, bytes=? WHERE id=?`, disp, billsec, size, x.id)
	}
	return nil
}

// recordingRetention deletes recordings older than the kept number of days (0 keeps them forever).
func (r *Runner) recordingRetention(ctx context.Context, now time.Time, set map[string]string) error {
	days, _ := strconv.Atoi(set["recording_keep_days"])
	if days <= 0 {
		return nil
	}
	n, _, err := PurgeRecordings(ctx, r.DB, RecordingDir(set), now.AddDate(0, 0, -days), true)
	if err == nil && n > 0 {
		r.Event(ctx, "info", "recordings", fmt.Sprintf("Retention removed %d recordings older than %d days", n, days))
	}
	return err
}

// PurgeRecordings counts (apply=false) or deletes (apply=true) recordings made before cut.
func PurgeRecordings(ctx context.Context, db *sql.DB, dir string, cut time.Time, apply bool) (int64, int64, error) {
	return PurgeRecordingsRange(ctx, db, dir, time.Time{}, cut, apply)
}

// PurgeRecordingsRange counts or deletes the recordings made from `from` (zero: the first one) up to before `to`.
func PurgeRecordingsRange(ctx context.Context, db *sql.DB, dir string, from, to time.Time, apply bool) (int64, int64, error) {
	where, args := "created_at < ?", []any{to}
	if !from.IsZero() {
		where += " AND created_at >= ?"
		args = append(args, from)
	}
	var n, bytes int64
	if !apply {
		err := db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(bytes),0) FROM recordings WHERE `+where, args...).Scan(&n, &bytes)
		return n, bytes, err
	}
	for {
		rows, err := db.QueryContext(ctx, `SELECT id, file, bytes FROM recordings WHERE `+where+` ORDER BY id LIMIT 500`, args...)
		if err != nil {
			return n, bytes, err
		}
		var ids []any
		for rows.Next() {
			var id, b int64
			var file string
			rows.Scan(&id, &file, &b)
			if full, okp := RecordingPath(dir, file); okp {
				os.Remove(full)
			}
			ids = append(ids, id)
			bytes += b
		}
		rows.Close()
		if len(ids) == 0 {
			return n, bytes, nil
		}
		if _, err := db.ExecContext(ctx, `DELETE FROM recordings WHERE id IN (?`+strings.Repeat(",?", len(ids)-1)+`)`, ids...); err != nil {
			return n, bytes, err
		}
		n += int64(len(ids))
	}
}

// DiskThresholds reads the warning and critical percentages (85 and 95 unless set).
func DiskThresholds(set map[string]string) (int, int) {
	warn, _ := strconv.Atoi(set["recording_disk_warn_pct"])
	crit, _ := strconv.Atoi(set["recording_disk_crit_pct"])
	if warn < 50 || warn > 99 {
		warn = 85
	}
	if crit < 50 || crit > 99 {
		crit = 95
	}
	if crit <= warn {
		crit = warn + 1
	}
	return warn, crit
}

// DiskUsage reports the size and free space of the file system holding path (or its nearest existing parent).
func DiskUsage(path string) (total, free uint64, err error) {
	for p := path; ; p = filepath.Dir(p) {
		var st syscall.Statfs_t
		if err = syscall.Statfs(p, &st); err == nil {
			return st.Blocks * uint64(st.Bsize), st.Bavail * uint64(st.Bsize), nil
		}
		if p == filepath.Dir(p) {
			return 0, 0, err
		}
	}
}

func (r *Runner) diskWarning(ctx context.Context, now time.Time, set map[string]string) error {
	warn, crit := DiskThresholds(set)
	total, free, err := DiskUsage(RecordingDir(set))
	if err != nil || total == 0 {
		return nil
	}
	used := int((total - free) * 100 / total)
	if used < warn {
		return nil
	}
	if last, err := time.Parse(time.RFC3339, set["sys_disk_warned_at"]); err == nil && now.Sub(last) < 6*time.Hour {
		return nil
	}
	sysSetSetting(ctx, r.DB, "sys_disk_warned_at", now.UTC().Format(time.RFC3339))
	sev := "warning"
	if used >= crit {
		sev = "critical"
	}
	r.Event(ctx, sev, "disk", fmt.Sprintf("Disk %d%% used (%d MB free) where recordings are kept", used, free>>20))
	return nil
}

// ---------------------------------------------------------------- customers, bonus, alerts

// signupBonus credits new customers once, when a signup bonus is set (customers of resellers are left to their reseller).
func (r *Runner) signupBonus(ctx context.Context, set map[string]string) error {
	bonus, _ := money.Parse(set["signup_bonus"])
	since := set["signup_bonus_since"]
	if bonus <= 0 || since == "" {
		return nil
	}
	resellerCheck := ""
	var hasReseller int
	r.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='customers' AND COLUMN_NAME='reseller_id'`).Scan(&hasReseller)
	if hasReseller > 0 {
		resellerCheck = " AND c.reseller_id IS NULL"
	}
	rows, err := r.DB.QueryContext(ctx, `SELECT c.id FROM customers c LEFT JOIN signup_bonus_paid p ON p.customer_id=c.id
		WHERE p.customer_id IS NULL AND c.created_at >= ? AND c.created_at >= UTC_TIMESTAMP() - INTERVAL 7 DAY
		  AND c.status='active'`+resellerCheck+` ORDER BY c.id LIMIT 200`, since)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err := r.payBonus(ctx, id, bonus); err != nil {
			return err
		}
	}
	return nil
}

func (r *Runner) payBonus(ctx context.Context, id int64, bonus money.Micro) error {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO signup_bonus_paid (customer_id, amount) VALUES (?,?)`, id, bonus.String()); err != nil {
		return nil // paid by another run
	}
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT balance FROM customers WHERE id=? FOR UPDATE`, id).Scan(&raw); err != nil {
		return err
	}
	bal, _ := money.Parse(string(raw))
	after := bal + bonus
	if _, err := tx.ExecContext(ctx, `UPDATE customers SET balance=? WHERE id=?`, after.String(), id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO ledger (customer_id, kind, amount, balance_after, note, paid, created_by) VALUES (?,'bonus',?,?,'Signup bonus',1,'system')`,
		id, bonus.String(), after.String()); err != nil {
		return err
	}
	return tx.Commit()
}

// newCustomers sends the Telegram alert for customers added since the last run.
func (r *Runner) newCustomers(ctx context.Context, set map[string]string) error {
	var maxID int64
	if err := r.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(id),0) FROM customers`).Scan(&maxID); err != nil {
		return err
	}
	last, err := strconv.ParseInt(set["sys_last_customer_id"], 10, 64)
	if err != nil {
		sysSetSetting(ctx, r.DB, "sys_last_customer_id", strconv.FormatInt(maxID, 10)) // first run: start from here
		return nil
	}
	if maxID <= last {
		return nil
	}
	sysSetSetting(ctx, r.DB, "sys_last_customer_id", strconv.FormatInt(maxID, 10))
	rows, err := r.DB.QueryContext(ctx, `SELECT name, email FROM customers WHERE id > ? AND id <= ? ORDER BY id LIMIT 20`, last, maxID)
	if err != nil {
		return err
	}
	var lines []string
	for rows.Next() {
		var name, email string
		rows.Scan(&name, &email)
		lines = append(lines, strings.TrimSpace(name+" "+email))
	}
	rows.Close()
	if len(lines) > 0 { // names go on their own lines: the message log keeps only the first
		r.sysAlert(ctx, "customers", fmt.Sprintf("New customers (%d)\n%s", maxID-last, strings.Join(lines, "\n")))
	}
	return nil
}

// failedMessages turns failed emails and Telegram messages into one warning event per run.
func (r *Runner) failedMessages(ctx context.Context, set map[string]string) error {
	var maxID int64
	if err := r.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(id),0) FROM notifications`).Scan(&maxID); err != nil {
		return err
	}
	last, err := strconv.ParseInt(set["sys_last_notification_id"], 10, 64)
	if err != nil {
		last = 0
	}
	if maxID <= last {
		return nil
	}
	sysSetSetting(ctx, r.DB, "sys_last_notification_id", strconv.FormatInt(maxID, 10))
	var n int64
	var lastErr sql.NullString
	r.DB.QueryRowContext(ctx, `SELECT COUNT(*), MAX(error) FROM notifications WHERE id > ? AND id <= ? AND status='failed'`, last, maxID).Scan(&n, &lastErr)
	if n > 0 {
		r.Event(ctx, "warning", "mail", fmt.Sprintf("%d email or Telegram messages failed. %s", n, lastErr.String))
	}
	return nil
}

// ticketAutoClose closes solved tickets nobody answered for a number of days.
func (r *Runner) ticketAutoClose(ctx context.Context, set map[string]string) error {
	days, err := strconv.Atoi(set["ticket_autoclose_days"])
	if err != nil || days <= 0 {
		return nil
	}
	_, err = r.DB.ExecContext(ctx, `UPDATE tickets SET status='CLOSED', updated_at=UTC_TIMESTAMP() WHERE status='RESOLVED' AND resolved_at < UTC_TIMESTAMP() - INTERVAL ? DAY`, days)
	return err
}

// ---------------------------------------------------------------- lead promo mail

var leadMu sync.Mutex

// LeadUnsubToken signs an address for the unsubscribe link.
func LeadUnsubToken(key, email string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(m.Sum(nil))[:32]
}

// LeadUnsubLink is the address a lead opens to stop promo email.
func LeadUnsubLink(portal, key, email string) string {
	return strings.TrimRight(portal, "/") + "/api/unsubscribe?e=" + url.QueryEscape(strings.ToLower(email)) + "&t=" + LeadUnsubToken(key, email)
}

// SendLeadMail sends up to max queued promo emails through the servers marked for marketing, each within
// its daily limit, waiting lead_send_delay_ms between messages. Nothing goes out while lead_paused is 1.
// Only one run sends at a time.
func (r *Runner) SendLeadMail(ctx context.Context, max int) (int, int, error) {
	if !leadMu.TryLock() {
		return 0, 0, nil
	}
	defer leadMu.Unlock()
	set, err := store.Settings(ctx, r.DB)
	if err != nil {
		return 0, 0, err
	}
	if set["lead_paused"] == "1" {
		return 0, 0, nil
	}
	delay, _ := strconv.Atoi(set["lead_send_delay_ms"])
	if delay < 0 || delay > 60000 {
		delay = 0
	}
	rows, err := r.DB.QueryContext(ctx, `SELECT s.id, s.email, s.template, s.lead_id, COALESCE(l.name,''), COALESCE(l.company,''),
			EXISTS(SELECT 1 FROM lead_suppress x WHERE x.email=s.email)
		FROM lead_sends s LEFT JOIN leads l ON l.id=s.lead_id WHERE s.status='queued' ORDER BY s.id LIMIT ?`, max)
	if err != nil {
		return 0, 0, err
	}
	type job struct {
		id                    int64
		email, tpl, name, org string
		lead                  sql.NullInt64
		suppressed            bool
	}
	var jobs []job
	for rows.Next() {
		var j job
		if err := rows.Scan(&j.id, &j.email, &j.tpl, &j.lead, &j.name, &j.org, &j.suppressed); err != nil {
			rows.Close()
			return 0, 0, err
		}
		jobs = append(jobs, j)
	}
	rows.Close()
	type tmpl struct{ subject, body string }
	cache := map[string]*tmpl{}
	// the sign-up address in promo mail: the lead page's own, else the portal
	portal := set["portal_url"]
	if u := strings.TrimSpace(set["lead_signup_url"]); u != "" {
		portal = u
	}
	sent, failed := 0, 0
	for i, j := range jobs {
		if ctx.Err() != nil {
			break
		}
		if j.suppressed {
			r.DB.ExecContext(ctx, `UPDATE lead_sends SET status='skipped', error='unsubscribed' WHERE id=?`, j.id)
			continue
		}
		// pressing Pause stops the run between two messages
		var paused string
		r.DB.QueryRowContext(ctx, `SELECT v FROM settings WHERE k='lead_paused'`).Scan(&paused)
		if paused == "1" {
			break
		}
		t := cache[j.tpl]
		if t == nil {
			t = &tmpl{}
			if err := r.DB.QueryRowContext(ctx, `SELECT subject, body FROM lead_templates WHERE k=?`, j.tpl).Scan(&t.subject, &t.body); err != nil {
				t = nil
			}
			cache[j.tpl] = t
		}
		if t == nil {
			r.DB.ExecContext(ctx, `UPDATE lead_sends SET status='failed', error='template missing' WHERE id=?`, j.id)
			failed++
			continue
		}
		name := j.name
		if name == "" {
			name = "there"
		}
		link := LeadUnsubLink(set["portal_url"], set["lead_unsub_key"], j.email)
		vars := map[string]string{"name": name, "lead_company": j.org, "company": set["company_name"], "portal_url": portal, "unsubscribe": link}
		subject := notify.Render(t.subject, vars)
		body := notify.Render(t.body, vars)
		if !strings.Contains(t.body, "{unsubscribe}") {
			body += "\n\n--\nTo stop these emails, open: " + link
		}
		if i > 0 && delay > 0 {
			select {
			case <-ctx.Done():
			case <-time.After(time.Duration(delay) * time.Millisecond):
			}
		}
		status, msg := "sent", ""
		channel, err := SendMail(ctx, r.DB, j.email, subject, body, MailOpts{Marketing: true})
		if err != nil {
			status, msg = "failed", err.Error()
			msg = text.Cut(msg, 255)
			failed++
		} else {
			sent++
		}
		subject = text.Cut(subject, 200)
		r.DB.ExecContext(ctx, `UPDATE lead_sends SET status=?, error=?, subject=?, channel=?, sent_at=UTC_TIMESTAMP() WHERE id=?`, status, msg, subject, channel, j.id)
		if j.lead.Valid {
			r.DB.ExecContext(ctx, `UPDATE leads SET status=IF(status='unsubscribed','unsubscribed',?), sends=sends+1, last_sent_at=UTC_TIMESTAMP() WHERE id=?`, status, j.lead.Int64)
		}
	}
	return sent, failed, nil
}

// ---------------------------------------------------------------- SMTP servers and failover

// SMTPServer is one row of smtp_servers.
type SMTPServer struct {
	ID         int64
	Label      string
	Host       string
	Port       int
	Security   string
	User       string
	Password   string
	Enabled    bool
	Marketing  bool
	DailyLimit int
}

// MailOpts picks the servers a message may go through.
type MailOpts struct {
	Only      int64 // this server only (a test), even when it is switched off
	Marketing bool  // promo mail: only servers marked for marketing, each within its daily limit
	NoLog     bool  // the caller writes its own mail-log line
}

// SMTPServers lists the servers in the order they are tried; all=false leaves out the switched-off ones.
func SMTPServers(ctx context.Context, db *sql.DB, all bool) ([]SMTPServer, error) {
	q := `SELECT id, label, host, port, security, username, password, enabled, marketing, daily_limit FROM smtp_servers`
	if !all {
		q += ` WHERE enabled=1`
	}
	rows, err := db.QueryContext(ctx, q+` ORDER BY position, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SMTPServer
	for rows.Next() {
		var s SMTPServer
		if err := rows.Scan(&s.ID, &s.Label, &s.Host, &s.Port, &s.Security, &s.User, &s.Password, &s.Enabled, &s.Marketing, &s.DailyLimit); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// MarketingSentToday counts the promo emails a server sent since midnight (the switch's time zone).
func MarketingSentToday(ctx context.Context, db *sql.DB, label string) int {
	var n int
	db.QueryRowContext(ctx, `SELECT COUNT(*) FROM lead_sends WHERE channel=? AND status='sent' AND sent_at >= `+clock.SQLDayStart(0), label).Scan(&n)
	return n
}

// SendMail sends one plain-text email. It tries the servers in order and, when automatic failover is on,
// moves to the next server when one refuses. It returns the label of the server that took the message.
// Every attempt updates that server's health; the message goes in the mail log once.
func SendMail(ctx context.Context, db *sql.DB, to, subject, body string, o MailOpts) (string, error) {
	label, err := sendMail(ctx, db, to, subject, body, o)
	if !o.NoLog {
		status, msg := "sent", ""
		if err != nil {
			status, msg = "failed", err.Error()
			msg = text.Cut(msg, 255)
		}
		subject = text.Cut(subject, 200)
		db.ExecContext(context.WithoutCancel(ctx), `INSERT INTO notifications (channel, recipient, subject, status, error) VALUES ('email',?,?,?,?)`, to, subject, status, msg)
	}
	return label, err
}

func sendMail(ctx context.Context, db *sql.DB, to, subject, body string, o MailOpts) (string, error) {
	set, err := store.Settings(ctx, db)
	if err != nil {
		return "", err
	}
	list, err := SMTPServers(ctx, db, o.Only > 0)
	if err != nil {
		return "", err
	}
	var use []SMTPServer
	for _, s := range list {
		switch {
		case o.Only > 0 && s.ID != o.Only:
		case o.Marketing && !s.Marketing:
		case o.Marketing && s.DailyLimit > 0 && MarketingSentToday(ctx, db, s.Label) >= s.DailyLimit:
		default:
			use = append(use, s)
		}
	}
	if len(use) == 0 {
		switch {
		case o.Only > 0:
			return "", errors.New("that SMTP server is gone")
		case o.Marketing && len(list) > 0:
			return "", errors.New("no marketing SMTP server is free: switch one on for promo mail or raise its daily limit")
		}
		return "", errors.New("email is not set up: add an SMTP server on the Mail page")
	}
	failover := set["mail_failover"] != "0" && o.Only == 0
	var errs []string
	for _, s := range use {
		err := SMTPSend(ctx, s, set["smtp_from"], set["mail_reply_to"], to, subject, body)
		markSMTP(ctx, db, s.ID, err)
		if err == nil {
			return s.Label, nil
		}
		errs = append(errs, s.Label+": "+err.Error())
		if !failover || ctx.Err() != nil {
			break
		}
	}
	return "", errors.New(strings.Join(errs, "; "))
}

func markSMTP(ctx context.Context, db *sql.DB, id int64, err error) {
	status, msg := "ok", ""
	if err != nil {
		status, msg = "failed", err.Error()
		msg = text.Cut(msg, 255)
	}
	db.ExecContext(context.WithoutCancel(ctx), `UPDATE smtp_servers SET last_status=?, last_error=?, last_at=UTC_TIMESTAMP() WHERE id=?`, status, msg, id)
}

// smtpDial opens the connection, says hello, starts TLS when asked and signs in.
func smtpDial(ctx context.Context, s SMTPServer) (*smtp.Client, error) {
	host := strings.TrimSpace(s.Host)
	if host == "" {
		return nil, errors.New("no host")
	}
	port := s.Port
	if port <= 0 {
		port = 587
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	d := net.Dialer{Timeout: 10 * time.Second}
	var conn net.Conn
	var err error
	if s.Security == "tls" {
		conn, err = tls.DialWithDialer(&d, "tcp", addr, &tls.Config{ServerName: host})
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, err
	}
	conn.SetDeadline(time.Now().Add(30 * time.Second))
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return nil, err
	}
	if s.Security == "starttls" {
		if okx, _ := c.Extension("STARTTLS"); !okx {
			c.Close()
			return nil, errors.New("the mail server does not offer STARTTLS")
		}
		if err := c.StartTLS(&tls.Config{ServerName: host}); err != nil {
			c.Close()
			return nil, err
		}
	}
	if s.User != "" {
		if err := c.Auth(smtp.PlainAuth("", s.User, s.Password, host)); err != nil {
			c.Close()
			return nil, err
		}
	}
	return c, nil
}

// SMTPCheck connects and signs in without sending anything.
func SMTPCheck(ctx context.Context, db *sql.DB, s SMTPServer) error {
	c, err := smtpDial(ctx, s)
	if err == nil {
		err = c.Quit()
		c.Close()
	}
	if db != nil {
		markSMTP(ctx, db, s.ID, err)
	}
	return err
}

// SMTPSend sends one plain-text message through one server.
func SMTPSend(ctx context.Context, s SMTPServer, from, replyTo, to, subject, body string) error {
	if strings.TrimSpace(from) == "" {
		return errors.New("email is not set up: fill in the sender address on the Mail page")
	}
	rcpt, err := mail.ParseAddress(to)
	if err != nil {
		return fmt.Errorf("bad address %q", to)
	}
	sender, err := mail.ParseAddress(from)
	if err != nil {
		return fmt.Errorf("bad sender address %q", from)
	}
	c, err := smtpDial(ctx, s)
	if err != nil {
		return err
	}
	defer c.Close()
	if err := c.Mail(sender.Address); err != nil {
		return err
	}
	if err := c.Rcpt(rcpt.Address); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	head := "From: " + sender.String() + "\r\n" + "To: " + rcpt.String() + "\r\n"
	if rt, err := mail.ParseAddress(strings.TrimSpace(replyTo)); err == nil && replyTo != "" {
		head += "Reply-To: " + rt.String() + "\r\n"
	}
	msg := head +
		"Subject: " + mime.QEncoding.Encode("utf-8", strings.NewReplacer("\r", "", "\n", " ").Replace(subject)) + "\r\n" +
		"Date: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n" +
		strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\n", "\r\n") + "\r\n"
	if _, err := io.WriteString(w, msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	c.Quit() // the server has taken the message: a line that breaks now must not make the caller send it again
	return nil
}
