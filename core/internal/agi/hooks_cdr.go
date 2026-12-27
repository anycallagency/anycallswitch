package agi

import (
	"context"
	"database/sql"
	"log"
	"strings"
	"time"

	"anycall-switch/internal/money"
	"anycall-switch/internal/rating"
)

// Reseller money. A customer that belongs to a reseller pays the reseller's sell
// price (its own plan or own prices, already in the call record). The reseller's
// wallet pays the reseller's buy price for the same call, in the same database
// transaction as the call record, so each call moves both balances exactly once.
// Owned by the clients module.

// capAvailable limits a reseller customer's call to what the reseller's wallet
// can still pay: its balance and credit, less the money held by calls already in
// progress for the reseller's other customers. A suspended or closed reseller
// stops all of its customers' calls.
func (e *Engine) capAvailable(ctx context.Context, acc account, available money.Micro) money.Micro {
	var resID int64
	var bal, credit []byte
	var status string
	err := e.DB.QueryRowContext(ctx, `SELECT r.id, r.balance, r.credit_limit, r.status
		FROM customers c JOIN resellers r ON r.id=c.reseller_id WHERE c.id=?`, acc.custID).Scan(&resID, &bal, &credit, &status)
	if err == sql.ErrNoRows {
		return available
	}
	if err != nil {
		log.Printf("reseller cap for customer %d: %v", acc.custID, err)
		return 0 // fail closed: a reseller customer never calls on money nobody checked
	}
	if status != "active" {
		return 0
	}
	b, _ := money.Parse(string(bal))
	c, _ := money.Parse(string(credit))
	wallet := b + c

	// calls in progress for the reseller's other customers hold wallet money too
	e.mu.Lock()
	var others []any
	for id, held := range e.reserved {
		if id != acc.custID && held > 0 {
			others = append(others, id)
		}
	}
	e.mu.Unlock()
	if len(others) > 0 {
		args := append([]any{resID}, others...)
		rows, err := e.DB.QueryContext(ctx, `SELECT id FROM customers WHERE reseller_id=? AND id IN (?`+strings.Repeat(",?", len(others)-1)+`)`, args...)
		if err != nil {
			log.Printf("reseller cap for customer %d: %v", acc.custID, err)
			return 0
		}
		var mine []int64
		for rows.Next() {
			var id int64
			if rows.Scan(&id) == nil {
				mine = append(mine, id)
			}
		}
		rows.Close()
		e.mu.Lock()
		for _, id := range mine {
			wallet -= e.reserved[id]
		}
		e.mu.Unlock()
	}
	if wallet < 0 {
		wallet = 0
	}
	if wallet < available {
		return wallet
	}
	return available
}

// onCDRTx charges the reseller's wallet for a call by one of its customers. It
// runs inside the call-record transaction: if it fails, the whole call record and
// the customer charge roll back with it.
func (e *Engine) onCDRTx(ctx context.Context, tx *sql.Tx, r callRecord, charge, cost money.Micro) error {
	if !r.custID.Valid || r.billsec <= 0 || r.disposition == "ON-NET" {
		return nil
	}
	var resID int64
	var buyPlan sql.NullInt64
	// a customer deleted during the call still belongs to its reseller
	err := tx.QueryRowContext(ctx, `SELECT r.id, r.buy_plan_id FROM resellers r WHERE r.id=COALESCE((SELECT reseller_id FROM customers WHERE id=?),
		(SELECT reseller_id FROM deleted_customers WHERE id=?))`, r.custID.Int64, r.custID.Int64).Scan(&resID, &buyPlan)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	// The buy price comes from the reseller's buy-rate plan. With no price there the
	// wallet pays what the customer paid: the reseller earns nothing and the platform loses nothing.
	resCost, rate, pricedBy, prefix := charge, r.sell.RatePerMin, "sell_price", r.prefix
	if buyPlan.Valid {
		buy, found, err := lookupRate(ctx, tx, `SELECT prefix, description, rate, connect_fee, increment, min_seconds, free_seconds, route_group_id
			FROM rates WHERE status='active' AND plan_id=? AND prefix IN `, buyPlan.Int64, r.dst)
		if err != nil {
			return err
		}
		if found {
			resCost, rate, pricedBy, prefix = rating.Charge(buy.Rate, r.billsec), buy.RatePerMin, "buy_plan", buy.Prefix
		}
	}
	// the call record this transaction just wrote (customer_id + started_at is indexed)
	t := r.started.UTC().Truncate(time.Second)
	var cdrID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM cdrs WHERE customer_id=? AND started_at BETWEEN ? AND ? AND uniqueid=? ORDER BY id DESC LIMIT 1`,
		r.custID.Int64, t.Add(-time.Second), t.Add(2*time.Second), r.uniqueid).Scan(&cdrID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO reseller_charges (cdr_id, reseller_id, customer_id, started_at, billsec, prefix, buy_rate, cost, charge, priced_by)
		VALUES (?,?,?,?,?,?,?,?,?,?)`, cdrID, resID, r.custID.Int64, t, r.billsec, prefix, rate.String(), resCost.String(), charge.String(), pricedBy); err != nil {
		return err
	}
	if resCost > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE resellers SET balance = balance - ? WHERE id=?`, resCost.String(), resID); err != nil {
			return err
		}
	}
	return nil
}
