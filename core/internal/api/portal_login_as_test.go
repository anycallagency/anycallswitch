package api

import (
	"database/sql/driver"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Staff see the portal of a customer who has no sign-in; the customer's own session ends with the sign-in.
func TestPortalSessionsWhileSignInIsOff(t *testing.T) {
	for _, c := range []struct {
		agent string
		on    int64
		want  int
	}{
		{"Staff: root", 0, http.StatusOK}, {"Staff: root", 1, http.StatusOK},
		{"Mozilla/5.0", 1, http.StatusOK}, {"Mozilla/5.0", 0, http.StatusUnauthorized},
		{"staff: root", 0, http.StatusUnauthorized}, {"Browser Staff: root", 0, http.StatusUnauthorized},
	} {
		db := &ivrDB{rows: map[string][][]driver.Value{"FROM portal_sessions s JOIN": {{int64(6), int64(0), c.agent, c.on}}}}
		r := httptest.NewRequest("GET", "/api/portal/me", nil)
		r.AddCookie(&http.Cookie{Name: portalCookie, Value: "x"})
		w := httptest.NewRecorder()
		db.open(t).portalGuard(func(w http.ResponseWriter, r *http.Request) {
			if (portalStaff(r) != "") != strings.HasPrefix(c.agent, staffAgent) {
				t.Errorf("%q: staff=%q", c.agent, portalStaff(r))
			}
		})(w, r)
		if w.Code != c.want {
			t.Errorf("%q, sign-in %d: %d, want %d", c.agent, c.on, w.Code, c.want)
		}
	}
}

// A customer whose browser calls itself "Staff: …" gets an ordinary session.
func TestNobodyNamesThemselvesStaff(t *testing.T) {
	db := &ivrDB{}
	r := httptest.NewRequest("POST", "/api/portal/login", nil)
	r.Header.Set("User-Agent", "Staff: root")
	if err := db.open(t).portalStartSession(httptest.NewRecorder(), r, 6); err != nil {
		t.Fatal(err)
	}
	if q := db.ran("INSERT INTO portal_sessions"); !strings.Contains(q, "| Browser Staff: root |") {
		t.Error(q)
	}
}
