package messaging

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strconv"
	"strings"

	"rsc.io/qr"

	"anycall-switch/internal/dialer"
)

// Buy charges the customer and gets an eSIM for the package. Manual stock is handed out at
// once; an HTTP supplier is asked for one. If the supplier fails the money comes back.
func Buy(ctx context.Context, db *sql.DB, custID, packageID int64, by string) (int64, error) {
	var name, kind, priceRaw, costRaw, pstatus, vstatus, code string
	var provID int64
	err := db.QueryRowContext(ctx, `SELECT p.name, p.price, p.cost, p.status, p.provider_code, v.id, v.kind, v.status
		FROM esim_packages p JOIN esim_providers v ON v.id=p.provider_id WHERE p.id=?`, packageID).
		Scan(&name, &priceRaw, &costRaw, &pstatus, &code, &provID, &kind, &vstatus)
	if err == sql.ErrNoRows || pstatus != "active" || vstatus != "active" {
		return 0, UserError("This package is not for sale now.")
	}
	if err != nil {
		return 0, err
	}
	price := dec(priceRaw)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	lid, err := charge(ctx, tx, custID, price, "esim", "eSIM "+name, by)
	if err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO esim_orders (customer_id, package_id, price, cost, ledger_id) VALUES (?,?,?,?,?)`,
		custID, packageID, price.String(), dec(costRaw).String(), lid)
	if err != nil {
		return 0, err
	}
	oid, _ := res.LastInsertId()
	if kind == "manual" {
		var sid int64
		var iccid, lpa string
		err := tx.QueryRowContext(ctx, `SELECT id, iccid, lpa FROM esim_stock WHERE package_id=? AND status='available' ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED`, packageID).
			Scan(&sid, &iccid, &lpa)
		if err == sql.ErrNoRows {
			return 0, UserError("This package is sold out. Try again later.")
		}
		if err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE esim_stock SET status='sold', order_id=? WHERE id=?`, oid, sid); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE esim_orders SET status='ready', iccid=?, lpa=?, ready_at=UTC_TIMESTAMP() WHERE id=?`, iccid, lpa, oid); err != nil {
			return 0, err
		}
		if err := tx.Commit(); err != nil {
			return 0, err
		}
		dialer.Posted(custID, price)
		return oid, nil
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	dialer.Posted(custID, price)
	order(ctx, db, oid, provID, code)
	return oid, nil
}

type esimProvider struct {
	Request
	pathOrder, pathICCID, pathLPA, pathQR, statusURL string
	pathStatus, statusFailed                         string
}

func loadESIMProvider(ctx context.Context, db *sql.DB, id int64) (esimProvider, error) {
	var p esimProvider
	err := db.QueryRowContext(ctx, `SELECT order_url, method, content_type, COALESCE(body_template,''), COALESCE(headers,''), auth_header, auth_value,
		path_order_id, path_iccid, path_lpa, path_qr_url, status_url, path_status, status_failed FROM esim_providers WHERE id=?`, id).
		Scan(&p.URL, &p.Method, &p.ContentType, &p.Body, &p.Headers, &p.AuthHeader, &p.AuthValue, &p.pathOrder, &p.pathICCID, &p.pathLPA, &p.pathQR, &p.statusURL,
			&p.pathStatus, &p.statusFailed)
	return p, err
}

// order asks an HTTP supplier for the eSIM and stores what came back.
func order(ctx context.Context, db *sql.DB, oid, provID int64, code string) {
	p, err := loadESIMProvider(ctx, db, provID)
	if err != nil {
		FailOrder(ctx, db, oid, "The supplier is not set up.")
		return
	}
	if strings.TrimSpace(p.Body) == "" && p.ContentType == "json" {
		p.Body = `{"package":"{package}","reference":"{ref}"}`
	} else if strings.TrimSpace(p.Body) == "" {
		p.Body = "package={package}&reference={ref}"
	}
	p.Vars = map[string]string{"package": code, "ref": "order-" + strconv.FormatInt(oid, 10)}
	res, err := Do(ctx, p.Request)
	if err == nil && (res.Status < 200 || res.Status > 299) {
		err = fmt.Errorf("the supplier answered HTTP %d: %s", res.Status, Snippet(res.Body))
	}
	if err != nil {
		FailOrder(ctx, db, oid, err.Error())
		return
	}
	saveOrder(ctx, db, oid, p, res)
}

func saveOrder(ctx context.Context, db *sql.DB, oid int64, p esimProvider, res *Response) {
	ref, iccid, lpa, qrURL := Path(res.JSON, p.pathOrder), Path(res.JSON, p.pathICCID), Path(res.JSON, p.pathLPA), Path(res.JSON, p.pathQR)
	if st := strings.TrimSpace(Path(res.JSON, p.pathStatus)); p.pathStatus != "" && st != "" && p.statusFailed != "" {
		for _, bad := range strings.Split(p.statusFailed, ",") {
			if strings.EqualFold(strings.TrimSpace(bad), st) {
				FailOrder(ctx, db, oid, "The supplier could not supply this eSIM (status "+trim(st, 40)+").")
				return
			}
		}
	}
	if lpa != "" && !strings.HasPrefix(strings.ToUpper(lpa), "LPA:") && strings.Contains(lpa, "$") {
		lpa = "LPA:1$" + strings.TrimPrefix(lpa, "1$")
	}
	st := "pending"
	if lpa != "" {
		st = "ready"
	}
	if st == "pending" && ref == "" {
		FailOrder(ctx, db, oid, "The supplier answered without an order number or activation code: "+Snippet(res.Body))
		return
	}
	db.ExecContext(ctx, `UPDATE esim_orders SET status=?, provider_ref=IF(?='', provider_ref, ?), iccid=?, lpa=?, qr_url=?, error='',
		ready_at=IF(?='ready', UTC_TIMESTAMP(), NULL) WHERE id=? AND status='pending'`, st, ref, trim(ref, 120), trim(iccid, 32), trim(lpa, 255), trim(qrURL, 500), st, oid)
}

// FailOrder marks an order failed and refunds it.
func FailOrder(ctx context.Context, db *sql.DB, oid int64, why string) {
	if err := Refund(ctx, db, oid, why, "system", "failed"); err != nil {
		log.Printf("esim order %d refund: %v", oid, err)
	}
}

// Refund gives the money back and closes the order with the given status (failed or refunded).
func Refund(ctx context.Context, db *sql.DB, oid int64, why, by, status string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var cust int64
	var priceRaw, st string
	if err := tx.QueryRowContext(ctx, `SELECT customer_id, price, status FROM esim_orders WHERE id=? FOR UPDATE`, oid).Scan(&cust, &priceRaw, &st); err != nil {
		return err
	}
	if st == "refunded" || st == "failed" {
		return UserError("This order was already refunded.")
	}
	if _, err := credit(ctx, tx, cust, dec(priceRaw), "esim", refundNote(fmt.Sprintf("Refund: eSIM order #%d", oid), staffReason(why, status)), by); err != nil && (err != ErrNoCustomer || status != "failed") {
		return err // an order that fails for a deleted customer is closed without a refund
	}
	tx.ExecContext(ctx, `UPDATE esim_orders SET status=?, error=?, refund_reason=? WHERE id=?`, status, trim(why, 255), trim(staffReason(why, status), 200), oid)
	tx.ExecContext(ctx, `UPDATE esim_stock SET status='void' WHERE order_id=?`, oid)
	return tx.Commit()
}

// RefreshOrders asks suppliers about orders still waiting for an activation code;
// after 6 hours without one the order fails and is refunded.
func RefreshOrders(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `SELECT o.id, p.provider_id, o.provider_ref, o.created_at < UTC_TIMESTAMP() - INTERVAL 6 HOUR
		FROM esim_orders o JOIN esim_packages p ON p.id=o.package_id WHERE o.status='pending' AND o.created_at < UTC_TIMESTAMP() - INTERVAL 30 SECOND LIMIT 50`)
	if err != nil {
		return err
	}
	type pend struct {
		id, prov int64
		ref      string
		old      bool
	}
	var list []pend
	for rows.Next() {
		var p pend
		rows.Scan(&p.id, &p.prov, &p.ref, &p.old)
		list = append(list, p)
	}
	rows.Close()
	for _, o := range list {
		p, err := loadESIMProvider(ctx, db, o.prov)
		if err == nil && p.statusURL != "" && o.ref != "" {
			p.Method, p.URL, p.Vars = "GET", p.statusURL, map[string]string{"order_id": o.ref}
			if res, err := Do(ctx, p.Request); err == nil && res.Status >= 200 && res.Status < 300 {
				saveOrder(ctx, db, o.id, p, res)
			}
		}
		if o.old {
			var st string
			db.QueryRowContext(ctx, `SELECT status FROM esim_orders WHERE id=?`, o.id).Scan(&st)
			if st == "pending" {
				FailOrder(ctx, db, o.id, "The supplier did not send the activation code within 6 hours.")
			}
		}
	}
	return nil
}

// QRSVG draws the QR code of an activation string as SVG.
func QRSVG(text string) ([]byte, error) {
	c, err := qr.Encode(text, qr.M)
	if err != nil {
		return nil, err
	}
	const q = 4 // quiet zone
	n := c.Size + 2*q
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges"><rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="`, n, n, n, n)
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; x++ {
			if c.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+q, y+q)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return []byte(b.String()), nil
}

// staffReason is the reason staff gave for a refund ("" for automatic refunds and the default text).
func staffReason(why, status string) string {
	if status != "refunded" || why == "Refunded by staff" {
		return ""
	}
	return why
}
