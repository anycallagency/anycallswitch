package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/anycall"
	"anycall-switch/internal/clock"
	"anycall-switch/internal/currency"
	"anycall-switch/internal/dialer"
	"anycall-switch/internal/jobs"
	"anycall-switch/internal/money"
	"anycall-switch/internal/rating"
	"anycall-switch/internal/store"
)

// numbersRoutes: inbound numbers (DIDs and toll-free). Staff keep the stock and prices;
// customers buy a number in the portal and send its calls to a SIP account or an outside number.
func (a *API) numbersRoutes(mux *http.ServeMux) {
	a.mount(mux, a.numbersResource())
	a.mount(mux, a.numberProvidersResource())
	a.mount(mux, a.numberPricesResource())
	a.mount(mux, a.numberProviderRatesResource())
	g := a.guard
	a.ivrRoutes(mux)
	mux.HandleFunc("POST /api/number-providers/whitelist", g("numbers", a.numberProvidersWhitelist))
	// the inventory list's own batch and import paths (same as numbers/batch and numbers/import)
	inv := a.numbersResource()
	mux.HandleFunc("POST /api/numbers/inventory/batch", g("numbers", a.batch(inv)))
	mux.HandleFunc("POST /api/numbers/inventory/import", g("numbers", a.importCSV(inv)))
	mux.HandleFunc("GET /api/number-orders", g("numbers", a.numberOrders))
	mux.HandleFunc("POST /api/numbers/{id}/release", g("numbers", a.numberRelease))
	mux.HandleFunc("POST /api/numbers/{id}/action", g("numbers", a.numberAction))
	mux.HandleFunc("GET /api/numbers/overview", g("numbers", a.numbersOverview))
	mux.HandleFunc("GET /api/numbers/inventory", g("numbers", a.numbersInventory))
	mux.HandleFunc("GET /api/number-providers/summary", g("numbers", a.numberProvidersSummary))
	mux.HandleFunc("GET /api/number-providers/usage", g("numbers", a.numberProvidersUsage))
	mux.HandleFunc("GET /api/number-providers/payments", g("numbers", a.numberProviderPayments))
	mux.HandleFunc("POST /api/number-providers/payments", g("numbers", a.numberProviderPay))
	mux.HandleFunc("POST /api/number-providers/{id}/stock", g("numbers", a.numberProviderStock))
	mux.HandleFunc("GET /api/number-prices/all", g("numbers", a.numberPricesAll))
	mux.HandleFunc("GET /api/number-prices/list", g("numbers", a.numberListPrices))
	mux.HandleFunc("GET /api/number-prices/preview", g("numbers", a.numberPricePreview))
	mux.HandleFunc("GET /api/kyc", g("numbers", a.kycList))
	mux.HandleFunc("POST /api/kyc/{id}/decide", g("numbers", a.kycDecide))
	mux.HandleFunc("POST /api/kyc/{id}/nudge", g("numbers", a.kycNudge))
	mux.HandleFunc("GET /api/kyc/documents/{id}", g("numbers", a.kycDownload))

	p := a.portalGuard
	mux.HandleFunc("GET /api/portal/numbers", p(a.portalNumbers))
	mux.HandleFunc("GET /api/portal/numbers/available", p(a.portalNumbersAvailable))
	mux.HandleFunc("POST /api/portal/numbers/{id}/buy", p(a.portalNumberBuy))
	mux.HandleFunc("PATCH /api/portal/numbers/{id}", p(a.portalNumberSet))
	mux.HandleFunc("POST /api/portal/numbers/{id}/release", p(a.portalNumberRelease))
	mux.HandleFunc("GET /api/portal/number-orders", p(a.portalNumberOrders))
	mux.HandleFunc("GET /api/portal/kyc", p(a.portalKYC))
	mux.HandleFunc("POST /api/portal/kyc", p(a.portalKYCSubmit))
	mux.HandleFunc("POST /api/portal/kyc/documents", p(a.portalKYCUpload))
	mux.HandleFunc("GET /api/portal/kyc/documents/{id}", p(a.portalKYCDownload))
	mux.HandleFunc("DELETE /api/portal/kyc/documents/{id}", p(a.portalKYCDelete))
}

// cleanNumber keeps the digits of a phone number in international form.
func cleanNumber(s string) string { return rating.Normalize(s) }

// checkDestination makes sure a number's destination belongs to its customer.
func (a *API) checkDestination(ctx context.Context, custID int64, dest string, sipID any, forward string, ivrID any) error {
	switch dest {
	case "sip":
		id, _ := sipID.(int64)
		var n int
		a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sip_accounts WHERE id=? AND customer_id=?`, id, custID).Scan(&n)
		if n == 0 {
			return badInput("Choose a SIP account of the same customer.")
		}
	case "forward":
		if f := cleanNumber(forward); len(f) < 5 || len(f) > 20 {
			return badInput("Forward to must be a full phone number with country code, like 14155550100.")
		}
	case "ivr":
		id, _ := ivrID.(int64)
		return checkNumberIVR(ctx, a.DB, custID, id)
	}
	return nil
}

func (a *API) numbersResource() *resource {
	return &resource{Path: "numbers", Table: "dids", Screen: "numbers", HasCreated: true, CustCol: "customer_id", Import: true, Batch: true,
		Search: []string{"number", "country"}, Order: "number",
		Fields: []field{
			{Name: "number", Kind: kStr, Required: true, Max: 32},
			{Name: "country", Kind: kStr, Max: 60, Filter: true},
			{Name: "number_type", Kind: kEnum, Enum: numberTypes, Filter: true},
			{Name: "area_code", Kind: kStr, Max: 10},
			{Name: "kyc_required", Kind: kBool, Filter: true},
			{Name: "listed", Kind: kBool, Filter: true},
			{Name: "carrier_id", Kind: kInt, Filter: true},
			{Name: "provider_id", Kind: kInt, Filter: true},
			{Name: "customer_id", Kind: kInt, Filter: true},
			{Name: "status", Kind: kEnum, Enum: []string{"available", "reserved", "active", "suspended", "blocked"}, Filter: true},
			{Name: "setup_price", Kind: kMoney},
			{Name: "monthly_price", Kind: kMoney},
			{Name: "minute_price", Kind: kMoney},
			{Name: "setup_cost", Kind: kMoney},
			{Name: "monthly_cost", Kind: kMoney},
			{Name: "minute_cost", Kind: kMoney},
			{Name: "connect_price", Kind: kMoney},
			{Name: "dest_type", Kind: kEnum, Enum: []string{"none", "sip", "forward", "ip", "ivr"}},
			{Name: "sip_account_id", Kind: kInt},
			{Name: "ivr_id", Kind: kInt},
			{Name: "forward_to", Kind: kStr, Max: 32},
			{Name: "forward_ip", Kind: kStr, Max: 80},
			{Name: "failover_to", Kind: kStr, Max: 32},
			{Name: "sms_enabled", Kind: kBool, Filter: true},
			{Name: "sip_allowed", Kind: kBool},
			{Name: "outbound_allowed", Kind: kBool},
			{Name: "callerid_allowed", Kind: kBool, Filter: true},
			{Name: "outbound_blocked", Kind: kBool},
			{Name: "dedicated_ip", Kind: kStr, Max: 64},
			{Name: "dedicated_port", Kind: kInt},
			{Name: "next_bill_on", Kind: kDate},
		},
		Check: func(ctx context.Context, r *http.Request, id int64, v map[string]any) error {
			if s, ok := v["number"].(string); ok {
				n := cleanNumber(s)
				if len(n) < 5 || len(n) > 20 {
					return badInput("Number must be 5 to 20 digits with the country code, like 14155550100.")
				}
				v["number"] = n
			}
			if s, ok := v["forward_to"].(string); ok && s != "" {
				v["forward_to"] = cleanNumber(s)
			}
			if s, ok := v["failover_to"].(string); ok && s != "" {
				v["failover_to"] = cleanNumber(s)
			}
			if s, ok := v["forward_ip"].(string); ok && s != "" {
				if !validSIPHost(s) {
					return badInput("Forward IP must be an IP address, optionally with a port, like 203.0.113.10 or 203.0.113.10:5080.")
				}
			}
			if s, ok := v["dedicated_ip"].(string); ok && s != "" && net.ParseIP(strings.TrimSpace(s)) == nil {
				return badInput("Dedicated IP must be an IP address, like 203.0.113.10.")
			}
			if p, ok := v["dedicated_port"].(int64); ok && (p < 1 || p > 65535) {
				return badInput("Dedicated port must be 1 to 65535.")
			}
			if d, ok := v["dest_type"].(string); ok && d == "ip" {
				ip, _ := v["forward_ip"].(string)
				if ip == "" && id > 0 {
					a.DB.QueryRowContext(ctx, `SELECT forward_ip FROM dids WHERE id=?`, id).Scan(&ip)
				}
				if ip == "" {
					return badInput("Give the IP address the calls go to.")
				}
			}
			// the destination must belong to the customer the number ends up with
			var cur struct {
				cust, sip, ivr sql.NullInt64
				dest, fwd      string
			}
			cur.dest = "none"
			if id > 0 {
				a.DB.QueryRowContext(ctx, `SELECT customer_id, dest_type, sip_account_id, forward_to, ivr_id FROM dids WHERE id=?`, id).
					Scan(&cur.cust, &cur.dest, &cur.sip, &cur.fwd, &cur.ivr)
			}
			cust := cur.cust.Int64
			if c, ok := v["customer_id"]; ok {
				cust, _ = c.(int64)
			}
			dest := cur.dest
			if d, ok := v["dest_type"].(string); ok {
				dest = d
			}
			var sip any = cur.sip.Int64
			if s, ok := v["sip_account_id"]; ok {
				sip = s
			}
			fwd := cur.fwd
			if f, ok := v["forward_to"].(string); ok {
				fwd = f
			}
			var menu any = cur.ivr.Int64
			if m, ok := v["ivr_id"]; ok {
				menu = m
			}
			if dest != "ivr" && (cur.ivr.Valid || v["ivr_id"] != nil) {
				v["ivr_id"] = nil
			}
			if cust == 0 {
				return nil // a free number keeps no destination; numberSaved clears it
			}
			if dest == "ivr" && cur.dest == dest && cust == cur.cust.Int64 && menu == any(cur.ivr.Int64) {
				return nil // a new price must not fail because the IVR was switched off meanwhile
			}
			return a.checkDestination(ctx, cust, dest, sip, fwd, menu)
		},
		OnSaved: func(ctx context.Context, id int64, old map[string]any) error {
			if err := a.numberSaved(ctx, id, old); err != nil {
				return err
			}
			return a.numberIVRSaved(ctx, id, old)
		},
	}
}

// validSIPHost accepts an IPv4/IPv6 address with an optional :port (IPv6 in brackets when a port is given).
func validSIPHost(s string) bool {
	s = strings.TrimSpace(s)
	host, port := s, ""
	if net.ParseIP(s) == nil {
		var err error
		if host, port, err = net.SplitHostPort(s); err != nil {
			return false
		}
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() {
		return false // a number sent to this server itself would loop
	}
	if port == "" {
		return true
	}
	n, err := strconv.Atoi(port)
	return err == nil && n > 0 && n < 65536
}

// publicSIPHost: what a customer may forward a number to (no private or local networks).
func publicSIPHost(s string) bool {
	if !validSIPHost(s) {
		return false
	}
	host := strings.TrimSpace(s)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return !net.ParseIP(host).IsPrivate()
}

// numberSaved keeps a number consistent after staff change it: a number without a customer is
// free stock; a number given to a customer is active and billed from today unless a date is set.
func (a *API) numberSaved(ctx context.Context, id int64, old map[string]any) error {
	var dt string
	if a.DB.QueryRowContext(ctx, `SELECT dest_type FROM dids WHERE id=?`, id).Scan(&dt) == nil && dt == "ip" {
		if err := jobs.EnsureIPForwardEndpoint(ctx, a.DB); err != nil {
			return err
		}
	}
	var number, status string
	var cust sql.NullInt64
	var next sql.NullTime
	var kyc bool
	if err := a.DB.QueryRowContext(ctx, `SELECT number, customer_id, status, next_bill_on, kyc_required FROM dids WHERE id=?`, id).Scan(&number, &cust, &status, &next, &kyc); err != nil {
		return err
	}
	if !cust.Valid {
		if old != nil && intOf(old["customer_id"]) > 0 {
			tx, err := a.DB.BeginTx(ctx, nil)
			if err != nil {
				return err
			}
			defer tx.Rollback()
			if err := anycall.Restock(ctx, tx, "id", id); err != nil {
				return err
			}
			if err := tx.Commit(); err != nil {
				return err
			}
		}
		if status == "blocked" {
			_, err := a.DB.ExecContext(ctx, `UPDATE dids SET dest_type='none', sip_account_id=NULL, ivr_id=NULL, forward_to='', forward_ip='', failover_to='', next_bill_on=NULL, bill_day=0, reserved_at=NULL WHERE id=?`, id)
			return err
		}
		_, err := a.DB.ExecContext(ctx, `UPDATE dids SET status='available', dest_type='none', sip_account_id=NULL, ivr_id=NULL, forward_to='', forward_ip='', failover_to='', next_bill_on=NULL, bill_day=0, reserved_at=NULL WHERE id=?`, id)
		return err
	}
	oldCust := int64(0)
	if old != nil {
		oldCust = intOf(old["customer_id"])
	}
	if cust.Int64 != oldCust && kyc && (status == "available" || status == "active" || status == "reserved") {
		// a KYC number never goes live by itself: staff activate it in Inventory or KYC Review
		if _, err := a.DB.ExecContext(ctx, `UPDATE dids SET status='reserved', reserved_at=UTC_TIMESTAMP(), next_bill_on=NULL, bill_day=0 WHERE id=?`, id); err != nil {
			return err
		}
		a.DB.ExecContext(ctx, `INSERT INTO did_orders (did_id, number, customer_id, action, note, created_by) VALUES (?,?,?,'assign',?,'staff')`,
			id, number, cust.Int64, "Given to the customer by staff. Reserved until KYC is approved.")
		return nil
	}
	if cust.Int64 != oldCust {
		if !next.Valid {
			next = sql.NullTime{Time: clock.Date(time.Now()), Valid: true} // the billing job takes the first month within a minute
		}
		if status == "available" {
			status = "active"
		}
		if _, err := a.DB.ExecContext(ctx, `UPDATE dids SET status=?, next_bill_on=?, bill_day=? WHERE id=?`,
			status, next.Time.Format("2006-01-02"), next.Time.Day(), id); err != nil {
			return err
		}
		a.DB.ExecContext(ctx, `INSERT INTO did_orders (did_id, number, customer_id, action, note, created_by) VALUES (?,?,?,'assign',?,'staff')`,
			id, number, cust.Int64, "Given to the customer by staff.")
	} else if status == "available" {
		a.DB.ExecContext(ctx, `UPDATE dids SET status='active' WHERE id=?`, id)
	}
	return nil
}

// numberIVRSaved looks at the IVR of a saved number again, now with the customer's row held like a change or
// delete of the IVR does. If somebody deleted the IVR or switched it off since the check, the number goes
// back to where it was.
func (a *API) numberIVRSaved(ctx context.Context, id int64, old map[string]any) error {
	var cust, menu int64
	err := a.DB.QueryRowContext(ctx, `SELECT customer_id, ivr_id FROM dids WHERE id=? AND dest_type='ivr' AND customer_id IS NOT NULL AND ivr_id IS NOT NULL`, id).Scan(&cust, &menu)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	none := []any{"none", nil, nil, "", ""}
	back, check := none, checkNumberIVR
	switch {
	case old == nil || intOf(old["customer_id"]) != cust:
	case old["dest_type"] == "ivr" && intOf(old["ivr_id"]) == menu:
		check = ivrExists // a new price must not fail because the IVR was switched off meanwhile
	default:
		back = []any{old["dest_type"], old["sip_account_id"], old["ivr_id"], old["forward_to"], old["forward_ip"]}
	}
	var refused error
	err = a.forCustomer(ctx, cust, func(tx *sql.Tx) error {
		err := check(ctx, tx, cust, menu)
		var ce checkError
		if !errors.As(err, &ce) {
			return err
		}
		refused = err
		if back[0] == "ivr" && ivrExists(ctx, tx, cust, intOf(back[2])) != nil {
			back = none
		}
		_, err = tx.ExecContext(ctx, `UPDATE dids SET dest_type=?, sip_account_id=?, ivr_id=?, forward_to=?, forward_ip=? WHERE id=? AND dest_type='ivr' AND ivr_id=?`,
			append(back, id, menu)...)
		return err
	})
	if err != nil {
		return err
	}
	return refused
}

// releaseNumber puts a number back in stock. custID > 0 limits it to that owner.
func (a *API) releaseNumber(ctx context.Context, id, custID int64, by string) error {
	_, err := a.releaseNumberRefund(ctx, id, custID, by)
	return err
}

// releaseNumberRefund puts a number back in stock. A KYC number that was paid for but never
// activated gives its money back; it returns how much.
func (a *API) releaseNumberRefund(ctx context.Context, id, custID int64, by string) (money.Micro, error) {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var number, status string
	var cust, prov sql.NullInt64
	var reservedAt sql.NullTime
	if err := tx.QueryRowContext(ctx, `SELECT number, customer_id, status, provider_id, reserved_at FROM dids WHERE id=? FOR UPDATE`, id).
		Scan(&number, &cust, &status, &prov, &reservedAt); err != nil {
		return 0, err
	}
	if !cust.Valid || (custID > 0 && cust.Int64 != custID) {
		return 0, sql.ErrNoRows
	}
	var refund money.Micro
	if status == "reserved" && reservedAt.Valid {
		var amt, cost sql.NullString
		tx.QueryRowContext(ctx, `SELECT SUM(amount), SUM(cost) FROM did_orders WHERE did_id=? AND customer_id=? AND action='buy' AND created_at>=?`,
			id, cust.Int64, reservedAt.Time.Add(-time.Minute)).Scan(&amt, &cost)
		refund = mic(amt.String)
		if refund > 0 {
			if _, _, err := creditTx(ctx, tx, cust.Int64, refund, "refund", "Number "+number+" given back before KYC approval", by, true); err != nil {
				return 0, err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO did_orders (did_id, number, customer_id, action, amount, cost, provider_id, note, created_by)
				VALUES (?,?,?,'refund',?,?,?,?,?)`, id, number, cust.Int64, refund.String(), mic(cost.String).String(), prov,
				"Money back: the number was never activated.", by); err != nil {
				return 0, err
			}
		}
	}
	newStatus := "available"
	if status == "blocked" {
		newStatus = "blocked"
	}
	if err := anycall.Restock(ctx, tx, "id", id); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE dids SET customer_id=NULL, status=?, dest_type='none', sip_account_id=NULL, ivr_id=NULL, forward_to='', forward_ip='', failover_to='',
		next_bill_on=NULL, bill_day=0, reserved_at=NULL WHERE id=?`, newStatus, id); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO did_orders (did_id, number, customer_id, action, provider_id, note, created_by) VALUES (?,?,?,'release',?,?,?)`,
		id, number, cust.Int64, prov, "Number given back.", by); err != nil {
		return 0, err
	}
	return refund, tx.Commit()
}

func (a *API) numberRelease(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var cust sql.NullInt64
	if err := a.DB.QueryRowContext(r.Context(), `SELECT customer_id FROM dids WHERE id=?`, id).Scan(&cust); err != nil || !cust.Valid || !a.ownsCustomer(r, cust.Int64) {
		fail(w, http.StatusNotFound, "This number is not given to a customer.")
		return
	}
	if err := a.releaseNumber(r.Context(), id, 0, "staff"); err != nil {
		dbError(w, err)
		return
	}
	a.audit(r, currentUser(r), "release", fmt.Sprintf("numbers #%d", id), "")
	ok(w, map[string]bool{"ok": true})
}

func (a *API) orderRows(ctx context.Context, where string, args ...any) ([]map[string]any, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT o.id, o.did_id, o.number, o.customer_id, `+custNameSQL("c", "o.customer_id")+`, o.action, COALESCE(o.period,''),
			o.amount, o.note, o.created_by, o.created_at
		FROM did_orders o LEFT JOIN customers c ON c.id=o.customer_id WHERE `+where+` ORDER BY o.id DESC LIMIT 500`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var did, cust sql.NullInt64
		var number, name, action, period, amount, note, by string
		var at time.Time
		if err := rows.Scan(&id, &did, &number, &cust, &name, &action, &period, &amount, &note, &by, &at); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "did_id": did.Int64, "number": number, "customer_id": cust.Int64, "customer": name,
			"action": action, "period": period, "amount": amount, "note": note, "created_by": by, "created_at": at})
	}
	return out, rows.Err()
}

func (a *API) numberOrders(w http.ResponseWriter, r *http.Request) {
	mf := newMF(r.URL.Query()).in("customer_id", "o.customer_id", mfID).in("did_id", "o.did_id", mfID)
	if mf.refuse(w) {
		return
	}
	where, args := "1=1"+mf.sql, mf.args
	sw, sa := custScope(r, "o.customer_id")
	list, err := a.orderRows(r.Context(), where+sw, append(args, sa...)...)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": list, "total": len(list)})
}

// ---------------------------------------------------------------- customer portal

func (a *API) portalNumbers(w http.ResponseWriter, r *http.Request) {
	cid := portalCustomer(r)
	ctx := r.Context()
	rules, err := jobs.PriceRules(ctx, a.DB, cid)
	if err != nil {
		serverError(w, err)
		return
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT d.id, d.number, d.country, d.number_type, d.kyc_required, d.status, d.setup_price, d.monthly_price, d.minute_price,
			COALESCE(d.provider_id,0), d.dest_type, d.sip_account_id, d.forward_to, d.next_bill_on, COALESCE(s.username,''), d.forward_ip, d.failover_to, d.connect_price, d.sms_enabled,
			d.ivr_id, COALESCE(i.name,'')
		FROM dids d LEFT JOIN sip_accounts s ON s.id=d.sip_account_id LEFT JOIN ivrs i ON i.id=d.ivr_id AND i.customer_id=d.customer_id WHERE d.customer_id=? ORDER BY d.number`, cid)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	var monthlyTotal money.Micro
	active := 0
	for rows.Next() {
		var id, prov int64
		var sip, menu sql.NullInt64
		var next sql.NullTime
		var kyc bool
		var number, country, ntype, status, setup, monthly, minute, dest, fwd, user, fip, fo, conn, menuName string
		var smsOn bool
		if err := rows.Scan(&id, &number, &country, &ntype, &kyc, &status, &setup, &monthly, &minute, &prov, &dest, &sip, &fwd, &next, &user, &fip, &fo, &conn, &smsOn, &menu, &menuName); err != nil {
			serverError(w, err)
			return
		}
		pr := jobs.ApplyPrices(rules, jobs.NumberPrice{Setup: mic(setup), Monthly: mic(monthly), Minute: mic(minute), Connect: mic(conn)}, id, prov, ntype)
		row := map[string]any{"connect_price": pr.Connect.String(), "forward_ip": fip, "failover_to": fo, "sms_enabled": smsOn, "id": id, "number": number, "country": country, "number_type": ntype, "kyc_required": kyc, "status": status,
			"setup_price": pr.Setup.String(), "monthly_price": pr.Monthly.String(), "minute_price": pr.Minute.String(), "price_overridden": pr.Overridden,
			"dest_type": dest, "sip_account_id": sip.Int64, "sip_account": user, "forward_to": fwd, "ivr_id": menu.Int64, "ivr": menuName, "next_bill_on": nil}
		if next.Valid {
			row["next_bill_on"] = next.Time.Format("2006-01-02")
		}
		if status == "active" || status == "suspended" {
			monthlyTotal += pr.Monthly
		}
		if status == "active" {
			active++
		}
		out = append(out, row)
	}
	sips := []map[string]any{}
	srows, err := a.DB.QueryContext(ctx, `SELECT id, username FROM sip_accounts WHERE customer_id=? AND status='active' ORDER BY username`, cid)
	if err == nil {
		for srows.Next() {
			var id int64
			var u string
			srows.Scan(&id, &u)
			sips = append(sips, map[string]any{"id": id, "name": u})
		}
		srows.Close()
	}
	ivrs := []map[string]any{}
	if !a.sectionOff(ctx, "ivr") {
		st, err := a.readStock(ctx, cid)
		if err != nil {
			serverError(w, err)
			return
		}
		for _, x := range sorted(st.ivrs, func(x *ivrInfo) string { return x.name }) {
			// not ready: listed, but a number cannot be sent there yet
			ivrs = append(ivrs, map[string]any{"id": x.id, "name": x.name, "ready": x.enabled && len(st.problems(x.id, x.flow)) == 0})
		}
	}
	var kyc struct{ status, note string }
	kyc.status = "none"
	a.DB.QueryRowContext(ctx, `SELECT status, decision_note FROM kyc_submissions WHERE customer_id=?`, cid).Scan(&kyc.status, &kyc.note)
	var bal string
	a.DB.QueryRowContext(ctx, `SELECT balance FROM customers WHERE id=?`, cid).Scan(&bal)
	ok(w, map[string]any{"rows": out, "sip_accounts": sips, "ivrs": ivrs, "kyc": map[string]any{"status": kyc.status, "decision_note": kyc.note},
		"balance": mic(bal).String(), "summary": map[string]any{"held": len(out), "active": active, "monthly": monthlyTotal.String()}})
}

func (a *API) portalNumbersAvailable(w http.ResponseWriter, r *http.Request) {
	cid := portalCustomer(r)
	q := r.URL.Query()
	// country, type and kyc take comma lists (ANY of the values)
	mf := newMF(q).in("country", "country", mfMaxLen(60)).in("type", "number_type", mfEnum(numberTypes...)).in("kyc", "kyc_required", mfBool)
	if mf.refuse(w) {
		return
	}
	where, args := "status='available' AND customer_id IS NULL AND listed=1"+mf.sql, mf.args
	if v := cleanNumber(q.Get("q")); v != "" {
		where, args = where+" AND number LIKE ?", append(args, "%"+v+"%")
	}
	rules, err := jobs.PriceRules(r.Context(), a.DB, cid)
	if err != nil {
		serverError(w, err)
		return
	}
	var total int64
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM dids WHERE `+where, args...).Scan(&total)
	limit, offset := clampInt(q.Get("limit"), 200, 1, 500), clampInt(q.Get("offset"), 0, 0, 1<<30)
	rows, err := a.DB.QueryContext(r.Context(), `SELECT id, number, country, number_type, area_code, kyc_required, setup_price, monthly_price, minute_price,
		COALESCE(provider_id,0) FROM dids WHERE `+where+` ORDER BY number LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, prov int64
		var kyc bool
		var number, country, ntype, area, setup, monthly, minute string
		if err := rows.Scan(&id, &number, &country, &ntype, &area, &kyc, &setup, &monthly, &minute, &prov); err != nil {
			serverError(w, err)
			return
		}
		pr := jobs.ApplyPrices(rules, jobs.NumberPrice{Setup: mic(setup), Monthly: mic(monthly), Minute: mic(minute)}, id, prov, ntype)
		out = append(out, map[string]any{"id": id, "number": number, "country": country, "number_type": ntype, "area_code": area, "kyc_required": kyc,
			"setup_price": pr.Setup.String(), "monthly_price": pr.Monthly.String(), "minute_price": pr.Minute.String(), "price_overridden": pr.Overridden})
	}
	countries := []string{}
	crows, err := a.DB.QueryContext(r.Context(), `SELECT DISTINCT country FROM dids WHERE status='available' AND customer_id IS NULL AND listed=1 AND country<>'' ORDER BY country`)
	if err == nil {
		for crows.Next() {
			var c string
			crows.Scan(&c)
			countries = append(countries, c)
		}
		crows.Close()
	}
	var bal string
	a.DB.QueryRowContext(r.Context(), `SELECT balance FROM customers WHERE id=?`, cid).Scan(&bal)
	ok(w, map[string]any{"rows": out, "total": total, "countries": countries, "types": numberTypes, "balance": mic(bal).String(), "kyc_status": a.kycStatus(r, cid)})
}

// portalNumberBuy takes the setup fee and the first month from the wallet and gives the number to the
// customer. A KYC number is paid for and reserved: it carries calls only after staff activate it.
func (a *API) portalNumberBuy(w http.ResponseWriter, r *http.Request) {
	cid := portalCustomer(r)
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	ctx := r.Context()
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	var number, status, setupCost, monthlyCost string
	var cust, prov, acID sql.NullInt64
	var kyc, listed, acOwned bool
	if err := tx.QueryRowContext(ctx, `SELECT number, status, customer_id, kyc_required, listed, setup_cost, monthly_cost, provider_id, anycall_id, anycall_owned FROM dids WHERE id=? FOR UPDATE`, id).
		Scan(&number, &status, &cust, &kyc, &listed, &setupCost, &monthlyCost, &prov, &acID, &acOwned); err != nil || !listed {
		fail(w, http.StatusNotFound, "This number is not for sale.")
		return
	}
	if status != "available" || cust.Valid {
		fail(w, http.StatusConflict, "Someone else just took this number. Choose another one.")
		return
	}
	pr, err := jobs.PriceOf(ctx, tx, cid, id)
	if err != nil {
		serverError(w, err)
		return
	}
	price := pr.Setup + pr.Monthly
	var balRaw, creditRaw, billing string
	if err := tx.QueryRowContext(ctx, `SELECT balance, credit_limit, billing FROM customers WHERE id=? FOR UPDATE`, cid).Scan(&balRaw, &creditRaw, &billing); err != nil {
		serverError(w, err)
		return
	}
	bal, _ := money.Parse(balRaw)
	avail := bal
	if billing == "postpaid" {
		cr, _ := money.Parse(creditRaw)
		avail += cr
	}
	if avail < price {
		what := "The first month costs"
		if pr.Setup > 0 {
			what = "Setup and the first month cost"
		}
		fail(w, http.StatusPaymentRequired, fmt.Sprintf("Not enough money. %s %s and you have %s. Top up first.", what, currency.Text(price, currency.Code()), currency.Text(avail, currency.Code())))
		return
	}
	if price > 0 && avail-dialer.Held(cid) < price {
		fail(w, http.StatusPaymentRequired, dialer.ErrHeld.Error())
		return
	}
	// An Any Call number is bought at Any Call (the switch owner's account) before it is sold here. Any Call
	// decides whether it needs an identity check, so its answer sets the status.
	boughtAtAnycall := false
	if acID.Valid && !acOwned {
		set, _ := store.Settings(ctx, tx)
		got, err := anycall.BuyNumber(ctx, tx, set, acID.Int64, fmt.Sprintf("%d-%d-%d", id, cid, time.Now().UnixNano()))
		if err != nil {
			tx.Rollback()
			a.sysEvent(ctx, "warning", "numbers", fmt.Sprintf("Any Call refused to sell number %s for customer #%d: %v", number, cid, err))
			fail(w, http.StatusConflict, "This number cannot be bought right now. Choose another one, or try again later.")
			return
		}
		boughtAtAnycall = true
		kyc = strings.EqualFold(got.Status, "RESERVED") || strings.Contains(strings.ToLower(got.Status), "kyc")
		if _, err := tx.ExecContext(ctx, `UPDATE dids SET anycall_owned=1 WHERE id=?`, id); err != nil {
			serverError(w, err)
			return
		}
	}
	note := "Number " + number + " first month"
	if pr.Setup > 0 {
		note = "Number " + number + " setup and first month"
	}
	if price > 0 {
		if _, _, err := creditTx(ctx, tx, cid, -price, "number", note, "portal", true); err != nil {
			a.writeError(w, err)
			return
		}
	}
	today := clock.Date(time.Now())
	next := jobs.NextBill(today, today.Day())
	orderNote := "Bought in the portal. First month paid."
	if kyc {
		_, err = tx.ExecContext(ctx, `UPDATE dids SET customer_id=?, status='reserved', reserved_at=UTC_TIMESTAMP(), dest_type='none', sip_account_id=NULL, ivr_id=NULL, forward_to='', forward_ip='', failover_to='',
			bill_day=0, next_bill_on=NULL WHERE id=?`, cid, id)
		orderNote = "Bought in the portal and paid. Reserved until staff approve KYC."
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE dids SET customer_id=?, status='active', reserved_at=NULL, dest_type='none', sip_account_id=NULL, ivr_id=NULL, forward_to='', forward_ip='', failover_to='',
			bill_day=?, next_bill_on=? WHERE id=?`, cid, today.Day(), next.Format("2006-01-02"), id)
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO did_orders (did_id, number, customer_id, action, amount, cost, provider_id, note, created_by) VALUES (?,?,?,'buy',?,?,?,?,'customer')`,
		id, number, cid, price.String(), (mic(setupCost) + mic(monthlyCost)).String(), prov, orderNote); err != nil {
		serverError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		if boughtAtAnycall {
			a.sysEvent(ctx, "critical", "numbers", fmt.Sprintf("Number %s was bought at Any Call but could not be saved for customer #%d: %v. Give it to the customer on Numbers.", number, cid, err))
		}
		serverError(w, err)
		return
	}
	dialer.Posted(cid, price)
	if boughtAtAnycall {
		a.routeAnycallNumber(acID.Int64, number)
	}
	out := map[string]any{"ok": true, "number": number, "charged": price.String(), "status": "active", "next_bill_on": next.Format("2006-01-02")}
	if kyc {
		out["status"], out["next_bill_on"] = "reserved", nil
		out["message"] = "Paid. This number needs an identity check (KYC): it is reserved for you and starts working once our team approves it."
	}
	ok(w, out)
}

func (a *API) portalNumberSet(w http.ResponseWriter, r *http.Request) {
	cid := portalCustomer(r)
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var in struct {
		DestType   string `json:"dest_type"`
		SIPID      int64  `json:"sip_account_id"`
		ForwardTo  string `json:"forward_to"`
		ForwardIP  string `json:"forward_ip"`
		FailoverTo string `json:"failover_to"`
		IVRID      int64  `json:"ivr_id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	const current = `SELECT customer_id, ivr_id FROM dids WHERE id=?`
	var owner, had sql.NullInt64
	if err := a.DB.QueryRowContext(r.Context(), current, id).Scan(&owner, &had); err != nil || owner.Int64 != cid {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	var sip, menu sql.NullInt64
	fwd, ip, fo := "", "", cleanNumber(in.FailoverTo)
	switch in.DestType {
	case "sip":
		sip = sql.NullInt64{Int64: in.SIPID, Valid: true}
	case "forward":
		fwd = cleanNumber(in.ForwardTo)
	case "ip":
		ip = strings.TrimSpace(in.ForwardIP)
		if !publicSIPHost(ip) {
			fail(w, http.StatusBadRequest, "Give an IP address, optionally with a port, like 203.0.113.10 or 203.0.113.10:5080.")
			return
		}
	case "ivr":
		menu = sql.NullInt64{Int64: in.IVRID, Valid: true}
		if menu != had && a.sectionOff(r.Context(), "ivr") {
			fail(w, http.StatusForbidden, "IVRs are not available on this switch.")
			return
		}
	case "none":
	default:
		fail(w, http.StatusBadRequest, "Choose where calls go: a SIP account, an IVR, a phone number or an IP address.")
		return
	}
	if fo != "" && (len(fo) < 5 || len(fo) > 20) {
		fail(w, http.StatusBadRequest, "Failover must be a full phone number with country code, like 14155550100.")
		return
	}
	if in.DestType == "none" || in.DestType == "forward" {
		fo = "" // a failover only follows a SIP, IVR or IP destination
	}
	if in.DestType != "ivr" {
		if err := a.checkDestination(r.Context(), cid, in.DestType, in.SIPID, fwd, in.IVRID); err != nil {
			a.writeError(w, err)
			return
		}
	}
	if in.DestType == "ip" {
		if err := jobs.EnsureIPForwardEndpoint(r.Context(), a.DB); err != nil {
			serverError(w, err)
			return
		}
	}
	// with the customer's row held: the IVR cannot be deleted or switched off between the check and the write
	if err := a.forCustomer(r.Context(), cid, func(tx *sql.Tx) error {
		if in.DestType == "ivr" {
			if err := tx.QueryRowContext(r.Context(), current, id).Scan(&owner, &had); err != nil {
				return err
			}
			if menu != had { // a new failover must not fail because the IVR was switched off meanwhile
				if err := checkNumberIVR(r.Context(), tx, cid, in.IVRID); err != nil {
					return err
				}
			}
		}
		_, err := tx.ExecContext(r.Context(), `UPDATE dids SET dest_type=?, sip_account_id=?, ivr_id=?, forward_to=?, forward_ip=?, failover_to=? WHERE id=? AND customer_id=?`,
			in.DestType, sip, menu, fwd, ip, fo, id, cid)
		return err
	}); err != nil {
		a.writeError(w, err)
		return
	}
	ok(w, map[string]bool{"ok": true})
}

func (a *API) portalNumberRelease(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	if err := a.releaseNumber(r.Context(), id, portalCustomer(r), "customer"); err != nil {
		if err == sql.ErrNoRows {
			fail(w, http.StatusNotFound, "Not found.")
			return
		}
		serverError(w, err)
		return
	}
	ok(w, map[string]bool{"ok": true})
}

func (a *API) portalNumberOrders(w http.ResponseWriter, r *http.Request) {
	list, err := a.orderRows(r.Context(), "o.customer_id=?", portalCustomer(r))
	if err != nil {
		serverError(w, err)
		return
	}
	for _, row := range list {
		delete(row, "created_by")
	}
	ok(w, map[string]any{"rows": list})
}

// routeAnycallNumber asks Any Call, in the background, to send calls for a number the switch just bought
// there to this switch. A failure is shown on the System page with what to do.
func (a *API) routeAnycallNumber(anycallID int64, number string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		set, _ := store.Settings(ctx, a.DB)
		host := anycall.PublicIP()
		if err := anycall.RouteNumberHere(ctx, set, anycallID, host); err != nil {
			a.sysEvent(ctx, "warning", "numbers", fmt.Sprintf("Number %s: Any Call could not be told to send its calls to this switch (%v). In your Any Call portal set the number to forward to %s.", number, err, host))
			return
		}
		if seen := anycall.SeenIP(); seen != "" && seen != host {
			a.sysEvent(ctx, "warning", "numbers", fmt.Sprintf("Number %s was bought, but its calls will be refused: they are sent to %s, while Any Call sees this switch at %s. Both must be the same IPv4 address. Correct ANYCALL_PUBLIC_IP in anycall.env, or send this server's web traffic out through %s.", number, host, seen, host))
			return
		}
		a.sysEvent(ctx, "info", "numbers", fmt.Sprintf("Number %s bought at Any Call; its calls now come to this switch (%s).", number, host))
	}()
}
