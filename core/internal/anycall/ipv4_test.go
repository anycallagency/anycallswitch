package anycall

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A server reachable over both IPv4 and IPv6 must be reached over IPv4; one with only IPv6 still works.
func TestReachesAnyCallOverIPv4(t *testing.T) {
	var from string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		from, _, _ = net.SplitHostPort(r.RemoteAddr)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true,"data":{}}`))
	})
	l4, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(l4.Addr().String())
	l6, err := net.Listen("tcp6", "[::1]:"+port)
	if err != nil {
		l4.Close()
		t.Skip("no IPv6 on this machine: ", err)
	}
	s4 := &httptest.Server{Listener: l4, Config: &http.Server{Handler: h}}
	s4.Start()
	s6 := &httptest.Server{Listener: l6, Config: &http.Server{Handler: h}}
	s6.Start()
	defer s6.Close()
	call := func() error {
		c := New("http://localhost:"+port, "ack_x")
		c.Gap = 0
		return c.Call(context.Background(), http.MethodGet, "/me", nil, nil)
	}
	if err := call(); err != nil || from != "127.0.0.1" {
		t.Fatalf("both families: err %v, came from %q, want 127.0.0.1", err, from)
	}
	s4.Close()
	viaIPv4.CloseIdleConnections()
	if err := call(); err != nil || from != "::1" {
		t.Fatalf("IPv6 only: err %v, came from %q, want ::1", err, from)
	}
}

func TestSeenIP(t *testing.T) {
	for in, want := range map[string]string{"203.0.113.7": "203.0.113.7", " 2001:DB8::1 ": "2001:db8::1", "": "", "x": ""} {
		if setSeenIP(in); SeenIP() != want {
			t.Errorf("seen %q = %q, want %q", in, SeenIP(), want)
		}
	}
}

func TestMergeIPs(t *testing.T) {
	for _, c := range []struct {
		name, cur, prev string
		sent            []string
		list, kept      string
	}{
		{"first time", "", "", []string{"192.0.2.1"}, "192.0.2.1", "192.0.2.1"},
		{"no change", "192.0.2.1", "192.0.2.1", []string{"192.0.2.1"}, "192.0.2.1", "192.0.2.1"},
		{"typed ones stay", "203.0.113.5, 198.51.100.0/24", "", []string{"192.0.2.1"}, "192.0.2.1,203.0.113.5,198.51.100.0/24", "192.0.2.1"},
		{"Any Call moves", "192.0.2.1,203.0.113.5", "192.0.2.1", []string{"192.0.2.9"}, "192.0.2.9,203.0.113.5", "192.0.2.9"},
		{"typed the same one", "192.0.2.1", "", []string{"192.0.2.1"}, "192.0.2.1", "192.0.2.1"},
		{"rubbish is dropped", "", "", []string{"x", "192.0.2.1; DROP", " 192.0.2.2 "}, "192.0.2.2", "192.0.2.2"},
		{"none", "192.0.2.1,203.0.113.5", "192.0.2.1", nil, "203.0.113.5", ""},
	} {
		if l, s := mergeIPs(c.cur, c.prev, c.sent); l != c.list || s != c.kept {
			t.Errorf("%s: got %q / %q, want %q / %q", c.name, l, s, c.list, c.kept)
		}
	}
	var many []string
	for i := 0; i < 40; i++ {
		many = append(many, net.IPv4(192, 0, 2, byte(i)).String())
	}
	if l, _ := mergeIPs("203.0.113.5", "", many); len(l) > 255 {
		t.Errorf("list of %d characters does not fit its column", len(l))
	}
}

func TestAddressMismatch(t *testing.T) {
	steps := []struct {
		seen, pub string
		warn      bool
	}{{"192.0.2.1", "192.0.2.1", false}, {"2001:db8::1", "192.0.2.1", false}, {"192.0.2.1", "192.0.2.1", false},
		{"192.0.2.7", "192.0.2.1", false}, {"192.0.2.7", "192.0.2.1", true}, {"192.0.2.7", "192.0.2.1", false}, {"", "192.0.2.1", false}}
	for i, s := range steps {
		if got := addressMismatch(s.seen, s.pub); got != s.warn {
			t.Errorf("step %d: warn = %v, want %v", i, got, s.warn)
		}
	}
}
