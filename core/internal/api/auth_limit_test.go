package api

import (
	"testing"
	"time"
)

func TestAccountLimit(t *testing.T) {
	l := &limiter{hits: map[string][]time.Time{}}
	for i := 0; i < maxAcctFailures-1; i++ {
		l.acctFail("Root")
	}
	if l.acctBlocked("root") {
		t.Fatal("paused too early")
	}
	l.acctFail(" root ")
	if !l.acctBlocked("ROOT") {
		t.Fatal("not paused after the limit (names are matched without case and spaces)")
	}
	if l.acctBlocked("alice") || l.acctBlocked("") {
		t.Fatal("another account was paused")
	}
	l.acctClear("root")
	if l.acctBlocked("root") {
		t.Fatal("not cleared after a good sign-in")
	}
}
