package agi

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/dialer"
	"anycall-switch/internal/ivr"
	"anycall-switch/internal/jobs"
	"anycall-switch/internal/rating"
	"anycall-switch/internal/voicemail"
)

// Calls to a number that goes to an IVR. The IVR answers the call itself, so the incoming minutes run
// from that moment until the caller is gone, whatever happens in between: prompts, queues, voicemail and
// failed tries to reach somebody. A forward is a second leg with its own record and price.
//
// From the answer on the call is in open_calls (opencalls.go). When this program stops in the middle,
// Asterisk ends the prompt or the queue at once, lets people who are connected finish, and the
// dialplan leaves its report: the records below are made from that.

const (
	ivrNote     = "IVR"          // dial status of the lines in a call's record that say what the IVR did
	talkVar     = "ACS_TALK"     // on the caller's channel: when a forward was answered (ms), set by talkContext
	talkContext = "anycall-talk" // runs on the forward's channel when it is answered
	maxNotes    = 60             // lines in one record
	maxForwards = 10             // in one call: an IVR can lead back to a number that is always busy
	allKeys     = "0123456789*#"
)

// ivrCall is what a call answered by an IVR needs on top of the usual to be finished. Guarded by Engine.mu.
type ivrCall struct {
	Answered time.Time        // by the IVR
	Limit    int              // most seconds the call may last
	Lines    map[string]int64 `json:",omitempty"` // SIP accounts being rung, by username
	Done     []callRecord     `json:",omitempty"` // forwards that are over
}

// secs is the paid time of the incoming leg when it ended then.
func (c *ivrCall) secs(ended time.Time) int {
	return max(0, min(int(ended.Sub(c.Answered).Seconds()), c.Limit))
}

func unixMilli(s string) time.Time {
	if ms, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil && ms > 0 {
		return time.UnixMilli(ms).UTC()
	}
	return time.Time{}
}

// lineName is the username in a channel's name: PJSIP/alice-00000012.
func lineName(channel string) string {
	name := strings.TrimPrefix(channel, "PJSIP/")
	if i := strings.LastIndexByte(name, '-'); i > 0 {
		return name[:i]
	}
	return name
}

// ---------------------------------------------------------------- the call

// ivrPhone is a caller in an IVR (ivr.Phone).
type ivrPhone struct {
	e        *Engine
	s        *session
	rec      *callRecord
	d        didInfo
	live     *LiveCall
	settings map[string]string

	id       int64 // the IVR the caller is in now
	name     string
	base     string // where Asterisk gets the recordings
	forwards int
	leftOut  int                // lines that did not fit in the record
	mail     *voicemail.Message // the message recorded in this call
}

// inboundIVR answers the call and takes the caller through the number's IVR. It returns "" when the call was
// answered: everything is done then. Any other status means it was not, and nothing is paid.
func (e *Engine) inboundIVR(s *session, rec *callRecord, d didInfo, live *LiveCall, maxSecs int, settings map[string]string) string {
	p := &ivrPhone{e: e, s: s, rec: rec, d: d, live: live, settings: settings, base: dialer.HookBase(settings)}
	flow := p.Load(d.ivrID.Int64)
	if flow == nil {
		rec.reason = "The IVR of this number is missing or switched off."
		return "NOROUTE"
	}
	first := p.name
	p.show("")
	// saved before the answer, so that no paid second can get lost, and again with the exact time
	p.answeredAt(maxSecs)
	e.save(s, live, rec, nil, attempt{})
	p.answeredAt(maxSecs)
	r, err := s.cmd(10*time.Second, "ANSWER")
	if err != nil {
		return ""
	}
	if r.Result != "0" || s.hungUp {
		e.mu.Lock()
		live.ivr = nil
		e.mu.Unlock()
		rec.reason = "The caller hung up before the IVR answered."
		return "CANCEL"
	}
	// Asterisk itself ends the call when the money or the time is used up, whatever is going on then. 0 or
	// less would switch its limit off.
	s.set("TIMEOUT(absolute)", fmt.Sprintf("%.3f", max(0.1, float64(maxSecs)-time.Since(live.ivr.Answered).Seconds())))
	e.save(s, live, rec, nil, attempt{})

	why := ivr.Walk(flow, p)
	byOp := s.hungUp && s.get("${ACS_HANGUP_BY}") == "operator"
	if s.lost != nil {
		return "" // still up, or its report is on the way
	}
	if !s.hungUp { // first of all: the caller must not pay for the writing below
		s.hangup(causeNormalClear)
		s.gone()
	}
	e.mu.Lock()
	c := *live.ivr
	e.mu.Unlock()
	rec.ended = s.hungAt.UTC()
	rec.duration = int(rec.ended.Sub(rec.started).Seconds())
	rec.billsec = c.secs(rec.ended)
	rec.disposition = "ANSWERED"
	switch {
	case rec.billsec >= c.Limit:
		why = "Ended at the money/time limit."
	case byOp && strings.HasPrefix(why, "Connected"):
		why += " Hung up by an operator from Live Calls."
	case byOp:
		why = "Hung up by an operator from Live Calls."
	}
	rec.reason = "IVR " + first + ": " + why
	e.end(s, live, append(slices.Clone(c.Done), *rec)...)
	if p.mail != nil {
		p.keepMessage()
	}
	return ""
}

func (p *ivrPhone) answeredAt(maxSecs int) {
	p.e.mu.Lock()
	p.live.ivr = &ivrCall{Answered: time.Now().UTC(), Limit: maxSecs}
	p.e.mu.Unlock()
}

// left is how many seconds the call may still last.
func (p *ivrPhone) left() int {
	return p.live.ivr.Limit - int(time.Since(p.live.ivr.Answered).Seconds())
}

func (p *ivrPhone) up() bool { return !p.s.hungUp && p.s.lost == nil }

// show tells Live Calls where the caller is.
func (p *ivrPhone) show(step string) {
	text := "IVR " + p.name
	if step != "" {
		text += ": " + step
	}
	p.e.mu.Lock()
	p.live.SIPAccount = text
	p.e.mu.Unlock()
}

// add puts a line in the call's record. In a long call the first lines and the last ones tell what
// happened: those in the middle make room.
func (p *ivrPhone) add(a attempt) {
	list := p.rec.tries
	if len(list) >= maxNotes {
		const gap = maxNotes / 2
		if p.leftOut == 0 {
			p.leftOut = 1 // the line that says so takes a place too
		}
		p.leftOut++
		// a new list: Live Calls' copy of the record shares the old one
		list = slices.Concat(list[:gap], []attempt{{started: list[gap].started, dialStatus: ivrNote,
			note: fmt.Sprintf("%d lines are left out here.", p.leftOut)}}, list[gap+2:])
		for i := gap; i < len(list); i++ {
			list[i].seq = i + 1
		}
	}
	a.seq = len(list) + 1
	p.rec.tries = append(list, a)
}

func (p *ivrPhone) Now() time.Time { return time.Now() }

func (p *ivrPhone) Note(text string) {
	p.add(attempt{started: time.Now().UTC(), dialStatus: ivrNote, note: text})
}

func (p *ivrPhone) Load(id int64) *ivr.Flow {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var name string
	var raw []byte
	err := p.e.DB.QueryRowContext(ctx, `SELECT name, flow FROM ivrs WHERE id=? AND customer_id=? AND enabled=1`, id, p.d.custID).Scan(&name, &raw)
	if err != nil {
		if err != sql.ErrNoRows {
			log.Printf("ivr %d: %v", id, err)
		}
		return nil
	}
	f, err := ivr.Parse(raw)
	if err == nil {
		err = f.Clean() // everything below relies on its limits and names
	}
	if err != nil {
		log.Printf("ivr %d: %v", id, err)
		return nil
	}
	if p.id, p.name = id, name; p.live.ivr != nil {
		p.Note("IVR " + name + ".")
	}
	return f
}

// ---------------------------------------------------------------- prompts and keys

var reToken = regexp.MustCompile(`^[A-Za-z0-9_-]{16,40}$`)

// audio is the address of a prompt's recording, "" when there is nothing to play.
func (p *ivrPhone) audio(st *ivr.Step, pr ivr.Prompt) string {
	if pr.Empty() {
		return ""
	}
	where, arg := "id=?", any(pr.AudioID)
	if pr.AudioID == 0 {
		where, arg = "text_key=?", ivr.TextKey(pr.Text)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var id int64
	var token string
	err := p.e.DB.QueryRowContext(ctx, `SELECT id, token FROM ivr_audio WHERE customer_id=? AND `+where+` ORDER BY id DESC LIMIT 1`, p.d.custID, arg).Scan(&id, &token)
	if err != nil || !reToken.MatchString(token) {
		p.Note(st.Name() + ": the recording is missing.")
		return ""
	}
	return fmt.Sprintf("%s/api/ivr/audio/%d/%s.wav", p.base, id, token)
}

// play plays a prompt; one of keys stops it and is returned.
func (p *ivrPhone) play(st *ivr.Step, pr ivr.Prompt, keys string) (key string, alive bool) {
	url := p.audio(st, pr)
	if url == "" {
		return "", p.up()
	}
	r, err := p.s.cmd(time.Duration(p.left()+60)*time.Second, "STREAM FILE %s %s", quote(url), quote(keys))
	if err != nil {
		return "", false
	}
	if r.Result == "-1" { // the caller left, or the recording cannot be played: Asterisk tells before its next answer
		p.s.get("${CHANNEL(state)}")
		if p.up() {
			p.Note(st.Name() + ": the recording could not be played.")
		}
	}
	return pressed(r), p.up()
}

// pressed is the key in Asterisk's answer (its character code), "" for none.
func pressed(r reply) string {
	if n := atoiDef(r.Result, 0); n > 0 && n < 128 && strings.IndexByte(allKeys, byte(n)) >= 0 {
		return string(rune(n))
	}
	return ""
}

func (p *ivrPhone) Play(st *ivr.Step, pr ivr.Prompt) bool {
	p.show(st.Name())
	_, alive := p.play(st, pr, "")
	return alive
}

func (p *ivrPhone) Key(st *ivr.Step, pr ivr.Prompt, wait time.Duration) (string, bool) {
	p.show(st.Name())
	key, alive := p.play(st, pr, allKeys)
	if !alive || key != "" {
		return key, alive
	}
	r, err := p.s.cmd(wait+30*time.Second, "WAIT FOR DIGIT %d", wait.Milliseconds())
	if err != nil {
		return "", false
	}
	if r.Result == "-1" {
		p.s.gone()
	}
	return pressed(r), p.up()
}

// ---------------------------------------------------------------- reaching somebody

func (p *ivrPhone) Connect(st *ivr.Step) ivr.Outcome {
	p.show(st.Name())
	var status string
	switch {
	case st.Type == ivr.Forward:
		status = p.forward(st)
	case !p.d.sipAllowed:
		p.Note(st.Name() + ": SIP delivery is switched off for this number.")
	case st.Type == ivr.Queue:
		status = p.queue(st)
	default:
		status = p.ringGroup(st)
	}
	switch {
	case p.s.lost != nil:
		return ivr.Gone
	case status == "ANSWER":
		return ivr.Talked
	case p.s.hungUp || status == "CANCEL":
		p.s.gone()
		return ivr.Gone
	}
	p.e.save(p.s, p.live, p.rec, nil, attempt{}) // nobody is being called any more
	return ivr.NoAnswer
}

// member is a SIP account that can be rung.
type member struct {
	id   int64
	user string
	max  int
}

// members reads the SIP accounts of a step, without those that are not the customer's or not active.
func (p *ivrPhone) members(ids []int64) ([]member, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	args := []any{p.d.custID}
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := p.e.DB.QueryContext(ctx, `SELECT id, username, max_channels FROM sip_accounts
		WHERE customer_id=? AND status='active' AND id IN (?`+strings.Repeat(",?", len(ids)-1)+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []member
	for rows.Next() {
		var m member
		if err := rows.Scan(&m.id, &m.user, &m.max); err != nil {
			return nil, err
		}
		if reLine.MatchString(m.user) {
			list = append(list, m)
		}
	}
	return list, rows.Err()
}

var reLine = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,40}$`) // nothing that means something in a dial string

func (p *ivrPhone) ringGroup(st *ivr.Step) string {
	list, err := p.members(st.Members)
	if err != nil {
		log.Printf("ivr %d: %v", p.id, err)
	}
	status := p.ring(list, st.RingSecs, "", func(m member) bool { return !p.e.lineFull(m) }, nil)
	if status == "" {
		p.Note(st.Name() + ": no SIP account is active and free.")
	}
	return status
}

// lineFull says whether a SIP account is at its limit of calls at once. It counts while it rings, also
// when others ring with it. Caller holds e.mu.
func (e *Engine) lineFull(m member) bool {
	if m.max <= 0 {
		return false
	}
	n, now := e.sipCh[m.id], time.Now()
	for _, r := range e.rings {
		if len(r.ids) > 1 && now.Before(r.until) && slices.Contains(r.ids, m.id) { // one that rings alone is in sipCh
			n++
		}
	}
	return n >= m.max
}

// ringing is the SIP accounts rung for one caller.
type ringing struct {
	ids   []int64
	until time.Time // over by then, also when the manager connection did not tell that somebody answered
}

// ring rings the SIP accounts that may be rung, all together, for the caller (of a queue: c). It returns ""
// when there is none.
func (p *ivrPhone) ring(list []member, secs int, options string, may func(member) bool, c *queueCaller) string {
	e, live := p.e, p.live
	var users, dests []string
	lines := map[string]int64{}
	now := time.Now()
	left := p.left()
	e.mu.Lock()
	var ids []int64
	for _, m := range list {
		if may(m) {
			ids, users, dests, lines[m.user] = append(ids, m.id), append(users, m.user), append(dests, "PJSIP/"+m.user), m.id
		}
	}
	if len(ids) == 0 || left <= 0 {
		e.mu.Unlock()
		return ""
	}
	if len(ids) == 1 {
		e.useLine(live, ids[0]) // counted while it rings, as on a number that goes straight to a SIP account
	}
	live.ivr.Lines = lines
	until := now.Add(time.Duration(secs+2) * time.Second)
	e.rings[live.uid] = ringing{ids, until}
	if c != nil {
		c.ringing, c.until = true, until
	}
	e.wakeQueues()
	e.mu.Unlock()

	at := attempt{seq: len(p.rec.tries) + 1, started: now.UTC()}
	status, _ := e.dial(p.s, live, p.rec, nil, at, left+secs, strings.Join(dests, "&")+","+strconv.Itoa(secs)+",S("+strconv.Itoa(left)+")"+options)
	callee := ""
	if status == "ANSWER" {
		callee = p.s.get("${DIALEDPEERNAME}")
	}
	e.mu.Lock()
	delete(e.rings, live.uid)
	if c != nil {
		c.ringing = false
	}
	if p.s.lost == nil { // else the call may still be up: the sweeper frees the line
		live.ivr.Lines = nil
		e.useLine(live, 0)
	}
	e.wakeQueues()
	e.mu.Unlock()
	if p.s.lost != nil {
		return status
	}
	at.dialStatus, at.seconds = status, int(time.Since(now).Seconds())
	at.note = "Rang " + strings.Join(users, ", ") + ": " + outcome(status) + "."
	if id := lines[lineName(callee)]; id > 0 {
		p.rec.sipID = sql.NullInt64{Int64: id, Valid: true}
		at.note = "Answered by " + lineName(callee) + "."
	}
	p.add(at)
	return status
}

// lineAnswered counts the SIP account that took the call as in use, and lets the other callers of a queue
// know that this one is served. Caller holds e.mu.
func (e *Engine) lineAnswered(l *LiveCall, channel string) {
	user := lineName(channel)
	if id := l.ivr.Lines[user]; id > 0 {
		e.useLine(l, id)
		l.SIPAccount += " (" + user + ")"
	}
	delete(e.rings, l.uid)
	e.dropCaller(l.uid)
	e.wakeQueues()
}

func (p *ivrPhone) forward(st *ivr.Step) string {
	if p.forwards++; p.forwards > maxForwards {
		if p.forwards == maxForwards+1 {
			p.Note(fmt.Sprintf("%s: not called. One call can be forwarded %d times at most.", st.Name(), maxForwards))
		}
		return ""
	}
	to := forwardTo{number: st.Number, uid: p.rec.uniqueid + "-fwd", ring: st.RingSecs, maxSecs: p.live.ivr.Limit}
	if p.forwards > 1 {
		to.uid += strconv.Itoa(p.forwards)
	}
	p.rec.reason = ""
	status, fwd := p.e.inboundForward(p.s, p.rec, p.d, p.live, to, p.settings)
	if p.s.lost != nil {
		return status
	}
	e := p.e
	e.mu.Lock()
	if fwd != nil {
		p.live.ivr.Done = append(p.live.ivr.Done, *fwd)
		p.live.fwd, p.live.try = nil, attempt{} // over: a call lost from here on must not leave it twice
	}
	if status != "ANSWER" { // the forward's money is free again
		e.setHold(p.live, rating.Charge(p.d.in, p.live.ivr.Limit))
		p.live.MaxSeconds = p.live.ivr.Limit
	}
	e.mu.Unlock()
	if fwd == nil {
		p.Note(st.Name() + ": " + p.rec.reason)
	} else if status != "ANSWER" && p.up() { // carriers may have got it with other digits in front
		p.s.set("CALLERID(num)", callerNumber(p.s.env["agi_callerid"]))
	}
	return status
}

func callerNumber(cid string) string {
	if cid == "unknown" {
		return ""
	}
	return cid
}

// talkSecs is how long a forward talked. ANSWEREDTIME cannot tell: Asterisk counts it from the moment the
// IVR answered the caller.
func (e *Engine) talkSecs(s *session, l *LiveCall, status string) int {
	now := time.Now()
	if status != "ANSWER" {
		return 0
	}
	since := unixMilli(s.get("${" + talkVar + "}"))
	if since.IsZero() && s.lost == nil {
		e.mu.Lock()
		since = l.answered
		e.mu.Unlock()
		log.Printf("calls: %s: the dialplan did not note when the forward was answered; is %s in extensions.conf?", l.uid, talkContext)
	}
	if since.IsZero() {
		return 0
	}
	return max(0, int(now.Sub(since).Seconds()))
}

// ---------------------------------------------------------------- voicemail

const shortSilence = 5 // seconds of silence that end a message

func (p *ivrPhone) Record(st *ivr.Step) bool {
	p.show(st.Name())
	if _, alive := p.play(st, st.Prompt, ""); !alive {
		return false
	}
	if diskFull(p.settings) { // the messages are in the database: a full disk stops every call
		p.Note(st.Name() + ": the message could not be recorded, the server's disk is almost full.")
		return true
	}
	name := voicemail.Name(p.rec.uniqueid, p.id, st.ID)
	if name == "" {
		p.Note(st.Name() + ": the message could not be recorded.")
		return true
	}
	p.mail = &voicemail.Message{File: name, CustomerID: p.d.custID, IVRID: p.id, DIDID: p.d.id, Number: p.d.number, Caller: p.rec.src,
		UID: p.rec.uniqueid, Email: st.Email, At: time.Now().UTC()}
	r, err := p.s.cmd(time.Duration(st.MaxSecs+60)*time.Second, `RECORD FILE %s wav "#" %d 0 BEEP s=%d`,
		quote(filepath.Join(voicemail.Dir, strings.TrimSuffix(name, ".wav"))), st.MaxSecs*1000, shortSilence)
	if err != nil {
		return false
	}
	if r.Data == "writefile" {
		p.mail = nil
		p.Note(st.Name() + ": the message could not be recorded.")
		log.Printf("voicemail: Asterisk cannot write to %s", voicemail.Dir)
	}
	return p.up()
}

// diskFull says whether the disk is over the critical limit of the Recordings page. Var for tests.
var diskFull = func(settings map[string]string) bool {
	total, free, err := jobs.DiskUsage(voicemail.Dir)
	_, crit := jobs.DiskThresholds(settings)
	return err == nil && total > 0 && int((total-free)*100/total) >= crit
}

// keepMessage stores the message of a call that is over. When that fails the file stays, and the
// job that looks after left-over files tries again.
func (p *ivrPhone) keepMessage() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := voicemail.Keep(ctx, p.e.DB, *p.mail); err != nil {
		log.Printf("voicemail %s: %v (will be tried again)", p.mail.File, err)
	}
}

// ---------------------------------------------------------------- records of a call this program lost

func (l *LiveCall) ivrReported(r endReport) []callRecord {
	ended := r.ended
	if !r.exact.IsZero() {
		ended = r.exact
	}
	talk := 0
	if since := r.talk; r.status == "ANSWER" {
		if since.IsZero() {
			since = l.answered
		}
		if !since.IsZero() {
			talk = max(0, int(ended.Sub(since).Seconds()))
		}
	}
	return l.ivrRecords(ended, r.status, talk, r.callee, restartNote, r.sipCode, r.cause)
}

func (l *LiveCall) ivrVanished() []callRecord {
	status, talk := "FAILED", 0
	if !l.answered.IsZero() && l.seen.After(l.answered) {
		status, talk = "ANSWER", int(l.seen.Sub(l.answered).Seconds())
	}
	why := fmt.Sprintf("The phone system stopped during this call. Charged for the %d seconds that are certain.", l.ivr.secs(l.seen))
	return l.ivrRecords(l.seen, status, talk, "", why, sql.NullInt64{}, sql.NullInt64{})
}

// ivrRecords makes the records of a call an IVR answered: the forwards that were over, the one that was
// going on (status, talk), and the incoming leg with its whole time.
func (l *LiveCall) ivrRecords(ended time.Time, status string, talk int, callee, reason string, sip, cause sql.NullInt64) []callRecord {
	recs := slices.Clone(l.ivr.Done)
	main := l.rec
	main.tries = slices.Clone(main.tries)
	main.sipID = sql.NullInt64{}
	if l.try.seq > 0 { // somebody was being called
		at := l.try
		at.dialStatus, at.sipCode, at.cause = status, sip, cause
		at.seconds = max(int(ended.Sub(at.started).Seconds()), 0)
		at.note = "The switch restarted during this try: " + outcome(status) + "."
		if l.fwd != nil {
			fwd := *l.fwd
			fwd.ended, fwd.disposition, fwd.reason, fwd.sipCode, fwd.cause = ended, dispositionOf(status), reason, sip, cause
			fwd.duration = max(int(ended.Sub(fwd.started).Seconds()), 0)
			fwd.billsec = min(talk, l.MaxSeconds)
			fwd.tries = append(slices.Clone(fwd.tries), at)
			recs = append(recs, fwd)
		} else if status == "ANSWER" {
			id := l.ivr.Lines[lineName(callee)]
			if id == 0 {
				id = l.line
			}
			main.sipID = sql.NullInt64{Int64: id, Valid: id > 0}
		}
		at.seq, at.carrierID = len(main.tries)+1, sql.NullInt64{} // the forward's own record has the carrier
		main.tries = append(main.tries, at)
	}
	main.ended, main.disposition, main.reason = ended, "ANSWERED", reason
	main.duration = max(int(ended.Sub(main.started).Seconds()), 0)
	main.billsec = l.ivr.secs(ended)
	return append(recs, main)
}
