package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/clock"
	"anycall-switch/internal/messaging"
	"anycall-switch/internal/money"
)

// SMS sender names, sender rules by country, bulk sends, opt-outs, SMS numbers, provider statistics,
// the routing check and the eSIM overview (admin), plus the customer's side of the same.

var reSenderName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 .&_-]{1,10}$`)

func (a *API) messagingMoreRoutes(mux *http.ServeMux) {
	a.mount(mux, &resource{Path: "sms-sender-rules", Table: "sms_sender_rules", Screen: "messaging", Search: []string{"prefix", "country", "sender"}, Order: "prefix",
		Fields: []field{
			{Name: "prefix", Kind: kStr, Required: true, Max: 16},
			{Name: "country", Kind: kStr, Max: 80},
			{Name: "rule", Kind: kEnum, Enum: []string{"any", "number", "fixed"}, Required: true, Filter: true},
			{Name: "sender", Kind: kStr, Max: 20},
			{Name: "note", Kind: kStr, Max: 160},
		},
		Check: func(ctx context.Context, r *http.Request, id int64, v map[string]any) error {
			if p, ok := v["prefix"].(string); ok {
				p = strings.TrimPrefix(strings.TrimSpace(p), "+")
				if !reDigits.MatchString(p) {
					return badInput("The prefix is the country's dialling code in digits, like 44 or 1.")
				}
				v["prefix"] = p
			}
			if v["rule"] == "fixed" {
				if s, _ := v["sender"].(string); strings.TrimSpace(s) == "" {
					return badInput("A fixed rule needs the sender every text to this country will carry.")
				}
			}
			return nil
		}})
	a.mount(mux, &resource{Path: "sms-optouts", Table: "sms_optouts", Screen: "messaging", HasCreated: true, Search: []string{"number", "note"}, Order: "id DESC", Import: true,
		Fields: []field{
			{Name: "number", Kind: kStr, Required: true, Max: 20},
			{Name: "source", Kind: kEnum, Enum: []string{"stop", "staff", "customer"}, Filter: true},
			{Name: "note", Kind: kStr, Max: 160},
		},
		Check: func(ctx context.Context, r *http.Request, id int64, v map[string]any) error {
			if n, ok := v["number"].(string); ok {
				num := messaging.Normalize(n)
				if len(num) < 6 || len(num) > 16 {
					return badInput("%q is not a phone number. Use the international form, like 447700900123.", n)
				}
				v["number"] = num
			}
			return nil
		}})
	g := a.guard
	mux.HandleFunc("GET /api/sms/senders", g("messaging", a.smsSenders))
	mux.HandleFunc("POST /api/sms/senders/{id}/review", g("messaging", a.smsSenderReview))
	mux.HandleFunc("GET /api/sms/jobs", g("messaging", a.smsJobs))
	mux.HandleFunc("POST /api/sms/jobs/{id}/cancel", g("messaging", a.smsJobCancel))
	mux.HandleFunc("GET /api/sms/numbers", g("messaging", a.smsNumbers))
	mux.HandleFunc("POST /api/sms/numbers/{id}", g("messaging", a.smsNumberSet))
	mux.HandleFunc("GET /api/sms/providers/{id}/stats", g("messaging", a.smsProviderStats))
	mux.HandleFunc("GET /api/sms/route-check", g("messaging", a.smsRouteCheck))
	mux.HandleFunc("GET /api/esim/overview", g("messaging", a.esimOverview))

	p := a.portalGuard
	mux.HandleFunc("GET /api/portal/sms/summary", p(a.portalSMSSummary))
	mux.HandleFunc("POST /api/portal/sms/read", p(a.portalSMSRead))
	mux.HandleFunc("GET /api/portal/sms/senders", p(a.portalSMSSenders))
	mux.HandleFunc("POST /api/portal/sms/senders", p(a.portalSMSSenderAdd))
	mux.HandleFunc("DELETE /api/portal/sms/senders/{id}", p(a.portalSMSSenderDel))
	mux.HandleFunc("POST /api/portal/sms/bulk", p(a.portalSMSBulk))
	mux.HandleFunc("GET /api/portal/sms/jobs", p(a.portalSMSJobs))
}

// pageArgs reads limit/offset with the list defaults.
func pageArgs(r *http.Request) (int, int) {
	qv := r.URL.Query()
	return clampInt(qv.Get("limit"), 50, 1, 500), clampInt(qv.Get("offset"), 0, 0, 1<<30)
}

func countRows(ctx context.Context, db *sql.DB, q string, args ...any) int64 {
	var n int64
	db.QueryRowContext(ctx, q, args...).Scan(&n)
	return n
}

// ---------------------------------------------------------------- sender names

func (a *API) smsSenders(w http.ResponseWriter, r *http.Request) {
	ctx, qv := r.Context(), r.URL.Query()
	where, args := " WHERE 1=1", []any{}
	if q := strings.TrimSpace(qv.Get("q")); q != "" {
		where += " AND (s.sender LIKE ? OR c.name LIKE ? OR s.use_case LIKE ?)"
		args = append(args, "%"+q+"%", "%"+q+"%", "%"+q+"%")
	}
	sw, sa := custScope(r, "s.customer_id")
	where, args = where+sw, append(args, sa...)
	base, baseArgs := where, append([]any{}, args...)
	mf := newMF(qv).in("status", "s.status", mfEnum("pending", "approved", "rejected")).in("customer_id", "s.customer_id", mfID)
	if mf.refuse(w) {
		return
	}
	where, args = where+mf.sql, append(args, mf.args...)
	limit, offset := pageArgs(r)
	from := ` FROM sms_senders s JOIN customers c ON c.id=s.customer_id`
	rows, err := queryRows(ctx, a.DB, `SELECT s.id, s.customer_id, c.name AS customer, s.sender, s.use_case, s.status, s.note, s.reviewed_by, s.reviewed_at, s.created_at`+
		from+where+` ORDER BY s.status='pending' DESC, s.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	counts := map[string]int64{"all": countRows(ctx, a.DB, `SELECT COUNT(*)`+from+base, baseArgs...)}
	for _, st := range []string{"pending", "approved", "rejected"} {
		counts[st] = countRows(ctx, a.DB, `SELECT COUNT(*)`+from+base+` AND s.status=?`, append(baseArgs, st)...)
	}
	ok(w, map[string]any{"rows": rows, "total": countRows(ctx, a.DB, `SELECT COUNT(*)`+from+where, args...), "counts": counts})
}

func (a *API) smsSenderReview(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var in struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	switch {
	case in.Status != "approved" && in.Status != "rejected":
		fail(w, http.StatusBadRequest, "Choose approve or reject.")
		return
	case in.Status == "rejected" && in.Note == "":
		fail(w, http.StatusBadRequest, "Write the reason: the customer sees it.")
		return
	case len(in.Note) > 255:
		fail(w, http.StatusBadRequest, "The note is 255 characters at most.")
		return
	}
	var cid int64
	var name string
	if a.DB.QueryRowContext(r.Context(), `SELECT customer_id, sender FROM sms_senders WHERE id=?`, id).Scan(&cid, &name) != nil {
		fail(w, http.StatusNotFound, "Sender name not found.")
		return
	}
	if !a.ownsCustomer(r, cid) {
		fail(w, http.StatusForbidden, errNotOwn.Error())
		return
	}
	u := currentUser(r)
	if _, err := a.DB.ExecContext(r.Context(), `UPDATE sms_senders SET status=?, note=?, reviewed_by=?, reviewed_at=UTC_TIMESTAMP() WHERE id=?`,
		in.Status, in.Note, u.Username, id); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, u, "sms sender "+in.Status, "sender "+name, in.Note)
	ok(w, map[string]any{"ok": true})
}

func (a *API) portalSMSSenders(w http.ResponseWriter, r *http.Request) {
	rows, err := queryRows(r.Context(), a.DB, `SELECT id, sender, use_case, status, note, reviewed_at, created_at FROM sms_senders WHERE customer_id=? ORDER BY id DESC`, portalCustomer(r))
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows, "total": len(rows)})
}

func (a *API) portalSMSSenderAdd(w http.ResponseWriter, r *http.Request) {
	if !a.moduleOn(w, r, "sms_enabled", "SMS") {
		return
	}
	var in struct {
		Sender  string `json:"sender"`
		UseCase string `json:"use_case"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Sender, in.UseCase = strings.TrimSpace(in.Sender), strings.TrimSpace(in.UseCase)
	switch {
	case !reSenderName.MatchString(in.Sender) || reDigits.MatchString(in.Sender):
		fail(w, http.StatusBadRequest, "A sender name is 2 to 11 letters or digits and must have at least one letter, like ACME or Shop24.")
		return
	case len(in.UseCase) < 10:
		fail(w, http.StatusBadRequest, "Say what you will send with this name (at least 10 characters), like \"order updates for our shop\".")
		return
	case len(in.UseCase) > 255:
		fail(w, http.StatusBadRequest, "The use case is 255 characters at most.")
		return
	}
	cid := portalCustomer(r)
	if countRows(r.Context(), a.DB, `SELECT COUNT(*) FROM sms_senders WHERE customer_id=? AND status='pending'`, cid) >= 5 {
		fail(w, http.StatusBadRequest, "You have 5 names waiting for review. Wait for those first.")
		return
	}
	res, err := a.DB.ExecContext(r.Context(), `INSERT INTO sms_senders (customer_id, sender, use_case) VALUES (?, ?, ?)`, cid, in.Sender, in.UseCase)
	if err != nil {
		if strings.Contains(err.Error(), "1062") {
			fail(w, http.StatusConflict, "You already asked for this name.")
			return
		}
		serverError(w, err)
		return
	}
	id, _ := res.LastInsertId()
	ok(w, map[string]any{"id": id, "message": "Sent for review. You can use the name once it is approved."})
}

func (a *API) portalSMSSenderDel(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	res, err := a.DB.ExecContext(r.Context(), `DELETE FROM sms_senders WHERE id=? AND customer_id=?`, id, portalCustomer(r))
	if err != nil {
		serverError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, http.StatusNotFound, "Sender name not found.")
		return
	}
	ok(w, map[string]any{"ok": true})
}

// ---------------------------------------------------------------- bulk sends

const jobCounts = `(SELECT COUNT(*) FROM sms_messages m WHERE m.job_id=j.id) AS queued_total,
	(SELECT COUNT(*) FROM sms_messages m WHERE m.job_id=j.id AND m.status IN ('sent','delivered')) AS sent,
	(SELECT COUNT(*) FROM sms_messages m WHERE m.job_id=j.id AND m.status='delivered') AS delivered,
	(SELECT COUNT(*) FROM sms_messages m WHERE m.job_id=j.id AND m.status='failed') AS failed,
	(SELECT COUNT(*) FROM sms_messages m WHERE m.job_id=j.id AND m.status IN ('queued','sending')) AS waiting,
	(SELECT COALESCE(SUM(IF(m.refunded=0, m.price, 0)),0) FROM sms_messages m WHERE m.job_id=j.id) AS spent`

func (a *API) smsJobs(w http.ResponseWriter, r *http.Request) {
	ctx, qv := r.Context(), r.URL.Query()
	where, args := " WHERE 1=1", []any{}
	if q := strings.TrimSpace(qv.Get("q")); q != "" {
		where += " AND (j.name LIKE ? OR j.sender LIKE ? OR c.name LIKE ?)"
		args = append(args, "%"+q+"%", "%"+q+"%", "%"+q+"%")
	}
	sw, sa := custScope(r, "j.customer_id")
	where, args = where+sw, append(args, sa...)
	base, baseArgs := where, append([]any{}, args...)
	mf := newMF(qv).in("status", "j.status", mfEnum("running", "done", "cancelled")).in("customer_id", "j.customer_id", mfID)
	if mf.refuse(w) {
		return
	}
	where, args = where+mf.sql, append(args, mf.args...)
	limit, offset := pageArgs(r)
	from := ` FROM sms_jobs j JOIN customers c ON c.id=j.customer_id`
	rows, err := queryRows(ctx, a.DB, `SELECT j.id, j.customer_id, c.name AS customer, j.name, j.sender, j.body, j.total, j.refused, j.status, j.created_at, `+jobCounts+
		from+where+` ORDER BY j.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	a.settleJobs(ctx, rows)
	counts := map[string]int64{"all": countRows(ctx, a.DB, `SELECT COUNT(*)`+from+base, baseArgs...)}
	for _, st := range []string{"running", "done", "cancelled"} {
		counts[st] = countRows(ctx, a.DB, `SELECT COUNT(*)`+from+base+` AND j.status=?`, append(baseArgs, st)...)
	}
	ok(w, map[string]any{"rows": rows, "total": countRows(ctx, a.DB, `SELECT COUNT(*)`+from+where, args...), "counts": counts})
}

// settleJobs marks running jobs with nothing left waiting as done.
func (a *API) settleJobs(ctx context.Context, rows []map[string]any) {
	for _, j := range rows {
		for _, k := range []string{"total", "refused", "queued_total", "sent", "delivered", "failed", "waiting"} {
			if v, ok := j[k]; ok {
				j[k] = intOf(v)
			}
		}
		if j["status"] == "running" && intOf(j["waiting"]) == 0 {
			a.DB.ExecContext(ctx, `UPDATE sms_jobs SET status='done' WHERE id=? AND status='running'`, j["id"])
			j["status"] = "done"
		}
	}
}

func (a *API) smsJobCancel(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var cid int64
	var st string
	if a.DB.QueryRowContext(r.Context(), `SELECT customer_id, status FROM sms_jobs WHERE id=?`, id).Scan(&cid, &st) != nil {
		fail(w, http.StatusNotFound, "Bulk send not found.")
		return
	}
	if !a.ownsCustomer(r, cid) {
		fail(w, http.StatusForbidden, errNotOwn.Error())
		return
	}
	if st != "running" {
		fail(w, http.StatusBadRequest, "This bulk send already finished.")
		return
	}
	u := currentUser(r)
	n, err := a.cancelJob(r.Context(), id, "staff "+u.Username)
	if err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, u, "sms bulk cancel", "bulk send "+strconv.FormatInt(id, 10), fmt.Sprintf("%d texts stopped", n))
	ok(w, map[string]any{"stopped": n, "message": fmt.Sprintf("Stopped. %d texts not yet sent were refunded.", n)})
}

// cancelJob stops the texts of a bulk send that have not left yet and refunds them.
func (a *API) cancelJob(ctx context.Context, id int64, by string) (int, error) {
	ids, err := queryRows(ctx, a.DB, `SELECT id FROM sms_messages WHERE job_id=? AND status='queued'`, id)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, m := range ids {
		res, err := a.DB.ExecContext(ctx, `UPDATE sms_messages SET status='failed', error='Bulk send cancelled', done_at=UTC_TIMESTAMP() WHERE id=? AND status='queued'`, m["id"])
		if err != nil {
			return n, err
		}
		if k, _ := res.RowsAffected(); k == 1 {
			n++
			messaging.RefundSMS(ctx, a.DB, intOf(m["id"]), by, "Bulk send cancelled")
		}
	}
	_, err = a.DB.ExecContext(ctx, `UPDATE sms_jobs SET status='cancelled' WHERE id=?`, id)
	return n, err
}

func (a *API) portalSMSBulk(w http.ResponseWriter, r *http.Request) {
	if !a.moduleOn(w, r, "sms_enabled", "SMS") {
		return
	}
	var in struct {
		Name string `json:"name"`
		From string `json:"from"`
		To   string `json:"to"`
		Text string `json:"text"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	cid := portalCustomer(r)
	nums := splitNumbers(in.To)
	in.Name, in.From, in.Text = strings.TrimSpace(in.Name), strings.TrimSpace(in.From), strings.TrimSpace(in.Text)
	switch {
	case len(nums) < 2:
		fail(w, http.StatusBadRequest, "A bulk send needs at least 2 numbers. For one number use Send.")
		return
	case len(nums) > 2000:
		fail(w, http.StatusBadRequest, "2000 numbers at most in one bulk send.")
		return
	case in.Text == "":
		fail(w, http.StatusBadRequest, "Write the message text.")
		return
	case len(in.Name) > 120:
		fail(w, http.StatusBadRequest, "The name is 120 characters at most.")
		return
	}
	if in.Name == "" {
		in.Name = "Bulk send " + time.Now().In(clock.Loc()).Format("2006-01-02 15:04")
	}
	ctx := r.Context()
	res, err := a.DB.ExecContext(ctx, `INSERT INTO sms_jobs (customer_id, name, sender, body, total) VALUES (?, ?, ?, ?, ?)`, cid, in.Name, in.From, in.Text, len(nums))
	if err != nil {
		serverError(w, err)
		return
	}
	jid, _ := res.LastInsertId()
	queued, refused := 0, 0
	var total money.Micro
	problems := []map[string]string{}
	for i, n := range nums {
		q, err := messaging.Queue(ctx, a.DB, messaging.Outgoing{CustomerID: cid, Sender: in.From, To: n, Text: in.Text, By: "portal bulk", JobID: jid})
		if err != nil {
			var ue messaging.UserError
			if !errors.As(err, &ue) {
				serverError(w, err)
				return
			}
			refused++
			if len(problems) < 50 {
				problems = append(problems, map[string]string{"number": n, "reason": string(ue)})
			}
			// a refusal that applies to every number (sender, money, daily limit) stops the send
			if messaging.NoMoney(err) || (queued == 0 && i == 0 && !strings.Contains(string(ue), n)) {
				refused += len(nums) - i - 1
				break
			}
			continue
		}
		queued++
		total += q.Price
	}
	status := "running"
	if queued == 0 {
		status = "done"
	}
	a.DB.ExecContext(ctx, `UPDATE sms_jobs SET refused=?, status=? WHERE id=?`, refused, status, jid)
	if queued == 0 && len(problems) > 0 {
		fail(w, http.StatusBadRequest, problems[0]["reason"])
		return
	}
	ok(w, map[string]any{"id": jid, "queued": queued, "refused": refused, "total": total.String(), "problems": problems})
}

func (a *API) portalSMSJobs(w http.ResponseWriter, r *http.Request) {
	limit, offset := pageArgs(r)
	cid := portalCustomer(r)
	rows, err := queryRows(r.Context(), a.DB, `SELECT j.id, j.name, j.sender, j.body, j.total, j.refused, j.status, j.created_at, `+jobCounts+`
		FROM sms_jobs j WHERE j.customer_id=? ORDER BY j.id DESC LIMIT ? OFFSET ?`, cid, limit, offset)
	if err != nil {
		serverError(w, err)
		return
	}
	a.settleJobs(r.Context(), rows)
	ok(w, map[string]any{"rows": rows, "total": countRows(r.Context(), a.DB, `SELECT COUNT(*) FROM sms_jobs WHERE customer_id=?`, cid)})
}

// ---------------------------------------------------------------- SMS numbers

func (a *API) smsNumbers(w http.ResponseWriter, r *http.Request) {
	ctx, qv := r.Context(), r.URL.Query()
	where, args := " WHERE d.customer_id IS NOT NULL", []any{}
	if q := strings.TrimSpace(qv.Get("q")); q != "" {
		where += " AND (d.number LIKE ? OR c.name LIKE ?)"
		args = append(args, "%"+q+"%", "%"+q+"%")
	}
	sw, sa := custScope(r, "d.customer_id")
	where, args = where+sw, append(args, sa...)
	base, baseArgs := where, append([]any{}, args...)
	mf := newMF(qv).in("texting", "d.sms_enabled", mfBool).in("customer_id", "d.customer_id", mfID)
	if mf.refuse(w) {
		return
	}
	where, args = where+mf.sql, append(args, mf.args...)
	limit, offset := pageArgs(r)
	from := ` FROM dids d JOIN customers c ON c.id=d.customer_id`
	rows, err := queryRows(ctx, a.DB, `SELECT d.id, d.number, d.country, d.number_type, d.status, d.customer_id, c.name AS customer, d.sms_enabled,
		(SELECT COUNT(*) FROM sms_messages m WHERE m.direction='out' AND m.sender=d.number) AS sent,
		(SELECT COUNT(*) FROM sms_messages m WHERE m.direction='in' AND m.recipient=d.number) AS received`+
		from+where+` ORDER BY d.number LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, n := range rows {
		n["sms_enabled"] = num(n["sms_enabled"])
	}
	counts := map[string]int64{
		"all": countRows(ctx, a.DB, `SELECT COUNT(*)`+from+base, baseArgs...),
		"on":  countRows(ctx, a.DB, `SELECT COUNT(*)`+from+base+` AND d.sms_enabled=1`, baseArgs...),
		"off": countRows(ctx, a.DB, `SELECT COUNT(*)`+from+base+` AND d.sms_enabled=0`, baseArgs...),
	}
	ok(w, map[string]any{"rows": rows, "total": countRows(ctx, a.DB, `SELECT COUNT(*)`+from+where, args...), "counts": counts})
}

func (a *API) smsNumberSet(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var in struct {
		SMSEnabled bool `json:"sms_enabled"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	var cid sql.NullInt64
	var number string
	if a.DB.QueryRowContext(r.Context(), `SELECT customer_id, number FROM dids WHERE id=?`, id).Scan(&cid, &number) != nil {
		fail(w, http.StatusNotFound, "Number not found.")
		return
	}
	if cid.Valid && !a.ownsCustomer(r, cid.Int64) {
		fail(w, http.StatusForbidden, errNotOwn.Error())
		return
	}
	if _, err := a.DB.ExecContext(r.Context(), `UPDATE dids SET sms_enabled=? WHERE id=?`, in.SMSEnabled, id); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, currentUser(r), "sms number", number, strconv.FormatBool(in.SMSEnabled))
	ok(w, map[string]any{"ok": true})
}

// ---------------------------------------------------------------- provider statistics

func (a *API) smsProviderStats(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	ctx := r.Context()
	days := clampInt(r.URL.Query().Get("days"), 14, 1, 90)
	since := clock.DayStart(time.Now(), -days+1)
	local := "DATE(" + clock.SQLLocal("created_at", since, time.Now()) + ")"
	var name, status string
	if a.DB.QueryRowContext(ctx, `SELECT name, status FROM sms_providers WHERE id=?`, id).Scan(&name, &status) != nil {
		fail(w, http.StatusNotFound, "Provider not found.")
		return
	}
	byDay, err := queryRows(ctx, a.DB, `SELECT `+local+` AS day, COUNT(*) AS texts, COALESCE(SUM(parts),0) AS parts,
		COALESCE(SUM(status='delivered'),0) AS delivered, COALESCE(SUM(status='failed'),0) AS failed,
		COALESCE(SUM(IF(refunded=0, price, 0)),0) AS revenue, COALESCE(SUM(cost),0) AS cost
		FROM sms_messages WHERE provider_id=? AND direction='out' AND created_at >= ? GROUP BY `+local+` ORDER BY day`, id, since)
	if err != nil {
		serverError(w, err)
		return
	}
	// by country: group by the first digits, then name each group by the price list
	groups, err := queryRows(ctx, a.DB, `SELECT MIN(recipient) AS sample, COUNT(*) AS texts, COALESCE(SUM(status='delivered'),0) AS delivered,
		COALESCE(SUM(status='failed'),0) AS failed, COALESCE(SUM(IF(refunded=0, price, 0)),0) AS revenue, COALESCE(SUM(cost),0) AS cost
		FROM sms_messages WHERE provider_id=? AND direction='out' AND created_at >= ? GROUP BY LEFT(recipient, 4) LIMIT 500`, id, since)
	if err != nil {
		serverError(w, err)
		return
	}
	type agg struct {
		texts, delivered, failed int64
		revenue, cost            money.Micro
	}
	byC := map[string]*agg{}
	for _, g := range groups {
		_, country, okP := messaging.Price(ctx, a.DB, fmt.Sprint(g["sample"]))
		if !okP || country == "" {
			country = "Other"
		}
		x := byC[country]
		if x == nil {
			x = &agg{}
			byC[country] = x
		}
		x.texts += intOf(g["texts"])
		x.delivered += intOf(g["delivered"])
		x.failed += intOf(g["failed"])
		rv, _ := money.Parse(fmt.Sprint(g["revenue"]))
		ct, _ := money.Parse(fmt.Sprint(g["cost"]))
		x.revenue += rv
		x.cost += ct
	}
	countries := []map[string]any{}
	for c, x := range byC {
		countries = append(countries, map[string]any{"country": c, "texts": x.texts, "delivered": x.delivered, "failed": x.failed,
			"revenue": x.revenue.String(), "cost": x.cost.String(), "profit": (x.revenue - x.cost).String()})
	}
	sort.Slice(countries, func(i, j int) bool { return countries[i]["texts"].(int64) > countries[j]["texts"].(int64) })
	var texts, delivered, failed int64
	var revenue, cost money.Micro
	for _, d := range byDay {
		texts += intOf(d["texts"])
		delivered += intOf(d["delivered"])
		failed += intOf(d["failed"])
		rv, _ := money.Parse(fmt.Sprint(d["revenue"]))
		ct, _ := money.Parse(fmt.Sprint(d["cost"]))
		revenue += rv
		cost += ct
	}
	routes, _ := queryRows(ctx, a.DB, `SELECT id, prefix FROM sms_routes WHERE provider_id=? ORDER BY prefix`, id)
	ok(w, map[string]any{"id": id, "name": name, "status": status, "days": days,
		"totals": map[string]any{"texts": texts, "delivered": delivered, "failed": failed, "revenue": revenue.String(), "cost": cost.String(), "profit": (revenue - cost).String()},
		"by_day": byDay, "by_country": countries, "routes": routes})
}

// smsRouteCheck shows what would happen to a text sent to one number: price, provider, sender rule, opt-out.
func (a *API) smsRouteCheck(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	raw := r.URL.Query().Get("number")
	num := messaging.Normalize(raw)
	if len(num) < 6 || len(num) > 16 {
		fail(w, http.StatusBadRequest, "Enter a phone number in the international form, like 447700900123.")
		return
	}
	out := map[string]any{"number": num}
	if p, country, okP := messaging.Price(ctx, a.DB, num); okP {
		out["price"], out["country"] = p.String(), country
	} else {
		out["price"], out["country"] = nil, ""
	}
	if prov, found, err := messaging.RouteFor(ctx, a.DB, num); err == nil && found {
		var prefix string
		a.DB.QueryRowContext(ctx, `SELECT r.prefix FROM sms_routes r WHERE r.provider_id=? AND ? LIKE CONCAT(r.prefix,'%') ORDER BY LENGTH(r.prefix) DESC LIMIT 1`, prov.ID, num).Scan(&prefix)
		out["provider_id"], out["provider"], out["route_prefix"], out["cost"] = prov.ID, prov.Name, prefix, prov.Cost.String()
	} else {
		out["provider"] = nil
	}
	rule := messaging.RuleFor(ctx, a.DB, num)
	out["sender_rule"], out["sender_rule_sender"], out["sender_rule_prefix"] = rule.Rule, rule.Sender, rule.Prefix
	out["opted_out"] = messaging.OptedOut(ctx, a.DB, num)
	ok(w, out)
}

// ---------------------------------------------------------------- eSIM overview

func (a *API) esimOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sw, sa := custScope(r, "o.customer_id")
	q := func(cond string, args ...any) (int64, money.Micro, money.Micro) {
		var n int64
		var rv, ct string
		a.DB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(IF(o.status IN ('ready','pending'), o.price, 0)),0), COALESCE(SUM(IF(o.status IN ('ready','pending'), o.cost, 0)),0)
			FROM esim_orders o WHERE `+cond+sw, append(args, sa...)...).Scan(&n, &rv, &ct)
		r1, _ := money.Parse(rv)
		c1, _ := money.Parse(ct)
		return n, r1, c1
	}
	today, revToday, costToday := q("o.created_at >= " + clock.SQLDayStart(0))
	n30, rev30, cost30 := q("o.created_at >= " + clock.SQLDayStart(29))
	ready, _, _ := q("o.status='ready'")
	pending, _, _ := q("o.status='pending'")
	failed30, _, _ := q("o.status IN ('failed','refunded') AND o.created_at >= " + clock.SQLDayStart(29))
	stock := countRows(ctx, a.DB, `SELECT COUNT(*) FROM esim_stock WHERE status='available'`)
	packages := countRows(ctx, a.DB, `SELECT COUNT(*) FROM esim_packages WHERE status='active'`)
	local := "DATE(" + clock.SQLLocal("o.created_at", clock.DayStart(time.Now(), -13), time.Now()) + ")"
	byDay, err := queryRows(ctx, a.DB, `SELECT `+local+` AS day, COUNT(*) AS orders,
		COALESCE(SUM(IF(o.status IN ('ready','pending'), o.price, 0)),0) AS revenue,
		COALESCE(SUM(IF(o.status IN ('ready','pending'), o.price - o.cost, 0)),0) AS profit
		FROM esim_orders o WHERE o.created_at >= `+clock.SQLDayStart(13)+sw+` GROUP BY `+local+` ORDER BY day`, sa...)
	if err != nil {
		serverError(w, err)
		return
	}
	top, _ := queryRows(ctx, a.DB, `SELECT p.id, p.name AS package, p.region, COUNT(*) AS orders, COALESCE(SUM(o.price),0) AS revenue
		FROM esim_orders o JOIN esim_packages p ON p.id=o.package_id WHERE o.status IN ('ready','pending') AND o.created_at >= `+clock.SQLDayStart(29)+sw+`
		GROUP BY p.id, p.name, p.region ORDER BY orders DESC LIMIT 5`, sa...)
	ok(w, map[string]any{
		"orders_today": today, "revenue_today": revToday.String(), "profit_today": (revToday - costToday).String(),
		"orders_30d": n30, "revenue_30d": rev30.String(), "profit_30d": (rev30 - cost30).String(),
		"ready": ready, "pending": pending, "failed_30d": failed30, "stock_available": stock, "packages_active": packages,
		"by_day": byDay, "top_packages": top})
}

// ---------------------------------------------------------------- customer SMS summary

func (a *API) portalSMSSummary(w http.ResponseWriter, r *http.Request) {
	ctx, cid := r.Context(), portalCustomer(r)
	var spent string
	a.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(IF(refunded=0, price, 0)),0) FROM sms_messages WHERE customer_id=? AND direction='out' AND created_at >= `+clock.SQLDayStart(29), cid).Scan(&spent)
	sp, _ := money.Parse(spent)
	lim := messaging.LoadLimits(ctx, a.DB)
	senders, _ := queryRows(ctx, a.DB, `SELECT sender FROM sms_senders WHERE customer_id=? AND status='approved' ORDER BY sender`, cid)
	names := []string{}
	for _, s := range senders {
		names = append(names, fmt.Sprint(s["sender"]))
	}
	ok(w, map[string]any{
		"unread":        countRows(ctx, a.DB, `SELECT COUNT(*) FROM sms_messages WHERE customer_id=? AND direction='in' AND read_at IS NULL`, cid),
		"sent_today":    messaging.SentToday(ctx, a.DB, cid),
		"spent_30d":     sp.String(),
		"delivered_30d": countRows(ctx, a.DB, `SELECT COUNT(*) FROM sms_messages WHERE customer_id=? AND direction='out' AND status='delivered' AND created_at >= `+clock.SQLDayStart(29), cid),
		"sent_30d":      countRows(ctx, a.DB, `SELECT COUNT(*) FROM sms_messages WHERE customer_id=? AND direction='out' AND created_at >= `+clock.SQLDayStart(29), cid),
		"daily_limit":   lim.DailyLimit, "max_parts": lim.MaxParts, "sender_names": names,
	})
}

func (a *API) portalSMSRead(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []int64 `json:"ids"`
		All bool    `json:"all"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	cid := portalCustomer(r)
	var err error
	switch {
	case in.All:
		_, err = a.DB.ExecContext(r.Context(), `UPDATE sms_messages SET read_at=UTC_TIMESTAMP() WHERE customer_id=? AND direction='in' AND read_at IS NULL`, cid)
	case len(in.IDs) > 0 && len(in.IDs) <= 500:
		args := []any{cid}
		for _, id := range in.IDs {
			args = append(args, id)
		}
		_, err = a.DB.ExecContext(r.Context(), `UPDATE sms_messages SET read_at=UTC_TIMESTAMP() WHERE customer_id=? AND direction='in' AND read_at IS NULL AND id IN (`+
			strings.TrimSuffix(strings.Repeat("?,", len(in.IDs)), ",")+`)`, args...)
	default:
		fail(w, http.StatusBadRequest, "Choose the messages to mark as read.")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"ok": true})
}
