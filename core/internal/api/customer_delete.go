package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"anycall-switch/internal/anycall"
	"anycall-switch/internal/jobs"
	"anycall-switch/internal/pjsip"
)

// Deleting a customer removes the account with its personal and technical data and keeps every record of money,
// sales and calls. Those rows still carry the customer's id; the name for it is in deleted_customers.

// errCustomerGone refuses to move money for a customer who was deleted.
var errCustomerGone = errors.New("This customer was deleted, so no money can be credited or given back.")

// custNameSQL is the customer's name on a money, sales or call record: c is customers, joined with LEFT JOIN
// on col. A deleted customer shows as "Acme (deleted)", so a search for the name finds both.
func custNameSQL(c, col string) string {
	return `COALESCE(` + c + `.name,(SELECT CONCAT(dc.name,' (deleted)') FROM deleted_customers dc WHERE dc.id=` + col + `),'')`
}

// isDeletedCustomer says whether id belonged to a customer who was deleted.
func isDeletedCustomer(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id int64) bool {
	var n int
	q.QueryRowContext(ctx, `SELECT COUNT(*) FROM deleted_customers WHERE id=?`, id).Scan(&n)
	return n > 0
}

func erasedName(id int64) string { return fmt.Sprintf("Customer #%d", id) }

type step struct {
	q    string
	args []any
}

func runSteps(ctx context.Context, tx *sql.Tx, id int64, steps []step) error {
	for _, s := range steps {
		if _, err := tx.ExecContext(ctx, s.q, s.args...); err != nil {
			return fmt.Errorf("delete customer %d: %w", id, err)
		}
	}
	return nil
}

// scrub changes the log lines that find selects by id. The logs have no index for such a search and an
// UPDATE would lock every line it reads, so the lines are looked up first.
func scrub(ctx context.Context, tx *sql.Tx, find step, change string, args ...any) error {
	rows, err := tx.QueryContext(ctx, find.q, find.args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []any
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for len(ids) > 0 {
		n := min(len(ids), 500)
		if _, err := tx.ExecContext(ctx, change+` WHERE id IN (`+placeholders(n)+`)`, append(append([]any{}, args...), ids[:n]...)...); err != nil {
			return err
		}
		ids = ids[n:]
	}
	return nil
}

// deleteCustomer deletes one customer inside tx: every way to delete a customer ends here. With erase, or when
// the customer asked for the deletion, the name is not kept either. Call customersGone after the commit.
func deleteCustomer(ctx context.Context, tx *sql.Tx, id int64, by string, erase bool) error {
	var email, chat string
	if err := tx.QueryRowContext(ctx, `SELECT email, telegram_chat_id FROM customers WHERE id=? FOR UPDATE`, id).Scan(&email, &chat); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return badInput("Customer not found.")
		}
		return err
	}
	if !erase {
		var asked int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM deletion_requests WHERE customer_id=? AND status IN ('pending','approved')`, id).Scan(&asked); err != nil {
			return err
		}
		erase = asked > 0
	}
	// log lines about tickets and messages that go with the account
	if err := scrub(ctx, tx, step{`SELECT DISTINCT e.id FROM system_events e JOIN tickets t ON t.customer_id=? AND e.message LIKE CONCAT('Ticket ', t.ref, ' %')
		WHERE e.scope='support'`, []any{id}}, `DELETE FROM system_events`); err != nil {
		return err
	}
	if err := scrub(ctx, tx, step{`SELECT DISTINCT n.id FROM notifications n JOIN tickets t ON t.customer_id=? AND n.created_at>=t.created_at - INTERVAL 1 DAY
		AND INSTR(n.subject, t.ref)>0`, []any{id}}, `DELETE FROM notifications`); err != nil {
		return err
	}
	if err := scrub(ctx, tx, step{`SELECT id FROM notifications WHERE recipient IN (?,?) AND recipient<>''`, []any{email, chat}}, `DELETE FROM notifications`); err != nil {
		return err
	}
	if err := voicemailNotices(ctx, tx, id); err != nil {
		return err
	}
	if err := anycall.Restock(ctx, tx, "customer_id", id); err != nil {
		return err
	}
	steps := []step{
		// the name, and what the invoices print
		{`REPLACE INTO deleted_customers (id, name, company, email, username, address, city, country, vat_number, account_manager_id, reseller_id, deleted_by, deleted_at)
			SELECT id, name, company, email, COALESCE(username,''), address, city, country, vat_number, account_manager_id, reseller_id, ?, UTC_TIMESTAMP()
			FROM customers WHERE id=?`, []any{trimTo(by, 64), id}},
		// numbers go back to stock
		{`INSERT INTO did_orders (did_id, number, customer_id, action, provider_id, note, created_by)
			SELECT id, number, customer_id, 'release', provider_id, 'Customer deleted.', ? FROM dids WHERE customer_id=?`, []any{trimTo(by, 64), id}},
		{`UPDATE dids SET customer_id=NULL, status=IF(status='blocked','blocked','available'), dest_type='none', sip_account_id=NULL, ivr_id=NULL, forward_to='',
			forward_ip='', failover_to='', next_bill_on=NULL, bill_day=0, reserved_at=NULL WHERE customer_id=?`, []any{id}},
		// nothing may be billed, sent or dialled for this customer any more
		{`UPDATE ai_subscriptions SET status='cancelled', cancelled_at=UTC_TIMESTAMP(), note='Customer deleted' WHERE customer_id=? AND status<>'cancelled'`, []any{id}},
		{`UPDATE campaigns SET status='stopped', status_note='Customer deleted' WHERE customer_id=? AND status IN ('draft','running','paused')`, []any{id}},
		{`UPDATE ai_agents SET status='disabled' WHERE customer_id=?`, []any{id}},
		{`UPDATE sms_messages SET status='failed', error='Customer deleted', done_at=UTC_TIMESTAMP() WHERE customer_id=? AND status='queued'`, []any{id}},
		// personal data in tables without a foreign key; the rest goes with the customers row
		{`DELETE co FROM contacts co JOIN contact_lists l ON l.id=co.list_id WHERE l.customer_id=?`, []any{id}},
		{`DELETE FROM contact_lists WHERE customer_id=?`, []any{id}},
		{`DELETE FROM voicemails WHERE customer_id=?`, []any{id}},
		{`DELETE FROM ivrs WHERE customer_id=?`, []any{id}},
		{`DELETE FROM ivr_audio WHERE customer_id=?`, []any{id}},
		{`DELETE FROM dnc_numbers WHERE customer_id=?`, []any{id}},
		{`DELETE FROM stir_tns WHERE customer_id=?`, []any{id}}, // without an owner a number would count as the switch's own
		{`DELETE FROM sec_sessions WHERE actor_type IN ('customer','app') AND user_id=?`, []any{id}},
		{`UPDATE deletion_requests SET status='approved', decided_at=NOW(), decided_by=?, decision_note='Customer deleted' WHERE customer_id=? AND status='pending'`,
			[]any{trimTo(by, 60), id}},
		{`DELETE FROM customers WHERE id=?`, []any{id}},
	}
	if err := runSteps(ctx, tx, id, steps); err != nil {
		return err
	}
	if erase {
		return eraseCustomer(ctx, tx, id)
	}
	return nil
}

// voicemailNotices deletes the mail-log lines of the customer's voicemail notices. They hold the numbers of
// callers, and go to the address of a voicemail step, which can be another one than the account's.
func voicemailNotices(ctx context.Context, tx *sql.Tx, id int64) error {
	to := map[string]bool{}
	each := func(q string, read func(v string)) error {
		rows, err := tx.QueryContext(ctx, q, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				return err
			}
			read(v)
		}
		return rows.Err()
	}
	if err := each(`SELECT DISTINCT email FROM voicemails WHERE customer_id=?`, func(v string) { to[v] = true }); err != nil {
		return err
	}
	if err := each(`SELECT flow FROM ivrs WHERE customer_id=?`, func(v string) {
		for _, s := range readFlow(id, v).Steps {
			to[s.Email] = true
		}
	}); err != nil {
		return err
	}
	delete(to, "")
	for email := range to {
		if err := scrub(ctx, tx, step{`SELECT id FROM notifications WHERE recipient=? AND subject LIKE ?`, []any{email, jobs.VoicemailSubject + "%"}},
			`DELETE FROM notifications`); err != nil {
			return err
		}
	}
	return nil
}

// eraseCustomer takes what is personal out of the records kept of a deleted customer: the name and billing
// details, the texts, names and numbers of campaigns, AI calls and SMS, and log lines that name the customer.
// Amounts, times, lengths and results stay, and so do the call records.
func eraseCustomer(ctx context.Context, tx *sql.Tx, id int64) error {
	var name, email, username string
	if err := tx.QueryRowContext(ctx, `SELECT name, email, username FROM deleted_customers WHERE id=? FOR UPDATE`, id).Scan(&name, &email, &username); err != nil {
		return err
	}
	who := fmt.Sprintf("customer #%d", id)
	if err := runSteps(ctx, tx, id, []step{
		{`UPDATE deleted_customers SET name=?, company='', email='', username='', address='', city='', country='', vat_number='' WHERE id=?`, []any{erasedName(id), id}},
		{`UPDATE sec_login_events SET username='' WHERE actor_type IN ('customer','app') AND user_id=?`, []any{id}},
		{`UPDATE deletion_requests SET reason='', ip='', source_detail='' WHERE customer_id=?`, []any{id}},
		{`UPDATE campaign_calls cc JOIN campaigns c ON c.id=cc.campaign_id SET cc.number=CONCAT('#', cc.id), cc.name='', cc.note='' WHERE c.customer_id=?`, []any{id}},
		{`UPDATE campaigns SET name=CONCAT('Campaign #', id), message_text='', audio=NULL, audio_name='', audio_seconds=0, press1_target='', caller_id='' WHERE customer_id=?`, []any{id}},
		{`UPDATE ai_agents SET name=CONCAT('Agent #', id), prompt='', first_message='', transfer_number='' WHERE customer_id=?`, []any{id}},
		{`UPDATE ai_calls SET caller='', called='', summary='', transcript=NULL WHERE customer_id=?`, []any{id}},
		{`UPDATE sms_messages SET sender='', recipient='', body='' WHERE customer_id=?`, []any{id}},
	}); err != nil {
		return err
	}
	if email != "" {
		if err := scrub(ctx, tx, step{`SELECT id FROM system_events WHERE scope='customers' AND message LIKE 'New customer signed up%' AND INSTR(message, ?)>0`, []any{", " + email + ")"}},
			`UPDATE system_events SET message=?`, "New customer signed up on the portal: "+who); err != nil {
			return err
		}
	}
	// the Telegram alert used to name the new customers in its first line, which the log keeps
	if err := scrub(ctx, tx, step{`SELECT id FROM notifications WHERE channel='telegram' AND subject LIKE 'New customers (%:%' AND (INSTR(subject, ?)>0 OR (?<>'' AND INSTR(subject, ?)>0))`,
		[]any{name, email, email}}, `UPDATE notifications SET subject=SUBSTRING_INDEX(subject, ':', 1)`); err != nil {
		return err
	}
	return scrub(ctx, tx, step{`SELECT id FROM audit_log WHERE action LIKE 'portal%' AND (detail=? OR detail LIKE ? OR (target<>'' AND target IN (?,?,?)))`,
		[]any{fmt.Sprintf("customer %d", id), fmt.Sprintf("customer %d, username %%", id), name, email, username}},
		`UPDATE audit_log SET detail=IF(detail LIKE 'customer %, username %', ?, detail), target=IF(target IN (?,?,?), ?, target)`,
		fmt.Sprintf("customer %d", id), name, email, username, who)
}

// customersGone does what a transaction cannot: KYC files and the SIP accounts in Asterisk.
func (a *API) customersGone(ctx context.Context, ids ...int64) error {
	for _, id := range ids {
		if err := os.RemoveAll(a.kycDir(id)); err != nil {
			return err
		}
	}
	return pjsip.Prune(ctx, a.DB)
}

// removeCustomer is the delete of the customers resource, one row or many.
func (a *API) removeCustomer(ctx context.Context, r *http.Request, id int64) error {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := deleteCustomer(ctx, tx, id, currentUser(r).Username, false); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return a.customersGone(ctx, id)
}

// GET /api/deleted-customers: who the kept records belong to.
func (a *API) deletedCustomers(w http.ResponseWriter, r *http.Request) {
	sw, sa := custScope(r, "x.id")
	rows, err := a.DB.QueryContext(r.Context(), `SELECT x.id, x.name, x.company, x.deleted_by, x.deleted_at, x.name=CONCAT('Customer #', x.id)
		FROM deleted_customers x WHERE 1=1`+sw+` ORDER BY x.deleted_at DESC, x.id DESC LIMIT 1000`, sa...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var name, company, by string
		var at time.Time
		var erased bool
		if err := rows.Scan(&id, &name, &company, &by, &at, &erased); err != nil {
			serverError(w, err)
			return
		}
		out = append(out, map[string]any{"id": id, "name": name, "company": company, "deleted_by": by, "deleted_at": at, "erased": erased})
	}
	ok(w, map[string]any{"rows": out, "total": len(out)})
}

// POST /api/deleted-customers/{id}/erase: the person asked for their data to be erased after the account was deleted.
func (a *API) deletedCustomerErase(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	ctx := r.Context()
	if !isDeletedCustomer(ctx, a.DB, id) || !a.ownsCustomer(r, id) {
		fail(w, http.StatusNotFound, "Deleted customer not found.")
		return
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	if err = eraseCustomer(ctx, tx, id); err == nil {
		err = tx.Commit()
	}
	if err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, currentUser(r), "customer_erase", fmt.Sprintf("customers #%d", id), "")
	ok(w, map[string]any{"ok": true, "name": erasedName(id)})
}
