package jobs

import (
	"strings"
	"testing"
	"time"
)

func TestVoicemailText(t *testing.T) {
	m := voicemailMail{name: "Example Ltd", number: "12025550100", caller: "+12025550123", seconds: 65, at: time.Date(2026, 12, 27, 9, 5, 0, 0, time.UTC)}
	set := map[string]string{"company_name": "Example Telecom", "portal_url": "https://portal.example.com"}
	subject, body := voicemailText(m, set)
	if subject != "New voicemail from 12025550123" {
		t.Errorf("subject %q", subject)
	}
	for _, want := range []string{"From: 12025550123\n", "To: 12025550100\n", "2026-12-27 09:05 UTC", "Length: 1:05", "https://portal.example.com"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in:\n%s", want, body)
		}
	}
	m.caller, set["portal_off"] = "", "sms, voicemail"
	if subject, body = voicemailText(m, set); subject != "New voicemail from a hidden number" || strings.Contains(body, "portal") {
		t.Errorf("%q\n%s", subject, body)
	}
}
