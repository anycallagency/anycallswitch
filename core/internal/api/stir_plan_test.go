package api

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"database/sql/driver"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"anycall-switch/internal/stir"
)

// stirDo sends one request to a handler, as a user who may do everything.
func stirDo(h http.HandlerFunc, method, id, query, body string) (int, map[string]any) {
	r := as(method, "/x?"+query, &adminUser{Username: "boss"})
	r.Body = http.NoBody
	if body != "" {
		b := httptest.NewRequest(method, "/x", strings.NewReader(body))
		r.Body, r.ContentLength = b.Body, b.ContentLength
	}
	r.SetPathValue("id", id)
	w := httptest.NewRecorder()
	h(w, r)
	out := map[string]any{}
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func planResource(a *API) *resource {
	for _, res := range a.resources() {
		if res.Path == "rate-plans" {
			return res
		}
	}
	return nil
}

func TestPlanStirMinAgainstMax(t *testing.T) {
	for _, c := range []struct {
		create            bool
		low, high, body   string
		want              int
		refusedBeforeSave bool
	}{
		{false, "C", "B", `{"stir_min":"A"}`, http.StatusConflict, true},
		{false, "C", "C", `{"stir_min":"B"}`, http.StatusConflict, true},
		{false, "A", "none", `{"stir_max":"B"}`, http.StatusConflict, true},
		{false, "B", "none", `{"stir_max":"C"}`, http.StatusConflict, true},
		{false, "C", "none", `{"stir_min":"A","stir_max":"B"}`, http.StatusConflict, true},
		{true, "", "", `{"name":"x","stir_min":"A","stir_max":"C"}`, http.StatusConflict, true},
		{false, "C", "B", `{"stir_min":"B"}`, http.StatusOK, false},
		{false, "C", "A", `{"stir_min":"A"}`, http.StatusOK, false},
		{false, "A", "none", `{"stir_max":"B","stir_min":"C"}`, http.StatusOK, false},
		{false, "A", "B", `{"stir_mode":"off"}`, http.StatusOK, false}, // another rule: not looked at
		{true, "", "", `{"name":"x","stir_min":"A"}`, http.StatusCreated, false},
		{true, "", "", `{"name":"x","stir_max":"C"}`, http.StatusCreated, false},
		{false, "C", "none", `{"stir_min":"D"}`, http.StatusBadRequest, true},
		{false, "C", "none", `{"stir_verify_action":"drop"}`, http.StatusBadRequest, true},
	} {
		f := &ivrDB{}
		a := f.open(t)
		res := planResource(a)
		row := make([]driver.Value, len(res.columns()))
		for i := range row {
			row[i] = "0"
		}
		f.rows = map[string][][]driver.Value{"SELECT t.`id`": {row}, "SELECT stir_min, stir_max": {{c.low, c.high}}}
		h, method := a.update(res), "PATCH"
		if c.create {
			h, method = a.create(res), "POST"
		}
		code, out := stirDo(h, method, "3", "", c.body)
		if code != c.want {
			t.Errorf("%s on min %s max %s: %d %v", c.body, c.low, c.high, code, out)
		}
		if saved := f.ran("UPDATE rate_plans SET")+f.ran("INSERT INTO rate_plans") != ""; saved == c.refusedBeforeSave {
			t.Errorf("%s: saved=%v", c.body, saved)
		}
	}
}

func TestPlanStirFieldsAreSaved(t *testing.T) {
	f := &ivrDB{}
	res := planResource(f.open(t))
	in := map[string]json.RawMessage{"stir_require_ab": []byte("true"), "stir_verify": []byte("1"), "stir_verify_action": []byte(`"sip503"`)}
	vals, err := res.values(in, false)
	if err != nil || vals["stir_require_ab"] != int64(1) || vals["stir_verify"] != int64(1) || vals["stir_verify_action"] != "sip503" {
		t.Errorf("%v %v", vals, err)
	}
	// whatever copies a plan copies every STIR/SHAKEN rule the plan has
	for _, fl := range res.Fields {
		if strings.HasPrefix(fl.Name, "stir_") && !contains(strings.Split(planStirCols, ", "), fl.Name) {
			t.Errorf("%s is not copied", fl.Name)
		}
	}
}

func TestResellerPlanTakesTheStirRules(t *testing.T) {
	f := &ivrDB{rows: map[string][][]driver.Value{"SELECT buy_plan_id FROM resellers": {{int64(8)}}, "SELECT slug FROM resellers": {{"acme"}}}}
	code, out := stirDo(f.open(t).rpPlanCreate, "POST", "", "", `{"name":"Gold","markup_percent":"10"}`)
	q := f.ran("INSERT INTO rate_plans")
	if code != http.StatusOK || !strings.Contains(q, planStirCols+" FROM rate_plans") || !strings.HasSuffix(q, "| acme · Gold | 8") {
		t.Errorf("%d %v %s", code, out, q)
	}
}

// dayOfCalls: plan, result, refused, calls
var dayOfCalls = [][]driver.Value{{int64(3), "pass", int64(0), int64(4)}, {int64(3), "fail", int64(0), int64(2)}, {int64(3), "fail", int64(1), int64(1)},
	{int64(3), "none", int64(0), int64(2)}, {int64(4), "unchecked", int64(0), int64(5)}, {int64(0), "pass", int64(0), int64(1)}}

func TestPlanStirStatus(t *testing.T) {
	f := &ivrDB{rows: map[string][][]driver.Value{
		"SELECT 1 FROM rate_plans": {{int64(1)}}, "FROM stir_cas": {{int64(2)}}, "max_statement_time": dayOfCalls,
		"COUNT(*) FROM stir_tns WHERE attest": {{int64(4)}}, "FROM stir_trunks": {{int64(0)}}}}
	a := f.open(t)
	code, out := stirDo(a.planStir, "GET", "3", "", "")
	sg, _ := out["signing"].(map[string]any)
	vf, _ := out["verification"].(map[string]any)
	if code != http.StatusOK || out["tn_count"] != 4.0 || sg["available"] != false || sg["trunks_signing"] != 0.0 ||
		vf["trusted_cas"] != 2.0 || vf["checked_24h"] != 9.0 || vf["failed_24h"] != 3.0 || vf["refused_24h"] != 1.0 {
		t.Errorf("%d %v", code, out)
	}
	if b, _ := sg["blockers"].([]any); len(b) != 4 { // off, no key, no certificate, no trunk
		t.Errorf("blockers %v", b)
	}
	if q := f.ran("COUNT(*) FROM stir_tns WHERE attest"); !strings.Contains(q, "SELECT tech_prefix FROM rate_plans") || !strings.HasSuffix(q, "| 3 | 3") {
		t.Error("customers who dial the plan's prefix are not counted:", q)
	}
	// the calls of a day are counted once for all pages
	stirDo(a.planStir, "GET", "4", "", "")
	a.stirInbound(t.Context())
	if n := strings.Count(strings.Join(f.log, "\n"), "max_statement_time"); n != 1 {
		t.Errorf("counted %d times", n)
	}
	// too many to count: the page works without the numbers
	a = f.open(t)
	f.rows["max_statement_time"] = [][]driver.Value{{"x", "pass", int64(0), int64(1)}}
	code, out = stirDo(a.planStir, "GET", "3", "", "")
	vf, _ = out["verification"].(map[string]any)
	if n, there := vf["checked_24h"]; code != http.StatusOK || !there || n != nil || vf["trusted_cas"] != 2.0 {
		t.Errorf("%d %v", code, out)
	}
	if code, _ := stirDo((&ivrDB{}).open(t).planStir, "GET", "3", "", ""); code != http.StatusNotFound {
		t.Errorf("a plan that is not there: %d", code)
	}
}

func TestStirBlockers(t *testing.T) {
	now := time.Now()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	leaf, ca, _ := stir.TestCert(key, "SHAKEN 1234", 30, now)
	spki := stir.SPKIOf(&key.PublicKey)
	for _, c := range []struct {
		name, on, pem, spki, x5u string
		end                      time.Time
		trunks                   int64
		want                     []string
	}{
		{"all right", "1", leaf, spki, "https://x/c.pem", now.AddDate(0, 0, 30), 1, nil},
		{"off", "0", leaf, spki, "https://x/c.pem", now.AddDate(0, 0, 30), 1, []string{"switched off"}},
		{"another key", "1", leaf, "other", "https://x/c.pem", now.AddDate(0, 0, 30), 1, []string{"does not match"}},
		{"expired, no address, no trunk", "1", leaf, spki, "", now.AddDate(0, 0, -1), 0, []string{"expired", "address", "No active trunk"}},
		{"a CA certificate", "1", ca, spki, "https://x/c.pem", now.AddDate(0, 0, 30), 1, []string{"cannot sign"}},
	} {
		f := &ivrDB{rows: map[string][][]driver.Value{
			"FROM settings":         {{"stir_enabled", c.on}},
			"FROM stir_keys k":      {{int64(1), "k", "ES256", "", spki, "generated", "live", "", now, nil, int64(1), "", nil}},
			"FROM stir_certs WHERE": {{int64(1), "c", "signing", c.pem, "", "", "", now, c.end, "fp", c.spki, c.x5u, "active", now, int64(0)}},
			"FROM stir_trunks":      {{c.trunks}}}}
		got, trunks, err := f.open(t).stirBlockers(t.Context())
		if err != nil || trunks != int(c.trunks) || len(got) != len(c.want) {
			t.Errorf("%s: %v %d %v", c.name, got, trunks, err)
			continue
		}
		for i, w := range c.want {
			if !strings.Contains(got[i], w) {
				t.Errorf("%s: %q, want %q", c.name, got[i], w)
			}
		}
	}
}

func TestStirCAAdd(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf, ca, _ := stir.TestCert(key, "SHAKEN 1234", 30, time.Now())
	_, ca2, _ := stir.TestCert(key, "x", 30, time.Now())
	_, old, _ := stir.TestCert(key, "x", 30, time.Now().AddDate(0, 0, -90))
	priv, _ := stir.GenerateKey()
	cert, _ := stir.ParseCerts([]byte(ca))
	for _, c := range []struct {
		name, pem string
		known     bool // the first authority is on the list
		want      int
		say       string
		added     int
	}{
		{"one", ca, false, http.StatusOK, "", 1},
		{"two", ca + ca2, false, http.StatusOK, "", 2},
		{"the same twice", ca + ca, false, http.StatusOK, "", 1},
		{"on the list", ca, true, http.StatusConflict, "already on the list", 0},
		{"a signer", leaf, false, http.StatusBadRequest, "not a CA certificate", 0},
		{"a signer after a good one", ca + leaf, false, http.StatusBadRequest, "SHAKEN 1234 is not a CA certificate", 0},
		{"expired", old, false, http.StatusBadRequest, "expired on", 0},
		{"a private key", string(priv), false, http.StatusBadRequest, "private key", 0},
		{"a private key after a good one", ca + string(priv), false, http.StatusBadRequest, "private key", 0},
		{"nothing", "hello", false, http.StatusBadRequest, "No certificate found", 0},
	} {
		f := &ivrDB{rows: map[string][][]driver.Value{}}
		if c.known {
			f.rows["SELECT 1 FROM stir_cas"] = [][]driver.Value{{int64(1)}}
		}
		body, _ := json.Marshal(map[string]string{"name": "My authority", "pem": c.pem})
		code, out := stirDo(f.open(t).stirCAAdd, "POST", "", "", string(body))
		msg, _ := out["error"].(string)
		if code != c.want || !strings.Contains(msg, c.say) {
			t.Errorf("%s: %d %q", c.name, code, msg)
		}
		n := 0
		for _, q := range f.log {
			if strings.Contains(q, "INSERT INTO stir_cas") {
				n++
			}
		}
		if n != c.added || (n > 0) != (f.ran("COMMIT") != "") || (n > 0) != (f.ran("stir_ca_add") != "") {
			t.Errorf("%s: %d written", c.name, n)
		}
		if c.name == "one" {
			if q := f.ran("INSERT INTO stir_cas"); !strings.Contains(q, "| My authority | CN=") || !strings.Contains(q, "| "+cert[0].Fingerprint+" |") || !strings.HasSuffix(q, "| boss") {
				t.Error(q)
			}
		}
		if strings.Contains(strings.Join(f.log, " "), "PRIVATE KEY") {
			t.Errorf("%s: a private key was written", c.name)
		}
	}
}

func TestStirCADelete(t *testing.T) {
	f := &ivrDB{rows: map[string][][]driver.Value{"SELECT name, fingerprint FROM stir_cas": {{"Old CA", strings.Repeat("ab", 32)}}}}
	if code, _ := stirDo(f.open(t).stirCADelete, "DELETE", "5", "", ""); code != http.StatusOK || !strings.HasSuffix(f.ran("DELETE FROM stir_cas"), "| 5") || f.ran("stir_ca_delete") == "" {
		t.Errorf("%d %v", code, f.log)
	}
	f = &ivrDB{}
	if code, _ := stirDo(f.open(t).stirCADelete, "DELETE", "5", "", ""); code != http.StatusNotFound || f.ran("DELETE FROM") != "" {
		t.Errorf("%d %v", code, f.log)
	}
}

func TestStirVerificationsFilters(t *testing.T) {
	at := time.Now()
	row := []driver.Value{int64(1), at, "inbound", "12025550100", "12025550101", "A", "", "fail", "Signed recently (iat)", "",
		"u1", int64(1), int64(4), "Acme", nil, ""}
	f := &ivrDB{rows: map[string][][]driver.Value{"FROM stir_verifications": {row}}}
	code, out := stirDo(f.open(t).stirVerifications, "GET", "", "", "")
	rows, _ := out["rows"].([]any)
	if code != http.StatusOK || len(rows) != 1 {
		t.Fatalf("%d %v", code, out)
	}
	m := rows[0].(map[string]any)
	if m["customer"] != "Acme" || m["carrier"] != "" || m["refused"] != true || m["by"] != "" || m["result"] != "fail" || m["uniqueid"] != "u1" {
		t.Errorf("%v", m)
	}
	// asked as before incoming calls were checked: the old answer
	if q := f.ran("FROM stir_verifications"); !strings.HasSuffix(q, " | 100 | 0") || !strings.Contains(q, "WHERE v.source='tool' ORDER BY") {
		t.Error(q)
	}
	f = &ivrDB{}
	stirDo(f.open(t).stirVerifications, "GET", "", "source=inbound,tool&result=fail", "")
	if q := f.ran("FROM stir_verifications"); strings.Contains(q, "v.source=") || strings.Contains(q, "v.source IN") || !strings.HasSuffix(q, " | fail | 100 | 0") {
		t.Error(q)
	}
	f = &ivrDB{}
	if code, _ := stirDo(f.open(t).stirVerifications, "GET", "", "source=inbound&result=fail,unchecked&limit=20", ""); code != http.StatusOK ||
		!strings.HasSuffix(f.ran("v.source IN (?) AND v.result IN (?,?)"), "| inbound | fail | unchecked | 20 | 0") {
		t.Errorf("%d %v", code, f.log)
	}
	for _, q := range []string{"source=web", "result=maybe"} {
		if code, _ := stirDo((&ivrDB{}).open(t).stirVerifications, "GET", "", q, ""); code != http.StatusBadRequest {
			t.Errorf("%s: %d", q, code)
		}
	}
}

// Staff limited to their own customers get only the calls of those, and roles that must not see buying prices
// do not get the trunk.
func TestStirCallListsOfLimitedStaff(t *testing.T) {
	at := time.Now()
	call := []driver.Value{int64(1), at, "inbound", "12025550100", "12025550101", "A", "", "pass", "", "", "u1", int64(0), int64(4), "Acme", int64(7), "Far"}
	sign := []driver.Value{int64(1), at, "u1", "12025550100", "12025550101", "A", int64(1), "", "Far", "Acme"}
	for _, c := range []struct {
		name, from, scope string
		row               []driver.Value
		h                 func(*API) http.HandlerFunc
	}{
		{"checks", "FROM stir_verifications", "v.customer_id IN (SELECT id FROM", call, func(a *API) http.HandlerFunc { return a.stirVerifications }},
		{"sign log", "FROM stir_sign_log", "l.customer_id IN (SELECT id FROM", sign, func(a *API) http.HandlerFunc { return a.stirSignLog }},
	} {
		for _, limited := range []bool{false, true} {
			f := &ivrDB{rows: map[string][][]driver.Value{c.from: {c.row}}}
			w := httptest.NewRecorder()
			c.h(f.open(t))(w, as("GET", "/x?source=inbound", &adminUser{ID: 9, Username: "ann", OwnOnly: limited, HidePrices: limited}))
			if q := f.ran(c.from); strings.Contains(q, c.scope) != limited || strings.Contains(q, "| 9 | 9 |") != limited {
				t.Errorf("%s, limited %v: %s", c.name, limited, q)
			}
			if b := w.Body.String(); !strings.Contains(b, "Acme") || strings.Contains(b, "Far") == limited || strings.Contains(b, "carrier_id") && limited {
				t.Errorf("%s, limited %v: %s", c.name, limited, b)
			}
		}
	}
}

// A check by hand believes the same authorities as the check of incoming calls.
func TestStirVerifyByHand(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	leaf, ca, _ := stir.TestCert(key, "SHAKEN 1234", 30, time.Now())
	_, other, _ := stir.TestCert(key, "x", 30, time.Now())
	_, ident, _, err := stir.Sign(key, "https://cert.example.com/a.pem", "A", "12025550100", "12025550101", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, paste, trusted, own, want, detail string }{
		{"trusted", leaf, ca, "", "pass", ""},
		{"the switch's own test authority", leaf, other, ca, "pass", ""},
		{"nobody is trusted", leaf, "", "", "unchecked", "no trusted authorities are set"},
		{"pasting the authority does not make it a trusted one", leaf + ca, "", "", "unchecked", "no trusted authorities are set"},
		{"another authority", leaf + ca, other, "", "fail", "chains to a trusted CA"},
		{"no certificate", "", ca, "", "unchecked", "no certificate"},
	} {
		f := &ivrDB{rows: map[string][][]driver.Value{}}
		if c.trusted != "" {
			f.rows["FROM stir_cas"] = [][]driver.Value{{c.trusted}}
		}
		if c.own != "" {
			f.rows["WHERE role='ca'"] = [][]driver.Value{{c.own}}
		}
		body, _ := json.Marshal(map[string]string{"identity": ident, "cert_pem": c.paste})
		code, out := stirDo(f.open(t).stirVerify, "POST", "", "", string(body))
		if code != http.StatusOK || out["result"] != c.want || out["valid"] != (c.want == "pass") || (out["note"] != "") != (c.want == "unchecked") {
			t.Errorf("%s: %d %v", c.name, code, out)
		}
		if q := f.ran("INSERT INTO stir_verifications"); !strings.Contains(q, "| "+c.want+" | ") || !strings.Contains(q, c.detail) {
			t.Errorf("%s: %s", c.name, q)
		}
	}
}

func TestStirInboundOverview(t *testing.T) {
	f := &ivrDB{rows: map[string][][]driver.Value{"FROM rate_plans": {{int64(2), int64(1)}}, "FROM stir_cas": {{int64(3)}},
		"max_statement_time": dayOfCalls, "source='tool'": {{int64(6)}}}}
	got, err := f.open(t).stirInbound(t.Context())
	want := map[string]any{"enabled": true, "plans_on": 2, "plans_refusing": 1, "trusted_cas": 3, "pass_24h": 5, "fail_24h": 3,
		"none_24h": 2, "unchecked_24h": 5, "refused_24h": 1, "tool_24h": 6}
	if err != nil || len(got) != len(want) {
		t.Fatalf("%v %v", got, err)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
}

func TestBlockedReportKnowsTheStirReasons(t *testing.T) {
	for _, by := range []string{"stir_attestation", "stir_verification"} {
		if !strings.Contains(blockedBySQL, "'"+by+"'") {
			t.Errorf("%s is not in the report", by)
		}
		if code, out := stirDo((&ivrDB{rows: map[string][][]driver.Value{"COUNT(DISTINCT": {{int64(0), int64(0)}}}}).open(t).cdrBlocked, "GET", "", "blocked_by="+by, ""); code != http.StatusOK {
			t.Errorf("filter %s: %d %v", by, code, out)
		}
	}
}
