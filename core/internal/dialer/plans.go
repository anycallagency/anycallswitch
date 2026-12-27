package dialer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"anycall-switch/internal/currency"
	"anycall-switch/internal/money"
)

// AI plans: a monthly fee taken from the wallet, an included-minute bundle used
// first each period, a per-minute price after it, and a cap on AI calls at once.
// A customer without an active plan pays the agent's own price per minute.

// ErrPlanOff is returned when the plan cannot be subscribed to.
var ErrPlanOff = errors.New("That AI plan is not available.")

// PlanCap is the most AI calls the customer's active plan allows at once (0 = no cap or no plan).
func PlanCap(ctx context.Context, db rowQuerier, custID int64) int {
	var n int
	db.QueryRowContext(ctx, `SELECT p.max_concurrent FROM ai_subscriptions s JOIN ai_plans p ON p.id=s.plan_id
		WHERE s.customer_id=? AND s.status='active' ORDER BY s.id DESC LIMIT 1`, custID).Scan(&n)
	return max(n, 0)
}

// activeAICalls counts the customer's AI calls up now: campaign calls answered by an agent
// (or still ringing) and agent conversations still running.
func activeAICalls(ctx context.Context, db rowQuerier, custID int64) int {
	var n int
	db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM campaign_calls cc JOIN campaigns c ON c.id=cc.campaign_id
			WHERE c.customer_id=? AND (c.answer_with='ai' OR c.press1_action='ai') AND cc.finished_at IS NULL AND cc.status IN ('dialing','answered','pressed'))
		+ (SELECT COUNT(*) FROM ai_calls WHERE customer_id=? AND campaign_id IS NULL AND status IN ('initiated','in-progress','processing'))`,
		custID, custID).Scan(&n)
	return n
}

// Subscribe puts the customer on a plan: any current plan ends now (no refund) and the
// first month is taken from the wallet. The wallet must cover it.
func Subscribe(ctx context.Context, db *sql.DB, custID, planID int64, by, note string, now time.Time) (int64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var name, fee, status string
	if err := tx.QueryRowContext(ctx, `SELECT name, monthly_fee, status FROM ai_plans WHERE id=?`, planID).Scan(&name, &fee, &status); err != nil {
		return 0, ErrPlanOff
	}
	if status != "enabled" {
		return 0, ErrPlanOff
	}
	f, _ := money.Parse(fee)
	before, err := lockedBalance(ctx, tx, custID)
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ai_subscriptions SET status='cancelled', cancelled_at=?, note=? WHERE customer_id=? AND status IN ('active','suspended')`,
		now, clip("Replaced by "+name, 160), custID); err != nil {
		return 0, err
	}
	if f > 0 {
		if avail, err := Available(ctx, tx, custID); err != nil || avail < f {
			return 0, fmt.Errorf("Not enough balance for the first month (needs %s, available %s). Add balance first.", currency.Exact(f, currency.Code()), currency.Exact(avail, currency.Code()))
		}
		if err := ChargeTx(ctx, tx, custID, -f, "ai", "AI plan "+name+": first month", true); err != nil {
			return 0, err
		}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO ai_subscriptions (customer_id, plan_id, status, period_start, next_bill_at, assigned_by, note) VALUES (?,?,?,?,?,?,?)`,
		custID, planID, "active", now, now.AddDate(0, 1, 0), clip(by, 80), clip(note, 160))
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	if _, err := tx.ExecContext(ctx, `INSERT INTO ai_plan_charges (subscription_id, customer_id, plan_id, kind, amount, balance_before, balance_after) VALUES (?,?,?,?,?,?,?)`,
		id, custID, planID, "first", f.String(), before.String(), (before - f).String()); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	Posted(custID, f)
	return id, nil
}

// CancelSubscription ends a subscription now. There is no refund for the current month.
func CancelSubscription(ctx context.Context, db *sql.DB, subID int64, note string, now time.Time) (bool, error) {
	res, err := db.ExecContext(ctx, `UPDATE ai_subscriptions SET status='cancelled', cancelled_at=?, note=? WHERE id=? AND status IN ('active','suspended')`,
		now, clip(note, 160), subID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// RenewPlans takes the monthly fee for every subscription that is due. One the wallet
// cannot cover is suspended (calls go back to the agent's own price) and tried again
// on every run until it is paid, then it starts a fresh period. When only money held for calls in
// progress is missing, the plan stays as it is for up to heldGrace.
func RenewPlans(ctx context.Context, db *sql.DB, now time.Time) (renewed, suspended int, err error) {
	rows, err := db.QueryContext(ctx, `SELECT s.id FROM ai_subscriptions s WHERE (s.status='active' AND s.next_bill_at<=?) OR s.status='suspended' ORDER BY s.id LIMIT 500`, now)
	if err != nil {
		return 0, 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		ok, err := renewOne(ctx, db, id, now)
		if err != nil {
			return renewed, suspended, err
		}
		if ok {
			renewed++
		} else {
			suspended++
		}
	}
	return renewed, suspended, nil
}

func renewOne(ctx context.Context, db *sql.DB, id int64, now time.Time) (bool, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var cust, plan int64
	var status, name, fee string
	var next time.Time
	if err := tx.QueryRowContext(ctx, `SELECT s.customer_id, s.plan_id, s.status, s.next_bill_at, p.name, p.monthly_fee FROM ai_subscriptions s JOIN ai_plans p ON p.id=s.plan_id
		WHERE s.id=? FOR UPDATE`, id).Scan(&cust, &plan, &status, &next, &name, &fee); err != nil {
		return false, nil
	}
	if status == "active" && next.After(now) {
		return true, nil
	}
	f, _ := money.Parse(fee)
	before, err := lockedBalance(ctx, tx, cust)
	if err != nil {
		return false, err
	}
	if f > 0 {
		if err := ChargeTx(ctx, tx, cust, -f, "ai", "AI plan "+name+": monthly fee", true); err != nil {
			if status == "active" && err == ErrHeld && now.Sub(next) < heldGrace {
				return true, nil
			}
			if status == "active" {
				tx.ExecContext(ctx, `UPDATE ai_subscriptions SET status='suspended', note='Paused: the wallet did not cover the monthly fee.' WHERE id=?`, id)
				return false, tx.Commit()
			}
			return false, nil
		}
	}
	// a paid renewal starts a fresh period; one paid late starts from today
	start := next
	if status == "suspended" || start.Before(now.AddDate(0, -1, 0)) {
		start = now
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ai_subscriptions SET status='active', period_start=?, next_bill_at=?, minutes_used=0, note='' WHERE id=?`,
		start, start.AddDate(0, 1, 0), id); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO ai_plan_charges (subscription_id, customer_id, plan_id, kind, amount, balance_before, balance_after) VALUES (?,?,?,?,?,?,?)`,
		id, cust, plan, "renewal", f.String(), before.String(), (before - f).String()); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	Posted(cust, f)
	return true, nil
}

// heldGrace is how long a monthly fee waits for calls in progress to give back the money they hold.
const heldGrace = 24 * time.Hour

func lockedBalance(ctx context.Context, tx *sql.Tx, custID int64) (money.Micro, error) {
	var bal string
	if err := tx.QueryRowContext(ctx, `SELECT balance FROM customers WHERE id=? FOR UPDATE`, custID).Scan(&bal); err != nil {
		return 0, fmt.Errorf("customer %d: %w", custID, err)
	}
	b, _ := money.Parse(bal)
	return b, nil
}

// planPrice is how one AI call of mins minutes is priced for the customer: the plan's
// bundle first, then its per-minute rate. Without an active plan: the agent's price.
type planPrice struct {
	subID, planID int64
	rate          money.Micro
	included      int64
}

// holdID is the call's own hold: included minutes that other calls hold are not free for this one.
func pricePlan(ctx context.Context, tx *sql.Tx, cust sql.NullInt64, agentSell money.Micro, mins, holdID int64) planPrice {
	p := planPrice{rate: agentSell}
	if !cust.Valid {
		return p
	}
	var used, incl int64
	var rate string
	if err := tx.QueryRowContext(ctx, `SELECT s.id, s.plan_id, s.minutes_used, p.included_minutes, p.per_min_rate FROM ai_subscriptions s JOIN ai_plans p ON p.id=s.plan_id
		WHERE s.customer_id=? AND s.status='active' ORDER BY s.id DESC LIMIT 1 FOR UPDATE`, cust.Int64).Scan(&p.subID, &p.planID, &used, &incl, &rate); err != nil {
		return p
	}
	p.rate, _ = money.Parse(rate)
	var others int64
	tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(included),0) FROM ai_holds WHERE released_at IS NULL AND customer_id=? AND id<>?`, cust.Int64, holdID).Scan(&others)
	p.included = min(max(incl-used-others, 0), mins)
	return p
}
