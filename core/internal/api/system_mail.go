package api

// Mail (SMTP test and log), email templates (edit, preview, test, reset,
// revisions), lead promo email (leads, queue, log, unsubscribe) and Telegram.

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"anycall-switch/internal/clock"
	"anycall-switch/internal/jobs"
	"anycall-switch/internal/notify"
	"anycall-switch/internal/store"
)

var sysReTemplateKey = regexp.MustCompile(`^lead_[a-z0-9_]{2,30}$`)

var sysReTplField = regexp.MustCompile(`\{([a-z_][a-z0-9_]*)\}`)

// sysUnknownFields: the {fields} in a subject or body that this template cannot fill (they would go out literally).
func sysUnknownFields(text string, fields []string) []string {
	var bad []string
	for _, m := range sysReTplField.FindAllStringSubmatch(text, -1) {
		if !sysContainsFold(fields, m[1]) && !sysContainsFold(bad, "{"+m[1]+"}") {
			bad = append(bad, "{"+m[1]+"}")
		}
	}
	return bad
}

// sysTemplateFields: fields each template may use, for the editor's chips and the preview.
var sysTemplateFields = map[string][]string{
	"ticket_reply":     {"name", "ref", "subject", "message", "company", "portal_url"},
	"ticket_status":    {"name", "ref", "subject", "status", "company", "portal_url"},
	"ticket_new_staff": {"event", "ref", "name", "subject", "fault", "priority", "message", "company"},
}

var sysLeadTemplateFields = []string{"name", "lead_company", "company", "portal_url", "unsubscribe"}

var sysTemplateDescs = map[string]string{"topup": "Sent after a payment adds credit.", "low_balance": "Sent when a balance falls below the customer's alert.",
	"welcome": "Sent with the portal sign-in when an account is made.", "alarm": "Sent to staff when an alarm fires.",
	"ticket_reply": "Sent to the customer when support answers a ticket.", "ticket_status": "Sent when a ticket is solved or closed.",
	"ticket_new_staff": "Sent to the support address for a new ticket or a customer reply.", "lead_intro": "The first promo email to a sales lead."}

var sysTemplateNames = map[string]string{"topup": "Payment receipt", "low_balance": "Low balance", "welcome": "Portal welcome", "alarm": "Alarm",
	"ticket_reply": "Ticket reply", "ticket_status": "Ticket solved or closed", "ticket_new_staff": "New ticket or reply (to support)", "lead_intro": "Lead introduction"}

// the old settings list (/api/email-templates) shows the ticket templates too: give it their field lists
func init() {
	for k, f := range sysTemplateFields {
		if templateFields[k] == nil {
			templateFields[k] = f
		}
	}
}

// sysTplTable: the table a template is kept in. Lead templates all start with lead_.
func sysTplTable(k string) string {
	if strings.HasPrefix(k, "lead_") {
		return "lead_templates"
	}
	return "email_templates"
}

func sysFieldsOf(k, kind string) []string {
	if kind == "lead" {
		return sysLeadTemplateFields
	}
	if f := sysTemplateFields[k]; f != nil {
		return f
	}
	return templateFields[k]
}

// sampleVars fills every field with an example so previews read naturally.
func sysSampleVars(set map[string]string) map[string]string {
	return map[string]string{"name": "Alex Doe", "balance": "12.50", "amount": "25.00", "company": set["company_name"], "portal_url": set["portal_url"],
		"alarm": "Answer rate below 40%", "value": "32%", "time": clock.Text(time.Now()), "ref": "T-000123",
		"subject": "No audio on calls to UK mobiles", "message": "We changed the route for these numbers. Please try again.", "status": "resolved",
		"fault": "No audio", "priority": "normal", "lead_company": "Example Telecom", "event": "New ticket", "unsubscribe": strings.TrimRight(set["portal_url"], "/") + "/api/unsubscribe?e=…"}
}

func (a *API) mailRoutes(mux *http.ServeMux) {
	g := a.guard
	mux.HandleFunc("POST /api/system/mail/test", g("system", a.mailTest))
	mux.HandleFunc("GET /api/system/mail/log", g("system", a.mailLog))
	mux.HandleFunc("POST /api/system/telegram/test", g("system", a.telegramTest))
	mux.HandleFunc("POST /api/system/telegram/check", g("system", a.telegramCheck))

	mux.HandleFunc("GET /api/system/email-templates", g("system", a.tplList))
	mux.HandleFunc("POST /api/system/email-templates", g("system", a.tplCreate))
	mux.HandleFunc("PUT /api/system/email-templates/{k}", g("system", a.tplSave))
	mux.HandleFunc("DELETE /api/system/email-templates/{k}", g("system", a.tplDelete))
	mux.HandleFunc("POST /api/system/email-templates/{k}/preview", g("system", a.tplPreview))
	mux.HandleFunc("POST /api/system/email-templates/{k}/test", g("system", a.tplTest))
	mux.HandleFunc("POST /api/system/email-templates/{k}/reset", g("system", a.tplReset))
	mux.HandleFunc("GET /api/system/email-templates/{k}/revisions", g("system", a.tplRevisions))
	mux.HandleFunc("POST /api/system/email-templates/{k}/revisions/{id}/restore", g("system", a.tplRestore))

	a.mount(mux, &resource{Path: "leads", Table: "leads", Screen: "system", HasCreated: true, Search: []string{"email", "name", "company"}, Batch: true,
		Fields: []field{
			{Name: "email", Kind: kStr, Required: true, Max: 160},
			{Name: "name", Kind: kStr, Max: 120},
			{Name: "company", Kind: kStr, Max: 160},
			{Name: "source", Kind: kStr, Max: 60, Filter: true},
			{Name: "status", Kind: kEnum, Enum: []string{"new", "sent", "failed", "unsubscribed"}, Filter: true},
			{Name: "sends", Kind: kInt, ReadOnly: true},
			{Name: "last_sent_at", Kind: kStr, ReadOnly: true},
		},
		Check: func(ctx context.Context, r *http.Request, id int64, v map[string]any) error {
			if e, has := v["email"].(string); has {
				m, err := mail.ParseAddress(e)
				if err != nil || m.Name != "" {
					return badInput("Enter a valid email address.")
				}
				v["email"] = strings.ToLower(m.Address)
			}
			return nil
		}})
	mux.HandleFunc("POST /api/leads/import", g("system", a.leadImport))
	mux.HandleFunc("GET /api/lead-promo/overview", g("system", a.leadOverview))
	mux.HandleFunc("POST /api/lead-promo/send", g("system", a.leadSend))
	mux.HandleFunc("GET /api/lead-promo/sends", g("system", a.leadSends))
	mux.HandleFunc("DELETE /api/lead-promo/sends", g("system", a.leadClearLog))
	mux.HandleFunc("GET /api/lead-suppress", g("system", a.suppressList))
	mux.HandleFunc("POST /api/lead-suppress", g("system", a.suppressAdd))
	mux.HandleFunc("DELETE /api/lead-suppress/{email}", g("system", a.suppressRemove))
	mux.HandleFunc("GET /api/unsubscribe", a.unsubscribe)
}

// ---------------------------------------------------------------- mail

// mailTest sends a test email: plain text, or a template filled with example values, through the servers
// in their normal order (with failover) or through one server only.
func (a *API) mailTest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		To       string `json:"to"`
		Template string `json:"template"`
		ServerID int64  `json:"server_id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	m, err := mail.ParseAddress(strings.TrimSpace(in.To))
	if err != nil {
		fail(w, http.StatusBadRequest, "Enter a valid email address.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	set, _ := store.Settings(ctx, a.DB)
	subject, body := "Test from "+sysOrDefault(set["company_name"], "Any Call Switch"), "This is a test message. Email from your switch works."
	if in.Template != "" {
		var ts, tb string
		if err := a.DB.QueryRowContext(ctx, `SELECT subject, body FROM all_email_templates WHERE k=?`, in.Template).Scan(&ts, &tb); err != nil {
			fail(w, http.StatusBadRequest, "Pick a template from the list.")
			return
		}
		subject, body = a.tplRender(r, ts, tb)
		subject = "[Test] " + subject
	}
	used, err := a.sysMail(ctx, m.Address, subject, body, in.ServerID)
	if err != nil {
		a.sysEvent(ctx, "warning", "mail", "Test email to "+m.Address+" failed: "+err.Error())
		fail(w, http.StatusBadGateway, "The test email was not sent: "+err.Error())
		return
	}
	a.audit(r, currentUser(r), "test_email", m.Address, used)
	ok(w, map[string]string{"message": "Sent through " + used + ". Check the inbox of " + m.Address + ".", "server": used})
}

func sysOrDefault(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func (a *API) mailLog(w http.ResponseWriter, r *http.Request) {
	qv := r.URL.Query()
	where, args := []string{"1=1"}, []any{}
	for _, f := range []struct {
		name, label string
		vals        []string
	}{
		{"channel", "Channel", []string{"email", "telegram"}}, {"status", "Status", []string{"sent", "failed"}}} {
		vals, okk := sysMultiEnum(w, qv, f.name, f.label, f.vals...)
		if !okk {
			return
		}
		if len(vals) > 0 {
			cl, ca := sysIn(f.name, vals)
			where, args = append(where, cl), append(args, ca...)
		}
	}
	ctx := r.Context()
	rows, err := a.DB.QueryContext(ctx, `SELECT id, channel, recipient, subject, status, error, created_at FROM notifications WHERE `+strings.Join(where, " AND ")+
		` ORDER BY id DESC LIMIT ?`, append(args, clampInt(qv.Get("limit"), 100, 1, 500))...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id int64
		var ch, to, subj, st, e string
		var at time.Time
		rows.Scan(&id, &ch, &to, &subj, &st, &e, &at)
		list = append(list, map[string]any{"id": id, "channel": ch, "recipient": to, "subject": subj, "status": st, "error": e, "created_at": at.Format(time.RFC3339)})
	}
	var sent, failed int64
	a.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(status='sent'),0), COALESCE(SUM(status='failed'),0) FROM notifications WHERE channel='email' AND created_at >= UTC_TIMESTAMP() - INTERVAL 1 DAY`).Scan(&sent, &failed)
	ok(w, map[string]any{"rows": list, "sent_24h": sent, "failed_24h": failed})
}

// ---------------------------------------------------------------- telegram

func (a *API) telegramTest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ChatID string `json:"chat_id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	set, _ := store.Settings(ctx, a.DB)
	chat := strings.TrimSpace(in.ChatID)
	if chat == "" {
		chat = set["telegram_admin_chat"]
	}
	if !sysReChat.MatchString(chat) {
		fail(w, http.StatusBadRequest, "Enter the admin chat ID first (digits, a group starts with -, or a channel @name).")
		return
	}
	if a.Notify == nil {
		fail(w, http.StatusServiceUnavailable, "Telegram is not available.")
		return
	}
	if err := a.Notify.Telegram(ctx, chat, "Test from "+sysOrDefault(set["company_name"], "Any Call Switch")+": Telegram alerts work."); err != nil {
		fail(w, http.StatusBadGateway, "The test message was not sent: "+err.Error())
		return
	}
	a.audit(r, currentUser(r), "test_telegram", chat, "")
	ok(w, map[string]string{"message": "Sent. Check the Telegram chat."})
}

// telegramCheck asks Telegram which bot the saved token belongs to.
func (a *API) telegramCheck(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	set, _ := store.Settings(ctx, a.DB)
	token := strings.TrimSpace(set["telegram_bot_token"])
	if token == "" {
		fail(w, http.StatusBadRequest, "Save the bot token first.")
		return
	}
	if a.Notify == nil {
		fail(w, http.StatusServiceUnavailable, "Telegram is not available.")
		return
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", a.Notify.TelegramAPI+"/bot"+token+"/getMe", nil)
	res, err := a.Notify.HTTP.Do(req)
	if err != nil {
		fail(w, http.StatusBadGateway, "Could not reach Telegram.") // the error text would contain the token
		return
	}
	defer res.Body.Close()
	var out struct {
		OK     bool `json:"ok"`
		Result struct {
			ID       int64  `json:"id"`
			Username string `json:"username"`
			Name     string `json:"first_name"`
		} `json:"result"`
		Description string `json:"description"`
	}
	json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&out)
	if res.StatusCode != 200 || !out.OK {
		fail(w, http.StatusBadGateway, "Telegram refused the token: "+trimTo(out.Description, 120))
		return
	}
	ok(w, map[string]any{"message": "Telegram answered: the token belongs to @" + out.Result.Username + ".", "username": out.Result.Username, "id": out.Result.ID, "name": out.Result.Name})
}

// ---------------------------------------------------------------- email templates

func (a *API) tplList(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT t.k, t.subject, t.body, t.enabled, t.kind, t.updated_at, d.k IS NOT NULL,
			(SELECT COUNT(*) FROM email_template_revisions v WHERE v.k=t.k), COALESCE(d.subject,''), COALESCE(d.body,'')
		FROM all_email_templates t LEFT JOIN email_template_defaults d ON d.k=t.k ORDER BY t.kind, t.k`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var k, subj, body, kind string
		var en, hasDef bool
		var upd sql.NullTime
		var revs int64
		var dsubj, dbody string
		if err := rows.Scan(&k, &subj, &body, &en, &kind, &upd, &hasDef, &revs, &dsubj, &dbody); err != nil {
			serverError(w, err)
			return
		}
		m := map[string]any{"key": k, "name": sysOrDefault(sysTemplateNames[k], k), "description": sysTemplateDescs[k], "subject": subj, "body": body, "enabled": en, "kind": kind,
			"fields": sysFieldsOf(k, kind), "has_default": hasDef, "revisions": revs, "updated_at": nil,
			"default_subject": dsubj, "default_body": dbody, "overridden": hasDef && (subj != dsubj || body != dbody)}
		if kind == "lead" && !hasDef {
			m["overridden"] = true // made here: there is no shipped text
		}
		if upd.Valid {
			m["updated_at"] = upd.Time.Format(time.RFC3339)
		}
		list = append(list, m)
	}
	ok(w, list)
}

type sysTplIn struct {
	ServerID int64  `json:"server_id"`
	Key      string `json:"key"`
	Subject  string `json:"subject"`
	Body     string `json:"body"`
	Enabled  *bool  `json:"enabled"`
	To       string `json:"to"`
}

func (in *sysTplIn) check() string {
	in.Subject, in.Body = strings.TrimSpace(in.Subject), strings.TrimSpace(in.Body)
	if in.Subject == "" || in.Body == "" || len(in.Subject) > 200 || len(in.Body) > 10000 {
		return "Write a subject (up to 200 characters) and a message (up to 10000)."
	}
	return ""
}

// tplLoad reads one template; found=false answers 404.
func (a *API) tplLoad(w http.ResponseWriter, r *http.Request) (string, string, string, bool, string, bool) {
	k := r.PathValue("k")
	var subj, body, kind string
	var en bool
	err := a.DB.QueryRowContext(r.Context(), `SELECT subject, body, enabled, kind FROM all_email_templates WHERE k=?`, k).Scan(&subj, &body, &en, &kind)
	if err == sql.ErrNoRows {
		fail(w, http.StatusNotFound, "No such template.")
		return "", "", "", false, "", false
	}
	if err != nil {
		serverError(w, err)
		return "", "", "", false, "", false
	}
	return k, subj, body, en, kind, true
}

func (a *API) tplRevision(ctx context.Context, k, subj, body string, en bool, by string) {
	a.DB.ExecContext(ctx, `INSERT INTO email_template_revisions (k, subject, body, enabled, saved_by) VALUES (?,?,?,?,?)`, k, subj, body, en, by)
	// keep the last 20
	a.DB.ExecContext(ctx, `DELETE FROM email_template_revisions WHERE k=? AND id NOT IN (SELECT id FROM (SELECT id FROM email_template_revisions WHERE k=? ORDER BY id DESC LIMIT 20) x)`, k, k)
}

func (a *API) tplSave(w http.ResponseWriter, r *http.Request) {
	k, subj, body, en, kind, found := a.tplLoad(w, r)
	if !found {
		return
	}
	var in sysTplIn
	if !readJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Subject) == "" {
		// an empty subject keeps the built-in one
		var ds string
		if a.DB.QueryRowContext(r.Context(), `SELECT subject FROM email_template_defaults WHERE k=?`, k).Scan(&ds) == nil {
			in.Subject = ds
		}
	}
	if msg := in.check(); msg != "" {
		fail(w, http.StatusBadRequest, msg)
		return
	}
	if bad := sysUnknownFields(in.Subject+"\n"+in.Body, sysFieldsOf(k, kind)); len(bad) > 0 {
		fail(w, http.StatusBadRequest, "This template cannot fill "+strings.Join(bad, ", ")+". Use only the fields listed above the message.")
		return
	}
	enabled := en
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	ctx := r.Context()
	u := currentUser(r)
	a.tplRevision(ctx, k, subj, body, en, u.Username)
	if _, err := a.DB.ExecContext(ctx, "UPDATE "+sysTplTable(k)+` SET subject=?, body=?, enabled=?, updated_at=UTC_TIMESTAMP() WHERE k=?`, in.Subject, in.Body, enabled, k); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, u, "email_template", k, "")
	a.tplList(w, r)
}

func (a *API) tplCreate(w http.ResponseWriter, r *http.Request) {
	var in sysTplIn
	if !readJSON(w, r, &in) {
		return
	}
	in.Key = strings.ToLower(strings.TrimSpace(in.Key))
	if !strings.HasPrefix(in.Key, "lead_") {
		in.Key = "lead_" + in.Key
	}
	if !sysReTemplateKey.MatchString(in.Key) {
		fail(w, http.StatusBadRequest, "A template name is 2 to 30 lower-case letters, digits or _, like spring_offer.")
		return
	}
	if msg := in.check(); msg != "" {
		fail(w, http.StatusBadRequest, msg)
		return
	}
	if bad := sysUnknownFields(in.Subject+"\n"+in.Body, sysLeadTemplateFields); len(bad) > 0 {
		fail(w, http.StatusBadRequest, "A promo template cannot fill "+strings.Join(bad, ", ")+". Use "+"{"+strings.Join(sysLeadTemplateFields, "}, {")+"}.")
		return
	}
	if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO lead_templates (k, subject, body, updated_at) VALUES (?,?,?,UTC_TIMESTAMP())`, in.Key, in.Subject, in.Body); err != nil {
		dbError(w, err)
		return
	}
	a.audit(r, currentUser(r), "email_template_add", in.Key, "")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	a.tplList(w, r)
}

func (a *API) tplDelete(w http.ResponseWriter, r *http.Request) {
	k, _, _, _, kind, found := a.tplLoad(w, r)
	if !found {
		return
	}
	if kind != "lead" || k == "lead_intro" {
		fail(w, http.StatusConflict, "Only promo templates you added can be removed. Switch a system template off instead.")
		return
	}
	a.DB.ExecContext(r.Context(), `DELETE FROM lead_templates WHERE k=?`, k)
	a.DB.ExecContext(r.Context(), `DELETE FROM email_template_revisions WHERE k=?`, k)
	a.audit(r, currentUser(r), "email_template_delete", k, "")
	ok(w, map[string]bool{"ok": true})
}

func (a *API) tplRender(r *http.Request, subj, body string) (string, string) {
	set, _ := store.Settings(r.Context(), a.DB)
	vars := sysSampleVars(set)
	return notify.Render(subj, vars), notify.Render(body, vars)
}

func (a *API) tplPreview(w http.ResponseWriter, r *http.Request) {
	_, subj, body, _, _, found := a.tplLoad(w, r)
	if !found {
		return
	}
	var in sysTplIn
	if r.ContentLength != 0 && !readJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Subject) != "" {
		subj = in.Subject
	}
	if strings.TrimSpace(in.Body) != "" {
		body = in.Body
	}
	s, b := a.tplRender(r, subj, body)
	ok(w, map[string]string{"subject": s, "body": b})
}

func (a *API) tplTest(w http.ResponseWriter, r *http.Request) {
	k, subj, body, _, _, found := a.tplLoad(w, r)
	if !found {
		return
	}
	var in sysTplIn
	if !readJSON(w, r, &in) {
		return
	}
	m, err := mail.ParseAddress(strings.TrimSpace(in.To))
	if err != nil {
		fail(w, http.StatusBadRequest, "Enter a valid email address.")
		return
	}
	if strings.TrimSpace(in.Subject) != "" {
		subj = in.Subject
	}
	if strings.TrimSpace(in.Body) != "" {
		body = in.Body
	}
	s, b := a.tplRender(r, subj, body)
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	if _, err := a.sysMail(ctx, m.Address, "[Test] "+s, b, in.ServerID); err != nil {
		fail(w, http.StatusBadGateway, "The test email was not sent: "+err.Error())
		return
	}
	a.audit(r, currentUser(r), "email_template_test", k, m.Address)
	ok(w, map[string]string{"message": "Test sent to " + m.Address + "."})
}

func (a *API) tplReset(w http.ResponseWriter, r *http.Request) {
	k, subj, body, en, _, found := a.tplLoad(w, r)
	if !found {
		return
	}
	var ds, db string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT subject, body FROM email_template_defaults WHERE k=?`, k).Scan(&ds, &db); err != nil {
		fail(w, http.StatusConflict, "This template has no shipped default.")
		return
	}
	u := currentUser(r)
	a.tplRevision(r.Context(), k, subj, body, en, u.Username)
	a.DB.ExecContext(r.Context(), "UPDATE "+sysTplTable(k)+` SET subject=?, body=?, updated_at=UTC_TIMESTAMP() WHERE k=?`, ds, db, k)
	a.audit(r, u, "email_template_reset", k, "")
	a.tplList(w, r)
}

func (a *API) tplRevisions(w http.ResponseWriter, r *http.Request) {
	k, _, _, _, _, found := a.tplLoad(w, r)
	if !found {
		return
	}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT id, subject, body, enabled, saved_by, created_at FROM email_template_revisions WHERE k=? ORDER BY id DESC LIMIT 20`, k)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id int64
		var subj, body, by string
		var en bool
		var at time.Time
		rows.Scan(&id, &subj, &body, &en, &by, &at)
		list = append(list, map[string]any{"id": id, "subject": subj, "body": body, "enabled": en, "saved_by": by, "created_at": at.Format(time.RFC3339)})
	}
	ok(w, list)
}

func (a *API) tplRestore(w http.ResponseWriter, r *http.Request) {
	k, subj, body, en, _, found := a.tplLoad(w, r)
	if !found {
		return
	}
	id, okid := pathID(w, r)
	if !okid {
		return
	}
	var rs, rb string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT subject, body FROM email_template_revisions WHERE id=? AND k=?`, id, k).Scan(&rs, &rb); err != nil {
		fail(w, http.StatusNotFound, "No such revision.")
		return
	}
	u := currentUser(r)
	a.tplRevision(r.Context(), k, subj, body, en, u.Username)
	a.DB.ExecContext(r.Context(), "UPDATE "+sysTplTable(k)+` SET subject=?, body=?, updated_at=UTC_TIMESTAMP() WHERE k=?`, rs, rb, k)
	a.audit(r, u, "email_template_restore", k, fmt.Sprint(id))
	a.tplList(w, r)
}

// ---------------------------------------------------------------- lead promo email

func (a *API) leadImport(w http.ResponseWriter, r *http.Request) {
	cr := csv.NewReader(io.LimitReader(r.Body, 8<<20))
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	recs, err := cr.ReadAll()
	if err != nil {
		fail(w, http.StatusBadRequest, "The file is not a valid CSV.")
		return
	}
	if len(recs) == 0 {
		fail(w, http.StatusBadRequest, "The file is empty.")
		return
	}
	col := map[string]int{"email": 0, "name": 1, "company": 2, "source": 3}
	start := 0
	if h := recs[0]; len(h) > 0 && strings.EqualFold(strings.TrimSpace(h[0]), "email") || sysContainsFold(recs[0], "email") {
		col = map[string]int{}
		for i, c := range recs[0] {
			col[strings.ToLower(strings.TrimSpace(c))] = i
		}
		start = 1
	}
	get := func(rec []string, k string) string {
		if i, has := col[k]; has && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}
	if len(recs)-start > 20000 {
		fail(w, http.StatusBadRequest, "Import at most 20000 leads at a time.")
		return
	}
	added, updated := 0, 0
	problems := []string{}
	ctx := r.Context()
	for i, rec := range recs[start:] {
		e := get(rec, "email")
		m, err := mail.ParseAddress(e)
		if err != nil || m.Name != "" || len(m.Address) > 160 {
			if len(problems) < 200 {
				problems = append(problems, fmt.Sprintf("Row %d: %q is not an email address.", i+start+1, e))
			}
			continue
		}
		res, err := a.DB.ExecContext(ctx, `INSERT INTO leads (email, name, company, source) VALUES (?,?,?,?)
			ON DUPLICATE KEY UPDATE name=IF(VALUES(name)='',name,VALUES(name)), company=IF(VALUES(company)='',company,VALUES(company)), source=IF(VALUES(source)='',source,VALUES(source))`,
			strings.ToLower(m.Address), trimTo(get(rec, "name"), 120), trimTo(get(rec, "company"), 160), trimTo(sysOrDefault(get(rec, "source"), "import"), 60))
		if err != nil {
			serverError(w, err)
			return
		}
		if n, _ := res.RowsAffected(); n == 1 {
			added++
		} else if n == 2 {
			updated++
		}
	}
	a.audit(r, currentUser(r), "leads_import", "", fmt.Sprintf("%d added, %d updated", added, updated))
	ok(w, map[string]any{"added": added, "updated": updated, "problems": problems})
}

func sysContainsFold(list []string, v string) bool {
	for _, x := range list {
		if strings.EqualFold(strings.TrimSpace(x), v) {
			return true
		}
	}
	return false
}

func (a *API) leadOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	by := map[string]int64{"new": 0, "sent": 0, "failed": 0, "unsubscribed": 0}
	rows, err := a.DB.QueryContext(ctx, `SELECT status, COUNT(*) FROM leads GROUP BY status`)
	if err != nil {
		serverError(w, err)
		return
	}
	for rows.Next() {
		var s string
		var n int64
		rows.Scan(&s, &n)
		by[s] = n
	}
	rows.Close()
	var queued, sentToday, failedToday, suppressed int64
	a.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(status='queued'),0), COALESCE(SUM(status='sent' AND sent_at >= `+clock.SQLDayStart(0)+`),0), COALESCE(SUM(status='failed' AND sent_at >= `+clock.SQLDayStart(0)+`),0) FROM lead_sends`).
		Scan(&queued, &sentToday, &failedToday)
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM lead_suppress`).Scan(&suppressed)
	set, _ := store.Settings(ctx, a.DB)
	// the last send run, for the progress bar
	prog := map[string]any{"batch": "", "total": 0, "queued": 0, "sent": 0, "failed": 0, "skipped": 0, "template": "", "started_at": nil}
	var batch, tpl string
	var started sql.NullTime
	if a.DB.QueryRowContext(ctx, `SELECT batch, template, created_at FROM lead_sends WHERE batch<>'' ORDER BY id DESC LIMIT 1`).Scan(&batch, &tpl, &started) == nil {
		var t, q, sn, f, sk int64
		a.DB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(status='queued'),0), COALESCE(SUM(status='sent'),0), COALESCE(SUM(status='failed'),0), COALESCE(SUM(status='skipped'),0)
			FROM lead_sends WHERE batch=?`, batch).Scan(&t, &q, &sn, &f, &sk)
		prog = map[string]any{"batch": batch, "total": t, "queued": q, "sent": sn, "failed": f, "skipped": sk, "template": tpl, "started_at": started.Time.Format(time.RFC3339)}
	}
	channels := []map[string]any{}
	if list, err := jobs.SMTPServers(ctx, a.DB, true); err == nil {
		for _, sv := range list {
			channels = append(channels, map[string]any{"id": sv.ID, "label": sv.Label, "host": sv.Host, "enabled": sv.Enabled, "marketing": sv.Marketing,
				"daily_limit": sv.DailyLimit, "sent_today": jobs.MarketingSentToday(ctx, a.DB, sv.Label)})
		}
	}
	ok(w, map[string]any{"leads": by, "queued": queued, "sent_today": sentToday, "failed_today": failedToday, "suppressed": suppressed,
		"portal_url": set["portal_url"], "mail_ready": set["smtp_host"] != "" && set["smtp_from"] != "", "per_tick": set["lead_send_per_tick"],
		"paused": set["lead_paused"] == "1", "delay_ms": clampInt(set["lead_send_delay_ms"], 0, 0, 60000), "signup_url": set["lead_signup_url"],
		"progress": prog, "channels": channels})
}

// sysLeadAddresses reads pasted or uploaded text: one address per line or separated by commas,
// "Name <a@b.c>" or a CSV line "email,name,company". Returns the clean list and how many were not addresses.
func sysLeadAddresses(text string) ([][3]string, int) {
	var out [][3]string
	seen := map[string]bool{}
	bad := 0
	for _, line := range strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' || r == ';' }) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := []string{line} // one CSV row: email,name,company
		if strings.Contains(line, "<") {
			parts = strings.Split(line, ",") // Name <a@b>, c@d, …
		} else if strings.Count(line, "@") > 1 {
			parts = strings.FieldsFunc(line, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
		}
		for _, p := range parts {
			cols := strings.Split(p, ",")
			if strings.Contains(p, "<") {
				cols = []string{p}
			}
			addr := strings.Trim(strings.TrimSpace(cols[0]), `"'`)
			if strings.EqualFold(addr, "email") {
				continue // a header row
			}
			m, err := mail.ParseAddress(addr)
			if err != nil || !strings.Contains(m.Address, ".") {
				bad++
				continue
			}
			e := strings.ToLower(m.Address)
			if seen[e] || len(e) > 160 {
				continue
			}
			seen[e] = true
			name, org := m.Name, ""
			if len(cols) > 1 {
				name = strings.TrimSpace(cols[1])
			}
			if len(cols) > 2 {
				org = strings.TrimSpace(cols[2])
			}
			out = append(out, [3]string{e, trimTo(name, 120), trimTo(org, 160)})
		}
	}
	return out, bad
}

// leadSend queues a template for chosen leads (ids) or for every lead with a status (default: new ones).
func (a *API) leadSend(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Template string  `json:"template"`
		IDs      []int64 `json:"ids"`
		Status   string  `json:"status"`
		Limit    int     `json:"limit"`
		Emails   string  `json:"emails"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	var kind string
	var enabled bool
	if err := a.DB.QueryRowContext(ctx, `SELECT kind, enabled FROM all_email_templates WHERE k=?`, in.Template).Scan(&kind, &enabled); err != nil || kind != "lead" {
		fail(w, http.StatusBadRequest, "Pick a promo template.")
		return
	}
	if !enabled {
		fail(w, http.StatusBadRequest, "That template is switched off. Switch it on in Email templates first.")
		return
	}
	set, _ := store.Settings(ctx, a.DB)
	if !strings.HasPrefix(set["portal_url"], "http") {
		fail(w, http.StatusBadRequest, "Set the portal address in Settings first: every promo email carries an unsubscribe link to it.")
		return
	}
	if set["smtp_host"] == "" || set["smtp_from"] == "" {
		fail(w, http.StatusBadRequest, "Set up the mail server on the Mail page first.")
		return
	}
	if set["lead_unsub_key"] == "" {
		a.DB.ExecContext(ctx, `INSERT IGNORE INTO settings (k, v) VALUES ('lead_unsub_key', ?)`, newToken())
	}
	if in.Limit <= 0 || in.Limit > 5000 {
		in.Limit = 500
	}
	if strings.TrimSpace(in.Emails) != "" {
		// pasted or uploaded addresses: add the new ones as leads, then send to exactly those
		list, _ := sysLeadAddresses(in.Emails)
		if len(list) == 0 {
			fail(w, http.StatusBadRequest, "No valid email addresses in the list.")
			return
		}
		if len(list) > 5000 {
			fail(w, http.StatusBadRequest, "Send to at most 5000 addresses at a time.")
			return
		}
		in.IDs = in.IDs[:0]
		for _, l := range list {
			a.DB.ExecContext(ctx, `INSERT INTO leads (email, name, company, source) VALUES (?,?,?,'paste')
				ON DUPLICATE KEY UPDATE name=IF(name='',VALUES(name),name), company=IF(company='',VALUES(company),company)`, l[0], l[1], l[2])
			var id int64
			if a.DB.QueryRowContext(ctx, `SELECT id FROM leads WHERE email=?`, l[0]).Scan(&id) == nil {
				in.IDs = append(in.IDs, id)
			}
		}
		in.Limit = len(in.IDs)
	}
	where, args := []string{"l.status<>'unsubscribed'", "NOT EXISTS (SELECT 1 FROM lead_suppress x WHERE x.email=l.email)",
		"NOT EXISTS (SELECT 1 FROM lead_sends q WHERE q.lead_id=l.id AND q.status='queued')"}, []any{}
	if len(in.IDs) > 0 {
		if len(in.IDs) > 5000 {
			fail(w, http.StatusBadRequest, "Pick at most 5000 leads.")
			return
		}
		ph := strings.Repeat(",?", len(in.IDs))[1:]
		where = append(where, "l.id IN ("+ph+")")
		for _, id := range in.IDs {
			args = append(args, id)
		}
	} else {
		st := in.Status
		if st == "" {
			st = "new"
		}
		if st != "new" && st != "sent" && st != "failed" {
			fail(w, http.StatusBadRequest, "Send to new, sent or failed leads.")
			return
		}
		where = append(where, "l.status=?")
		args = append(args, st)
	}
	u := currentUser(r)
	batch := newToken()[:12]
	res, err := a.DB.ExecContext(ctx, `INSERT INTO lead_sends (lead_id, email, template, queued_by, batch)
		SELECT l.id, l.email, ?, ?, ? FROM leads l WHERE `+strings.Join(where, " AND ")+` ORDER BY l.id LIMIT ?`,
		append(append([]any{in.Template, u.Username, batch}, args...), in.Limit)...)
	if err != nil {
		serverError(w, err)
		return
	}
	n, _ := res.RowsAffected()
	a.audit(r, u, "lead_promo_send", in.Template, fmt.Sprintf("%d queued", n))
	if n > 0 {
		a.sysEvent(ctx, "info", "lead promo", fmt.Sprintf("%s queued %d promo emails (%s)", u.Username, n, in.Template))
		if a.Jobs != nil {
			per := clampInt(set["lead_send_per_tick"], 30, 1, 500)
			go a.Jobs.SendLeadMail(context.Background(), per)
		}
	}
	if n > 0 && set["lead_paused"] == "1" {
		ok(w, map[string]any{"queued": n, "batch": batch, "message": fmt.Sprintf("%d emails queued. Sending is paused: press Resume to start.", n)})
		return
	}
	ok(w, map[string]any{"queued": n, "batch": batch, "message": fmt.Sprintf("%d emails queued. They go out in batches.", n)})
}

func (a *API) leadSends(w http.ResponseWriter, r *http.Request) {
	qv := r.URL.Query()
	where, args := []string{"1=1"}, []any{}
	sts, okk := sysMultiEnum(w, qv, "status", "Status", "queued", "sent", "failed", "skipped")
	if !okk {
		return
	}
	if len(sts) > 0 {
		cl, ca := sysIn("s.status", sts)
		where, args = append(where, cl), append(args, ca...)
	}
	if q := strings.TrimSpace(qv.Get("q")); q != "" {
		where = append(where, "(s.email LIKE ? OR l.name LIKE ?)")
		args = append(args, "%"+q+"%", "%"+q+"%")
	}
	// channel is the mail server label a send went through (free text up to 60); batch is the 16-character batch id
	for _, f := range []struct {
		name, label string
		max         int
	}{{"channel", "Channel", 60}, {"batch", "Batch", 16}} {
		max := f.max
		vals, okk := sysMulti(w, qv, f.name, f.label, func(v string) bool { return len(v) <= max })
		if !okk {
			return
		}
		if len(vals) > 0 {
			cl, ca := sysIn("s."+f.name, vals)
			where, args = append(where, cl), append(args, ca...)
		}
	}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT s.id, s.email, s.template, s.subject, s.status, s.error, s.queued_by, s.created_at, s.sent_at,
			COALESCE(l.name,''), s.channel FROM lead_sends s LEFT JOIN leads l ON l.id=s.lead_id WHERE `+
		strings.Join(where, " AND ")+` ORDER BY s.id DESC LIMIT ?`, append(args, clampInt(qv.Get("limit"), 200, 1, 5000))...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id int64
		var email, tpl, subj, st, e, by, name, channel string
		var at time.Time
		var sent sql.NullTime
		rows.Scan(&id, &email, &tpl, &subj, &st, &e, &by, &at, &sent, &name, &channel)
		m := map[string]any{"id": id, "email": email, "name": name, "channel": channel, "template": tpl, "subject": subj, "status": st, "error": e, "queued_by": by,
			"created_at": at.Format(time.RFC3339), "sent_at": nil}
		if sent.Valid {
			m["sent_at"] = sent.Time.Format(time.RFC3339)
		}
		list = append(list, m)
	}
	ok(w, map[string]any{"rows": list})
}

func (a *API) leadClearLog(w http.ResponseWriter, r *http.Request) {
	res, err := a.DB.ExecContext(r.Context(), `DELETE FROM lead_sends WHERE status<>'queued'`)
	if err != nil {
		serverError(w, err)
		return
	}
	n, _ := res.RowsAffected()
	a.audit(r, currentUser(r), "lead_log_clear", "", fmt.Sprint(n))
	ok(w, map[string]any{"deleted": n, "message": "Log cleared."})
}

func (a *API) suppressList(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT email, reason, created_at FROM lead_suppress ORDER BY created_at DESC LIMIT 5000`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var e, reason string
		var at time.Time
		rows.Scan(&e, &reason, &at)
		list = append(list, map[string]any{"email": e, "reason": reason, "created_at": at.Format(time.RFC3339)})
	}
	ok(w, list)
}

func (a *API) suppressAdd(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email string }
	if !readJSON(w, r, &in) {
		return
	}
	m, err := mail.ParseAddress(strings.TrimSpace(in.Email))
	if err != nil || m.Name != "" {
		fail(w, http.StatusBadRequest, "Enter a valid email address.")
		return
	}
	e := strings.ToLower(m.Address)
	a.DB.ExecContext(r.Context(), `INSERT IGNORE INTO lead_suppress (email, reason) VALUES (?, 'manual')`, e)
	a.DB.ExecContext(r.Context(), `UPDATE leads SET status='unsubscribed' WHERE email=?`, e)
	a.DB.ExecContext(r.Context(), `UPDATE lead_sends SET status='skipped', error='suppressed' WHERE email=? AND status='queued'`, e)
	a.audit(r, currentUser(r), "lead_suppress", e, "")
	ok(w, map[string]string{"message": e + " will get no more promo email."})
}

func (a *API) suppressRemove(w http.ResponseWriter, r *http.Request) {
	e := strings.ToLower(strings.TrimSpace(r.PathValue("email")))
	res, _ := a.DB.ExecContext(r.Context(), `DELETE FROM lead_suppress WHERE email=? AND reason='manual'`, e)
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, http.StatusConflict, "Only addresses you added by hand can be removed. People who unsubscribed stay off the list.")
		return
	}
	a.DB.ExecContext(r.Context(), `UPDATE leads SET status='new' WHERE email=? AND status='unsubscribed'`, e)
	a.audit(r, currentUser(r), "lead_unsuppress", e, "")
	ok(w, map[string]bool{"ok": true})
}

// unsubscribe is the public link in every promo email.
func (a *API) unsubscribe(w http.ResponseWriter, r *http.Request) {
	e := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("e")))
	t := r.URL.Query().Get("t")
	var key string
	a.DB.QueryRowContext(r.Context(), `SELECT v FROM settings WHERE k='lead_unsub_key'`).Scan(&key)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if key == "" || e == "" || len(t) != 32 || !sysHmacEqual(t, jobs.LeadUnsubToken(key, e)) {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, "This unsubscribe link is not valid.\n")
		return
	}
	a.DB.ExecContext(r.Context(), `INSERT INTO lead_suppress (email, reason) VALUES (?, 'unsubscribed') ON DUPLICATE KEY UPDATE reason='unsubscribed'`, e)
	a.DB.ExecContext(r.Context(), `UPDATE leads SET status='unsubscribed' WHERE email=?`, e)
	a.DB.ExecContext(r.Context(), `UPDATE lead_sends SET status='skipped', error='unsubscribed' WHERE email=? AND status='queued'`, e)
	io.WriteString(w, "You are unsubscribed. We will not send you promotional email again.\n")
}

func sysHmacEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	var v byte
	for i := 0; i < len(a); i++ {
		v |= a[i] ^ b[i]
	}
	return v == 0
}
