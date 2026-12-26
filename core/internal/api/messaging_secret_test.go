package api

import "testing"

func TestAddressMoves(t *testing.T) {
	cases := []struct {
		old, next, secret string
		want              bool
	}{
		{"https://anycallagency.org/api/x", "https://evil.example/x", "Bearer ack_1", true},
		{"https://anycallagency.org/api/x", " https://anycallagency.org/api/x ", "Bearer ack_1", false},
		{"https://a.example", "https://b.example", "", false},
	}
	for _, c := range cases {
		if got := addressMoves(c.old, c.next, c.secret); got != c.want {
			t.Errorf("addressMoves(%q, %q, secret %v) = %v, want %v", c.old, c.next, c.secret != "", got, c.want)
		}
	}
}
