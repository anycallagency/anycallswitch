package api

import (
	"testing"

	"anycall-switch/internal/money"
)

func TestDeviceName(t *testing.T) {
	cases := map[string]string{
		"": "Unknown device",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/131.0 Safari/537.36 Edg/131.0":          "Edge on Windows",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) Version/18.0 Mobile Safari/604.1": "Safari on iPhone",
		"Mozilla/5.0 (Linux; Android 15) Chrome/131.0 Mobile Safari/537.36":                       "Chrome on Android",
		"curl/8.5.0": "curl",
	}
	for ua, want := range cases {
		if got := deviceName(ua); got != want {
			t.Errorf("deviceName(%q) = %q, want %q", ua, got, want)
		}
	}
}

func TestWalletType(t *testing.T) {
	m := func(s string) money.Micro { v, _ := money.Parse(s); return v }
	cases := []struct {
		kind, amt, want string
	}{{"topup", "10", "credit"}, {"voucher", "5", "credit"}, {"adjust", "-2", "adjustment"}, {"sms", "-0.04", "debit"}, {"refund", "1", "credit"}, {"bonus", "3", "credit"}}
	for _, c := range cases {
		if got := walletType(c.kind, m(c.amt)); got != c.want {
			t.Errorf("walletType(%s, %s) = %s, want %s", c.kind, c.amt, got, c.want)
		}
	}
}

func TestPlanChangeMode(t *testing.T) {
	for in, want := range map[string]string{"": "request", "self": "self", "off": "off", "bogus": "request"} {
		if got := planChangeMode(map[string]string{"portal_plan_change": in}); got != want {
			t.Errorf("planChangeMode(%q) = %q, want %q", in, got, want)
		}
	}
}
