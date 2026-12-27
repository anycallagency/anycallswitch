package api

import (
	"context"
	"database/sql"
	"encoding/csv"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/money"
	"anycall-switch/internal/pjsip"
	"anycall-switch/internal/store"
)

// Customer portal v0.4: the screens of the Any Call customer menu — dashboard, live calls,
// call history (all, failed, blocked), wallet, my plan, change plan, my rates, profile and
// security. Customers only ever see their own rows, their own prices, and never a supplier.

func init() {
	settingKeys["portal_plan_change"] = "str"   // off | request | self
	settingKeys["portal_profile_edit"] = "bool" // customers may edit their contact details
}

func (a *API) portalV04Routes(mux *http.ServeMux) {
	p := a.portalGuard
	mux.HandleFunc("GET /api/portal/dashboard", p(a.portalDashboard))
	mux.HandleFunc("GET /api/portal/balance", p(a.portalBalance))
	mux.HandleFunc("GET /api/portal/live", p(a.portalLive))
	mux.HandleFunc("GET /api/portal/cdr", p(a.portalCDR))
	mux.HandleFunc("GET /api/portal/wallet", p(a.portalWallet))
	mux.HandleFunc("GET /api/portal/plan", p(a.portalPlan))
	mux.HandleFunc("GET /api/portal/plan/{id}/rates", p(a.portalPlanRates))
	mux.HandleFunc("POST /api/portal/plan/change", p(a.portalPlanChange))
	mux.HandleFunc("POST /api/portal/plan/requests/{id}/cancel", p(a.portalPlanCancel))
	mux.HandleFunc("GET /api/portal/rates", p(a.portalRates))
	mux.HandleFunc("GET /api/portal/profile", p(a.portalProfile))
	mux.HandleFunc("PUT /api/portal/profile", p(a.portalProfileSave))
	mux.HandleFunc("GET /api/portal/security", p(a.portalSecurity))
	mux.HandleFunc("POST /api/portal/security/sessions/{id}/end", p(a.portalSessionEnd))
	mux.HandleFunc("POST /api/portal/security/sessions/end-others", p(a.portalSessionsEndOthers))
	mux.HandleFunc("POST /api/portal/sip-accounts/{user}/reset", p(sipEditor(a.portalSIPReset)))
	a.portalSelfRoutes(mux) // SIP self-service, payment cancel, call recordings (portal_selfservice.go)

	// staff side: which plans the portal offers, and the change requests customers send
	g := a.guard
	mux.HandleFunc("GET /api/portal-plans", g("plans", a.staffPortalPlans))
	mux.HandleFunc("PUT /api/portal-plans", g("plans", a.staffPortalPlansSave))
	mux.HandleFunc("GET /api/customers/{id}/portal-plans", g("customers", a.staffCustomerPlans))
	mux.HandleFunc("PUT /api/customers/{id}/portal-plans", g("customers", a.staffCustomerPlansSave))
	mux.HandleFunc("GET /api/plan-requests", g("customers", a.staffPlanRequests))
	mux.HandleFunc("POST /api/plan-requests/{id}/approve", g("customers", a.staffPlanDecide(true)))
	mux.HandleFunc("POST /api/plan-requests/{id}/decline", g("customers", a.staffPlanDecide(false)))
}

// ---------------------------------------------------------------- dashboard and balance

// callWindow sums one customer's calls since a moment. ASR is answered ÷ calls, ACD is
// billable seconds ÷ answered calls; both are nil when there is nothing to divide.
func (a *API) callWindow(ctx context.Context, cust int64, since time.Time) map[string]any {
	var calls, answered, failed, blocked, secs, inCalls, inSecs sql.NullInt64
	var charge, inSpend sql.NullString
	where, args := "customer_id=?", []any{cust}
	if !since.IsZero() {
		where, args = where+" AND started_at >= ?", append(args, since)
	}
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*),
			SUM(disposition IN ('ANSWERED','ON-NET')),
			SUM(disposition NOT IN ('ANSWERED','ON-NET','BLOCKED')),
			SUM(disposition='BLOCKED'),
			SUM(billsec), SUM(charge),
			SUM(direction='in'), SUM(IF(direction='in', billsec, 0)), SUM(IF(direction='in', charge, 0))
		FROM cdrs WHERE `+where, args...).Scan(&calls, &answered, &failed, &blocked, &secs, &charge, &inCalls, &inSecs, &inSpend)
	out := map[string]any{"calls": calls.Int64, "answered": answered.Int64, "failed": failed.Int64, "blocked": blocked.Int64,
		"billable_seconds": secs.Int64, "minutes": fmt.Sprintf("%.1f", float64(secs.Int64)/60), "charge": microStr(charge.String),
		"inbound_calls": inCalls.Int64, "inbound_minutes": fmt.Sprintf("%.1f", float64(inSecs.Int64)/60), "inbound_spend": microStr(inSpend.String),
		"asr": nil, "acd": nil}
	if calls.Int64 > 0 {
		out["asr"] = float64(answered.Int64) * 100 / float64(calls.Int64)
	}
	if answered.Int64 > 0 {
		out["acd"] = float64(secs.Int64) / float64(answered.Int64)
	}
	// AI agents and campaigns are charged to the wallet, not to call records
	var ai sql.NullString
	var aiN sql.NullInt64
	lw, largs := "customer_id=? AND kind IN ('ai','campaign')", []any{cust}
	if !since.IsZero() {
		lw, largs = lw+" AND created_at >= ?", append(largs, since)
	}
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*), -SUM(amount) FROM ledger WHERE `+lw, largs...).Scan(&aiN, &ai)
	out["ai_calls"] = aiN.Int64
	out["ai_spend"] = microStr(ai.String)
	return out
}

func microStr(s string) string {
	m, _ := money.Parse(orZero(s))
	return m.String()
}

// liveFor lists this customer's calls in progress, from the call engine.
func (a *API) liveFor(cust int64) []map[string]any {
	out := []map[string]any{}
	if a.Engine == nil {
		return out
	}
	for _, c := range a.Engine.Live() {
		if c.CustomerID != cust {
			continue
		}
		out = append(out, map[string]any{"id": c.ID, "caller_id": c.Src, "destination": c.Dst, "sip_account": c.SIPAccount,
			"rate": c.SellRate, "started_at": c.StartedAt, "seconds": int(time.Since(c.StartedAt).Seconds()), "status": "Up"})
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["seconds"].(int) > out[j]["seconds"].(int) })
	return out
}

type portalAccount struct {
	Name, Email, Company, Billing, Currency, Status string
	Balance, Credit                                 money.Micro
	PlanID                                          sql.NullInt64
	Plan                                            sql.NullString
	MaxChannels                                     int
}

func (a *API) portalAccount(ctx context.Context, id int64) (portalAccount, error) {
	var p portalAccount
	var bal, credit string
	err := a.DB.QueryRowContext(ctx, `SELECT c.name, c.email, c.company, c.billing, c.currency, c.status, c.balance, c.credit_limit,
			c.rate_plan_id, p.name, c.max_channels
		FROM customers c LEFT JOIN rate_plans p ON p.id=c.rate_plan_id WHERE c.id=?`, id).
		Scan(&p.Name, &p.Email, &p.Company, &p.Billing, &p.Currency, &p.Status, &bal, &credit, &p.PlanID, &p.Plan, &p.MaxChannels)
	p.Balance, _ = money.Parse(bal)
	p.Credit, _ = money.Parse(credit)
	return p, err
}

// available is what new calls may spend: the balance, plus the credit limit on postpaid.
func (p portalAccount) available() money.Micro {
	if p.Billing == "postpaid" {
		return p.Balance + p.Credit
	}
	return p.Balance
}

func (a *API) portalBalance(w http.ResponseWriter, r *http.Request) {
	id := portalCustomer(r)
	acc, err := a.portalAccount(r.Context(), id)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"balance": acc.Balance.String(), "credit_limit": acc.Credit.String(), "available": acc.available().String(),
		"currency": acc.Currency, "billing": acc.Billing, "account_active": acc.Status == "active", "live": len(a.liveFor(id))})
}

func (a *API) portalDashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := portalCustomer(r)
	acc, err := a.portalAccount(ctx, id)
	if err != nil {
		serverError(w, err)
		return
	}
	var sipTotal, sipActive sql.NullInt64
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*), SUM(status='active') FROM sip_accounts WHERE customer_id=?`, id).Scan(&sipTotal, &sipActive)
	now := time.Now().UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	mw := a.callWindow(ctx, id, month)
	mw["label"] = month.Format("January 2006")
	ok(w, map[string]any{
		"customer_name": acc.Name, "company": acc.Company, "status": acc.Status, "billing": acc.Billing,
		"balance": acc.Balance.String(), "credit_limit": acc.Credit.String(), "available": acc.available().String(), "currency": acc.Currency,
		"plan_name": acc.Plan.String, "max_channels": acc.MaxChannels,
		"sip_accounts": map[string]int64{"total": sipTotal.Int64, "active": sipActive.Int64},
		"live":         len(a.liveFor(id)),
		"today":        a.callWindow(ctx, id, day),
		"month":        mw,
		"all_time":     a.callWindow(ctx, id, time.Time{}),
	})
}

func (a *API) portalLive(w http.ResponseWriter, r *http.Request) {
	id := portalCustomer(r)
	var endpoints sql.NullInt64
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM sip_accounts WHERE customer_id=? AND status='active'`, id).Scan(&endpoints)
	rows := a.liveFor(id)
	ok(w, map[string]any{"count": len(rows), "endpoints": endpoints.Int64, "rows": rows})
}

// ---------------------------------------------------------------- call history

// failedDispositions are calls that were tried and did not connect.
const failedDispositions = `'NO ANSWER','BUSY','FAILED','CONGESTION','CANCEL','NO CREDIT','NO ROUTE'`

func (a *API) portalCDR(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := portalCustomer(r)
	q := r.URL.Query()
	from, to := dateRange(q.Get("from"), q.Get("to"))
	// Call History opens on every call, as Any Call's does: an empty "from" or "to" leaves that end open
	if q.Get("from") == "" {
		from = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	if q.Get("to") == "" {
		to = time.Now().UTC().AddDate(0, 0, 1)
	}
	where, args := "d.customer_id=? AND d.started_at >= ? AND d.started_at < ?", []any{id, from, to}
	kind := q.Get("kind")
	switch kind {
	case "failed":
		where += " AND d.disposition IN (" + failedDispositions + ")"
	case "blocked":
		where += " AND d.disposition='BLOCKED'"
	default:
		kind = "all"
	}
	// status, direction and sip take several values (status=answered, direction=in,out, sip=4xx,5xx)
	sts, okk := sysMultiEnum(w, q, "status", "Status", "answered", "all")
	if !okk {
		return
	}
	if kind == "all" && sysHas(sts, "answered") && !sysHas(sts, "all") {
		where += " AND d.disposition IN ('ANSWERED','ON-NET')"
	}
	dirs, okk := sysMultiEnum(w, q, "direction", "Direction", "in", "out")
	if !okk {
		return
	}
	if len(dirs) > 0 {
		cl, ca := sysIn("d.direction", dirs)
		where, args = where+" AND "+cl, append(args, ca...)
	}
	sips, okk := sysMultiEnum(w, q, "sip", "SIP class", "4xx", "5xx", "6xx", "none")
	if !okk {
		return
	}
	if v := strings.TrimSpace(strings.TrimPrefix(q.Get("q"), "+")); v != "" {
		like := "%" + strings.NewReplacer("%", "", "_", "").Replace(v) + "%"
		where, args = where+" AND (d.dst LIKE ? OR d.src LIKE ? OR d.destination LIKE ?)", append(args, like, like, like)
	}
	// SIP-class facets, counted before the class filter so the chips keep their numbers
	facets := map[string]int64{}
	if kind == "failed" {
		var c4, c5, c6, none sql.NullInt64
		a.DB.QueryRowContext(ctx, `SELECT SUM(d.sip_code BETWEEN 400 AND 499), SUM(d.sip_code BETWEEN 500 AND 599),
			SUM(d.sip_code BETWEEN 600 AND 699), SUM(d.sip_code IS NULL OR d.sip_code=0) FROM cdrs d WHERE `+where, args...).Scan(&c4, &c5, &c6, &none)
		facets = map[string]int64{"sip4xx": c4.Int64, "sip5xx": c5.Int64, "sip6xx": c6.Int64, "nosip": none.Int64}
		sipSQL := map[string]string{"4xx": "d.sip_code BETWEEN 400 AND 499", "5xx": "d.sip_code BETWEEN 500 AND 599",
			"6xx": "d.sip_code BETWEEN 600 AND 699", "none": "(d.sip_code IS NULL OR d.sip_code=0)"}
		if len(sips) > 0 {
			var or []string
			for _, s := range sips {
				or = append(or, sipSQL[s])
			}
			where += " AND (" + strings.Join(or, " OR ") + ")"
		}
	}
	var total, secs, answered sql.NullInt64
	var charge sql.NullString
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*), SUM(d.billsec), SUM(d.charge), SUM(d.disposition IN ('ANSWERED','ON-NET')) FROM cdrs d WHERE `+where, args...).
		Scan(&total, &secs, &charge, &answered)
	csvOut := q.Get("format") == "csv"
	limit := clampInt(q.Get("limit"), 50, 1, 500)
	if csvOut {
		limit = 20000
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT d.id, d.started_at, d.answered_at, COALESCE(p.name,''), d.src, COALESCE(s.username,''), d.dst, d.destination,
			d.direction, d.duration, d.billsec, d.sell_rate, d.charge, d.disposition, d.reason, d.sip_code, d.hangup_cause, rc.id IS NOT NULL
		FROM cdrs d LEFT JOIN sip_accounts s ON s.id=d.sip_account_id LEFT JOIN rate_plans p ON p.id=d.rate_plan_id
			LEFT JOIN recordings rc ON rc.uniqueid=d.uniqueid AND rc.customer_id=d.customer_id
		WHERE `+where+` ORDER BY d.started_at DESC, d.id DESC LIMIT ? OFFSET ?`,
		append(args, limit, clampInt(q.Get("offset"), 0, 0, 1<<30))...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var cid int64
		var at time.Time
		var ans sql.NullTime
		var plan, src, sip, dst, dest, dir, rate, chg, disp, reason string
		var dur, bill int
		var code, cause sql.NullInt64
		var rec bool
		if err := rows.Scan(&cid, &at, &ans, &plan, &src, &sip, &dst, &dest, &dir, &dur, &bill, &rate, &chg, &disp, &reason, &code, &cause, &rec); err != nil {
			serverError(w, err)
			return
		}
		reason = customerReason(disp, reason)
		row := map[string]any{"id": cid, "started_at": at, "answered_at": nil, "plan_name": plan, "caller_id": src, "source": sip,
			"destination": dst, "destination_name": dest, "direction": dir, "duration": dur, "billable_seconds": bill,
			"rate": microStr(rate), "charge": microStr(chg), "disposition": disp, "reason": reason, "sip_code": nil, "hangup_cause": nil, "recording": rec}
		row["base"], row["surcharge"] = splitCharge(rate, chg, bill)
		if ans.Valid {
			row["answered_at"] = ans.Time
		}
		if code.Valid && code.Int64 > 0 {
			row["sip_code"] = code.Int64
		}
		if cause.Valid && cause.Int64 > 0 {
			row["hangup_cause"] = cause.Int64
		}
		out = append(out, row)
	}
	if csvOut {
		cols := []string{"started_at", "answered_at", "plan_name", "caller_id", "source", "destination", "destination_name", "direction",
			"duration", "billable_seconds", "base", "surcharge", "rate", "charge", "disposition", "reason", "sip_code", "hangup_cause"}
		writeCSV(w, fmt.Sprintf("calls-%s-%s.csv", kind, time.Now().Format("2006-01-02")), cols, out)
		return
	}
	ok(w, map[string]any{"rows": out, "total": total.Int64, "facets": facets, "totals": map[string]any{
		"minutes": fmt.Sprintf("%.1f", float64(secs.Int64)/60), "charge": microStr(charge.String), "answered": answered.Int64}})
}

// splitCharge parts a call's amount into the base (rate × billable seconds, to the millionth)
// and the surcharge: everything above it — a connect fee and rounding up to the billing increment.
func splitCharge(rate, charge string, billsec int) (string, string) {
	r, _ := money.Parse(orZero(rate))
	c, _ := money.Parse(orZero(charge))
	if c <= 0 || billsec <= 0 {
		return money.Micro(0).String(), money.Micro(0).String()
	}
	base := money.Micro((int64(billsec)*int64(r) + 59) / 60)
	if base > c {
		base = c
	}
	return base.String(), (c - base).String()
}

func writeCSV(w http.ResponseWriter, name string, cols []string, rows []map[string]any) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	cw := csv.NewWriter(w)
	cw.Write(cols)
	for _, row := range rows {
		rec := make([]string, len(cols))
		for i, c := range cols {
			switch v := row[c].(type) {
			case nil:
			case time.Time:
				rec[i] = v.UTC().Format("2006-01-02 15:04:05")
			default:
				s := fmt.Sprint(v)
				if strings.ContainsAny(s[:min(1, len(s))], "=+-@") && c != "rate" && c != "charge" && c != "amount" {
					s = "'" + s // a spreadsheet must not run a cell as a formula
				}
				rec[i] = s
			}
		}
		cw.Write(rec)
	}
	cw.Flush()
}

// ---------------------------------------------------------------- wallet

var walletKinds = map[string]string{"topup": "Top-up", "payment": "Top-up", "voucher": "Voucher", "starting": "Welcome credit",
	"bonus": "Bonus", "refill": "Top-up", "refund": "Refund", "adjust": "Adjustment", "charge": "Charge", "number": "Numbers",
	"sms": "SMS", "esim": "eSIM", "ai": "AI", "campaign": "Campaign", "subscription": "Subscription", "kyc": "Verification", "reseller": "Transfer"}

func walletType(kind string, amount money.Micro) string {
	switch kind {
	case "adjust":
		return "adjustment"
	case "topup", "payment", "voucher", "starting", "bonus", "refill", "refund":
		return "credit"
	}
	if amount >= 0 {
		return "credit"
	}
	return "debit"
}

func (a *API) portalWallet(w http.ResponseWriter, r *http.Request) {
	id := portalCustomer(r)
	q := r.URL.Query()
	rows, err := a.DB.QueryContext(r.Context(), `SELECT l.id, l.kind, l.amount, l.balance_after, l.note, l.paid, l.invoice_no, l.created_at, c.currency
		FROM ledger l JOIN customers c ON c.id=l.customer_id WHERE l.customer_id=? ORDER BY l.id DESC LIMIT ?`, id, clampInt(q.Get("limit"), 500, 1, 2000))
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	var in, outSum money.Micro
	var adj int
	for rows.Next() {
		var lid int64
		var kind, amt, after, note, inv, cur string
		var paid bool
		var at time.Time
		if err := rows.Scan(&lid, &kind, &amt, &after, &note, &paid, &inv, &at, &cur); err != nil {
			serverError(w, err)
			return
		}
		m, _ := money.Parse(amt)
		af, _ := money.Parse(after)
		t := walletType(kind, m)
		if t == "adjustment" {
			adj++
		}
		if m >= 0 {
			in += m
		} else {
			outSum -= m
		}
		label := walletKinds[kind]
		if label == "" {
			label = kind
		}
		out = append(out, map[string]any{"id": lid, "occurred_at": at, "type": t, "kind": kind, "label": label, "amount": m.String(),
			"balance_before": (af - m).String(), "balance_after": af.String(), "currency": cur, "description": note,
			"invoice_no": inv, "paid": paid})
	}
	ok(w, map[string]any{"rows": out, "money_in": in.String(), "money_out": outSum.String(), "adjustments": adj})
}

// ---------------------------------------------------------------- plans

func planChangeMode(set map[string]string) string {
	switch set["portal_plan_change"] {
	case "off", "self":
		return set["portal_plan_change"]
	}
	return "request"
}

type planSummary struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	TechPrefix   string  `json:"tech_prefix"`
	Destinations int64   `json:"destinations"`
	MinRate      *string `json:"min_rate"`
	MaxRate      *string `json:"max_rate"`
	Increments   string  `json:"increments"`
	ConnectFee   bool    `json:"connect_fee"`
	Note         string  `json:"note"`
	Destination  string  `json:"destination"`
	Current      bool    `json:"current"`
	Granted      bool    `json:"granted"`
}

func (a *API) planSummary(ctx context.Context, id int64) (planSummary, error) {
	p := planSummary{ID: id}
	var lo, hi, incs sql.NullString
	var fee sql.NullInt64
	err := a.DB.QueryRowContext(ctx, `SELECT p.name, p.tech_prefix, COALESCE(pp.note,''),
			(SELECT COUNT(*) FROM rates r WHERE r.plan_id=p.id AND r.status='active'),
			(SELECT MIN(rate) FROM rates r WHERE r.plan_id=p.id AND r.status='active'),
			(SELECT MAX(rate) FROM rates r WHERE r.plan_id=p.id AND r.status='active'),
			(SELECT GROUP_CONCAT(DISTINCT CONCAT(min_seconds,'/',increment) ORDER BY increment SEPARATOR ', ') FROM rates r WHERE r.plan_id=p.id AND r.status='active'),
			(SELECT COUNT(*) FROM rates r WHERE r.plan_id=p.id AND r.status='active' AND r.connect_fee>0),
			(SELECT IF(COUNT(DISTINCT description)=1, MIN(description), '') FROM rates r WHERE r.plan_id=p.id AND r.status='active')
		FROM rate_plans p LEFT JOIN portal_plans pp ON pp.plan_id=p.id WHERE p.id=?`, id).
		Scan(&p.Name, &p.TechPrefix, &p.Note, &p.Destinations, &lo, &hi, &incs, &fee, &p.Destination)
	if lo.Valid {
		s := microStr(lo.String)
		p.MinRate = &s
	}
	if hi.Valid {
		s := microStr(hi.String)
		p.MaxRate = &s
	}
	p.Increments = incs.String
	p.ConnectFee = fee.Int64 > 0
	return p, err
}

// openPlans are the plans this customer may look at and move to: published ones and their own grants.
func (a *API) openPlans(ctx context.Context, cust int64) (map[int64]bool, []int64) {
	// A plan without one active rate would fail every call, so it is never offered.
	rows, err := a.DB.QueryContext(ctx, `SELECT o.plan_id, o.g, o.s FROM (
		SELECT plan_id, 0 AS g, sort AS s FROM portal_plans UNION ALL SELECT plan_id, 1, 0 FROM portal_plan_grants WHERE customer_id=?) o
		WHERE EXISTS (SELECT 1 FROM rates r WHERE r.plan_id=o.plan_id AND r.status='active') ORDER BY 3, 1`, cust)
	granted := map[int64]bool{}
	order := []int64{}
	if err != nil {
		return granted, order
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var g bool
		var s int
		rows.Scan(&id, &g, &s)
		if _, seen := granted[id]; !seen {
			order = append(order, id)
		}
		granted[id] = granted[id] || g
	}
	return granted, order
}

func (a *API) portalPlan(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := portalCustomer(r)
	acc, err := a.portalAccount(ctx, id)
	if err != nil {
		serverError(w, err)
		return
	}
	set, _ := store.Settings(ctx, a.DB)
	open, order := a.openPlans(ctx, id)
	plans := []planSummary{}
	if acc.PlanID.Valid {
		if p, err := a.planSummary(ctx, acc.PlanID.Int64); err == nil {
			p.Current = true
			plans = append(plans, p)
		}
	}
	for _, pid := range order {
		if acc.PlanID.Valid && pid == acc.PlanID.Int64 {
			continue
		}
		if p, err := a.planSummary(ctx, pid); err == nil {
			p.Granted = open[pid]
			plans = append(plans, p)
		}
	}
	var pending any
	var rid, to int64
	var toName, note string
	var at time.Time
	if a.DB.QueryRowContext(ctx, `SELECT q.id, q.to_plan_id, p.name, q.note, q.created_at FROM portal_plan_requests q JOIN rate_plans p ON p.id=q.to_plan_id
		WHERE q.customer_id=? AND q.status='pending' ORDER BY q.id DESC LIMIT 1`, id).Scan(&rid, &to, &toName, &note, &at) == nil {
		pending = map[string]any{"id": rid, "plan_id": to, "plan_name": toName, "note": note, "created_at": at}
	}
	hist := []map[string]any{}
	if rows, err := a.DB.QueryContext(ctx, `SELECT q.id, COALESCE(f.name,''), t.name, q.status, q.answer, q.created_at, q.decided_at
		FROM portal_plan_requests q LEFT JOIN rate_plans f ON f.id=q.from_plan_id JOIN rate_plans t ON t.id=q.to_plan_id
		WHERE q.customer_id=? ORDER BY q.id DESC LIMIT 20`, id); err == nil {
		defer rows.Close()
		for rows.Next() {
			var hid int64
			var f, t, st, ans string
			var c time.Time
			var d sql.NullTime
			rows.Scan(&hid, &f, &t, &st, &ans, &c, &d)
			row := map[string]any{"id": hid, "from": f, "to": t, "status": st, "answer": ans, "created_at": c, "decided_at": nil}
			if d.Valid {
				row["decided_at"] = d.Time
			}
			hist = append(hist, row)
		}
	}
	ok(w, map[string]any{"plans": plans, "has_plan": acc.PlanID.Valid, "billing": acc.Billing, "credit_limit": acc.Credit.String(),
		"max_channels": acc.MaxChannels, "change_mode": planChangeMode(set), "pending": pending, "history": hist})
}

// customerMaySee is true for the customer's own plan and every plan open to them.
func (a *API) customerMaySee(ctx context.Context, cust, plan int64) bool {
	var n int
	a.DB.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM customers WHERE id=? AND rate_plan_id=?)
		+ (SELECT COUNT(*) FROM portal_plans WHERE plan_id=?) + (SELECT COUNT(*) FROM portal_plan_grants WHERE customer_id=? AND plan_id=?)`,
		cust, plan, plan, cust, plan).Scan(&n)
	return n > 0
}

func (a *API) portalPlanRates(w http.ResponseWriter, r *http.Request) {
	pid, okID := pathID(w, r)
	if !okID {
		return
	}
	if !a.customerMaySee(r.Context(), portalCustomer(r), pid) {
		fail(w, http.StatusNotFound, "That plan is not open to your account.")
		return
	}
	a.rateList(w, r, 0, pid)
}

func (a *API) portalPlanChange(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := portalCustomer(r)
	var in struct {
		PlanID int64 `json:"plan_id"`
		Note   string
	}
	if !readJSON(w, r, &in) {
		return
	}
	set, _ := store.Settings(ctx, a.DB)
	mode := planChangeMode(set)
	if mode == "off" {
		fail(w, http.StatusForbidden, "Plan changes are made by your provider. Open a ticket to ask for one.")
		return
	}
	acc, err := a.portalAccount(ctx, id)
	if err != nil {
		serverError(w, err)
		return
	}
	if acc.PlanID.Valid && acc.PlanID.Int64 == in.PlanID {
		fail(w, http.StatusBadRequest, "You are already on that plan.")
		return
	}
	open, _ := a.openPlans(ctx, id)
	if _, found := open[in.PlanID]; !found {
		fail(w, http.StatusBadRequest, "That plan is not open to your account.")
		return
	}
	var name string
	a.DB.QueryRowContext(ctx, `SELECT name FROM rate_plans WHERE id=?`, in.PlanID).Scan(&name)
	if mode == "self" {
		if _, err := a.DB.ExecContext(ctx, `UPDATE customers SET rate_plan_id=? WHERE id=?`, in.PlanID, id); err != nil {
			serverError(w, err)
			return
		}
		a.DB.ExecContext(ctx, `INSERT INTO portal_plan_requests (customer_id, from_plan_id, to_plan_id, note, status, decided_by, decided_at)
			VALUES (?,?,?,?, 'applied', 'customer', UTC_TIMESTAMP())`, id, acc.PlanID, in.PlanID, trimTo(strings.TrimSpace(in.Note), 255))
		a.audit(r, nil, "portal_plan_change", acc.Name, "to "+name)
		ok(w, map[string]any{"ok": true, "applied": true, "plan": name})
		return
	}
	var pending int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM portal_plan_requests WHERE customer_id=? AND status='pending'`, id).Scan(&pending)
	if pending > 0 {
		fail(w, http.StatusConflict, "You already have a plan change waiting. Cancel it first to ask for another.")
		return
	}
	if _, err := a.DB.ExecContext(ctx, `INSERT INTO portal_plan_requests (customer_id, from_plan_id, to_plan_id, note) VALUES (?,?,?,?)`,
		id, acc.PlanID, in.PlanID, trimTo(strings.TrimSpace(in.Note), 255)); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, nil, "portal_plan_request", acc.Name, "to "+name)
	ok(w, map[string]any{"ok": true, "applied": false, "plan": name})
}

func (a *API) portalPlanCancel(w http.ResponseWriter, r *http.Request) {
	rid, okID := pathID(w, r)
	if !okID {
		return
	}
	res, err := a.DB.ExecContext(r.Context(), `UPDATE portal_plan_requests SET status='cancelled', decided_by='customer', decided_at=UTC_TIMESTAMP()
		WHERE id=? AND customer_id=? AND status='pending'`, rid, portalCustomer(r))
	if err != nil {
		serverError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, http.StatusNotFound, "That request is no longer waiting.")
		return
	}
	ok(w, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- rates

func (a *API) portalRates(w http.ResponseWriter, r *http.Request) {
	id := portalCustomer(r)
	var plan sql.NullInt64
	a.DB.QueryRowContext(r.Context(), `SELECT rate_plan_id FROM customers WHERE id=?`, id).Scan(&plan)
	a.rateList(w, r, id, plan.Int64)
}

// rateList pages through a plan's sell rates; with a customer, that customer's own rates
// replace the plan's for the same prefix. Only sell prices leave this function.
func (a *API) rateList(w http.ResponseWriter, r *http.Request, cust, plan int64) {
	q := r.URL.Query()
	base := `SELECT prefix, description, rate, connect_fee, increment, min_seconds, 'plan' AS src FROM rates
		WHERE plan_id=? AND status='active'`
	args := []any{plan}
	if cust > 0 {
		base = `SELECT prefix, description, rate, connect_fee, increment, min_seconds, 'yours' AS src FROM customer_rates WHERE customer_id=?
			UNION ALL ` + base + ` AND prefix NOT IN (SELECT prefix FROM customer_rates WHERE customer_id=?)`
		args = []any{cust, plan, cust}
	}
	where := ""
	if v := strings.TrimSpace(strings.TrimPrefix(q.Get("q"), "+")); v != "" {
		like := strings.NewReplacer("%", "", "_", "").Replace(v)
		where, args = ` WHERE prefix LIKE ? OR description LIKE ?`, append(args, like+"%", "%"+like+"%")
	}
	var total int64
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM (`+base+`) x`+where, args...).Scan(&total)
	csvOut := q.Get("format") == "csv"
	limit := clampInt(q.Get("limit"), 100, 1, 1000)
	if csvOut {
		limit = 200000
	}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT * FROM (`+base+`) x`+where+` ORDER BY prefix LIMIT ? OFFSET ?`,
		append(args, limit, clampInt(q.Get("offset"), 0, 0, 1<<30))...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var prefix, desc, rate, fee, src string
		var inc, minSec int
		if err := rows.Scan(&prefix, &desc, &rate, &fee, &inc, &minSec, &src); err != nil {
			serverError(w, err)
			return
		}
		out = append(out, map[string]any{"prefix": prefix, "destination": desc, "rate": microStr(rate), "connect_fee": microStr(fee),
			"increment": inc, "min_seconds": minSec, "billing": fmt.Sprintf("%d/%d", minSec, inc), "source": src})
	}
	if csvOut {
		writeCSV(w, "rates.csv", []string{"prefix", "destination", "rate", "connect_fee", "min_seconds", "increment", "source"}, out)
		return
	}
	ok(w, map[string]any{"rows": out, "total": total})
}

// ---------------------------------------------------------------- profile

func (a *API) portalProfile(w http.ResponseWriter, r *http.Request) {
	id := portalCustomer(r)
	var name, email, company, phone, addr, city, country, vat, billing, currency, status string
	var created time.Time
	var tg string
	err := a.DB.QueryRowContext(r.Context(), `SELECT name, email, company, phone, address, city, country, vat_number, billing, currency, status, created_at, telegram_chat_id
		FROM customers WHERE id=?`, id).Scan(&name, &email, &company, &phone, &addr, &city, &country, &vat, &billing, &currency, &status, &created, &tg)
	if err != nil {
		serverError(w, err)
		return
	}
	set, _ := store.Settings(r.Context(), a.DB)
	ok(w, map[string]any{"account_id": id, "name": name, "email": email, "company": company, "phone": phone, "address": addr, "city": city,
		"country": country, "vat_number": vat, "billing": billing, "currency": currency, "status": status, "created_at": created,
		"telegram_linked": tg != "", "editable": set["portal_profile_edit"] != "0"})
}

func (a *API) portalProfileSave(w http.ResponseWriter, r *http.Request) {
	set, _ := store.Settings(r.Context(), a.DB)
	if set["portal_profile_edit"] == "0" {
		fail(w, http.StatusForbidden, "Your provider keeps these details. Contact them to change any of them.")
		return
	}
	var in struct{ Company, Phone, Address, City, Country, VAT string }
	if !readJSON(w, r, &in) {
		return
	}
	clean := func(s string, n int) string { return trimTo(strings.Join(strings.Fields(s), " "), n) }
	phone := clean(in.Phone, 40)
	for _, c := range phone {
		if !strings.ContainsRune("+0123456789 ()-.", c) {
			fail(w, http.StatusBadRequest, "A phone number holds digits, spaces and + ( ) - only.")
			return
		}
	}
	_, err := a.DB.ExecContext(r.Context(), `UPDATE customers SET company=?, phone=?, address=?, city=?, country=?, vat_number=? WHERE id=?`,
		clean(in.Company, 160), phone, clean(in.Address, 200), clean(in.City, 80), clean(in.Country, 80), clean(in.VAT, 40), portalCustomer(r))
	if err != nil {
		serverError(w, err)
		return
	}
	a.portalProfile(w, r)
}

// ---------------------------------------------------------------- security

func (a *API) portalSecurity(w http.ResponseWriter, r *http.Request) {
	id := portalCustomer(r)
	cur := ""
	if c, err := r.Cookie(portalCookie); err == nil {
		cur = hashToken(c.Value)
	}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT token_hash, ip, user_agent, created_at, last_seen, expires_at FROM portal_sessions
		WHERE customer_id=? AND expires_at > UTC_TIMESTAMP() ORDER BY COALESCE(last_seen, created_at) DESC LIMIT 50`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var hash, ip, ua string
		var created, exp time.Time
		var seen sql.NullTime
		rows.Scan(&hash, &ip, &ua, &created, &seen, &exp)
		last := created
		if seen.Valid {
			last = seen.Time
		}
		dev := deviceName(ua)
		if strings.HasPrefix(ua, staffAgent) { // "Log in as customer" from the admin panel
			dev = ua
		}
		out = append(out, map[string]any{"id": hash[:16], "ip": ip, "device": dev, "user_agent": ua,
			"signed_in_at": created, "last_seen": last, "expires_at": exp, "current": hash == cur})
	}
	ok(w, map[string]any{"sessions": out, "min_password": minPasswordLen})
}

// deviceName turns a browser's user agent into "Chrome on Windows".
func deviceName(ua string) string {
	if ua == "" {
		return "Unknown device"
	}
	browser := "Browser"
	for _, b := range []struct{ key, name string }{{"Edg/", "Edge"}, {"OPR/", "Opera"}, {"Firefox/", "Firefox"}, {"Chrome/", "Chrome"},
		{"Safari/", "Safari"}, {"curl/", "curl"}, {"python", "Script"}} {
		if strings.Contains(ua, b.key) {
			browser = b.name
			break
		}
	}
	osName := ""
	for _, o := range []struct{ key, name string }{{"Android", "Android"}, {"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Windows", "Windows"},
		{"Mac OS", "macOS"}, {"CrOS", "ChromeOS"}, {"Linux", "Linux"}} {
		if strings.Contains(ua, o.key) {
			osName = o.name
			break
		}
	}
	if osName == "" {
		return browser
	}
	return browser + " on " + osName
}

func (a *API) portalSessionEnd(w http.ResponseWriter, r *http.Request) {
	sid := r.PathValue("id")
	if len(sid) != 16 {
		fail(w, http.StatusBadRequest, "Bad session.")
		return
	}
	res, err := a.DB.ExecContext(r.Context(), `DELETE FROM portal_sessions WHERE customer_id=? AND LEFT(token_hash,16)=?`, portalCustomer(r), sid)
	if err != nil {
		serverError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, http.StatusNotFound, "That device is already signed out.")
		return
	}
	ok(w, map[string]bool{"ok": true})
}

func (a *API) portalSessionsEndOthers(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(portalCookie)
	if err != nil {
		fail(w, http.StatusUnauthorized, "Please sign in.")
		return
	}
	res, err := a.DB.ExecContext(r.Context(), `DELETE FROM portal_sessions WHERE customer_id=? AND token_hash<>?`, portalCustomer(r), hashToken(c.Value))
	if err != nil {
		serverError(w, err)
		return
	}
	n, _ := res.RowsAffected()
	ok(w, map[string]any{"ok": true, "ended": n})
}

// ---------------------------------------------------------------- SIP password reset

func (a *API) portalSIPReset(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var sid int64
	var auth, status string
	err := a.DB.QueryRowContext(ctx, `SELECT id, auth_type, status FROM sip_accounts WHERE username=? AND customer_id=?`,
		r.PathValue("user"), portalCustomer(r)).Scan(&sid, &auth, &status)
	if err != nil {
		fail(w, http.StatusNotFound, "No such SIP account on your account.")
		return
	}
	if auth != "password" {
		fail(w, http.StatusBadRequest, "This line signs in by IP address and has no password.")
		return
	}
	secret := genSecretGo(20)
	if _, err := a.DB.ExecContext(ctx, `UPDATE sip_accounts SET secret=? WHERE id=?`, secret, sid); err != nil {
		serverError(w, err)
		return
	}
	if err := pjsip.SyncSIPAccount(ctx, a.DB, sid, ""); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, nil, "portal_sip_reset", r.PathValue("user"), "customer "+strconv.FormatInt(portalCustomer(r), 10))
	ok(w, map[string]any{"ok": true, "secret": secret})
}

// genSecretGo makes a SIP password from letters and digits that read clearly.
func genSecretGo(n int) string {
	const chars = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	t := newToken()
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		v, _ := strconv.ParseUint(t[(i*2)%len(t):(i*2)%len(t)+2], 16, 8)
		out[i] = chars[int(v)%len(chars)]
	}
	return string(out)
}

// ---------------------------------------------------------------- staff side

func (a *API) staffPortalPlans(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT p.id, p.name, pp.plan_id IS NOT NULL, COALESCE(pp.sort,0), COALESCE(pp.note,''),
			(SELECT COUNT(*) FROM customers c WHERE c.rate_plan_id=p.id)
		FROM rate_plans p LEFT JOIN portal_plans pp ON pp.plan_id=p.id ORDER BY p.name`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, custs int64
		var name, note string
		var pub bool
		var srt int
		rows.Scan(&id, &name, &pub, &srt, &note, &custs)
		out = append(out, map[string]any{"id": id, "name": name, "published": pub, "sort": srt, "note": note, "customers": custs})
	}
	set, _ := store.Settings(r.Context(), a.DB)
	ok(w, map[string]any{"plans": out, "change_mode": planChangeMode(set)})
}

func (a *API) staffPortalPlansSave(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Plans []struct {
			ID   int64 `json:"id"`
			Sort int
			Note string
		}
	}
	if !readJSON(w, r, &in) {
		return
	}
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	tx.ExecContext(r.Context(), `DELETE FROM portal_plans`)
	for _, p := range in.Plans {
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO portal_plans (plan_id, sort, note) SELECT id, ?, ? FROM rate_plans WHERE id=?`,
			p.Sort, trimTo(p.Note, 200), p.ID); err != nil {
			serverError(w, err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, currentUser(r), "portal_plans", "", fmt.Sprintf("%d published", len(in.Plans)))
	a.staffPortalPlans(w, r)
}

func (a *API) staffCustomerPlans(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID || !a.ownsCustomer(r, id) {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT plan_id FROM portal_plan_grants WHERE customer_id=? ORDER BY plan_id`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var p int64
		rows.Scan(&p)
		ids = append(ids, p)
	}
	ok(w, map[string]any{"plan_ids": ids})
}

func (a *API) staffCustomerPlansSave(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID || !a.ownsCustomer(r, id) {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	var in struct {
		PlanIDs []int64 `json:"plan_ids"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	tx.ExecContext(r.Context(), `DELETE FROM portal_plan_grants WHERE customer_id=?`, id)
	for _, p := range in.PlanIDs {
		if _, err := tx.ExecContext(r.Context(), `INSERT IGNORE INTO portal_plan_grants (customer_id, plan_id) SELECT ?, id FROM rate_plans WHERE id=?`, id, p); err != nil {
			serverError(w, err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, currentUser(r), "portal_plan_grants", strconv.FormatInt(id, 10), fmt.Sprint(in.PlanIDs))
	a.staffCustomerPlans(w, r)
}

func (a *API) staffPlanRequests(w http.ResponseWriter, r *http.Request) {
	sts, okk := sysMultiEnum(w, r.URL.Query(), "status", "Status", "all", "pending", "approved", "declined", "cancelled", "applied")
	if !okk {
		return
	}
	where, args := "1=1", []any{}
	if len(sts) > 0 && !sysHas(sts, "all") {
		where, args = sysIn("q.status", sts)
	}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT q.id, q.customer_id, c.name, COALESCE(f.name,''), t.name, q.to_plan_id, q.note, q.status, q.answer,
			q.decided_by, q.created_at, q.decided_at
		FROM portal_plan_requests q JOIN customers c ON c.id=q.customer_id LEFT JOIN rate_plans f ON f.id=q.from_plan_id JOIN rate_plans t ON t.id=q.to_plan_id
		WHERE `+where+` ORDER BY q.status='pending' DESC, q.id DESC LIMIT 300`, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, cid, to int64
		var cust, from, toName, note, status, ans, by string
		var at time.Time
		var dec sql.NullTime
		rows.Scan(&id, &cid, &cust, &from, &toName, &to, &note, &status, &ans, &by, &at, &dec)
		if !a.ownsCustomer(r, cid) {
			continue
		}
		row := map[string]any{"id": id, "customer_id": cid, "customer": cust, "from": from, "to": toName, "to_plan_id": to, "note": note,
			"status": status, "answer": ans, "decided_by": by, "created_at": at, "decided_at": nil}
		if dec.Valid {
			row["decided_at"] = dec.Time
		}
		out = append(out, row)
	}
	ok(w, out)
}

func (a *API) staffPlanDecide(approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, okID := pathID(w, r)
		if !okID {
			return
		}
		var in struct{ Answer string }
		if r.ContentLength > 0 && !readJSON(w, r, &in) {
			return
		}
		ctx := r.Context()
		var cid, to int64
		if err := a.DB.QueryRowContext(ctx, `SELECT customer_id, to_plan_id FROM portal_plan_requests WHERE id=? AND status='pending'`, id).Scan(&cid, &to); err != nil ||
			!a.ownsCustomer(r, cid) {
			fail(w, http.StatusNotFound, "That request is no longer waiting.")
			return
		}
		u := currentUser(r)
		by := ""
		if u != nil {
			by = u.Username
		}
		status := "declined"
		tx, err := a.DB.BeginTx(ctx, nil)
		if err != nil {
			serverError(w, err)
			return
		}
		defer tx.Rollback()
		if approve {
			status = "approved"
			if _, err := tx.ExecContext(ctx, `UPDATE customers SET rate_plan_id=? WHERE id=?`, to, cid); err != nil {
				serverError(w, err)
				return
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE portal_plan_requests SET status=?, answer=?, decided_by=?, decided_at=UTC_TIMESTAMP() WHERE id=?`,
			status, trimTo(strings.TrimSpace(in.Answer), 255), by, id); err != nil {
			serverError(w, err)
			return
		}
		if err := tx.Commit(); err != nil {
			serverError(w, err)
			return
		}
		a.audit(r, u, "plan_request_"+status, strconv.FormatInt(cid, 10), strconv.FormatInt(to, 10))
		ok(w, map[string]any{"ok": true, "status": status})
	}
}
