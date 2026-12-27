package agi

import (
	"bufio"
	"context"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"anycall-switch/internal/ivr"
	"anycall-switch/internal/money"
	"anycall-switch/internal/rating"
	"anycall-switch/internal/voicemail"
)

// These tests run whole calls through an IVR: the engine on one side of a pipe, a small Asterisk on the
// other, with a clock that jumps over the waiting (synctest).
//
// Customer 7 owns number 12075550100 ($0.06 a minute and $0.01 per call) and SIP accounts 11 (alice), 12
// (bob) and 13 (carol, one call at once). Account 21 belongs to somebody else. Forwards cost $0.12 a minute
// and $0.02 per call.

type world struct {
	t       *testing.T
	db      *fakeDB
	e       *Engine
	flows   map[int64]string // IVRs that are on, of customer 7
	balance string
	rules   string // the customer's number rules: off, block_listed, only_listed
	did     map[string]driver.Value
	open    [][]driver.Value // rows of open_calls for a new engine
	calls   int
	mu      sync.Mutex // for e
}

func newWorld(t *testing.T, steps ...ivr.Step) *world {
	w := &world{t: t, db: &fakeDB{}, balance: "100", rules: "off", did: map[string]driver.Value{"dest": "ivr", "fail": "", "sip": int64(1), "verify": int64(0), "onfail": "none"}}
	w.flows = map[int64]string{1: flowOf(steps...)}
	w.db.many = w.answer
	w.e = New(newFakeDB(t, w.db))
	old, full := voicemail.Dir, diskFull
	voicemail.Dir = t.TempDir()
	diskFull = func(map[string]string) bool { return false } // whatever machine this runs on
	t.Cleanup(func() { voicemail.Dir, diskFull = old, full })
	return w
}

func flowOf(steps ...ivr.Step) string {
	b, _ := json.Marshal(ivr.Flow{Entry: steps[0].ID, Steps: steps})
	return string(b)
}

func (w *world) answer(q string, args []driver.NamedValue) [][]driver.Value {
	row := func(v ...driver.Value) [][]driver.Value { return [][]driver.Value{v} }
	arg := func(i int) int64 { n, _ := args[i].Value.(int64); return n }
	none := [][]driver.Value{}
	switch {
	case strings.Contains(q, "SELECT k, v FROM settings"):
		return [][]driver.Value{{"dialer_hook_url", "http://127.0.0.1:1"}, {"failover_sip_codes", "503"}, {"max_call_seconds", "3600"}}
	case strings.Contains(q, "FROM dids d LEFT JOIN"):
		return row(int64(9), "12075550100", "active", w.did["dest"], "", "", w.did["fail"], w.did["sip"], nil, int64(1), "0.06", "0.012", int64(7),
			"Test", "prepaid", "active", w.balance, "0", int64(0), int64(3), w.rules, w.did["verify"], w.did["onfail"])
	case strings.Contains(q, "FROM dids WHERE id"):
		return row("0", "0", "0.06", "0.01", nil, "")
	case strings.Contains(q, "SELECT name, flow FROM ivrs"):
		if f := w.flows[arg(0)]; f != "" && arg(1) == 7 {
			return row("Main", []byte(f))
		}
		return none
	case strings.Contains(q, "FROM ivr_audio"):
		if arg(0) != 7 || arg(1) == 99 {
			return none
		}
		return row(arg(1), "token-0123456789abcdef")
	case strings.Contains(q, "FROM sip_accounts"):
		out := none
		for _, a := range args[1:] {
			if m := map[int64][]driver.Value{11: {int64(11), "alice", int64(0)}, 12: {int64(12), "bob", int64(0)}, 13: {int64(13), "carol", int64(1)}}[a.Value.(int64)]; m != nil && arg(0) == 7 {
				out = append(out, m)
			}
		}
		return out
	case strings.Contains(q, "FROM rates"):
		return row("1", "USA", "0.12", "0.02", int64(1), int64(0), int64(0), int64(4))
	case strings.Contains(q, "FROM carrier_rates"):
		return row("1", "USA", "0.06", "0", int64(1), int64(0), int64(0), nil)
	case strings.Contains(q, "SELECT mode FROM route_groups"):
		return row("priority")
	case strings.Contains(q, "FROM route_group_carriers"):
		return [][]driver.Value{{int64(1), "One", "77", int64(0), "", int64(0), int64(0), int64(0), "0", int64(1)}, {int64(2), "Two", "", int64(0), "", int64(0), int64(0), int64(0), "0", int64(1)}}
	case strings.Contains(q, "billing, balance, credit_limit FROM customers"):
		return row("prepaid", w.balance, "0")
	case strings.Contains(q, "FROM open_calls"):
		return append(none, w.open...)
	case strings.Contains(q, "SUM(seconds),0) FROM voicemails"):
		return row(int64(0), "0")
	}
	return nil
}

// written is one committed call record.
type written struct {
	uid, dir, dst, disp, reason, charge string
	bill                                int64
	sip                                 driver.Value
}

func (w *world) records() (out []written) {
	w.db.mu.Lock()
	defer w.db.mu.Unlock()
	for _, x := range executed(w.db.done, "INTO cdrs") {
		a := func(i int) driver.Value { return x.args[i].Value }
		out = append(out, written{a(0).(string), a(1).(string), a(9).(string), a(15).(string), a(20).(string), a(24).(string), a(14).(int64), a(7)})
	}
	return out
}

// want checks the records: "dir seconds charge disposition", in the order they were written. Whatever they
// say, the customer pays their sum once, and nothing stays held.
func (w *world) want(e *Engine, lines ...string) []written {
	w.t.Helper()
	recs := w.records()
	var got []string
	seen := map[string]bool{}
	var sum, taken money.Micro
	for _, r := range recs {
		got = append(got, fmt.Sprintf("%s %d %s %s", r.dir, r.bill, r.charge, r.disp))
		if seen[r.uid] {
			w.t.Errorf("two records %s", r.uid)
		}
		seen[r.uid] = true
		c, _ := money.Parse(r.charge)
		sum += c
	}
	for _, x := range executed(w.db.done, "UPDATE customers SET balance") {
		c, _ := money.Parse(x.args[0].Value.(string))
		taken += c
	}
	if sum != taken {
		w.t.Errorf("records cost %s, taken %s", sum, taken)
	}
	if !slices.Equal(got, lines) {
		w.t.Errorf("records:\n%s\nwant:\n%s\n%+v", strings.Join(got, "\n"), strings.Join(lines, "\n"), recs)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.live)+len(e.byUID)+len(e.reserved)+len(e.queues)+len(e.rings) != 0 {
		w.t.Errorf("left behind: live %d, money %v, queues %v, rings %v", len(e.live), e.reserved, e.queues, e.rings)
	}
	for id, n := range e.sipCh {
		if n != 0 {
			w.t.Errorf("SIP account %d still counts %d calls", id, n)
		}
	}
	return recs
}

// notes are the lines written about a call.
func (w *world) notes() string {
	var b strings.Builder
	for _, x := range executed(w.db.done, "INTO cdr_attempts") {
		fmt.Fprintf(&b, "%v %v\n", x.args[5].Value, x.args[8].Value)
	}
	return b.String()
}

// ---------------------------------------------------------------- a small Asterisk

// answers is how a destination reacts to being called.
type answers struct {
	ring   time.Duration
	status string // ANSWER, BUSY, CONGESTION; "" rings on
	talk   time.Duration
	code   string // SIP code of the carrier
}

type line struct {
	w     *world
	uid   string
	c     net.Conn
	start time.Time
	gone  chan struct{} // the caller's channel hung up
	once  sync.Once
	out   chan string
	ended chan string // the dialplan's report

	keys   []string // what the caller presses, one per prompt or wait; "" = nothing
	prompt time.Duration
	speak  time.Duration // length of the message left
	dest   map[string]answers
	reply  func(cmd string) string // "" = as usual
	env    string                  // what Asterisk tells first; "" = a call to the number
	route  bool                    // a call by a customer

	mu       sync.Mutex
	vars     map[string]string
	cmds     []string
	answered time.Time
	hungAt   time.Time
}

// call starts a call. The caller hangs up by himself after stay.
func (w *world) call(stay time.Duration) *line {
	w.calls++
	l := &line{w: w, uid: fmt.Sprintf("1798.%d", w.calls), start: time.Now(), gone: make(chan struct{}), out: make(chan string, 100), ended: make(chan string, 1),
		prompt: 2 * time.Second, dest: map[string]answers{}, vars: map[string]string{"CHANNEL(endpoint)": "carrier-5"}}
	time.AfterFunc(stay, l.hang)
	return l
}

// dial connects the line to an engine and returns when the engine is done with it.
func (l *line) dial(e *Engine) {
	near, far := net.Pipe()
	l.c = far
	go l.run()
	s, err := newSession(near)
	if err != nil {
		l.w.t.Error(err)
		return
	}
	if l.route {
		e.route(s)
	} else {
		e.inbound(s)
	}
	near.Close()
}

func (l *line) hang() {
	l.once.Do(func() {
		l.mu.Lock()
		l.hungAt = time.Now()
		l.mu.Unlock()
		close(l.gone)
		l.out <- hangupLine
	})
}

// wait lets time pass; false when the channel hung up meanwhile.
func (l *line) wait(d time.Duration) bool {
	select {
	case <-l.gone:
		return false
	case <-time.After(d):
		return true
	}
}

func (l *line) set(k, v string) { l.mu.Lock(); l.vars[k] = v; l.mu.Unlock() }
func (l *line) get(k string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.vars[k]
}

func (l *line) sent(part string) (n int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range l.cmds {
		if strings.Contains(c, part) {
			n++
		}
	}
	return n
}

func (l *line) run() {
	stop := make(chan struct{})
	written := make(chan struct{})
	go func() {
		defer close(written)
		for {
			select {
			case text := <-l.out:
				if _, err := fmt.Fprintf(l.c, "%s\n", text); err != nil {
					return
				}
			case <-stop:
				return
			}
		}
	}()
	if l.env == "" {
		l.env = fmt.Sprintf("agi_channel: PJSIP/carrier-5-%s\nagi_callerid: 12125550123\nagi_extension: 12075550100\n", l.uid)
	}
	l.out <- "agi_uniqueid: " + l.uid + "\n" + l.env
	in := make(chan string, 100)
	go func() {
		defer close(in)
		r := bufio.NewReader(l.c)
		for {
			cmd, err := r.ReadString('\n')
			if err != nil {
				return
			}
			in <- strings.TrimSuffix(cmd, "\n")
		}
	}()
	for cmd := range in {
		l.mu.Lock()
		l.cmds = append(l.cmds, cmd)
		l.mu.Unlock()
		l.out <- "200 " + l.do(cmd)
	}
	// the engine closed the line, or is gone: the dialplan goes on to Hangup()
	l.hang()
	close(stop)
	<-written
	l.c.Close()
	r := ""
	if l.get("ACS_OPEN") != "" {
		l.mu.Lock()
		at := l.hungAt
		l.mu.Unlock()
		r = fmt.Sprintf("%d|%s|%s|16|200|x||%d|%s|%s", at.Unix(), l.get("DIALSTATUS"), l.get("ANSWEREDTIME"), at.UnixMilli(), l.get(talkVar), l.get("DIALEDPEERNAME"))
	}
	l.ended <- r
}

var (
	reGet  = regexp.MustCompile(`^GET FULL VARIABLE "\$\{(.*)\}"$`)
	reSet  = regexp.MustCompile(`^SET VARIABLE "(.*)" "(.*)"$`)
	reDial = regexp.MustCompile(`^EXEC Dial "([^,]+),(\d+),S\((\d+)\)(.*)"$`)
	reRec  = regexp.MustCompile(`^RECORD FILE "(.*)" wav "#" (\d+) 0 BEEP s=5$`)
)

func (l *line) do(cmd string) string {
	if l.reply != nil {
		if r := l.reply(cmd); r != "" {
			return r
		}
	}
	up := l.wait(0)
	switch {
	case cmd == "ANSWER":
		if !up {
			return "result=-1"
		}
		l.mu.Lock()
		l.answered = time.Now()
		l.mu.Unlock()
		return "result=0"
	case strings.HasPrefix(cmd, "STREAM FILE"):
		return l.key(l.prompt, !strings.HasSuffix(cmd, `""`))
	case strings.HasPrefix(cmd, "WAIT FOR DIGIT "):
		ms, _ := strconv.Atoi(strings.TrimPrefix(cmd, "WAIT FOR DIGIT "))
		return l.key(time.Duration(ms)*time.Millisecond, true)
	case strings.HasPrefix(cmd, "SET MUSIC"):
		return "result=0"
	case strings.HasPrefix(cmd, `EXEC Hangup "`):
		l.hang()
		return "result=-1"
	}
	if m := reGet.FindStringSubmatch(cmd); m != nil {
		if v := l.get(m[1]); v != "" {
			return "result=1 (" + v + ")"
		}
		return "result=0"
	}
	if m := reSet.FindStringSubmatch(cmd); m != nil {
		if m[1] == "TIMEOUT(absolute)" {
			secs, _ := strconv.ParseFloat(m[2], 64)
			if secs <= 0 { // Asterisk takes that as: no limit
				return "result=1"
			}
			time.AfterFunc(time.Duration(secs*float64(time.Second)), l.hang)
		}
		l.set(m[1], m[2])
		return "result=1"
	}
	if m := reDial.FindStringSubmatch(cmd); m != nil {
		ring, _ := strconv.Atoi(m[2])
		most, _ := strconv.Atoi(m[3])
		l.ring(m[1], time.Duration(ring)*time.Second, time.Duration(most)*time.Second, m[4])
		return "result=0"
	}
	if m := reRec.FindStringSubmatch(cmd); m != nil {
		if !up {
			return "result=-1 (randomerror) endpos=0"
		}
		began := time.Now()
		ms, _ := strconv.Atoi(m[2])
		ok := l.wait(min(l.speak+5*time.Second, time.Duration(ms)*time.Millisecond))
		secs := min(time.Since(began), l.speak)
		if err := os.WriteFile(m[1]+".wav", wav(secs), 0o600); err != nil {
			l.w.t.Error(err)
		}
		if !ok {
			return "result=-1 (hangup) endpos=0"
		}
		return "result=0 (timeout) endpos=0"
	}
	if strings.HasPrefix(cmd, "EXEC HangupCauseClear") {
		l.set("HANGUPCAUSE_KEYS()", "")
		return "result=0"
	}
	l.w.t.Errorf("unexpected command %s", cmd)
	return "result=-1"
}

// key lets a prompt or a pause run; the caller presses his next key after a second.
func (l *line) key(d time.Duration, listens bool) string {
	key := ""
	if listens && len(l.keys) > 0 {
		key, l.keys = l.keys[0], l.keys[1:]
	}
	if key != "" {
		if l.wait(time.Second) {
			return fmt.Sprintf("result=%d", key[0])
		}
		return "result=-1"
	}
	if !l.wait(d) {
		return "result=-1"
	}
	return "result=0"
}

// ring is Dial(): the first destination that answers gets the call.
func (l *line) ring(dests string, ring, most time.Duration, options string) {
	for _, v := range []string{"DIALSTATUS", "ANSWEREDTIME", "DIALEDPEERNAME"} {
		l.set(v, "")
	}
	if !l.wait(0) {
		return
	}
	var who string
	var how answers
	for _, d := range strings.Split(dests, "&") {
		if a, ok := l.dest[d]; ok && a.ring <= ring && a.status != "" && (who == "" || a.ring < how.ring) {
			who, how = d, a
		}
	}
	switch {
	case who == "":
		if l.wait(ring) {
			l.set("DIALSTATUS", "NOANSWER")
		} else {
			l.set("DIALSTATUS", "CANCEL")
		}
	case !l.wait(how.ring):
		l.set("DIALSTATUS", "CANCEL")
	case how.status != "ANSWER":
		l.set("DIALSTATUS", how.status)
	default:
		if strings.Contains(options, "U("+talkContext+")") {
			l.set(talkVar, strconv.FormatInt(time.Now().UnixMilli(), 10))
		}
		l.set("DIALSTATUS", "ANSWER")
		l.set("DIALEDPEERNAME", who+"-00000001")
		l.w.answeredEvent(l.uid, who+"-00000001")
		l.wait(min(how.talk, most))
		l.hang() // no option g: the caller's channel ends with the conversation
		l.mu.Lock()
		l.vars["ANSWEREDTIME"] = strconv.Itoa(int(time.Since(l.answered).Seconds())) // as Asterisk does: since the caller was answered
		l.mu.Unlock()
	}
	if how.code != "" {
		l.set("HANGUPCAUSE_KEYS()", "x")
		l.set("HANGUPCAUSE(x,tech)", "SIP "+how.code+" X")
	}
}

func (w *world) answeredEvent(uid, channel string) {
	w.mu.Lock()
	e := w.e
	w.mu.Unlock()
	e.OnEvent(map[string]string{"Event": "DialEnd", "DialStatus": "ANSWER", "Uniqueid": uid, "DestChannel": channel})
}

func wav(d time.Duration) []byte {
	b := make([]byte, 44+int(d.Seconds()*16000))
	copy(b, "RIFF")
	copy(b[8:], "WAVE")
	copy(b[36:], "data")
	return b
}

// ---------------------------------------------------------------- steps

func say(id int64) ivr.Prompt { return ivr.Prompt{AudioID: id} }

func to(pairs ...string) map[string]string {
	m := map[string]string{}
	for i := 0; i < len(pairs); i += 2 {
		m[pairs[i]] = pairs[i+1]
	}
	return m
}

var (
	bye   = ivr.Step{ID: "bye", Type: ivr.Hangup}
	mail  = ivr.Step{ID: "mail", Type: ivr.Voicemail, Prompt: say(3), MaxSecs: 60, Email: "a@example.com"}
	alice = "PJSIP/alice"
	bob   = "PJSIP/bob"
	carol = "PJSIP/carol"
	one   = "PJSIP/7712125550111@carrier-1"
	two   = "PJSIP/12125550111@carrier-2"
	third = "PJSIP/12125550112@carrier-2"
)

func inBubble(t *testing.T, f func(t *testing.T)) { t.Helper(); synctest.Test(t, f) }

func TestIVRKeys(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		links := to("5", "bye")
		for _, k := range "012346789*#" {
			links[string(k)] = "m"
		}
		w := newWorld(t, ivr.Step{ID: "m", Type: ivr.Digits, Prompt: say(1), WaitSecs: 4, Tries: 3, Links: links}, bye)
		l := w.call(time.Hour)
		l.keys = strings.Split("0,1,2,3,4,6,7,8,9,*,#,,5", ",") // the last one after the prompt
		l.dial(w.e)
		w.want(w.e, "in 14 0.024000 ANSWERED")
		notes := w.notes()
		for _, k := range "0123456789*#" {
			if !strings.Contains(notes, "Menu keys: key "+string(k)+".") {
				t.Errorf("key %c not noted", k)
			}
		}
		if l.sent(`STREAM FILE "http://127.0.0.1:1/api/ivr/audio/1/token-0123456789abcdef.wav" "0123456789*#"`) != 12 {
			t.Errorf("prompt: %v", l.cmds)
		}
		if (<-l.ended) != "" {
			t.Error("ACS_OPEN still set after a call the engine finished")
		}
	})
}

func TestIVRPromptThatCannotPlay(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		w := newWorld(t, ivr.Step{ID: "a", Type: ivr.Announce, Prompt: say(99), Links: to("next", "b")},
			ivr.Step{ID: "b", Type: ivr.Announce, Prompt: say(2), Links: to("next", "bye")}, bye)
		l := w.call(time.Hour)
		l.reply = func(cmd string) string {
			if strings.HasPrefix(cmd, "STREAM") {
				return "result=-1 endpos=0"
			}
			return ""
		}
		l.dial(w.e)
		if r := w.want(w.e, "in 0 0.000000 ANSWERED"); r[0].reason != "IVR Main: Ended by the IVR." {
			t.Error(r[0].reason)
		}
		if n := w.notes(); !strings.Contains(n, "the recording is missing") || !strings.Contains(n, "the recording could not be played") {
			t.Error(n)
		}
	})
}

// The caller hangs up in every kind of step: always one record per leg, paid to the second.
func TestIVRHangupInEveryStep(t *testing.T) {
	cases := []struct {
		name string
		step ivr.Step
		stay time.Duration
		dest map[string]answers
		want []string
	}{
		{"prompt", ivr.Step{Type: ivr.Announce, Prompt: say(1)}, 1500 * time.Millisecond, nil, []string{"in 1 0.011000 ANSWERED"}},
		{"key", ivr.Step{Type: ivr.Digits, Prompt: say(1), WaitSecs: 9, Tries: 1}, 5500 * time.Millisecond, nil, []string{"in 5 0.015000 ANSWERED"}},
		{"ringing", ivr.Step{Type: ivr.SIP, Members: []int64{11}, RingSecs: 20}, 7500 * time.Millisecond, nil, []string{"in 7 0.017000 ANSWERED"}},
		{"talking", ivr.Step{Type: ivr.SIP, Members: []int64{11}, RingSecs: 20}, 30500 * time.Millisecond, map[string]answers{alice: {3 * time.Second, "ANSWER", time.Hour, ""}}, []string{"in 30 0.040000 ANSWERED"}},
		{"queue prompt", ivr.Step{Type: ivr.Queue, Prompt: say(1), Members: []int64{11}, WaitSecs: 60, RingSecs: 20, MaxCalls: 5}, 1500 * time.Millisecond, nil, []string{"in 1 0.011000 ANSWERED"}},
		{"queue ringing", ivr.Step{Type: ivr.Queue, Members: []int64{11}, WaitSecs: 60, RingSecs: 20, MaxCalls: 5}, 8500 * time.Millisecond, nil, []string{"in 8 0.018000 ANSWERED"}},
		{"queue music", ivr.Step{Type: ivr.Queue, Members: []int64{11}, WaitSecs: 60, RingSecs: 5, MaxCalls: 5}, 7500 * time.Millisecond, nil, []string{"in 7 0.017000 ANSWERED"}},
		{"forward ringing", ivr.Step{Type: ivr.Forward, Number: "12125550111", RingSecs: 20}, 5500 * time.Millisecond, nil, []string{"out 0 0.000000 CANCEL", "in 5 0.015000 ANSWERED"}},
		{"forward talking", ivr.Step{Type: ivr.Forward, Number: "12125550111", RingSecs: 20}, 20500 * time.Millisecond, map[string]answers{one: {4 * time.Second, "ANSWER", time.Hour, "200"}}, []string{"out 16 0.052000 ANSWERED", "in 20 0.030000 ANSWERED"}},
		{"voicemail", ivr.Step{Type: ivr.Voicemail, Prompt: say(1), MaxSecs: 60}, 9500 * time.Millisecond, nil, []string{"in 9 0.019000 ANSWERED"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			inBubble(t, func(t *testing.T) {
				c.step.ID = "s"
				if c.step.Type != ivr.Digits && c.step.Type != ivr.Voicemail {
					c.step.Links = to("next", "bye")
				}
				w := newWorld(t, c.step, bye)
				l := w.call(c.stay)
				l.dest, l.speak = c.dest, 30*time.Second
				l.dial(w.e)
				w.want(w.e, c.want...)
				if r := <-l.ended; r != "" {
					t.Errorf("a report for a finished call: %s", r)
				}
			})
		})
	}
}

// Staff can end a call from Live Calls: its record must not blame the caller.
func TestIVRHangupByAnOperator(t *testing.T) {
	desk := ivr.Step{ID: "s", Type: ivr.SIP, Members: []int64{11}, RingSecs: 20}
	for _, c := range []struct {
		dest map[string]answers
		want string
	}{
		{nil, "IVR Main: Hung up by an operator from Live Calls."},
		{map[string]answers{alice: {time.Second, "ANSWER", time.Hour, ""}}, "IVR Main: Connected by SIP account. Hung up by an operator from Live Calls."},
	} {
		inBubble(t, func(t *testing.T) {
			w := newWorld(t, desk)
			l := w.call(9500 * time.Millisecond)
			l.dest = c.dest
			l.set("ACS_HANGUP_BY", "operator")
			l.dial(w.e)
			<-l.ended
			if got := w.records()[0].reason; got != c.want {
				t.Errorf("reason %q, want %q", got, c.want)
			}
		})
	}
}

func TestIVRHangupBeforeTheAnswer(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		w := newWorld(t, bye)
		l := w.call(time.Hour)
		l.reply = func(cmd string) string {
			if cmd == "ANSWER" {
				l.hang()
			}
			return ""
		}
		l.dial(w.e)
		w.want(w.e, "in 0 0.000000 CANCEL")
	})
}

func TestIVRMissing(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		w := newWorld(t, bye)
		w.flows = nil
		l := w.call(time.Hour)
		l.dial(w.e)
		w.want(w.e, "in 0 0.000000 NO ROUTE")
		if l.sent("ANSWER") != 0 {
			t.Error("a number without an IVR must not be answered")
		}
	})
	inBubble(t, func(t *testing.T) { // the failover number takes the call: an ordinary forward
		w := newWorld(t, bye)
		w.flows, w.did["fail"] = nil, "12125550111"
		l := w.call(time.Hour)
		l.answered = l.start
		l.dest = map[string]answers{one: {0, "ANSWER", 10 * time.Second, "200"}}
		l.dial(w.e)
		w.want(w.e, "out 10 0.040000 ANSWERED", "in 10 0.020000 ANSWERED")
	})
}

// Two forwards in one call: the first carrier refuses, the first number does not answer.
func TestIVRTwoForwards(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		w := newWorld(t, ivr.Step{ID: "a", Type: ivr.Forward, Number: "12125550111", RingSecs: 10, Links: to("next", "b")},
			ivr.Step{ID: "b", Type: ivr.Forward, Number: "12125550112", RingSecs: 10, Links: to("next", "bye")}, bye)
		l := w.call(time.Hour)
		l.dest = map[string]answers{one: {time.Second, "CONGESTION", 0, "503"}, "PJSIP/7712125550112@carrier-1": {time.Second, "CONGESTION", 0, "503"},
			third: {3 * time.Second, "ANSWER", 20 * time.Second, "200"}}
		l.dial(w.e)
		// 1+10 s for the first number, 1+3 s of ringing for the second
		r := w.want(w.e, "out 0 0.000000 NO ANSWER", "out 20 0.060000 ANSWERED", "in 35 0.045000 ANSWERED")
		if len(r) == 3 && (r[0].uid != "1798.1-fwd" || r[1].uid != "1798.1-fwd2" || r[2].uid != "1798.1") {
			t.Errorf("ids %s %s %s", r[0].uid, r[1].uid, r[2].uid)
		}
		// each try of a carrier once, although the caller's own record tells about the forwards too
		tries := map[string]int{}
		for _, x := range executed(w.db.done, "INTO cdr_attempts") {
			if x.args[2].Value != nil {
				tries[fmt.Sprintf("%v by %v: %v", x.args[0].Value, x.args[2].Value, x.args[5].Value)]++
			}
		}
		if len(tries) != 4 || tries["1798.1-fwd by 1: CONGESTION"] != 1 || tries["1798.1-fwd by 2: NOANSWER"] != 1 || tries["1798.1-fwd2 by 2: ANSWER"] != 1 {
			t.Errorf("tries: %v", tries)
		}
		if n := executed(w.db.done, "INTO cdrs")[2].args[19].Value; n != int64(0) {
			t.Errorf("the caller's record counts %v carriers", n)
		}
	})
}

// Asterisk does not answer in time after a forward that is over: it is written once.
func TestIVRLostAfterAForward(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		w := newWorld(t, ivr.Step{ID: "a", Type: ivr.Forward, Number: "12125550111", RingSecs: 10, Links: to("next", "bye")}, bye)
		l := w.call(time.Hour)
		l.reply = func(cmd string) string {
			if strings.Contains(cmd, "CALLERID(num)") && l.sent("EXEC Dial") == 1 {
				time.Sleep(6 * time.Second)
			}
			return ""
		}
		l.dial(w.e)
		w.e.sweep(context.Background(), fakePBX{reports: "/" + endFamily + "/" + l.uid + " : " + <-l.ended}, true)
		w.want(w.e, "out 0 0.000000 NO ANSWER", "in 16 0.026000 ANSWERED")
	})
}

// A number that is always busy and leads back to itself.
func TestIVRForwardCircle(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		w := newWorld(t, ivr.Step{ID: "a", Type: ivr.Forward, Number: "12125550111", RingSecs: 10, Links: to("next", "a")})
		l := w.call(time.Hour)
		l.dest = map[string]answers{one: {500 * time.Millisecond, "BUSY", 0, "486"}}
		l.dial(w.e)
		if n := l.sent("EXEC Dial"); n != maxForwards {
			t.Errorf("%d calls", n)
		}
		if n := len(w.records()); n != maxForwards+1 {
			t.Errorf("%d records", n)
		}
		if n := strings.Count(w.notes(), "One call can be forwarded 10 times at most."); n != 1 {
			t.Errorf("noted %d times", n)
		}
	})
}

// What the customer may not call from a phone, his IVR may not call either.
func TestForwardRules(t *testing.T) {
	for _, c := range []struct {
		rules string
		rows  map[string][]driver.Value
		why   string
	}{
		{"off", map[string][]driver.Value{"FROM number_rules": {"1212"}}, ""},
		{"block_listed", map[string][]driver.Value{"FROM number_rules": {"1212"}}, "Number blocked by the customer's rule 1212 (forward to 12125550111)."},
		{"only_listed", nil, "Number is not on the customer's allowed list (forward to 12125550111)."},
		{"only_listed", map[string][]driver.Value{"FROM number_rules": {"1"}}, ""},
		{"off", map[string][]driver.Value{"SELECT geo_enabled": {int64(1), "allow", "block"}}, "Jurisdiction: "},
	} {
		inBubble(t, func(t *testing.T) {
			w := newWorld(t, ivr.Step{ID: "a", Type: ivr.Forward, Number: "12125550111", RingSecs: 10, Links: to("next", "bye")}, bye)
			w.rules, w.db.rows = c.rules, c.rows
			l := w.call(time.Hour)
			l.dial(w.e)
			if (l.sent("EXEC Dial") == 0) != (c.why != "") || !strings.Contains(w.notes(), c.why) {
				t.Errorf("%s %v: %s", c.rules, c.rows, w.notes())
			}
		})
	}
}

// A forward of a reseller's customer is paid from the reseller's wallet, like a call he dials himself.
func TestForwardOfAResellersCustomer(t *testing.T) {
	for _, c := range []struct {
		wallet, status string
		want           []string
	}{
		{"5", "active", []string{"out 20 0.060000 ANSWERED", "in 21 0.031000 ANSWERED"}},
		{"0", "active", []string{"in 0 0.000000 ANSWERED"}},
		{"5", "suspended", []string{"in 0 0.000000 ANSWERED"}},
	} {
		inBubble(t, func(t *testing.T) {
			w := newWorld(t, ivr.Step{ID: "a", Type: ivr.Forward, Number: "12125550111", RingSecs: 10, Links: to("next", "bye")}, bye)
			w.db.rows = map[string][]driver.Value{"JOIN resellers r": {int64(5), c.wallet, "0", c.status}, "FROM resellers r": {int64(5), nil}, "SELECT id FROM cdrs": {int64(1)}}
			l := w.call(time.Hour)
			l.dest = map[string]answers{one: {time.Second, "ANSWER", 20 * time.Second, "200"}}
			l.dial(w.e)
			w.want(w.e, c.want...)
			var paid []driver.Value
			for _, x := range executed(w.db.done, "UPDATE resellers SET balance") {
				paid = append(paid, x.args[0].Value)
			}
			if n := len(executed(w.db.done, "INTO reseller_charges")); n != len(c.want)-1 || len(paid) != n || (n == 1 && paid[0] != "0.060000") {
				t.Errorf("%d charges, wallet paid %v", n, paid)
			}
		})
	}
}

func TestCarrierBusy(t *testing.T) {
	e := New(nil)
	e.live = map[string]*LiveCall{"1": {CarrierID: 1}, "2": {CarrierID: 1, fwd: &callRecord{carrierID: num(2)}}, "3": {CarrierID: 2, fwd: &callRecord{}}}
	if a, b := e.carrierBusy(1), e.carrierBusy(2); a != 2 || b != 2 {
		t.Errorf("%d and %d calls, want 2 and 2: a forward uses the carrier it goes out on", a, b)
	}
}

// A record that got too long keeps how the call began and how it ended.
func TestNotesOfALongCall(t *testing.T) {
	p := &ivrPhone{rec: &callRecord{}}
	for i := 1; i <= 100; i++ {
		before := slices.Clone(p.rec.tries)
		shared := p.rec.tries
		p.Note(strconv.Itoa(i))
		for j := range shared {
			if shared[j] != before[j] {
				t.Fatal("a list others read was changed")
			}
		}
	}
	list := p.rec.tries
	if len(list) != maxNotes || list[29].note != "30" || list[30].note != "41 lines are left out here." || list[31].note != "72" || list[59].note != "100" {
		t.Fatalf("%d lines: %v", len(list), list)
	}
	for i, a := range list {
		if a.seq != i+1 {
			t.Fatalf("line %d has number %d", i+1, a.seq)
		}
	}
}

// Asterisk needs longer for the answer than the customer has money for: the call must end all the same.
func TestIVRSlowAnswer(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		w := newWorld(t, ivr.Step{ID: "m", Type: ivr.Digits, Prompt: say(1), WaitSecs: 30, Tries: 9}, bye)
		w.balance = "0.011"
		l := w.call(time.Hour)
		l.reply = func(cmd string) string {
			if cmd == "ANSWER" {
				time.Sleep(2100 * time.Millisecond)
			}
			return ""
		}
		began := time.Now()
		l.dial(w.e)
		w.want(w.e, "in 1 0.011000 ANSWERED")
		if d := time.Since(began); d > 3*time.Second {
			t.Errorf("the call went on for %v", d)
		}
	})
}

// Nobody can talk for more than the customer has, wherever the caller is when the money is used up.
func TestIVRMoneyRunsOut(t *testing.T) {
	cases := []struct {
		name    string
		balance string
		step    ivr.Step
		dest    map[string]answers
		want    []string
	}{
		{"menu", "0.03", ivr.Step{Type: ivr.Digits, Prompt: say(1), WaitSecs: 30, Tries: 5}, nil, []string{"in 20 0.030000 ANSWERED"}},
		{"queue", "0.03", ivr.Step{Type: ivr.Queue, Members: []int64{11}, WaitSecs: 600, RingSecs: 6, MaxCalls: 5}, nil, []string{"in 20 0.030000 ANSWERED"}},
		{"talking", "0.03", ivr.Step{Type: ivr.SIP, Members: []int64{11}, RingSecs: 20}, map[string]answers{alice: {5 * time.Second, "ANSWER", time.Hour, ""}}, []string{"in 20 0.030000 ANSWERED"}},
		{"voicemail", "0.03", ivr.Step{Type: ivr.Voicemail, MaxSecs: 60}, nil, []string{"in 20 0.030000 ANSWERED"}},
		// 0.03 for the two fees; (1+5+2)*0.001 for the ringing that may be; 0.062/0.003 = 20 s of talk
		{"forward", "0.1", ivr.Step{Type: ivr.Forward, Number: "12125550111", RingSecs: 5}, map[string]answers{one: {4 * time.Second, "ANSWER", time.Hour, "200"}}, []string{"out 20 0.060000 ANSWERED", "in 24 0.034000 ANSWERED"}},
		{"forward too dear", "0.03", ivr.Step{Type: ivr.Forward, Number: "12125550111", RingSecs: 5}, nil, []string{"in 0 0.000000 ANSWERED"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			inBubble(t, func(t *testing.T) {
				c.step.ID = "s"
				if c.step.Type != ivr.Digits && c.step.Type != ivr.Voicemail {
					c.step.Links = to("next", "bye")
				}
				w := newWorld(t, c.step, bye)
				w.balance = c.balance
				l := w.call(time.Hour)
				l.dest, l.speak = c.dest, time.Hour
				l.dial(w.e)
				w.want(w.e, c.want...)
			})
		})
	}
}

func TestFitForward(t *testing.T) {
	in, out := rating.Rate{RatePerMin: 60000, ConnectFee: 10000, Increment: 1}, rating.Rate{RatePerMin: 120000, ConnectFee: 20000, Increment: 6, MinSeconds: 30}
	for room := money.Micro(0); room < 400000; room += 777 {
		for _, spent := range []int{0, 17, 100} {
			secs, hold := fitForward(room, in, out, spent, 22, 3600)
			if cost := rating.Charge(in, spent+22+secs) + rating.Charge(out, secs); secs > 0 && (hold > room || cost > hold) {
				t.Fatalf("room %d: %d s cost %d, held %d", room, secs, cost, hold)
			}
			if spent+22+secs > 3600 {
				t.Fatalf("%d s is over the limit", secs)
			}
			// free seconds are no reason to call somebody when the first block after them cannot be paid
			free := out
			free.FreeSeconds = 5
			if s, _ := fitForward(room, in, free, spent, 22, 3600); (secs > 5 && s != secs) || (secs <= 5 && s != 0) {
				t.Fatalf("room %d: %d s with free seconds, %d s without", room, s, secs)
			}
			if next := rating.Charge(in, spent+22+secs+1) + rating.Charge(out, secs+1); next <= room {
				t.Fatalf("room %d: %d s is less than possible", room, secs)
			}
		}
	}
}

func TestIVRMembers(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		w := newWorld(t, ivr.Step{ID: "g", Type: ivr.RingGroup, Members: []int64{21, 11, 13, 12}, RingSecs: 20, Links: to("next", "bye")}, bye)
		w.e.sipCh[13] = 1 // carol talks already, and takes one call at once
		l := w.call(time.Hour)
		l.dest = map[string]answers{bob: {4 * time.Second, "ANSWER", 10 * time.Second, ""}}
		go l.dial(w.e)
		time.Sleep(8 * time.Second)
		if l.sent(`EXEC Dial "PJSIP/alice&PJSIP/bob,20,`) != 1 {
			t.Errorf("rang: %v", l.cmds)
		}
		live := w.e.Live()
		w.e.mu.Lock()
		if len(live) != 1 || live[0].SIPAccount != "IVR Main: Ring group (bob)" || w.e.sipCh[12] != 1 || w.e.sipCh[11] != 0 {
			t.Errorf("live: %+v, lines %v", live, w.e.sipCh)
		}
		w.e.mu.Unlock()
		<-l.ended
		synctest.Wait()
		w.e.sipCh[13] = 0
		if r := w.want(w.e, "in 14 0.024000 ANSWERED"); r[0].sip != int64(12) {
			t.Errorf("answered by %v", r[0].sip)
		}
	})
	for name, off := range map[string]func(w *world){
		"another customer's": func(w *world) {},
		"SIP not allowed":    func(w *world) { w.did["sip"] = int64(0); w.flows[1] = strings.Replace(w.flows[1], "21", "11", 1) },
	} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func(t *testing.T) {
				w := newWorld(t, ivr.Step{ID: "g", Type: ivr.SIP, Members: []int64{21}, RingSecs: 20, Links: to("next", "bye")}, bye)
				off(w)
				l := w.call(time.Hour)
				l.dial(w.e)
				w.want(w.e, "in 0 0.000000 ANSWERED")
				if l.sent("EXEC Dial") != 0 {
					t.Error("it rang")
				}
			})
		})
	}
}

// A SIP account that takes one call at once is not rung for a second caller while it rings with others.
func TestRingingCounts(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		w := newWorld(t, ivr.Step{ID: "g", Type: ivr.RingGroup, Members: []int64{13, 12}, RingSecs: 20, Links: to("next", "bye")}, bye)
		a, b := w.call(time.Hour), w.call(time.Hour)
		a.dest = map[string]answers{carol: {4 * time.Second, "ANSWER", 10 * time.Second, ""}}
		go a.dial(w.e)
		time.Sleep(time.Second)
		w.e.mu.Lock()
		if !w.e.lineFull(member{id: 13, max: 1}) || w.e.lineFull(member{id: 13, max: 2}) || w.e.lineFull(member{id: 12}) {
			t.Error("ringing is not counted")
		}
		w.e.mu.Unlock()
		b.dial(w.e)
		<-a.ended
		synctest.Wait()
		if a.sent(`EXEC Dial "PJSIP/carol&PJSIP/bob,`)+a.sent(`EXEC Dial "PJSIP/bob&PJSIP/carol,`) != 1 || b.sent("carol") != 0 || b.sent(`EXEC Dial "PJSIP/bob,`) != 1 {
			t.Errorf("rang %v and %v", a.cmds, b.cmds)
		}
		w.want(w.e, "in 14 0.024000 ANSWERED", "in 20 0.030000 ANSWERED")
	})
}

func queueStep() ivr.Step {
	return ivr.Step{ID: "q", Type: ivr.Queue, Members: []int64{11, 12}, WaitSecs: 600, RingSecs: 20, MaxCalls: 10, Links: to("next", "mail")}
}

// Eight callers for two SIP accounts: served in the order they came, never two on one account.
func TestQueueOrder(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		w := newWorld(t, queueStep(), mail)
		var mu sync.Mutex
		var order []string
		busy := map[string]int{}
		var lines []*line
		for i := 0; i < 8; i++ {
			l := w.call(time.Hour)
			l.reply = func(cmd string) string {
				m := reDial.FindStringSubmatch(cmd)
				if m == nil {
					return ""
				}
				if m[4] != "m(default)" {
					t.Errorf("no music while it rings: %s", cmd)
				}
				who := strings.Split(m[1], "&")[0]
				l.dest = map[string]answers{who: {2 * time.Second, "ANSWER", 30 * time.Second, ""}}
				mu.Lock()
				order = append(order, l.uid)
				for _, d := range strings.Split(m[1], "&") {
					if busy[d] > 0 {
						t.Errorf("%s rings while it is in use", d)
					}
				}
				busy[who]++
				mu.Unlock()
				time.AfterFunc(31*time.Second, func() { mu.Lock(); busy[who]--; mu.Unlock() })
				return ""
			}
			lines = append(lines, l)
			go l.dial(w.e)
			time.Sleep(time.Second)
		}
		for _, l := range lines {
			<-l.ended
		}
		synctest.Wait()
		var want []string
		for _, l := range lines {
			want = append(want, l.uid)
		}
		if !slices.Equal(order, want) {
			t.Errorf("served %v, came %v", order, want)
		}
		if n := len(w.records()); n != 8 {
			t.Errorf("%d records", n)
		}
		if len(w.e.queues)+len(w.e.rings)+len(w.e.reserved) != 0 {
			t.Error("left behind")
		}
	})
}

func TestQueueFullAndWaitedOut(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		q := queueStep()
		q.MaxCalls, q.WaitSecs = 1, 40
		w := newWorld(t, q, bye)
		w.flows[1] = strings.ReplaceAll(w.flows[1], `"mail"`, `"bye"`)
		a, b := w.call(time.Hour), w.call(time.Hour)
		go a.dial(w.e)
		time.Sleep(time.Second)
		b.dial(w.e)
		<-a.ended
		synctest.Wait()
		w.want(w.e, "in 0 0.000000 ANSWERED", "in 40 0.050000 ANSWERED")
		n := w.notes()
		if !strings.Contains(n, "Queue: 1 caller waiting already.") || !strings.Contains(n, "Queue: nobody free after 4") {
			t.Error(n)
		}
		if a.sent("SET MUSIC on default") != 3 { // at first and after each of two tries
			t.Errorf("music: %v", a.cmds)
		}
	})
}

// ---------------------------------------------------------------- restart in the middle

type fakePBX struct{ channels, reports string }

func (fakePBX) Connected() bool { return true }
func (p fakePBX) Command(_ context.Context, cmd string) (string, error) {
	switch {
	case strings.HasPrefix(cmd, "core show channels"):
		return p.channels, nil
	case cmd == "database show "+endFamily:
		return p.reports, nil
	}
	return "", nil
}

func (w *world) saved() [][]driver.Value {
	w.db.mu.Lock()
	defer w.db.mu.Unlock()
	last := map[string][]driver.Value{}
	for _, x := range executed(w.db.log, "INTO open_calls") {
		a := x.args
		last[a[0].Value.(string)] = []driver.Value{a[0].Value, a[3].Value, nil, nil, a[5].Value}
	}
	out := [][]driver.Value{}
	for _, r := range last {
		out = append(out, r)
	}
	return out
}

// The switch is killed in every kind of step. Asterisk lets a conversation and a recording go on and leaves
// its report; the next program makes the same records from the saved call that this one would have made.
func TestIVRKilled(t *testing.T) {
	fwd := []ivr.Step{{ID: "s", Type: ivr.Forward, Number: "12125550111", RingSecs: 5, Links: to("next", "b")},
		{ID: "b", Type: ivr.Forward, Number: "12125550112", RingSecs: 20, Links: to("next", "bye")}, bye}
	cases := []struct {
		name  string
		steps []ivr.Step
		kill  time.Duration
		dest  map[string]answers
		want  []string
		sip   driver.Value
	}{
		{"prompt", []ivr.Step{{ID: "s", Type: ivr.Digits, Prompt: say(1), WaitSecs: 20}, bye}, 10 * time.Second, nil, []string{"in 22 0.032000 ANSWERED"}, nil},
		{"queue", []ivr.Step{{ID: "s", Type: ivr.Queue, Members: []int64{11}, RingSecs: 5, WaitSecs: 100, MaxCalls: 5}, bye}, 7 * time.Second, nil, []string{"in 7 0.017000 ANSWERED"}, nil},
		{"recording", []ivr.Step{mail}, 10 * time.Second, nil, []string{"in 27 0.037000 ANSWERED"}, nil},
		{"group", []ivr.Step{{ID: "s", Type: ivr.RingGroup, Members: []int64{11, 12}, RingSecs: 20}, bye}, 10 * time.Second,
			map[string]answers{bob: {3 * time.Second, "ANSWER", 40 * time.Second, ""}}, []string{"in 43 0.053000 ANSWERED"}, int64(12)},
		{"group ringing", []ivr.Step{{ID: "s", Type: ivr.RingGroup, Members: []int64{11, 12}, RingSecs: 20}, bye}, 2 * time.Second,
			map[string]answers{bob: {3 * time.Second, "ANSWER", 40 * time.Second, ""}}, []string{"in 43 0.053000 ANSWERED"}, int64(12)},
		{"second forward", fwd, 15 * time.Second, map[string]answers{one: {0, "CONGESTION", 0, "503"}, "PJSIP/7712125550112@carrier-1": {0, "CONGESTION", 0, "503"}, third: {4 * time.Second, "ANSWER", 60 * time.Second, "200"}},
			[]string{"out 0 0.000000 NO ANSWER", "out 60 0.140000 ANSWERED", "in 69 0.079000 ANSWERED"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			inBubble(t, func(t *testing.T) {
				w := newWorld(t, c.steps...)
				l := w.call(time.Hour)
				l.dest, l.speak = c.dest, 20*time.Second
				near, far := net.Pipe()
				l.c = far
				go l.run()
				s, err := newSession(near)
				if err != nil {
					t.Fatal(err)
				}
				done := make(chan struct{})
				go func() { w.e.inbound(s); close(done) }()
				time.Sleep(c.kill)
				w.open = w.saved()
				near.Close() // from here on the old engine can write nothing: it lost the call
				<-done
				if n := len(w.records()); n != 0 {
					t.Fatalf("%d records from the killed engine", n)
				}

				e := New(w.e.DB)
				w.mu.Lock()
				w.e = e
				w.mu.Unlock()
				if err := e.Load(context.Background()); err != nil {
					t.Fatal(err)
				}
				if e.custCh[7] != 1 || e.reserved[7] == 0 {
					t.Error("money and channel must stay taken")
				}
				e.sweep(context.Background(), fakePBX{channels: "PJSIP/x!a!1!1!Up!Dial!!!!!3!1!b!" + l.uid}, true)
				if len(w.records()) != 0 {
					t.Error("closed while it is still up")
				}
				pbx := fakePBX{reports: "/" + endFamily + "/" + l.uid + " : " + <-l.ended}
				e.sweep(context.Background(), pbx, true)
				e.sweep(context.Background(), pbx, true)
				if r := w.want(e, c.want...); len(r) > 0 && r[len(r)-1].sip != c.sip {
					t.Errorf("SIP account %v", r[len(r)-1].sip)
				}
			})
		})
	}
}

// Asterisk died with the switch: what is certain is charged.
func TestIVRVanished(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		w := newWorld(t, bye)
		l := testCall()
		l.rec.dir, l.rec.sell, l.ivr = "in", rating.Rate{RatePerMin: 60000, ConnectFee: 10000, Increment: 1}, &ivrCall{Answered: l.StartedAt, Limit: 100}
		l.try, l.rec.tries = attempt{}, nil
		l.saved, l.orphan, l.seen = true, true, l.StartedAt.Add(30*time.Second)
		w.e.begin(l)
		w.e.sweep(context.Background(), fakePBX{}, true)
		w.want(w.e, "in 30 0.040000 ANSWERED")
	})
}

// A report from before the IVR fields came is still read.
func TestOldReport(t *testing.T) {
	r := parseEnd("1798342170|ANSWER|5|16|200|x|")
	if !r.exact.IsZero() || !r.talk.IsZero() || r.callee != "" || r.secs != 5 {
		t.Fatalf("%+v", r)
	}
}

// ---------------------------------------------------------------- voicemail

func TestIVRVoicemail(t *testing.T) {
	for _, c := range []struct {
		name  string
		speak time.Duration
		kept  int
	}{{"kept", 12 * time.Second, 1}, {"too short", time.Second, 0}} {
		t.Run(c.name, func(t *testing.T) {
			inBubble(t, func(t *testing.T) {
				w := newWorld(t, mail)
				l := w.call(time.Hour)
				l.speak = c.speak
				l.dial(w.e)
				synctest.Wait()
				if n := len(w.records()); n != 1 {
					t.Fatalf("%d records", n)
				}
				got := executed(w.db.log, "INTO voicemails")
				if len(got) != c.kept {
					t.Fatalf("%d messages", len(got))
				}
				if c.kept == 1 {
					a := got[0].args
					if a[9].Value != int64(7) || a[0].Value != int64(1) || a[3].Value != "12125550123" || a[4].Value != l.uid || a[5].Value != int64(12) || a[7].Value != "a@example.com" {
						t.Errorf("message: %v %v %v %v %v %v", a[9].Value, a[0].Value, a[3].Value, a[4].Value, a[5].Value, a[7].Value)
					}
				}
				if left, _ := filepath.Glob(voicemail.Dir + "/*"); len(left) != 0 {
					t.Errorf("files left: %v", left)
				}
			})
		})
	}
}

func TestIVRVoicemailDiskFull(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		w := newWorld(t, mail)
		diskFull = func(map[string]string) bool { return true }
		l := w.call(time.Hour)
		l.dial(w.e)
		w.want(w.e, "in 2 0.012000 ANSWERED")
		if l.sent("RECORD") != 0 || !strings.Contains(w.notes(), "disk is almost full") {
			t.Error(w.notes())
		}
	})
}
