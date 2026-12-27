package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/currency"
	"anycall-switch/internal/dialer"
	"anycall-switch/internal/money"
)

// AI plans (dialer module): staff keep the catalogue and assign customers; customers
// subscribe to a self-service plan from the portal. The fee comes from the wallet.

func (a *API) aiPlanRoutes(mux *http.ServeMux, staff func(string, dhandler) http.HandlerFunc, cust func(string, dhandler) http.HandlerFunc) {
	mux.HandleFunc("GET /api/ai-plans", staff("ai", a.aiPlanList))
	mux.HandleFunc("POST /api/ai-plans", staff("ai", a.aiPlanSave))
	mux.HandleFunc("PUT /api/ai-plans/{id}", staff("ai", a.aiPlanSave))
	mux.HandleFunc("DELETE /api/ai-plans/{id}", staff("ai", a.aiPlanDelete))
	mux.HandleFunc("GET /api/ai-subscriptions", staff("ai", a.aiSubList))
	mux.HandleFunc("POST /api/ai-subscriptions", staff("ai", a.aiSubAssign))
	mux.HandleFunc("POST /api/ai-subscriptions/{id}/cancel", staff("ai", a.aiSubCancel))

	mux.HandleFunc("GET /api/portal/ai-plans", cust("ai", a.portalAIPlans))
	mux.HandleFunc("POST /api/portal/ai-plans/{id}/subscribe", cust("ai", a.portalAISubscribe))
	mux.HandleFunc("GET /api/portal/ai-subscription", cust("ai", a.portalAISubscription))
	mux.HandleFunc("POST /api/portal/ai-subscription/cancel", cust("ai", a.portalAICancel))

	// web dialer: the account's caller ID and (staff) its customer's plan
	mux.HandleFunc("POST /api/dialer/line/{id}/callerid", staff("dialer", a.dlCallerID))
	mux.HandleFunc("POST /api/portal/dialer/line/{id}/callerid", cust("", a.dlCallerID))
	mux.HandleFunc("POST /api/dialer/line/{id}/plan", staff("customers", a.dlPlan))
}

const aiPlanCols = `p.id, p.name, p.description, p.monthly_fee, p.per_min_rate, p.included_minutes, p.max_concurrent, p.self_service, p.status, p.created_at`

func (a *API) aiPlanList(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx := r.Context()
	q := r.URL.Query()
	where, args := "", []any{}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		where += " AND p.name LIKE ?"
		args = append(args, "%"+v+"%")
	}
	if mf := newMF(q).in("status", "p.status", mfEnum("enabled", "disabled")); mf.refuse(w) {
		return
	} else {
		where, args = where+mf.sql, append(args, mf.args...)
	}
	sw, sargs := s.filter("x.customer_id")
	total := dlCount(ctx, a.DB, `SELECT COUNT(*) FROM ai_plans p WHERE 1=1`+where, args...)
	limit, offset := clampInt(q.Get("limit"), 100, 1, 500), clampInt(q.Get("offset"), 0, 0, 1<<30)
	rows, err := dlRows(ctx, a.DB, `SELECT `+aiPlanCols+`,
			(SELECT COUNT(*) FROM ai_subscriptions x WHERE x.plan_id=p.id AND x.status='active'`+sw+`) AS subscribers,
			(SELECT COUNT(*) FROM ai_subscriptions x WHERE x.plan_id=p.id AND x.status='suspended'`+sw+`) AS suspended,
			(SELECT COUNT(*) FROM ai_calls c JOIN ai_subscriptions x ON x.customer_id=c.customer_id AND x.status='active'
				WHERE x.plan_id=p.id AND c.status IN ('initiated','in-progress','processing')`+sw+`) AS active_calls
		FROM ai_plans p WHERE 1=1`+where+` ORDER BY p.status='enabled' DESC, p.monthly_fee, p.name LIMIT ? OFFSET ?`,
		append(append(append(append(sargs, sargs...), sargs...), args...), limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows, "total": total})
}

type aiPlanIn struct {
	Name            string `json:"name"`
	Description     string `json:"description"`
	MonthlyFee      any    `json:"monthly_fee"`
	PerMinRate      any    `json:"per_min_rate"`
	IncludedMinutes any    `json:"included_minutes"`
	MaxConcurrent   any    `json:"max_concurrent"`
	SelfService     *bool  `json:"self_service"`
	Status          string `json:"status"`
}

func planMoney(v any, label string) (money.Micro, error) {
	t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(anyText(v)), "$"))
	if t == "" {
		return 0, nil
	}
	m, err := money.Parse(t)
	if err != nil || m < 0 || m > currency.Limit(100000) {
		return 0, badInput("%s must be an amount from 0 to %d.", label, currency.Limit(100000)/1000000)
	}
	return m, nil
}

func planInt(v any, label string, hi int) (int, error) {
	t := strings.TrimSpace(anyText(v))
	if t == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(t)
	if err != nil || n < 0 || n > hi {
		return 0, badInput("%s must be a whole number from 0 to %d.", label, hi)
	}
	return n, nil
}

func anyText(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		if t {
			return "1"
		}
		return "0"
	}
	return ""
}

func (a *API) aiPlanSave(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx := r.Context()
	var id int64
	if r.PathValue("id") != "" {
		var good bool
		if id, good = pathID(w, r); !good {
			return
		}
		if dlCount(ctx, a.DB, `SELECT COUNT(*) FROM ai_plans WHERE id=?`, id) == 0 {
			fail(w, http.StatusNotFound, "AI plan not found.")
			return
		}
	}
	var in aiPlanIn
	if !readBody(w, r, 64<<10, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 80 {
		fail(w, http.StatusBadRequest, "Plan name is required (up to 80 characters).")
		return
	}
	fee, err := planMoney(in.MonthlyFee, "Monthly fee")
	if err != nil {
		a.writeError(w, err)
		return
	}
	rate, err := planMoney(in.PerMinRate, "Per-minute rate")
	if err != nil {
		a.writeError(w, err)
		return
	}
	incl, err := planInt(in.IncludedMinutes, "Included minutes", 1000000)
	if err != nil {
		a.writeError(w, err)
		return
	}
	conc, err := planInt(in.MaxConcurrent, "Concurrent AI calls", 500)
	if err != nil {
		a.writeError(w, err)
		return
	}
	status := in.Status
	if status == "" {
		status = "enabled"
	}
	if status != "enabled" && status != "disabled" {
		fail(w, http.StatusBadRequest, "Status must be enabled or disabled.")
		return
	}
	self := in.SelfService == nil || *in.SelfService
	if dlCount(ctx, a.DB, `SELECT COUNT(*) FROM ai_plans WHERE name=? AND id<>?`, in.Name, id) > 0 {
		fail(w, http.StatusConflict, "Another AI plan already has that name.")
		return
	}
	vals := []any{in.Name, trimTo(strings.TrimSpace(in.Description), 255), fee.String(), rate.String(), incl, conc, self, status}
	if id == 0 {
		res, err := a.DB.ExecContext(ctx, `INSERT INTO ai_plans (name, description, monthly_fee, per_min_rate, included_minutes, max_concurrent, self_service, status)
			VALUES (?,?,?,?,?,?,?,?)`, vals...)
		if err != nil {
			serverError(w, err)
			return
		}
		id, _ = res.LastInsertId()
		a.dlAudit(s, "ai.plan.create", in.Name, "")
	} else {
		if _, err := a.DB.ExecContext(ctx, `UPDATE ai_plans SET name=?, description=?, monthly_fee=?, per_min_rate=?, included_minutes=?, max_concurrent=?, self_service=?, status=?
			WHERE id=?`, append(vals, id)...); err != nil {
			serverError(w, err)
			return
		}
		a.dlAudit(s, "ai.plan.update", in.Name, "")
	}
	ok(w, map[string]any{"id": id})
}

func (a *API) aiPlanDelete(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	var name string
	if err := a.DB.QueryRowContext(ctx, `SELECT name FROM ai_plans WHERE id=?`, id).Scan(&name); err != nil {
		fail(w, http.StatusNotFound, "AI plan not found.")
		return
	}
	if n := dlCount(ctx, a.DB, `SELECT COUNT(*) FROM ai_subscriptions WHERE plan_id=? AND status IN ('active','suspended')`, id); n > 0 {
		fail(w, http.StatusConflict, plural(n, "customer is", "customers are")+" on this plan. Cancel their subscriptions or disable the plan instead.")
		return
	}
	if _, err := a.DB.ExecContext(ctx, `DELETE FROM ai_plans WHERE id=?`, id); err != nil {
		serverError(w, err)
		return
	}
	a.dlAudit(s, "ai.plan.delete", name, "")
	ok(w, map[string]any{"ok": true})
}

func plural(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.FormatInt(n, 10) + " " + many
}

var aiSubCols = `x.id, x.customer_id, ` + custNameSQL("cu", "x.customer_id") + ` AS customer, x.plan_id, p.name AS plan, x.status, x.period_start, x.next_bill_at,
	x.minutes_used, p.included_minutes, p.monthly_fee, p.per_min_rate, p.max_concurrent, x.assigned_by, x.note, x.created_at, x.cancelled_at`

func (a *API) aiSubList(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx := r.Context()
	q := r.URL.Query()
	where, args := s.filter("x.customer_id")
	// status (default active + suspended; "all" = every status), plan and customer take comma lists
	mf := newMF(q)
	if st := mf.list("status", mfEnum("active", "suspended", "cancelled", "all")); len(st) == 0 {
		where += " AND x.status IN ('active','suspended')"
	} else if !strings.Contains(","+strings.Join(st, ",")+",", ",all,") {
		mf.in("status", "x.status", nil)
	}
	mf.in("plan_id", "x.plan_id", mfID)
	if !s.portal() {
		mf.in("customer_id", "x.customer_id", mfID)
	}
	if mf.refuse(w) {
		return
	}
	where, args = where+mf.sql, append(args, mf.args...)
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		where += " AND (" + custNameSQL("cu", "x.customer_id") + " LIKE ? OR p.name LIKE ?)"
		args = append(args, "%"+v+"%", "%"+v+"%")
	}
	from := ` FROM ai_subscriptions x JOIN ai_plans p ON p.id=x.plan_id LEFT JOIN customers cu ON cu.id=x.customer_id WHERE 1=1`
	total := dlCount(ctx, a.DB, `SELECT COUNT(*)`+from+where, args...)
	limit, offset := clampInt(q.Get("limit"), 50, 1, 500), clampInt(q.Get("offset"), 0, 0, 1<<30)
	rows, err := dlRows(ctx, a.DB, `SELECT `+aiSubCols+from+where+` ORDER BY x.status='active' DESC, x.next_bill_at, x.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows, "total": total})
}

func (a *API) subscribeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, dialer.ErrPlanOff):
		fail(w, http.StatusConflict, err.Error())
	case strings.HasPrefix(err.Error(), "Not enough balance"):
		fail(w, http.StatusPaymentRequired, err.Error())
	default:
		serverError(w, err)
	}
}

func (a *API) aiSubAssign(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx := r.Context()
	var in struct {
		CustomerID int64 `json:"customer_id"`
		PlanID     int64 `json:"plan_id"`
	}
	if !readBody(w, r, 8<<10, &in) {
		return
	}
	if in.CustomerID <= 0 || in.PlanID <= 0 {
		fail(w, http.StatusBadRequest, "Choose a customer and a plan.")
		return
	}
	if err := s.mayUse(ctx, a.DB, in.CustomerID); err != nil {
		a.writeError(w, err)
		return
	}
	by := "staff"
	if u := currentUser(r); u != nil {
		by = u.Username
	}
	id, err := dialer.Subscribe(ctx, a.DB, in.CustomerID, in.PlanID, by, "Assigned by "+by, time.Now().UTC())
	if err != nil {
		a.subscribeErr(w, err)
		return
	}
	a.dlAudit(s, "ai.plan.assign", strconv.FormatInt(in.CustomerID, 10), "plan "+strconv.FormatInt(in.PlanID, 10))
	ok(w, map[string]any{"id": id})
}

func (a *API) aiSubCancel(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	where, args := s.filter("customer_id")
	if dlCount(ctx, a.DB, `SELECT COUNT(*) FROM ai_subscriptions WHERE id=?`+where, append([]any{id}, args...)...) == 0 {
		fail(w, http.StatusNotFound, "Subscription not found.")
		return
	}
	done, err := dialer.CancelSubscription(ctx, a.DB, id, "Cancelled by staff", time.Now().UTC())
	if err != nil {
		serverError(w, err)
		return
	}
	if !done {
		fail(w, http.StatusConflict, "That subscription has already ended.")
		return
	}
	a.dlAudit(s, "ai.plan.cancel", strconv.FormatInt(id, 10), "")
	ok(w, map[string]any{"ok": true})
}

// ---------------------------------------------------------------- portal

func (a *API) currentAISub(r *http.Request, cust int64) map[string]any {
	rows, _ := dlRows(r.Context(), a.DB, `SELECT `+aiSubCols+`,
			(SELECT COUNT(*) FROM ai_calls c WHERE c.customer_id=x.customer_id AND c.status IN ('initiated','in-progress','processing')) AS active_calls
		FROM ai_subscriptions x JOIN ai_plans p ON p.id=x.plan_id LEFT JOIN customers cu ON cu.id=x.customer_id
		WHERE x.customer_id=? AND x.status IN ('active','suspended') ORDER BY x.id DESC LIMIT 1`, cust)
	if len(rows) == 0 {
		return nil
	}
	m := rows[0]
	delete(m, "assigned_by")
	m["self_assigned"] = strings.HasPrefix(anyText(m["note"]), "Subscribed") || m["note"] == ""
	return m
}

func (a *API) portalAIPlans(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx := r.Context()
	cur := a.currentAISub(r, s.cust)
	curPlan := int64(0)
	if cur != nil {
		curPlan, _ = cur["plan_id"].(int64)
	}
	rows, err := dlRows(ctx, a.DB, `SELECT p.id, p.name, p.description, p.monthly_fee, p.per_min_rate, p.included_minutes, p.max_concurrent, p.self_service
		FROM ai_plans p WHERE p.status='enabled' AND (p.self_service=1 OR p.id=?) ORDER BY p.monthly_fee, p.name`, curPlan)
	if err != nil {
		serverError(w, err)
		return
	}
	var bal string
	a.DB.QueryRowContext(ctx, `SELECT balance FROM customers WHERE id=?`, s.cust).Scan(&bal)
	self := false
	for _, p := range rows {
		if v, _ := p["self_service"].(int64); v == 1 {
			self = true
		}
	}
	ok(w, map[string]any{"rows": rows, "current": cur, "self_service": self, "balance": bal})
}

func (a *API) portalAISubscribe(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	if dlCount(ctx, a.DB, `SELECT COUNT(*) FROM ai_plans WHERE id=? AND status='enabled' AND self_service=1`, id) == 0 {
		fail(w, http.StatusNotFound, "That AI plan is not open to your account.")
		return
	}
	if cur := a.currentAISub(r, s.cust); cur != nil {
		if p, _ := cur["plan_id"].(int64); p == id {
			fail(w, http.StatusConflict, "You are already on that plan.")
			return
		}
	}
	sid, err := dialer.Subscribe(ctx, a.DB, s.cust, id, "customer", "Subscribed from the portal", time.Now().UTC())
	if err != nil {
		a.subscribeErr(w, err)
		return
	}
	a.dlAudit(s, "ai.plan.subscribe", strconv.FormatInt(s.cust, 10), "plan "+strconv.FormatInt(id, 10))
	ok(w, map[string]any{"id": sid})
}

func (a *API) portalAISubscription(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx := r.Context()
	q := r.URL.Query()
	limit, offset := clampInt(q.Get("limit"), 25, 1, 200), clampInt(q.Get("offset"), 0, 0, 1<<30)
	total := dlCount(ctx, a.DB, `SELECT COUNT(*) FROM ai_plan_charges WHERE customer_id=?`, s.cust)
	rows, err := dlRows(ctx, a.DB, `SELECT g.id, g.created_at, g.kind, g.amount, g.balance_before, g.balance_after, COALESCE(p.name,'') AS plan
		FROM ai_plan_charges g LEFT JOIN ai_plans p ON p.id=g.plan_id WHERE g.customer_id=? ORDER BY g.id DESC LIMIT ? OFFSET ?`, s.cust, limit, offset)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"current": a.currentAISub(r, s.cust), "rows": rows, "total": total})
}

func (a *API) portalAICancel(w http.ResponseWriter, r *http.Request, s dscope) {
	cur := a.currentAISub(r, s.cust)
	if cur == nil {
		fail(w, http.StatusConflict, "You have no AI plan to cancel.")
		return
	}
	id, _ := cur["id"].(int64)
	if _, err := dialer.CancelSubscription(r.Context(), a.DB, id, "Cancelled by the customer", time.Now().UTC()); err != nil {
		serverError(w, err)
		return
	}
	a.dlAudit(s, "ai.plan.cancel", strconv.FormatInt(s.cust, 10), "")
	ok(w, map[string]any{"ok": true})
}

// ---------------------------------------------------------------- web dialer line settings

func (a *API) dlCallerID(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	if _, err := a.sipInScope(ctx, s, id); err != nil {
		fail(w, http.StatusNotFound, "SIP account not found.")
		return
	}
	var in struct {
		CallerID string `json:"callerid"`
	}
	if !readBody(w, r, 4<<10, &in) {
		return
	}
	c := strings.TrimSpace(in.CallerID)
	if c != "" && !reNumber.MatchString(c) {
		fail(w, http.StatusBadRequest, "Caller ID must be a phone number of 2 to 20 digits.")
		return
	}
	if _, err := a.DB.ExecContext(ctx, `UPDATE sip_accounts SET callerid=? WHERE id=?`, c, id); err != nil {
		serverError(w, err)
		return
	}
	a.dlAudit(s, "dialer.callerid", strconv.FormatInt(id, 10), c)
	ok(w, map[string]any{"callerid": c})
}

// dlPlan moves the SIP account's customer to another rate plan (staff, from the dialer).
func (a *API) dlPlan(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	cust, err := a.sipInScope(ctx, s, id)
	if err != nil {
		fail(w, http.StatusNotFound, "SIP account not found.")
		return
	}
	var in struct {
		PlanID int64 `json:"plan_id"`
	}
	if !readBody(w, r, 4<<10, &in) {
		return
	}
	var name string
	if err := a.DB.QueryRowContext(ctx, `SELECT name FROM rate_plans WHERE id=?`, in.PlanID).Scan(&name); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, http.StatusBadRequest, "Choose a plan.")
			return
		}
		serverError(w, err)
		return
	}
	if _, err := a.DB.ExecContext(ctx, `UPDATE customers SET rate_plan_id=? WHERE id=?`, in.PlanID, cust); err != nil {
		serverError(w, err)
		return
	}
	a.dlAudit(s, "dialer.plan", strconv.FormatInt(cust, 10), name)
	ok(w, map[string]any{"plan": name, "plan_id": in.PlanID})
}
