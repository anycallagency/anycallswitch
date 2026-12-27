package agi

import (
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"database/sql/driver"
	"errors"
	"net"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"anycall-switch/internal/ivr"
	"anycall-switch/internal/stir"
)

// ---------------------------------------------------------------- calls by a customer

// office is the world of ivrcall_test.go with calls to outside by customer 7's line alice (plan 3; the
// prefix 99 picks plan 4).
type office struct {
	*world
	cli     string           // the line's own caller ID
	allowed []string         // the customer's caller IDs
	pool    string           // presented from a caller-ID pool
	require map[int64]bool   // plans that want level A or B
	tns     map[string]owner // registered numbers
	more    func(q string, args []driver.NamedValue) [][]driver.Value
}

type owner struct {
	cust  int64 // 0 = the switch
	level string
}

func newOffice(t *testing.T) *office {
	o := &office{world: newWorld(t, bye), cli: "12125550123", require: map[int64]bool{3: true}, tns: map[string]owner{}}
	o.db.many = o.answer
	return o
}

func (o *office) answer(q string, args []driver.NamedValue) [][]driver.Value {
	row := func(v ...driver.Value) [][]driver.Value { return [][]driver.Value{v} }
	none := [][]driver.Value{}
	if o.more != nil {
		if rows := o.more(q, args); rows != nil {
			return rows
		}
	}
	switch {
	case strings.Contains(q, "FROM sip_accounts s JOIN customers c"):
		return row(int64(11), "alice", o.cli, "", "password", "", int64(0), "active", int64(7), "Test", "prepaid", o.balance, "0", int64(0), int64(5), "active", "off", nil, int64(3))
	case strings.Contains(q, "SELECT username FROM sip_accounts"):
		if args[2].Value == "bob" {
			return row("bob")
		}
		return none
	case strings.Contains(q, "FROM rate_plans WHERE tech_prefix"):
		if strings.HasPrefix(args[0].Value.(string), "99") {
			return row(int64(4), "99")
		}
		return none
	case strings.Contains(q, "SELECT stir_require_ab"):
		return row(o.require[args[0].Value.(int64)])
	case strings.Contains(q, "FROM stir_tns"):
		n, ok := o.tns[args[0].Value.(string)]
		if !ok {
			return none
		}
		if n.cust == 0 {
			return row(nil, n.level)
		}
		return row(n.cust, n.level)
	case strings.Contains(q, "FROM caller_ids"):
		out := none
		for _, n := range o.allowed {
			out = append(out, []driver.Value{n})
		}
		return out
	case strings.Contains(q, "FROM sec_policy") && o.pool != "":
		return row("customer", nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, int64(1), int64(5))
	case strings.Contains(q, "FROM sec_entries e JOIN sec_pools"):
		return row(o.pool)
	}
	return o.world.answer(q, args)
}

// place is a call to 12125550111, busy, from a phone that says 13105550199.
func (o *office) place(context, number string) *line {
	l := o.call(time.Hour)
	l.route = true
	l.env = "agi_channel: PJSIP/alice-1\nagi_context: " + context + "\nagi_callerid: 13105550199\nagi_extension: " + number + "\n"
	switch context {
	case "anycall-customers":
		l.set("CHANNEL(endpoint)", "alice")
	case "anycall-webrtc":
		l.set("CHANNEL(endpoint)", "web-alice")
		l.set("ACS_DIAL_AS", "alice")
	case "anycall-dialas":
		l.set("CHANNEL(endpoint)", "")
		l.set("ACS_DIAL_AS", "alice")
	}
	l.dest = map[string]answers{one: {time.Second, "BUSY", 0, "486"}, bob: {time.Second, "BUSY", 0, "486"}}
	return l
}

func (o *office) src() string {
	return executed(o.db.done, "INTO cdrs")[0].args[8].Value.(string)
}

func TestRequireAttestation(t *testing.T) {
	const why = "Caller ID 12125550123 is not registered at attestation A or B, which this plan requires."
	mine := func(level string) map[string]owner { return map[string]owner{"12125550123": {7, level}} }
	cases := []struct {
		name string
		set  func(o *office)
		why  string // "" = the call goes out
		src  string
	}{
		{"own A", func(o *office) { o.tns = mine("A") }, "", "12125550123"},
		{"own B", func(o *office) { o.tns = mine("B") }, "", "12125550123"},
		{"own C", func(o *office) { o.tns = mine("C") }, why, "12125550123"},
		{"the switch's", func(o *office) { o.tns = map[string]owner{"12125550123": {0, "A"}} }, "", "12125550123"},
		{"somebody else's", func(o *office) { o.tns = map[string]owner{"12125550123": {8, "A"}} }, why, "12125550123"},
		{"not registered", func(*office) {}, why, "12125550123"},
		{"ten digits and marks", func(o *office) { o.tns, o.cli = mine("A"), "+1 (212) 555-0123" }, "", "+1 (212) 555-0123"},
		{"ten digits", func(o *office) { o.tns, o.cli = mine("A"), "2125550123" }, "", "2125550123"},
		{"a plus is not shown", func(o *office) { o.cli = "+12125550123" }, why, "+12125550123"},
		{"the phone's own number", func(o *office) { o.tns, o.cli = mine("A"), "" }, strings.Replace(why, "12125550123", "13105550199", 1), "13105550199"},
		{"one of the customer's list", func(o *office) { o.tns, o.cli, o.allowed = mine("A"), "", []string{"12125550123"} }, "", "12125550123"},
		{"the list has another", func(o *office) { o.tns, o.allowed = mine("A"), []string{"14155550100"} }, strings.Replace(why, "12125550123", "14155550100", 1), "14155550100"},
		{"registered number from a pool", func(o *office) { o.tns, o.cli, o.pool = mine("A"), "14155550100", "12125550123" }, "", "12125550123"},
		{"another number from a pool", func(o *office) { o.tns, o.pool = mine("A"), "14155550100" }, strings.Replace(why, "12125550123", "14155550100", 1), "14155550100"},
		{"not wanted", func(o *office) { o.require = nil }, "", "12125550123"},
	}
	for _, where := range []string{"anycall-customers", "anycall-webrtc", "anycall-dialas"} { // phones; the web dialer; campaigns and transfers
		for _, c := range cases {
			if where == "anycall-webrtc" && c.name == "the phone's own number" {
				continue // a browser has none
			}
			t.Run(where+" "+c.name, func(t *testing.T) {
				inBubble(t, func(t *testing.T) {
					o := newOffice(t)
					c.set(o)
					l := o.place(where, "12125550111")
					l.dial(o.e)
					<-l.ended
					if c.why == "" {
						r := o.want(o.e, "out 0 0.000000 BUSY")
						if l.sent("EXEC Dial") != 1 || r[0].reason != "" {
							t.Error(r, l.cmds)
						}
					} else {
						o.refused(l, "out 0 0.000000 BLOCKED", c.why, 21)
					}
					if o.src() != c.src {
						t.Errorf("the record shows %s, want %s", o.src(), c.src)
					}
				})
			})
		}
	}
}

// refused checks a call that was refused before anything was held, dialled or saved.
func (w *world) refused(l *line, want, why string, cause int) {
	w.t.Helper()
	r := w.want(w.e, want)
	if len(r) == 1 && r[0].reason != why {
		w.t.Errorf("reason %q, want %q", r[0].reason, why)
	}
	if l.sent("EXEC Dial") != 0 || l.sent("ACS_OPEN") != 0 || len(executed(w.db.log, "open_calls")) != 0 || w.e.seq != 0 || len(w.e.cps[7]) != 0 {
		w.t.Errorf("not refused before the money: %v", l.cmds)
	}
	if l.sent(`EXEC Hangup "`+map[int]string{21: "21", 34: "34"}[cause]+`"`) != 1 {
		w.t.Errorf("hangup: %v", l.cmds)
	}
}

func TestRequireAttestationOfTheCallsPlan(t *testing.T) {
	inBubble(t, func(t *testing.T) { // the prefix picks a plan that asks for it
		o := newOffice(t)
		o.require = map[int64]bool{4: true}
		l := o.place("anycall-customers", "9912125550111")
		l.dial(o.e)
		o.refused(l, "out 0 0.000000 BLOCKED", "Caller ID 12125550123 is not registered at attestation A or B, which this plan requires.", 21)
	})
	inBubble(t, func(t *testing.T) { // and one that does not
		o := newOffice(t)
		l := o.place("anycall-customers", "9912125550111")
		l.dial(o.e)
		o.want(o.e, "out 0 0.000000 BUSY")
	})
}

func TestRequireAttestationNoCallerID(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		o := newOffice(t)
		o.cli = ""
		l := o.place("anycall-webrtc", "12125550111")
		l.dial(o.e)
		o.refused(l, "out 0 0.000000 BLOCKED", "Caller ID (none) is not registered at attestation A or B, which this plan requires.", 21)
	})
}

func TestRequireAttestationDatabaseError(t *testing.T) {
	for _, q := range []string{"SELECT stir_require_ab", "FROM stir_tns"} {
		inBubble(t, func(t *testing.T) {
			o := newOffice(t)
			o.db.deny = q
			l := o.place("anycall-customers", "12125550111")
			l.dial(o.e)
			o.refused(l, "out 0 0.000000 FAILED", "Database error while checking the attestation of the caller ID.", 34)
		})
	}
}

// Calls between own lines and forwards of an incoming call are not asked: the number is not the customer's to choose.
func TestRequireAttestationNotAsked(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		o := newOffice(t)
		l := o.place("anycall-customers", "bob")
		l.dial(o.e)
		if l.sent("EXEC Dial") != 1 {
			t.Error(l.cmds)
		}
		o.want(o.e, "out 0 0.000000 ON-NET")
	})
	inBubble(t, func(t *testing.T) { // a number that forwards
		o := newOffice(t)
		o.flows, o.did["fail"] = nil, "12125550111"
		l := o.call(time.Hour)
		l.dest = map[string]answers{one: {time.Second, "BUSY", 0, "486"}}
		l.dial(o.e)
		o.want(o.e, "out 0 0.000000 BUSY", "in 0 0.000000 BUSY")
	})
	inBubble(t, func(t *testing.T) { // an IVR that forwards
		o := newOffice(t)
		o.flows = map[int64]string{1: flowOf(ivr.Step{ID: "a", Type: ivr.Forward, Number: "12125550111", RingSecs: 10, Links: to("next", "bye")}, bye)}
		l := o.call(time.Hour)
		l.dest = map[string]answers{one: {time.Second, "BUSY", 0, "486"}}
		l.dial(o.e)
		o.want(o.e, "out 0 0.000000 BUSY", "in 1 0.011000 ANSWERED")
	})
}

// The first carrier gets a signature, the second sends another caller ID that is below the plan's lowest
// level: the first one's header must not go with it.
func TestSignedLevelPerCarrier(t *testing.T) {
	stir.KeyDir = t.TempDir()
	kp, _ := stir.GenerateKey()
	sealed, err := stir.Seal(kp)
	if err != nil {
		t.Fatal(err)
	}
	inBubble(t, func(t *testing.T) {
		o := newOffice(t)
		o.require, o.tns = nil, map[string]owner{"12125550123": {7, "A"}}
		o.more = func(q string, args []driver.NamedValue) [][]driver.Value {
			row := func(v ...driver.Value) [][]driver.Value { return [][]driver.Value{v} }
			switch {
			case strings.Contains(q, "stir_us_only"):
				return row("stir_enabled", "1")
			case strings.Contains(q, "FROM stir_keys"):
				return row(int64(1), sealed, "fp")
			case strings.Contains(q, "FROM stir_certs"):
				return row(int64(2), "https://cert.example.com/a.pem", time.Now().Add(time.Hour))
			case strings.Contains(q, "FROM stir_trunks"):
				return row(int64(1))
			case strings.Contains(q, "SELECT stir_mode"):
				return row("switch", "none", "A")
			case strings.Contains(q, "SELECT t.customer_id, t.attest"):
				if args[0].Value == "12125550123" {
					return row(int64(7), "A", nil)
				}
				return [][]driver.Value{}
			case strings.Contains(q, "FROM route_group_carriers"):
				return [][]driver.Value{{int64(1), "One", "77", int64(0), "", int64(0), int64(0), int64(0), "0", int64(1)}, {int64(2), "Two", "", int64(0), "1415", int64(4), int64(0), int64(0), "0", int64(1)}}
			}
			return nil
		}
		l := o.place("anycall-customers", "12125550111")
		l.dest = map[string]answers{one: {time.Second, "CONGESTION", 0, "503"}, two: {time.Second, "BUSY", 0, "486"}}
		l.dial(o.e)
		o.want(o.e, "out 0 0.000000 BUSY")
		if l.sent(`SET VARIABLE "__STIR_IDENTITY" "eyJ`) != 1 || l.get("__STIR_IDENTITY") != "" || l.get("STIR_ATTEST") != "" {
			t.Errorf("header left for the second carrier: %v", l.cmds)
		}
		log := executed(o.db.log, "INTO stir_sign_log")
		if len(log) != 2 || log[0].args[7].Value != true || log[0].args[5].Value != "A" ||
			log[1].args[7].Value != false || log[1].args[5].Value != "B" || log[1].args[8].Value != "level B is below the plan's level A" {
			t.Errorf("sign log: %+v", log)
		}
	})
}

// ---------------------------------------------------------------- incoming calls

// signer is a caller's provider with a certificate of a trusted authority.
type signer struct {
	key  *ecdsa.PrivateKey
	cert []*x509.Certificate
	ca   string
}

func newSigner(t *testing.T) *signer {
	kp, _ := stir.GenerateKey()
	k, err := stir.ParseKey(kp)
	if err != nil {
		t.Fatal(err)
	}
	leaf, ca, err := stir.TestCert(k, "SHAKEN TEST", 30, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	certs, err := stir.ParseCerts([]byte(leaf))
	if err != nil {
		t.Fatal(err)
	}
	return &signer{k, []*x509.Certificate{certs[0].Cert}, ca}
}

func (g *signer) identity(t *testing.T, orig string) string {
	_, id, _, err := stir.Sign(g.key, "https://cert.example.com/a.pem", "B", orig, "12075550100", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// verifying is a call to customer 7's number with the check switched on.
func verifying(t *testing.T, onFail string) (*world, *line, *signer) {
	w := newWorld(t, bye)
	w.did["verify"], w.did["onfail"] = int64(1), onFail
	g := newSigner(t)
	w.db.many = func(q string, args []driver.NamedValue) [][]driver.Value {
		if strings.Contains(q, "FROM stir_cas") {
			return [][]driver.Value{{g.ca}}
		}
		return w.answer(q, args)
	}
	w.e.verifier.Fetch = func(context.Context, string) ([]*x509.Certificate, error) { return g.cert, nil }
	return w, w.call(time.Hour), g
}

// result checks the one stored line about the call.
func (w *world) result(result, attest string, refused bool, detail string) {
	w.t.Helper()
	synctest.Wait()
	list := executed(w.db.log, "INTO stir_verifications")
	if len(list) != 1 {
		w.t.Fatalf("%d results stored", len(list))
	}
	var got []driver.Value
	for _, a := range list[0].args {
		got = append(got, a.Value)
	}
	want := []driver.Value{"1798.1", int64(7), int64(5), "12125550123", "12075550100", attest}
	for i := range want {
		if got[i] != want[i] {
			w.t.Errorf("column %d: %v, want %v", i, got[i], want[i])
		}
	}
	if got[7] != result || got[8] != refused || !strings.Contains(got[9].(string), detail) {
		w.t.Errorf("stored %v, want %s, refused %v, %q", got[6:], result, refused, detail)
	}
}

func TestVerifyOff(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		w, l, g := verifying(t, "sip403")
		w.did["verify"] = int64(0)
		l.set("PJSIP_HEADER(read,Identity,1)", g.identity(t, "12125550199"))
		l.dial(w.e)
		synctest.Wait()
		w.want(w.e, "in 0 0.000000 ANSWERED")
		if l.sent("PJSIP_HEADER") != 0 || len(executed(w.db.log, "stir_verifications")) != 0 {
			t.Error("checked although the plan does not ask for it")
		}
	})
}

func TestVerifyResults(t *testing.T) {
	for _, header := range []string{"Identity,1", "y,1"} {
		inBubble(t, func(t *testing.T) {
			w, l, g := verifying(t, "sip403")
			l.set("PJSIP_HEADER(read,"+header+")", g.identity(t, "12125550123"))
			l.dial(w.e)
			w.result("pass", "B", false, "")
			w.want(w.e, "in 0 0.000000 ANSWERED")
		})
	}
	inBubble(t, func(t *testing.T) { // no signature is no reason to refuse
		w, l, _ := verifying(t, "sip403")
		l.dial(w.e)
		w.result("none", "", false, "")
		w.want(w.e, "in 0 0.000000 ANSWERED")
	})
	inBubble(t, func(t *testing.T) {
		w, l, g := verifying(t, "sip503")
		w.e.verifier.Fetch = func(context.Context, string) ([]*x509.Certificate, error) { return nil, errors.New("HTTP 500") }
		l.set("PJSIP_HEADER(read,Identity,1)", g.identity(t, "12125550123"))
		l.dial(w.e)
		w.result("unchecked", "B", false, "HTTP 500")
		w.want(w.e, "in 0 0.000000 ANSWERED")
	})
	for action, cause := range map[string]int{"none": 0, "sip403": 21, "sip503": 34} {
		inBubble(t, func(t *testing.T) {
			w, l, g := verifying(t, action)
			l.set("PJSIP_HEADER(read,Identity,1)", "eyJ.eyJ.x;ppt=div")
			l.set("PJSIP_HEADER(read,Identity,2)", g.identity(t, "12125550199"))
			l.dial(w.e)
			w.result("fail", "B", cause > 0, "signed for 12125550199")
			if cause == 0 {
				w.want(w.e, "in 0 0.000000 ANSWERED")
				return
			}
			w.refused(l, "in 0 0.000000 BLOCKED", "Signature check failed: signed for another caller number.", cause)
		})
	}
}

// The signature is for the P-Asserted-Identity number; the phone shows the company's toll-free number.
func TestVerifyAsserted(t *testing.T) {
	for _, c := range []struct{ first, second, want, detail string }{
		{"<sip:+12125550199@10.0.0.1>", "", "pass", "P-Asserted-Identity has 12125550199, From has 12125550123"},
		{"<sip:acme@10.0.0.1>", "<tel:+12125550199>", "pass", "P-Asserted-Identity has 12125550199"},
		{"<sip:+12125550188@10.0.0.1>", "", "fail", "signed for 12125550199"},
		{"", "", "fail", "signed for 12125550199"},
	} {
		inBubble(t, func(t *testing.T) {
			w, l, g := verifying(t, "sip403")
			l.set("PJSIP_HEADER(read,Identity,1)", g.identity(t, "12125550199"))
			l.set("PJSIP_HEADER(read,P-Asserted-Identity,1)", c.first)
			l.set("PJSIP_HEADER(read,P-Asserted-Identity,2)", c.second)
			l.dial(w.e)
			w.result(c.want, "B", c.want == "fail", c.detail)
		})
	}
	inBubble(t, func(t *testing.T) { // a call without a signature is not asked for more
		w, l, _ := verifying(t, "sip403")
		l.dial(w.e)
		w.result("none", "", false, "")
		if l.sent("P-Asserted-Identity") != 0 {
			t.Error("read for nothing")
		}
	})
}

// Whatever happens in the check, the call goes on after 2.5 seconds at most.
func TestVerifyNeverStopsACall(t *testing.T) {
	for name, fetch := range map[string]func(context.Context, string) ([]*x509.Certificate, error){
		"hangs":   func(context.Context, string) ([]*x509.Certificate, error) { time.Sleep(time.Minute); return nil, nil },
		"panics":  func(context.Context, string) ([]*x509.Certificate, error) { panic("x") },
		"nothing": func(context.Context, string) ([]*x509.Certificate, error) { return nil, nil },
	} {
		inBubble(t, func(t *testing.T) {
			w, l, g := verifying(t, "sip403")
			w.e.verifier.Fetch = fetch
			l.set("PJSIP_HEADER(read,Identity,1)", g.identity(t, "12125550123"))
			start := time.Now()
			l.dial(w.e)
			took := time.Since(start)
			want := "internal error"
			if name == "hangs" {
				want = "took too long"
			}
			if took > verifyTime || (name == "hangs") != (took == verifyTime) {
				t.Errorf("%s: %v", name, took)
			}
			w.want(w.e, "in 0 0.000000 ANSWERED")
			w.result("unchecked", "", false, want)
			time.Sleep(time.Minute) // until the one that hangs is over
		})
	}
	inBubble(t, func(t *testing.T) { // the result cannot be stored
		w, l, _ := verifying(t, "sip403")
		w.e.DB.SetMaxOpenConns(2) // the slow insert has its own
		w.db.fail = func(q string, _ []driver.NamedValue) error {
			if strings.Contains(q, "stir_verifications") {
				time.Sleep(3 * time.Second)
				return errors.New("no")
			}
			return nil
		}
		l.dial(w.e)
		time.Sleep(10 * time.Second)
		w.want(w.e, "in 0 0.000000 ANSWERED")
	})
	inBubble(t, func(t *testing.T) { // the caller leaves meanwhile
		w, _, g := verifying(t, "sip403")
		l := w.call(time.Second)
		l.uid = "1798.1"
		w.e.verifier.Fetch = func(ctx context.Context, _ string) ([]*x509.Certificate, error) { <-ctx.Done(); return nil, ctx.Err() }
		l.set("PJSIP_HEADER(read,Identity,1)", g.identity(t, "12125550123"))
		l.dial(w.e)
		w.want(w.e, "in 0 0.000000 CANCEL")
	})
}

// At most five headers are read, however many a call has.
func TestVerifyReadsFewHeaders(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		w, l, _ := verifying(t, "sip403")
		l.reply = func(cmd string) string {
			if strings.Contains(cmd, "PJSIP_HEADER(read,Identity") {
				return "result=1 (x)"
			}
			return ""
		}
		l.dial(w.e)
		if n := l.sent("PJSIP_HEADER(read,Identity"); n != verifyHeaders {
			t.Errorf("%d headers read", n)
		}
		w.result("none", "", false, "")
	})
}

// A header comes through the call's connection to Asterisk as it was sent.
func TestGetLongHeader(t *testing.T) {
	value := `eyJhbGciOi.` + strings.Repeat("aB9_-", 800) + `.x;info=<https://a.example.com/x(1)?a="b";c=\d>;alg=ES256;ppt="shaken" (a) result=1 ("`
	near, far := net.Pipe()
	defer near.Close()
	go func() {
		buf := make([]byte, 4096)
		far.Write([]byte("agi_uniqueid: 1\n\n"))
		far.Read(buf)
		far.Write([]byte("200 result=1 (" + value + ")\n"))
		far.Read(buf)
		far.Write([]byte("200 result=1 ()\n"))
	}()
	s, err := newSession(near)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.get("${PJSIP_HEADER(read,Identity,1)}"); got != value {
		t.Errorf("got %d of %d characters", len(got), len(value))
	}
	if got := s.get("${PJSIP_HEADER(read,Identity,2)}"); got != "" || s.lost != nil {
		t.Errorf("a missing header gives %q, %v", got, s.lost)
	}
}
