package anycall

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"anycall-switch/internal/money"
)

func fakeAnyCall(t *testing.T) (*httptest.Server, *Client) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "Bearer ack_good" {
			w.WriteHeader(401)
			w.Write([]byte(`{"ok":false,"error":{"code":"UNAUTHENTICATED","message":"This API key is not valid any more."}}`))
			return
		}
		switch r.URL.Path + "?" + r.URL.RawQuery {
		case "/account?":
			w.Write([]byte(`{"ok":true,"data":{"customer_id":7,"display_name":"Test Co","email":"t@example.com","plan_name":"Gold","currency":"USD","balance":"12.5000","available":"12.5000"}}`))
		case "/sms/prices?":
			w.Write([]byte(`{"ok":true,"data":{"rows":[{"country":"US","name":"United States","dial":"1","price":"0.0400"},{"country":"CA","name":"Canada","dial":"1","price":"0.0500"},{"country":"GB","name":"United Kingdom","dial":"44","price":"0.0700"}],"currency":"USD"}}`))
		case "/esim/countries?":
			w.Write([]byte(`{"ok":true,"data":{"available":true,"countries":[{"code":"US","from":"4.50","plans":2}],"regions":[{"name":"Europe","from":"9.00"}],"global":null}}`))
		case "/esim/plans?country=US":
			w.Write([]byte(`{"ok":true,"data":{"available":true,"plans":[{"id":11,"name":"USA 1 GB","coverage":"country","countries":["us"],"region":null,"data_mb":1024,"days":7,"price":4.5,"no_refund":false,"needs_start_date":false},{"id":12,"name":"USA dated","coverage":"country","countries":["us"],"data_mb":2048,"days":7,"price":"6.00","needs_start_date":true}]}}`))
		case "/esim/plans?region=Europe":
			w.Write([]byte(`{"ok":true,"data":{"available":true,"plans":[{"id":"21","name":"Europe 5 GB","coverage":"region","countries":["fr","de"],"region":"Europe","data_mb":5120,"days":30,"price":"9.00","no_refund":true,"needs_start_date":false}]}}`))
		case "/sms/blocked?":
			w.WriteHeader(403)
			w.Write([]byte(`{"ok":false,"error":{"code":"SMS_NOT_AVAILABLE","message":"Texting is not switched on for your account."}}`))
		default:
			w.WriteHeader(404)
			w.Write([]byte(`{"ok":false,"error":{"code":"NOT_FOUND","message":"No such route."}}`))
		}
	}))
	c := New(srv.URL, "ack_good")
	c.HTTP = srv.Client()
	c.Gap = 0
	return srv, c
}

func TestAccountAndBadKey(t *testing.T) {
	srv, c := fakeAnyCall(t)
	defer srv.Close()
	a, err := c.Account(context.Background())
	if err != nil || a.Name != "Test Co" || a.Balance != "12.5000" || a.Plan != "Gold" {
		t.Fatalf("account = %+v, %v", a, err)
	}
	bad := New(srv.URL, "ack_bad")
	bad.HTTP, bad.Gap = srv.Client(), 0
	if _, err := bad.Account(context.Background()); !IsAuth(err) {
		t.Fatalf("bad key: want auth error, got %v", err)
	}
	if _, err := New(srv.URL, "").Account(context.Background()); !IsAuth(err) {
		t.Fatalf("no key: want auth error, got %v", err)
	}
}

func TestRefusalIsUnavailable(t *testing.T) {
	srv, c := fakeAnyCall(t)
	defer srv.Close()
	err := c.Call(context.Background(), "GET", "/sms/blocked", nil, nil)
	note, closed := unavailable(err)
	if !closed || note == "" {
		t.Fatalf("want 'not opened' note, got %q %v (%v)", note, closed, err)
	}
}

func TestPlansDecode(t *testing.T) {
	srv, c := fakeAnyCall(t)
	defer srv.Close()
	var us, eu struct {
		Plans []esimPlan `json:"plans"`
	}
	if err := c.Call(context.Background(), "GET", "/esim/plans?country=US", nil, &us); err != nil {
		t.Fatal(err)
	}
	if err := c.Call(context.Background(), "GET", "/esim/plans?region=Europe", nil, &eu); err != nil {
		t.Fatal(err)
	}
	if len(us.Plans) != 2 || us.Plans[0].ID.String() != "11" || us.Plans[0].Price != "4.5" || !us.Plans[1].NeedsStartDate {
		t.Fatalf("us plans = %+v", us.Plans)
	}
	if eu.Plans[0].ID.String() != "21" || !eu.Plans[0].NoRefund || *eu.Plans[0].Region != "Europe" {
		t.Fatalf("eu plans = %+v", eu.Plans)
	}
	if m, ok := us.Plans[0].Price.micro(); !ok || m != 4_500_000 {
		t.Fatalf("price micro = %d %v", m, ok)
	}
}

func TestMarkup(t *testing.T) {
	cases := []struct {
		cost money.Micro
		pct  float64
		step money.Micro
		want money.Micro
	}{
		{40_000, 30, 100, 52_000},         // SMS 0.04 + 30 % = 0.052
		{33_333, 30, 100, 43_400},         // 0.043333 rounds UP to 0.0434
		{4_500_000, 30, 10000, 5_850_000}, // eSIM 4.50 + 30 % = 5.85
		{4_510_000, 25, 10000, 5_640_000}, // 5.6375 rounds up to 5.64
		{1_000_000, -5, 10000, 1_000_000}, // a negative markup counts as 0
	}
	for _, c := range cases {
		if got := withMarkup(c.cost, c.pct, c.step); got != c.want {
			t.Errorf("withMarkup(%d, %v, %d) = %d, want %d", c.cost, c.pct, c.step, got, c.want)
		}
	}
	if Markup(map[string]string{"x": "abc"}, "x") != 30 || Markup(map[string]string{"x": "12.5"}, "x") != 12.5 {
		t.Error("Markup parse")
	}
}

func TestAmountForms(t *testing.T) {
	var v struct{ A, B, C Amount }
	json.Unmarshal([]byte(`{"A":"0.0400","B":4.5,"C":null}`), &v)
	if v.A != "0.0400" || v.B != "4.5" || v.C != "" {
		t.Fatalf("%+v", v)
	}
}

func TestCountryNames(t *testing.T) {
	srv, c := fakeAnyCall(t)
	defer srv.Close()
	n := countryNames(context.Background(), c)
	if n["US"] != "United States" || n["GB"] != "United Kingdom" {
		t.Fatalf("names = %v", n)
	}
}
