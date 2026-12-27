package api

import (
	"net/http/httptest"
	"strings"
	"testing"

	"anycall-switch/internal/money"
)

func TestIdemKey(t *testing.T) {
	for in, good := range map[string]bool{"": true, "order-1": true, " trimmed ": true, "a b": false, "é": false, strings.Repeat("x", 200): true, strings.Repeat("x", 201): false} {
		r := httptest.NewRequest("POST", "/", nil)
		r.Header.Set(idemHeader, in)
		k, err := idemKey(r)
		if (err == nil) != good {
			t.Errorf("%q: %v", in, err)
		}
		if good && k != strings.TrimSpace(in) {
			t.Errorf("%q became %q", in, k)
		}
	}
}

func TestIdemPrint(t *testing.T) {
	a10, _ := money.Parse("10")
	a10b, _ := money.Parse("10.00")
	base := idemPrint("customer", int64(1), a10, "topup", "", false)
	if base != idemPrint("customer", int64(1), a10b, "topup", "", false) {
		t.Error("10 and 10.00 are the same refill")
	}
	for _, other := range []string{idemPrint("customer", int64(2), a10, "topup", "", false), idemPrint("carrier", int64(1), a10, "topup", "", false),
		idemPrint("customer", int64(1), a10, "topup", "x", false), idemPrint("customer", int64(1), a10+1, "topup", "", false)} {
		if other == base {
			t.Error("another request has the same fingerprint")
		}
	}
}
