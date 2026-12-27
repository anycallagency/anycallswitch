package api

import (
	"database/sql"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/clock"
	"anycall-switch/internal/money"
)

// custScope limits a query on a customer column to the staff member's own customers, those since deleted
// included: their money and call records stay.
func custScope(r *http.Request, col string) (string, []any) {
	u := currentUser(r)
	if u == nil || !u.OwnOnly {
		return "", nil
	}
	return " AND " + col + ` IN (` + withDeleted(`account_manager_id=?`) + `)`, []any{u.ID, u.ID}
}

// withDeleted selects the ids of the customers and deleted customers a condition is true for (its values are
// needed twice). The union is wrapped: as a plain IN (... UNION ...) MariaDB runs it again for every row.
func withDeleted(where string) string {
	return `SELECT id FROM (SELECT id FROM customers WHERE ` + where + ` UNION ALL SELECT id FROM deleted_customers WHERE ` + where + `) mine`
}

// hide removes buying prices and profit for roles that must not see them.
func hide(r *http.Request, rows ...map[string]any) {
	u := currentUser(r)
	if u == nil || !u.HidePrices {
		return
	}
	for _, row := range rows {
		for _, k := range []string{"cost", "buy_rate", "profit", "markup", "carrier"} {
			delete(row, k)
		}
	}
}

func pct(a, b int64) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) * 100 / float64(b)
}

func (a *API) dashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sw, sa := custScope(r, "customer_id")
	var only int64 // one customer's figures, for the customer page
	if v := r.URL.Query().Get("customer_id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		var one int
		if err == nil {
			err = a.DB.QueryRowContext(r.Context(), `SELECT 1 FROM customers WHERE id=?`, id).Scan(&one)
		}
		if err != nil || !a.ownsCustomer(r, id) {
			fail(w, http.StatusNotFound, "Customer not found.")
			return
		}
		only, sw, sa = id, " AND customer_id=?", []any{id}
	}
	type day struct {
		Day      string `json:"day"`
		Calls    int64  `json:"calls"`
		Answered int64  `json:"answered"`
		Minutes  string `json:"minutes"`
		Revenue  string `json:"revenue"`
		Profit   string `json:"profit"`
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT DATE(`+clock.SQLLocal("started_at", clock.DayStart(time.Now(), -13), time.Now())+`) d, COUNT(*), COALESCE(SUM(disposition='ANSWERED'),0),
			ROUND(COALESCE(SUM(billsec),0)/60,1), COALESCE(SUM(charge),0), COALESCE(SUM(charge-cost),0)
		FROM cdrs WHERE started_at >= `+clock.SQLDayStart(13)+sw+` GROUP BY d ORDER BY d`, sa...)
	if err != nil {
		serverError(w, err)
		return
	}
	series := []day{}
	for rows.Next() {
		var d day
		var dt time.Time
		rows.Scan(&dt, &d.Calls, &d.Answered, &d.Minutes, &d.Revenue, &d.Profit)
		d.Day = dt.Format("2006-01-02")
		if currentUser(r).HidePrices {
			d.Profit = ""
		}
		series = append(series, d)
	}
	rows.Close()

	var calls, answered, failed, billsec sql.NullInt64
	var revenue, cost sql.NullString
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*), SUM(disposition='ANSWERED'), SUM(disposition NOT IN ('ANSWERED','BUSY','NO ANSWER','CANCEL','ON-NET')),
		SUM(billsec), SUM(charge), SUM(cost) FROM cdrs WHERE started_at >= `+clock.SQLDayStart(0)+sw, sa...).
		Scan(&calls, &answered, &failed, &billsec, &revenue, &cost)
	rev, _ := money.Parse(orZero(revenue.String))
	cst, _ := money.Parse(orZero(cost.String))
	acd := 0.0
	if answered.Int64 > 0 {
		acd = float64(billsec.Int64) / float64(answered.Int64)
	}

	top := []map[string]any{}
	ts, ta := custScope(r, "d.customer_id")
	trows, err := a.DB.QueryContext(ctx, `SELECT d.customer_id, `+custNameSQL("c", "d.customer_id")+`, c.id IS NULL, COUNT(*), ROUND(COALESCE(SUM(d.billsec),0)/60,1), COALESCE(SUM(d.charge),0)
		FROM cdrs d LEFT JOIN customers c ON c.id=d.customer_id WHERE d.customer_id IS NOT NULL AND d.started_at >= `+clock.SQLDayStart(0)+ts+`
		GROUP BY d.customer_id ORDER BY SUM(d.charge) DESC LIMIT 5`, ta...)
	if err == nil {
		for trows.Next() {
			var id, n int64
			var name, mins, chg string
			var gone bool
			trows.Scan(&id, &name, &gone, &n, &mins, &chg)
			top = append(top, map[string]any{"id": id, "name": name, "deleted": gone, "calls": n, "minutes": mins, "revenue": chg})
		}
		trows.Close()
	}

	var customers, sip, carriers, lowBalance, pending int64
	cs, ca := custScope(r, "id")
	a.DB.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM customers WHERE status='active'`+cs+`),
		(SELECT COUNT(*) FROM sip_accounts WHERE status='active'), (SELECT COUNT(*) FROM carriers WHERE status='active'),
		(SELECT COUNT(*) FROM customers WHERE status='active' AND billing='prepaid' AND balance < GREATEST(low_balance_alert, 1)`+cs+`),
		(SELECT COUNT(*) FROM payments WHERE status='pending' AND provider='manual')`, append(ca, ca...)...).
		Scan(&customers, &sip, &carriers, &lowBalance, &pending)

	today := map[string]any{
		"calls": calls.Int64, "answered": answered.Int64, "failed": failed.Int64,
		"minutes": fmt.Sprintf("%.1f", float64(billsec.Int64)/60),
		"asr":     fmt.Sprintf("%.1f", pct(answered.Int64, calls.Int64)), "acd": fmt.Sprintf("%.0f", acd),
		"revenue": rev.String(), "cost": cst.String(), "profit": (rev - cst).String(),
	}
	hide(r, today)
	out := map[string]any{
		"today":        today,
		"live":         len(a.Engine.Live()),
		"series":       series,
		"top":          top,
		"counts":       map[string]int64{"customers": customers, "sip_accounts": sip, "carriers": carriers, "low_balance": lowBalance, "pending_payments": pending},
		"server":       serverStats(a.DataDir),
		"version":      a.Version,
		"generated_at": time.Now().UTC(),
	}
	a.dashMore(ctx, r, out, sw, sa, only)
	ok(w, out)
}

// summary is the one report that replaces MagnusBilling's thirteen summary screens.
// group = day|month|none, by = customer|carrier|prefix|destination|manager|plan|none.
func (a *API) summary(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, to := dateRange(q.Get("from"), q.Get("to"))
	at := clock.SQLLocal("d.started_at", from, to)
	period := map[string]string{"day": "DATE(" + at + ")", "month": "DATE_FORMAT(" + at + ",'%Y-%m')", "none": "''"}[q.Get("group")]
	if period == "" {
		period = "DATE(" + at + ")"
	}
	keyExpr, join := "''", ""
	switch q.Get("by") {
	case "customer":
		keyExpr, join = "COALESCE(NULLIF("+custNameSQL("c", "d.customer_id")+",''),'(unknown)')", " LEFT JOIN customers c ON c.id=d.customer_id"
	case "carrier":
		if currentUser(r).HidePrices {
			fail(w, http.StatusForbidden, "Your role cannot see carriers.")
			return
		}
		keyExpr, join = "COALESCE(k.name,'(no carrier)')", " LEFT JOIN carriers k ON k.id=d.carrier_id"
	case "prefix":
		keyExpr = "d.prefix"
	case "destination":
		keyExpr = "COALESCE(NULLIF(d.destination,''),'(unnamed)')"
	case "manager":
		keyExpr, join = "COALESCE(m.username,'(no manager)')", ` LEFT JOIN customers c ON c.id=d.customer_id
			LEFT JOIN deleted_customers dc ON dc.id=d.customer_id LEFT JOIN admin_users m ON m.id=COALESCE(c.account_manager_id, dc.account_manager_id)`
	case "plan":
		keyExpr, join = "COALESCE(p.name,'(no plan)')", " LEFT JOIN rate_plans p ON p.id=d.rate_plan_id"
	case "direction":
		keyExpr = "IF(d.direction='in','Inbound','Outbound')"
	}
	where, args := []string{"d.started_at >= ?", "d.started_at < ?"}, []any{from, to}
	more, margs, err := cdrIDFilters(q, "customer_id", "carrier_id", "direction")
	if badFilter(w, err) {
		return
	}
	where, args = append(where, more...), append(args, margs...)
	sw, sa := custScope(r, "d.customer_id")
	table := "cdrs"
	if q.Get("archive") == "1" {
		table = "cdrs_archive"
	}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT `+period+` p, `+keyExpr+` k, COUNT(*), COALESCE(SUM(d.disposition='ANSWERED'),0),
			COALESCE(SUM(d.disposition NOT IN ('ANSWERED','BUSY','NO ANSWER','CANCEL','ON-NET')),0),
			COALESCE(SUM(d.billsec),0), COALESCE(SUM(d.charge),0), COALESCE(SUM(d.cost),0)
		FROM `+table+` d`+join+` WHERE `+strings.Join(where, " AND ")+sw+` GROUP BY p, k ORDER BY p DESC, SUM(d.charge) DESC LIMIT 5000`, append(args, sa...)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	var tCalls, tAns, tFail, tSecs int64
	var tRev, tCost money.Micro
	for rows.Next() {
		var p, k, rev, cost string
		var calls, ans, failed, secs int64
		rows.Scan(&p, &k, &calls, &ans, &failed, &secs, &rev, &cost)
		rv, _ := money.Parse(rev)
		cs, _ := money.Parse(cost)
		tCalls, tAns, tFail, tSecs, tRev, tCost = tCalls+calls, tAns+ans, tFail+failed, tSecs+secs, tRev+rv, tCost+cs
		out = append(out, summaryRow(p, k, calls, ans, failed, secs, rv, cs))
	}
	total := summaryRow("", "Total", tCalls, tAns, tFail, tSecs, tRev, tCost)
	hide(r, out...)
	hide(r, total)
	ok(w, map[string]any{"rows": out, "total": total})
}

func summaryRow(p, k string, calls, ans, failed, secs int64, rv, cs money.Micro) map[string]any {
	acd := 0.0
	if ans > 0 {
		acd = float64(secs) / float64(ans)
	}
	markup := ""
	if cs > 0 {
		markup = fmt.Sprintf("%.1f", float64(rv-cs)*100/float64(cs))
	}
	return map[string]any{"period": p, "key": k, "calls": calls, "answered": ans, "failed": failed,
		"minutes": fmt.Sprintf("%.1f", float64(secs)/60), "asr": fmt.Sprintf("%.1f", pct(ans, calls)), "acd": fmt.Sprintf("%.0f", acd),
		"revenue": rv.String(), "cost": cs.String(), "profit": (rv - cs).String(), "markup": markup}
}

func (a *API) cdrs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, to := dateRange(q.Get("from"), q.Get("to"))
	where := []string{"d.started_at >= ?", "d.started_at < ?"}
	args := []any{from, to}
	more, margs, err := cdrIDFilters(q, "customer_id", "carrier_id", "sip_account_id", "did_id", "direction", "status")
	if badFilter(w, err) {
		return
	}
	where, args = append(where, more...), append(args, margs...)
	if v := strings.TrimSpace(q.Get("dst")); v != "" {
		where, args = append(where, "d.dst LIKE ?"), append(args, strings.TrimPrefix(v, "+")+"%")
	}
	if v := strings.TrimSpace(q.Get("src")); v != "" {
		where, args = append(where, "d.src LIKE ?"), append(args, "%"+v+"%")
	}
	sw, sa := custScope(r, "d.customer_id")
	w2 := strings.Join(where, " AND ") + sw
	args = append(args, sa...)
	table := "cdrs"
	if q.Get("archive") == "1" {
		table = "cdrs_archive"
	}
	var total, answered, secs sql.NullInt64
	var charge, cost sql.NullString
	if err := a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*), SUM(d.disposition='ANSWERED'), SUM(d.billsec), SUM(d.charge), SUM(d.cost)
		FROM `+table+` d WHERE `+w2, args...).Scan(&total, &answered, &secs, &charge, &cost); err != nil {
		serverError(w, err)
		return
	}
	limit := clampInt(q.Get("limit"), 100, 1, 1000)
	offset := clampInt(q.Get("offset"), 0, 0, 1<<30)
	rows, err := a.DB.QueryContext(r.Context(), `SELECT d.id, d.uniqueid, d.started_at, d.answered_at, d.ended_at, d.src, d.dst, d.prefix, d.destination,
			d.duration, d.billsec, d.disposition, d.sip_code, d.hangup_cause, d.hangup_side, d.attempts, d.reason, d.sell_rate, d.buy_rate,
			d.charge, d.cost, `+custNameSQL("c", "d.customer_id")+`, COALESCE(k.name,''), COALESCE(s.username,''), d.customer_id,
			d.direction, COALESCE(n.number,'')
		FROM `+table+` d LEFT JOIN customers c ON c.id=d.customer_id LEFT JOIN carriers k ON k.id=d.carrier_id
		LEFT JOIN sip_accounts s ON s.id=d.sip_account_id LEFT JOIN dids n ON n.id=d.did_id
		WHERE `+w2+` ORDER BY d.started_at DESC, d.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var custID sql.NullInt64
		var started, ended time.Time
		var answeredAt sql.NullTime
		var uid, src, dst, prefix, dest, disp, side, reason, sell, buy, chg, cst, cust, carrier, sipUser, dir, didNum string
		var dur, bill, attempts int
		var code, cause sql.NullInt64
		if err := rows.Scan(&id, &uid, &started, &answeredAt, &ended, &src, &dst, &prefix, &dest, &dur, &bill, &disp, &code, &cause, &side,
			&attempts, &reason, &sell, &buy, &chg, &cst, &cust, &carrier, &sipUser, &custID, &dir, &didNum); err != nil {
			serverError(w, err)
			return
		}
		row := map[string]any{"id": id, "uniqueid": uid, "started_at": started, "ended_at": ended, "src": src, "dst": dst, "prefix": prefix,
			"destination": dest, "duration": dur, "billsec": bill, "disposition": disp, "hangup_side": side, "attempts": attempts, "reason": reason,
			"sell_rate": sell, "buy_rate": buy, "charge": chg, "cost": cst, "customer": cust, "customer_id": custID.Int64, "carrier": carrier,
			"sip_account": sipUser, "sip_code": nil, "hangup_cause": nil, "answered_at": nil, "direction": dir, "did": didNum}
		if code.Valid {
			row["sip_code"] = code.Int64
		}
		if cause.Valid {
			row["hangup_cause"] = cause.Int64
		}
		if answeredAt.Valid {
			row["answered_at"] = answeredAt.Time
		}
		out = append(out, row)
	}
	rv, _ := money.Parse(orZero(charge.String))
	cs, _ := money.Parse(orZero(cost.String))
	totals := map[string]any{"calls": total.Int64, "answered": answered.Int64, "minutes": fmt.Sprintf("%.1f", float64(secs.Int64)/60),
		"asr": fmt.Sprintf("%.1f", pct(answered.Int64, total.Int64)), "charge": rv.String(), "cost": cs.String(), "profit": (rv - cs).String()}
	hide(r, out...)
	hide(r, totals)
	ok(w, map[string]any{"rows": out, "total": total.Int64, "totals": totals})
}

// diagnose explains one call: every carrier tried, what each answered, and why the call ended.
func (a *API) diagnose(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	table := "cdrs"
	if r.URL.Query().Get("archive") == "1" {
		table = "cdrs_archive"
	}
	var uid, disp, reason, dst, dest, prefix, sell string
	var cust sql.NullInt64
	var plan sql.NullString
	err := a.DB.QueryRowContext(r.Context(), `SELECT d.uniqueid, d.disposition, d.reason, d.dst, d.destination, d.prefix, d.sell_rate, d.customer_id, p.name
		FROM `+table+` d LEFT JOIN rate_plans p ON p.id=d.rate_plan_id WHERE d.id=?`, id).Scan(&uid, &disp, &reason, &dst, &dest, &prefix, &sell, &cust, &plan)
	if err != nil || (cust.Valid && !a.ownsCustomer(r, cust.Int64)) {
		fail(w, http.StatusNotFound, "Call not found.")
		return
	}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT t.seq, IF(t.carrier_id IS NULL, '', COALESCE(k.name,'(deleted carrier)')), t.started_at, t.seconds, t.dial_status, t.sip_code, t.hangup_cause, t.note
		FROM cdr_attempts t LEFT JOIN carriers k ON k.id=t.carrier_id WHERE t.uniqueid=? ORDER BY t.seq`, uid)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	tries := []map[string]any{}
	for rows.Next() {
		var seq, secs int
		var name, status, note string
		var at time.Time
		var code, cause sql.NullInt64
		rows.Scan(&seq, &name, &at, &secs, &status, &code, &cause, &note)
		t := map[string]any{"seq": seq, "carrier": name, "started_at": at, "seconds": secs, "status": status, "note": note, "sip_code": nil, "hangup_cause": nil}
		if code.Valid {
			t["sip_code"] = code.Int64
		}
		if cause.Valid {
			t["hangup_cause"] = cause.Int64
		}
		tries = append(tries, t)
	}
	tries, path := splitTries(tries, currentUser(r).HidePrices)
	ok(w, map[string]any{"disposition": disp, "reason": reason, "dst": dst, "destination": dest, "prefix": prefix,
		"sell_rate": sell, "plan": plan.String, "tries": tries, "ivr": path})
}

// splitTries parts the lines of a call's record: what was tried to connect the call, and the way through an
// IVR. When an IVR took the call, every line without a carrier is a step of that way ("Rang alice: noanswer.").
func splitTries(all []map[string]any, hideNames bool) (tries, path []map[string]any) {
	menu := slices.ContainsFunc(all, func(t map[string]any) bool { return t["status"] == "IVR" })
	tries, path = []map[string]any{}, []map[string]any{}
	for _, t := range all {
		switch {
		case menu && t["carrier"] == "":
			path = append(path, map[string]any{"seq": t["seq"], "started_at": t["started_at"], "note": t["note"]})
			continue
		case hideNames && t["carrier"] != "":
			t["carrier"] = fmt.Sprintf("Carrier %v", t["seq"])
		}
		tries = append(tries, t)
	}
	return tries, path
}

// carrierHealth counts carrier answers by SIP code since a time (the Reset button moves that time).
func (a *API) carrierHealth(w http.ResponseWriter, r *http.Request) {
	if currentUser(r).HidePrices {
		fail(w, http.StatusForbidden, "Your role cannot see carriers.")
		return
	}
	since := time.Now().UTC().Add(-24 * time.Hour)
	if v := r.URL.Query().Get("since"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			since = t.UTC()
		}
	}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT k.id, k.name, t.dial_status, COALESCE(t.sip_code,0), COUNT(*)
		FROM cdr_attempts t JOIN carriers k ON k.id=t.carrier_id WHERE t.started_at >= ?
		GROUP BY k.id, k.name, t.dial_status, t.sip_code ORDER BY k.name, COUNT(*) DESC`, since)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	type agg struct {
		ID                                     int64            `json:"carrier_id"`
		Name                                   string           `json:"carrier"`
		Tries, Answered, Busy, Failed, Skipped int64            `json:"-"`
		Codes                                  []map[string]any `json:"codes"`
	}
	byID := map[int64]*agg{}
	var order []int64
	for rows.Next() {
		var id, n int64
		var name, status string
		var code int
		rows.Scan(&id, &name, &status, &code, &n)
		g := byID[id]
		if g == nil {
			g = &agg{ID: id, Name: name}
			byID[id] = g
			order = append(order, id)
		}
		switch status {
		case "SKIPPED":
			g.Skipped += n
			continue
		case "ANSWER":
			g.Answered += n
		case "BUSY", "NOANSWER", "CANCEL":
			g.Busy += n
		default:
			g.Failed += n
		}
		g.Tries += n
		g.Codes = append(g.Codes, map[string]any{"status": status, "sip_code": code, "count": n})
	}
	out := []map[string]any{}
	for _, id := range order {
		g := byID[id]
		health := "good"
		fp := pct(g.Failed, g.Tries)
		if g.Tries >= 10 && fp > 50 {
			health = "bad"
		} else if g.Tries >= 10 && fp > 20 {
			health = "watch"
		}
		out = append(out, map[string]any{"carrier_id": g.ID, "carrier": g.Name, "tries": g.Tries, "answered": g.Answered, "busy": g.Busy,
			"failed": g.Failed, "skipped": g.Skipped, "asr": fmt.Sprintf("%.1f", pct(g.Answered, g.Tries)),
			"failed_pct": fmt.Sprintf("%.1f", fp), "health": health, "codes": g.Codes})
	}
	ok(w, map[string]any{"since": since, "rows": out})
}
