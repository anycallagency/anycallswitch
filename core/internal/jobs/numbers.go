package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"

	"anycall-switch/internal/clock"
	"anycall-switch/internal/currency"
	"anycall-switch/internal/dialer"
	"anycall-switch/internal/money"
)

// NextBill is the next monthly billing date after period, on the customer's billing day
// (the last day of a short month when the day does not exist there).
func NextBill(period time.Time, day int) time.Time {
	if day <= 0 {
		day = period.Day()
	}
	first := time.Date(period.Year(), period.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	if day > last {
		day = last
	}
	return time.Date(first.Year(), first.Month(), day, 0, 0, 0, 0, time.UTC)
}

// Querier runs queries on a database or inside a transaction.
type Querier interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

// NumberPrice is what one customer pays for one number.
type NumberPrice struct {
	Setup, Monthly, Minute money.Micro
	Connect                money.Micro // a fee per answered inbound call
	Overridden             bool        // a custom price for this customer changed at least one part
}

// PriceRule is one custom number price of a customer. A nil part keeps the list price.
type PriceRule struct {
	Scope, NumberType      string
	ProviderID, DIDID      int64
	Setup, Monthly, Minute *money.Micro
	Connect                *money.Micro
}

var scopeRank = map[string]int{"number": 0, "type": 1, "provider": 2, "all": 3}

// PriceRules loads a customer's custom number prices.
func PriceRules(ctx context.Context, q Querier, custID int64) ([]PriceRule, error) {
	if custID == 0 {
		return nil, nil
	}
	rows, err := q.QueryContext(ctx, `SELECT scope, number_type, COALESCE(provider_id,0), COALESCE(did_id,0), setup_price, monthly_price, minute_price, connect_price
		FROM number_prices WHERE customer_id=? ORDER BY id DESC`, custID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PriceRule
	for rows.Next() {
		var pr PriceRule
		var v [4]sql.NullString
		if err := rows.Scan(&pr.Scope, &pr.NumberType, &pr.ProviderID, &pr.DIDID, &v[0], &v[1], &v[2], &v[3]); err != nil {
			return nil, err
		}
		for i, dst := range []**money.Micro{&pr.Setup, &pr.Monthly, &pr.Minute, &pr.Connect} {
			if v[i].Valid {
				m, _ := money.Parse(v[i].String)
				*dst = &m
			}
		}
		out = append(out, pr)
	}
	return out, rows.Err()
}

// Apply gives the price of one number: each part comes from the most specific rule that sets it
// (one number, then a number type of the provider, a number type, a provider, all numbers).
func ApplyPrices(rules []PriceRule, list NumberPrice, didID, provID int64, ntype string) NumberPrice {
	p := list
	best := [4]int{99, 99, 99, 99}
	for _, r := range rules {
		rank := scopeRank[r.Scope] * 2
		switch r.Scope {
		case "number":
			if r.DIDID != didID {
				continue
			}
		case "type":
			if r.NumberType != ntype || (r.ProviderID != 0 && r.ProviderID != provID) {
				continue
			}
			if r.ProviderID == 0 {
				rank++
			}
		case "provider":
			if provID == 0 || r.ProviderID != provID {
				continue
			}
		}
		for i, part := range []*money.Micro{r.Setup, r.Monthly, r.Minute, r.Connect} {
			if part != nil && rank < best[i] {
				best[i] = rank
				*[]*money.Micro{&p.Setup, &p.Monthly, &p.Minute, &p.Connect}[i] = *part
				p.Overridden = true
			}
		}
	}
	return p
}

// PriceOf works out a customer's price for one number. custID 0 gives the list price.
func PriceOf(ctx context.Context, q Querier, custID, didID int64) (NumberPrice, error) {
	var p NumberPrice
	var setup, monthly, minute, conn, ntype string
	var prov sql.NullInt64
	if err := q.QueryRowContext(ctx, `SELECT setup_price, monthly_price, minute_price, connect_price, provider_id, number_type FROM dids WHERE id=?`, didID).
		Scan(&setup, &monthly, &minute, &conn, &prov, &ntype); err != nil {
		return p, err
	}
	p.Setup, _ = money.Parse(setup)
	p.Monthly, _ = money.Parse(monthly)
	p.Minute, _ = money.Parse(minute)
	p.Connect, _ = money.Parse(conn)
	rules, err := PriceRules(ctx, q, custID)
	if err != nil {
		return p, err
	}
	return ApplyPrices(rules, p, didID, prov.Int64, ntype), nil
}

// Numbers bills the monthly fee of every inbound number that is due. A number whose owner
// cannot pay is suspended and comes back by itself once the money is there. Each month is
// charged once: did_orders holds one "renew" row per number and billing date.
func (r *Runner) Numbers(ctx context.Context, now time.Time, set map[string]string) error {
	rows, err := r.DB.QueryContext(ctx, `SELECT id FROM dids WHERE customer_id IS NOT NULL AND status IN ('active','suspended')
		AND next_bill_on IS NOT NULL AND next_bill_on <= ? ORDER BY next_bill_on LIMIT 500`, clock.Day(now))
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err := r.billNumber(ctx, id, now); err != nil {
			log.Printf("jobs: number %d: %v", id, err)
		}
	}
	return nil
}

func (r *Runner) billNumber(ctx context.Context, id int64, now time.Time) error {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var number, status, costRaw string
	var custID, provID sql.NullInt64
	var due sql.NullTime
	var day int
	if err := tx.QueryRowContext(ctx, `SELECT number, customer_id, status, monthly_cost, provider_id, next_bill_on, bill_day FROM dids WHERE id=? FOR UPDATE`, id).
		Scan(&number, &custID, &status, &costRaw, &provID, &due, &day); err != nil {
		return err
	}
	if !custID.Valid || !due.Valid || due.Time.After(clock.Date(now)) || (status != "active" && status != "suspended") {
		return nil
	}
	period := due.Time.Format("2006-01-02")
	if status == "suspended" {
		// only numbers this job suspended come back by themselves; staff suspensions stay
		var n int
		tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM did_orders WHERE did_id=? AND customer_id=? AND action='suspend' AND period=? AND created_by='billing'`, id, custID.Int64, period).Scan(&n)
		if n == 0 {
			return nil
		}
	}
	pr, err := PriceOf(ctx, tx, custID.Int64, id)
	if err != nil {
		return err
	}
	price := pr.Monthly
	var name, email, billing, balRaw, creditRaw, cur string
	if err := tx.QueryRowContext(ctx, `SELECT name, email, billing, balance, credit_limit, currency FROM customers WHERE id=? FOR UPDATE`, custID.Int64).
		Scan(&name, &email, &billing, &balRaw, &creditRaw, &cur); err != nil {
		return err
	}
	bal, _ := money.Parse(balRaw)
	avail := bal
	if billing == "postpaid" {
		cr, _ := money.Parse(creditRaw)
		avail += cr
	}
	if price > 0 && avail >= price && avail-dialer.Held(custID.Int64) < price && now.Sub(due.Time) < 48*time.Hour {
		return nil // calls in progress hold the money: try again next minute, the number keeps working
	}
	if price > 0 && avail-dialer.Held(custID.Int64) < price {
		if status == "suspended" {
			return nil // still no money; try again next minute
		}
		if _, err := tx.ExecContext(ctx, `UPDATE dids SET status='suspended' WHERE id=?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT IGNORE INTO did_orders (did_id, number, customer_id, action, period, amount, note, created_by)
			VALUES (?,?,?,'suspend',?,?,?,'billing')`, id, number, custID.Int64, period, price.String(),
			"Not enough money for the monthly fee. The number comes back when the balance covers it."); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		log.Printf("jobs: number %s suspended: customer %d cannot pay $%s", number, custID.Int64, price)
		if email != "" && r.Notify != nil {
			r.Notify.Email(ctx, email, "Your number "+number+" is paused",
				fmt.Sprintf("Hello %s,\n\nYour number %s is paused because the balance does not cover its monthly fee of %s.\nTop up and it starts working again within a minute.\n", name, number, currency.Text(price, cur)))
		}
		return nil
	}
	res, err := tx.ExecContext(ctx, `INSERT IGNORE INTO did_orders (did_id, number, customer_id, action, period, amount, cost, provider_id, note, created_by)
		VALUES (?,?,?,'renew',?,?,?,?,?,'billing')`, id, number, custID.Int64, period, price.String(), costRaw, provID, "Monthly fee for "+period)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 1 && price > 0 {
		after := bal - price
		if _, err := tx.ExecContext(ctx, `UPDATE customers SET balance=? WHERE id=?`, after.String(), custID.Int64); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO ledger (customer_id, kind, amount, balance_after, note, paid, created_by) VALUES (?,?,?,?,?,1,'billing')`,
			custID.Int64, "number", (-price).String(), after.String(), "Number "+number+" monthly fee from "+period); err != nil {
			return err
		}
	}
	next := NextBill(due.Time, day)
	if _, err := tx.ExecContext(ctx, `UPDATE dids SET status='active', next_bill_on=? WHERE id=?`, next.Format("2006-01-02"), id); err != nil {
		return err
	}
	if status == "suspended" {
		tx.ExecContext(ctx, `INSERT IGNORE INTO did_orders (did_id, number, customer_id, action, period, note, created_by)
			VALUES (?,?,?,'resume',?,'Paid: the number works again.','billing')`, id, number, custID.Int64, period)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	dialer.Posted(custID.Int64, price)
	return nil
}
