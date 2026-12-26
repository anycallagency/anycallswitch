package pjsip

import "testing"

func TestReservedName(t *testing.T) {
	for _, u := range []string{"carrier-1", "Carrier-12", "numprov-3", "web-alice", "acs-ipfwd", "anycall-ai", "transport-udp", "anonymous", " ANONYMOUS "} {
		if !ReservedName(u) {
			t.Errorf("ReservedName(%q) = false, want true", u)
		}
	}
	for _, u := range []string{"alice", "carrier1", "mycarrier-1", "webber", "office-12", "c-100"} {
		if ReservedName(u) {
			t.Errorf("ReservedName(%q) = true, want false", u)
		}
	}
}

func TestIdentifyMatch(t *testing.T) {
	for in, want := range map[string]string{
		"203.0.113.5":                       "203.0.113.5",
		"127.0.0.1":                         "",
		"203.0.113.5, 127.0.0.1,::1":        "203.0.113.5",
		"0.0.0.0/0,10.0.0.0/8":              "10.0.0.0/8",
		"0.0.0.0/1,sip.example.com":         "sip.example.com",
		"localhost,198.51.100.0/24,0.0.0.0": "198.51.100.0/24",
	} {
		if got := identifyMatch(in); got != want {
			t.Errorf("identifyMatch(%q) = %q, want %q", in, got, want)
		}
	}
}
