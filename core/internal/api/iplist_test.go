package api

import "testing"

func TestCleanIPList(t *testing.T) {
	ok := map[string]string{
		"":                            "",
		"203.0.113.10, 198.51.100.20": "203.0.113.10,198.51.100.20",
		"10.0.0.0/8 10.0.0.0/8":       "10.0.0.0/8",
		"192.168.1.5/32":              "192.168.1.5",
		"192.168.1.7/24":              "192.168.1.0/24",
		"2001:db8::1":                 "2001:db8::1",
	}
	for in, want := range ok {
		got, err := cleanIPList(in)
		if err != nil || got != want {
			t.Errorf("cleanIPList(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"sip.example.com", "0.0.0.0/0", "1.2.3", "1.2.3.4;x", "::/0"} {
		if _, err := cleanIPList(bad); err == nil {
			t.Errorf("cleanIPList(%q) accepted", bad)
		}
	}
}
