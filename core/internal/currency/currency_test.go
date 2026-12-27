package currency

import (
	"testing"

	"anycall-switch/internal/money"
)

func set(t *testing.T, code, rate string) {
	t.Helper()
	Load(map[string]string{"currency": code, "usd_rate": rate})
	t.Cleanup(func() { Load(nil) })
}

func TestLoad(t *testing.T) {
	for _, c := range []struct {
		code, rate, want string
		usd              money.Micro
	}{
		{"", "", "USD", 1_000_000},
		{"USD", "5", "USD", 1_000_000}, // a dollar is always a dollar
		{"EUR", "", "USD", 1_000_000},  // no rate: prices would be wrong
		{"XXX", "2", "USD", 1_000_000}, // not a currency
		{"INR", "NaN", "USD", 1_000_000},
		{"INR", "84.5", "INR", 84_500_000},
		{"eur", " 0.92 ", "EUR", 920_000},
	} {
		set(t, c.code, c.rate)
		if Code() != c.want || FromUSD(1_000_000) != c.usd {
			t.Errorf("%q at %q: %s, 1 USD = %d", c.code, c.rate, Code(), FromUSD(1_000_000))
		}
	}
}

func TestText(t *testing.T) {
	for _, c := range []struct {
		m    money.Micro
		code string
		want string
	}{{12_500_000, "USD", "$12.50"}, {12_509_900, "", "$12.50"}, {5_000_000, "EUR", "5.00 EUR"}} {
		if got := Text(c.m, c.code); got != c.want {
			t.Errorf("Text(%d, %q) = %q, want %q", c.m, c.code, got, c.want)
		}
	}
}

func TestProviderAmounts(t *testing.T) {
	const m = 100_500_000 // 100.50
	for code, want := range map[string]int64{"USD": 10050, "EUR": 10050, "JPY": 101, "KRW": 101, "KWD": 100500, "UGX": 10100} {
		if got := StripeUnits(m, code); got != want {
			t.Errorf("Stripe %s: %d, want %d", code, got, want)
		}
	}
	if StripeUnits(10_304_000, "USD") != 1030 || StripeUnits(10_305_000, "USD") != 1031 || PayPalAmount(10_304_000, "USD") != "10.30" {
		t.Error("cents are not rounded as before")
	}
	for code, want := range map[string]string{"USD": "100.50", "JPY": "101"} {
		if got := PayPalAmount(m, code); got != want {
			t.Errorf("PayPal %s: %s, want %s", code, got, want)
		}
	}
}

func TestLimit(t *testing.T) {
	for _, c := range []struct {
		code, rate string
		want       money.Micro
	}{{"", "", 1000}, {"EUR", "0.92", 1000}, {"VND", "26000", 26_000_000}, {"LBP", "1000000", 1_000_000_000}} {
		set(t, c.code, c.rate)
		if got := Limit(1000); got != c.want*1_000_000 {
			t.Errorf("%s: %d", c.code, got)
		}
	}
	if got := Limit(100_000_000); got != 9_999_999_999*1_000_000 {
		t.Errorf("more than a column holds: %d", got)
	}
}

func TestTextTakesOldSpelling(t *testing.T) {
	if got := Text(5_000_000, "usd"); got != "$5.00" {
		t.Error(got)
	}
	if got := Exact(5_000_000, " eur"); got != "5.000000 EUR" && got != "5 EUR" {
		t.Error(got)
	}
}
