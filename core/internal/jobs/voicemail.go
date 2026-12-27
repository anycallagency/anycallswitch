package jobs

// Voicemail and IVR work: mail new messages, keep the mailbox within its limits, delete messages older than
// voicemail_keep_days, and remove prompts made from texts no IVR uses any more.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/clock"
	"anycall-switch/internal/ivr"
)

const (
	maxVoicemails  = 1000 // per customer; heard ones above it go, the oldest first
	voicemailTries = 5
	voicemailRound = 50 // mails in one minute
)

// voicemailPause is how long after the message try n+1 is made.
var voicemailPause = [voicemailTries]time.Duration{0, 5 * time.Minute, 30 * time.Minute, 3 * time.Hour, 12 * time.Hour}

func (r *Runner) ModVoicemail(ctx context.Context, now time.Time, set map[string]string) error {
	errs := []error{r.mailVoicemails(ctx, now, set), r.trimVoicemails(ctx)}
	if now.Sub(r.lastIVR) >= time.Hour {
		r.lastIVR = now
		errs = append(errs, r.voicemailRetention(ctx, now, set), r.unusedPrompts(ctx, now))
	}
	return errors.Join(errs...)
}

// VoicemailSubject starts the subject of every notice; the caller's number follows.
const VoicemailSubject = "New voicemail from "

type voicemailMail struct {
	id             int64
	to, name       string
	number, caller string
	seconds, tries int
	at             time.Time
}

// mailVoicemails sends a notice of each new message whose voicemail step has an email address.
func (r *Runner) mailVoicemails(ctx context.Context, now time.Time, set map[string]string) error {
	due, args := []string{}, []any{}
	for n, pause := range voicemailPause {
		due, args = append(due, "(v.mail_tries=? AND v.created_at<=?)"), append(args, n, now.Add(-pause))
	}
	rows, err := r.DB.QueryContext(ctx, `SELECT v.id, v.email, c.name, v.number, v.caller, v.seconds, v.mail_tries, v.created_at
		FROM voicemails v JOIN customers c ON c.id=v.customer_id WHERE v.mailed_at IS NULL AND v.email<>'' AND (`+strings.Join(due, " OR ")+`)
		ORDER BY v.mail_tries, v.id LIMIT ?`, append(args, voicemailRound)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	var list []voicemailMail
	for rows.Next() {
		var m voicemailMail
		if err := rows.Scan(&m.id, &m.to, &m.name, &m.number, &m.caller, &m.seconds, &m.tries, &m.at); err != nil {
			return err
		}
		list = append(list, m)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	stop := time.Now().Add(time.Minute) // a mail server that hangs must not hold up the other jobs
	for _, m := range list {
		if ctx.Err() != nil || time.Now().After(stop) {
			break
		}
		// counted first: a message that breaks the switch is not tried for ever
		if _, err := r.DB.ExecContext(ctx, `UPDATE voicemails SET mail_tries=mail_tries+1 WHERE id=?`, m.id); err != nil {
			return err
		}
		subject, body := voicemailText(m, set)
		if _, err := SendMail(ctx, r.DB, m.to, subject, body, MailOpts{}); err != nil {
			if m.tries+1 >= voicemailTries {
				r.Event(ctx, "warning", "voicemail", fmt.Sprintf("Voicemail #%d could not be mailed after %d tries: %v", m.id, voicemailTries, err))
			}
			continue
		}
		if _, err := r.DB.ExecContext(context.WithoutCancel(ctx), `UPDATE voicemails SET mailed_at=UTC_TIMESTAMP() WHERE id=?`, m.id); err != nil {
			return err
		}
	}
	return nil
}

func voicemailText(m voicemailMail, set map[string]string) (subject, body string) {
	caller := strings.TrimPrefix(strings.TrimSpace(m.caller), "+")
	if caller == "" {
		caller = "a hidden number"
	}
	where := "Listen to it in your customer portal, under Voicemail."
	if u := strings.TrimSpace(set["portal_url"]); u != "" {
		where = "Listen to it in your customer portal, under Voicemail: " + u
	}
	for _, p := range strings.Split(set["portal_off"], ",") {
		if strings.TrimSpace(p) == "voicemail" { // customers do not have that page
			where = "Ask us if you want to listen to it."
		}
	}
	return VoicemailSubject + caller, fmt.Sprintf("Hello %s,\n\nA caller left you a voicemail message.\n\nFrom: %s\nTo: %s\nTime: %s\nLength: %d:%02d\n\n%s\n\n%s",
		m.name, caller, strings.TrimPrefix(m.number, "+"), clock.Text(m.at), m.seconds/60, m.seconds%60, where, set["company_name"])
}

// trimVoicemails deletes the oldest heard messages of mailboxes that hold too many. New ones are never touched.
func (r *Runner) trimVoicemails(ctx context.Context) error {
	rows, err := r.DB.QueryContext(ctx, `SELECT customer_id, COUNT(*) FROM voicemails GROUP BY customer_id HAVING COUNT(*)>?`, maxVoicemails)
	if err != nil {
		return err
	}
	defer rows.Close()
	over := map[int64]int{}
	for rows.Next() {
		var cust int64
		var n int
		if err := rows.Scan(&cust, &n); err != nil {
			return err
		}
		over[cust] = n - maxVoicemails
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for cust, n := range over {
		if _, err := r.DB.ExecContext(ctx, `DELETE FROM voicemails WHERE customer_id=? AND heard_at IS NOT NULL ORDER BY created_at, id LIMIT ?`, cust, n); err != nil {
			return err
		}
	}
	return nil
}

func (r *Runner) voicemailRetention(ctx context.Context, now time.Time, set map[string]string) error {
	days, _ := strconv.Atoi(set["voicemail_keep_days"])
	if days <= 0 {
		return nil
	}
	var gone int64
	for { // in small bites: a message can be megabytes
		res, err := r.DB.ExecContext(ctx, `DELETE FROM voicemails WHERE created_at<? LIMIT 200`, now.AddDate(0, 0, -days))
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if gone += n; n < 200 {
			break
		}
	}
	if gone > 0 {
		r.Event(ctx, "info", "voicemail", fmt.Sprintf("Retention removed %d voicemail messages older than %d days", gone, days))
	}
	return nil
}

// unusedPrompts deletes recordings made from a text that is in no flow of the customer any more. Those of
// the last day stay: somebody may be trying out texts right now.
func (r *Runner) unusedPrompts(ctx context.Context, now time.Time) error {
	before := now.Add(-24 * time.Hour)
	rows, err := r.DB.QueryContext(ctx, `SELECT DISTINCT customer_id FROM ivr_audio WHERE text_key<>'' AND created_at<?`, before)
	if err != nil {
		return err
	}
	defer rows.Close()
	var custs []int64
	for rows.Next() {
		var c int64
		if err := rows.Scan(&c); err != nil {
			return err
		}
		custs = append(custs, c)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	var errs []error
	for _, c := range custs {
		if err := r.unusedPromptsOf(ctx, c, before); err != nil {
			errs = append(errs, fmt.Errorf("IVR prompts of customer #%d: %w", c, err))
		}
	}
	return errors.Join(errs...)
}

func (r *Runner) unusedPromptsOf(ctx context.Context, cust int64, before time.Time) error {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// the row a save of an IVR holds too: a prompt it just found is not deleted under it
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM customers WHERE id=? FOR UPDATE`, cust).Scan(&id); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	flows, err := tx.QueryContext(ctx, `SELECT flow FROM ivrs WHERE customer_id=?`, cust)
	if err != nil {
		return err
	}
	defer flows.Close()
	q, args := `DELETE FROM ivr_audio WHERE customer_id=? AND text_key<>'' AND created_at<?`, []any{cust, before}
	for flows.Next() {
		var raw string
		if err := flows.Scan(&raw); err != nil {
			return err
		}
		f, err := ivr.Parse([]byte(raw))
		if err != nil {
			return err // what it uses is not known: delete nothing
		}
		for _, t := range f.Refs().Texts {
			q, args = q+` AND text_key<>?`, append(args, ivr.TextKey(t))
		}
	}
	if err := flows.Err(); err != nil {
		return err
	}
	flows.Close()
	res, err := tx.ExecContext(ctx, q, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		log.Printf("jobs: %d unused IVR prompts of customer #%d deleted", n, cust)
	}
	return tx.Commit()
}
