package api

import (
	"net/http/httptest"
	"testing"
)

func TestSIPPublicHost(t *testing.T) {
	old := publicIP
	defer func() { publicIP = old }()
	r := httptest.NewRequest("GET", "http://panel.example.com:8080/api/mobile/server.php", nil)
	publicIP = func() string { return "203.0.113.7" }
	cases := []struct {
		set  map[string]string
		want string
	}{
		{map[string]string{"sip_public_host": " sip.example.com:5060 "}, "sip.example.com"},
		{map[string]string{"portal_url": "https://panel.example.com"}, "203.0.113.7"},
		{map[string]string{}, "203.0.113.7"},
	}
	for _, c := range cases {
		if got := sipPublicHost(r, c.set); got != c.want {
			t.Errorf("%v: got %q want %q", c.set, got, c.want)
		}
	}
	publicIP = func() string { return "" }
	if got := sipPublicHost(r, map[string]string{"portal_url": "https://panel.example.com/"}); got != "panel.example.com" {
		t.Errorf("portal fallback: %q", got)
	}
	if got := sipPublicHost(r, map[string]string{}); got != "panel.example.com" {
		t.Errorf("host fallback: %q", got)
	}
	if got := cleanHostOnly("[2001:db8::1]:5060"); got != "2001:db8::1" {
		t.Errorf("v6: %q", got)
	}
}
