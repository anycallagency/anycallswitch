package api

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestMFIn(t *testing.T) {
	qv := url.Values{"status": {"active, suspended,active"}, "provider_id": {"0,3"}, "bad": {"x,zzz"}}
	s, a, err := mfIn(qv, "status", "d.status", mfEnum(numberStatuses...), "")
	if err != nil || s != "(d.status IN (?,?))" || len(a) != 2 {
		t.Fatalf("status: %q %v %v", s, a, err)
	}
	s, a, err = mfIn(qv, "provider_id", "d.provider_id", mfID, "0")
	if err != nil || s != "(d.provider_id IN (?) OR d.provider_id IS NULL)" || len(a) != 1 {
		t.Fatalf("provider: %q %v %v", s, a, err)
	}
	if _, _, err = mfIn(qv, "bad", "x", mfEnum("x"), ""); err == nil || !strings.Contains(err.Error(), "zzz") {
		t.Fatalf("want refusal, got %v", err)
	}
	if s, a, err = mfIn(url.Values{"status": {"active", "blocked,active"}}, "status", "d.status", mfEnum(numberStatuses...), ""); err != nil || len(a) != 2 {
		t.Fatalf("repeated ?status=: %q %v %v", s, a, err)
	}
	if _, _, err = mfIn(url.Values{"status": {"gone"}}, "status", "d.status", mfEnum(numberStatuses...), ""); err == nil || !strings.Contains(err.Error(), "Use one or more of: available") {
		t.Fatalf("refusal names the choices: %v", err)
	}
	if s, _, err = mfIn(url.Values{}, "status", "d.status", nil, ""); s != "" || err != nil {
		t.Fatalf("empty: %q %v", s, err)
	}
	many := strings.Repeat("1,", 201)
	if _, err = mfSplit(url.Values{"id": {many + "x"}}, "id"); err != nil {
		t.Fatalf("duplicates count once: %v", err)
	}
	var ids []string
	for i := 1; i <= 201; i++ {
		ids = append(ids, strconv.Itoa(i))
	}
	if _, err = mfSplit(url.Values{"id": {strings.Join(ids, ",")}}, "id"); err == nil {
		t.Fatal("201 values must be refused")
	}
	m := newMF(url.Values{"chip": {"texting,callerid"}}).oneOf("chip", map[string]string{"texting": "a=1", "callerid": "b=1"}, true)
	if m.err != nil || m.sql != " AND ((a=1) OR (b=1))" {
		t.Fatalf("chips: %q %v", m.sql, m.err)
	}
}
