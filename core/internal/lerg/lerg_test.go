package lerg

import (
	"testing"

	"anycall-switch/internal/money"
)

func m(s string) money.Micro { v, _ := money.Parse(s); return v }

func TestDestAndOrigin(t *testing.T) {
	for _, c := range []struct {
		num, npa, nxx string
		dest, orig    bool
	}{
		{"12125550123", "212", "555", true, true},
		{"+1 (212) 555-0123", "212", "555", true, true},
		{"2125550123", "212", "555", false, true},
		{"11125550123", "", "", false, false},
		{"12121550123", "", "", false, false},
		{"442071234567", "", "", false, false},
		{"anonymous", "", "", false, false},
	} {
		npa, nxx, ok := DestNANP(c.num)
		if ok != c.dest || (ok && (npa != c.npa || nxx != c.nxx)) {
			t.Errorf("DestNANP(%q) = %s %s %v", c.num, npa, nxx, ok)
		}
		npa, nxx, ok = OriginNANP(c.num)
		if ok != c.orig || (ok && (npa != c.npa || nxx != c.nxx)) {
			t.Errorf("OriginNANP(%q) = %s %s %v", c.num, npa, nxx, ok)
		}
	}
}

func TestPick(t *testing.T) {
	base := m("0.02")
	for _, c := range []struct {
		jur, inter, intra, indet, want string
	}{
		{Intra, "0.015", "0.009", "0.025", "0.009"},
		{Intra, "0.015", "0", "0", "0.015"},
		{Intra, "0", "0", "0", "0.02"},
		{Inter, "0.015", "0.009", "0.025", "0.015"},
		{Inter, "0", "0.009", "0", "0.02"},
		{Indet, "0.015", "0.009", "0.025", "0.025"},
		{Indet, "0.015", "0.019", "0", "0.019"},
		{Indet, "0", "0", "0", "0.02"},
	} {
		if got := Pick(c.jur, m(c.inter), m(c.intra), m(c.indet), base); got != m(c.want) {
			t.Errorf("Pick(%s, %s/%s/%s) = %s, want %s", c.jur, c.inter, c.intra, c.indet, got, c.want)
		}
	}
}

func TestValidate(t *testing.T) {
	o := Options{Map: map[string]int{"prefix": 0, "description": 1, "rate": 2}, Increment: 60}
	if row, rj := Validate(KindRates, o, []string{"44", "UK", "0.05"}); rj != nil || row["prefix"] != "44" {
		t.Fatalf("good row rejected: %v %v", row, rj)
	}
	for in, code := range map[[3]string]string{
		{"4a", "x", "0.1"}: "BAD_PREFIX",
		{"44", "x", "abc"}: "BAD_RATE",
		{"44", "x", "-1"}:  "NEGATIVE_RATE",
		{"44", "x", ""}:    "MISSING_RATE",
	} {
		if _, rj := Validate(KindRates, o, in[:]); rj == nil || rj.Code != code {
			t.Errorf("%v: got %v, want %s", in, rj, code)
		}
	}
	lo := Options{Map: map[string]int{"npa": 0, "nxx": 1, "state": 2, "country": 3}}
	for in, code := range map[[4]string]string{
		{"201", "200", "XX", "US"}: "SENTINEL_STATE",
		{"201", "200", "NJ", ""}:   "MISSING_COUNTRY",
		{"101", "200", "NJ", "US"}: "BAD_NPA",
		{"201", "100", "NJ", "US"}: "BAD_NXX",
	} {
		if _, rj := Validate(KindLERG, lo, in[:]); rj == nil || rj.Code != code {
			t.Errorf("lerg %v: got %v, want %s", in, rj, code)
		}
	}
}

func TestCallerIDDigits(t *testing.T) {
	for in, want := range map[string]string{
		"+1 (747) 555-0123": "17475550123",
		"7475550123":        "17475550123",
		"0044 20 7946 0000": "442079460000",
		"18005551234":       "18005551234",
		"":                  "",
		"1800":              "1800",
	} {
		if got := CallerIDDigits(in); got != want {
			t.Errorf("CallerIDDigits(%q) = %q, want %q", in, got, want)
		}
	}
}
