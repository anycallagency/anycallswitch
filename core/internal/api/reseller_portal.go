package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"anycall-switch/internal/clock"
	"anycall-switch/internal/currency"
	"anycall-switch/internal/money"
	"anycall-switch/internal/pjsip"
	"anycall-switch/internal/store"
)

// The reseller portal lives on the same address as the panel, under /reseller.
// A reseller signs in with the username (or email) and password staff set.

const resellerCookie = "acs_reseller"

type resellerCtxKey int

const resellerKey resellerCtxKey = 1

func resellerID(r *http.Request) int64 {
	id, _ := r.Context().Value(resellerKey).(int64)
	return id
}

func (a *API) resellerPortalRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/reseller/login", a.resellerLogin)
	mux.HandleFunc("POST /api/reseller/logout", a.resellerLogout)
	mux.HandleFunc("GET /api/reseller/brand", a.resellerBrandPublic)
	p := a.resellerGuard
	mux.HandleFunc("GET /api/reseller/me", p(a.resellerMe))
	mux.HandleFunc("GET /api/reseller/dashboard", p(a.resellerDashboard))
	mux.HandleFunc("GET /api/reseller/customers", p(a.rpCustomers))
	mux.HandleFunc("POST /api/reseller/customers", p(a.rpCustomerCreate))
	mux.HandleFunc("GET /api/reseller/customers/{id}", p(a.rpCustomerGet))
	mux.HandleFunc("PATCH /api/reseller/customers/{id}", p(a.rpCustomerUpdate))
	mux.HandleFunc("POST /api/reseller/customers/{id}/portal", p(a.rpCustomerPortal))
	mux.HandleFunc("GET /api/reseller/sip-accounts", p(a.rpSIP))
	mux.HandleFunc("POST /api/reseller/sip-accounts", p(a.rpSIPCreate))
	mux.HandleFunc("PATCH /api/reseller/sip-accounts/{id}", p(a.rpSIPUpdate))
	mux.HandleFunc("DELETE /api/reseller/sip-accounts/{id}", p(a.rpSIPDelete))
	mux.HandleFunc("GET /api/reseller/live", p(a.rpLive))
	mux.HandleFunc("GET /api/reseller/recharge", p(a.rpRecharge))
	mux.HandleFunc("POST /api/reseller/recharge", p(a.rpRechargeCreate))
	mux.HandleFunc("GET /api/reseller/refill", p(a.rpRefill))
	mux.HandleFunc("POST /api/reseller/refill", p(a.rpRefillCreate))
	mux.HandleFunc("GET /api/reseller/transactions", p(a.rpTransactions))
	mux.HandleFunc("GET /api/reseller/buy-rates", p(a.rpBuyRates))
	mux.HandleFunc("GET /api/reseller/plans", p(a.rpPlans))
	mux.HandleFunc("POST /api/reseller/plans", p(a.rpPlanCreate))
	mux.HandleFunc("PATCH /api/reseller/plans/{id}", p(a.rpPlanUpdate))
	mux.HandleFunc("DELETE /api/reseller/plans/{id}", p(a.rpPlanDelete))
	mux.HandleFunc("POST /api/reseller/plans/{id}/sync", p(a.rpPlanSync))
	mux.HandleFunc("POST /api/reseller/plans/{id}/apply", p(a.rpPlanApply))
	mux.HandleFunc("GET /api/reseller/plans/{id}/rates", p(a.rpPlanRates))
	mux.HandleFunc("PATCH /api/reseller/plans/{id}/rates/{rid}", p(a.rpPlanRateUpdate))
	mux.HandleFunc("GET /api/reseller/simulate", p(a.rpSimulate))
	mux.HandleFunc("GET /api/reseller/summary", p(a.rpSummary))
	mux.HandleFunc("GET /api/reseller/cdrs", p(a.rpCDRs))
	mux.HandleFunc("GET /api/reseller/branding", p(a.rpBranding))
	mux.HandleFunc("PUT /api/reseller/branding", p(a.rpBrandingSave))
	mux.HandleFunc("GET /api/reseller/domain", p(a.rpDomain))
	mux.HandleFunc("PUT /api/reseller/domain", p(a.rpDomainSave))
	mux.HandleFunc("POST /api/reseller/domain/check", p(a.rpDomainCheck))
	mux.HandleFunc("DELETE /api/reseller/domain", p(a.rpDomainRemove))
	mux.HandleFunc("POST /api/reseller/password", p(a.rpPassword))
	mux.HandleFunc("GET /api/reseller/sessions", p(a.rpSessions))
	mux.HandleFunc("DELETE /api/reseller/sessions", p(a.rpSessionsEnd))
}

func (a *API) resellerGuard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(resellerCookie)
		if err != nil {
			fail(w, http.StatusUnauthorized, "Please sign in.")
			return
		}
		var id int64
		var seen time.Time
		h := hashToken(c.Value)
		err = a.DB.QueryRowContext(r.Context(), `SELECT r.id, s.last_seen_at FROM reseller_sessions s JOIN resellers r ON r.id=s.reseller_id
			WHERE s.token_hash=? AND s.expires_at > UTC_TIMESTAMP() AND r.status='active'`, h).Scan(&id, &seen)
		if err != nil {
			fail(w, http.StatusUnauthorized, "Your session ended. Please sign in again.")
			return
		}
		if time.Since(seen) > time.Minute {
			a.DB.ExecContext(r.Context(), `UPDATE reseller_sessions SET last_seen_at=UTC_TIMESTAMP(), ip=? WHERE token_hash=?`, clientIP(r), h)
		}
		if r.Method != http.MethodGet && r.ContentLength != 0 && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			fail(w, http.StatusUnsupportedMediaType, "Send JSON.")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), resellerKey, id)))
	}
}

func (a *API) resellerLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if a.portalLim.blocked(ip) {
		fail(w, http.StatusTooManyRequests, "Too many failed sign-ins. Wait 15 minutes and try again.")
		return
	}
	var in struct {
		Username string `json:"username"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	login := strings.TrimSpace(in.Username)
	if login == "" {
		login = strings.TrimSpace(in.Email)
	}
	var id int64
	var hash, status, name string
	err := a.DB.QueryRowContext(r.Context(), `SELECT id, password_hash, status, name FROM resellers WHERE (username=? OR email=?) AND ?<>''`,
		login, login, login).Scan(&id, &hash, &status, &name)
	if err != nil || hash == "" || bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil {
		if err != nil || hash == "" {
			bcrypt.CompareHashAndPassword(a.dummyHash, []byte(in.Password))
		}
		a.portalLim.fail(ip)
		a.audit(r, nil, "reseller_login_failed", trimTo(login, 120), "")
		a.noteLogin(r, "reseller", 0, trimTo(login, 120), false)
		fail(w, http.StatusUnauthorized, "Wrong username or password.")
		return
	}
	if status != "active" {
		a.noteLogin(r, "reseller", id, trimTo(login, 120), false)
		fail(w, http.StatusForbidden, "This reseller account is "+status+". Contact your provider.")
		return
	}
	a.portalLim.clear(ip)
	token := newToken()
	if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO reseller_sessions (token_hash, reseller_id, ip, user_agent, expires_at) VALUES (?,?,?,?,?)`,
		hashToken(token), id, ip, trimTo(r.UserAgent(), 200), time.Now().UTC().Add(sessionTTL)); err != nil {
		serverError(w, err)
		return
	}
	a.DB.ExecContext(r.Context(), `UPDATE resellers SET last_login_at=UTC_TIMESTAMP() WHERE id=?`, id)
	http.SetCookie(w, &http.Cookie{Name: resellerCookie, Value: token, Path: "/", HttpOnly: true, Secure: isHTTPS(r),
		SameSite: http.SameSiteStrictMode, MaxAge: int(sessionTTL.Seconds())})
	a.audit(r, nil, "reseller_login", fmt.Sprintf("reseller #%d", id), name)
	a.noteLogin(r, "reseller", id, trimTo(login, 120), true)
	a.resellerMe(w, r.WithContext(context.WithValue(r.Context(), resellerKey, id)))
}

func (a *API) resellerLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(resellerCookie); err == nil {
		a.DB.ExecContext(r.Context(), `DELETE FROM reseller_sessions WHERE token_hash=?`, hashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: resellerCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	ok(w, map[string]bool{"ok": true})
}

func (a *API) resellerMe(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	row, err := cliRow(ctx, a.DB, `SELECT r.id, r.name, r.slug, r.username, r.email, r.status, r.balance, r.credit_limit, r.currency,
		r.buy_plan_id, p.name AS buy_plan, r.total_funded, r.refilled_total, r.refill_factor, r.max_customers, r.numbers_enabled,
		r.brand_name, r.page_title, r.primary_color, r.accent_color, r.logo, r.support_email, r.support_phone, r.custom_domain, r.domain_status,
		(SELECT COUNT(*) FROM customers c WHERE c.reseller_id=r.id) AS customers
		FROM resellers r LEFT JOIN rate_plans p ON p.id=r.buy_plan_id WHERE r.id=?`, resellerID(r))
	if err != nil || row == nil {
		fail(w, http.StatusUnauthorized, "Please sign in.")
		return
	}
	factor := refillFactor(ctx, a.DB, row["refill_factor"])
	room, limit, unlimited := cliRefillRoom(factor, cliMoney(row["total_funded"]), cliMoney(row["refilled_total"]))
	row["refill"] = map[string]any{"factor": factor, "limit": limit.String(), "room": room.String(), "unlimited": unlimited}
	ok(w, row)
}

// resellerBrandPublic gives the sign-in page its look: the branding of the reseller
// whose connected custom domain this request came in on, else the platform name.
func (a *API) resellerBrandPublic(w http.ResponseWriter, r *http.Request) {
	host, _, _ := strings.Cut(strings.ToLower(r.Host), ":")
	row, _ := cliRow(r.Context(), a.DB, `SELECT brand_name, page_title, primary_color, accent_color, logo, support_email, support_phone
		FROM resellers WHERE custom_domain=? AND domain_status='active' AND status='active'`, host)
	if row == nil {
		set, _ := store.Settings(r.Context(), a.DB)
		row = map[string]any{"brand_name": set["company_name"], "page_title": "", "primary_color": "", "accent_color": "", "logo": nil,
			"support_email": "", "support_phone": "", "default": true}
	}
	row["timezone"] = clock.Name()
	row["currency"] = currency.Code()
	ok(w, row)
}

// ---------------------------------------------------------------- dashboard

func (a *API) resellerDashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := resellerID(r)
	now := time.Now().UTC()
	today, first := clock.DayStart(now, 0), clock.DayStart(now, -13)
	month := now.AddDate(0, 0, -30)
	out := map[string]any{}
	out["wallet"], _ = cliRow(ctx, a.DB, `SELECT balance, credit_limit, currency, total_funded FROM resellers WHERE id=?`, id)
	out["clients"], _ = cliRow(ctx, a.DB, `SELECT COUNT(*) AS total, COALESCE(SUM(status='active'),0) AS active,
		COALESCE(SUM(balance),0) AS balance FROM customers WHERE reseller_id=?`, id)
	out["sip"], _ = cliRow(ctx, a.DB, `SELECT COUNT(*) AS total, COALESCE(SUM(s.status='active'),0) AS active FROM sip_accounts s
		JOIN customers c ON c.id=s.customer_id WHERE c.reseller_id=?`, id)
	call := `SELECT COUNT(*) AS attempts, COALESCE(SUM(d.disposition='ANSWERED'),0) AS answered,
		COALESCE(SUM(d.disposition NOT IN ('ANSWERED','BLOCKED','ON-NET')),0) AS failed, COALESCE(SUM(d.disposition='BLOCKED'),0) AS blocked,
		COALESCE(SUM(d.billsec),0) AS seconds FROM cdrs d WHERE d.started_at>=?
		AND d.customer_id IN (` + withDeleted(`reseller_id=?`) + `)`
	out["today"], _ = cliRow(ctx, a.DB, call, today, id, id)
	m, _ := cliRow(ctx, a.DB, call, month, id, id)
	mon, _ := cliRow(ctx, a.DB, `SELECT COALESCE(SUM(charge),0) AS revenue, COALESCE(SUM(cost),0) AS cost, COALESCE(SUM(charge-cost),0) AS margin
		FROM reseller_charges WHERE reseller_id=? AND started_at>=?`, id, month)
	if m != nil {
		for k, v := range mon {
			m[k] = v
		}
	}
	out["month"] = m
	out["series"], _ = cliRows(ctx, a.DB, `SELECT DATE(`+clock.SQLLocal("started_at", first, now)+`) AS day, COUNT(*) AS calls, COALESCE(SUM(billsec),0) AS seconds,
		COALESCE(SUM(charge),0) AS revenue, COALESCE(SUM(cost),0) AS cost FROM reseller_charges
		WHERE reseller_id=? AND started_at >= ? GROUP BY day ORDER BY day`, id, first)
	out["top"], _ = cliRows(ctx, a.DB, `SELECT x.customer_id AS id, `+custNameSQL("c", "x.customer_id")+` AS name, COUNT(*) AS calls, COALESCE(SUM(x.charge),0) AS revenue, COALESCE(SUM(x.charge-x.cost),0) AS margin
		FROM reseller_charges x LEFT JOIN customers c ON c.id=x.customer_id WHERE x.reseller_id=? AND x.started_at>=?
		GROUP BY x.customer_id ORDER BY revenue DESC LIMIT 5`, id, month)
	out["live"] = len(a.rpLiveRows(ctx, id))
	ok(w, out)
}

// ---------------------------------------------------------------- customers

// rpOwnsCustomer says whether a customer belongs to the signed-in reseller.
func (a *API) rpOwnsCustomer(ctx context.Context, resID, custID int64) bool {
	var n int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM customers WHERE id=? AND reseller_id=?`, custID, resID).Scan(&n)
	return n > 0
}

// rpPlanRate maps one of the reseller's own plans to its rate plan id.
func (a *API) rpPlanRate(ctx context.Context, resID, planID int64) (int64, string, error) {
	var rp int64
	var status string
	err := a.DB.QueryRowContext(ctx, `SELECT rate_plan_id, status FROM reseller_plans WHERE id=? AND reseller_id=?`, planID, resID).Scan(&rp, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", badInput("Pick one of your plans (My Plans).")
	}
	return rp, status, err
}

const rpCustomerCols = `c.id, c.name, c.email, c.company, c.phone, c.country, c.billing, c.balance, c.credit_limit, c.currency,
	c.max_channels, c.cps_limit, c.max_sip_accounts, c.status, c.portal_enabled, c.created_at,
	x.id AS plan_id, x.name AS plan, (SELECT COUNT(*) FROM sip_accounts s WHERE s.customer_id=c.id) AS sip_count`

func (a *API) rpCustomers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	where, args := "c.reseller_id=?", []any{resellerID(r)}
	q := r.URL.Query()
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		like := "%" + s + "%"
		where, args = where+" AND (c.name LIKE ? OR c.email LIKE ? OR c.company LIKE ? OR c.phone LIKE ?)", append(args, like, like, like, like)
	}
	switch q.Get("filter") {
	case "active":
		where += " AND c.status='active'"
	case "disabled":
		where += " AND c.status<>'active'"
	case "no_portal":
		where += " AND c.portal_enabled=0"
	}
	rows, err := cliRows(ctx, a.DB, `SELECT `+rpCustomerCols+` FROM customers c LEFT JOIN reseller_plans x ON x.rate_plan_id=c.rate_plan_id
		WHERE `+where+` ORDER BY c.name LIMIT 2000`, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	tiles, _ := cliRow(ctx, a.DB, `SELECT COALESCE(SUM(status='active'),0) AS active, COALESCE(SUM(status<>'active'),0) AS disabled,
		COALESCE(SUM(CASE WHEN billing='prepaid' THEN balance ELSE 0 END),0) AS prepaid_balance,
		COALESCE(SUM(CASE WHEN billing='postpaid' THEN credit_limit ELSE 0 END),0) AS postpaid_exposure
		FROM customers WHERE reseller_id=?`, resellerID(r))
	ok(w, map[string]any{"rows": rows, "tiles": tiles})
}

func (a *API) rpCustomerGet(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	row, err := cliRow(r.Context(), a.DB, `SELECT `+rpCustomerCols+` FROM customers c LEFT JOIN reseller_plans x ON x.rate_plan_id=c.rate_plan_id
		WHERE c.id=? AND c.reseller_id=?`, id, resellerID(r))
	if err != nil {
		serverError(w, err)
		return
	}
	if row == nil {
		fail(w, http.StatusNotFound, "Customer not found.")
		return
	}
	row["sip_accounts"], _ = cliRows(r.Context(), a.DB, `SELECT id, username, auth_type, callerid, max_channels, status FROM sip_accounts WHERE customer_id=? ORDER BY username`, id)
	row["ledger"], _ = cliRows(r.Context(), a.DB, `SELECT id, kind, amount, balance_after, note, created_at FROM ledger WHERE customer_id=? ORDER BY id DESC LIMIT 50`, id)
	ok(w, row)
}

type rpCustomerInput struct {
	Name           *string `json:"name"`
	Email          *string `json:"email"`
	Company        *string `json:"company"`
	Phone          *string `json:"phone"`
	Country        *string `json:"country"`
	Billing        *string `json:"billing"`
	CreditLimit    *string `json:"credit_limit"`
	PlanID         *int64  `json:"plan_id"`
	MaxChannels    *int    `json:"max_channels"`
	CPSLimit       *int    `json:"cps_limit"`
	MaxSIPAccounts *int    `json:"max_sip_accounts"`
	Status         *string `json:"status"`
	PortalPassword string  `json:"portal_password"`
}

func (a *API) rpCustomerValues(ctx context.Context, resID, id int64, in rpCustomerInput) (map[string]any, error) {
	v := map[string]any{}
	str := func(col string, p *string, max int, required bool) error {
		if p == nil {
			return nil
		}
		s := strings.TrimSpace(*p)
		if required && s == "" {
			return badInput("%s is required.", label(col))
		}
		if len(s) > max {
			return badInput("%s may have at most %d characters.", label(col), max)
		}
		v[col] = s
		return nil
	}
	for _, f := range []struct {
		col      string
		p        *string
		max      int
		required bool
	}{{"name", in.Name, 120, true}, {"company", in.Company, 160, false}, {"phone", in.Phone, 40, false}, {"country", in.Country, 80, false}} {
		if err := str(f.col, f.p, f.max, f.required); err != nil {
			return nil, err
		}
	}
	if in.Email != nil {
		e := strings.TrimSpace(*in.Email)
		if e != "" && !strings.Contains(e, "@") {
			return nil, badInput("Email must be an address like name@example.com.")
		}
		if e != "" {
			var n int
			a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM customers WHERE email=? AND id<>?`, e, id).Scan(&n)
			if n > 0 {
				return nil, badInput("Another account already uses this email. Emails sign customers in, so each must be different.")
			}
		}
		v["email"] = e
	}
	if in.Billing != nil {
		if *in.Billing != "prepaid" && *in.Billing != "postpaid" {
			return nil, badInput("Billing must be prepaid or postpaid.")
		}
		v["billing"] = *in.Billing
	}
	if in.CreditLimit != nil {
		m, err := money.Parse(orZero(strings.TrimSpace(*in.CreditLimit)))
		if err != nil || m < 0 {
			return nil, badInput("Credit limit must be an amount of 0 or more.")
		}
		v["credit_limit"] = m.String()
	}
	if in.PlanID != nil {
		if *in.PlanID == 0 {
			v["rate_plan_id"] = nil
		} else {
			rp, status, err := a.rpPlanRate(ctx, resID, *in.PlanID)
			if err != nil {
				return nil, err
			}
			if status != "active" {
				return nil, badInput("That plan is disabled. Enable it under My Plans first.")
			}
			v["rate_plan_id"] = rp
		}
	}
	for col, p := range map[string]*int{"max_channels": in.MaxChannels, "cps_limit": in.CPSLimit, "max_sip_accounts": in.MaxSIPAccounts} {
		if p != nil {
			if *p < 0 || *p > 100000 {
				return nil, badInput("%s must be 0 (no limit) or more.", label(col))
			}
			v[col] = *p
		}
	}
	if in.Status != nil {
		if *in.Status != "active" && *in.Status != "suspended" {
			return nil, badInput("Status must be active or suspended.")
		}
		v["status"] = *in.Status
	}
	return v, nil
}

func (a *API) rpCustomerCreate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	resID := resellerID(r)
	var in rpCustomerInput
	if !readJSON(w, r, &in) {
		return
	}
	if in.Name == nil {
		fail(w, http.StatusBadRequest, "Name is required.")
		return
	}
	var max, have int
	a.DB.QueryRowContext(ctx, `SELECT max_customers, (SELECT COUNT(*) FROM customers WHERE reseller_id=?) FROM resellers WHERE id=?`, resID, resID).Scan(&max, &have)
	if max > 0 && have >= max {
		fail(w, http.StatusBadRequest, fmt.Sprintf("Your account may have at most %d customers. Ask your provider to raise the limit.", max))
		return
	}
	v, err := a.rpCustomerValues(ctx, resID, 0, in)
	if err != nil {
		a.writeError(w, err)
		return
	}
	if in.PortalPassword != "" {
		if e, _ := v["email"].(string); e == "" {
			fail(w, http.StatusBadRequest, "Add the customer's email first: it is their portal sign-in name.")
			return
		}
		if len(in.PortalPassword) < minPasswordLen {
			fail(w, http.StatusBadRequest, fmt.Sprintf("Use at least %d characters for the portal password.", minPasswordLen))
			return
		}
		hash, _ := bcrypt.GenerateFromPassword([]byte(in.PortalPassword), 12)
		v["portal_password_hash"], v["portal_enabled"] = string(hash), true
	}
	var cur string
	a.DB.QueryRowContext(ctx, `SELECT currency FROM resellers WHERE id=?`, resID).Scan(&cur)
	v["reseller_id"], v["currency"] = resID, cur
	cols, ph, args := []string{}, []string{}, []any{}
	for k, val := range v {
		cols, ph, args = append(cols, quoteCol(k)), append(ph, "?"), append(args, val)
	}
	res, err := a.DB.ExecContext(ctx, `INSERT INTO customers (`+strings.Join(cols, ",")+`) VALUES (`+strings.Join(ph, ",")+`)`, args...)
	if err != nil {
		dbError(w, err)
		return
	}
	id, _ := res.LastInsertId()
	pjsip.SyncCustomer(ctx, a.DB, id)
	a.audit(r, nil, "reseller_customer_create", fmt.Sprintf("customer #%d", id), fmt.Sprintf("reseller #%d", resID))
	ok(w, map[string]any{"id": id})
}

func (a *API) rpCustomerUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	resID := resellerID(r)
	if !a.rpOwnsCustomer(ctx, resID, id) {
		fail(w, http.StatusNotFound, "Customer not found.")
		return
	}
	var in rpCustomerInput
	if !readJSON(w, r, &in) {
		return
	}
	v, err := a.rpCustomerValues(ctx, resID, id, in)
	if err != nil {
		a.writeError(w, err)
		return
	}
	if len(v) == 0 {
		fail(w, http.StatusBadRequest, "Nothing to change.")
		return
	}
	sets, args := []string{}, []any{}
	for k, val := range v {
		sets, args = append(sets, quoteCol(k)+"=?"), append(args, val)
	}
	if _, err := a.DB.ExecContext(ctx, `UPDATE customers SET `+strings.Join(sets, ",")+` WHERE id=? AND reseller_id=?`, append(args, id, resID)...); err != nil {
		dbError(w, err)
		return
	}
	pjsip.SyncCustomer(ctx, a.DB, id) // suspending takes every line off at once
	a.audit(r, nil, "reseller_customer_update", fmt.Sprintf("customer #%d", id), strings.Join(keys(v), ","))
	ok(w, map[string]bool{"ok": true})
}

// rpCustomerPortal turns a customer's portal sign-in on or off and sets its password.
func (a *API) rpCustomerPortal(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	if !a.rpOwnsCustomer(ctx, resellerID(r), id) {
		fail(w, http.StatusNotFound, "Customer not found.")
		return
	}
	var in struct {
		Enabled  bool   `json:"enabled"`
		Password string `json:"password"`
		Generate bool   `json:"generate"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	var email, hash string
	a.DB.QueryRowContext(ctx, `SELECT email, portal_password_hash FROM customers WHERE id=?`, id).Scan(&email, &hash)
	if in.Enabled && email == "" {
		fail(w, http.StatusBadRequest, "Add the customer's email first: it is their portal sign-in name.")
		return
	}
	shown := ""
	if in.Generate {
		in.Password = randomString(14, pwAlphabet)
		shown = in.Password
	}
	if in.Password != "" {
		if len(in.Password) < minPasswordLen {
			fail(w, http.StatusBadRequest, fmt.Sprintf("Use at least %d characters for the portal password.", minPasswordLen))
			return
		}
		h, _ := bcrypt.GenerateFromPassword([]byte(in.Password), 12)
		hash = string(h)
	}
	if in.Enabled && hash == "" {
		fail(w, http.StatusBadRequest, "Set a portal password to turn the sign-in on.")
		return
	}
	a.DB.ExecContext(ctx, `UPDATE customers SET portal_enabled=?, portal_password_hash=? WHERE id=?`, in.Enabled, hash, id)
	if !in.Enabled || in.Password != "" {
		a.DB.ExecContext(ctx, `DELETE FROM portal_sessions WHERE customer_id=?`, id)
		a.DB.ExecContext(ctx, `UPDATE app_sessions SET revoked_at=UTC_TIMESTAMP() WHERE customer_id=? AND revoked_at IS NULL`, id)
	}
	a.audit(r, nil, "reseller_customer_portal", fmt.Sprintf("customer #%d", id), fmt.Sprintf("enabled=%v", in.Enabled))
	ok(w, map[string]any{"ok": true, "password": shown})
}

// ---------------------------------------------------------------- SIP accounts

func (a *API) rpSIP(w http.ResponseWriter, r *http.Request) {
	where, args := "c.reseller_id=?", []any{resellerID(r)}
	q := r.URL.Query()
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		like := "%" + s + "%"
		where, args = where+" AND (s.username LIKE ? OR s.callerid LIKE ? OR c.name LIKE ? OR s.ip_allow LIKE ?)", append(args, like, like, like, like)
	}
	if cid := q.Get("customer_id"); cid != "" {
		where, args = where+" AND s.customer_id=?", append(args, intOf(cid))
	}
	rows, err := cliRows(r.Context(), a.DB, `SELECT s.id, s.customer_id, c.name AS customer, s.username, s.secret, s.auth_type, s.ip_allow, s.callerid,
		s.max_channels, s.codecs, s.status, s.created_at FROM sip_accounts s JOIN customers c ON c.id=s.customer_id
		WHERE `+where+` ORDER BY s.username LIMIT 2000`, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	set, _ := store.Settings(r.Context(), a.DB)
	host := sipPublicHost(r, set)
	var ip int
	for _, row := range rows {
		if row["auth_type"] == "ip" {
			delete(row, "secret")
			ip++
		}
	}
	ok(w, map[string]any{"rows": rows, "server": strings.TrimSuffix(host, "/"), "port": 5060,
		"tiles": map[string]any{"total": len(rows), "ip_peers": ip}})
}

type rpSIPInput struct {
	CustomerID  int64   `json:"customer_id"`
	Username    *string `json:"username"`
	Secret      *string `json:"secret"`
	AuthType    *string `json:"auth_type"`
	IPAllow     *string `json:"ip_allow"`
	CallerID    *string `json:"callerid"`
	MaxChannels *int    `json:"max_channels"`
	Status      *string `json:"status"`
}

func (a *API) rpSIPValues(in rpSIPInput) (map[string]any, error) {
	v := map[string]any{}
	if in.Username != nil {
		if !reUsername.MatchString(*in.Username) {
			return nil, badInput("Username must be 3 to 40 letters, digits, dots, dashes or underscores.")
		}
		if pjsip.ReservedName(*in.Username) {
			return nil, badInput(errSIPReserved)
		}
		v["username"] = *in.Username
	}
	if in.Secret != nil && *in.Secret != "" {
		if len(*in.Secret) < 8 || len(*in.Secret) > 64 {
			return nil, badInput("Use 8 to 64 characters for the SIP password.")
		}
		v["secret"] = *in.Secret
	}
	if in.AuthType != nil {
		if *in.AuthType != "password" && *in.AuthType != "ip" {
			return nil, badInput("Sign-in must be password or ip.")
		}
		v["auth_type"] = *in.AuthType
	}
	if in.IPAllow != nil {
		v["ip_allow"] = trimTo(strings.TrimSpace(*in.IPAllow), 255)
	}
	if in.CallerID != nil {
		c := strings.TrimSpace(*in.CallerID)
		if c != "" && !reNumber.MatchString(c) {
			return nil, badInput("Caller ID must be a phone number of 2 to 20 digits.")
		}
		v["callerid"] = c
	}
	if in.MaxChannels != nil {
		if *in.MaxChannels < 0 {
			return nil, badInput("Calls at once must be 0 (no limit) or more.")
		}
		v["max_channels"] = *in.MaxChannels
	}
	if in.Status != nil {
		if *in.Status != "active" && *in.Status != "disabled" {
			return nil, badInput("Status must be active or disabled.")
		}
		v["status"] = *in.Status
	}
	return v, nil
}

func (a *API) rpSIPCreate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in rpSIPInput
	if !readJSON(w, r, &in) {
		return
	}
	if !a.rpOwnsCustomer(ctx, resellerID(r), in.CustomerID) {
		fail(w, http.StatusBadRequest, "Pick one of your customers.")
		return
	}
	if in.Username == nil {
		fail(w, http.StatusBadRequest, "Username is required.")
		return
	}
	generated := ""
	if in.Secret == nil || *in.Secret == "" {
		s := randomString(16, pwAlphabet)
		in.Secret, generated = &s, s
	}
	v, err := a.rpSIPValues(in)
	if err != nil {
		a.writeError(w, err)
		return
	}
	if v["auth_type"] == "ip" && strings.TrimSpace(fmt.Sprint(v["ip_allow"])) == "" {
		fail(w, http.StatusBadRequest, "An IP-authenticated account needs the address it calls from.")
		return
	}
	var limit, have int
	a.DB.QueryRowContext(ctx, `SELECT max_sip_accounts, (SELECT COUNT(*) FROM sip_accounts WHERE customer_id=?) FROM customers WHERE id=?`, in.CustomerID, in.CustomerID).Scan(&limit, &have)
	if limit > 0 && have >= limit {
		fail(w, http.StatusBadRequest, fmt.Sprintf("This customer may have at most %d SIP accounts.", limit))
		return
	}
	v["customer_id"] = in.CustomerID
	cols, ph, args := []string{}, []string{}, []any{}
	for k, val := range v {
		cols, ph, args = append(cols, quoteCol(k)), append(ph, "?"), append(args, val)
	}
	res, err := a.DB.ExecContext(ctx, `INSERT INTO sip_accounts (`+strings.Join(cols, ",")+`) VALUES (`+strings.Join(ph, ",")+`)`, args...)
	if err != nil {
		dbError(w, err)
		return
	}
	id, _ := res.LastInsertId()
	if err := pjsip.SyncSIPAccount(ctx, a.DB, id, ""); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, nil, "reseller_sip_create", fmt.Sprintf("sip #%d", id), fmt.Sprintf("reseller #%d", resellerID(r)))
	ok(w, map[string]any{"id": id, "secret": generated})
}

// rpSIPOwned returns the username of a SIP account that belongs to one of the reseller's customers.
func (a *API) rpSIPOwned(ctx context.Context, resID, id int64) (string, bool) {
	var user string
	err := a.DB.QueryRowContext(ctx, `SELECT s.username FROM sip_accounts s JOIN customers c ON c.id=s.customer_id WHERE s.id=? AND c.reseller_id=?`, id, resID).Scan(&user)
	return user, err == nil
}

func (a *API) rpSIPUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	oldUser, owned := a.rpSIPOwned(ctx, resellerID(r), id)
	if !owned {
		fail(w, http.StatusNotFound, "SIP account not found.")
		return
	}
	var in rpSIPInput
	if !readJSON(w, r, &in) {
		return
	}
	in.Username = nil // the username is the SIP identity: create a new account instead
	v, err := a.rpSIPValues(in)
	if err != nil {
		a.writeError(w, err)
		return
	}
	if len(v) == 0 {
		fail(w, http.StatusBadRequest, "Nothing to change.")
		return
	}
	sets, args := []string{}, []any{}
	for k, val := range v {
		sets, args = append(sets, quoteCol(k)+"=?"), append(args, val)
	}
	if _, err := a.DB.ExecContext(ctx, `UPDATE sip_accounts SET `+strings.Join(sets, ",")+` WHERE id=?`, append(args, id)...); err != nil {
		dbError(w, err)
		return
	}
	if err := pjsip.SyncSIPAccount(ctx, a.DB, id, oldUser); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, nil, "reseller_sip_update", fmt.Sprintf("sip #%d", id), strings.Join(keys(v), ","))
	ok(w, map[string]bool{"ok": true})
}

func (a *API) rpSIPDelete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	user, owned := a.rpSIPOwned(ctx, resellerID(r), id)
	if !owned {
		fail(w, http.StatusNotFound, "SIP account not found.")
		return
	}
	if _, err := a.DB.ExecContext(ctx, `DELETE FROM sip_accounts WHERE id=?`, id); err != nil {
		dbError(w, err)
		return
	}
	pjsip.RemoveEndpoint(ctx, a.DB, user)
	a.audit(r, nil, "reseller_sip_delete", fmt.Sprintf("sip #%d", id), user)
	ok(w, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- live calls

func (a *API) rpLiveRows(ctx context.Context, resID int64) []map[string]any {
	list := a.Engine.Live()
	out := []map[string]any{}
	if len(list) == 0 {
		return out
	}
	mine := map[int64]bool{}
	ids := make([]any, 0, len(list))
	for _, c := range list {
		ids = append(ids, c.CustomerID)
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT id FROM customers WHERE reseller_id=? AND id IN (?`+strings.Repeat(",?", len(ids)-1)+`)`, append([]any{resID}, ids...)...)
	if err != nil {
		return out
	}
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			mine[id] = true
		}
	}
	rows.Close()
	for _, c := range list {
		if !mine[c.CustomerID] {
			continue
		}
		// the carrier leg is not shown to resellers
		out = append(out, map[string]any{"id": c.ID, "customer_id": c.CustomerID, "customer": c.Customer, "sip_account": c.SIPAccount,
			"src": c.Src, "dst": c.Dst, "sell_rate": c.SellRate, "max_seconds": c.MaxSeconds, "started_at": c.StartedAt,
			"seconds": int(time.Since(c.StartedAt).Seconds())})
	}
	return out
}

func (a *API) rpLive(w http.ResponseWriter, r *http.Request) {
	rows := a.rpLiveRows(r.Context(), resellerID(r))
	custs := map[any]bool{}
	for _, row := range rows {
		custs[row["customer_id"]] = true
	}
	ok(w, map[string]any{"rows": rows, "tiles": map[string]any{"active": len(rows), "customers": len(custs)}})
}

// ---------------------------------------------------------------- security

func (a *API) rpPassword(w http.ResponseWriter, r *http.Request) {
	var in struct{ Current, New string }
	if !readJSON(w, r, &in) {
		return
	}
	id := resellerID(r)
	var hash string
	a.DB.QueryRowContext(r.Context(), `SELECT password_hash FROM resellers WHERE id=?`, id).Scan(&hash)
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Current)) != nil {
		fail(w, http.StatusBadRequest, "Your current password is not right.")
		return
	}
	if len(in.New) < minPasswordLen || in.New == in.Current {
		fail(w, http.StatusBadRequest, fmt.Sprintf("Use at least %d characters, different from the current password.", minPasswordLen))
		return
	}
	nh, _ := bcrypt.GenerateFromPassword([]byte(in.New), 12)
	a.DB.ExecContext(r.Context(), `UPDATE resellers SET password_hash=?, must_change=0 WHERE id=?`, string(nh), id)
	if c, err := r.Cookie(resellerCookie); err == nil {
		a.DB.ExecContext(r.Context(), `DELETE FROM reseller_sessions WHERE reseller_id=? AND token_hash<>?`, id, hashToken(c.Value))
	}
	a.audit(r, nil, "reseller_password_change", fmt.Sprintf("reseller #%d", id), "")
	ok(w, map[string]bool{"ok": true})
}

func (a *API) rpSessions(w http.ResponseWriter, r *http.Request) {
	cur := ""
	if c, err := r.Cookie(resellerCookie); err == nil {
		cur = hashToken(c.Value)
	}
	rows, err := cliRows(r.Context(), a.DB, `SELECT LEFT(token_hash,16) AS id, token_hash=? AS current, ip, user_agent, created_at, last_seen_at, expires_at
		FROM reseller_sessions WHERE reseller_id=? AND expires_at > UTC_TIMESTAMP() ORDER BY last_seen_at DESC`, cur, resellerID(r))
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows})
}

// rpSessionsEnd signs out one session (?id=) or every other session.
func (a *API) rpSessionsEnd(w http.ResponseWriter, r *http.Request) {
	cur := ""
	if c, err := r.Cookie(resellerCookie); err == nil {
		cur = hashToken(c.Value)
	}
	id := resellerID(r)
	var res sql.Result
	var err error
	if sid := r.URL.Query().Get("id"); len(sid) == 16 {
		res, err = a.DB.ExecContext(r.Context(), `DELETE FROM reseller_sessions WHERE reseller_id=? AND LEFT(token_hash,16)=? AND token_hash<>?`, id, sid, cur)
	} else {
		res, err = a.DB.ExecContext(r.Context(), `DELETE FROM reseller_sessions WHERE reseller_id=? AND token_hash<>?`, id, cur)
	}
	if err != nil {
		serverError(w, err)
		return
	}
	n, _ := res.RowsAffected()
	ok(w, map[string]any{"ok": true, "ended": n})
}
