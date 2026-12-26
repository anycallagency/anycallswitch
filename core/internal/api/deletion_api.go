package api

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------- customer side (portal)

func (a *API) portalDeletionGet(w http.ResponseWriter, r *http.Request) {
	id := portalCustomer(r)
	var req map[string]any
	var rid int64
	var reason, status, note string
	var at time.Time
	var decided sql.NullTime
	err := a.DB.QueryRowContext(r.Context(), `SELECT id, reason, status, created_at, decided_at, decision_note FROM deletion_requests
		WHERE customer_id=? ORDER BY id DESC LIMIT 1`, id).Scan(&rid, &reason, &status, &at, &decided, &note)
	if err == nil {
		req = map[string]any{"id": rid, "reason": reason, "status": status, "created_at": at, "decision_note": note, "decided_at": nil}
		if decided.Valid {
			req["decided_at"] = decided.Time
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		serverError(w, err)
		return
	}
	var bal string
	a.DB.QueryRowContext(r.Context(), `SELECT balance FROM customers WHERE id=?`, id).Scan(&bal)
	ok(w, map[string]any{"request": req, "balance": bal})
}

func (a *API) portalDeletionCreate(w http.ResponseWriter, r *http.Request) {
	id := portalCustomer(r)
	var in struct {
		Reason  string `json:"reason"`
		Confirm string `json:"confirm"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(strings.ToUpper(in.Confirm)) != "DELETE" {
		fail(w, http.StatusBadRequest, "Type DELETE to confirm.")
		return
	}
	var pending int
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM deletion_requests WHERE customer_id=? AND status='pending'`, id).Scan(&pending)
	if pending > 0 {
		fail(w, http.StatusConflict, "You already have a deletion request waiting for review.")
		return
	}
	if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO deletion_requests (customer_id, reason, source, source_detail, ip) VALUES (?,?,'portal',?,?)`,
		id, trimTo(strings.TrimSpace(in.Reason), 2000), "Customer portal", trimTo(clientIP(r), 45)); err != nil {
		serverError(w, err)
		return
	}
	a.DB.ExecContext(r.Context(), `INSERT INTO audit_log (username, action, target, detail, ip) VALUES (?, 'deletion_request', ?, '', ?)`,
		fmt.Sprintf("customer:%d", id), fmt.Sprintf("customer %d", id), trimTo(clientIP(r), 64))
	a.portalDeletionGet(w, r)
}

func (a *API) portalDeletionCancel(w http.ResponseWriter, r *http.Request) {
	id := portalCustomer(r)
	res, err := a.DB.ExecContext(r.Context(), `UPDATE deletion_requests SET status='cancelled', decided_at=NOW(), decided_by='customer' WHERE customer_id=? AND status='pending'`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, http.StatusConflict, "There is no pending request to cancel.")
		return
	}
	a.portalDeletionGet(w, r)
}

// ---------------------------------------------------------------- staff side

func (a *API) deletionList(w http.ResponseWriter, r *http.Request) {
	where, args := "WHERE 1=1", []any{}
	stF, okS := rsMulti(w, r, "status", "status", rsEnum("all", "pending", "approved", "rejected", "cancelled"))
	if !okS {
		return
	}
	if len(stF) > 0 && !rsHas(stF, "all") {
		where, args = where+" AND "+rsIn("d.status", stF), append(args, stF...)
	}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		l := "%" + q + "%"
		where, args = where+" AND (c.name LIKE ? OR c.email LIKE ? OR d.reason LIKE ?)", append(args, l, l, l)
	}
	limit := stirClamp(stirAtoiQ(r, "limit", 50), 1, 500)
	offset := stirClamp(stirAtoiQ(r, "offset", 0), 0, 1<<30)
	var total int
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM deletion_requests d JOIN customers c ON c.id=d.customer_id `+where, args...).Scan(&total)
	rows, err := a.DB.QueryContext(r.Context(), `SELECT d.id, d.customer_id, c.name, c.email, c.balance, c.status, c.portal_enabled, d.reason, d.source, d.source_detail,
		d.status, d.ip, d.created_at, d.decided_at, d.decided_by, d.decision_note,
		(SELECT COUNT(*) FROM sip_accounts s WHERE s.customer_id=d.customer_id AND s.status='active'),
		(SELECT COUNT(*) FROM dids n WHERE n.customer_id=d.customer_id),
		(SELECT COUNT(*) FROM ledger l WHERE l.customer_id=d.customer_id AND l.paid=0)
		FROM deletion_requests d JOIN customers c ON c.id=d.customer_id `+where+` ORDER BY d.status='pending' DESC, d.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, cust int64
		var name, email, bal, cst, reason, src, srcDetail, st, ip, by, note string
		var portal bool
		var at time.Time
		var dec sql.NullTime
		var sips, nums, unpaid int
		rows.Scan(&id, &cust, &name, &email, &bal, &cst, &portal, &reason, &src, &srcDetail, &st, &ip, &at, &dec, &by, &note, &sips, &nums, &unpaid)
		blockers := []string{}
		if b, _ := strconv.ParseFloat(bal, 64); b > 0.000001 {
			blockers = append(blockers, "Balance left on the account")
		}
		if nums > 0 {
			blockers = append(blockers, fmt.Sprintf("%d number(s) still assigned", nums))
		}
		if unpaid > 0 {
			blockers = append(blockers, fmt.Sprintf("%d unpaid invoice(s)", unpaid))
		}
		out = append(out, map[string]any{"id": id, "customer_id": cust, "customer": name, "email": email, "login": email, "balance": bal,
			"customer_status": cst, "account_enabled": cst == "active", "portal_enabled": portal, "reason": reason, "source": src, "source_detail": srcDetail,
			"status": st, "ip": ip, "created_at": at, "decided_by": by, "decision_note": note, "decided_at": nullTime(dec),
			"sip_accounts": sips, "numbers": nums, "unpaid_invoices": unpaid, "blockers": blockers})
	}
	counts := map[string]int{}
	cr, err := a.DB.QueryContext(r.Context(), `SELECT status, COUNT(*) FROM deletion_requests GROUP BY status`)
	if err == nil {
		for cr.Next() {
			var s string
			var n int
			cr.Scan(&s, &n)
			counts[s] = n
			counts["all"] += n
		}
		cr.Close()
	}
	ok(w, map[string]any{"rows": out, "total": total, "counts": counts})
}

func (a *API) deletionDecide(approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, okID := pathID(w, r)
		if !okID {
			return
		}
		var in struct {
			Note string `json:"note"`
		}
		if !readJSON(w, r, &in) {
			return
		}
		note := trimTo(strings.TrimSpace(in.Note), 255)
		if !approve && note == "" {
			fail(w, http.StatusBadRequest, "Tell the customer why the request is refused.")
			return
		}
		ctx := r.Context()
		tx, err := a.DB.BeginTx(ctx, nil)
		if err != nil {
			serverError(w, err)
			return
		}
		defer tx.Rollback()
		var cust int64
		var st string
		if err := tx.QueryRowContext(ctx, `SELECT customer_id, status FROM deletion_requests WHERE id=? FOR UPDATE`, id).Scan(&cust, &st); err != nil {
			fail(w, http.StatusNotFound, "That request does not exist.")
			return
		}
		if st != "pending" {
			fail(w, http.StatusConflict, "This request was already "+st+".")
			return
		}
		status := stirPick(approve, "approved", "rejected")
		if _, err := tx.ExecContext(ctx, `UPDATE deletion_requests SET status=?, decided_at=NOW(), decided_by=?, decision_note=? WHERE id=?`,
			status, stirUser(r), note, id); err != nil {
			serverError(w, err)
			return
		}
		if approve {
			if err := anonymiseCustomer(r, tx, cust); err != nil {
				serverError(w, err)
				return
			}
		}
		if err := tx.Commit(); err != nil {
			serverError(w, err)
			return
		}
		a.audit(r, currentUser(r), "deletion_"+stirPick(approve, "approve", "reject"), fmt.Sprintf("customer %d", cust), note)
		ok(w, map[string]any{"id": id, "status": status})
	}
}

// anonymiseCustomer removes personal data and shuts access, but keeps call and money records for the books.
func anonymiseCustomer(r *http.Request, tx *sql.Tx, cust int64) error {
	ctx := r.Context()
	steps := []struct {
		q    string
		args []any
	}{
		{`UPDATE customers SET name=?, email='', company='', phone='', address='', city='', country='', vat_number='', telegram_chat_id='',
			portal_enabled=0, portal_password_hash='', status='suspended', low_balance_alert=0 WHERE id=?`, []any{fmt.Sprintf("Deleted customer #%d", cust), cust}},
		{`DELETE FROM portal_sessions WHERE customer_id=?`, []any{cust}},
		{`UPDATE sip_accounts SET status='disabled', secret=?, ip_allow='', callerid='' WHERE customer_id=?`, []any{randHex(24), cust}},
		{`UPDATE dids SET customer_id=NULL, status='available', dest_type='none', sip_account_id=NULL, forward_to='' WHERE customer_id=?`, []any{cust}},
		{`DELETE FROM stir_tns WHERE customer_id=?`, []any{cust}},
		{`UPDATE abuse_reports SET customer_id=NULL WHERE customer_id=?`, []any{cust}},
	}
	for _, s := range steps {
		if _, err := tx.ExecContext(ctx, s.q, s.args...); err != nil {
			return fmt.Errorf("anonymise customer %d: %w", cust, err)
		}
	}
	return nil
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)[:n]
}
