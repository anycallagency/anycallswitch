package api

import (
	"reflect"
	"testing"
)

func TestPortalOwners(t *testing.T) {
	cases := []struct {
		rest, method string
		want         []string
	}{
		{"sms/send", "POST", []string{"sms"}},
		{"numbers/available", "GET", []string{"buy-number"}},
		{"numbers/12/buy", "POST", []string{"buy-number"}},
		{"numbers", "GET", []string{"numbers", "buy-number"}},
		{"ivrs/3", "PUT", []string{"ivr"}},
		{"ivr-audio/3/play", "GET", []string{"ivr"}},
		{"voicemails/3/audio", "GET", []string{"voicemail"}},
		{"sip-accounts", "GET", nil},
		{"sip-accounts", "POST", []string{"sip-users"}},
		{"plan/change", "POST", []string{"change-plan"}},
		{"ai/info", "GET", nil},
		{"me", "GET", nil},
		{"balance", "GET", nil},
		{"wallet", "GET", nil},
	}
	for _, c := range cases {
		if got := portalOwners(c.rest, c.method); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %s = %v, want %v", c.method, c.rest, got, c.want)
		}
	}
}

func TestPortalOffList(t *testing.T) {
	set := map[string]string{"portal_off": "esim, bogus,dialer", "sms_enabled": "1", "esim_enabled": "1", "campaign_customers": "0"}
	got := portalOffList(set)
	want := []string{"ai-campaigns", "dialer", "esim"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for _, s := range portalSections {
		if !knownSection(s.Path) {
			t.Fatal(s.Path)
		}
	}
}
