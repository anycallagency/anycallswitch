package api

// Mail: several SMTP servers tried in order, with automatic failover. The first enabled server is also
// written to the smtp_* settings, so every part of the switch that sends mail by itself uses it.

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/jobs"
	"anycall-switch/internal/notify"
	"anycall-switch/internal/store"
)

func (a *API) smtpRoutes(mux *http.ServeMux) {
	g := a.guard
	mux.HandleFunc("GET /api/system/mail/servers", g("system", a.smtpList))
	mux.HandleFunc("POST /api/system/mail/servers", g("system", a.smtpCreate))
	mux.HandleFunc("POST /api/system/mail/servers/order", g("system", a.smtpOrder))
	mux.HandleFunc("PATCH /api/system/mail/servers/{id}", g("system", a.smtpUpdate))
	mux.HandleFunc("DELETE /api/system/mail/servers/{id}", g("system", a.smtpDelete))
	mux.HandleFunc("POST /api/system/mail/servers/{id}/test", g("system", a.smtpTest))
	mux.HandleFunc("PUT /api/system/mail/failover", g("system", a.smtpFailover))
}

type smtpIn struct {
	Label      *string `json:"label"`
	Host       *string `json:"host"`
	Port       *int    `json:"port"`
	Security   *string `json:"security"`
	Username   *string `json:"username"`
	Password   *string `json:"password"`
	Enabled    *bool   `json:"enabled"`
	Marketing  *bool   `json:"marketing"`
	DailyLimit *int    `json:"daily_limit"`
}

// check cleans the fields that were sent; the message is for the person.
func (in *smtpIn) check() string {
	if in.Label != nil {
		*in.Label = strings.TrimSpace(*in.Label)
		if *in.Label == "" || len(*in.Label) > 60 {
			return "Give the server a label (up to 60 characters), like Primary or Backup."
		}
	}
	if in.Host != nil {
		*in.Host = strings.TrimSpace(*in.Host)
		if *in.Host == "" || !sysReHost.MatchString(*in.Host) {
			return "The mail server must be a host name or IP address, like smtp.example.com."
		}
	}
	if in.Port != nil && (*in.Port < 1 || *in.Port > 65535) {
		return "The port must be a number from 1 to 65535."
	}
	if in.Security != nil && *in.Security != "none" && *in.Security != "starttls" && *in.Security != "tls" {
		return "Encryption must be none, starttls or tls."
	}
	if in.Username != nil {
		*in.Username = trimTo(strings.TrimSpace(*in.Username), 160)
	}
	if in.Password != nil {
		*in.Password = trimTo(*in.Password, 255)
	}
	if in.DailyLimit != nil && (*in.DailyLimit < 0 || *in.DailyLimit > 1000000) {
		return "The daily limit must be 0 (no limit) or a number of emails per day."
	}
	return ""
}

func (a *API) smtpView(ctx context.Context) (map[string]any, error) {
	list, err := jobs.SMTPServers(ctx, a.DB, true)
	if err != nil {
		return nil, err
	}
	health := map[int64][3]string{}
	if rows, err := a.DB.QueryContext(ctx, `SELECT id, last_status, last_error, COALESCE(DATE_FORMAT(last_at, '%Y-%m-%dT%H:%i:%sZ'),'') FROM smtp_servers`); err == nil {
		for rows.Next() {
			var id int64
			var st, e, at string
			rows.Scan(&id, &st, &e, &at)
			health[id] = [3]string{st, e, at}
		}
		rows.Close()
	}
	out := []map[string]any{}
	firstOn := int64(0)
	for _, s := range list {
		if s.Enabled && firstOn == 0 {
			firstOn = s.ID
		}
	}
	for i, s := range list {
		hl := health[s.ID]
		out = append(out, map[string]any{"id": s.ID, "position": i + 1, "label": s.Label, "host": s.Host, "port": s.Port, "security": s.Security,
			"username": s.User, "has_password": s.Password != "", "enabled": s.Enabled, "marketing": s.Marketing, "daily_limit": s.DailyLimit,
			"primary": s.ID == firstOn, "last_status": hl[0], "last_error": hl[1], "last_at": hl[2],
			"sent_today": jobs.MarketingSentToday(ctx, a.DB, s.Label)})
	}
	set, err := store.Settings(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	name, addr := "", set["smtp_from"]
	if m, err := mail.ParseAddress(set["smtp_from"]); err == nil {
		name, addr = m.Name, m.Address
	}
	return map[string]any{"servers": out, "failover": set["mail_failover"] != "0", "configured": firstOn != 0 && addr != "",
		"from_name": name, "from_address": addr, "mail_reply_to": set["mail_reply_to"]}, nil
}

func (a *API) smtpList(w http.ResponseWriter, r *http.Request) {
	v, err := a.smtpView(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, v)
}

// sysSyncPrimary writes the first enabled server into the smtp_* settings (empty when there is none).
func (a *API) sysSyncPrimary(ctx context.Context) {
	list, _ := jobs.SMTPServers(ctx, a.DB, false)
	vals := map[string]string{"smtp_host": "", "smtp_port": "587", "smtp_security": "starttls", "smtp_user": "", "smtp_password": ""}
	if len(list) > 0 {
		s := list[0]
		vals = map[string]string{"smtp_host": s.Host, "smtp_port": strconv.Itoa(s.Port), "smtp_security": s.Security, "smtp_user": s.User, "smtp_password": s.Password}
	}
	for k, v := range vals {
		a.DB.ExecContext(ctx, `INSERT INTO settings (k, v) VALUES (?, ?) ON DUPLICATE KEY UPDATE v=VALUES(v)`, k, v)
	}
}

// sysSyncFromSettings copies smtp_* settings saved through the settings group into the first server.
func (a *API) sysSyncFromSettings(ctx context.Context) {
	set, err := store.Settings(ctx, a.DB)
	if err != nil {
		return
	}
	port, _ := strconv.Atoi(set["smtp_port"])
	if port <= 0 {
		port = 587
	}
	sec := sysOrDefault(set["smtp_security"], "starttls")
	var id int64
	err = a.DB.QueryRowContext(ctx, `SELECT id FROM smtp_servers WHERE enabled=1 ORDER BY position, id LIMIT 1`).Scan(&id)
	switch {
	case err == sql.ErrNoRows && strings.TrimSpace(set["smtp_host"]) != "":
		a.DB.ExecContext(ctx, `INSERT INTO smtp_servers (label, host, port, security, username, password, position)
			VALUES ('Primary',?,?,?,?,?, COALESCE((SELECT MIN(position) FROM smtp_servers x),1)-1)`, set["smtp_host"], port, sec, set["smtp_user"], set["smtp_password"])
	case err == nil && strings.TrimSpace(set["smtp_host"]) != "":
		a.DB.ExecContext(ctx, `UPDATE smtp_servers SET host=?, port=?, security=?, username=?, password=? WHERE id=?`, set["smtp_host"], port, sec, set["smtp_user"], set["smtp_password"], id)
	}
}

func (a *API) smtpCreate(w http.ResponseWriter, r *http.Request) {
	var in smtpIn
	if !readJSON(w, r, &in) {
		return
	}
	if in.Host == nil {
		fail(w, http.StatusBadRequest, "The mail server must be a host name or IP address, like smtp.example.com.")
		return
	}
	if in.Label == nil {
		l := "Server"
		in.Label = &l
	}
	if msg := in.check(); msg != "" {
		fail(w, http.StatusBadRequest, msg)
		return
	}
	port, sec, user, pw, en, mk, lim := 587, "starttls", "", "", true, true, 0
	if in.Port != nil {
		port = *in.Port
	}
	if in.Security != nil {
		sec = *in.Security
	}
	if in.Username != nil {
		user = *in.Username
	}
	if in.Password != nil {
		pw = *in.Password
	}
	if in.Enabled != nil {
		en = *in.Enabled
	}
	if in.Marketing != nil {
		mk = *in.Marketing
	}
	if in.DailyLimit != nil {
		lim = *in.DailyLimit
	}
	ctx := r.Context()
	var n int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM smtp_servers`).Scan(&n)
	if n >= 10 {
		fail(w, http.StatusBadRequest, "Up to 10 SMTP servers. Remove one first.")
		return
	}
	res, err := a.DB.ExecContext(ctx, `INSERT INTO smtp_servers (label, host, port, security, username, password, enabled, marketing, daily_limit, position)
		VALUES (?,?,?,?,?,?,?,?,?, COALESCE((SELECT MAX(position) FROM smtp_servers x),0)+1)`, *in.Label, *in.Host, port, sec, user, pw, en, mk, lim)
	if err != nil {
		serverError(w, err)
		return
	}
	id, _ := res.LastInsertId()
	a.sysSyncPrimary(ctx)
	a.audit(r, currentUser(r), "smtp_server_add", fmt.Sprint(id), *in.Label+" "+*in.Host)
	v, _ := a.smtpView(ctx)
	sysCreated(w, v)
}

func (a *API) smtpUpdate(w http.ResponseWriter, r *http.Request) {
	id, okid := pathID(w, r)
	if !okid {
		return
	}
	var in smtpIn
	if !readJSON(w, r, &in) {
		return
	}
	if msg := in.check(); msg != "" {
		fail(w, http.StatusBadRequest, msg)
		return
	}
	sets, args := []string{}, []any{}
	add := func(col string, v any) { sets = append(sets, col+"=?"); args = append(args, v) }
	if in.Label != nil {
		add("label", *in.Label)
	}
	if in.Host != nil {
		add("host", *in.Host)
	}
	if in.Port != nil {
		add("port", *in.Port)
	}
	if in.Security != nil {
		add("security", *in.Security)
	}
	if in.Username != nil {
		add("username", *in.Username)
	}
	if in.Password != nil && *in.Password != "" { // empty keeps the saved password; "-" clears it
		if *in.Password == "-" {
			add("password", "")
		} else {
			add("password", *in.Password)
		}
	}
	if in.Enabled != nil {
		add("enabled", *in.Enabled)
	}
	if in.Marketing != nil {
		add("marketing", *in.Marketing)
	}
	if in.DailyLimit != nil {
		add("daily_limit", *in.DailyLimit)
	}
	ctx := r.Context()
	var label string
	if err := a.DB.QueryRowContext(ctx, `SELECT label FROM smtp_servers WHERE id=?`, id).Scan(&label); err != nil {
		fail(w, http.StatusNotFound, "No such SMTP server.")
		return
	}
	if len(sets) > 0 {
		if _, err := a.DB.ExecContext(ctx, `UPDATE smtp_servers SET `+strings.Join(sets, ", ")+` WHERE id=?`, append(args, id)...); err != nil {
			serverError(w, err)
			return
		}
		a.sysSyncPrimary(ctx)
		a.audit(r, currentUser(r), "smtp_server_change", fmt.Sprint(id), label)
	}
	v, _ := a.smtpView(ctx)
	ok(w, v)
}

func (a *API) smtpDelete(w http.ResponseWriter, r *http.Request) {
	id, okid := pathID(w, r)
	if !okid {
		return
	}
	ctx := r.Context()
	var label string
	if err := a.DB.QueryRowContext(ctx, `SELECT label FROM smtp_servers WHERE id=?`, id).Scan(&label); err != nil {
		fail(w, http.StatusNotFound, "No such SMTP server.")
		return
	}
	a.DB.ExecContext(ctx, `DELETE FROM smtp_servers WHERE id=?`, id)
	a.sysSyncPrimary(ctx)
	a.audit(r, currentUser(r), "smtp_server_remove", fmt.Sprint(id), label)
	a.sysEvent(ctx, "info", "mail", "SMTP server "+label+" removed by "+currentUser(r).Username)
	v, _ := a.smtpView(ctx)
	ok(w, v)
}

// smtpOrder sets the order the servers are tried in: ids, first one first.
func (a *API) smtpOrder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	for i, id := range in.IDs {
		a.DB.ExecContext(ctx, `UPDATE smtp_servers SET position=? WHERE id=?`, i+1, id)
	}
	a.sysSyncPrimary(ctx)
	a.audit(r, currentUser(r), "smtp_server_order", "", fmt.Sprint(in.IDs))
	v, _ := a.smtpView(ctx)
	ok(w, v)
}

func (a *API) smtpFailover(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On bool `json:"on"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	v := map[bool]string{true: "1", false: "0"}[in.On]
	a.DB.ExecContext(r.Context(), `INSERT INTO settings (k, v) VALUES ('mail_failover', ?) ON DUPLICATE KEY UPDATE v=VALUES(v)`, v)
	a.audit(r, currentUser(r), "setting", "mail_failover", v)
	out, _ := a.smtpView(r.Context())
	ok(w, out)
}

// smtpTest connects to one server and signs in; nothing is sent.
func (a *API) smtpTest(w http.ResponseWriter, r *http.Request) {
	id, okid := pathID(w, r)
	if !okid {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	list, _ := jobs.SMTPServers(ctx, a.DB, true)
	for _, s := range list {
		if s.ID != id {
			continue
		}
		if err := jobs.SMTPCheck(ctx, a.DB, s); err != nil {
			a.sysEvent(ctx, "warning", "mail", "SMTP server "+s.Label+" failed its connection test: "+err.Error())
			fail(w, http.StatusBadGateway, s.Label+" did not accept the connection: "+err.Error())
			return
		}
		a.audit(r, currentUser(r), "smtp_server_test", fmt.Sprint(id), s.Label)
		ok(w, map[string]string{"message": s.Label + " accepted the connection and the sign-in."})
		return
	}
	fail(w, http.StatusNotFound, "No such SMTP server.")
}

// sysMail sends one email through the servers (with failover) and logs it.
func (a *API) sysMail(ctx context.Context, to, subject, body string, only int64) (string, error) {
	return jobs.SendMail(ctx, a.DB, to, subject, body, jobs.MailOpts{Only: only})
}

// sendTemplate mails a stored template in the background through the SMTP servers; failures land in the mail log.
// Switched-off templates send nothing.
func (a *API) sendTemplate(key, to string, vars map[string]string) {
	if a.DB == nil || strings.TrimSpace(to) == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		var subject, body string
		var enabled bool
		if err := a.DB.QueryRowContext(ctx, `SELECT subject, body, enabled FROM email_templates WHERE k=?`, key).Scan(&subject, &body, &enabled); err != nil || !enabled {
			return
		}
		set, _ := store.Settings(ctx, a.DB)
		if vars["company"] == "" {
			vars["company"] = set["company_name"]
		}
		if vars["portal_url"] == "" {
			vars["portal_url"] = set["portal_url"]
		}
		a.sysMail(ctx, to, notify.Render(subject, vars), notify.Render(body, vars), 0)
	}()
}
