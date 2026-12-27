package api

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/anycall"
	"anycall-switch/internal/clock"
	"anycall-switch/internal/currency"
	"anycall-switch/internal/jobs"
	"anycall-switch/internal/money"
	"anycall-switch/internal/store"
)

// Numbers > Overview, Inventory, Provider and Custom pricing: the staff side of inbound numbers.

var numberTypes = []string{"local", "tollfree", "mobile", "national", "other"}

// numRange turns ?range=today|7d|30d|90d into the first moment counted, the number of days and its name.
func numRange(v string) (time.Time, int, string) {
	now := time.Now()
	switch v {
	case "today":
		return clock.DayStart(now, 0), 1, "today"
	case "30d":
		return clock.DayStart(now, -29), 30, "30d"
	case "90d":
		return clock.DayStart(now, -89), 90, "90d"
	}
	return clock.DayStart(now, -6), 7, "7d"
}

func mic(v any) money.Micro {
	switch x := v.(type) {
	case string:
		m, _ := money.Parse(x)
		return m
	case int64:
		return money.Micro(x) * 1_000_000
	}
	return 0
}

func mf(m money.Micro) float64 { return float64(m) / 1e6 }

func num(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case string:
		if i := strings.IndexByte(x, '.'); i >= 0 {
			x = x[:i]
		}
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	}
	return 0
}

// marginPct is profit as a share of revenue, one decimal; nil when there is no revenue.
func marginPct(rev, cost money.Micro) any {
	if rev == 0 {
		return nil
	}
	return float64(int64(float64(rev-cost)/float64(rev)*1000)) / 10
}

// money figures every staff member may not see: our cost and what is left after it
var costKeys = map[string]bool{"cost": true, "profit": true, "margin": true, "recur_cost": true, "setup_cost": true,
	"monthly_cost": true, "minute_cost": true, "owed": true, "paid": true, "balance": true}

func stripCosts(v any) {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			if costKeys[k] {
				delete(x, k)
				continue
			}
			stripCosts(val)
		}
	case []map[string]any:
		for _, m := range x {
			stripCosts(m)
		}
	case []any:
		for _, m := range x {
			stripCosts(m)
		}
	}
}

// ---------------------------------------------------------------- Overview

func (a *API) numbersOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	from, days, rng := numRange(r.URL.Query().Get("range"))
	fromS := from.Format("2006-01-02 15:04:05")
	scope, scopeArgs := custScope(r, "d.customer_id")

	// every number with its calls and money in range
	nums, err := queryRows(ctx, a.DB, `SELECT d.id, d.number, d.number_type, d.status, d.dest_type, d.customer_id, COALESCE(c.name,'') AS holder,
			d.provider_id, COALESCE(p.name,'') AS provider, d.monthly_price,
			COALESCE(x.calls,0) AS calls, COALESCE(x.answered,0) AS answered, COALESCE(x.secs,0) AS secs,
			COALESCE(x.charge,0) AS usage_rev, COALESCE(x.cost,0) AS usage_cost,
			COALESCE(o.amount,0) AS recur_rev, COALESCE(o.cost,0) AS recur_cost, COALESCE(o.n,0) AS recur_n
		FROM dids d LEFT JOIN customers c ON c.id=d.customer_id LEFT JOIN number_providers p ON p.id=d.provider_id
		LEFT JOIN (SELECT did_id, COUNT(*) calls, SUM(billsec>0) answered, SUM(billsec) secs, SUM(charge) charge, SUM(cost) cost
			FROM cdrs WHERE direction='in' AND started_at>=? AND did_id IS NOT NULL GROUP BY did_id) x ON x.did_id=d.id
		LEFT JOIN (SELECT did_id, SUM(IF(action='refund',-amount,amount)) amount, SUM(IF(action='refund',-cost,cost)) cost, SUM(action IN ('buy','renew') AND amount>0) n
			FROM did_orders WHERE created_at>=? AND action IN ('buy','renew','refund') GROUP BY did_id) o ON o.did_id=d.id
		WHERE 1=1`+scope+` ORDER BY d.number`, append([]any{fromS, fromS}, scopeArgs...)...)
	if err != nil {
		serverError(w, err)
		return
	}
	type agg struct {
		id                     int64
		name                   string
		numbers, active, calls int64
		rev, cost, recur       money.Micro
	}
	var k struct {
		rev, cost, recurRev, recurCost        money.Micro
		recurN, calls, answered, secs, active int64
		withActivity                          int64
	}
	byProv, byCust := map[int64]*agg{}, map[int64]*agg{}
	for _, n := range nums {
		calls, ans, secs := num(n["calls"]), num(n["answered"]), num(n["secs"])
		rev := mic(n["usage_rev"]) + mic(n["recur_rev"])
		cost := mic(n["usage_cost"]) + mic(n["recur_cost"])
		k.rev += rev
		k.cost += cost
		k.recurRev += mic(n["recur_rev"])
		k.recurCost += mic(n["recur_cost"])
		k.recurN += num(n["recur_n"])
		k.calls += calls
		k.answered += ans
		k.secs += secs
		if n["status"] == "active" {
			k.active++
		}
		if calls > 0 {
			k.withActivity++
		}
		n["calls"], n["answered"], n["minutes"] = calls, ans, float64(secs)/60
		n["asr"] = nil
		if calls > 0 {
			n["asr"] = float64(ans*1000/calls) / 10
		}
		n["revenue"], n["cost"], n["profit"], n["margin"] = rev.String(), cost.String(), (rev - cost).String(), marginPct(rev, cost)
		n["flag_no_forward"] = n["status"] == "active" && n["dest_type"] == "none"
		n["flag_all_noanswer"] = calls > 0 && ans == 0
		pid := intOf(n["provider_id"])
		pa := byProv[pid]
		if pa == nil {
			pa = &agg{id: pid, name: fmt.Sprint(n["provider"])}
			if pid == 0 {
				pa.name = "No provider"
			}
			byProv[pid] = pa
		}
		pa.numbers++
		pa.calls += calls
		pa.rev += rev
		pa.cost += cost
		if n["status"] == "active" {
			pa.active++
		}
		if cid := intOf(n["customer_id"]); cid > 0 {
			ca := byCust[cid]
			if ca == nil {
				ca = &agg{id: cid, name: fmt.Sprint(n["holder"])}
				byCust[cid] = ca
			}
			ca.numbers++
			ca.calls += calls
			ca.rev += rev
			ca.cost += cost
			ca.recur += mic(n["recur_rev"])
		}
		for _, x := range []string{"usage_rev", "usage_cost", "recur_rev", "recur_cost", "recur_n", "secs"} {
			delete(n, x)
		}
	}
	provs := []map[string]any{}
	for _, p := range byProv {
		provs = append(provs, map[string]any{"provider_id": p.id, "provider_name": p.name, "numbers": p.numbers, "active": p.active, "calls": p.calls,
			"revenue": p.rev.String(), "cost": p.cost.String(), "profit": (p.rev - p.cost).String(), "margin": marginPct(p.rev, p.cost), "rev": p.rev})
	}
	sort.Slice(provs, func(i, j int) bool { return provs[i]["rev"].(money.Micro) > provs[j]["rev"].(money.Micro) })
	custs := []map[string]any{}
	for _, c := range byCust {
		custs = append(custs, map[string]any{"holder_id": c.id, "holder_name": c.name, "numbers": c.numbers, "calls": c.calls,
			"revenue": c.rev.String(), "cost": c.cost.String(), "profit": (c.rev - c.cost).String(), "recurring": c.recur.String(), "rev": c.rev})
	}
	sort.Slice(custs, func(i, j int) bool { return custs[i]["rev"].(money.Micro) > custs[j]["rev"].(money.Micro) })
	if len(custs) > 10 {
		custs = custs[:10]
	}
	for _, m := range append(provs, custs...) {
		delete(m, "rev")
	}

	// who paid monthly rental in range
	payers, err := queryRows(ctx, a.DB, `SELECT o.customer_id AS holder_id, `+custNameSQL("c", "o.customer_id")+` AS holder_name, COUNT(*) AS count, SUM(o.amount) AS amount
		FROM did_orders o LEFT JOIN customers c ON c.id=o.customer_id
		WHERE o.created_at>=? AND o.action IN ('buy','renew') AND o.amount>0`+strings.ReplaceAll(scope, "d.customer_id", "o.customer_id")+`
		GROUP BY o.customer_id ORDER BY amount DESC LIMIT 20`, append([]any{fromS}, scopeArgs...)...)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, p := range payers {
		p["count"] = num(p["count"])
	}
	// the next monthly run
	var next map[string]any
	var nextDay sql.NullTime
	var nextN int64
	var nextAmt sql.NullString
	a.DB.QueryRowContext(ctx, `SELECT MIN(next_bill_on) FROM dids d WHERE customer_id IS NOT NULL AND status IN ('active','suspended') AND next_bill_on IS NOT NULL`+scope, scopeArgs...).Scan(&nextDay)
	if nextDay.Valid {
		a.DB.QueryRowContext(ctx, `SELECT COUNT(*), SUM(monthly_price) FROM dids d WHERE customer_id IS NOT NULL AND status IN ('active','suspended') AND next_bill_on=?`+scope,
			append([]any{nextDay.Time.Format("2006-01-02")}, scopeArgs...)...).Scan(&nextN, &nextAmt)
		next = map[string]any{"date": nextDay.Time.Format("2006-01-02"), "count": nextN, "amount": mic(nextAmt.String).String(), "currency": currency.Code()}
	}

	// one bar per day
	series := make([]map[string]any, days)
	idx := map[string]int{}
	for i := 0; i < days; i++ {
		d := clock.Date(from).AddDate(0, 0, i).Format("2006-01-02")
		idx[d] = i
		series[i] = map[string]any{"date": d, "calls": int64(0), "answered": int64(0), "noanswer": int64(0), "minutes": 0.0, "revenue": 0.0, "cost": 0.0, "profit": 0.0}
	}
	add := func(d string, key string, v float64) {
		if i, okD := idx[d]; okD {
			series[i][key] = series[i][key].(float64) + v
		}
	}
	cdrScope := strings.ReplaceAll(scope, "d.customer_id", "customer_id")
	local := func(col string) string { return "DATE(" + clock.SQLLocal(col, from, time.Now()) + ")" }
	days1, err := queryRows(ctx, a.DB, `SELECT `+local("started_at")+` AS day, COUNT(*) AS calls, SUM(billsec>0) AS answered, SUM(billsec) AS secs,
		SUM(charge) AS charge, SUM(cost) AS cost FROM cdrs WHERE direction='in' AND started_at>=?`+cdrScope+` GROUP BY `+local("started_at"),
		append([]any{fromS}, scopeArgs...)...)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, d := range days1 {
		day := fmt.Sprint(d["day"])
		if len(day) > 10 {
			day = day[:10]
		}
		if i, okD := idx[day]; okD {
			c, an := num(d["calls"]), num(d["answered"])
			series[i]["calls"], series[i]["answered"], series[i]["noanswer"] = c, an, c-an
			series[i]["minutes"] = float64(num(d["secs"])) / 60
		}
		add(day, "revenue", mf(mic(d["charge"])))
		add(day, "cost", mf(mic(d["cost"])))
	}
	days2, err := queryRows(ctx, a.DB, `SELECT `+local("created_at")+` AS day, SUM(IF(action='refund',-amount,amount)) AS amount, SUM(IF(action='refund',-cost,cost)) AS cost
		FROM did_orders WHERE created_at>=? AND action IN ('buy','renew','refund')`+cdrScope+` GROUP BY `+local("created_at"), append([]any{fromS}, scopeArgs...)...)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, d := range days2 {
		day := fmt.Sprint(d["day"])
		if len(day) > 10 {
			day = day[:10]
		}
		add(day, "revenue", mf(mic(d["amount"])))
		add(day, "cost", mf(mic(d["cost"])))
	}
	for _, d := range series {
		d["profit"] = d["revenue"].(float64) - d["cost"].(float64)
	}

	kpi := map[string]any{"revenue": k.rev.String(), "cost": k.cost.String(), "profit": (k.rev - k.cost).String(), "margin": marginPct(k.rev, k.cost),
		"recur_rev": k.recurRev.String(), "recur_cost": k.recurCost.String(), "recur_count": k.recurN, "calls": k.calls, "answered": k.answered,
		"asr": 0.0, "minutes": float64(k.secs) / 60, "acd": int64(0), "active": k.active, "with_activity": k.withActivity, "numbers": len(nums)}
	if k.calls > 0 {
		kpi["asr"] = float64(k.answered*1000/k.calls) / 10
	}
	if k.answered > 0 {
		kpi["acd"] = k.secs / k.answered
	}
	out := map[string]any{"numbers": nums, "kpi": kpi, "series": series, "by_provider": provs, "by_customer": custs, "recur_payers": payers,
		"recur_next": next, "range": rng, "days": days, "as_of": time.Now().UTC().Format(time.RFC3339)}
	if hidePricesFor(r) {
		stripCosts(out)
		out["costs_hidden"] = true
	}
	ok(w, out)
}

// ---------------------------------------------------------------- Inventory

// numbersInventory lists numbers with their provider, holder and the holder's KYC state.
func (a *API) numbersInventory(w http.ResponseWriter, r *http.Request) {
	qv := r.URL.Query()
	where, args := []string{"1=1"}, []any{}
	if q := strings.TrimSpace(qv.Get("q")); q != "" {
		where = append(where, "(d.number LIKE ? OR d.country LIKE ? OR c.name LIKE ? OR p.name LIKE ?)")
		like := "%" + q + "%"
		if n := cleanNumber(q); n != "" && n == strings.TrimLeft(q, "+") {
			like = "%" + n + "%"
		}
		args = append(args, like, "%"+q+"%", "%"+q+"%", "%"+q+"%")
	}
	// every filter takes a comma list (ANY of the values); provider_id=0 means "no provider"
	mf := newMF(qv).in("status", "d.status", mfEnum(numberStatuses...)).in("number_type", "d.number_type", mfEnum(numberTypes...)).
		inNull("provider_id", "d.provider_id", mfID, "0").in("customer_id", "d.customer_id", mfID).in("kyc", "d.kyc_required", mfBool).
		// chips: caller ID allowed, texting on, can text (texting on, active and held by a customer)
		oneOf("chip", map[string]string{
			"callerid": "d.callerid_allowed=1 AND d.outbound_allowed=1 AND d.outbound_blocked=0 AND d.customer_id IS NOT NULL",
			"texting":  "d.sms_enabled=1",
			"cantext":  "d.sms_enabled=1 AND d.status='active' AND d.customer_id IS NOT NULL",
		}, true)
	if mf.refuse(w) {
		return
	}
	where, args = append(where, "1=1"+mf.sql), append(args, mf.args...)
	sw, sa := custScope(r, "d.customer_id")
	wsql := " WHERE " + strings.Join(where, " AND ") + sw
	args = append(args, sa...)
	from := ` FROM dids d LEFT JOIN customers c ON c.id=d.customer_id LEFT JOIN number_providers p ON p.id=d.provider_id
		LEFT JOIN kyc_submissions k ON k.customer_id=d.customer_id LEFT JOIN ivrs i ON i.id=d.ivr_id AND i.customer_id=d.customer_id`
	var total int64
	if err := a.DB.QueryRowContext(r.Context(), "SELECT COUNT(*)"+from+wsql, args...).Scan(&total); err != nil {
		serverError(w, err)
		return
	}
	limit, offset := clampInt(qv.Get("limit"), 50, 1, 1000), clampInt(qv.Get("offset"), 0, 0, 1<<30)
	rows, err := queryRows(r.Context(), a.DB, `SELECT d.id, d.number, d.country, d.number_type, d.area_code, d.kyc_required, d.listed, d.status,
			d.provider_id, COALESCE(p.name,'') AS provider_name, d.carrier_id, d.customer_id, COALESCE(c.name,'') AS customer_name,
			d.setup_price, d.monthly_price, d.minute_price, d.setup_cost, d.monthly_cost, d.minute_cost,
			d.dest_type, d.sip_account_id, d.ivr_id, COALESCE(i.name,'') AS ivr, d.forward_to, d.forward_ip, d.failover_to, d.next_bill_on, d.reserved_at, d.created_at, d.connect_price,
			d.sms_enabled, d.sip_allowed, d.outbound_allowed, d.callerid_allowed, d.outbound_blocked, d.dedicated_ip, d.dedicated_port,
			IF(d.customer_id IS NULL, '', COALESCE(k.status,'none')) AS owner_kyc_status`+from+wsql+` ORDER BY d.number LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, n := range rows {
		n["kyc_required"], n["listed"] = num(n["kyc_required"]), num(n["listed"])
		for _, k := range []string{"sms_enabled", "sip_allowed", "outbound_allowed", "callerid_allowed", "outbound_blocked"} {
			n[k] = num(n[k])
		}
		if d, okD := n["next_bill_on"].(string); okD && len(d) > 10 {
			n["next_bill_on"] = d[:10]
		}
	}
	counts := map[string]int64{"total": 0}
	crows, err := a.DB.QueryContext(r.Context(), `SELECT status, COUNT(*) FROM dids d WHERE 1=1`+sw+` GROUP BY status`, sa...)
	if err == nil {
		for crows.Next() {
			var st string
			var n int64
			crows.Scan(&st, &n)
			counts[st] = n
			counts["total"] += n
		}
		crows.Close()
	}
	var cid, txt, can int64
	a.DB.QueryRowContext(r.Context(), `SELECT COALESCE(SUM(d.callerid_allowed=1 AND d.outbound_allowed=1 AND d.outbound_blocked=0 AND d.customer_id IS NOT NULL),0),
		COALESCE(SUM(d.sms_enabled=1),0), COALESCE(SUM(d.sms_enabled=1 AND d.status='active' AND d.customer_id IS NOT NULL),0) FROM dids d WHERE 1=1`+sw, sa...).Scan(&cid, &txt, &can)
	counts["callerid"], counts["texting"], counts["cantext"] = cid, txt, can
	out := map[string]any{"rows": rows, "total": total, "counts": counts}
	if hidePricesFor(r) {
		stripCosts(rows)
	}
	ok(w, out)
}

// numberAction moves a number through its life: assign, activate, suspend, block, unblock, release.
func (a *API) numberAction(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var in struct {
		Action     string `json:"action"`
		CustomerID int64  `json:"customer_id"`
		Note       string `json:"note"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	var cust sql.NullInt64
	var status string
	if err := a.DB.QueryRowContext(ctx, `SELECT customer_id, status FROM dids WHERE id=?`, id).Scan(&cust, &status); err != nil {
		fail(w, http.StatusNotFound, "Number not found.")
		return
	}
	if cust.Valid && !a.ownsCustomer(r, cust.Int64) {
		fail(w, http.StatusNotFound, "Number not found.")
		return
	}
	u := currentUser(r)
	by := "staff"
	if u != nil {
		by = u.Username
	}
	var msg string
	var err error
	switch in.Action {
	case "assign":
		if in.CustomerID == 0 || !a.ownsCustomer(r, in.CustomerID) {
			fail(w, http.StatusBadRequest, "Choose a customer.")
			return
		}
		msg, err = a.assignNumber(ctx, id, in.CustomerID, by)
	case "activate":
		msg, err = a.activateNumber(ctx, id, by, in.Note)
	case "suspend", "block", "unblock":
		msg, err = a.setNumberState(ctx, id, in.Action, by, in.Note)
	case "release", "unassign":
		if !cust.Valid {
			fail(w, http.StatusConflict, "This number is not given to a customer.")
			return
		}
		var refunded money.Micro
		refunded, err = a.releaseNumberRefund(ctx, id, 0, by)
		msg = "Number is back in stock."
		if refunded > 0 {
			msg = fmt.Sprintf("Number is back in stock. %s paid for it was given back to the customer.", currency.Text(refunded, currency.Code()))
		}
	default:
		fail(w, http.StatusBadRequest, "Unknown action.")
		return
	}
	if err != nil {
		a.writeError(w, err)
		return
	}
	a.audit(r, u, "number_"+in.Action, fmt.Sprintf("numbers #%d", id), in.Note)
	ok(w, map[string]any{"ok": true, "message": msg})
}

// assignNumber gives a number in stock to a customer. A KYC number waits, reserved, for staff to activate it.
func (a *API) assignNumber(ctx context.Context, id, custID int64, by string) (string, error) {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var number, status string
	var cust, prov, acID sql.NullInt64
	var kyc, acOwned bool
	if err := tx.QueryRowContext(ctx, `SELECT number, status, customer_id, kyc_required, provider_id, anycall_id, anycall_owned FROM dids WHERE id=? FOR UPDATE`, id).
		Scan(&number, &status, &cust, &kyc, &prov, &acID, &acOwned); err != nil {
		return "", err
	}
	if cust.Valid || status != "available" {
		return "", badInput("Only a number in stock can be given to a customer. Release it first.")
	}
	// an Any Call number not yet bought there is bought now, from the Any Call account's balance
	boughtAtAnycall := false
	if acID.Valid && !acOwned {
		set, _ := store.Settings(ctx, tx)
		got, err := anycall.BuyNumber(ctx, tx, set, acID.Int64, fmt.Sprintf("%d-%d-%d", id, custID, time.Now().UnixNano()))
		if err != nil {
			return "", badInput("Any Call did not sell this number: %v", err)
		}
		boughtAtAnycall = true
		kyc = kyc || strings.EqualFold(got.Status, "RESERVED")
		if _, err := tx.ExecContext(ctx, `UPDATE dids SET anycall_owned=1 WHERE id=?`, id); err != nil {
			return "", err
		}
	}
	today := clock.Date(time.Now())
	if kyc {
		_, err = tx.ExecContext(ctx, `UPDATE dids SET customer_id=?, status='reserved', reserved_at=UTC_TIMESTAMP(), next_bill_on=NULL, bill_day=0,
			dest_type='none', sip_account_id=NULL, ivr_id=NULL, forward_to='', forward_ip='', failover_to='' WHERE id=?`, custID, id)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE dids SET customer_id=?, status='active', reserved_at=NULL, next_bill_on=?, bill_day=?,
			dest_type='none', sip_account_id=NULL, ivr_id=NULL, forward_to='', forward_ip='', failover_to='' WHERE id=?`, custID, today.Format("2006-01-02"), today.Day(), id)
	}
	if err != nil {
		return "", err
	}
	note := "Given to the customer by staff. Monthly fee from today."
	if kyc {
		note = "Given to the customer by staff. Reserved until KYC is approved."
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO did_orders (did_id, number, customer_id, action, provider_id, note, created_by) VALUES (?,?,?,'assign',?,?,?)`,
		id, number, custID, prov, note, by); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	if boughtAtAnycall {
		a.routeAnycallNumber(acID.Int64, number)
	}
	if kyc {
		return "Number reserved for the customer. Activate it once their KYC is checked.", nil
	}
	return "Number given to the customer.", nil
}

// activateNumber brings a reserved (KYC) or suspended number live. Only staff do this: a KYC number
// is never activated by itself.
func (a *API) activateNumber(ctx context.Context, id int64, by, note string) (string, error) {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var number, status string
	var cust, prov sql.NullInt64
	var reservedAt sql.NullTime
	if err := tx.QueryRowContext(ctx, `SELECT number, status, customer_id, provider_id, reserved_at FROM dids WHERE id=? FOR UPDATE`, id).
		Scan(&number, &status, &cust, &prov, &reservedAt); err != nil {
		return "", err
	}
	if !cust.Valid {
		return "", badInput("Give the number to a customer first.")
	}
	today := clock.Date(time.Now())
	var what string
	switch status {
	case "reserved":
		// paid at purchase: the next month is due a month from now; given by staff: billed from today
		var paid int
		tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM did_orders WHERE did_id=? AND customer_id=? AND action='buy' AND created_at>=?`,
			id, cust.Int64, reservedAt.Time.Add(-time.Minute)).Scan(&paid)
		next := today
		if paid > 0 {
			next = jobs.NextBill(today, today.Day())
		}
		if _, err := tx.ExecContext(ctx, `UPDATE dids SET status='active', reserved_at=NULL, next_bill_on=?, bill_day=? WHERE id=?`,
			next.Format("2006-01-02"), today.Day(), id); err != nil {
			return "", err
		}
		var kyc string
		tx.QueryRowContext(ctx, `SELECT status FROM kyc_submissions WHERE customer_id=?`, cust.Int64).Scan(&kyc)
		what = "Activated by staff: KYC approved."
		if kyc != "approved" {
			what = "Activated by staff without approved KYC (waived)."
		}
	case "suspended", "blocked":
		if _, err := tx.ExecContext(ctx, `UPDATE dids SET status='active' WHERE id=?`, id); err != nil {
			return "", err
		}
		what = "Working again: turned on by staff."
	case "active":
		return "The number is already active.", nil
	default:
		return "", badInput("This number cannot be activated.")
	}
	if note != "" {
		what += " " + note
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO did_orders (did_id, number, customer_id, action, provider_id, note, created_by) VALUES (?,?,?,'activate',?,?,?)`,
		id, number, cust.Int64, prov, trimTo(what, 255), by); err != nil {
		return "", err
	}
	return "Number activated.", tx.Commit()
}

func (a *API) setNumberState(ctx context.Context, id int64, action, by, note string) (string, error) {
	var number, status string
	var cust sql.NullInt64
	if err := a.DB.QueryRowContext(ctx, `SELECT number, status, customer_id FROM dids WHERE id=?`, id).Scan(&number, &status, &cust); err != nil {
		return "", err
	}
	var to, what, msg string
	switch action {
	case "suspend":
		if status != "active" {
			return "", badInput("Only an active number can be suspended.")
		}
		to, what, msg = "suspended", "Paused by staff.", "Number suspended."
	case "block":
		if status == "blocked" {
			return "The number is already blocked.", nil
		}
		to, what, msg = "blocked", "Blocked by staff: calls are refused.", "Number blocked."
	case "unblock":
		if status != "blocked" {
			return "", badInput("This number is not blocked.")
		}
		to, what, msg = "available", "Unblocked by staff.", "Number unblocked."
		if cust.Valid {
			to = "active"
		}
	}
	if note != "" {
		what += " " + note
	}
	if _, err := a.DB.ExecContext(ctx, `UPDATE dids SET status=? WHERE id=?`, to, id); err != nil {
		return "", err
	}
	act := map[string]string{"suspend": "suspend", "block": "block", "unblock": "unblock"}[action]
	a.DB.ExecContext(ctx, `INSERT INTO did_orders (did_id, number, customer_id, action, note, created_by) VALUES (?,?,?,?,?,?)`,
		id, number, cust, act, trimTo(what, 255), by)
	return msg, nil
}

// ---------------------------------------------------------------- Provider

func (a *API) numberProvidersResource() *resource {
	return &resource{Path: "number-providers", Table: "number_providers", Screen: "numbers", HasCreated: true, Search: []string{"name", "ips", "note"}, Order: "name",
		Fields: []field{
			{Name: "name", Kind: kStr, Required: true, Max: 80},
			{Name: "ips", Kind: kStr, Max: 255},
			{Name: "note", Kind: kStr, Max: 255},
			{Name: "enabled", Kind: kBool},
			{Name: "setup_cost", Kind: kMoney},
			{Name: "monthly_cost", Kind: kMoney},
			{Name: "minute_cost", Kind: kMoney},
			{Name: "setup_price", Kind: kMoney},
			{Name: "monthly_price", Kind: kMoney},
			{Name: "minute_price", Kind: kMoney},
			{Name: "sms_only", Kind: kBool},
		},
		OnSaved: func(ctx context.Context, id int64, old map[string]any) error {
			_, err := jobs.SyncNumberProviders(ctx, a.DB) // IPs and on/off follow at the SIP edge at once
			return err
		},
		Check: func(ctx context.Context, r *http.Request, id int64, v map[string]any) error {
			if s, okS := v["ips"].(string); okS && s != "" {
				var clean []string
				for _, ip := range strings.FieldsFunc(s, func(c rune) bool { return c == ',' || c == ' ' || c == '\n' || c == ';' }) {
					if !validIPOrCIDR(ip) {
						return badInput("%q is not an IP address. Write addresses like 203.0.113.10, separated by commas.", ip)
					}
					clean = append(clean, ip)
				}
				v["ips"] = strings.Join(clean, ", ")
			}
			return nil
		},
	}
}

func validIPOrCIDR(s string) bool {
	host := s
	if i := strings.IndexByte(s, '/'); i > 0 {
		host = s[:i]
		if n, err := strconv.Atoi(s[i+1:]); err != nil || n < 0 || n > 128 {
			return false
		}
	}
	parts := strings.Split(host, ".")
	if len(parts) == 4 {
		for _, p := range parts {
			n, err := strconv.Atoi(p)
			if err != nil || n < 0 || n > 255 {
				return false
			}
		}
		return true
	}
	return strings.Count(host, ":") >= 2 && strings.Trim(host, "0123456789abcdefABCDEF:") == ""
}

// numberProvidersSummary lists providers with how many numbers each has in stock and in use.
func (a *API) numberProvidersSummary(w http.ResponseWriter, r *http.Request) {
	rows, err := queryRows(r.Context(), a.DB, `SELECT p.id, p.name, p.ips, p.note, p.enabled, p.setup_cost, p.monthly_cost, p.minute_cost,
			p.setup_price, p.monthly_price, p.minute_price, p.sms_only, COUNT(d.id) AS number_count, COALESCE(SUM(d.status='active'),0) AS active_count,
			COALESCE(SUM(d.status='available'),0) AS available_count
		FROM number_providers p LEFT JOIN dids d ON d.provider_id=p.id GROUP BY p.id ORDER BY p.name`)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, p := range rows {
		p["enabled"] = num(p["enabled"]) == 1
		p["sms_only"] = num(p["sms_only"]) == 1
		for _, k := range []string{"number_count", "active_count", "available_count"} {
			p[k] = num(p[k])
		}
	}
	if hidePricesFor(r) {
		stripCosts(rows)
	}
	ok(w, map[string]any{"rows": rows})
}

// numberProvidersUsage is incoming traffic and money per provider: what holders paid against what the provider costs.
func (a *API) numberProvidersUsage(w http.ResponseWriter, r *http.Request) {
	from, _, rng := numRange(r.URL.Query().Get("range"))
	fromS := from.Format("2006-01-02 15:04:05")
	rows, err := queryRows(r.Context(), a.DB, `SELECT p.id AS provider_id, p.name AS provider_name,
			(SELECT COUNT(*) FROM dids d WHERE d.provider_id=p.id) AS numbers,
			COALESCE(x.calls,0) AS calls, COALESCE(x.secs,0) AS secs, COALESCE(x.charge,0) + COALESCE(o.amount,0) AS revenue,
			COALESCE(x.cost,0) + COALESCE(o.cost,0) AS cost
		FROM number_providers p
		LEFT JOIN (SELECT d.provider_id, COUNT(*) calls, SUM(c.billsec) secs, SUM(c.charge) charge, SUM(c.cost) cost FROM cdrs c JOIN dids d ON d.id=c.did_id
			WHERE c.direction='in' AND c.started_at>=? GROUP BY d.provider_id) x ON x.provider_id=p.id
		LEFT JOIN (SELECT provider_id, SUM(IF(action='refund',-amount,amount)) amount, SUM(IF(action='refund',-cost,cost)) cost FROM did_orders
			WHERE created_at>=? AND action IN ('buy','renew','refund') GROUP BY provider_id) o ON o.provider_id=p.id
		ORDER BY p.name`, fromS, fromS)
	if err != nil {
		serverError(w, err)
		return
	}
	var tRev, tCost money.Micro
	var tCalls, tSecs int64
	for _, p := range rows {
		rev, cost := mic(p["revenue"]), mic(p["cost"])
		secs := num(p["secs"])
		p["numbers"], p["calls"], p["minutes"] = num(p["numbers"]), num(p["calls"]), float64(secs)/60
		p["revenue"], p["cost"], p["margin_amount"], p["margin"] = rev.String(), cost.String(), (rev - cost).String(), marginPct(rev, cost)
		delete(p, "secs")
		tRev, tCost, tCalls, tSecs = tRev+rev, tCost+cost, tCalls+num(p["calls"]), tSecs+secs
	}
	totals := map[string]any{"calls": tCalls, "minutes": float64(tSecs) / 60, "revenue": tRev.String(), "cost": tCost.String(),
		"margin_amount": (tRev - tCost).String(), "margin": marginPct(tRev, tCost)}
	out := map[string]any{"rows": rows, "totals": totals, "range": rng}
	if hidePricesFor(r) {
		stripCosts(out)
	}
	ok(w, out)
}

// providerOwed is what we owe each provider: the cost recorded on number orders and incoming minutes.
func (a *API) numberProviderPayments(w http.ResponseWriter, r *http.Request) {
	if hidePricesFor(r) {
		fail(w, http.StatusForbidden, "Your role does not show our costs.")
		return
	}
	ctx := r.Context()
	if pid := r.URL.Query().Get("provider_id"); pid != "" {
		entries, err := queryRows(ctx, a.DB, `SELECT * FROM (
				SELECT 'payment' AS type, created_at AS at, amount, kind, reference, note, created_by FROM number_provider_payments WHERE provider_id=?
				UNION ALL
				SELECT 'cost', created_at, -cost, action, number, note, created_by FROM did_orders WHERE provider_id=? AND cost<>0
			) t ORDER BY at DESC LIMIT 300`, pid, pid)
		if err != nil {
			serverError(w, err)
			return
		}
		ok(w, map[string]any{"entries": entries})
		return
	}
	rows, err := queryRows(ctx, a.DB, `SELECT p.id AS provider_id, p.name AS provider_name,
			COALESCE((SELECT SUM(IF(action='refund',-cost,cost)) FROM did_orders o WHERE o.provider_id=p.id),0)
			+ COALESCE((SELECT SUM(c.cost) FROM cdrs c JOIN dids d ON d.id=c.did_id WHERE c.direction='in' AND d.provider_id=p.id),0) AS owed,
			COALESCE((SELECT SUM(amount) FROM number_provider_payments x WHERE x.provider_id=p.id),0) AS paid,
			(SELECT MAX(created_at) FROM number_provider_payments x WHERE x.provider_id=p.id AND x.kind='payment') AS last_payment
		FROM number_providers p ORDER BY p.name`)
	if err != nil {
		serverError(w, err)
		return
	}
	var tOwed, tPaid money.Micro
	for _, p := range rows {
		owed, paid := mic(p["owed"]), mic(p["paid"])
		p["owed"], p["paid"], p["balance"] = owed.String(), paid.String(), (paid - owed).String()
		tOwed, tPaid = tOwed+owed, tPaid+paid
	}
	ok(w, map[string]any{"rows": rows, "totals": map[string]any{"owed": tOwed.String(), "paid": tPaid.String(), "balance": (tPaid - tOwed).String()}})
}

func (a *API) numberProviderPay(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProviderID int64  `json:"provider_id"`
		Amount     string `json:"amount"`
		Kind       string `json:"kind"`
		Reference  string `json:"reference"`
		Note       string `json:"note"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	amt, err := money.Parse(strings.TrimSpace(in.Amount))
	if err != nil || amt == 0 {
		fail(w, http.StatusBadRequest, "Write the amount, like 100.00.")
		return
	}
	if in.Kind != "adjust" {
		in.Kind = "payment"
		if amt < 0 {
			fail(w, http.StatusBadRequest, "A payment is more than 0. Use a correction to take money off.")
			return
		}
	} else if strings.TrimSpace(in.Note) == "" {
		fail(w, http.StatusBadRequest, "Say why you correct the balance.")
		return
	}
	var name string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT name FROM number_providers WHERE id=?`, in.ProviderID).Scan(&name); err != nil {
		fail(w, http.StatusNotFound, "Provider not found.")
		return
	}
	u := currentUser(r)
	by := ""
	if u != nil {
		by = u.Username
	}
	if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO number_provider_payments (provider_id, amount, kind, reference, note, created_by) VALUES (?,?,?,?,?,?)`,
		in.ProviderID, amt.String(), in.Kind, trimTo(strings.TrimSpace(in.Reference), 80), trimTo(strings.TrimSpace(in.Note), 255), by); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, u, "provider_payment", "number provider "+name, amt.String())
	ok(w, map[string]any{"ok": true})
}

// numberProviderStock adds numbers under a provider, with their prices and our cost.
func (a *API) numberProviderStock(w http.ResponseWriter, r *http.Request) {
	pid, okID := pathID(w, r)
	if !okID {
		return
	}
	var in struct {
		Numbers      string `json:"numbers"`
		Country      string `json:"country"`
		NumberType   string `json:"number_type"`
		AreaCode     string `json:"area_code"`
		KYC          bool   `json:"kyc_required"`
		Listed       *bool  `json:"listed"`
		SetupPrice   string `json:"setup_price"`
		MonthlyPrice string `json:"monthly_price"`
		MinutePrice  string `json:"minute_price"`
		SetupCost    string `json:"setup_cost"`
		MonthlyCost  string `json:"monthly_cost"`
		MinuteCost   string `json:"minute_cost"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	var prov struct{ name, sp, mp, np, sc, mc, nc string }
	if err := a.DB.QueryRowContext(ctx, `SELECT name, setup_price, monthly_price, minute_price, setup_cost, monthly_cost, minute_cost FROM number_providers WHERE id=?`, pid).
		Scan(&prov.name, &prov.sp, &prov.mp, &prov.np, &prov.sc, &prov.mc, &prov.nc); err != nil {
		fail(w, http.StatusNotFound, "Provider not found.")
		return
	}
	// the provider's rate for this number type, where set, comes before the provider's general default
	{
		t := in.NumberType
		if t == "" {
			t = "local"
		}
		var v [6]sql.NullString
		if a.DB.QueryRowContext(ctx, `SELECT setup_price, monthly_price, minute_price, setup_cost, monthly_cost, minute_cost
			FROM number_provider_rates WHERE provider_id=? AND number_type=?`, pid, t).Scan(&v[0], &v[1], &v[2], &v[3], &v[4], &v[5]) == nil {
			for i, dst := range []*string{&prov.sp, &prov.mp, &prov.np, &prov.sc, &prov.mc, &prov.nc} {
				if v[i].Valid {
					*dst = v[i].String
				}
			}
		}
	}
	// a blank price takes the provider's default
	pick := func(v, def, label string) (string, error) {
		v = strings.TrimSpace(v)
		if v == "" {
			v = def
		}
		m, err := money.Parse(v)
		if err != nil || m < 0 {
			return "", badInput("%s must be a price like 1.50.", label)
		}
		return m.String(), nil
	}
	vals := make([]string, 6)
	for i, x := range [][3]string{{in.SetupPrice, prov.sp, "Sell setup"}, {in.MonthlyPrice, prov.mp, "Sell monthly"}, {in.MinutePrice, prov.np, "Sell per minute"},
		{in.SetupCost, prov.sc, "Buy setup"}, {in.MonthlyCost, prov.mc, "Buy monthly"}, {in.MinuteCost, prov.nc, "Buy per minute"}} {
		v, err := pick(x[0], x[1], x[2])
		if err != nil {
			a.writeError(w, err)
			return
		}
		vals[i] = v
	}
	ntype := in.NumberType
	if ntype == "" {
		ntype = "local"
	}
	okType := false
	for _, t := range numberTypes {
		okType = okType || t == ntype
	}
	if !okType {
		fail(w, http.StatusBadRequest, "Unknown number type.")
		return
	}
	listed := in.Listed == nil || *in.Listed
	var added, skipped []string
	seen := map[string]bool{}
	for _, raw := range strings.FieldsFunc(in.Numbers, func(c rune) bool { return c == '\n' || c == ',' || c == ';' || c == '\t' || c == '\r' }) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		n := cleanNumber(raw)
		if len(n) < 5 || len(n) > 20 || seen[n] {
			if !seen[n] {
				skipped = append(skipped, raw)
			}
			continue
		}
		seen[n] = true
		res, err := a.DB.ExecContext(ctx, `INSERT IGNORE INTO dids (number, country, number_type, area_code, kyc_required, listed, provider_id,
				setup_price, monthly_price, minute_price, setup_cost, monthly_cost, minute_cost)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`, n, trimTo(strings.TrimSpace(in.Country), 60), ntype, trimTo(strings.TrimSpace(in.AreaCode), 10), in.KYC, listed, pid,
			vals[0], vals[1], vals[2], vals[3], vals[4], vals[5])
		if err != nil {
			serverError(w, err)
			return
		}
		if c, _ := res.RowsAffected(); c == 1 {
			added = append(added, n)
		} else {
			skipped = append(skipped, n)
		}
	}
	if len(added) == 0 && len(skipped) == 0 {
		fail(w, http.StatusBadRequest, "Paste at least one number, one per line, with the country code.")
		return
	}
	a.audit(r, currentUser(r), "stock_numbers", "number provider "+prov.name, fmt.Sprintf("%d added", len(added)))
	ok(w, map[string]any{"added": len(added), "skipped": len(skipped), "skipped_list": skipped[:min(len(skipped), 50)], "message": fmt.Sprintf("%d number(s) added under %s. %d skipped (already on the switch or not a number).", len(added), prov.name, len(skipped))})
}

// ---------------------------------------------------------------- Custom pricing

func (a *API) numberPricesResource() *resource {
	return &resource{Path: "number-prices", Table: "number_prices", Screen: "numbers", HasCreated: true, CustCol: "customer_id", Order: "id DESC",
		Fields: []field{
			{Name: "customer_id", Kind: kInt, Required: true, Filter: true},
			{Name: "scope", Kind: kEnum, Enum: []string{"all", "provider", "type", "number"}, Required: true},
			{Name: "provider_id", Kind: kInt},
			{Name: "number_type", Kind: kStr, Max: 10},
			{Name: "did_id", Kind: kInt},
			{Name: "setup_price", Kind: kMoney},
			{Name: "monthly_price", Kind: kMoney},
			{Name: "minute_price", Kind: kMoney},
			{Name: "connect_price", Kind: kMoney},
			{Name: "note", Kind: kStr, Max: 160},
		},
		Check: func(ctx context.Context, r *http.Request, id int64, v map[string]any) error {
			cur := map[string]any{}
			if id > 0 {
				rows, err := queryRows(ctx, a.DB, `SELECT scope, provider_id, number_type, did_id, setup_price, monthly_price, minute_price, connect_price FROM number_prices WHERE id=?`, id)
				if err == nil && len(rows) == 1 {
					cur = rows[0]
				}
			}
			get := func(k string) any {
				if x, okX := v[k]; okX {
					return x
				}
				return cur[k]
			}
			if get("setup_price") == nil && get("monthly_price") == nil && get("minute_price") == nil && get("connect_price") == nil {
				return badInput("Set at least one price. A blank price means the list price, so an override with every price blank changes nothing.")
			}
			scope := fmt.Sprint(get("scope"))
			switch scope {
			case "provider":
				if intOf(get("provider_id")) == 0 {
					return badInput("Choose a provider.")
				}
				v["did_id"], v["number_type"] = nil, ""
			case "type":
				t := fmt.Sprint(get("number_type"))
				okT := false
				for _, x := range numberTypes {
					okT = okT || x == t
				}
				if !okT {
					return badInput("Choose a number type.")
				}
				v["did_id"] = nil
			case "number":
				if intOf(get("did_id")) == 0 {
					return badInput("Choose a number.")
				}
				v["provider_id"], v["number_type"] = nil, ""
			default:
				v["provider_id"], v["did_id"], v["number_type"] = nil, nil, ""
			}
			return nil
		},
	}
}

// numberPricesAll lists every custom price with the customer, provider and number it is about.
func (a *API) numberPricesAll(w http.ResponseWriter, r *http.Request) {
	mf := newMF(r.URL.Query()).in("customer_id", "x.customer_id", mfID).in("scope", "x.scope", mfEnum("all", "provider", "type", "number"))
	if mf.refuse(w) {
		return
	}
	where, args := "1=1"+mf.sql, mf.args
	sw, sa := custScope(r, "x.customer_id")
	rows, err := queryRows(r.Context(), a.DB, `SELECT x.id, x.customer_id, c.name AS customer_name, x.scope, x.provider_id, COALESCE(p.name,'') AS provider_name,
			x.number_type, x.did_id, COALESCE(d.number,'') AS number, x.setup_price, x.monthly_price, x.minute_price, x.connect_price, x.note, x.created_at
		FROM number_prices x JOIN customers c ON c.id=x.customer_id LEFT JOIN number_providers p ON p.id=x.provider_id LEFT JOIN dids d ON d.id=x.did_id
		WHERE `+where+sw+` ORDER BY c.name, FIELD(x.scope,'number','type','provider','all'), x.id DESC LIMIT 2000`, append(args, sa...)...)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows})
}

// numberListPrices is the cheapest number in stock of each type, for reference next to custom prices.
func (a *API) numberListPrices(w http.ResponseWriter, r *http.Request) {
	rows, err := queryRows(r.Context(), a.DB, `SELECT number_type, MIN(setup_price) AS setup_from, MIN(monthly_price) AS monthly_from,
			MIN(minute_price) AS minute_from, COUNT(*) AS available
		FROM dids WHERE status='available' AND customer_id IS NULL AND listed=1 GROUP BY number_type ORDER BY FIELD(number_type,'local','tollfree','mobile','national','other')`)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, x := range rows {
		x["available"] = num(x["available"])
	}
	ok(w, map[string]any{"rows": rows})
}

// numberCustomerPreview shows what one customer pays for a number, after custom prices.
func (a *API) numberPricePreview(w http.ResponseWriter, r *http.Request) {
	cid, _ := strconv.ParseInt(r.URL.Query().Get("customer_id"), 10, 64)
	did, _ := strconv.ParseInt(r.URL.Query().Get("did_id"), 10, 64)
	if cid > 0 && !a.ownsCustomer(r, cid) {
		fail(w, http.StatusNotFound, "Customer not found.")
		return
	}
	p, err := jobs.PriceOf(r.Context(), a.DB, cid, did)
	if err != nil {
		fail(w, http.StatusNotFound, "Number not found.")
		return
	}
	ok(w, map[string]any{"setup_price": p.Setup.String(), "monthly_price": p.Monthly.String(), "minute_price": p.Minute.String(), "connect_price": p.Connect.String(), "custom": p.Overridden})
}

// numberProvidersWhitelist re-writes every enabled number provider's IPs at the SIP edge ("Whitelist all IPs").
func (a *API) numberProvidersWhitelist(w http.ResponseWriter, r *http.Request) {
	n, err := jobs.SyncNumberProviders(r.Context(), a.DB)
	if err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, currentUser(r), "whitelist_number_providers", "number providers", fmt.Sprintf("%d IPs", n))
	ok(w, map[string]any{"ips": n, "message": fmt.Sprintf("%d provider IP(s) whitelisted. Calls from them now reach your numbers.", n)})
}

// numberProviderRatesResource: a provider's default prices for one number type. Stocking a number of
// that type under the provider starts from these, then from the provider's own defaults.
func (a *API) numberProviderRatesResource() *resource {
	return &resource{Path: "number-provider-rates", Table: "number_provider_rates", Screen: "numbers", Order: "provider_id, number_type",
		Fields: []field{
			{Name: "provider_id", Kind: kInt, Required: true, Filter: true},
			{Name: "number_type", Kind: kEnum, Enum: numberTypes, Required: true},
			{Name: "setup_price", Kind: kMoney}, {Name: "monthly_price", Kind: kMoney}, {Name: "minute_price", Kind: kMoney},
			{Name: "setup_cost", Kind: kMoney}, {Name: "monthly_cost", Kind: kMoney}, {Name: "minute_cost", Kind: kMoney},
		},
	}
}
