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

	"anycall-switch/internal/clock"
	"anycall-switch/internal/currency"
	"anycall-switch/internal/dialer"
	"anycall-switch/internal/money"
	"anycall-switch/internal/rating"
	"anycall-switch/internal/store"
)

// Reseller billing (Recharge, Refill, Transactions) and rates (Buy Rates, My Plans, Rate Simulator).

// ---------------------------------------------------------------- recharge: money into the reseller wallet

func (a *API) rpRecharge(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := resellerID(r)
	out := map[string]any{}
	out["wallet"], _ = cliRow(ctx, a.DB, `SELECT balance, credit_limit, currency, total_funded FROM resellers WHERE id=?`, id)
	out["tiles"], _ = cliRow(ctx, a.DB, `SELECT
		(SELECT COALESCE(SUM(amount),0) FROM reseller_ledger WHERE reseller_id=? AND kind='topup' AND created_at >= UTC_TIMESTAMP() - INTERVAL 30 DAY) AS topped_up_30d,
		(SELECT COALESCE(SUM(amount),0) FROM reseller_topups WHERE reseller_id=? AND status='pending') AS pending_amount,
		(SELECT COUNT(*) FROM reseller_topups WHERE reseller_id=? AND status='pending') AS pending_count`, id, id, id)
	out["methods"], _ = cliRows(ctx, a.DB, `SELECT id, provider, name, min_amount, max_amount, fee_percent, instructions FROM payment_methods
		WHERE status='active' ORDER BY id`)
	out["rows"], _ = cliRows(ctx, a.DB, `SELECT t.id, t.amount, t.reference, t.note, t.status, m.name AS method, t.created_at, t.decided_at
		FROM reseller_topups t LEFT JOIN payment_methods m ON m.id=t.payment_method_id WHERE t.reseller_id=? ORDER BY t.id DESC LIMIT 200`, id)
	ok(w, out)
}

// rpRechargeCreate records a recharge request; staff approve it once the money arrives.
func (a *API) rpRechargeCreate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in struct {
		MethodID  int64  `json:"payment_method_id"`
		Amount    string `json:"amount"`
		Reference string `json:"reference"`
		Note      string `json:"note"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	amt, err := money.Parse(in.Amount)
	if err != nil || amt <= 0 {
		fail(w, http.StatusBadRequest, "Enter an amount like 100.")
		return
	}
	var method sql.NullInt64
	if in.MethodID > 0 {
		var minRaw, maxRaw []byte
		err := a.DB.QueryRowContext(ctx, `SELECT min_amount, max_amount FROM payment_methods WHERE id=? AND status='active'`, in.MethodID).Scan(&minRaw, &maxRaw)
		if err != nil {
			fail(w, http.StatusBadRequest, "Pick a payment method from the list.")
			return
		}
		lo, _ := money.Parse(string(minRaw))
		hi, _ := money.Parse(string(maxRaw))
		if amt < lo || (hi > 0 && amt > hi) {
			fail(w, http.StatusBadRequest, fmt.Sprintf("This method takes amounts from %s to %s.", lo, hi))
			return
		}
		method = sql.NullInt64{Int64: in.MethodID, Valid: true}
	}
	var pending int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM reseller_topups WHERE reseller_id=? AND status='pending'`, resellerID(r)).Scan(&pending)
	if pending >= 10 {
		fail(w, http.StatusTooManyRequests, "You already have 10 recharges waiting for confirmation.")
		return
	}
	res, err := a.DB.ExecContext(ctx, `INSERT INTO reseller_topups (reseller_id, payment_method_id, amount, reference, note) VALUES (?,?,?,?,?)`,
		resellerID(r), method, amt.String(), trimTo(strings.TrimSpace(in.Reference), 120), trimTo(strings.TrimSpace(in.Note), 255))
	if err != nil {
		serverError(w, err)
		return
	}
	id, _ := res.LastInsertId()
	a.audit(r, nil, "reseller_recharge_request", fmt.Sprintf("recharge #%d", id), fmt.Sprintf("reseller #%d %s", resellerID(r), amt))
	ok(w, map[string]any{"id": id, "status": "pending"})
}

// ---------------------------------------------------------------- refill: credit to the reseller's customers

func (a *API) rpRefill(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := resellerID(r)
	res, err := cliRow(ctx, a.DB, `SELECT balance, total_funded, refilled_total, refill_factor FROM resellers WHERE id=?`, id)
	if err != nil || res == nil {
		serverError(w, fmt.Errorf("reseller %d: %v", id, err))
		return
	}
	factor := refillFactor(ctx, a.DB, res["refill_factor"])
	room, limit, unlimited := cliRefillRoom(factor, cliMoney(res["total_funded"]), cliMoney(res["refilled_total"]))
	tiles, _ := cliRow(ctx, a.DB, `SELECT COALESCE(SUM(CASE WHEN kind='refill' THEN amount ELSE 0 END),0) AS refilled,
		COALESCE(SUM(CASE WHEN kind='takeback' THEN -amount ELSE 0 END),0) AS taken_back,
		COUNT(DISTINCT CASE WHEN kind='refill' THEN customer_id END) AS customers_funded
		FROM reseller_ledger WHERE reseller_id=? AND kind IN ('refill','takeback')`, id)
	if tiles == nil {
		tiles = map[string]any{}
	}
	tiles["room"], tiles["limit"], tiles["unlimited"], tiles["factor"] = room.String(), limit.String(), unlimited, factor
	tiles["total_funded"], tiles["refilled_total"] = res["total_funded"], res["refilled_total"]
	rows, _ := cliRows(ctx, a.DB, `SELECT l.id, l.kind, l.amount, l.customer_id, `+custNameSQL("c", "l.customer_id")+` AS customer, l.customer_balance_after, l.note, l.created_by, l.created_at
		FROM reseller_ledger l LEFT JOIN customers c ON c.id=l.customer_id WHERE l.reseller_id=? AND l.kind IN ('refill','takeback')
		ORDER BY l.id DESC LIMIT 200`, id)
	custs, _ := cliRows(ctx, a.DB, `SELECT id, name, balance, billing, status FROM customers WHERE reseller_id=? ORDER BY name`, id)
	ok(w, map[string]any{"tiles": tiles, "rows": rows, "customers": custs})
}

// rpRefillCreate gives a customer credit (refill) or takes unused credit back. The
// wallet is not charged: it pays only for calls. Refills are capped at the total
// ever funded into the wallet times the refill factor.
func (a *API) rpRefillCreate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	resID := resellerID(r)
	var in struct {
		CustomerID int64  `json:"customer_id"`
		Amount     string `json:"amount"`
		Action     string `json:"action"`
		Note       string `json:"note"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	amt, err := money.Parse(in.Amount)
	if err != nil || amt <= 0 {
		fail(w, http.StatusBadRequest, "Enter an amount above 0, like 10.")
		return
	}
	if in.Action == "" {
		in.Action = "refill"
	}
	if in.Action != "refill" && in.Action != "takeback" {
		fail(w, http.StatusBadRequest, "Action must be refill or takeback.")
		return
	}
	if !a.rpOwnsCustomer(ctx, resID, in.CustomerID) {
		fail(w, http.StatusBadRequest, "Pick one of your customers.")
		return
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	var balRaw, fundedRaw, refilledRaw []byte
	var factorRaw sql.NullString
	var username string
	if err := tx.QueryRowContext(ctx, `SELECT balance, total_funded, refilled_total, refill_factor, username FROM resellers WHERE id=? FOR UPDATE`, resID).
		Scan(&balRaw, &fundedRaw, &refilledRaw, &factorRaw, &username); err != nil {
		serverError(w, err)
		return
	}
	wallet, _ := money.Parse(string(balRaw))
	funded, _ := money.Parse(string(fundedRaw))
	refilled, _ := money.Parse(string(refilledRaw))
	var own any
	if factorRaw.Valid {
		own = factorRaw.String
	}
	room, _, unlimited := cliRefillRoom(refillFactor(ctx, tx, own), funded, refilled)
	delta := amt
	if in.Action == "refill" {
		if !unlimited && amt > room {
			fail(w, http.StatusBadRequest, fmt.Sprintf("That is more than your refill limit allows. You can give %s more. Recharge your wallet to raise the limit.", cliAmount(room)))
			return
		}
	} else {
		var cb []byte
		tx.QueryRowContext(ctx, `SELECT balance FROM customers WHERE id=? FOR UPDATE`, in.CustomerID).Scan(&cb)
		have, _ := money.Parse(string(cb))
		have = max(have-dialer.Held(in.CustomerID), 0) // what calls in progress hold is not unused
		if amt > have {
			fail(w, http.StatusBadRequest, fmt.Sprintf("The customer has only %s of unused credit to take back.", cliAmount(have)))
			return
		}
		delta = -amt
	}
	note := strings.TrimSpace(in.Note)
	if note == "" {
		note = map[string]string{"refill": "Refill by your provider", "takeback": "Credit taken back by your provider"}[in.Action]
	}
	_, custAfter, err := creditTx(ctx, tx, in.CustomerID, delta, "reseller", note, "reseller:"+username, true)
	if err != nil {
		a.writeError(w, err)
		return
	}
	if _, err := tx.ExecContext(ctx, `UPDATE resellers SET refilled_total=refilled_total+? WHERE id=?`, delta.String(), resID); err != nil {
		serverError(w, err)
		return
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO reseller_ledger (reseller_id, kind, amount, balance_before, balance_after, customer_id, customer_balance_after, note, created_by)
		VALUES (?,?,?,?,?,?,?,?,?)`, resID, in.Action, delta.String(), wallet.String(), wallet.String(), in.CustomerID, custAfter.String(), trimTo(note, 255), trimTo(username, 64)); err != nil {
		serverError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	dialer.Posted(in.CustomerID, -delta)
	a.audit(r, nil, "reseller_"+in.Action, fmt.Sprintf("customer #%d", in.CustomerID), fmt.Sprintf("reseller #%d %s", resID, delta))
	ok(w, map[string]any{"ok": true, "customer_balance": custAfter.String()})
}

// ---------------------------------------------------------------- transactions

func (a *API) rpTransactions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := resellerID(r)
	q := r.URL.Query()
	tab := q.Get("tab")
	from := time.Now().UTC().AddDate(0, 0, -90)
	to := time.Now().UTC().Add(24 * time.Hour)
	if q.Get("from") != "" || q.Get("to") != "" {
		from, to = dateRange(q.Get("from"), q.Get("to"))
	}
	rows := []map[string]any{}
	add := func(list []map[string]any) { rows = append(rows, list...) }
	walletKinds := map[string]string{"wallet": "'topup','adjust','refund'", "refills": "'refill','takeback'", "adjust": "'adjust','refund'",
		"all": "'topup','adjust','refund','refill','takeback'"}
	if kinds, has := walletKinds[rpTab(tab)]; has {
		list, err := cliRows(ctx, a.DB, `SELECT CONCAT('W', l.id) AS ref, l.created_at AS at, UPPER(l.kind) AS type,
			IF(l.kind IN ('refill','takeback'), 'customer', 'wallet') AS side, `+custNameSQL("c", "l.customer_id")+` AS customer, l.amount,
			IF(l.kind IN ('refill','takeback'), NULL, l.balance_before) AS before_balance,
			IF(l.kind IN ('refill','takeback'), l.customer_balance_after, l.balance_after) AS after_balance, l.note, l.created_by AS by_whom
			FROM reseller_ledger l LEFT JOIN customers c ON c.id=l.customer_id
			WHERE l.reseller_id=? AND l.kind IN (`+kinds+`) AND l.created_at>=? AND l.created_at<? ORDER BY l.id DESC LIMIT 1000`, id, from, to)
		if err != nil {
			serverError(w, err)
			return
		}
		add(list)
	}
	if tab == "customers" {
		list, err := cliRows(ctx, a.DB, `SELECT CONCAT('C', l.id) AS ref, l.created_at AS at, UPPER(l.kind) AS type, 'customer' AS side,
			`+custNameSQL("c", "l.customer_id")+` AS customer, l.amount, NULL AS before_balance, l.balance_after AS after_balance, l.note, l.created_by AS by_whom
			FROM ledger l LEFT JOIN customers c ON c.id=l.customer_id LEFT JOIN deleted_customers x ON x.id=l.customer_id
			WHERE COALESCE(c.reseller_id, x.reseller_id)=? AND l.created_at>=? AND l.created_at<?
			ORDER BY l.id DESC LIMIT 1000`, id, from, to)
		if err != nil {
			serverError(w, err)
			return
		}
		add(list)
	}
	if tab == "usage" || rpTab(tab) == "all" {
		day := "DATE(" + clock.SQLLocal("started_at", from, to) + ")"
		list, err := cliRows(ctx, a.DB, `SELECT CONCAT('U', DATE_FORMAT(`+day+`,'%Y%m%d')) AS ref, CAST(`+day+` AS DATETIME) AS at,
			'USAGE' AS type, 'wallet' AS side, CONCAT(COUNT(*), ' calls') AS customer, -SUM(cost) AS amount, NULL AS before_balance, NULL AS after_balance,
			CONCAT('Calls by your customers: sold ', SUM(charge), ', cost ', SUM(cost)) AS note, 'system' AS by_whom
			FROM reseller_charges WHERE reseller_id=? AND started_at>=? AND started_at<? GROUP BY `+day+` ORDER BY `+day+` DESC`, id, from, to)
		if err != nil {
			serverError(w, err)
			return
		}
		for _, x := range list { // a day's usage carries the first moment of that day
			if t, isTime := x["at"].(time.Time); isTime {
				x["at"], _ = clock.Parse(t.Format("2006-01-02"))
			}
		}
		add(list)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		ti, _ := rows[i]["at"].(time.Time)
		tj, _ := rows[j]["at"].(time.Time)
		return ti.After(tj)
	})
	tiles, _ := cliRow(ctx, a.DB, `SELECT r.balance,
		(SELECT COALESCE(SUM(amount),0) FROM reseller_ledger WHERE reseller_id=r.id AND kind IN ('topup','adjust','refund') AND amount>0 AND created_at>=`+clock.SQLDayStart(0)+`) AS wallet_in_today,
		(SELECT COALESCE(SUM(-amount),0) FROM reseller_ledger WHERE reseller_id=r.id AND kind IN ('topup','adjust','refund') AND amount<0 AND created_at>=`+clock.SQLDayStart(0)+`)
		 + (SELECT COALESCE(SUM(cost),0) FROM reseller_charges WHERE reseller_id=r.id AND started_at>=`+clock.SQLDayStart(0)+`) AS wallet_out_today,
		(SELECT COUNT(*) FROM reseller_ledger WHERE reseller_id=r.id AND created_at>=`+clock.SQLDayStart(0)+`) AS rows_today
		FROM resellers r WHERE r.id=?`, id)
	ok(w, map[string]any{"rows": rows, "tiles": tiles})
}

func rpTab(tab string) string {
	if tab == "" {
		return "all"
	}
	return tab
}

// ---------------------------------------------------------------- buy rates

func (a *API) rpBuyRates(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var plan sql.NullInt64
	var name sql.NullString
	a.DB.QueryRowContext(ctx, `SELECT r.buy_plan_id, p.name FROM resellers r LEFT JOIN rate_plans p ON p.id=r.buy_plan_id WHERE r.id=?`, resellerID(r)).Scan(&plan, &name)
	if !plan.Valid {
		ok(w, map[string]any{"plan": nil, "rows": []any{}, "total": 0})
		return
	}
	where, args := "plan_id=? AND status='active'", []any{plan.Int64}
	if s := strings.TrimSpace(r.URL.Query().Get("q")); s != "" {
		where, args = where+" AND (prefix LIKE ? OR description LIKE ?)", append(args, strings.TrimPrefix(s, "+")+"%", "%"+s+"%")
	}
	var total int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM rates WHERE `+where, args...).Scan(&total)
	rows, err := cliRows(ctx, a.DB, `SELECT prefix, description, rate, connect_fee, increment, min_seconds FROM rates WHERE `+where+
		` ORDER BY prefix LIMIT ? OFFSET ?`, append(args, clampInt(r.URL.Query().Get("limit"), 100, 1, 1000), clampInt(r.URL.Query().Get("offset"), 0, 0, 1<<30))...)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"plan": name.String, "plan_id": plan.Int64, "rows": rows, "total": total})
}

// ---------------------------------------------------------------- my plans

func rpBuyPlan(ctx context.Context, db store.Querier, resID int64) (int64, error) {
	var plan sql.NullInt64
	db.QueryRowContext(ctx, `SELECT buy_plan_id FROM resellers WHERE id=?`, resID).Scan(&plan)
	if !plan.Valid {
		return 0, badInput("Your account has no buy-rate plan yet. Ask your provider to set one.")
	}
	return plan.Int64, nil
}

// rpPlanBuild prices a reseller plan: every buy rate plus the markup. It replaces the plan's rates.
func rpPlanBuild(ctx context.Context, tx *sql.Tx, ratePlanID, buyPlanID int64, markup string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM rates WHERE plan_id=?`, ratePlanID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO rates (plan_id, prefix, description, rate, connect_fee, increment, min_seconds, free_seconds, route_group_id, status)
		SELECT ?, prefix, description, ROUND(rate * (1 + ?/100), 6), connect_fee, increment, min_seconds, free_seconds, route_group_id, status
		FROM rates WHERE plan_id=?`, ratePlanID, markup, buyPlanID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE rate_plans p JOIN rate_plans b ON b.id=? SET p.route_group_id=b.route_group_id WHERE p.id=?`, buyPlanID, ratePlanID)
	return err
}

func rpMarkup(s string) (string, error) {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	if s == "" {
		s = "0"
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 || f > 10000 {
		return "", badInput("Markup must be a percentage of 0 or more: a price below your cost is not allowed.")
	}
	return strconv.FormatFloat(f, 'f', 3, 64), nil
}

func (a *API) rpPlans(w http.ResponseWriter, r *http.Request) {
	rows, err := cliRows(r.Context(), a.DB, `SELECT x.id, x.name, x.markup_percent, x.description, x.status, x.rate_plan_id, x.synced_at, x.created_at,
		b.name AS platform_plan, (SELECT COUNT(*) FROM rates t WHERE t.plan_id=x.rate_plan_id) AS rates,
		(SELECT COUNT(*) FROM customers c WHERE c.rate_plan_id=x.rate_plan_id) AS customers
		FROM reseller_plans x JOIN resellers r ON r.id=x.reseller_id LEFT JOIN rate_plans b ON b.id=r.buy_plan_id
		WHERE x.reseller_id=? ORDER BY x.name`, resellerID(r))
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows})
}

func (a *API) rpPlanCreate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	resID := resellerID(r)
	var in struct {
		Name        string `json:"name"`
		Markup      string `json:"markup_percent"`
		Description string `json:"description"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 60 {
		fail(w, http.StatusBadRequest, "Plan name is required (at most 60 characters).")
		return
	}
	markup, err := rpMarkup(in.Markup)
	if err != nil {
		a.writeError(w, err)
		return
	}
	buy, err := rpBuyPlan(ctx, a.DB, resID)
	if err != nil {
		a.writeError(w, err)
		return
	}
	var slug string
	a.DB.QueryRowContext(ctx, `SELECT slug FROM resellers WHERE id=?`, resID).Scan(&slug)
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	// the STIR/SHAKEN rules of the buy plan come along; staff may change them on the new plan afterwards
	res, err := tx.ExecContext(ctx, `INSERT INTO rate_plans (name, `+planStirCols+`) SELECT ?, `+planStirCols+` FROM rate_plans WHERE id=?`,
		trimTo(slug+" · "+name, 80), buy)
	if err != nil {
		dbError(w, err)
		return
	}
	rp, _ := res.LastInsertId()
	if err := rpPlanBuild(ctx, tx, rp, buy, markup); err != nil {
		serverError(w, err)
		return
	}
	res, err = tx.ExecContext(ctx, `INSERT INTO reseller_plans (reseller_id, rate_plan_id, name, markup_percent, description, synced_at)
		VALUES (?,?,?,?,?,UTC_TIMESTAMP())`, resID, rp, name, markup, trimTo(in.Description, 255))
	if err != nil {
		dbError(w, err)
		return
	}
	id, _ := res.LastInsertId()
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, nil, "reseller_plan_create", fmt.Sprintf("reseller plan #%d", id), name)
	ok(w, map[string]any{"id": id, "rate_plan_id": rp})
}

// rpOwnPlan loads one of the reseller's plans: its rate plan id and markup.
func (a *API) rpOwnPlan(w http.ResponseWriter, r *http.Request) (id, ratePlan int64, markup string, found bool) {
	id, okID := pathID(w, r)
	if !okID {
		return 0, 0, "", false
	}
	err := a.DB.QueryRowContext(r.Context(), `SELECT rate_plan_id, markup_percent FROM reseller_plans WHERE id=? AND reseller_id=?`, id, resellerID(r)).Scan(&ratePlan, &markup)
	if err != nil {
		fail(w, http.StatusNotFound, "Plan not found.")
		return 0, 0, "", false
	}
	return id, ratePlan, markup, true
}

func (a *API) rpPlanUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, rp, oldMarkup, found := a.rpOwnPlan(w, r)
	if !found {
		return
	}
	var in struct {
		Name        *string `json:"name"`
		Markup      *string `json:"markup_percent"`
		Description *string `json:"description"`
		Status      *string `json:"status"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || len(n) > 60 {
			fail(w, http.StatusBadRequest, "Plan name is required (at most 60 characters).")
			return
		}
		if _, err := tx.ExecContext(ctx, `UPDATE reseller_plans SET name=? WHERE id=?`, n, id); err != nil {
			dbError(w, err)
			return
		}
		var slug string
		tx.QueryRowContext(ctx, `SELECT slug FROM resellers WHERE id=?`, resellerID(r)).Scan(&slug)
		tx.ExecContext(ctx, `UPDATE rate_plans SET name=? WHERE id=?`, trimTo(slug+" · "+n, 80), rp)
	}
	if in.Description != nil {
		tx.ExecContext(ctx, `UPDATE reseller_plans SET description=? WHERE id=?`, trimTo(*in.Description, 255), id)
	}
	if in.Status != nil {
		if *in.Status != "active" && *in.Status != "disabled" {
			fail(w, http.StatusBadRequest, "Status must be active or disabled.")
			return
		}
		tx.ExecContext(ctx, `UPDATE reseller_plans SET status=? WHERE id=?`, *in.Status, id)
	}
	if in.Markup != nil {
		markup, err := rpMarkup(*in.Markup)
		if err != nil {
			a.writeError(w, err)
			return
		}
		if markup != oldMarkup {
			buy, err := rpBuyPlan(ctx, tx, resellerID(r))
			if err != nil {
				a.writeError(w, err)
				return
			}
			if err := rpPlanBuild(ctx, tx, rp, buy, markup); err != nil {
				serverError(w, err)
				return
			}
			tx.ExecContext(ctx, `UPDATE reseller_plans SET markup_percent=?, synced_at=UTC_TIMESTAMP() WHERE id=?`, markup, id)
		}
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, nil, "reseller_plan_update", fmt.Sprintf("reseller plan #%d", id), "")
	ok(w, map[string]bool{"ok": true})
}

// rpPlanSync re-prices the plan from the current buy rates (hand-set prices are replaced).
func (a *API) rpPlanSync(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, rp, markup, found := a.rpOwnPlan(w, r)
	if !found {
		return
	}
	buy, err := rpBuyPlan(ctx, a.DB, resellerID(r))
	if err != nil {
		a.writeError(w, err)
		return
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	if err := rpPlanBuild(ctx, tx, rp, buy, markup); err != nil {
		serverError(w, err)
		return
	}
	tx.ExecContext(ctx, `UPDATE reseller_plans SET synced_at=UTC_TIMESTAMP() WHERE id=?`, id)
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	var n int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM rates WHERE plan_id=?`, rp).Scan(&n)
	ok(w, map[string]any{"ok": true, "rates": n})
}

func (a *API) rpPlanDelete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, rp, _, found := a.rpOwnPlan(w, r)
	if !found {
		return
	}
	var used int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM customers WHERE rate_plan_id=?`, rp).Scan(&used)
	if used > 0 {
		fail(w, http.StatusConflict, fmt.Sprintf("%s use this plan. Move them to another plan first, or disable it.", cliCount(int64(used), "customer", "customers")))
		return
	}
	if _, err := a.DB.ExecContext(ctx, `DELETE FROM rate_plans WHERE id=?`, rp); err != nil { // the reseller plan row goes with it
		dbError(w, err)
		return
	}
	a.audit(r, nil, "reseller_plan_delete", fmt.Sprintf("reseller plan #%d", id), "")
	ok(w, map[string]bool{"ok": true})
}

// rpPlanApply puts a customer on the plan: their price list changes at once.
func (a *API) rpPlanApply(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, rp, _, found := a.rpOwnPlan(w, r)
	if !found {
		return
	}
	var in struct {
		CustomerID int64 `json:"customer_id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	var status string
	a.DB.QueryRowContext(ctx, `SELECT status FROM reseller_plans WHERE id=?`, id).Scan(&status)
	if status != "active" {
		fail(w, http.StatusBadRequest, "That plan is disabled. Enable it first.")
		return
	}
	res, err := a.DB.ExecContext(ctx, `UPDATE customers SET rate_plan_id=? WHERE id=? AND reseller_id=?`, rp, in.CustomerID, resellerID(r))
	if err != nil {
		serverError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 && !a.rpOwnsCustomer(ctx, resellerID(r), in.CustomerID) {
		fail(w, http.StatusBadRequest, "Pick one of your customers.")
		return
	}
	a.audit(r, nil, "reseller_plan_apply", fmt.Sprintf("customer #%d", in.CustomerID), fmt.Sprintf("reseller plan #%d", id))
	ok(w, map[string]bool{"ok": true})
}

func (a *API) rpPlanRates(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_, rp, _, found := a.rpOwnPlan(w, r)
	if !found {
		return
	}
	buy, _ := rpBuyPlan(ctx, a.DB, resellerID(r))
	where, args := "t.plan_id=?", []any{buy, rp}
	if s := strings.TrimSpace(r.URL.Query().Get("q")); s != "" {
		where, args = where+" AND (t.prefix LIKE ? OR t.description LIKE ?)", append(args, strings.TrimPrefix(s, "+")+"%", "%"+s+"%")
	}
	var total int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM rates t WHERE `+where, args[1:]...).Scan(&total)
	rows, err := cliRows(ctx, a.DB, `SELECT t.id, t.prefix, t.description, t.rate, b.rate AS buy_rate, t.rate - b.rate AS margin,
		t.connect_fee, t.increment, t.min_seconds, t.status
		FROM rates t LEFT JOIN rates b ON b.plan_id=? AND b.prefix=t.prefix WHERE `+where+` ORDER BY t.prefix LIMIT ? OFFSET ?`,
		append(args, clampInt(r.URL.Query().Get("limit"), 100, 1, 1000), clampInt(r.URL.Query().Get("offset"), 0, 0, 1<<30))...)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows, "total": total})
}

// rpPlanRateUpdate sets one price by hand. A price below the reseller's cost is refused.
func (a *API) rpPlanRateUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_, rp, _, found := a.rpOwnPlan(w, r)
	if !found {
		return
	}
	rid, err := strconv.ParseInt(r.PathValue("rid"), 10, 64)
	if err != nil {
		fail(w, http.StatusBadRequest, "Bad rate id.")
		return
	}
	var in struct {
		Rate   string `json:"rate"`
		Status string `json:"status"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	var prefix string
	if err := a.DB.QueryRowContext(ctx, `SELECT prefix FROM rates WHERE id=? AND plan_id=?`, rid, rp).Scan(&prefix); err != nil {
		fail(w, http.StatusNotFound, "Rate not found.")
		return
	}
	if in.Status != "" {
		if in.Status != "active" && in.Status != "disabled" {
			fail(w, http.StatusBadRequest, "Status must be active or disabled.")
			return
		}
		a.DB.ExecContext(ctx, `UPDATE rates SET status=? WHERE id=?`, in.Status, rid)
	}
	if strings.TrimSpace(in.Rate) != "" {
		rate, err := money.Parse(in.Rate)
		if err != nil || rate < 0 {
			fail(w, http.StatusBadRequest, "Enter a price per minute like 0.012.")
			return
		}
		buy, _ := rpBuyPlan(ctx, a.DB, resellerID(r))
		var costRaw []byte
		if a.DB.QueryRowContext(ctx, `SELECT rate FROM rates WHERE plan_id=? AND prefix=?`, buy, prefix).Scan(&costRaw) == nil {
			cost, _ := money.Parse(string(costRaw))
			if rate < cost {
				fail(w, http.StatusBadRequest, fmt.Sprintf("That is below your cost of %s per minute for %s.", cost, prefix))
				return
			}
		}
		if _, err := a.DB.ExecContext(ctx, `UPDATE rates SET rate=? WHERE id=?`, rate.String(), rid); err != nil {
			serverError(w, err)
			return
		}
	}
	ok(w, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- rate simulator

func rpLookup(ctx context.Context, db *sql.DB, planID int64, number string) (map[string]any, rating.Rate, bool) {
	pre := rating.Prefixes(number)
	if len(pre) == 0 {
		return nil, rating.Rate{}, false
	}
	args := []any{planID}
	for _, p := range pre {
		args = append(args, p)
	}
	row, err := cliRow(ctx, db, `SELECT prefix, description, rate, connect_fee, increment, min_seconds, free_seconds FROM rates
		WHERE plan_id=? AND status='active' AND prefix IN (?`+strings.Repeat(",?", len(pre)-1)+`) ORDER BY LENGTH(prefix) DESC LIMIT 1`, args...)
	if err != nil || row == nil {
		return nil, rating.Rate{}, false
	}
	rt := rating.Rate{Prefix: fmt.Sprint(row["prefix"]), Description: fmt.Sprint(row["description"]),
		RatePerMin: cliMoney(row["rate"]), ConnectFee: cliMoney(row["connect_fee"])}
	n := func(k string) int { v, _ := row[k].(int64); return int(v) }
	rt.Increment, rt.MinSeconds, rt.FreeSeconds = n("increment"), n("min_seconds"), n("free_seconds")
	return row, rt, true
}

// rpSimulate prices a number: the buy side always, and the sell side and margin on one of the reseller's plans.
func (a *API) rpSimulate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	number := rating.Normalize(q.Get("number"))
	if len(number) < 2 {
		fail(w, http.StatusBadRequest, "Type a destination number in international format, like 442012345678.")
		return
	}
	minutes, err := strconv.ParseFloat(cliOr(q.Get("minutes"), "1"), 64)
	if err != nil || minutes <= 0 || minutes > 100000 {
		fail(w, http.StatusBadRequest, "Minutes must be a number above 0.")
		return
	}
	secs := int(minutes * 60)
	out := map[string]any{"number": number, "minutes": minutes, "seconds": secs}
	buyPlan, err := rpBuyPlan(ctx, a.DB, resellerID(r))
	if err != nil {
		a.writeError(w, err)
		return
	}
	buyRow, buy, hasBuy := rpLookup(ctx, a.DB, buyPlan, number)
	out["buy"] = buyRow
	if hasBuy {
		out["buy_cost"] = rating.Charge(buy, secs).String()
	}
	if pid := q.Get("plan_id"); pid != "" {
		var rp int64
		var name string
		if a.DB.QueryRowContext(ctx, `SELECT rate_plan_id, name FROM reseller_plans WHERE id=? AND reseller_id=?`, intOf(pid), resellerID(r)).Scan(&rp, &name) != nil {
			fail(w, http.StatusBadRequest, "Pick one of your plans.")
			return
		}
		out["plan"] = name
		sellRow, sell, hasSell := rpLookup(ctx, a.DB, rp, number)
		out["sell"] = sellRow
		if hasSell {
			out["sell_charge"] = rating.Charge(sell, secs).String()
			if hasBuy {
				out["margin"] = (rating.Charge(sell, secs) - rating.Charge(buy, secs)).String()
			}
		}
	}
	ok(w, out)
}

func cliOr(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// cliAmount shows money in messages the way the portal shows it: two decimals and the currency code after it ("190.00 USD").
func cliAmount(m money.Micro) string {
	return fmt.Sprintf("%.2f %s", float64(m)/1e6, currency.Code())
}

// cliCount writes "1 customer" / "3 customers".
func cliCount(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
