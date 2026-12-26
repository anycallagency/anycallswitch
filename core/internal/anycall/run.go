package anycall

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"sync/atomic"
	"time"
)

var running atomic.Bool

// Running is true while a sync is under way.
func Running() bool { return running.Load() }

// Start checks the key and syncs SMS, then eSIM, in the background. It returns false when a sync is
// already running.
func Start(db *sql.DB, set map[string]string) bool {
	if !running.CompareAndSwap(false, true) {
		return false
	}
	go func() {
		defer running.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		SyncAll(ctx, db, set)
	}()
	return true
}

// SyncAll does the whole link: account check, SMS, numbers, eSIM. It is what Start runs. A service is switched on
// for customers when it becomes ready for the first time (connecting, or Any Call opening it later);
// after that the switch stays as the admin leaves it.
func SyncAll(ctx context.Context, db *sql.DB, set map[string]string) {
	prev := LoadState(ctx, db)
	c := New(set["anycall_api_url"], set["anycall_api_key"])
	acct, err := c.Account(ctx)
	if err != nil {
		msg := err.Error()
		if IsAuth(err) {
			msg = "Any Call refused the API key: " + msg + " Make a new key in your Any Call portal (API keys, with write access) and connect again."
		}
		UpdateState(ctx, db, func(s *State) { s.KeyError = msg; s.CheckedAt = now() })
		return
	}
	UpdateState(ctx, db, func(s *State) {
		s.Account, s.KeyError, s.CheckedAt = &acct, "", now()
		s.SMS.Status, s.ESIM.Status, s.Numbers.Status = "syncing", "syncing", "syncing"
		s.Numbers.Note = "Waiting for SMS to finish…"
		s.SMS.Note, s.ESIM.Note = "Loading SMS prices…", "Waiting for SMS to finish…"
		for _, p := range []struct {
			name string
			part *Part
		}{{"sms", &s.SMS}, {"numbers", &s.Numbers}, {"esim", &s.ESIM}} {
			if !Uses(set, p.name) {
				*p.part = Part{Status: "off", Note: offNote}
			}
		}
	})
	// a part the admin left out is not loaded, and its stock stays off sale (parts.go)
	if Uses(set, "sms") {
		sms, err := SyncSMS(ctx, db, c, Markup(set, "anycall_sms_markup"), prev.SMS.Status != "ready")
		if err != nil {
			log.Printf("anycall: sms sync: %v", err)
		}
		UpdateState(ctx, db, func(s *State) { s.SMS = sms; s.Numbers.Note = "Loading numbers on sale…" })
	} else {
		StopPart(ctx, db, "sms")
	}
	if Uses(set, "numbers") {
		nums, err := SyncNumbers(ctx, db, c, Markup(set, "anycall_numbers_markup"))
		if err != nil {
			log.Printf("anycall: numbers sync: %v", err)
		}
		UpdateState(ctx, db, func(s *State) { s.Numbers = nums; s.ESIM.Note = "Loading eSIM plans…" })
	} else {
		StopPart(ctx, db, "numbers")
	}
	if !Uses(set, "esim") {
		StopPart(ctx, db, "esim")
		return
	}
	esim, err := SyncESIM(ctx, db, c, Markup(set, "anycall_esim_markup"), prev.ESIM.Status != "ready", func(done, total int) {
		if done%10 == 0 || done == total {
			UpdateState(ctx, db, func(s *State) { s.ESIM.Note = fmt.Sprintf("Loading eSIM plans: %d of %d places read…", done, total) })
		}
	})
	if err != nil {
		log.Printf("anycall: esim sync: %v", err)
	}
	UpdateState(ctx, db, func(s *State) { s.ESIM = esim })
}

// Daily refreshes prices and packages once a day while a key is set. Called from the job runner.
func Daily(ctx context.Context, db *sql.DB, set map[string]string) {
	if set["anycall_api_key"] == "" || Running() {
		return
	}
	s := LoadState(ctx, db)
	last := s.CheckedAt
	if last != nil && time.Since(*last) < 24*time.Hour {
		return
	}
	Start(db, set)
}
