package agi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"anycall-switch/internal/money"
	"anycall-switch/internal/rating"
)

// Calls in progress survive this program. Asterisk keeps a call up when the call engine goes away
// (every update restarts it), so what is needed to bill the call is saved in open_calls before each
// Dial and deleted in the transaction that writes the call record: one record, one charge.
//
// The engine finishes a normal call itself and then clears the channel variable ACS_OPEN. When it did
// not (restart, crash, database down), the dialplan's hangup extension finds ACS_OPEN still set and
// leaves the result of the call in Asterisk's own database (family acs-end), which needs neither this
// program nor MariaDB and survives a restart of Asterisk. At start the saved calls are loaded, so
// their money, limits and hang-up button stay, and the sweeper closes each one from that report.
// If Asterisk died without leaving a report, only the time the call is known to have lasted is charged.

const (
	endFamily  = "acs-end"
	hookFamily = "acs-hook" // campaign calls that ended while this program was away
	seenKey    = "calls_seen_at"
)

// PBX is the part of the Asterisk manager the sweeper uses. *ami.Client satisfies it.
type PBX interface {
	Connected() bool
	Command(ctx context.Context, cmd string) (string, error)
}

// savedCall is the open_calls row's JSON: all that finishing the call needs.
type savedCall struct {
	Live  LiveCall
	Line  int64 // SIP account whose "calls at once" the call uses, 0 = none
	OnNet bool  `json:",omitempty"`
	Main  callRecord
	Fwd   *callRecord `json:",omitempty"` // second record of a number forwarded to a phone number
	Try   attempt
	IVR   *ivrCall `json:",omitempty"`
}

type savedRecord struct {
	ID, Dir, Src, Dst, Prefix, Destination, Disposition, Reason string
	Started                                                     time.Time
	Cust, SIP, Carrier, Plan, DID                               sql.NullInt64
	Sell, Buy                                                   rating.Rate
	Tries                                                       []attempt `json:",omitempty"`
	Ended                                                       time.Time `json:",omitzero"` // of a leg that is over: an earlier forward of an IVR
	Billsec                                                     int       `json:",omitempty"`
}

func (r callRecord) MarshalJSON() ([]byte, error) {
	return json.Marshal(savedRecord{r.uniqueid, r.dir, r.src, r.dst, r.prefix, r.destination, r.disposition, r.reason,
		r.started, r.custID, r.sipID, r.carrierID, r.planID, r.did, r.sell, r.buy, r.tries, r.ended, r.billsec})
}

func (r *callRecord) UnmarshalJSON(b []byte) error {
	var s savedRecord
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	*r = callRecord{uniqueid: s.ID, dir: s.Dir, src: s.Src, dst: s.Dst, prefix: s.Prefix, destination: s.Destination,
		disposition: s.Disposition, reason: s.Reason, started: s.Started, custID: s.Cust, sipID: s.SIP, carrierID: s.Carrier,
		planID: s.Plan, did: s.DID, sell: s.Sell, buy: s.Buy, tries: s.Tries, ended: s.Ended, billsec: s.Billsec}
	if !s.Ended.IsZero() {
		r.duration = int(s.Ended.Sub(s.Started).Seconds())
	}
	return nil
}

type savedAttempt struct {
	Seq            int
	Carrier        sql.NullInt64
	Started        time.Time
	Seconds        int
	Status, Note   string
	SIPCode, Cause sql.NullInt64
}

func (a attempt) MarshalJSON() ([]byte, error) {
	return json.Marshal(savedAttempt{a.seq, a.carrierID, a.started, a.seconds, a.dialStatus, a.note, a.sipCode, a.cause})
}

func (a *attempt) UnmarshalJSON(b []byte) error {
	var s savedAttempt
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	*a = attempt{s.Seq, s.Carrier, s.Started, s.Seconds, s.Status, s.SIPCode, s.Cause, s.Note}
	return nil
}

// ---------------------------------------------------------------- one call, start to end

// begin counts a call as in progress: its money, channels and Live Calls entry. Caller holds e.mu.
func (e *Engine) begin(l *LiveCall) {
	e.seq++
	l.ID = strconv.FormatInt(e.seq, 10)
	e.live[l.ID] = l
	e.byUID[l.uid] = l
	e.reserved[l.CustomerID] += l.hold
	if !l.onNet {
		e.custCh[l.CustomerID]++
	}
	if l.line > 0 {
		e.sipCh[l.line]++
	}
}

// release undoes begin and remembers what the call cost: a balance read before that charge was
// posted must not be spent again. Caller holds e.mu.
func (e *Engine) release(l *LiveCall, charge money.Micro) {
	if l.closed {
		return
	}
	l.closed = true
	e.setHold(l, 0)
	e.postedLocked(l.CustomerID, charge)
	e.free(l)
	if e.byUID[l.uid] == l {
		delete(e.byUID, l.uid)
	}
}

// free gives back the channels of a call that is over. Caller holds e.mu.
func (e *Engine) free(l *LiveCall) {
	if l.off {
		return
	}
	l.off = true
	if !l.onNet {
		e.custCh[l.CustomerID]--
	}
	e.useLine(l, 0)
	delete(e.live, l.ID)
}

// setHold changes the money held for a call. Caller holds e.mu.
func (e *Engine) setHold(l *LiveCall, hold money.Micro) {
	e.reserved[l.CustomerID] += hold - l.hold
	if e.reserved[l.CustomerID] <= 0 {
		delete(e.reserved, l.CustomerID)
	}
	l.hold = hold
}

// useLine changes which SIP account's limit the call counts against (0 = none). Caller holds e.mu.
func (e *Engine) useLine(l *LiveCall, sipID int64) {
	if l.line > 0 {
		e.sipCh[l.line]--
		e.wakeQueues()
	}
	if sipID > 0 {
		e.sipCh[sipID]++
	}
	l.line = sipID
}

// dial saves the call and runs one Dial. It returns the dial status, or lost = true when Asterisk
// did not tell how the call ended: the sweeper finishes such a call.
func (e *Engine) dial(s *session, l *LiveCall, rec *callRecord, fwd *callRecord, at attempt, secs int, args string) (status string, lost bool) {
	if l.saved { // not the first Dial of the call: Asterisk keeps the SIP codes of the earlier ones
		s.exec(5*time.Second, "HangupCauseClear", "")
	}
	if l.ivr != nil {
		s.set(talkVar, "")
		e.mu.Lock()
		l.answered, l.noted = time.Time{}, false
		e.mu.Unlock()
	}
	e.save(s, l, rec, fwd, at)
	s.exec(time.Duration(secs+120)*time.Second, "Dial", args)
	status = s.get("${DIALSTATUS}")
	return status, s.lost != nil
}

// save writes the call to open_calls. A database that does not answer must not stop the call.
func (e *Engine) save(s *session, l *LiveCall, rec *callRecord, fwd *callRecord, at attempt) {
	e.mu.Lock()
	first := !l.saved
	l.saved = true // from here on a row may exist, also when the insert reports an error
	l.rec, l.try, l.fwd = *rec, at, nil
	if fwd != nil {
		f := *fwd
		l.fwd = &f
	}
	hold, data := l.hold, l.toSave()
	e.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	if _, err := e.DB.ExecContext(ctx, `INSERT INTO open_calls (uniqueid, customer_id, channel, hold, started_at, data) VALUES (?,?,?,?,?,?)
		ON DUPLICATE KEY UPDATE hold=VALUES(hold), data=VALUES(data)`,
		l.uid, l.CustomerID, trim(l.Channel, 120), hold.String(), l.StartedAt, data); err != nil {
		log.Printf("calls: %s goes on without a saved copy: %v", l.uid, err)
	}
	if first {
		s.set("ACS_OPEN", l.uid)
	}
}

// toSave is the call as open_calls keeps it. Caller holds e.mu.
func (l *LiveCall) toSave() string {
	data, _ := json.Marshal(savedCall{Live: *l, Line: l.line, OnNet: l.onNet, Main: l.rec, Fwd: l.fwd, Try: l.try, IVR: l.ivr})
	return string(data)
}

// end writes the records of a finished call and tells the dialplan nothing is left to do.
func (e *Engine) end(s *session, l *LiveCall, recs ...callRecord) {
	dialled := l.saved
	if err := e.settle(l, recs); err != nil {
		log.Printf("cdr %s: %v (will be tried again)", l.uid, err)
		e.mu.Lock()
		l.final, l.saved = recs, true
		e.mu.Unlock()
		return
	}
	if dialled {
		s.set("ACS_OPEN", "")
	}
}

// leave runs when the engine's work on a call is over: a call it did not finish goes to the sweeper.
func (e *Engine) leave(l *LiveCall) {
	e.mu.Lock()
	lost, saved := !l.closed, l.saved
	if lost {
		l.seen, l.orphan = time.Now().UTC(), true
		if !saved {
			l.final = l.notDialled()
		}
	}
	e.mu.Unlock()
	if lost && saved {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		e.DB.ExecContext(ctx, `UPDATE open_calls SET seen_at=UTC_TIMESTAMP(3) WHERE uniqueid=?`, l.uid)
	}
}

// settle writes a call's records, takes the money and forgets the saved copy, all in one transaction,
// then lets go of the held money and channels. Running it twice for one call changes nothing.
func (e *Engine) settle(l *LiveCall, recs []callRecord) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	written := false
	if l.saved {
		res, err := tx.ExecContext(ctx, `DELETE FROM open_calls WHERE uniqueid=?`, l.uid)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 { // never saved (database trouble), or written by an earlier try
			if written, err = cdrExists(ctx, tx, recs[0]); err != nil {
				return err
			}
		}
	}
	var total money.Micro
	for i := 0; !written && i < len(recs); i++ {
		charge, err := e.cdrTx(ctx, tx, recs[i])
		if err != nil {
			return err
		}
		total += charge
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	e.mu.Lock()
	e.release(l, total)
	e.mu.Unlock()
	return nil
}

const (
	setAsideAfter = 3 // refusals before a call stops taking a channel
	retryLongest  = time.Minute
)

// finish writes the records of a lost call. A record the database refuses is tried again later and
// does not keep the other calls waiting. false: the database is away, the whole round can stop.
func (e *Engine) finish(ctx context.Context, l *LiveCall, recs []callRecord) bool {
	err := e.settle(l, recs)
	if err == nil {
		return true
	}
	log.Printf("cdr %s: %v (will be tried again)", l.uid, err)
	var refused *mysql.MySQLError
	if !errors.As(err, &refused) {
		c, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if e.DB.PingContext(c) != nil {
			return false
		}
	}
	if e.later(l, recs, time.Now()) {
		if _, err := e.DB.ExecContext(ctx, `INSERT INTO system_events (severity, scope, message) VALUES ('warning','calls',?)`,
			fmt.Sprintf("The record of call %s (customer #%d) cannot be saved. The switch keeps trying; the reason is in its log.", l.uid, l.CustomerID)); err != nil {
			log.Printf("calls: event not saved: %v", err)
		}
	}
	return true
}

// later plans the next try for a call's records. The call itself is over: after a few tries it gives
// its channels back and holds only what it cost. It reports true at that moment.
func (e *Engine) later(l *LiveCall, recs []callRecord, now time.Time) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	l.final, l.saved = recs, true
	l.fails++
	l.retry = now.Add(min(time.Second<<min(l.fails, 10), retryLongest))
	if l.fails != setAsideAfter {
		return false
	}
	var cost money.Micro
	for i := range recs {
		cost += recs[i].charge()
	}
	e.setHold(l, cost)
	e.free(l)
	return true
}

func cdrExists(ctx context.Context, tx *sql.Tx, r callRecord) (bool, error) {
	var id int64
	t := r.started.UTC().Truncate(time.Second)
	err := tx.QueryRowContext(ctx, `SELECT id FROM cdrs WHERE started_at BETWEEN ? AND ? AND uniqueid=? LIMIT 1`,
		t.Add(-time.Second), t.Add(2*time.Second), r.uniqueid).Scan(&id)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

// ---------------------------------------------------------------- money posted moments ago

type posting struct {
	at  time.Time
	amt money.Micro
}

// Posted remembers money just taken from a customer. A call that read the balance before that must
// not count the money as still there.
func (e *Engine) Posted(custID int64, amt money.Micro) {
	e.mu.Lock()
	e.postedLocked(custID, amt)
	e.mu.Unlock()
}

func (e *Engine) postedLocked(custID int64, amt money.Micro) {
	if amt <= 0 {
		return
	}
	now := time.Now()
	keep := e.posted[custID][:0]
	for _, p := range e.posted[custID] {
		if now.Sub(p.at) < time.Minute {
			keep = append(keep, p)
		}
	}
	e.posted[custID] = append(keep, posting{now, amt})
}

// postedSince is the money taken since t. Caller holds e.mu.
func (e *Engine) postedSince(custID int64, t time.Time) money.Micro {
	var sum money.Micro
	for _, p := range e.posted[custID] {
		if !p.at.Before(t) {
			sum += p.amt
		}
	}
	return sum
}

// ---------------------------------------------------------------- after a restart

// Load takes over the calls that were in progress when the program stopped, and the money held for
// AI minutes. It runs before the first new call is accepted.
func (e *Engine) Load(ctx context.Context) error {
	var raw string
	e.DB.QueryRowContext(ctx, `SELECT v FROM settings WHERE k=?`, seenKey).Scan(&raw)
	seen, _ := time.Parse(time.RFC3339, raw)
	rows, err := e.DB.QueryContext(ctx, `SELECT uniqueid, hold, answered_at, seen_at, data FROM open_calls`)
	if err != nil {
		return err
	}
	defer rows.Close()
	n := 0
	e.mu.Lock()
	defer e.mu.Unlock()
	for rows.Next() {
		var uid, hold, data string
		var answered, seenAt sql.NullTime
		if err := rows.Scan(&uid, &hold, &answered, &seenAt, &data); err != nil {
			return err
		}
		var sc savedCall
		if err := json.Unmarshal([]byte(data), &sc); err != nil {
			log.Printf("calls: saved call %s cannot be read: %v", uid, err)
			continue
		}
		l := sc.Live
		l.uid, l.line, l.onNet, l.rec, l.fwd, l.try, l.ivr = uid, sc.Line, sc.OnNet, sc.Main, sc.Fwd, sc.Try, sc.IVR
		l.hold, _ = money.Parse(hold)
		l.answered, l.noted = answered.Time, answered.Valid
		l.saved, l.orphan, l.seen = true, true, l.StartedAt
		if seenAt.Valid {
			l.seen = seenAt.Time
		} else if seen.After(l.seen) {
			l.seen = seen
		}
		e.begin(&l)
		n++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if n > 0 {
		log.Printf("calls: %d calls were in progress when the switch stopped; following them", n)
	}
	return e.loadAIHolds(ctx)
}

// Answered notes that the called side (its channel) picked up (manager event DialEnd).
func (e *Engine) Answered(uid, channel string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if l := e.byUID[uid]; l != nil && l.answered.IsZero() {
		l.answered = time.Now().UTC()
		if l.ivr != nil {
			e.lineAnswered(l, channel)
		}
	}
}

// OnEvent takes the manager's events (cmd/anycall-switch subscribes to DialEnd).
func (e *Engine) OnEvent(ev map[string]string) {
	if ev["Event"] == "DialEnd" && ev["DialStatus"] == "ANSWER" {
		e.Answered(ev["Uniqueid"], ev["DestChannel"])
	}
}

// RunOpen finishes calls the engine lost sight of, until ctx ends.
func (e *Engine) RunOpen(ctx context.Context, pbx PBX) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for i := 0; ; i++ {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		func() {
			defer func() {
				if p := recover(); p != nil {
					log.Printf("calls: panic: %v", p)
				}
			}()
			c, cancel := context.WithTimeout(ctx, 60*time.Second)
			defer cancel()
			if i%3 == 0 {
				e.noteProgress(c, pbx.Connected())
			}
			// without a lost call Asterisk is asked only every 5 minutes, for reports nobody waits for
			if e.orphans() != nil || i%150 == 1 {
				e.sweep(c, pbx, i%3 == 1)
			}
		}()
	}
}

// orphans are the lost calls to look at now.
func (e *Engine) orphans() []*LiveCall {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []*LiveCall
	now := time.Now()
	for _, l := range e.byUID {
		if l.orphan && !l.retry.After(now) {
			out = append(out, l)
		}
	}
	return out
}

// noteProgress saves what would prove a call's length if the whole server went down: when it was
// answered (once) and that the switch still saw its calls now. Two small writes for all calls together.
func (e *Engine) noteProgress(ctx context.Context, connected bool) {
	e.mu.Lock()
	n := len(e.live)
	var list []*LiveCall
	var args []any
	lines := map[string]string{} // calls from an IVR: now it is known which SIP account answered
	for _, l := range e.live {
		if l.saved && !l.noted && !l.answered.IsZero() && len(list) < 500 {
			list = append(list, l)
			args = append(args, l.uid, l.answered)
			if l.ivr != nil {
				lines[l.uid] = l.toSave()
			}
		}
	}
	for _, l := range list {
		args = append(args, l.uid)
	}
	e.mu.Unlock()
	if n == 0 {
		return
	}
	for uid, data := range lines {
		e.DB.ExecContext(ctx, `UPDATE open_calls SET data=? WHERE uniqueid=?`, data, uid) // never an INSERT: the call may be over
	}
	if len(list) > 0 {
		q := `UPDATE open_calls SET answered_at = CASE uniqueid` + strings.Repeat(` WHEN ? THEN ?`, len(list)) +
			` END WHERE uniqueid IN (?` + strings.Repeat(`,?`, len(list)-1) + `)`
		if _, err := e.DB.ExecContext(ctx, q, args...); err == nil {
			e.mu.Lock()
			for _, l := range list {
				l.noted = true
			}
			e.mu.Unlock()
		}
	}
	if !connected { // Asterisk may be down: nothing proves that the calls are still up
		return
	}
	e.DB.ExecContext(ctx, `INSERT INTO settings (k, v) VALUES (?, ?) ON DUPLICATE KEY UPDATE v=VALUES(v)`, seenKey, time.Now().UTC().Format(time.RFC3339))
}

// sweep closes lost calls: from the report the dialplan left, or, when the channel is gone without
// one, from what is known.
func (e *Engine) sweep(ctx context.Context, pbx PBX, list bool) {
	open := e.orphans()
	var rest []*LiveCall
	for _, l := range open {
		if l.final == nil {
			rest = append(rest, l)
		} else if !e.finish(ctx, l, l.final) {
			return
		}
	}
	now := time.Now().UTC()
	if !pbx.Connected() {
		for _, l := range rest { // no manager connection at all: stop holding money once the call must be over
			if now.Sub(l.StartedAt) > time.Duration(l.MaxSeconds)*time.Second+30*time.Minute {
				if !e.finish(ctx, l, l.vanished()) {
					return
				}
			}
		}
		return
	}
	// channels first, then reports: a call that ended in between has its report by now
	var up map[string]chanState
	if list {
		if out, err := pbx.Command(ctx, "core show channels concise"); err == nil {
			up = parseChannels(out)
		}
	}
	out, err := pbx.Command(ctx, "database show "+endFamily)
	if err != nil {
		return
	}
	reports := parseFamily(out, endFamily)
	for _, l := range rest {
		rep, reported := reports[l.uid]
		var recs []callRecord
		if reported {
			recs = l.reported(parseEnd(rep))
		} else if up == nil {
			continue
		} else if state, ok := up[l.uid]; ok {
			e.mu.Lock()
			l.seen = now
			// answered while the switch was away: at the latest now. An IVR answers its callers
			// itself, so there only a connected caller has somebody on the other side.
			if state.up && l.answered.IsZero() && (l.ivr == nil || state.talking) {
				l.answered = now
			}
			e.mu.Unlock()
			continue
		} else {
			recs = l.vanished()
		}
		if !e.finish(ctx, l, recs) {
			return
		}
	}
	for uid := range reports {
		e.mu.Lock()
		l := e.byUID[uid]
		e.mu.Unlock()
		if l == nil && reUID.MatchString(uid) { // written, here or by the engine itself
			pbx.Command(ctx, "database del "+endFamily+" "+uid)
		}
	}
	e.replayHooks(ctx, pbx)
}

var reUID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

type chanState struct {
	up      bool // answered
	talking bool // connected to another channel
}

// parseChannels reads "core show channels concise": the state of each channel by its unique id.
func parseChannels(out string) map[string]chanState {
	up := map[string]chanState{}
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Split(strings.TrimSpace(line), "!"); len(f) >= 14 {
			up[f[len(f)-1]] = chanState{f[4] == "Up", f[len(f)-2] != ""}
		}
	}
	return up
}

// parseFamily reads "database show <family>": key -> value.
func parseFamily(out, family string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if key, found := strings.CutPrefix(strings.TrimSpace(k), "/"+family+"/"); ok && found {
			m[key] = strings.TrimSpace(v)
		}
	}
	return m
}

// endReport is what the dialplan (anycall-report) saw when the channel hung up.
type endReport struct {
	ended              time.Time
	status             string
	secs               int
	cause, sipCode     sql.NullInt64
	hangupSource, byOp string
	// for calls answered by an IVR
	exact  time.Time // ended, to the millisecond
	talk   time.Time // when a forward was answered
	callee string    // the channel that answered
}

func parseEnd(v string) endReport {
	f := append(strings.Split(v, "|"), make([]string, 10)...)
	r := endReport{status: f[1], secs: atoiDef(f[2], 0), cause: nullInt(f[3]), sipCode: nullInt(f[4]), hangupSource: f[5], byOp: f[6]}
	if t, err := strconv.ParseInt(f[0], 10, 64); err == nil {
		r.ended = time.Unix(t, 0).UTC()
	}
	r.exact, r.talk, r.callee = unixMilli(f[7]), unixMilli(f[8]), f[9]
	return r
}

const restartNote = "The switch restarted during this call. The result comes from the phone system."

// reported makes the call's records from the dialplan's report.
func (l *LiveCall) reported(r endReport) []callRecord {
	if r.ended.IsZero() {
		r.ended = l.seen
	}
	if l.ivr != nil {
		return l.ivrReported(r)
	}
	if r.status != "ANSWER" {
		r.secs = 0
	}
	side, note := "", "The call ended while the switch was restarting: "+outcome(r.status)+"."
	switch r.status {
	case "ANSWER":
		if note = "Answered."; l.rec.dir != "in" { // the engine does not record who ends an incoming call
			side, note = answeredBy(r.hangupSource, r.byOp, r.secs, l.MaxSeconds)
		}
	case "CANCEL":
		side = "caller"
	case "":
		note = "The switch restarted before this number was dialled."
	}
	return l.records(r.ended, r.secs, r.status, side, note, restartNote, r.sipCode, r.cause)
}

// vanished makes the records of a call that ended with Asterisk itself: only the time between the
// answer and the last moment the call was seen is charged.
func (l *LiveCall) vanished() []callRecord {
	if l.ivr != nil {
		return l.ivrVanished()
	}
	secs := 0
	if !l.answered.IsZero() && l.seen.After(l.answered) {
		secs = min(int(l.seen.Sub(l.answered).Seconds()), l.MaxSeconds)
	}
	status, why := "ANSWER", fmt.Sprintf("The phone system stopped during this call. Charged for the %d seconds that are certain.", secs)
	if secs == 0 {
		status, why = "FAILED", "The phone system stopped during this call and no answer is known. Not charged."
	}
	return l.records(l.seen, secs, status, "system", "Ended with the phone system.", why, sql.NullInt64{}, sql.NullInt64{})
}

// notDialled makes the record of a call whose line was gone before anything was dialled.
func (l *LiveCall) notDialled() []callRecord {
	r := l.rec
	r.disposition, r.reason, r.ended = "FAILED", "The call ended before a number was dialled.", l.seen
	r.duration = max(int(r.ended.Sub(r.started).Seconds()), 0)
	return []callRecord{r}
}

func (l *LiveCall) records(ended time.Time, secs int, status, side, note, reason string, sip, cause sql.NullInt64) []callRecord {
	at := l.try
	at.dialStatus, at.note, at.sipCode, at.cause = status, note, sip, cause
	at.seconds = max(int(ended.Sub(at.started).Seconds()), secs)
	fill := func(r callRecord) callRecord {
		r.ended, r.billsec, r.hangupSide, r.sipCode, r.cause = ended, secs, side, sip, cause
		r.duration = max(int(ended.Sub(r.started).Seconds()), secs)
		if r.disposition != "ON-NET" {
			r.disposition = dispositionOf(status)
		}
		r.reason = reason
		return r
	}
	main := fill(l.rec)
	if l.fwd == nil {
		main.tries = append(append([]attempt(nil), main.tries...), at)
		return []callRecord{main}
	}
	fwd := fill(*l.fwd)
	fwd.tries = append(append([]attempt(nil), fwd.tries...), at)
	at.seq, at.carrierID = len(main.tries)+1, sql.NullInt64{} // the forward's own record has the carrier
	main.tries = append(append([]attempt(nil), main.tries...), at)
	return []callRecord{fwd, main}
}
