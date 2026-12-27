package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"anycall-switch/internal/anycall"
	"anycall-switch/internal/currency"
	"anycall-switch/internal/store"
)

// Settings > General > Currency. The switch keeps all its money in one currency and never converts what is
// already there. Any Call's prices for numbers, texts and eSIM come in US dollars, so another currency needs
// the rate of one US dollar; those prices are recalculated with it.

var errCurrencyMoved = errors.New("the currency was changed at the same time")

type currencyView struct {
	Currency  string   `json:"currency"`
	Rate      float64  `json:"usd_rate"`
	Codes     []string `json:"codes"`
	Customers int64    `json:"customers"` // whose account has the switch's currency now
	Resellers int64    `json:"resellers"`
	Linked    bool     `json:"anycall_linked"`
}

func (a *API) currencyView(r *http.Request) currencyView {
	set, _ := store.Settings(r.Context(), a.DB)
	v := currencyView{Currency: currency.Code(), Rate: currency.Rate(), Codes: currency.Codes, Linked: set["anycall_api_key"] != ""}
	a.DB.QueryRowContext(r.Context(), `SELECT (SELECT COUNT(*) FROM customers WHERE currency=?), (SELECT COUNT(*) FROM resellers WHERE currency=?)`,
		v.Currency, v.Currency).Scan(&v.Customers, &v.Resellers)
	return v
}

func (a *API) currencyGet(w http.ResponseWriter, r *http.Request) { ok(w, a.currencyView(r)) }

func (a *API) currencyPut(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Currency string `json:"currency"`
		Rate     string `json:"usd_rate"`
		Confirm  bool   `json:"confirm"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	code := strings.ToUpper(strings.TrimSpace(in.Currency))
	if !currency.Known(code) {
		fail(w, http.StatusBadRequest, "Choose a currency from the list, for example EUR.")
		return
	}
	rate := 1.0
	if code != currency.Default {
		var err error
		if rate, err = currency.ParseRate(in.Rate); err != nil {
			fail(w, http.StatusBadRequest, "Enter how much 1 US dollar is in "+code+", for example 0.92. Any Call's prices are in US dollars.")
			return
		}
	}
	ctx := r.Context()
	old := a.currencyView(r)
	if code == old.Currency && rate == old.Rate {
		ok(w, old)
		return
	}
	if code != old.Currency && old.Customers+old.Resellers > 0 && !in.Confirm {
		fail(w, http.StatusConflict, fmt.Sprintf("%s and %s have accounts in %s. Their amounts are not converted: 10.00 %s becomes 10.00 %s. Confirm the change.",
			cliCount(old.Customers, "customer", "customers"), cliCount(old.Resellers, "reseller", "resellers"), old.Currency, old.Currency, code))
		return
	}
	rateS := strconv.FormatFloat(rate, 'f', -1, 64)
	free, err := anycall.Hold(func() error {
		currency.Changing.Lock()
		defer currency.Changing.Unlock()
		if currency.Code() != old.Currency || currency.Rate() != old.Rate {
			return errCurrencyMoved // two changes at once must not apply the rate twice
		}
		tx, err := a.DB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		for k, v := range map[string]string{"currency": code, "usd_rate": rateS} {
			if _, err := tx.ExecContext(ctx, `INSERT INTO settings (k, v) VALUES (?, ?) ON DUPLICATE KEY UPDATE v=VALUES(v)`, k, v); err != nil {
				return err
			}
		}
		if code != old.Currency {
			for _, t := range []string{"customers", "resellers", "surcharge_annexes"} {
				if _, err := tx.ExecContext(ctx, `UPDATE `+t+` SET currency=? WHERE currency=?`, code, old.Currency); err != nil {
					return err
				}
			}
		}
		if rate != old.Rate {
			if err := anycall.Reprice(ctx, tx, rate/old.Rate); err != nil {
				return err
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		currency.Load(map[string]string{"currency": code, "usd_rate": rateS})
		return nil
	})
	if err == errCurrencyMoved {
		fail(w, http.StatusConflict, "The currency was changed a moment ago. Open the page again.")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if !free {
		fail(w, http.StatusConflict, "Prices are being loaded from Any Call. Try again when that is done.")
		return
	}
	a.audit(r, currentUser(r), "setting", "currency", fmt.Sprintf("%s to %s, 1 USD = %s %s", old.Currency, code, rateS, code))
	if set, _ := store.Settings(ctx, a.DB); set["anycall_api_key"] != "" && rate != old.Rate {
		anycall.Start(a.DB, set) // exact prices, with the markups
	}
	ok(w, a.currencyView(r))
}
