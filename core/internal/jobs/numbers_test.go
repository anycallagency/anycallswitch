package jobs

import (
	"testing"
	"time"

	"anycall-switch/internal/money"
)

func TestNextBill(t *testing.T) {
	d := func(s string) time.Time { x, _ := time.Parse("2006-01-02", s); return x }
	cases := []struct {
		from string
		day  int
		want string
	}{
		{"2027-01-15", 15, "2027-02-15"},
		{"2027-01-31", 31, "2027-02-28"}, // short month: last day
		{"2027-02-28", 31, "2027-03-31"}, // back to the billing day
		{"2028-01-31", 31, "2028-02-29"}, // leap year
		{"2027-12-10", 10, "2028-01-10"}, // new year
		{"2027-04-30", 0, "2027-05-30"},  // no day stored: use the date's day
	}
	for _, c := range cases {
		if got := NextBill(d(c.from), c.day).Format("2006-01-02"); got != c.want {
			t.Errorf("NextBill(%s, %d) = %s, want %s", c.from, c.day, got, c.want)
		}
	}
}

func TestApplyPrices(t *testing.T) {
	m := func(v string) *money.Micro { x, _ := money.Parse(v); return &x }
	list := NumberPrice{Setup: *m("5"), Monthly: *m("3"), Minute: *m("0.01")}
	rules := []PriceRule{
		{Scope: "all", Monthly: m("2.5")},
		{Scope: "provider", ProviderID: 7, Monthly: m("2"), Minute: m("0.008")},
		{Scope: "type", NumberType: "tollfree", Monthly: m("1.75")},
		{Scope: "type", NumberType: "tollfree", ProviderID: 7, Monthly: m("1.5")},
		{Scope: "number", DIDID: 42, Setup: m("0")},
	}
	cases := []struct {
		name          string
		did, prov     int64
		ntype         string
		setup, mon, x string
		over          bool
	}{
		{"one number wins its part, type+provider wins monthly", 42, 7, "tollfree", "0", "1.5", "0.008", true},
		{"type without provider beats provider", 1, 9, "tollfree", "5", "1.75", "0.01", true},
		{"provider beats all", 1, 7, "local", "5", "2", "0.008", true},
		{"all only", 1, 0, "local", "5", "2.5", "0.01", true},
	}
	for _, c := range cases {
		got := ApplyPrices(rules, list, c.did, c.prov, c.ntype)
		if got.Setup != *m(c.setup) || got.Monthly != *m(c.mon) || got.Minute != *m(c.x) || got.Overridden != c.over {
			t.Errorf("%s: got setup %s monthly %s minute %s over %v", c.name, got.Setup, got.Monthly, got.Minute, got.Overridden)
		}
	}
	if got := ApplyPrices(nil, list, 1, 0, "local"); got != list {
		t.Errorf("no rules: got %+v, want the list price", got)
	}
}
