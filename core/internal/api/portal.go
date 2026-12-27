package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"anycall-switch/internal/currency"
	"anycall-switch/internal/money"
	"anycall-switch/internal/store"
)

// The customer portal lives on the same address as the panel, under /portal.
// Customers sign in with their email and a portal password set by staff.

const portalCookie = "acs_portal"

var payClient = &http.Client{Timeout: 20 * time.Second}

func (a *API) portalRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/portal/login", a.portalLogin)
	mux.HandleFunc("POST /api/portal/signup", a.portalSignup)
	mux.HandleFunc("GET /api/portal/signup/form", a.portalSignupForm)
	mux.HandleFunc("GET /api/portal/signup/username", a.portalSignupUsername)
	mux.HandleFunc("POST /api/portal/logout", a.portalLogout)
	p := a.portalGuard
	mux.HandleFunc("GET /api/portal/me", p(a.portalMe))
	mux.HandleFunc("POST /api/portal/password", p(a.portalPassword))
	mux.HandleFunc("GET /api/portal/calls", p(a.portalCalls))
	mux.HandleFunc("GET /api/portal/sip-accounts", p(a.portalSIP))
	mux.HandleFunc("GET /api/portal/ledger", p(a.portalLedger))
	mux.HandleFunc("GET /api/portal/invoice/{id}", p(a.portalInvoice))
	mux.HandleFunc("GET /api/portal/methods", p(a.portalMethods))
	mux.HandleFunc("GET /api/portal/methods/{id}/qr.svg", p(a.portalMethodQR))
	mux.HandleFunc("GET /api/portal/payments", p(a.portalPayments))
	mux.HandleFunc("POST /api/portal/pay", p(a.portalPay))
	mux.HandleFunc("POST /api/portal/voucher", p(a.portalVoucher))
	mux.HandleFunc("POST /api/pay/stripe/webhook", a.stripeWebhook)
	mux.HandleFunc("GET /api/pay/paypal/return", a.paypalReturn)
	a.portalV04Routes(mux) // dashboard, live, call history, wallet, plans, rates, profile, security (portal_v04.go)
}

type portalKey int

const (
	custKey    portalKey = 1
	hideSIPKey portalKey = 2
	staffKey   portalKey = 3
)

func portalCustomer(r *http.Request) int64 {
	id, _ := r.Context().Value(custKey).(int64)
	return id
}

func (a *API) portalGuard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(portalCookie)
		if err != nil {
			fail(w, http.StatusUnauthorized, "Please sign in.")
			return
		}
		var id int64
		var hideSIP, portalOn bool
		var agent string
		err = a.DB.QueryRowContext(r.Context(), `SELECT c.id, s.hide_sip, s.user_agent, c.portal_enabled FROM portal_sessions s JOIN customers c ON c.id=s.customer_id
			WHERE s.token_hash=? AND s.expires_at > UTC_TIMESTAMP() AND c.status='active'`, hashToken(c.Value)).Scan(&id, &hideSIP, &agent, &portalOn)
		staff, isStaff := strings.CutPrefix(agent, staffAgent)
		if err != nil || !portalOn && !isStaff { // staff may look into the portal of a customer who has no sign-in
			fail(w, http.StatusUnauthorized, "Your session ended. Please sign in again.")
			return
		}
		// last use, for the Security page; written at most every five minutes per session
		a.DB.ExecContext(r.Context(), `UPDATE portal_sessions SET last_seen=UTC_TIMESTAMP()
			WHERE token_hash=? AND (last_seen IS NULL OR last_seen < UTC_TIMESTAMP() - INTERVAL 5 MINUTE)`, hashToken(c.Value))
		if r.Method != http.MethodGet && r.ContentLength != 0 && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			fail(w, http.StatusUnsupportedMediaType, "Send JSON.")
			return
		}
		if a.portalBlocked(r.Context(), r) {
			fail(w, http.StatusForbidden, "This part of the portal is switched off. Ask support if you need it.")
			return
		}
		ctx := context.WithValue(r.Context(), custKey, id)
		if hideSIP {
			ctx = context.WithValue(ctx, hideSIPKey, true)
		}
		if isStaff {
			ctx = context.WithValue(ctx, staffKey, staff)
		}
		next(w, r.WithContext(ctx))
	}
}

// sipHidden says that staff without the right to change SIP accounts opened this portal: they get no SIP password.
func sipHidden(r *http.Request) bool { return r.Context().Value(hideSIPKey) != nil }

// portalStaff is the username of the staff who opened this portal, or "" for the customer.
func portalStaff(r *http.Request) string {
	name, _ := r.Context().Value(staffKey).(string)
	return name
}

// sipEditor refuses such staff: a new password would be shown to them.
func sipEditor(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if sipHidden(r) {
			fail(w, http.StatusForbidden, "Your role cannot change SIP accounts.")
			return
		}
		next(w, r)
	}
}

func (a *API) portalLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if a.portalLim.blocked(ip) {
		fail(w, http.StatusTooManyRequests, "Too many failed sign-ins. Wait 15 minutes and try again.")
		return
	}
	var in struct{ Email, Password string }
	if !readJSON(w, r, &in) {
		return
	}
	var id int64
	var hash string
	var enabled bool
	var status string
	// the box takes the email or, for accounts made on the sign-up page, the username
	who := strings.TrimSpace(in.Email)
	if a.portalLim.acctBlocked(who) {
		fail(w, http.StatusTooManyRequests, msgAcctPaused)
		return
	}
	err := a.DB.QueryRowContext(r.Context(), `SELECT id, portal_password_hash, portal_enabled, status FROM customers
		WHERE (email=? AND email<>'') OR (username=? AND username<>'') ORDER BY username=? DESC, id LIMIT 1`,
		who, who, who).Scan(&id, &hash, &enabled, &status)
	if err != nil || !enabled || status != "active" || hash == "" || bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil {
		if err != nil || hash == "" {
			bcrypt.CompareHashAndPassword(a.dummyHash, []byte(in.Password))
		}
		a.portalLim.fail(ip)
		a.portalLim.acctFail(who)
		a.audit(r, nil, "portal_login_failed", trimTo(in.Email, 120), "")
		a.noteLogin(r, "customer", 0, trimTo(in.Email, 120), false)
		fail(w, http.StatusUnauthorized, "Wrong email, username or password.")
		return
	}
	a.portalLim.clear(ip)
	a.portalLim.acctClear(who)
	if err := a.portalStartSession(w, r, id); err != nil {
		serverError(w, err)
		return
	}
	a.noteLogin(r, "customer", id, trimTo(in.Email, 120), true)
	a.portalMe(w, r.WithContext(context.WithValue(r.Context(), custKey, id)))
}

func (a *API) portalLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(portalCookie); err == nil {
		a.DB.ExecContext(r.Context(), `DELETE FROM portal_sessions WHERE token_hash=?`, hashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: portalCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	ok(w, map[string]bool{"ok": true})
}

func (a *API) portalMe(w http.ResponseWriter, r *http.Request) {
	id := portalCustomer(r)
	var name, email, company, billing, currency, bal, credit, alert string
	var plan sql.NullString
	var sip int
	err := a.DB.QueryRowContext(r.Context(), `SELECT c.name, c.email, c.company, c.billing, c.currency, c.balance, c.credit_limit, c.low_balance_alert,
			p.name, (SELECT COUNT(*) FROM sip_accounts s WHERE s.customer_id=c.id)
		FROM customers c LEFT JOIN rate_plans p ON p.id=c.rate_plan_id WHERE c.id=?`, id).
		Scan(&name, &email, &company, &billing, &currency, &bal, &credit, &alert, &plan, &sip)
	if err != nil {
		serverError(w, err)
		return
	}
	set, _ := store.Settings(r.Context(), a.DB)
	ok(w, map[string]any{"id": id, "name": name, "email": email, "company": company, "billing": billing, "currency": currency,
		"balance": bal, "credit_limit": credit, "low_balance_alert": alert, "plan": plan.String, "sip_accounts": sip,
		"seller": set["company_name"], "off": portalOffList(set)})
}

func (a *API) portalPassword(w http.ResponseWriter, r *http.Request) {
	id := portalCustomer(r)
	var in struct{ Current, New string }
	if !readJSON(w, r, &in) {
		return
	}
	var hash string
	a.DB.QueryRowContext(r.Context(), `SELECT portal_password_hash FROM customers WHERE id=?`, id).Scan(&hash)
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Current)) != nil {
		fail(w, http.StatusBadRequest, "Your current password is not right.")
		return
	}
	if len(in.New) < minPasswordLen || in.New == in.Current {
		fail(w, http.StatusBadRequest, "Choose a new password of at least 10 characters.")
		return
	}
	nh, _ := bcrypt.GenerateFromPassword([]byte(in.New), 12)
	a.DB.ExecContext(r.Context(), `UPDATE customers SET portal_password_hash=? WHERE id=?`, string(nh), id)
	if c, err := r.Cookie(portalCookie); err == nil {
		a.DB.ExecContext(r.Context(), `DELETE FROM portal_sessions WHERE customer_id=? AND token_hash<>?`, id, hashToken(c.Value))
	}
	ok(w, map[string]bool{"ok": true})
}

func (a *API) portalCalls(w http.ResponseWriter, r *http.Request) {
	id := portalCustomer(r)
	q := r.URL.Query()
	from, to := dateRange(q.Get("from"), q.Get("to"))
	where, args := "d.customer_id=? AND d.started_at >= ? AND d.started_at < ?", []any{id, from, to}
	if v := strings.TrimSpace(q.Get("dst")); v != "" {
		where, args = where+" AND d.dst LIKE ?", append(args, strings.TrimPrefix(v, "+")+"%")
	}
	sts, okk := sysMultiEnum(w, q, "status", "Status", "answered", "all")
	if !okk {
		return
	}
	if sysHas(sts, "answered") && !sysHas(sts, "all") {
		where += " AND d.disposition='ANSWERED'"
	}
	dirs, okk := sysMultiEnum(w, q, "direction", "Direction", "in", "out")
	if !okk {
		return
	}
	if len(dirs) > 0 {
		cl, ca := sysIn("d.direction", dirs)
		where, args = where+" AND "+cl, append(args, ca...)
	}
	var total, secs sql.NullInt64
	var charge sql.NullString
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*), SUM(billsec), SUM(charge) FROM cdrs d WHERE `+where, args...).Scan(&total, &secs, &charge)
	rows, err := a.DB.QueryContext(r.Context(), `SELECT d.started_at, d.src, d.dst, d.destination, d.billsec, d.disposition, d.sell_rate, d.charge,
			COALESCE(s.username,''), d.reason, d.direction
		FROM cdrs d LEFT JOIN sip_accounts s ON s.id=d.sip_account_id WHERE `+where+` ORDER BY d.started_at DESC LIMIT ? OFFSET ?`,
		append(args, clampInt(q.Get("limit"), 100, 1, 500), clampInt(q.Get("offset"), 0, 0, 1<<30))...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var at time.Time
		var src, dst, dest, disp, rate, chg, sip, reason, dir string
		var bill int
		rows.Scan(&at, &src, &dst, &dest, &bill, &disp, &rate, &chg, &sip, &reason, &dir)
		reason = customerReason(disp, reason)
		out = append(out, map[string]any{"started_at": at, "src": src, "dst": dst, "destination": dest, "billsec": bill,
			"disposition": disp, "rate": rate, "charge": chg, "sip_account": sip, "reason": reason, "direction": dir})
	}
	c, _ := money.Parse(orZero(charge.String))
	ok(w, map[string]any{"rows": out, "total": total.Int64, "totals": map[string]string{
		"minutes": fmt.Sprintf("%.1f", float64(secs.Int64)/60), "charge": c.String()}})
}

func (a *API) portalSIP(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT username, alias, secret, auth_type, ip_allow, callerid, tech_prefix, status, max_channels, created_at
		FROM sip_accounts WHERE customer_id=? ORDER BY username`, portalCustomer(r))
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	set, _ := store.Settings(r.Context(), a.DB)
	host := sipPublicHost(r, set)
	out := []map[string]any{}
	for rows.Next() {
		var user, alias, secret, auth, ip, cli, tech, status string
		var chans int
		var created time.Time
		rows.Scan(&user, &alias, &secret, &auth, &ip, &cli, &tech, &status, &chans, &created)
		row := map[string]any{"username": user, "alias": alias, "auth_type": auth, "ip_allow": ip, "callerid": cli,
			"tech_prefix": tech, "status": status, "server": host, "port": 5060, "max_channels": chans, "created_at": created}
		if auth == "password" {
			row["secret"] = secret
			if sipHidden(r) {
				row["secret"], row["secret_hidden"] = "", true
			}
		}
		out = append(out, row)
	}
	ok(w, out)
}

func (a *API) portalLedger(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT `+ledgerCols+` FROM ledger l JOIN customers c ON c.id=l.customer_id
		WHERE l.customer_id=? ORDER BY l.id DESC LIMIT 300`, portalCustomer(r))
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out, err := scanLedger(rows)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, row := range out {
		delete(row, "created_by")
		delete(row, "has_receipt")
	}
	ok(w, out)
}

func (a *API) portalInvoice(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	inv, cid, err := a.invoiceData(r.Context(), id)
	if err != nil || cid != portalCustomer(r) {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	ok(w, inv)
}

type payMethod struct {
	ID                      int64
	Provider, Name          string
	Min, Max                money.Micro
	FeePct                  float64
	Public, Secret, Webhook string
	Sandbox                 bool
	Instructions            string
}

func (a *API) method(ctx context.Context, id int64) (payMethod, error) {
	var m payMethod
	var min, max, fee string
	var instr sql.NullString
	err := a.DB.QueryRowContext(ctx, `SELECT id, provider, name, min_amount, max_amount, fee_percent, public_key, secret_key, webhook_secret, sandbox, instructions
		FROM payment_methods WHERE id=? AND status='active'`, id).
		Scan(&m.ID, &m.Provider, &m.Name, &min, &max, &fee, &m.Public, &m.Secret, &m.Webhook, &m.Sandbox, &instr)
	m.Min, _ = money.Parse(min)
	m.Max, _ = money.Parse(max)
	m.FeePct, _ = strconv.ParseFloat(fee, 64)
	m.Instructions = instr.String
	return m, err
}

func (a *API) portalMethods(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT id, provider, name, min_amount, max_amount, fee_percent, COALESCE(instructions,''),
		manual_kind, coin, network, address
		FROM payment_methods WHERE status='active' ORDER BY id`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var prov, name, min, max, fee, instr, kind, coin, network, addr string
		rows.Scan(&id, &prov, &name, &min, &max, &fee, &instr, &kind, &coin, &network, &addr)
		m := map[string]any{"id": id, "provider": prov, "name": name, "min_amount": min, "max_amount": max, "fee_percent": fee, "instructions": instr, "kind": "online"}
		if prov == "manual" {
			m["kind"] = kind
			if kind == "crypto" {
				m["coin"], m["network"], m["address"] = coin, network, addr
			}
		}
		out = append(out, m)
	}
	ok(w, out)
}

func (a *API) portalPayments(w http.ResponseWriter, r *http.Request) {
	out, err := a.paymentRows(r.Context(), portalCustomer(r))
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, out)
}

func (a *API) portalVoucher(w http.ResponseWriter, r *http.Request) {
	var in struct{ Code string }
	if !readJSON(w, r, &in) {
		return
	}
	ip := clientIP(r)
	if a.portalLim.blocked(ip) {
		fail(w, http.StatusTooManyRequests, "Too many wrong codes. Wait 15 minutes and try again.")
		return
	}
	amt, after, err := a.redeemVoucher(r.Context(), portalCustomer(r), in.Code, "portal")
	if err != nil {
		var ce checkError
		if errors.As(err, &ce) {
			a.portalLim.fail(ip) // slow down code guessing
		}
		a.writeError(w, err)
		return
	}
	ok(w, map[string]string{"amount": amt.String(), "balance": after.String()})
}

// baseURL is where payment providers send the customer back to.
func (a *API) baseURL(r *http.Request) string {
	set, _ := store.Settings(r.Context(), a.DB)
	if u := set["portal_url"]; u != "" {
		return strings.TrimRight(u, "/")
	}
	scheme := "http"
	if isHTTPS(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func cents(m money.Micro) int64 { return int64(math.Round(float64(m) / 1e4)) }

// portalPay starts a top-up: Stripe and PayPal return a page to send the customer to;
// a manual method records the customer's reference for staff to approve.
func (a *API) portalPay(w http.ResponseWriter, r *http.Request) {
	cid := portalCustomer(r)
	var in struct {
		MethodID  int64  `json:"method_id"`
		Amount    string `json:"amount"`
		Reference string `json:"reference"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	m, err := a.method(r.Context(), in.MethodID)
	if err != nil {
		fail(w, http.StatusBadRequest, "Choose a payment method.")
		return
	}
	amt, err := money.Parse(in.Amount)
	if err != nil || amt <= 0 {
		fail(w, http.StatusBadRequest, "Enter an amount like 20.")
		return
	}
	amt = money.Micro(cents(amt) * 10000) // whole cents only
	var cur string
	a.DB.QueryRowContext(r.Context(), `SELECT currency FROM customers WHERE id=?`, cid).Scan(&cur)
	if cur == "" {
		cur = currency.Code()
	}
	if amt < m.Min || (m.Max > 0 && amt > m.Max) {
		fail(w, http.StatusBadRequest, fmt.Sprintf("With %s you can pay from %s to %s.", m.Name, currency.Text(m.Min, cur), currency.Text(m.Max, cur)))
		return
	}
	fee := money.Micro(cents(money.Micro(float64(amt)*m.FeePct/100)) * 10000)
	note := ""
	if m.Provider == "manual" {
		note = strings.TrimSpace(in.Reference)
		if note == "" {
			fail(w, http.StatusBadRequest, "Enter the reference of your transfer, or the transaction ID (TXID) of your crypto payment, so we can find it.")
			return
		}
		note = trimTo(note, 200)
	}
	res, err := a.DB.ExecContext(r.Context(), `INSERT INTO payments (customer_id, payment_method_id, provider, amount, fee, note) VALUES (?,?,?,?,?,?)`,
		cid, m.ID, m.Provider, amt.String(), fee.String(), note)
	if err != nil {
		serverError(w, err)
		return
	}
	pid, _ := res.LastInsertId()
	switch m.Provider {
	case "manual":
		ok(w, map[string]any{"pending": true, "message": "Thank you. We will add the money once we confirm your payment."})
	case "stripe":
		url, ref, err := a.stripeCheckout(r, m, pid, amt+fee, cur)
		if err != nil {
			log.Printf("stripe checkout for payment %d: %v", pid, err)
			a.DB.ExecContext(r.Context(), `UPDATE payments SET status='failed', note=? WHERE id=?`, trimTo(err.Error(), 255), pid)
			fail(w, http.StatusBadGateway, "The card payment page could not be opened. Try again later or choose another method.")
			return
		}
		a.DB.ExecContext(r.Context(), `UPDATE payments SET provider_ref=? WHERE id=?`, ref, pid)
		ok(w, map[string]any{"redirect": url})
	case "paypal":
		url, ref, err := a.paypalOrder(r, m, pid, amt+fee, cur)
		if err != nil {
			log.Printf("paypal order for payment %d: %v", pid, err)
			a.DB.ExecContext(r.Context(), `UPDATE payments SET status='failed', note=? WHERE id=?`, trimTo(err.Error(), 255), pid)
			fail(w, http.StatusBadGateway, "PayPal could not be opened. Try again later or choose another method.")
			return
		}
		a.DB.ExecContext(r.Context(), `UPDATE payments SET provider_ref=? WHERE id=?`, ref, pid)
		ok(w, map[string]any{"redirect": url})
	}
}

// ---------------------------------------------------------------- Stripe

func (a *API) stripeCheckout(r *http.Request, m payMethod, pid int64, total money.Micro, cur string) (string, string, error) {
	base := a.baseURL(r)
	form := url.Values{
		"mode":                                   {"payment"},
		"client_reference_id":                    {strconv.FormatInt(pid, 10)},
		"metadata[payment_id]":                   {strconv.FormatInt(pid, 10)},
		"success_url":                            {base + "/portal#payments?paid=1"},
		"cancel_url":                             {base + "/portal#topup"},
		"line_items[0][quantity]":                {"1"},
		"line_items[0][price_data][currency]":    {strings.ToLower(cur)},
		"line_items[0][price_data][unit_amount]": {strconv.FormatInt(currency.StripeUnits(total, strings.ToUpper(cur)), 10)},
		"line_items[0][price_data][product_data][name]": {"Account top-up"},
	}
	req, _ := http.NewRequestWithContext(r.Context(), "POST", a.StripeAPI+"/v1/checkout/sessions", strings.NewReader(form.Encode()))
	req.Header.Set("Authorization", "Bearer "+m.Secret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := payClient.Do(req)
	if err != nil {
		return "", "", errors.New("could not reach Stripe")
	}
	defer res.Body.Close()
	var out struct {
		ID    string `json:"id"`
		URL   string `json:"url"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out)
	if res.StatusCode != 200 || out.URL == "" {
		return "", "", fmt.Errorf("Stripe %d: %s", res.StatusCode, out.Error.Message)
	}
	return out.URL, out.ID, nil
}

// verifyStripe checks the Stripe-Signature header against one webhook secret.
func verifyStripe(header string, body []byte, secret string, now time.Time) bool {
	var ts string
	var sigs []string
	for _, part := range strings.Split(header, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch k {
		case "t":
			ts = v
		case "v1":
			sigs = append(sigs, v)
		}
	}
	t, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || math.Abs(float64(now.Unix()-t)) > 300 || secret == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	want := hex.EncodeToString(mac.Sum(nil))
	for _, s := range sigs {
		if hmac.Equal([]byte(s), []byte(want)) {
			return true
		}
	}
	return false
}

func (a *API) stripeWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		fail(w, http.StatusBadRequest, "bad body")
		return
	}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT webhook_secret FROM payment_methods WHERE provider='stripe' AND webhook_secret<>''`)
	if err != nil {
		serverError(w, err)
		return
	}
	valid := false
	for rows.Next() {
		var s string
		rows.Scan(&s)
		if verifyStripe(r.Header.Get("Stripe-Signature"), body, s, time.Now()) {
			valid = true
		}
	}
	rows.Close()
	if !valid {
		fail(w, http.StatusBadRequest, "bad signature")
		return
	}
	var ev struct {
		Type string `json:"type"`
		Data struct {
			Object struct {
				ID            string `json:"id"`
				Ref           string `json:"client_reference_id"`
				PaymentStatus string `json:"payment_status"`
				AmountTotal   int64  `json:"amount_total"`
				Currency      string `json:"currency"`
			} `json:"object"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &ev) != nil {
		fail(w, http.StatusBadRequest, "bad event")
		return
	}
	o := ev.Data.Object
	if (ev.Type == "checkout.session.completed" || ev.Type == "checkout.session.async_payment_succeeded") && o.PaymentStatus == "paid" {
		pid, _ := strconv.ParseInt(o.Ref, 10, 64)
		var ref sql.NullString
		var amt, fee, status, cur string
		err := a.DB.QueryRowContext(r.Context(), `SELECT p.provider_ref, p.amount, p.fee, p.status, COALESCE(c.currency,'') FROM payments p
			LEFT JOIN customers c ON c.id=p.customer_id WHERE p.id=? AND p.provider='stripe'`, pid).Scan(&ref, &amt, &fee, &status, &cur)
		cur = strings.ToUpper(strings.TrimSpace(cur)) // older versions let staff type "usd"
		got := strings.ToUpper(o.Currency)
		if got == "" {
			got = cur
		}
		a1, _ := money.Parse(amt)
		f1, _ := money.Parse(fee)
		switch {
		case err != nil || ref.String != o.ID:
			log.Printf("stripe webhook: session %s does not match payment %d", o.ID, pid)
		case o.AmountTotal != currency.StripeUnits(a1+f1, got):
			log.Printf("stripe webhook: payment %d paid %d %s units, expected %d", pid, o.AmountTotal, got, currency.StripeUnits(a1+f1, got))
		case cur != "" && got != cur: // the customer's currency changed while the payment page was open
			if status != "paid" {
				a.wrongCurrency(r.Context(), pid, "Stripe", got, cur)
			}
		default:
			err := a.settlePayment(r.Context(), pid, o.ID, "stripe")
			if errors.Is(err, errCustomerGone) {
				// paid, but there is no account left: staff refund it at Stripe, and Stripe need not ask again
				a.DB.ExecContext(r.Context(), `UPDATE payments SET note='Paid at Stripe after the customer was deleted. Refund it there.' WHERE id=?`, pid)
				a.sysEvent(r.Context(), "warning", "payments", fmt.Sprintf("Stripe payment #%d was paid after the customer was deleted. Refund it at Stripe.", pid))
				err = nil
			}
			if err != nil && !errors.Is(err, errAlreadyPaid) {
				log.Printf("stripe webhook: settle %d: %v", pid, err)
				serverError(w, err) // Stripe retries on 5xx
				return
			}
		}
	}
	ok(w, map[string]bool{"received": true})
}

// wrongCurrency keeps a payment that arrived in another currency than the customer's account has now out of the
// balance, and tells staff: 100 USD must not become 100 of something else.
func (a *API) wrongCurrency(ctx context.Context, pid int64, provider, got, want string) {
	note := fmt.Sprintf("Paid at %s in %s, but the account is in %s now. Credit it by hand or refund it there.", provider, got, want)
	a.DB.ExecContext(ctx, `UPDATE payments SET note=? WHERE id=?`, note, pid)
	a.sysEvent(ctx, "warning", "payments", fmt.Sprintf("Payment #%d: %s", pid, note))
}

// ---------------------------------------------------------------- PayPal (Orders v2)

func (a *API) paypalBase(m payMethod) string {
	if a.PayPalAPI != "" {
		return a.PayPalAPI
	}
	if m.Sandbox {
		return "https://api-m.sandbox.paypal.com"
	}
	return "https://api-m.paypal.com"
}

func (a *API) paypalToken(ctx context.Context, m payMethod) (string, error) {
	req, _ := http.NewRequestWithContext(ctx, "POST", a.paypalBase(m)+"/v1/oauth2/token", strings.NewReader("grant_type=client_credentials"))
	req.SetBasicAuth(m.Public, m.Secret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := payClient.Do(req)
	if err != nil {
		return "", errors.New("could not reach PayPal")
	}
	defer res.Body.Close()
	var out struct {
		Token string `json:"access_token"`
	}
	json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out)
	if res.StatusCode != 200 || out.Token == "" {
		return "", fmt.Errorf("PayPal refused the client ID and secret (%d)", res.StatusCode)
	}
	return out.Token, nil
}

func (a *API) paypalCall(ctx context.Context, m payMethod, path string, payload any, out any) (int, error) {
	tok, err := a.paypalToken(ctx, m)
	if err != nil {
		return 0, err
	}
	var body io.Reader = http.NoBody
	if payload != nil {
		b, _ := json.Marshal(payload)
		body = bytes.NewReader(b)
	}
	req, _ := http.NewRequestWithContext(ctx, "POST", a.paypalBase(m)+path, body)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	res, err := payClient.Do(req)
	if err != nil {
		return 0, errors.New("could not reach PayPal")
	}
	defer res.Body.Close()
	return res.StatusCode, json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out)
}

func (a *API) paypalOrder(r *http.Request, m payMethod, pid int64, total money.Micro, cur string) (string, string, error) {
	base := a.baseURL(r)
	pidS := strconv.FormatInt(pid, 10)
	payload := map[string]any{
		"intent": "CAPTURE",
		"purchase_units": []map[string]any{{
			"reference_id": pidS, "custom_id": pidS, "description": "Account top-up",
			"amount": map[string]string{"currency_code": strings.ToUpper(cur), "value": currency.PayPalAmount(total, strings.ToUpper(cur))},
		}},
		"application_context": map[string]string{"return_url": base + "/api/pay/paypal/return", "cancel_url": base + "/portal#topup",
			"user_action": "PAY_NOW", "shipping_preference": "NO_SHIPPING"},
	}
	var out struct {
		ID    string `json:"id"`
		Links []struct {
			Rel  string `json:"rel"`
			Href string `json:"href"`
		} `json:"links"`
	}
	code, err := a.paypalCall(r.Context(), m, "/v2/checkout/orders", payload, &out)
	if err != nil {
		return "", "", err
	}
	if code != 200 && code != 201 {
		return "", "", fmt.Errorf("PayPal order refused (%d)", code)
	}
	for _, l := range out.Links {
		if l.Rel == "approve" || l.Rel == "payer-action" {
			return l.Href, out.ID, nil
		}
	}
	return "", "", errors.New("PayPal gave no approval link")
}

// paypalReturn is where PayPal sends the customer after they approve: capture, then credit.
func (a *API) paypalReturn(w http.ResponseWriter, r *http.Request) {
	order := r.URL.Query().Get("token")
	back := a.baseURL(r) + "/portal#payments"
	var pid, mid, cid int64
	var amt, fee, status, note string
	err := a.DB.QueryRowContext(r.Context(), `SELECT id, payment_method_id, customer_id, amount, fee, status, COALESCE(note,'') FROM payments WHERE provider='paypal' AND provider_ref=?`, order).
		Scan(&pid, &mid, &cid, &amt, &fee, &status, &note)
	// PayPal takes the money at the capture below: not when the customer is deleted meanwhile
	if err != nil || order == "" || (status != "paid" && isDeletedCustomer(r.Context(), a.DB, cid)) {
		http.Redirect(w, r, back+"?paid=0", http.StatusSeeOther)
		return
	}
	if status == "paid" {
		http.Redirect(w, r, back+"?paid=1", http.StatusSeeOther)
		return
	}
	if status == "pending" && strings.HasPrefix(note, "Paid at PayPal in ") { // wrongCurrency: the money was taken already
		http.Redirect(w, r, back+"?paid=review", http.StatusSeeOther)
		return
	}
	m, err := a.method(r.Context(), mid)
	if err != nil {
		http.Redirect(w, r, back+"?paid=0", http.StatusSeeOther)
		return
	}
	var out struct {
		Status        string `json:"status"`
		PurchaseUnits []struct {
			Payments struct {
				Captures []struct {
					ID     string `json:"id"`
					Status string `json:"status"`
					Amount struct {
						Value    string `json:"value"`
						Currency string `json:"currency_code"`
					} `json:"amount"`
				} `json:"captures"`
			} `json:"payments"`
		} `json:"purchase_units"`
	}
	code, err := a.paypalCall(r.Context(), m, "/v2/checkout/orders/"+url.PathEscape(order)+"/capture", nil, &out)
	a1, _ := money.Parse(amt)
	f1, _ := money.Parse(fee)
	paid, review := false, false
	if err == nil && (code == 200 || code == 201) && out.Status == "COMPLETED" && len(out.PurchaseUnits) > 0 && len(out.PurchaseUnits[0].Payments.Captures) > 0 {
		c := out.PurchaseUnits[0].Payments.Captures[0]
		got, _ := money.Parse(c.Amount.Value)
		var cur string
		a.DB.QueryRowContext(r.Context(), `SELECT currency FROM customers WHERE id=?`, cid).Scan(&cur)
		cur = strings.ToUpper(strings.TrimSpace(cur))
		in := strings.ToUpper(c.Amount.Currency)
		if in == "" {
			in = cur
		}
		want, _ := money.Parse(currency.PayPalAmount(a1+f1, in))
		if c.Status == "COMPLETED" && got == want && cur != "" && in != cur {
			a.wrongCurrency(r.Context(), pid, "PayPal", in, cur)
			review = true
		} else if c.Status == "COMPLETED" && got == want {
			if err := a.settlePayment(r.Context(), pid, order, "paypal"); err == nil || errors.Is(err, errAlreadyPaid) {
				paid = true
			}
		} else {
			log.Printf("paypal: payment %d capture %s status %s amount %s, expected %s", pid, c.ID, c.Status, c.Amount.Value, want)
		}
	} else {
		log.Printf("paypal: capture of order for payment %d failed (%d): %v", pid, code, err)
	}
	if paid {
		http.Redirect(w, r, back+"?paid=1", http.StatusSeeOther)
		return
	}
	if review {
		http.Redirect(w, r, back+"?paid=review", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, back+"?paid=0", http.StatusSeeOther)
}

// customerReason is the part of a call's reason a customer may read. Routing notes
// (carriers, route groups, skips) stay with staff: the customer sees a plain line.
func customerReason(disp, reason string) string {
	switch disp {
	case "NO CREDIT", "BLOCKED":
		return reason
	case "NO ROUTE":
		l := strings.ToLower(reason)
		if strings.Contains(l, "carrier") || strings.Contains(l, "route group") {
			return "No route is available for this number right now. Try again later or contact support."
		}
		return reason
	}
	return ""
}
