package api

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"time"

	"anycall-switch/internal/money"
)

// dashMore adds the figures the Any Call style dashboard shows: this month and today split
// into outbound and inbound (calls plus number rentals), wallet totals, balances below zero,
// top destinations, the newest customers, a 24-hour call-volume series, recent calls and
// recent money, and the platform card. With only > 0 it adds just that customer's figures.
func (a *API) dashMore(ctx context.Context, r *http.Request, out map[string]any, sw string, sa []any, only int64) {
	hidden := currentUser(r).HidePrices
	now := time.Now().UTC()
	mStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	dStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	period := func(from time.Time) map[string]any {
		var calls, ans, bill, blocked, inCalls sql.NullInt64
		var oRev, oCost, iRev, iCost, rent sql.NullString
		a.DB.QueryRowContext(ctx, `SELECT COUNT(*), SUM(disposition='ANSWERED'), SUM(billsec), SUM(disposition='BLOCKED'), SUM(direction='in'),
			SUM(CASE WHEN direction='out' THEN charge END), SUM(CASE WHEN direction='out' THEN cost END),
			SUM(CASE WHEN direction='in' THEN charge END), SUM(CASE WHEN direction='in' THEN cost END)
			FROM cdrs WHERE started_at >= ?`+sw, append([]any{from}, sa...)...).
			Scan(&calls, &ans, &bill, &blocked, &inCalls, &oRev, &oCost, &iRev, &iCost)
		a.DB.QueryRowContext(ctx, `SELECT -SUM(amount) FROM ledger WHERE kind='number' AND created_at >= ?`+sw,
			append([]any{from}, sa...)...).Scan(&rent)
		or, _ := money.Parse(orZero(oRev.String))
		oc, _ := money.Parse(orZero(oCost.String))
		ir, _ := money.Parse(orZero(iRev.String))
		ic, _ := money.Parse(orZero(iCost.String))
		rt, _ := money.Parse(orZero(rent.String))
		p := map[string]any{
			"calls": calls.Int64, "billed_calls": ans.Int64, "blocked": blocked.Int64,
			"minutes":         fmtMinutes(bill.Int64),
			"revenue":         or.String(),
			"carrier_cost":    oc.String(),
			"margin":          (or - oc).String(),
			"inbound_revenue": (ir + rt).String(),
			"inbound_calls":   inCalls.Int64,
			"inbound_charges": ir.String(),
			"rentals":         rt.String(),
			"inbound_cost":    ic.String(),
			"inbound_margin":  (ir + rt - ic).String(),
		}
		if hidden {
			for _, k := range []string{"carrier_cost", "margin", "inbound_cost", "inbound_margin"} {
				delete(p, k)
			}
		}
		return p
	}
	month := period(mStart)
	month["label"] = now.Format("January 2006")
	out["month"] = month
	out["day"] = period(dStart)

	if only > 0 {
		var total sql.NullString
		a.DB.QueryRowContext(ctx, `SELECT SUM(charge) FROM cdrs WHERE customer_id=?`, only).Scan(&total)
		t, _ := money.Parse(orZero(total.String))
		out["charged_total"] = t.String()
		return
	}
	cs, ca := custScope(r, "c.id")

	var wallet sql.NullString
	a.DB.QueryRowContext(ctx, `SELECT SUM(balance) FROM customers c WHERE status='active'`+cs, ca...).Scan(&wallet)
	wl, _ := money.Parse(orZero(wallet.String))
	out["wallet"] = wl.String()

	risk := []map[string]any{}
	if rows, err := a.DB.QueryContext(ctx, `SELECT c.id, c.name, c.balance, c.credit_limit, c.currency, c.billing
		FROM customers c WHERE c.balance < 0`+cs+` ORDER BY c.balance LIMIT 20`, ca...); err == nil {
		for rows.Next() {
			var id int64
			var name, bal, lim, cur, billing string
			rows.Scan(&id, &name, &bal, &lim, &cur, &billing)
			b, _ := money.Parse(bal)
			l, _ := money.Parse(lim)
			critical := billing == "prepaid" || b < -l
			level := "Below zero"
			if critical {
				level = "Over limit"
			}
			risk = append(risk, map[string]any{"id": id, "name": name, "balance": b.String(), "credit_limit": l.String(),
				"currency": cur, "critical": critical, "level": level})
		}
		rows.Close()
	}
	out["at_risk"] = risk

	dests := []map[string]any{}
	if rows, err := a.DB.QueryContext(ctx, `SELECT destination, COUNT(*), COALESCE(SUM(disposition='ANSWERED'),0),
			COALESCE(SUM(billsec),0), COALESCE(SUM(charge),0)
		FROM cdrs WHERE started_at >= UTC_DATE() AND direction='out'`+sw+`
		GROUP BY destination ORDER BY COUNT(*) DESC LIMIT 8`, sa...); err == nil {
		for rows.Next() {
			var name, chg string
			var n, ans, bill int64
			rows.Scan(&name, &n, &ans, &bill, &chg)
			if name == "" {
				name = "Unknown"
			}
			dests = append(dests, map[string]any{"name": name, "calls": n, "answered": ans, "minutes": fmtMinutes(bill),
				"asr": round1(pct(ans, n)), "revenue": chg})
		}
		rows.Close()
	}
	out["destinations"] = dests

	custs := []map[string]any{}
	if rows, err := a.DB.QueryContext(ctx, `SELECT c.id, c.name, c.balance, c.currency, c.status, COALESCE(p.name,''),
			(SELECT COUNT(*) FROM sip_accounts s WHERE s.customer_id=c.id)
		FROM customers c LEFT JOIN rate_plans p ON p.id=c.rate_plan_id WHERE 1=1`+cs+` ORDER BY c.id DESC LIMIT 8`, ca...); err == nil {
		for rows.Next() {
			var id, nsip int64
			var name, bal, cur, st, plan string
			rows.Scan(&id, &name, &bal, &cur, &st, &plan, &nsip)
			custs = append(custs, map[string]any{"id": id, "name": name, "balance": bal, "currency": cur, "status": st, "plan": plan, "sip": nsip})
		}
		rows.Close()
	}
	out["customers"] = custs

	// 24 hourly buckets, oldest first, hours without calls included as zero
	byHour := map[string]map[string]any{}
	if rows, err := a.DB.QueryContext(ctx, `SELECT DATE_FORMAT(started_at,'%Y-%m-%dT%H:00:00Z') h, COUNT(*),
			COALESCE(SUM(disposition='ANSWERED'),0), COALESCE(SUM(disposition NOT IN ('ANSWERED','ON-NET')),0)
		FROM cdrs WHERE started_at >= UTC_TIMESTAMP() - INTERVAL 24 HOUR`+sw+` GROUP BY h ORDER BY h`, sa...); err == nil {
		for rows.Next() {
			var t string
			var n, ans, failed int64
			rows.Scan(&t, &n, &ans, &failed)
			byHour[t] = map[string]any{"t": t, "attempts": n, "answered": ans, "failed": failed}
		}
		rows.Close()
	}
	hours := make([]map[string]any, 0, 24)
	top := now.Truncate(time.Hour)
	for i := 23; i >= 0; i-- {
		t := top.Add(-time.Duration(i) * time.Hour).Format("2006-01-02T15:00:00Z")
		if b, ok := byHour[t]; ok {
			hours = append(hours, b)
		} else {
			hours = append(hours, map[string]any{"t": t, "attempts": 0, "answered": 0, "failed": 0})
		}
	}
	out["hourly"] = hours

	calls := []map[string]any{}
	if rows, err := a.DB.QueryContext(ctx, `SELECT d.id, d.started_at, d.direction, `+custNameSQL("c", "d.customer_id")+`, d.src, d.dst, d.disposition, d.billsec, d.charge
		FROM cdrs d LEFT JOIN customers c ON c.id=d.customer_id WHERE 1=1`+sw2(sw)+` ORDER BY d.id DESC LIMIT 8`, sa...); err == nil {
		for rows.Next() {
			var id, bill int64
			var at time.Time
			var dir, cust, src, dst, disp, chg string
			rows.Scan(&id, &at, &dir, &cust, &src, &dst, &disp, &bill, &chg)
			calls = append(calls, map[string]any{"id": id, "started_at": at, "direction": dir, "customer": cust, "src": src, "dst": dst,
				"disposition": disp, "billsec": bill, "charge": chg})
		}
		rows.Close()
	}
	out["recent_calls"] = calls

	moneyRows := []map[string]any{}
	ls, la := custScope(r, "l.customer_id")
	if rows, err := a.DB.QueryContext(ctx, `SELECT l.id, l.created_at, `+custNameSQL("c", "l.customer_id")+`, l.kind, l.amount, l.balance_after
		FROM ledger l LEFT JOIN customers c ON c.id=l.customer_id WHERE l.kind <> 'charge'`+ls+` ORDER BY l.id DESC LIMIT 6`, la...); err == nil {
		for rows.Next() {
			var id int64
			var at time.Time
			var name, kind, amt, after string
			rows.Scan(&id, &at, &name, &kind, &amt, &after)
			moneyRows = append(moneyRows, map[string]any{"id": id, "created_at": at, "customer": name, "kind": kind, "amount": amt, "balance_after": after})
		}
		rows.Close()
	}
	out["recent_money"] = moneyRows

	var plans, trunks, trunksOn, groups int64
	a.DB.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM rate_plans), (SELECT COUNT(*) FROM carriers),
		(SELECT COUNT(*) FROM carriers WHERE status='active'), (SELECT COUNT(*) FROM route_groups)`).Scan(&plans, &trunks, &trunksOn, &groups)
	out["platform"] = map[string]any{
		"plans": plans, "trunks": trunks, "trunks_active": trunksOn, "trunk_groups": groups,
		"ami_configured": a.AMI.Configured(), "ami_connected": a.AMI.Connected(),
		"database": a.DB.PingContext(ctx) == nil,
	}
}

// sw2 rewrites a "customer_id" scope for a query that aliases cdrs as d.
func sw2(sw string) string {
	if sw == "" {
		return ""
	}
	return " AND d." + sw[len(" AND "):]
}

func fmtMinutes(sec int64) string { return strconv.FormatFloat(float64(sec)/60, 'f', 1, 64) }

func round1(f float64) float64 { return float64(int64(f*10+0.5)) / 10 }

// liveStatus is what the top bar and footer show: database reachable and how fast, and
// whether the Asterisk manager is connected.
func (a *API) liveStatus(ctx context.Context) map[string]any {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	t := time.Now()
	dbOK := a.DB.PingContext(ctx) == nil
	return map[string]any{
		"db_ok": dbOK, "db_ms": time.Since(t).Milliseconds(),
		"ami_configured": a.AMI.Configured(), "ami_connected": a.AMI.Connected(),
	}
}
