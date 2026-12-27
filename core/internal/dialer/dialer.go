// Package dialer runs outbound campaigns (P1 press-1 and AI agent calls) and talks to
// ElevenLabs. Owned by the dialer module.
//
// How a campaign call works: the runner asks Asterisk (AMI Originate) to ring
// Local/<number>@anycall-dialas. That half runs the normal route script as the
// campaign's SIP account (ACS_DIAL_AS), so prices, credit and limits apply as for
// any call. When the person answers, the other half runs [anycall-campaign]: it
// plays the message and waits for a key. The dialplan reports each step to
// /api/dialer/hook/<call>/<token>, which updates campaign_calls.
package dialer

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"anycall-switch/internal/anycall"
	"anycall-switch/internal/clock"
	"anycall-switch/internal/config"
	"anycall-switch/internal/currency"
	"anycall-switch/internal/money"
	"anycall-switch/internal/store"
)

// Originator places calls through Asterisk. *ami.Client satisfies it.
type Originator interface {
	Connected() bool
	Action(ctx context.Context, fields map[string]string) (map[string]string, error)
}

var (
	mgrMu sync.Mutex
	mgr   Originator
)

// SetManager gives the runner the Asterisk manager connection (called once at start-up).
func SetManager(o Originator) {
	mgrMu.Lock()
	mgr = o
	mgrMu.Unlock()
}

func manager() Originator {
	mgrMu.Lock()
	defer mgrMu.Unlock()
	return mgr
}

// Stuck-call limits.
const (
	ringLimit   = 100 * time.Second // dialing with no report from Asterisk
	answerLimit = 3 * time.Hour     // answered with no end report
)

// Run starts the campaign runner; it returns when ctx ends.
func Run(ctx context.Context, db *sql.DB) {
	r := &runner{db: db, last: map[int64]time.Time{}, lastNote: map[int64]string{}}
	t := time.NewTicker(200 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		func() {
			defer func() {
				if p := recover(); p != nil {
					log.Printf("dialer: panic: %v", p)
				}
			}()
			r.tick(ctx, time.Now().UTC())
		}()
	}
}

type runner struct {
	db        *sql.DB
	last      map[int64]time.Time // last dial per campaign (calls per second)
	lastSweep time.Time
	lastNote  map[int64]string
}

type campaign struct {
	id, custID, sipID        int64
	dialAs, callerID, answer string
	p1Action, p1Target       string
	aiURI, p1AIURI           string
	agentOff                 bool          // the agent it needs is switched off
	agentPays                sql.NullInt64 // customer who pays for the agent's minutes
	agentSell                money.Micro
	agentSecs, audioSecs     int
	cps                      float64
	maxConc, attempts, retry int
	startAt                  sql.NullTime
	hoursFrom, hoursTo       sql.NullString
	fee                      money.Micro
	hasAudio                 bool
	audioToken               string
}

func (r *runner) tick(ctx context.Context, now time.Time) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if now.Sub(r.lastSweep) > 5*time.Second {
		r.lastSweep = now
		r.sweep(ctx, now)
	}
	var n int
	if r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM campaigns WHERE status='running'`).Scan(&n); n == 0 {
		return
	}
	set, err := store.Settings(ctx, r.db)
	if err != nil {
		return
	}
	camps, err := r.running(ctx)
	if err != nil || len(camps) == 0 {
		return
	}
	m := manager()
	globalMax := atoi(set["campaign_max_concurrent"], 20)
	maxCPS := atof(set["campaign_max_cps"], 5)
	var globalActive int
	r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM campaign_calls WHERE finished_at IS NULL AND status IN ('dialing','answered','pressed','optout')`).Scan(&globalActive)
	for _, c := range camps {
		if c.startAt.Valid && now.Before(c.startAt.Time) {
			r.note(ctx, c.id, "Starts "+clock.Text(c.startAt.Time)+".")
			continue
		}
		if !inHours(now, c.hoursFrom, c.hoursTo) {
			r.note(ctx, c.id, "Waiting for calling hours.")
			continue
		}
		var active, ready, later int
		r.db.QueryRowContext(ctx, `SELECT
				COALESCE(SUM(finished_at IS NULL AND status IN ('dialing','answered','pressed','optout')),0),
				COALESCE(SUM(status='pending' AND (next_at IS NULL OR next_at<=?)),0),
				COALESCE(SUM(status='pending' AND next_at>?),0)
			FROM campaign_calls WHERE campaign_id=?`, now, now, c.id).Scan(&active, &ready, &later)
		if active == 0 && ready == 0 && later == 0 {
			r.db.ExecContext(ctx, `UPDATE campaigns SET status='done', status_note='Every number was called.', finished_at=? WHERE id=? AND status='running'`, now, c.id)
			delete(r.lastNote, c.id)
			continue
		}
		if ready == 0 {
			if active == 0 {
				r.note(ctx, c.id, "Waiting to call numbers again.")
			}
			continue
		}
		// no working Any Call key: the call engine would refuse every leg, so dial (and charge) nothing
		if ok, _ := anycall.Allowed(); !ok {
			r.note(ctx, c.id, "Waiting: the Any Call API key is not active (Settings → Default provider).")
			continue
		}
		if m == nil || !m.Connected() {
			r.note(ctx, c.id, "Waiting for the phone system (Asterisk manager is not connected).")
			continue
		}
		free := min(max(1, c.maxConc), globalMax) - active
		if gf := globalMax - globalActive; gf < free {
			free = gf
		}
		// an AI plan caps the customer's AI calls at once, across campaigns and inbound
		if c.answer == "ai" || c.p1Action == "ai" {
			if cap := PlanCap(ctx, r.db, c.custID); cap > 0 {
				if pf := cap - activeAICalls(ctx, r.db, c.custID); pf < free {
					free = pf
					if free <= 0 {
						r.note(ctx, c.id, fmt.Sprintf("At the AI plan's limit of %d calls at once.", cap))
					}
				}
			}
		}
		if free <= 0 {
			continue
		}
		cps := c.cps
		if cps <= 0 {
			cps = 1
		}
		if cps > maxCPS {
			cps = maxCPS
		}
		want := 1
		if last, seen := r.last[c.id]; seen {
			want = int(now.Sub(last).Seconds() * cps)
		}
		if want <= 0 {
			continue
		}
		want = min(want, free, ready)
		r.note(ctx, c.id, "")
		for i := 0; i < want; i++ {
			placed, stop := r.dialNext(ctx, m, c, set, now)
			if placed {
				globalActive++
				r.last[c.id] = now
			}
			if stop {
				break
			}
		}
	}
}

// note sets the campaign's status line, writing only when it changes.
// reACDial is the dial code of an agent kept at Any Call ("AI12").
var reACDial = regexp.MustCompile(`^AI[0-9]{1,9}$`)

// AnyCallTrunk is the endpoint of the first active trunk to Any Call ("carrier-3"), or "".
func AnyCallTrunk(ctx context.Context, db *sql.DB) string {
	var id int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM carriers WHERE status='active' AND (host='anycallagency.org' OR host LIKE '%.anycallagency.org')
		ORDER BY id LIMIT 1`).Scan(&id); err != nil {
		return ""
	}
	return fmt.Sprintf("carrier-%d", id)
}

func (r *runner) note(ctx context.Context, id int64, text string) {
	if old, ok := r.lastNote[id]; ok && old == text {
		return
	}
	r.lastNote[id] = text
	r.db.ExecContext(ctx, `UPDATE campaigns SET status_note=? WHERE id=? AND status='running'`, text, id)
}

func (r *runner) running(ctx context.Context) ([]campaign, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT c.id, c.customer_id, c.sip_account_id, COALESCE(s.username,''), c.caller_id, c.answer_with,
			c.press1_action, c.press1_target, COALESCE(a.sip_uri,''), COALESCE(p.sip_uri,''),
			c.cps, c.max_concurrent, c.attempts, c.retry_minutes, c.start_at, c.hours_from, c.hours_to, c.fee_per_call,
			c.audio IS NOT NULL AND LENGTH(c.audio) > 44, c.audio_token, c.audio_seconds,
			COALESCE(IF(c.answer_with='ai', a.status, p.status),'')='disabled', IF(c.answer_with='ai', a.customer_id, p.customer_id),
			COALESCE(IF(c.answer_with='ai', a.sell_per_min, p.sell_per_min),0), COALESCE(IF(c.answer_with='ai', a.max_seconds, p.max_seconds),0)
		FROM campaigns c
		LEFT JOIN sip_accounts s ON s.id=c.sip_account_id AND s.status='active'
		LEFT JOIN ai_agents a ON a.id=c.agent_id
		LEFT JOIN ai_agents p ON p.id=c.press1_agent_id AND c.press1_action='ai'
		WHERE c.status='running' ORDER BY c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []campaign
	for rows.Next() {
		var c campaign
		var fee, sell string
		if err := rows.Scan(&c.id, &c.custID, &c.sipID, &c.dialAs, &c.callerID, &c.answer, &c.p1Action, &c.p1Target, &c.aiURI, &c.p1AIURI,
			&c.cps, &c.maxConc, &c.attempts, &c.retry, &c.startAt, &c.hoursFrom, &c.hoursTo, &fee, &c.hasAudio, &c.audioToken,
			&c.audioSecs, &c.agentOff, &c.agentPays, &sell, &c.agentSecs); err != nil {
			return nil, err
		}
		c.fee, _ = money.Parse(fee)
		c.agentSell, _ = money.Parse(sell)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	// agents kept at Any Call have the dial code AI<id>: the call goes out on the Any Call trunk
	acTrunk, acMissing := "", map[int64]bool{}
	for i := range out {
		for _, u := range []*string{&out[i].aiURI, &out[i].p1AIURI} {
			if !reACDial.MatchString(*u) {
				continue
			}
			if acTrunk == "" {
				acTrunk = AnyCallTrunk(ctx, r.db)
			}
			if acTrunk == "" {
				acMissing[out[i].id] = true
				continue
			}
			*u = "PJSIP/" + *u + "@" + acTrunk
		}
	}
	// a problem that stops a campaign pauses it with the reason
	var ok []campaign
	for _, c := range out {
		why := ""
		switch {
		case acMissing[c.id]:
			why = "The AI agent is kept at Any Call, but there is no active trunk to Any Call (host sip.anycallagency.org). Add or switch on that trunk."
		case c.dialAs == "":
			why = "The SIP account it dials as is missing or disabled."
		case c.answer == "ivr" && (!c.hasAudio || c.audioToken == ""):
			why = "The message audio is missing."
		case c.agentOff:
			why = "The AI agent is switched off. Enable it, then start the campaign again."
		case c.answer == "ai" && c.aiURI == "":
			why = "The AI agent has no SIP address, so calls cannot reach it."
		case c.answer == "ivr" && c.p1Action == "ai" && c.p1AIURI == "":
			why = "The press-1 AI agent has no SIP address."
		}
		if why != "" {
			r.db.ExecContext(ctx, `UPDATE campaigns SET status='paused', status_note=? WHERE id=?`, why, c.id)
			continue
		}
		ok = append(ok, c)
	}
	return ok, nil
}

// dialNext claims one ready number and asks Asterisk to call it. stop = no more calls for this campaign now.
func (r *runner) dialNext(ctx context.Context, m Originator, c campaign, set map[string]string, now time.Time) (placed, stop bool) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, true
	}
	defer tx.Rollback()
	var id int64
	var number, name, feeRaw string
	err = tx.QueryRowContext(ctx, `SELECT id, number, name, fee FROM campaign_calls WHERE campaign_id=? AND status='pending' AND (next_at IS NULL OR next_at<=?)
		ORDER BY next_at IS NOT NULL, next_at, id LIMIT 1 FOR UPDATE`, c.id, now).Scan(&id, &number, &name, &feeRaw)
	if err != nil {
		return false, true
	}
	var dnc int
	tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM dnc_numbers WHERE number=? AND customer_id IN (0, ?)`, number, c.custID).Scan(&dnc)
	if dnc > 0 {
		tx.ExecContext(ctx, `UPDATE campaign_calls SET status='dnc', finished_at=?, note='On the do-not-call list.' WHERE id=?`, now, id)
		return false, tx.Commit() != nil
	}
	paid, _ := money.Parse(feeRaw)
	fee := c.fee
	if paid != 0 {
		fee = 0
	}
	// money held for calls in progress cannot pay for one more
	if broke, wait, err := r.moneyFor(ctx, tx, c, number, fee); err != nil {
		return false, true
	} else if broke {
		tx.Rollback()
		r.pause(ctx, c.id, noMoney)
		return false, true
	} else if wait {
		tx.Rollback()
		r.note(ctx, c.id, waitHeld)
		return false, true
	}
	if fee > 0 {
		if err := ChargeTx(ctx, tx, c.custID, -c.fee, "campaign", fmt.Sprintf("Campaign #%d call to %s", c.id, number), true); err != nil {
			tx.Rollback()
			if err == ErrHeld { // a call began since moneyFor looked
				r.note(ctx, c.id, waitHeld)
			} else {
				r.pause(ctx, c.id, err.Error())
			}
			return false, true
		}
		if _, err := tx.ExecContext(ctx, `UPDATE campaign_calls SET fee=? WHERE id=?`, c.fee.String(), id); err != nil {
			return false, true
		}
	}
	token := randHex(16)
	if _, err := tx.ExecContext(ctx, `UPDATE campaign_calls SET status='dialing', attempts=attempts+1, token=?, dialed_at=?, answered_at=NULL, finished_at=NULL,
			billsec=0, dtmf='', note='' WHERE id=?`, token, now, id); err != nil {
		return false, true
	}
	if err := tx.Commit(); err != nil {
		return false, true
	}
	wallet().Posted(c.custID, fee)

	base := HookBase(set)
	vars := []string{
		"__ACS_DIAL_AS=" + c.dialAs,
		fmt.Sprintf("ACS_CALL=%d", id),
		fmt.Sprintf("ACS_HOOK=%s/api/dialer/hook/%d/%s", base, id, token),
		"ACS_MODE=" + c.answer,
	}
	if c.answer == "ai" {
		vars = append(vars, "ACS_AI_URI="+c.aiURI)
	} else {
		vars = append(vars, fmt.Sprintf("ACS_AUDIO=%s/api/dialer/audio/%d/%s.wav", base, c.id, c.audioToken), "ACS_P1="+c.p1Action)
		switch c.p1Action {
		case "number", "sip":
			vars = append(vars, "ACS_P1_TARGET="+c.p1Target)
		case "ai":
			vars = append(vars, "ACS_P1_TARGET="+c.p1AIURI)
		}
	}
	if c.agentSecs > 0 {
		// the phone call never needs to outlast its message and agent: hold money for no more than that
		secs := int(AIMinutes(c.agentSecs))*60 + 60
		if c.answer != "ai" {
			secs += c.audioSecs + 300 // time to listen and press a key
		}
		vars = append(vars, fmt.Sprintf("__ACS_MAX_SECS=%d", secs))
	}
	cid := c.callerID
	if cid == "" {
		cid = "anonymous"
	}
	fields := map[string]string{
		"Action":   "Originate",
		"Channel":  "Local/" + number + "@anycall-dialas/n",
		"Context":  "anycall-campaign",
		"Exten":    "s",
		"Priority": "1",
		"CallerID": fmt.Sprintf("\"%s\" <%s>", safeName(name), cid),
		"Timeout":  "45000",
		"Async":    "true",
		"Variable": strings.Join(vars, ","),
	}
	octx, cancel := context.WithTimeout(ctx, 8*time.Second)
	res, err := m.Action(octx, fields)
	cancel()
	if err == nil && res["Response"] != "Success" {
		err = fmt.Errorf("%s", res["Message"])
	}
	if err != nil {
		// Asterisk never took the call: put it back without using up an attempt
		r.db.ExecContext(ctx, `UPDATE campaign_calls SET status='pending', attempts=attempts-1, next_at=?, token='', note=? WHERE id=? AND status='dialing'`,
			now.Add(30*time.Second), clip("Asterisk did not take the call: "+err.Error(), 160), id)
		return false, true
	}
	return true, false
}

const waitHeld = "Waiting: the balance is held for calls in progress."

// moneyFor checks the money for one more call: its fee and, with an AI agent, the first AI minute of
// this call and of the calls still ringing. broke = the customer's money is used up; wait = calls in
// progress hold it.
func (r *runner) moneyFor(ctx context.Context, tx *sql.Tx, c campaign, number string, fee money.Micro) (broke, wait bool, err error) {
	avail, err := Available(ctx, tx, c.custID)
	if err != nil {
		return false, false, err
	}
	need, ringing := fee, money.Micro(0)
	if c.agentPays.Valid && c.agentPays.Int64 == c.custID {
		rate, free, err := aiRate(ctx, tx, c.custID, c.agentSell)
		if err != nil {
			return false, false, err
		}
		n, err := aiPending(ctx, tx, c.custID, 0)
		if err != nil {
			return false, false, err
		}
		tel := wallet().FirstMinute(ctx, tx, c.custID, number)
		ringing = AIPrice(rate, free, n) + tel*money.Micro(n)
		need += AIPrice(rate, max(free-n, 0), 1) + tel
	}
	held, due := wallet().Held(c.custID)
	return avail-due-need <= 0, avail-held-ringing-need <= 0, nil
}

func (r *runner) pause(ctx context.Context, id int64, why string) {
	r.db.ExecContext(ctx, `UPDATE campaigns SET status='paused', status_note=? WHERE id=?`, clip(why, 250), id)
	delete(r.lastNote, id)
}

// sweep closes calls Asterisk never reported on.
func (r *runner) sweep(ctx context.Context, now time.Time) {
	rows, err := r.db.QueryContext(ctx, `SELECT cc.id, cc.status, cc.number, c.customer_id FROM campaign_calls cc JOIN campaigns c ON c.id=cc.campaign_id
		WHERE cc.finished_at IS NULL AND ((cc.status='dialing' AND cc.dialed_at < ?) OR (cc.status IN ('answered','pressed','optout') AND cc.answered_at < ?))`,
		now.Add(-ringLimit), now.Add(-answerLimit))
	if err != nil {
		return
	}
	type stuck struct {
		id, custID     int64
		status, number string
	}
	var list []stuck
	for rows.Next() {
		var s stuck
		rows.Scan(&s.id, &s.status, &s.number, &s.custID)
		list = append(list, s)
	}
	rows.Close()
	for _, s := range list {
		if wallet().Dialling(s.custID, s.number) {
			continue // still up: the report was lost while the switch restarted, the end report follows
		}
		if s.status == "dialing" {
			FinishAttempt(ctx, r.db, s.id, "failed", "No report from the phone system.", now)
		} else {
			r.db.ExecContext(ctx, `UPDATE campaign_calls SET finished_at=? WHERE id=?`, now, s.id)
		}
	}
}

// FinishAttempt records a call that was not answered. When attempts remain it goes back in the queue.
func FinishAttempt(ctx context.Context, db *sql.DB, callID int64, status, note string, now time.Time) error {
	var tries, most, retry int
	var campStatus string
	err := db.QueryRowContext(ctx, `SELECT cc.attempts, c.attempts, c.retry_minutes, c.status FROM campaign_calls cc JOIN campaigns c ON c.id=cc.campaign_id
		WHERE cc.id=?`, callID).Scan(&tries, &most, &retry, &campStatus)
	if err != nil {
		return err
	}
	if tries < most && campStatus != "stopped" {
		_, err = db.ExecContext(ctx, `UPDATE campaign_calls SET status='pending', next_at=?, finished_at=?, token='', note=? WHERE id=? AND status='dialing'`,
			now.Add(time.Duration(max(retry, 1))*time.Minute), now, clip(strings.TrimSpace(note+" Will try again."), 160), callID)
		return err
	}
	_, err = db.ExecContext(ctx, `UPDATE campaign_calls SET status=?, finished_at=?, token='', note=? WHERE id=? AND status='dialing'`,
		status, now, clip(note, 160), callID)
	return err
}

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Available is what a customer may still spend: balance, plus the credit limit on postpaid.
func Available(ctx context.Context, q rowQuerier, custID int64) (money.Micro, error) {
	var bal, credit, billing string
	if err := q.QueryRowContext(ctx, `SELECT balance, credit_limit, billing FROM customers WHERE id=?`, custID).Scan(&bal, &credit, &billing); err != nil {
		return 0, err
	}
	b, _ := money.Parse(bal)
	if billing == "postpaid" {
		c, _ := money.Parse(credit)
		b += c
	}
	return b, nil
}

// ErrHeld: the balance would cover it, but calls in progress hold the money.
var ErrHeld = errors.New("Not enough balance: a part of it is held for calls in progress. Try again when they are over, or top up.")

// ChargeTx changes a customer's balance by amt (negative = charge) and writes the ledger row.
// With mustCover, a charge is refused when the customer cannot cover it, or only with money that is held
// for calls in progress (ErrHeld).
func ChargeTx(ctx context.Context, tx *sql.Tx, custID int64, amt money.Micro, kind, note string, mustCover bool) error {
	var bal, credit, billing string
	if err := tx.QueryRowContext(ctx, `SELECT balance, credit_limit, billing FROM customers WHERE id=? FOR UPDATE`, custID).Scan(&bal, &credit, &billing); err != nil {
		return err
	}
	b, _ := money.Parse(bal)
	avail := b
	if billing == "postpaid" {
		c, _ := money.Parse(credit)
		avail += c
	}
	if mustCover && amt < 0 && avail+amt < 0 {
		return fmt.Errorf("Not enough balance (needs %s, available %s). Top up, then start the campaign again.", currency.Exact(-amt, currency.Code()), currency.Exact(avail, currency.Code()))
	}
	if mustCover && amt < 0 && avail-Held(custID)+amt < 0 {
		return ErrHeld
	}
	after := b + amt
	if _, err := tx.ExecContext(ctx, `UPDATE customers SET balance=? WHERE id=?`, after.String(), custID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO ledger (customer_id, kind, amount, balance_after, note, paid, invoice_no, created_by) VALUES (?,?,?,?,?,0,'','system')`,
		custID, kind, amt.String(), after.String(), clip(note, 255))
	return err
}

// HookBase is the address the dialplan uses to reach this switch.
func HookBase(set map[string]string) string {
	if v := strings.TrimRight(strings.TrimSpace(set["dialer_hook_url"]), "/"); v != "" {
		return v
	}
	// the same place the switch read its own address from (environment, then the config file)
	listen := config.Load(config.DefaultFile).Listen
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "http://127.0.0.1:8080"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// inHours reports whether now (server local time) is inside the campaign's calling hours.
func inHours(now time.Time, from, to sql.NullString) bool {
	if !from.Valid || !to.Valid || from.String == "" || to.String == "" || from.String == to.String {
		return true
	}
	cur := now.In(clock.Server()).Format("15:04:05")
	f, t := from.String, to.String
	if f < t {
		return cur >= f && cur < t
	}
	return cur >= f || cur < t // overnight window
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// RandHex is a random hex string of n bytes.
func RandHex(n int) string { return randHex(n) }

func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '"' || r == ',' || r == '<' || r == '>' || r == '\\' || r < 32 {
			return -1
		}
		return r
	}, clip(s, 40))
}

func atoi(s string, def int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && n > 0 {
		return n
	}
	return def
}

func atof(s string, def float64) float64 {
	if f, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil && f > 0 {
		return f
	}
	return def
}
