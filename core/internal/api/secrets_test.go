package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// as is a request made by a user with these permissions.
func as(method, path string, u *adminUser) *http.Request {
	r := httptest.NewRequest(method, path, nil)
	return r.WithContext(context.WithValue(r.Context(), userKey, u))
}

func TestSecretsHiddenFromViewers(t *testing.T) {
	a := &API{}
	viewer := &adminUser{Username: "support", Perms: map[string]string{"sip": "view", "carriers": "view", "messaging": "view", "billing": "view"}}
	editor := &adminUser{Username: "boss", Perms: map[string]string{"sip": "edit", "carriers": "edit", "messaging": "edit", "billing": "edit"}}
	want := map[string][]string{"sip-accounts": {"secret"}, "carriers": {"secret"}, "vouchers": {"code"},
		"sms-providers":  {"url", "headers", "body_template", "webhook_token"},
		"esim-providers": {"order_url", "status_url", "headers", "body_template"}, "esim-stock": {"lpa"}}
	for _, res := range append(a.resources(), a.messagingResources()...) {
		cols := want[res.Path]
		if cols == nil {
			continue
		}
		delete(want, res.Path)
		row := func() map[string]any {
			m := map[string]any{"id": int64(1)}
			for _, c := range cols {
				m[c] = "S3cret-value"
			}
			return m
		}
		seen := row()
		res.hideSecrets(as("GET", "/", viewer), seen)
		if b, _ := json.Marshal(seen); strings.Contains(string(b), "S3cret") {
			t.Errorf("%s: a viewer reads %s", res.Path, b)
		}
		for _, c := range cols {
			if seen["has_"+c] != true || seen["secret_hidden"] != true {
				t.Errorf("%s.%s: no marker in %v", res.Path, c, seen)
			}
			for _, s := range res.searchCols(as("GET", "/", viewer)) {
				if s == c {
					t.Errorf("%s: a viewer can search %s", res.Path, c)
				}
			}
		}
		full := row()
		res.hideSecrets(as("GET", "/", editor), full)
		if full[cols[0]] != "S3cret-value" || full["secret_hidden"] != nil {
			t.Errorf("%s: an editor gets %v", res.Path, full)
		}
	}
	if len(want) > 0 {
		t.Errorf("no such resource: %v", want)
	}
}

func TestHiddenValue(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "secret": "", "ack_123": "", "https://user:pw@api.example.com/send?key=1": "https://api.example.com",
		"http://10.0.0.1:8080/x": "http://10.0.0.1:8080", "LPA:1$smdp.example.com$ABC": "",
	} {
		if got := hiddenValue(in); got != want {
			t.Errorf("hiddenValue(%q) = %q, want %q", in, got, want)
		}
	}
}

// A row read with hidden secrets and sent back whole must not wipe them.
func TestHiddenRowKeepsSecrets(t *testing.T) {
	res := &resource{Fields: []field{{Name: "url", Kind: kStr, Required: true, EditOnly: true}, {Name: "note", Kind: kStr}}}
	var in map[string]json.RawMessage
	json.Unmarshal([]byte(`{"url":"","note":"x","secret_hidden":true}`), &in)
	vals, err := res.values(in, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, has := vals["url"]; has || vals["note"] != "x" {
		t.Errorf("got %v", vals)
	}
}

func TestStaffEditor(t *testing.T) {
	a := &API{}
	h := a.staffEditor("settings", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	for name, c := range map[string]struct {
		u    *adminUser
		code int
	}{
		"admin":          {&adminUser{Perms: map[string]string{"settings": "edit"}}, http.StatusNoContent},
		"viewer":         {&adminUser{Perms: map[string]string{"settings": "view"}}, http.StatusForbidden},
		"no permission":  {&adminUser{Perms: map[string]string{}}, http.StatusForbidden},
		"read-only key":  {&adminUser{APIKey: true, Perms: map[string]string{"settings": "view"}}, http.StatusForbidden},
		"key that edits": {&adminUser{APIKey: true, Perms: map[string]string{"settings": "edit"}}, http.StatusForbidden},
	} {
		w := httptest.NewRecorder()
		h(w, as("GET", "/api/backups", c.u))
		if w.Code != c.code {
			t.Errorf("%s: %d, want %d", name, w.Code, c.code)
		}
	}
}
