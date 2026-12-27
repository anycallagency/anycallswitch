package agi

import (
	"database/sql"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"anycall-switch/internal/money"
	"anycall-switch/internal/rating"
)

func num(n int64) sql.NullInt64 { return sql.NullInt64{Int64: n, Valid: true} }

func testCall() *LiveCall {
	t0 := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	rate := rating.Rate{Prefix: "44", RatePerMin: 12300, ConnectFee: 1000, Increment: 1}
	return &LiveCall{Channel: "PJSIP/c1-1", CustomerID: 7, MaxSeconds: 600, StartedAt: t0, uid: "1.1", hold: 124000, line: 3,
		rec: callRecord{uniqueid: "1.1", src: "c1", dst: "4401", prefix: "44", started: t0, custID: num(7), sipID: num(3), carrierID: num(2), sell: rate,
			tries: []attempt{{seq: 1, carrierID: num(1), started: t0, seconds: 2, dialStatus: "CONGESTION", sipCode: num(503), cause: num(34)}}},
		try: attempt{seq: 2, carrierID: num(2), started: t0.Add(2 * time.Second)}}
}

func TestSavedCallKeepsEverything(t *testing.T) {
	l := testCall()
	fwd := l.rec
	fwd.dir, fwd.did, fwd.billsec = "out", num(9), 12
	b, err := json.Marshal(savedCall{Live: *l, Line: l.line, Main: l.rec, Fwd: &fwd, Try: l.try})
	if err != nil {
		t.Fatal(err)
	}
	var got savedCall
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Main, l.rec) || !reflect.DeepEqual(*got.Fwd, fwd) || !reflect.DeepEqual(got.Try, l.try) || got.Line != 3 || got.Live.CustomerID != 7 {
		t.Fatalf("saved call changed: %+v", got)
	}
}

func TestParseManagerOutput(t *testing.T) {
	up := parseChannels("PJSIP/c1-1!anycall-customers!4401!2!Up!Dial!PJSIP/x@carrier-1,60!c1!!!3!12!bridge!1798342163.22\nLocal/1@a;2!x!1!2!Ring!!!!!!3!1!!1798342163.23\nrubbish\n")
	if !reflect.DeepEqual(up, map[string]chanState{"1798342163.22": {true, true}, "1798342163.23": {}}) {
		t.Fatalf("channels: %v", up)
	}
	m := parseFamily("/acs-end/1798342163.22                            : 1798342170|ANSWER|5|16|200|PJSIP/c1-1|\n/pbx/UUID  : x\n2 results found.\n", endFamily)
	if len(m) != 1 {
		t.Fatalf("family: %v", m)
	}
	r := parseEnd(m["1798342163.22"])
	if r.status != "ANSWER" || r.secs != 5 || r.cause != num(16) || r.sipCode != num(200) || r.hangupSource != "PJSIP/c1-1" || r.ended.Unix() != 1798342170 {
		t.Fatalf("report: %+v", r)
	}
	if r := parseEnd(""); r.secs != 0 || !r.ended.IsZero() || r.cause.Valid {
		t.Fatalf("empty report: %+v", r)
	}
}

func TestLostCallRecords(t *testing.T) {
	l := testCall()
	r := l.reported(endReport{ended: l.StartedAt.Add(20 * time.Second), status: "ANSWER", secs: 13, cause: num(16)})
	if len(r) != 1 || r[0].billsec != 13 || r[0].duration != 20 || r[0].disposition != "ANSWERED" || len(r[0].tries) != 2 || r[0].tries[1].seq != 2 {
		t.Fatalf("answered: %+v", r)
	}
	if r := l.reported(endReport{ended: l.StartedAt, status: "BUSY", secs: 13}); r[0].billsec != 0 || r[0].disposition != "BUSY" {
		t.Fatalf("busy must not be charged: %+v", r)
	}
	// Asterisk died: nothing without a known answer, else up to the last sighting
	l.seen = l.StartedAt.Add(30 * time.Second)
	if r := l.vanished(); r[0].billsec != 0 || r[0].disposition != "FAILED" {
		t.Fatalf("no answer known: %+v", r)
	}
	l.answered = l.StartedAt.Add(10 * time.Second)
	if r := l.vanished(); r[0].billsec != 20 || r[0].disposition != "ANSWERED" {
		t.Fatalf("20 seconds are certain: %+v", r)
	}
	l.seen = l.StartedAt.Add(2 * time.Hour)
	if r := l.vanished(); r[0].billsec != l.MaxSeconds {
		t.Fatalf("never more than the limit: %+v", r)
	}
	// a forwarded call leaves two records
	fwd := l.rec
	fwd.dir = "out"
	l.fwd = &fwd
	if r := l.reported(endReport{status: "ANSWER", secs: 4}); len(r) != 2 || r[0].dir != "out" || r[1].billsec != 4 {
		t.Fatalf("forwarded: %+v", r)
	}
}

func TestHoldsAndLimits(t *testing.T) {
	e := New(nil)
	l := testCall()
	e.begin(l)
	if e.reserved[7] != 124000 || e.custCh[7] != 1 || e.sipCh[3] != 1 || e.byUID["1.1"] != l {
		t.Fatal("begin did not count the call")
	}
	e.useLine(l, 4)
	e.setHold(l, 50000)
	if e.sipCh[3] != 0 || e.sipCh[4] != 1 || e.reserved[7] != 50000 {
		t.Fatal("line or hold not moved")
	}
	before := time.Now()
	e.release(l, 2000)
	e.release(l, 2000) // twice changes nothing
	if e.reserved[7] != 0 || e.custCh[7] != 0 || e.sipCh[4] != 0 || len(e.live) != 0 || len(e.byUID) != 0 {
		t.Fatal("release left something behind")
	}
	if e.postedSince(7, before) != 2000 || e.postedSince(7, time.Now().Add(time.Second)) != 0 {
		t.Fatal("the charge just posted must count for balances read before it")
	}
}

func TestAIHeldPerCustomer(t *testing.T) {
	e := New(nil)
	e.setAI(1, aiHold{cust: 7, amount: 300})
	e.setAI(2, aiHold{cust: 7, amount: 200})
	e.setAI(1, aiHold{cust: 7, amount: 100, due: 50})
	if held, due := e.Held(7); held != 300 || due != 50 {
		t.Fatalf("held %d due %d", held, due)
	}
	e.ReleaseAI(1)
	e.ReleaseAI(1)
	e.ReleaseAI(2)
	if held, _ := e.Held(7); held != 0 || len(e.aiSum) != 0 {
		t.Fatal("money still held")
	}
}

func TestFitAI(t *testing.T) {
	tel := rating.Rate{RatePerMin: 12000, Increment: 1} // 200 micro a second
	const ai = money.Micro(100000)
	cases := []struct {
		name                 string
		room, others         money.Micro
		included             int64
		elapsed, telLeft     int
		wantMin, wantSec     int
		wantAmount, wantTels money.Micro
	}{
		{"nothing", 0, 0, 0, 1, 700, 0, 0, 0, 0},
		{"a minute of AI but not of phone", 100000, 0, 0, 1, 700, 0, 0, 0, 0},
		{"exactly one minute", 100000 + 68*200, 0, 0, 1, 700, 1, 57, 100000, 68 * 200},
		{"all it may last", 10e6, 0, 0, 1, 700, 10, 597, 1000000, 608 * 200},
		{"others go before a second minute", 300000, 113600, 0, 1, 700, 1, 57, 100000, 68 * 200},
		{"included minutes are free", 40000, 0, 3, 1, 700, 3, 177, 0, 188 * 200},
		{"cut with the phone call", 10e6, 0, 0, 1, 100, 2, 100, 200000, 101 * 200},
		{"the phone call is almost over", 10e6, 0, 0, 1, 5, 0, 0, 0, 0},
	}
	for _, c := range cases {
		got := fitAI(c.room, c.others, ai, c.included, 10, tel, c.elapsed, c.telLeft)
		if got != (aiLimit{c.wantMin, c.wantSec, c.wantAmount, c.wantTels}) {
			t.Errorf("%s: %+v", c.name, got)
		}
		if got.minutes > 0 && got.amount+got.telMoney > c.room {
			t.Errorf("%s: more than there is", c.name)
		}
	}
}

// A record the database refuses must not keep the channel, the whole hold or the other calls.
func TestRefusedRecordIsSetAside(t *testing.T) {
	e := New(nil)
	l := testCall()
	l.orphan = true
	e.begin(l)
	recs := l.reported(endReport{ended: l.StartedAt.Add(70 * time.Second), status: "ANSWER", secs: 60})
	now := time.Now()
	for i := 1; i <= 12; i++ {
		if aside := e.later(l, recs, now); aside != (i == setAsideAfter) {
			t.Fatalf("try %d: set aside %v", i, aside)
		}
		if i < setAsideAfter && (len(e.live) != 1 || e.custCh[7] != 1 || e.reserved[7] != 124000) {
			t.Fatalf("try %d: let go too early", i)
		}
		if wait := l.retry.Sub(now); wait < 2*time.Second || wait > retryLongest {
			t.Fatalf("try %d: next try in %v", i, wait)
		}
	}
	if len(e.live) != 0 || e.custCh[7] != 0 || e.sipCh[3] != 0 {
		t.Fatal("the channels of an ended call are still counted")
	}
	if e.reserved[7] != 13300 { // 1000 to connect and one minute of 12300
		t.Fatalf("held %d, want what the call cost", e.reserved[7])
	}
	if len(e.orphans()) != 0 {
		t.Fatal("asked again before its time")
	}
	l.retry = time.Time{}
	if o := e.orphans(); len(o) != 1 || !l.saved || len(l.final) != 1 {
		t.Fatal("the call is forgotten")
	}
	e.release(l, 13300)
	if e.reserved[7] != 0 || e.custCh[7] != 0 || e.sipCh[3] != 0 || len(e.byUID) != 0 {
		t.Fatal("the late record freed something twice, or not at all")
	}
}

// A call whose line was gone before anything was dialled still leaves a record the database takes.
func TestNeverDialled(t *testing.T) {
	l := testCall()
	l.rec.tries, l.try, l.seen = nil, attempt{}, l.StartedAt.Add(3*time.Second)
	r := l.notDialled()
	if len(r) != 1 || r[0].disposition != "FAILED" || r[0].billsec != 0 || r[0].charge() != 0 || r[0].duration != 3 || r[0].started.IsZero() ||
		r[0].uniqueid != "1.1" || r[0].custID != num(7) || r[0].reason == "" {
		t.Fatalf("%+v", r)
	}
}

func TestAnyBytesFromAPhone(t *testing.T) {
	if got := clean("agi_callerid: Jos\xe9 1\xff2\r\n"); got != "agi_callerid: Jos 12" {
		t.Fatalf("%q", got)
	}
}
