package api

import "testing"

func TestUAParts(t *testing.T) {
	cases := []struct{ ua, b, o, d string }{
		{"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/131.0 Safari/537.36", "Chrome", "Linux", "desktop"},
		{"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 Version/18.0 Mobile/15E148 Safari/604.1", "Safari", "iOS", "mobile"},
		{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) Edg/131.0 Chrome/131.0 Safari/537.36", "Edge", "Windows", "desktop"},
		{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) Firefox/133.0", "Firefox", "Windows", "desktop"},
		{"Mozilla/5.0 (Macintosh; Intel Mac OS X 14_5) AppleWebKit/605.1.15 Version/17.5 Safari/605.1.15", "Safari", "macOS", "desktop"},
	}
	for _, c := range cases {
		b, o, d := uaParts(c.ua)
		if b != c.b || o != c.o || d != c.d {
			t.Errorf("uaParts(%q) = %q %q %q, want %q %q %q", c.ua, b, o, d, c.b, c.o, c.d)
		}
	}
}

func TestActorOf(t *testing.T) {
	for kind, want := range map[string]string{"staff": "admin", "customer": "customer", "reseller": "reseller", "app": "app", "": "admin"} {
		if got := actorOf(kind); got != want {
			t.Errorf("actorOf(%q) = %q, want %q", kind, got, want)
		}
		if secActors[actorOf(kind)].table == "" {
			t.Errorf("no session table for %q", kind)
		}
	}
}

func TestCSVSafe(t *testing.T) {
	for in, want := range map[string]string{"=1+1": "'=1+1", "+1900": "'+1900", "-x": "'-x", "@a": "'@a", "1900": "1900", "": ""} {
		if got := csvSafe(in); got != want {
			t.Errorf("csvSafe(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSecActorList(t *testing.T) {
	got := secActorList("customer, app,bogus,,admin")
	if len(got) != 3 || got[0] != "customer" || got[1] != "app" || got[2] != "admin" {
		t.Errorf("secActorList kept %v", got)
	}
	if len(secActorList("")) != 0 || len(secActorList("x;DROP")) != 0 {
		t.Error("unknown account types must be dropped")
	}
	if placeholders(3) != "?,?,?" || placeholders(1) != "?" {
		t.Errorf("placeholders: %q %q", placeholders(3), placeholders(1))
	}
	if k := secAccountKinds("customer"); len(k) != 2 || k[1] != "app" {
		t.Errorf("a customer record covers portal and app sessions, got %v", k)
	}
	if k := secAccountKinds("reseller"); len(k) != 1 || k[0] != "reseller" {
		t.Errorf("reseller kinds %v", k)
	}
}
