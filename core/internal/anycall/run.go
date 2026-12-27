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

// Reprice turns every price loaded from Any Call into another currency at once: ratio is the new exchange rate
// divided by the old one. Prices the admin typed, and what customers already pay for their numbers, stay.
func Reprice(ctx context.Context, tx *sql.Tx, ratio float64) error {
	for _, q := range []string{
		`UPDATE sms_prices SET price=CEIL(price*?*10000)/10000, cost=cost*? WHERE source=?`,
		`UPDATE esim_packages SET price=CEIL(price*?*100)/100, cost=cost*? WHERE source=?`,
	} {
		if _, err := tx.ExecContext(ctx, q, ratio, ratio, Source); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE dids SET setup_price=CEIL(setup_price*?*100)/100, monthly_price=CEIL(monthly_price*?*100)/100,
		minute_price=CEIL(minute_price*?*10000)/10000 WHERE anycall_id IS NOT NULL AND customer_id IS NULL`, ratio, ratio, ratio); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE dids SET setup_cost=setup_cost*?, monthly_cost=monthly_cost*?, minute_cost=minute_cost*? WHERE anycall_id IS NOT NULL`,
		ratio, ratio, ratio)
	return err
}

// Restock runs before Any Call numbers go back to stock (where names them, id is its value). A customer keeps the
// price of the day they bought; after a change of the currency that figure can be far below what the number costs,
// so it is raised to cost plus the markup before anyone else can buy it. On a switch whose currency was never
// changed, nothing changes.
func Restock(ctx context.Context, tx *sql.Tx, where string, id int64) error {
	var changed int // only a change of the currency writes this row
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM settings WHERE k='usd_rate'`).Scan(&changed); err != nil || changed == 0 {
		return err
	}
	set := map[string]string{}
	var pct string
	if err := tx.QueryRowContext(ctx, `SELECT v FROM settings WHERE k='anycall_numbers_markup'`).Scan(&pct); err == nil {
		set["anycall_numbers_markup"] = pct
	} else if err != sql.ErrNoRows {
		return err
	}
	f := 1 + max(Markup(set, "anycall_numbers_markup"), 0)/100
	_, err := tx.ExecContext(ctx, `UPDATE dids SET setup_price=GREATEST(setup_price, CEIL(setup_cost*?*100)/100),
		monthly_price=GREATEST(monthly_price, CEIL(monthly_cost*?*100)/100),
		minute_price=GREATEST(minute_price, CEIL(minute_cost*?*10000)/10000) WHERE `+where+`=? AND anycall_id IS NOT NULL`, f, f, f, id)
	return err
}

// Hold runs fn while no sync can start. It returns false when one is already running.
func Hold(fn func() error) (bool, error) {
	if !running.CompareAndSwap(false, true) {
		return false, nil
	}
	defer running.Store(false)
	return true, fn()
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
