package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Staff who may not see SIP passwords get none through a portal they opened as the customer.
func TestSIPHiddenInOpenedPortal(t *testing.T) {
	a := &API{}
	r := httptest.NewRequest("GET", "/api/portal/dialer/line/1", nil)
	r.SetPathValue("id", "1")
	hidden := r.WithContext(context.WithValue(r.Context(), hideSIPKey, true))
	reached := false
	next := sipEditor(func(http.ResponseWriter, *http.Request) { reached = true })
	w := httptest.NewRecorder()
	if next(w, hidden); w.Code != http.StatusForbidden || reached {
		t.Fatalf("SIP change: %d, reached %v", w.Code, reached)
	}
	w = httptest.NewRecorder()
	if a.dlLine(w, hidden, dscope{cust: 7, r: hidden}); w.Code != http.StatusForbidden {
		t.Fatalf("web dialer line: %d", w.Code)
	}
	if next(httptest.NewRecorder(), r); !reached {
		t.Fatal("the customer was refused too")
	}
}

func TestApproveNeedsCustomersEdit(t *testing.T) {
	a := &API{}
	r := httptest.NewRequest("POST", "/api/deletion-requests/1/approve", strings.NewReader(`{"note":""}`))
	r.Header.Set("Content-Type", "application/json")
	r = r.WithContext(context.WithValue(r.Context(), userKey, &adminUser{Perms: map[string]string{"system": "edit", "customers": "view"}}))
	r.SetPathValue("id", "1")
	w := httptest.NewRecorder()
	if a.deletionDecide(true)(w, r); w.Code != http.StatusForbidden {
		t.Fatalf("got %d", w.Code)
	}
}
