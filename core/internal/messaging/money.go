package messaging

import (
	"context"
	"database/sql"

	"anycall-switch/internal/dialer"
	"anycall-switch/internal/money"
	"anycall-switch/internal/text"
)

// UserError is a refusal the customer or staff member can act on.
type UserError string

func (e UserError) Error() string { return string(e) }

// ErrNoCustomer refuses a refund to a customer who was deleted.
const ErrNoCustomer = UserError("This customer was deleted, so no money can be credited or given back.")

// ErrNoFunds stops a send or purchase when the balance is too low.
const ErrNoFunds = UserError("Not enough balance. Top up and try again.")

// ErrHeld: the balance would cover it, but calls in progress hold the money.
const ErrHeld = UserError("Not enough balance: a part of it is held for calls in progress. Try again when they are over, or top up.")

// NoMoney reports a refusal for lack of money, which applies to every further message as well.
func NoMoney(err error) bool { return err == ErrNoFunds || err == ErrHeld }

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// charge takes amt from the customer inside tx and writes the ledger line.
// It refuses when the balance (plus credit for postpaid accounts) is too low.
func charge(ctx context.Context, tx *sql.Tx, custID int64, amt money.Micro, kind, note, by string) (int64, error) {
	var balRaw, creditRaw, billing, status string
	err := tx.QueryRowContext(ctx, `SELECT balance, credit_limit, billing, status FROM customers WHERE id=? FOR UPDATE`, custID).
		Scan(&balRaw, &creditRaw, &billing, &status)
	if err == sql.ErrNoRows {
		return 0, UserError("Customer not found.")
	}
	if err != nil {
		return 0, err
	}
	if status != "active" {
		return 0, UserError("This account is suspended.")
	}
	bal := dec(balRaw)
	avail := bal
	if billing == "postpaid" {
		avail += dec(creditRaw)
	}
	if amt > 0 && avail < amt {
		return 0, ErrNoFunds
	}
	if amt > 0 && avail-dialer.Held(custID) < amt {
		return 0, ErrHeld
	}
	return ledger(ctx, tx, custID, bal-amt, -amt, kind, note, by)
}

// credit gives money back inside tx (a refund).
func credit(ctx context.Context, tx *sql.Tx, custID int64, amt money.Micro, kind, note, by string) (int64, error) {
	var balRaw string
	if err := tx.QueryRowContext(ctx, `SELECT balance FROM customers WHERE id=? FOR UPDATE`, custID).Scan(&balRaw); err != nil {
		if err == sql.ErrNoRows {
			return 0, ErrNoCustomer
		}
		return 0, err
	}
	bal := dec(balRaw)
	return ledger(ctx, tx, custID, bal+amt, amt, kind, note, by)
}

func ledger(ctx context.Context, tx *sql.Tx, custID int64, after, amt money.Micro, kind, note, by string) (int64, error) {
	if _, err := tx.ExecContext(ctx, `UPDATE customers SET balance=? WHERE id=?`, after.String(), custID); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO ledger (customer_id, kind, amount, balance_after, note, created_by) VALUES (?,?,?,?,?,?)`,
		custID, kind, amt.String(), after.String(), trim(note, 255), trim(by, 64))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func dec(s string) money.Micro {
	m, _ := money.Parse(s)
	return m
}

func trim(s string, n int) string { return text.Cut(s, n) }
