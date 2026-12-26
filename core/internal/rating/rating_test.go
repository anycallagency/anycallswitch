package rating

import (
	"testing"

	"anycall-switch/internal/money"
)

func m(s string) money.Micro {
	v, err := money.Parse(s)
	if err != nil {
		panic(err)
	}
	return v
}

func TestNormalize(t *testing.T) {
	cases := map[string]string{"+1 (212) 555-0100": "12125550100", "0044 20 7946": "44207946", "abc": ""}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q)=%q want %q", in, got, want)
		}
	}
}

func TestPrefixes(t *testing.T) {
	p := Prefixes("4420")
	if len(p) != 4 || p[0] != "4420" || p[3] != "4" {
		t.Fatalf("got %v", p)
	}
	if len(Prefixes("123456789012345678901234")) != MaxPrefixLen {
		t.Fatal("prefix list not capped")
	}
}

func TestBillable(t *testing.T) {
	cases := []struct{ sec, min, inc, want int }{
		{0, 30, 6, 0}, {1, 0, 1, 1}, {1, 30, 6, 30}, {31, 30, 6, 36}, {61, 60, 60, 120}, {59, 0, 60, 60},
	}
	for _, c := range cases {
		if got := Billable(c.sec, c.min, c.inc); got != c.want {
			t.Errorf("Billable(%d,%d,%d)=%d want %d", c.sec, c.min, c.inc, got, c.want)
		}
	}
}

func TestCharge(t *testing.T) {
	r := Rate{RatePerMin: m("0.012"), Increment: 6, MinSeconds: 6}
	if got := Charge(r, 0); got != 0 {
		t.Errorf("unanswered call charged %s", got)
	}
	if got := Charge(r, 61); got.String() != "0.013200" { // 66 s at 0.012/min
		t.Errorf("61s = %s", got)
	}
	r.ConnectFee = m("0.01")
	if got := Charge(r, 60); got.String() != "0.022000" {
		t.Errorf("connect fee: %s", got)
	}
	odd := Rate{RatePerMin: m("0.000001"), Increment: 1}
	if got := Charge(odd, 1); got != 1 { // never rounds a paid second down to zero
		t.Errorf("tiny rate rounded to %d", got)
	}
}

func TestMaxSeconds(t *testing.T) {
	r := Rate{RatePerMin: m("0.06"), Increment: 6, MinSeconds: 30}
	if got := MaxSeconds(r, m("1"), 7200); got != 996 { // 1000 s, down to a 6 s step
		t.Errorf("got %d", got)
	}
	if got := MaxSeconds(r, m("0.02"), 7200); got != 0 { // 20 s < 30 s minimum
		t.Errorf("below minimum gave %d", got)
	}
	if got := MaxSeconds(r, m("1000"), 7200); got != 7200 {
		t.Errorf("cap not applied: %d", got)
	}
	free := Rate{}
	if got := MaxSeconds(free, m("0.01"), 300); got != 300 {
		t.Errorf("free rate: %d", got)
	}
	// whatever MaxSeconds allows must never cost more than the money available
	for _, bal := range []string{"0.05", "0.5", "3.33", "10"} {
		s := MaxSeconds(r, m(bal), 7200)
		if c := Charge(r, s); c > m(bal) {
			t.Errorf("balance %s: %d s costs %s", bal, s, c)
		}
	}
}

func TestMoneyParse(t *testing.T) {
	cases := map[string]string{"1": "1.000000", "-0.5": "-0.500000", "0.0000005": "0.000001", ".25": "0.250000", "2.9999999": "3.000000"}
	for in, want := range cases {
		v, err := money.Parse(in)
		if err != nil || v.String() != want {
			t.Errorf("Parse(%q)=%s,%v want %s", in, v, err, want)
		}
	}
	for _, bad := range []string{"", "1.2.3", "abc", "1e5"} {
		if _, err := money.Parse(bad); err == nil {
			t.Errorf("Parse(%q) should fail", bad)
		}
	}
}

func TestFreeSeconds(t *testing.T) {
	r := Rate{RatePerMin: 12000, ConnectFee: 5000, Increment: 6, FreeSeconds: 5}
	if c := Charge(r, 5); c != 0 {
		t.Fatalf("5s call within 5 free seconds charged %d", c)
	}
	if c := Charge(r, 6); c != 5000+1200 {
		t.Fatalf("6s call charged %d, want connect fee + 6s", c)
	}
}
