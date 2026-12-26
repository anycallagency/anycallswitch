package api

import (
	"context"
	"database/sql"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"anycall-switch/internal/messaging"
)

// Crypto as a manual top-up method (migration 151): the admin gives a wallet address, coin and network;
// customers send coins there and record the transaction id; the admin confirms it under Payments.

var (
	reCryptoAddr = regexp.MustCompile(`^[A-Za-z0-9:_-]{20,160}$`)
	reCoin       = regexp.MustCompile(`^[A-Z0-9.]{2,16}$`)
)

func (a *API) checkPaymentMethod(ctx context.Context, r *http.Request, id int64, v map[string]any) error {
	kind, _ := v["manual_kind"].(string)
	prov, _ := v["provider"].(string)
	coin, _ := v["coin"].(string)
	network, _ := v["network"].(string)
	addr, _ := v["address"].(string)
	if id > 0 {
		var k, p, c, n, ad string
		a.DB.QueryRowContext(ctx, `SELECT manual_kind, provider, coin, network, address FROM payment_methods WHERE id=?`, id).Scan(&k, &p, &c, &n, &ad)
		if _, set := v["manual_kind"]; !set {
			kind = k
		}
		if prov == "" {
			prov = p
		}
		if _, set := v["coin"]; !set {
			coin = c
		}
		if _, set := v["network"]; !set {
			network = n
		}
		if _, set := v["address"]; !set {
			addr = ad
		}
	}
	if kind != "crypto" {
		return nil
	}
	if prov != "manual" {
		return badInput("A crypto address is a manual method: you confirm each payment under Payments.")
	}
	coin = strings.ToUpper(strings.TrimSpace(coin))
	if !reCoin.MatchString(coin) {
		return badInput("Choose the coin, for example USDT or BTC.")
	}
	if strings.TrimSpace(network) == "" {
		return badInput("Choose the network the coin is sent on, for example TRC20 (Tron).")
	}
	if !reCryptoAddr.MatchString(strings.TrimSpace(addr)) {
		return badInput("Enter the wallet address: 20 to 160 letters and digits, no spaces.")
	}
	if _, set := v["coin"]; set {
		v["coin"] = coin
	}
	if _, set := v["address"]; set {
		v["address"] = strings.TrimSpace(addr)
	}
	return nil
}

// portalMethodQR draws the wallet address of an active crypto method as a QR code for the customer portal.
func (a *API) portalMethodQR(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var addr string
	err := a.DB.QueryRowContext(r.Context(), `SELECT address FROM payment_methods
		WHERE id=? AND status='active' AND provider='manual' AND manual_kind='crypto' AND address<>''`, id).Scan(&addr)
	if err == sql.ErrNoRows {
		fail(w, http.StatusNotFound, "No such address.")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	svg, err := messaging.QRSVG(addr)
	if err != nil {
		serverError(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Write(svg)
}
