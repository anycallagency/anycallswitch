package api

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"anycall-switch/internal/currency"
	"anycall-switch/internal/money"
	"anycall-switch/internal/pjsip"
	"anycall-switch/internal/store"
)

// moneyIn kinds get an invoice number.
var moneyIn = map[string]bool{"topup": true, "payment": true, "voucher": true}

// creditTx changes a customer's balance and writes the ledger row inside tx.
func creditTx(ctx context.Context, tx *sql.Tx, custID int64, amt money.Micro, kind, note, by string, paid bool) (int64, money.Micro, error) {
	var balRaw []byte
	if err := tx.QueryRowContext(ctx, `SELECT balance FROM customers WHERE id=? FOR UPDATE`, custID).Scan(&balRaw); err != nil {
		if err == sql.ErrNoRows {
			if isDeletedCustomer(ctx, tx, custID) {
				return 0, 0, errCustomerGone
			}
			return 0, 0, badInput("Customer not found.")
		}
		return 0, 0, err
	}
	bal, _ := money.Parse(string(balRaw))
	after := bal + amt
	if _, err := tx.ExecContext(ctx, `UPDATE customers SET balance=? WHERE id=?`, after.String(), custID); err != nil {
		return 0, 0, err
	}
	invoice := ""
	if moneyIn[kind] && amt > 0 {
		var prefix, next string
		tx.QueryRowContext(ctx, `SELECT v FROM settings WHERE k='invoice_prefix'`).Scan(&prefix)
		if err := tx.QueryRowContext(ctx, `SELECT v FROM settings WHERE k='invoice_next' FOR UPDATE`).Scan(&next); err != nil && err != sql.ErrNoRows {
			return 0, 0, err
		}
		n, _ := strconv.Atoi(next)
		if n <= 0 {
			n = 1
		}
		invoice = fmt.Sprintf("%s%05d", prefix, n)
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (k, v) VALUES ('invoice_next', ?) ON DUPLICATE KEY UPDATE v=VALUES(v)`, strconv.Itoa(n+1)); err != nil {
			return 0, 0, err
		}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO ledger (customer_id, kind, amount, balance_after, note, paid, invoice_no, created_by) VALUES (?,?,?,?,?,?,?,?)`,
		custID, kind, amt.String(), after.String(), trimTo(note, 255), paid, invoice, trimTo(by, 64))
	if err != nil {
		return 0, 0, err
	}
	id, _ := res.LastInsertId()
	return id, after, nil
}

// credit is creditTx in its own transaction, then the receipt email for money in.
func (a *API) credit(ctx context.Context, custID int64, amt money.Micro, kind, note, by string, paid bool) (int64, money.Micro, error) {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	id, after, err := creditTx(ctx, tx, custID, amt, kind, note, by, paid)
	if err != nil {
		return 0, 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	a.receiptMail(custID, kind, amt, after)
	return id, after, nil
}

// receiptMail sends the "payment received" template in the background.
func (a *API) receiptMail(custID int64, kind string, amt, after money.Micro) {
	if !moneyIn[kind] || amt <= 0 || a.Notify == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		var name, email, cur string
		a.DB.QueryRowContext(ctx, `SELECT name, email, currency FROM customers WHERE id=?`, custID).Scan(&name, &email, &cur)
		if email == "" {
			return
		}
		a.Notify.Template(ctx, "topup", email, map[string]string{"name": name, "amount": currency.Text(amt, cur), "balance": currency.Text(after, cur)})
	}()
}

func money2(m money.Micro) string {
	s := m.String()
	if i := strings.IndexByte(s, '.'); i >= 0 && len(s) > i+3 {
		s = s[:i+3]
	}
	return s
}

func (a *API) topup(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	if !a.ownsCustomer(r, id) {
		fail(w, http.StatusNotFound, "Customer not found.")
		return
	}
	var in struct {
		Amount string `json:"amount"`
		Kind   string `json:"kind"`
		Note   string `json:"note"`
		Unpaid bool   `json:"unpaid"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	amt, err := money.Parse(in.Amount)
	if err != nil || amt == 0 {
		fail(w, http.StatusBadRequest, "Enter an amount like 25 or -5.50.")
		return
	}
	kind := in.Kind
	if kind == "" {
		kind = "topup"
	}
	if kind != "topup" && kind != "adjust" && kind != "refund" {
		fail(w, http.StatusBadRequest, "Type must be topup, adjust or refund.")
		return
	}
	if kind == "topup" && amt < 0 {
		fail(w, http.StatusBadRequest, "A top-up must be positive. Use an adjustment to take money off.")
		return
	}
	u := currentUser(r)
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	key, done := a.idemClaim(w, r, tx, idemPrint("customer", id, amt, kind, in.Note, in.Unpaid))
	if done {
		return
	}
	_, after, err := creditTx(r.Context(), tx, id, amt, kind, in.Note, u.Username, !in.Unpaid)
	if err != nil {
		a.writeError(w, err)
		return
	}
	answer := map[string]string{"balance": after.String()}
	if err := idemStore(r.Context(), tx, key, answer); err != nil {
		serverError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	a.receiptMail(id, kind, amt, after)
	a.audit(r, u, kind, fmt.Sprintf("customers #%d", id), amt.String())
	ok(w, answer)
}

// ledgerCols goes with "FROM ledger l LEFT JOIN customers c": the customer may be deleted.
var ledgerCols = `l.id, l.customer_id, ` + custNameSQL("c", "l.customer_id") + `, c.id IS NULL, l.kind, l.amount, l.balance_after, l.note, l.paid, l.invoice_no, l.receipt, l.created_by, l.created_at`

func scanLedger(rows *sql.Rows) ([]map[string]any, error) {
	out := []map[string]any{}
	for rows.Next() {
		var id, cid int64
		var name, kind, amt, after, note, invoice, receipt, by string
		var paid, gone bool
		var at time.Time
		if err := rows.Scan(&id, &cid, &name, &gone, &kind, &amt, &after, &note, &paid, &invoice, &receipt, &by, &at); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "customer_id": cid, "customer": name, "customer_deleted": gone, "kind": kind, "amount": amt, "balance_after": after,
			"note": note, "paid": paid, "invoice_no": invoice, "has_receipt": receipt != "", "created_by": by, "created_at": at})
	}
	return out, rows.Err()
}

func (a *API) ledger(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	if !a.ownsCustomer(r, id) {
		fail(w, http.StatusNotFound, "Customer not found.")
		return
	}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT `+ledgerCols+` FROM ledger l LEFT JOIN customers c ON c.id=l.customer_id
		WHERE l.customer_id=? ORDER BY l.id DESC LIMIT 500`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out, err := scanLedger(rows)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, out)
}

// ledgerAll lists money movements of every customer: the Refills / Payments screen.
func (a *API) ledgerAll(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, to := dateRange(q.Get("from"), q.Get("to"))
	where, args := []string{"l.created_at >= ?", "l.created_at < ?"}, []any{from, to}
	// comma lists match ANY value: ?kind=topup,refund&customer_id=3,7&paid=0
	kinds, err := enumValues(q, "kind", a.columnEnum(r.Context(), "ledger", "kind"))
	if badFilter(w, err) {
		return
	}
	if len(kinds) > 0 {
		where, args = append(where, inSQL("l.kind", len(kinds))), append(args, strArgs(kinds)...)
	} else if q.Get("money_in") == "1" {
		where = append(where, "l.kind IN ('topup','payment','voucher')")
	}
	custs, err := intValues(q, "customer_id")
	if badFilter(w, err) {
		return
	}
	if len(custs) > 0 {
		where, args = append(where, inSQL("l.customer_id", len(custs))), append(args, custs...)
	}
	paid, err := enumValues(q, "paid", []string{"0", "1"})
	if badFilter(w, err) {
		return
	}
	if len(paid) == 1 {
		where, args = append(where, "l.paid=?"), append(args, paid[0])
	}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		where, args = append(where, "("+custNameSQL("c", "l.customer_id")+" LIKE ? OR l.invoice_no LIKE ? OR l.note LIKE ?)"), append(args, "%"+v+"%", "%"+v+"%", "%"+v+"%")
	}
	sw, sa := custScope(r, "l.customer_id")
	w2 := strings.Join(where, " AND ") + sw
	args = append(args, sa...)
	var total int64
	var sum, unpaid sql.NullString
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*), SUM(l.amount), SUM(CASE WHEN l.paid=0 THEN l.amount ELSE 0 END)
		FROM ledger l LEFT JOIN customers c ON c.id=l.customer_id WHERE `+w2, args...).Scan(&total, &sum, &unpaid)
	limit := clampInt(q.Get("limit"), 100, 1, 1000)
	offset := clampInt(q.Get("offset"), 0, 0, 1<<30)
	rows, err := a.DB.QueryContext(r.Context(), `SELECT `+ledgerCols+` FROM ledger l LEFT JOIN customers c ON c.id=l.customer_id
		WHERE `+w2+` ORDER BY l.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out, err := scanLedger(rows)
	if err != nil {
		serverError(w, err)
		return
	}
	s, _ := money.Parse(orZero(sum.String))
	u, _ := money.Parse(orZero(unpaid.String))
	ok(w, map[string]any{"rows": out, "total": total, "totals": map[string]string{"amount": s.String(), "unpaid": u.String()}})
}

// invoiceData is one ledger row with everything an invoice page prints.
func (a *API) invoiceData(ctx context.Context, ledgerID int64) (map[string]any, int64, error) {
	var cid int64
	var name, company, email, addr, city, country, vat, kind, amt, note, invoice string
	var paid, gone bool
	var at time.Time
	err := a.DB.QueryRowContext(ctx, `SELECT l.customer_id, c.id IS NULL, COALESCE(c.name,x.name,''), COALESCE(c.company,x.company,''), COALESCE(c.email,x.email,''),
			COALESCE(c.address,x.address,''), COALESCE(c.city,x.city,''), COALESCE(c.country,x.country,''), COALESCE(c.vat_number,x.vat_number,''),
			l.kind, l.amount, l.note, l.paid, l.invoice_no, l.created_at
		FROM ledger l LEFT JOIN customers c ON c.id=l.customer_id LEFT JOIN deleted_customers x ON x.id=l.customer_id WHERE l.id=?`, ledgerID).
		Scan(&cid, &gone, &name, &company, &email, &addr, &city, &country, &vat, &kind, &amt, &note, &paid, &invoice, &at)
	if err != nil {
		return nil, 0, err
	}
	set, _ := store.Settings(ctx, a.DB)
	return map[string]any{
		"id": ledgerID, "invoice_no": invoice, "kind": kind, "amount": amt, "note": note, "paid": paid, "created_at": at, "customer_deleted": gone,
		"customer": map[string]string{"name": name, "company": company, "email": email, "address": addr, "city": city, "country": country, "vat_number": vat},
		"seller":   map[string]string{"name": set["company_name"], "address": set["company_address"]},
	}, cid, nil
}

func (a *API) ledgerEntry(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	inv, cid, err := a.invoiceData(r.Context(), id)
	if err != nil || !a.ownsCustomer(r, cid) {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	ok(w, inv)
}

func (a *API) ledgerUpdate(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var in struct {
		Paid *bool   `json:"paid"`
		Note *string `json:"note"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	var cid int64
	if err := a.DB.QueryRowContext(r.Context(), `SELECT customer_id FROM ledger WHERE id=?`, id).Scan(&cid); err != nil || !a.ownsCustomer(r, cid) {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	if in.Paid != nil {
		a.DB.ExecContext(r.Context(), `UPDATE ledger SET paid=? WHERE id=?`, *in.Paid, id)
	}
	if in.Note != nil {
		a.DB.ExecContext(r.Context(), `UPDATE ledger SET note=? WHERE id=?`, trimTo(*in.Note, 255), id)
	}
	a.audit(r, currentUser(r), "update", fmt.Sprintf("ledger #%d", id), "")
	a.ledgerEntry(w, r)
}

var receiptTypes = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp", "application/pdf": ".pdf"}

func (a *API) receiptDir() string { return filepath.Join(a.DataDir, "receipts") }

func (a *API) receiptUpload(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var cid int64
	var old string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT customer_id, receipt FROM ledger WHERE id=?`, id).Scan(&cid, &old); err != nil || !a.ownsCustomer(r, cid) {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	ct, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";")
	ext, okType := receiptTypes[strings.TrimSpace(ct)]
	if !okType {
		fail(w, http.StatusUnsupportedMediaType, "Upload a PNG, JPEG, WebP or PDF file.")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 5<<20+1))
	if err != nil || len(body) == 0 {
		fail(w, http.StatusBadRequest, "The file is empty.")
		return
	}
	if len(body) > 5<<20 {
		fail(w, http.StatusRequestEntityTooLarge, "The file is larger than 5 MB.")
		return
	}
	if http.DetectContentType(body) != strings.TrimSpace(ct) && !(ct == "image/webp" && strings.HasPrefix(http.DetectContentType(body), "image/webp")) {
		fail(w, http.StatusBadRequest, "The file content does not match its type.")
		return
	}
	if err := os.MkdirAll(a.receiptDir(), 0o750); err != nil {
		serverError(w, err)
		return
	}
	name := fmt.Sprintf("%d-%s%s", id, newToken()[:12], ext)
	if err := os.WriteFile(filepath.Join(a.receiptDir(), name), body, 0o640); err != nil {
		serverError(w, err)
		return
	}
	a.DB.ExecContext(r.Context(), `UPDATE ledger SET receipt=? WHERE id=?`, name, id)
	if old != "" && reReceipt.MatchString(old) {
		os.Remove(filepath.Join(a.receiptDir(), old))
	}
	a.audit(r, currentUser(r), "receipt", fmt.Sprintf("ledger #%d", id), name)
	ok(w, map[string]bool{"ok": true})
}

var reReceipt = regexp.MustCompile(`^\d+-[0-9a-f]{12}\.(png|jpg|webp|pdf)$`)

func (a *API) receiptDownload(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var cid int64
	var name string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT customer_id, receipt FROM ledger WHERE id=?`, id).Scan(&cid, &name); err != nil ||
		!a.ownsCustomer(r, cid) || !reReceipt.MatchString(name) {
		fail(w, http.StatusNotFound, "No receipt.")
		return
	}
	for ct, ext := range receiptTypes {
		if strings.HasSuffix(name, ext) {
			w.Header().Set("Content-Type", ct)
		}
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeFile(w, r, filepath.Join(a.receiptDir(), name))
}

// ---------------------------------------------------------------- online payments

func (a *API) paymentsList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	where, args := []string{"1=1"}, []any{}
	sts, err := enumValues(q, "status", a.columnEnum(r.Context(), "payments", "status"))
	if badFilter(w, err) {
		return
	}
	if len(sts) > 0 {
		where, args = append(where, inSQL("p.status", len(sts))), append(args, strArgs(sts)...)
	}
	custs, err := intValues(q, "customer_id")
	if badFilter(w, err) {
		return
	}
	if len(custs) > 0 {
		where, args = append(where, inSQL("p.customer_id", len(custs))), append(args, custs...)
	}
	sw, sa := custScope(r, "p.customer_id")
	rows, err := a.DB.QueryContext(r.Context(), `SELECT p.id, p.customer_id, `+custNameSQL("c", "p.customer_id")+`, c.id IS NULL, p.provider, COALESCE(m.name,''), COALESCE(p.provider_ref,''),
			p.amount, p.fee, p.status, p.note, p.ledger_id, p.created_at, p.paid_at
		FROM payments p LEFT JOIN customers c ON c.id=p.customer_id LEFT JOIN payment_methods m ON m.id=p.payment_method_id
		WHERE `+strings.Join(where, " AND ")+sw+` ORDER BY p.id DESC LIMIT ?`, append(append(args, sa...), clampInt(q.Get("limit"), 200, 1, 1000))...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, cid int64
		var name, prov, method, ref, amt, fee, status, note string
		var gone bool
		var lid sql.NullInt64
		var at time.Time
		var paidAt sql.NullTime
		rows.Scan(&id, &cid, &name, &gone, &prov, &method, &ref, &amt, &fee, &status, &note, &lid, &at, &paidAt)
		row := map[string]any{"id": id, "customer_id": cid, "customer": name, "customer_deleted": gone, "provider": prov, "method": method, "reference": ref,
			"amount": amt, "fee": fee, "status": status, "note": note, "ledger_id": nil, "created_at": at, "paid_at": nil}
		if lid.Valid {
			row["ledger_id"] = lid.Int64
		}
		if paidAt.Valid {
			row["paid_at"] = paidAt.Time
		}
		out = append(out, row)
	}
	ok(w, out)
}

var errAlreadyPaid = errors.New("already paid")

// settlePayment credits a payment once. A second call for the same payment does nothing.
func (a *API) settlePayment(ctx context.Context, paymentID int64, ref, by string) error {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var cid int64
	var amtRaw, status, provider string
	if err := tx.QueryRowContext(ctx, `SELECT customer_id, amount, status, provider FROM payments WHERE id=? FOR UPDATE`, paymentID).
		Scan(&cid, &amtRaw, &status, &provider); err != nil {
		return err
	}
	if status == "paid" {
		return errAlreadyPaid
	}
	if status != "pending" {
		return badInput("This payment is %s and cannot be credited.", status)
	}
	amt, _ := money.Parse(amtRaw)
	note := provider + " payment"
	if ref != "" {
		note += " " + ref
	}
	lid, after, err := creditTx(ctx, tx, cid, amt, "payment", note, by, true)
	if err != nil {
		return err
	}
	q := `UPDATE payments SET status='paid', paid_at=UTC_TIMESTAMP(), ledger_id=? WHERE id=?`
	args := []any{lid, paymentID}
	if ref != "" {
		q = `UPDATE payments SET status='paid', paid_at=UTC_TIMESTAMP(), ledger_id=?, provider_ref=COALESCE(provider_ref, ?) WHERE id=?`
		args = []any{lid, ref, paymentID}
	}
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	log.Printf("payment %d credited: customer %d $%s", paymentID, cid, amt)
	a.receiptMail(cid, "payment", amt, after)
	return nil
}

func (a *API) paymentApprove(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var cid int64
	if err := a.DB.QueryRowContext(r.Context(), `SELECT customer_id FROM payments WHERE id=?`, id).Scan(&cid); err != nil || !a.ownsCustomer(r, cid) {
		fail(w, http.StatusNotFound, "Payment not found.")
		return
	}
	err := a.settlePayment(r.Context(), id, "", currentUser(r).Username)
	if errors.Is(err, errAlreadyPaid) {
		fail(w, http.StatusConflict, "This payment was already credited.")
		return
	}
	if err != nil {
		a.writeError(w, err)
		return
	}
	a.audit(r, currentUser(r), "payment_approve", fmt.Sprintf("payments #%d", id), "")
	ok(w, map[string]bool{"ok": true})
}

func (a *API) paymentReject(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var cid int64
	if err := a.DB.QueryRowContext(r.Context(), `SELECT customer_id FROM payments WHERE id=?`, id).Scan(&cid); err != nil || !a.ownsCustomer(r, cid) {
		fail(w, http.StatusNotFound, "Payment not found.")
		return
	}
	res, err := a.DB.ExecContext(r.Context(), `UPDATE payments SET status='cancelled' WHERE id=? AND status='pending'`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, http.StatusConflict, "Only pending payments can be rejected.")
		return
	}
	a.audit(r, currentUser(r), "payment_reject", fmt.Sprintf("payments #%d", id), "")
	ok(w, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- vouchers

const voucherAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // no 0/O or 1/I

func voucherCode() string {
	b := make([]byte, 12)
	for i := range b {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(voucherAlphabet))))
		b[i] = voucherAlphabet[n.Int64()]
	}
	return string(b[:4]) + "-" + string(b[4:8]) + "-" + string(b[8:])
}

func normVoucher(s string) string {
	s = strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(s), " ", ""), "-", ""))
	if len(s) != 12 {
		return s
	}
	return s[:4] + "-" + s[4:8] + "-" + s[8:]
}

func (a *API) vouchersGenerate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Count      int    `json:"count"`
		Amount     string `json:"amount"`
		RatePlanID int64  `json:"rate_plan_id"`
		Tag        string `json:"tag"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Count < 1 || in.Count > 1000 {
		fail(w, http.StatusBadRequest, "Make between 1 and 1000 vouchers at a time.")
		return
	}
	amt, err := money.Parse(in.Amount)
	if err != nil || amt <= 0 {
		fail(w, http.StatusBadRequest, "Enter the voucher value, like 10.")
		return
	}
	var plan any
	if in.RatePlanID > 0 {
		plan = in.RatePlanID
	}
	codes := []string{}
	for len(codes) < in.Count {
		c := voucherCode()
		if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO vouchers (code, amount, rate_plan_id, tag) VALUES (?,?,?,?)`,
			c, amt.String(), plan, trimTo(strings.TrimSpace(in.Tag), 80)); err != nil {
			if strings.Contains(err.Error(), "1062") {
				continue
			}
			a.writeError(w, err)
			return
		}
		codes = append(codes, c)
	}
	a.audit(r, currentUser(r), "vouchers", in.Tag, fmt.Sprintf("%d x %s", in.Count, amt))
	ok(w, map[string]any{"codes": codes, "amount": amt.String()})
}

// redeemVoucher marks a voucher used and credits the customer, once.
func (a *API) redeemVoucher(ctx context.Context, custID int64, code, by string) (money.Micro, money.Micro, error) {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	var vid int64
	var amtRaw string
	var plan, used sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT id, amount, rate_plan_id, used_by FROM vouchers WHERE code=? FOR UPDATE`, normVoucher(code)).Scan(&vid, &amtRaw, &plan, &used)
	if err == sql.ErrNoRows {
		return 0, 0, badInput("That voucher code does not exist.")
	}
	if err != nil {
		return 0, 0, err
	}
	if used.Valid {
		return 0, 0, badInput("That voucher was already used.")
	}
	amt, _ := money.Parse(amtRaw)
	if _, err := tx.ExecContext(ctx, `UPDATE vouchers SET used_by=?, used_at=UTC_TIMESTAMP() WHERE id=?`, custID, vid); err != nil {
		return 0, 0, err
	}
	_, after, err := creditTx(ctx, tx, custID, amt, "voucher", "Voucher "+normVoucher(code), by, true)
	if err != nil {
		return 0, 0, err
	}
	if plan.Valid {
		if _, err := tx.ExecContext(ctx, `UPDATE customers SET rate_plan_id=? WHERE id=?`, plan.Int64, custID); err != nil {
			return 0, 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	a.receiptMail(custID, "voucher", amt, after)
	return amt, after, nil
}

func (a *API) redeemForCustomer(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	if !a.ownsCustomer(r, id) {
		fail(w, http.StatusNotFound, "Customer not found.")
		return
	}
	var in struct{ Code string }
	if !readJSON(w, r, &in) {
		return
	}
	amt, after, err := a.redeemVoucher(r.Context(), id, in.Code, currentUser(r).Username)
	if err != nil {
		a.writeError(w, err)
		return
	}
	a.audit(r, currentUser(r), "voucher", fmt.Sprintf("customers #%d", id), amt.String())
	ok(w, map[string]string{"amount": amt.String(), "balance": after.String()})
}

// ---------------------------------------------------------------- bulk create

const pwAlphabet = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func randomString(n int, alphabet string) string {
	b := make([]byte, n)
	for i := range b {
		x, _ := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		b[i] = alphabet[x.Int64()]
	}
	return string(b)
}

type credential struct {
	Customer string `json:"customer"`
	Username string `json:"username"`
	Secret   string `json:"secret"`
}

func credentialsCSV(list []credential) string {
	var b strings.Builder
	cw := csv.NewWriter(&b)
	cw.Write([]string{"customer", "username", "password"})
	for _, c := range list {
		cw.Write([]string{c.Customer, c.Username, c.Secret})
	}
	cw.Flush()
	return b.String()
}

// newSIP adds one password SIP account with a random password.
func (a *API) newSIP(ctx context.Context, custID int64, username string) (string, error) {
	if pjsip.ReservedName(username) {
		return "", badInput(errSIPReserved)
	}
	secret := randomString(16, pwAlphabet)
	res, err := a.DB.ExecContext(ctx, `INSERT INTO sip_accounts (customer_id, username, secret, auth_type) VALUES (?,?,?,'password')`, custID, username, secret)
	if err != nil {
		return "", err
	}
	id, _ := res.LastInsertId()
	return secret, pjsip.SyncSIPAccount(ctx, a.DB, id, "")
}

func (a *API) bulkCustomers(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Count      int    `json:"count"`
		NamePrefix string `json:"name_prefix"`
		RatePlanID int64  `json:"rate_plan_id"`
		Billing    string `json:"billing"`
		Credit     string `json:"credit"`
		WithSIP    bool   `json:"with_sip"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Count < 1 || in.Count > 500 {
		fail(w, http.StatusBadRequest, "Create between 1 and 500 customers at a time.")
		return
	}
	in.NamePrefix = strings.TrimSpace(in.NamePrefix)
	if in.NamePrefix == "" || len(in.NamePrefix) > 60 {
		fail(w, http.StatusBadRequest, "Enter a name start of up to 60 characters, like \"Shop\".")
		return
	}
	if in.Billing == "" {
		in.Billing = "prepaid"
	}
	if in.Billing != "prepaid" && in.Billing != "postpaid" {
		fail(w, http.StatusBadRequest, "Billing must be prepaid or postpaid.")
		return
	}
	credit, err := money.Parse(orZero(in.Credit))
	if err != nil || credit < 0 {
		fail(w, http.StatusBadRequest, "Starting balance must be an amount like 5.")
		return
	}
	var plan any
	if in.RatePlanID > 0 {
		plan = in.RatePlanID
	}
	var mgr any
	if u := currentUser(r); u.OwnOnly {
		mgr = u.ID
	}
	set, _ := store.Settings(r.Context(), a.DB)
	var made []credential
	created := 0
	for i := 1; created < in.Count && i < in.Count+1000; i++ {
		name := fmt.Sprintf("%s-%04d", in.NamePrefix, i)
		res, err := a.DB.ExecContext(r.Context(), `INSERT INTO customers (name, billing, rate_plan_id, account_manager_id, low_balance_alert, currency)
			SELECT ?,?,?,?,?,? FROM DUAL WHERE NOT EXISTS (SELECT 1 FROM customers WHERE name=?)`,
			name, in.Billing, plan, mgr, orZero(set["default_low_balance_alert"]), currency.Code(), name)
		if err != nil {
			a.writeError(w, err)
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue // name taken: try the next number
		}
		cid, _ := res.LastInsertId()
		created++
		a.startingCredit(r.Context(), cid)
		if credit > 0 {
			a.credit(r.Context(), cid, credit, "topup", "Bulk create", currentUser(r).Username, true)
		}
		if in.WithSIP {
			user := ""
			for try := 0; try < 5 && user == ""; try++ {
				candidate := strings.ToLower(randomString(8, "abcdefghjkmnpqrstuvwxyz23456789"))
				secret, err := a.newSIP(r.Context(), cid, candidate)
				if err == nil {
					user = candidate
					made = append(made, credential{Customer: name, Username: candidate, Secret: secret})
				}
			}
		} else {
			made = append(made, credential{Customer: name})
		}
	}
	a.audit(r, currentUser(r), "bulk_create", "customers", fmt.Sprintf("%d %s", created, in.NamePrefix))
	ok(w, map[string]any{"created": created, "rows": made, "csv": credentialsCSV(made)})
}

func (a *API) bulkSIP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CustomerID int64  `json:"customer_id"`
		Count      int    `json:"count"`
		Prefix     string `json:"prefix"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !a.ownsCustomer(r, in.CustomerID) {
		fail(w, http.StatusNotFound, "Customer not found.")
		return
	}
	if in.Count < 1 || in.Count > 500 {
		fail(w, http.StatusBadRequest, "Create between 1 and 500 SIP accounts at a time.")
		return
	}
	in.Prefix = strings.TrimSpace(in.Prefix)
	if in.Prefix != "" && !regexp.MustCompile(`^[A-Za-z0-9_.-]{1,30}$`).MatchString(in.Prefix) {
		fail(w, http.StatusBadRequest, "The username start may use letters, digits, dots, dashes and underscores, up to 30.")
		return
	}
	var name string
	var limit, have int
	if err := a.DB.QueryRowContext(r.Context(), `SELECT name, max_sip_accounts, (SELECT COUNT(*) FROM sip_accounts WHERE customer_id=?) FROM customers WHERE id=?`,
		in.CustomerID, in.CustomerID).Scan(&name, &limit, &have); err != nil {
		fail(w, http.StatusNotFound, "Customer not found.")
		return
	}
	if limit > 0 && have+in.Count > limit {
		fail(w, http.StatusBadRequest, fmt.Sprintf("This customer may have at most %d SIP accounts and already has %d.", limit, have))
		return
	}
	var made []credential
	for i := 1; len(made) < in.Count && i < in.Count+5000; i++ {
		user := fmt.Sprintf("%s%04d", in.Prefix, i)
		if in.Prefix == "" {
			user = strings.ToLower(randomString(8, "abcdefghjkmnpqrstuvwxyz23456789"))
		}
		if len(user) < 3 {
			continue
		}
		secret, err := a.newSIP(r.Context(), in.CustomerID, user)
		if err != nil {
			continue // username taken
		}
		made = append(made, credential{Customer: name, Username: user, Secret: secret})
	}
	a.audit(r, currentUser(r), "bulk_create", fmt.Sprintf("sip-accounts customer #%d", in.CustomerID), strconv.Itoa(len(made)))
	ok(w, map[string]any{"created": len(made), "rows": made, "csv": credentialsCSV(made)})
}

// setPortal turns customer portal access on or off and sets its password.
func (a *API) setPortal(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	if !a.ownsCustomer(r, id) {
		fail(w, http.StatusNotFound, "Customer not found.")
		return
	}
	var in struct {
		Enabled     bool   `json:"enabled"`
		Password    string `json:"password"`
		Generate    bool   `json:"generate"`
		SendWelcome bool   `json:"send_welcome"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	var name, email, hash string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT name, email, portal_password_hash FROM customers WHERE id=?`, id).Scan(&name, &email, &hash); err != nil {
		fail(w, http.StatusNotFound, "Customer not found.")
		return
	}
	if in.Enabled && email == "" {
		fail(w, http.StatusBadRequest, "Add the customer's email first: it is their portal sign-in name.")
		return
	}
	shown := ""
	if in.Generate {
		in.Password = randomString(14, pwAlphabet)
		shown = in.Password
	}
	if in.Password != "" {
		if len(in.Password) < minPasswordLen {
			fail(w, http.StatusBadRequest, "Use at least 10 characters for the portal password.")
			return
		}
		h, _ := bcrypt.GenerateFromPassword([]byte(in.Password), 12)
		hash = string(h)
		// a new password signs the customer out everywhere: the portal and the apps (the hash is all that is kept)
		a.DB.ExecContext(r.Context(), `DELETE FROM portal_sessions WHERE customer_id=?`, id)
		a.DB.ExecContext(r.Context(), `UPDATE app_sessions SET revoked_at=UTC_TIMESTAMP() WHERE customer_id=? AND revoked_at IS NULL`, id)
		how := "typed by staff"
		if in.Generate {
			how = "generated"
		}
		a.audit(r, currentUser(r), "portal_password", fmt.Sprintf("customers #%d", id), how)
	}
	if in.Enabled && hash == "" {
		fail(w, http.StatusBadRequest, "Set a portal password (or generate one) to turn the portal on.")
		return
	}
	a.DB.ExecContext(r.Context(), `UPDATE customers SET portal_enabled=?, portal_password_hash=? WHERE id=?`, in.Enabled, hash, id)
	if !in.Enabled {
		a.DB.ExecContext(r.Context(), `DELETE FROM portal_sessions WHERE customer_id=?`, id)
	}
	sent := false
	if in.Enabled && in.SendWelcome && a.Notify != nil {
		sent = a.Notify.Template(r.Context(), "welcome", email, map[string]string{"name": name}) == nil
	}
	a.audit(r, currentUser(r), "portal", fmt.Sprintf("customers #%d", id), strconv.FormatBool(in.Enabled))
	ok(w, map[string]any{"enabled": in.Enabled, "password": shown, "welcome_sent": sent})
}

// ---------------------------------------------------------------- carriers and rates

func (a *API) carrierTopup(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var in struct{ Amount, Note string }
	if !readJSON(w, r, &in) {
		return
	}
	amt, err := money.Parse(in.Amount)
	if err != nil || amt == 0 {
		fail(w, http.StatusBadRequest, "Enter an amount like 100 or -20.")
		return
	}
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	key, done := a.idemClaim(w, r, tx, idemPrint("carrier", id, amt, in.Note))
	if done {
		return
	}
	var balRaw string
	if err := tx.QueryRowContext(r.Context(), `SELECT balance FROM carriers WHERE id=? FOR UPDATE`, id).Scan(&balRaw); err != nil {
		fail(w, http.StatusNotFound, "Carrier not found.")
		return
	}
	bal, _ := money.Parse(balRaw)
	after := bal + amt
	tx.ExecContext(r.Context(), `UPDATE carriers SET balance=? WHERE id=?`, after.String(), id)
	if _, err := tx.ExecContext(r.Context(), `INSERT INTO carrier_ledger (carrier_id, amount, balance_after, note, created_by) VALUES (?,?,?,?,?)`,
		id, amt.String(), after.String(), trimTo(in.Note, 255), currentUser(r).Username); err != nil {
		serverError(w, err)
		return
	}
	answer := map[string]string{"balance": after.String()}
	if err := idemStore(r.Context(), tx, key, answer); err != nil {
		serverError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, currentUser(r), "carrier_topup", fmt.Sprintf("carriers #%d", id), amt.String())
	ok(w, answer)
}

func (a *API) carrierLedger(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT id, amount, balance_after, note, created_by, created_at FROM carrier_ledger WHERE carrier_id=? ORDER BY id DESC LIMIT 200`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var lid int64
		var amt, after, note, by string
		var at time.Time
		rows.Scan(&lid, &amt, &after, &note, &by, &at)
		out = append(out, map[string]any{"id": lid, "amount": amt, "balance_after": after, "note": note, "created_by": by, "created_at": at})
	}
	ok(w, out)
}

// adjustRates raises or lowers every rate of a plan (or those under a prefix) by a percentage.
func (a *API) adjustRates(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var in struct {
		Percent float64 `json:"percent"`
		Prefix  string  `json:"prefix"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Percent == 0 || in.Percent < -90 || in.Percent > 1000 {
		fail(w, http.StatusBadRequest, "Enter a change between -90 and 1000 percent, like 5 or -10.")
		return
	}
	if in.Prefix != "" && !isDigits(in.Prefix) {
		fail(w, http.StatusBadRequest, "Prefix must be digits only.")
		return
	}
	res, err := a.DB.ExecContext(r.Context(), `UPDATE rates SET rate = ROUND(rate * ?, 6) WHERE plan_id=? AND prefix LIKE ?`,
		1+in.Percent/100, id, in.Prefix+"%")
	if err != nil {
		serverError(w, err)
		return
	}
	n, _ := res.RowsAffected()
	a.audit(r, currentUser(r), "adjust_rates", fmt.Sprintf("rate-plans #%d", id), fmt.Sprintf("%+.2f%% prefix %q: %d rates", in.Percent, in.Prefix, n))
	ok(w, map[string]int64{"changed": n})
}
