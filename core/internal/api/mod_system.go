package api

// System module: support tickets, announcements, promotions, branding, mail,
// email templates, lead promo email, Telegram, call recordings, system events
// and the access-control matrix. Routes are mounted by systemRoutes.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/mail"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/currency"
	"anycall-switch/internal/money"
	"anycall-switch/internal/store"
)

func (a *API) systemRoutes(mux *http.ServeMux) {
	// the call engine and the jobs find the recordings here (they do not read the config file)
	if a.DB != nil && a.DataDir != "" {
		a.DB.ExecContext(context.Background(), `INSERT INTO settings (k, v) VALUES ('recording_dir', ?) ON DUPLICATE KEY UPDATE v=VALUES(v)`,
			filepath.Join(a.DataDir, "recordings"))
	}
	g := a.guard
	for group, def := range sysGroups {
		mux.HandleFunc("GET /api/system/settings/"+group, g(def.screen, a.sysSettingsGet(group)))
		mux.HandleFunc("PUT /api/system/settings/"+group, g(def.screen, a.sysSettingsPut(group)))
	}
	mux.HandleFunc("POST /api/system/housekeeping", g("system", a.sysHousekeeping))
	mux.HandleFunc("GET /api/system/events", g("system", a.sysEvents))
	mux.HandleFunc("GET /api/system/access", g("staff", a.sysAccess))
	mux.HandleFunc("PUT /api/system/access/roles/{id}", g("staff", a.sysRoleDescription))

	a.ticketRoutes(mux)
	a.contentRoutes(mux)
	a.mailRoutes(mux)
	a.smtpRoutes(mux)
	a.recordingRoutes(mux)
}

// ---------------------------------------------------------------- settings groups

type sysGroup struct {
	screen string
	keys   map[string]string
}

// sysGroups: which settings each system page may read and change, and how each is checked.
var sysGroups = map[string]sysGroup{
	"branding": {"system", map[string]string{"company_name": "str", "brand_title": "str", "brand_accent": "color", "support_email": "email"}},
	"mail": {"system", map[string]string{"smtp_host": "host", "smtp_port": "port", "smtp_user": "str", "smtp_password": "secret",
		"smtp_security": "security", "smtp_from": "from", "mail_reply_to": "email"}},
	"telegram": {"system", map[string]string{"telegram_bot_token": "secret", "telegram_admin_chat": "chat",
		"telegram_alert_tickets": "bool", "telegram_alert_customers": "bool", "telegram_alert_events": "bool"}},
	"recordings": {"system", map[string]string{"recording_enabled": "bool", "recording_keep_days": "days", "voicemail_keep_days": "days", "recording_disk_warn_pct": "pct", "recording_disk_crit_pct": "pct"}},
	"promotions": {"system", map[string]string{"signup_bonus": "money"}},
	"tickets":    {"support", map[string]string{"ticket_autoclose_days": "days", "support_email": "email"}},
	"leads":      {"system", map[string]string{"lead_send_per_tick": "count", "lead_send_delay_ms": "ms", "lead_signup_url": "url", "lead_paused": "bool"}},
}

var (
	sysReColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	sysReChat  = regexp.MustCompile(`^(-?\d{3,20}|@[A-Za-z][A-Za-z0-9_]{4,31})$`)
	sysReHost  = regexp.MustCompile(`^[A-Za-z0-9.-]{1,253}$`)
)

func (a *API) sysSettingsGet(group string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		set, err := store.Settings(r.Context(), a.DB)
		if err != nil {
			serverError(w, err)
			return
		}
		ok(w, sysSettingsView(group, set))
	}
}

func sysSettingsView(group string, set map[string]string) map[string]any {
	out := map[string]any{}
	for k, kind := range sysGroups[group].keys {
		if kind == "secret" {
			out[k] = ""
			out["has_"+k] = set[k] != ""
			continue
		}
		out[k] = set[k]
	}
	if group == "mail" {
		name, addr := "", set["smtp_from"]
		if m, err := mail.ParseAddress(set["smtp_from"]); err == nil {
			name, addr = m.Name, m.Address
		}
		out["from_name"], out["from_address"] = name, addr
	}
	if group == "promotions" {
		out["signup_bonus_since"] = set["signup_bonus_since"]
	}
	return out
}

// checkSetting returns the cleaned value, or a message for the person.
func sysCheckSetting(k, kind, v string) (string, string) {
	v = strings.TrimSpace(v)
	name := label(k)
	switch kind {
	case "bool":
		if v == "true" {
			v = "1"
		} else if v == "false" {
			v = "0"
		}
		if v != "0" && v != "1" {
			return "", name + " must be on or off."
		}
	case "days":
		if n, err := strconv.Atoi(v); err != nil || n < 0 || n > 3650 {
			return "", "Enter a whole number of days between 0 and 3650. 0 keeps them forever."
		}
	case "pct":
		if n, err := strconv.Atoi(v); err != nil || n < 50 || n > 99 {
			return "", name + " must be a percentage between 50 and 99."
		}
	case "count":
		if n, err := strconv.Atoi(v); err != nil || n < 1 || n > 500 {
			return "", name + " must be between 1 and 500."
		}
	case "ms":
		if n, err := strconv.Atoi(v); err != nil || n < 0 || n > 60000 {
			return "", "The delay between emails must be 0 to 60000 milliseconds."
		}
	case "url":
		if v != "" && (len(v) > 255 || !strings.HasPrefix(v, "https://") || len(v) < 12 || strings.ContainsAny(v, " \t\r\n<>\"")) {
			return "", "The sign-up address must start with https:// (up to 255 characters)."
		}
	case "port":
		if n, err := strconv.Atoi(v); err != nil || n < 1 || n > 65535 {
			return "", "The port must be a number from 1 to 65535."
		}
	case "host":
		if v != "" && !sysReHost.MatchString(v) {
			return "", "The mail server must be a host name or IP address, like smtp.example.com."
		}
	case "security":
		if v != "none" && v != "starttls" && v != "tls" {
			return "", "Encryption must be none, starttls or tls."
		}
	case "color":
		if v != "" && !sysReColor.MatchString(v) {
			return "", "A colour must look like #fbbf24."
		}
	case "email":
		if v != "" {
			m, err := mail.ParseAddress(v)
			if err != nil || m.Name != "" || len(v) > 160 {
				return "", name + " must be one email address, like support@example.com."
			}
			v = m.Address
		}
	case "from":
		if v != "" {
			m, err := mail.ParseAddress(v)
			if err != nil || len(v) > 200 {
				return "", "Enter a valid email address."
			}
			v = m.String()
		}
	case "chat":
		if v != "" && !sysReChat.MatchString(v) {
			return "", "The chat ID is digits (a group starts with -) or a channel @name."
		}
	case "money":
		m, err := money.Parse(orZero(v))
		if err != nil || m < 0 || m > currency.Limit(1000) {
			return "", fmt.Sprintf("%s must be an amount from 0 to %d, like 1 or 2.50.", name, currency.Limit(1000)/1000000)
		}
		v = m.String()
	case "secret":
		v = trimTo(v, 255)
	default:
		v = trimTo(v, 160)
	}
	return v, ""
}

func sysAnyString(raw any) string {
	switch x := raw.(type) {
	case nil:
		return ""
	case bool:
		if x {
			return "1"
		}
		return "0"
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return fmt.Sprint(x)
	}
}

func (a *API) sysSettingsPut(group string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		if !readJSON(w, r, &in) {
			return
		}
		keys := sysGroups[group].keys
		if group == "mail" {
			// the page edits the sender as a name and an address
			if raw, has := in["from_address"]; has {
				addr, name := strings.TrimSpace(sysAnyString(raw)), strings.TrimSpace(sysAnyString(in["from_name"]))
				if addr == "" {
					in["smtp_from"] = ""
				} else if m, err := mail.ParseAddress(addr); err != nil || m.Name != "" {
					fail(w, http.StatusBadRequest, "Enter a valid email address.")
					return
				} else {
					in["smtp_from"] = (&mail.Address{Name: trimTo(name, 80), Address: m.Address}).String()
				}
			}
			delete(in, "from_address")
			delete(in, "from_name")
		}
		vals := map[string]string{}
		for k, raw := range in {
			kind, known := keys[k]
			if !known {
				fail(w, http.StatusBadRequest, "Unknown setting "+k+".")
				return
			}
			v := sysAnyString(raw)
			if kind == "secret" {
				if strings.TrimSpace(v) == "" {
					continue // empty keeps the saved secret
				}
				if v == "-" {
					vals[k] = "" // "-" clears it
					continue
				}
			}
			clean, msg := sysCheckSetting(k, kind, v)
			if msg != "" {
				fail(w, http.StatusBadRequest, msg)
				return
			}
			vals[k] = clean
		}
		ctx := r.Context()
		old, _ := store.Settings(ctx, a.DB)
		if group == "recordings" {
			warn, crit := sysOrDefault(vals["recording_disk_warn_pct"], sysOrDefault(old["recording_disk_warn_pct"], "85")), sysOrDefault(vals["recording_disk_crit_pct"], sysOrDefault(old["recording_disk_crit_pct"], "95"))
			if wp, cp := clampInt(warn, 85, 50, 99), clampInt(crit, 95, 50, 99); cp <= wp {
				fail(w, http.StatusBadRequest, "The critical level must be above the warning level.")
				return
			}
		}
		if v, has := vals["signup_bonus"]; has {
			nv, _ := money.Parse(v)
			ov, _ := money.Parse(orZero(old["signup_bonus"]))
			if nv > 0 && ov <= 0 {
				// only customers created from now on get the bonus
				vals["signup_bonus_since"] = time.Now().UTC().Format("2006-01-02 15:04:05")
			}
		}
		u := currentUser(r)
		changed := 0
		for k, v := range vals {
			if _, err := a.DB.ExecContext(ctx, `INSERT INTO settings (k, v) VALUES (?, ?) ON DUPLICATE KEY UPDATE v=VALUES(v)`, k, v); err != nil {
				serverError(w, err)
				return
			}
			if old[k] == v {
				continue
			}
			changed++
			shown := v
			if keys[k] == "secret" {
				shown = "(changed)"
			}
			a.audit(r, u, "setting", k, shown)
		}
		if changed > 0 {
			a.sysEvent(ctx, "info", group, fmt.Sprintf("%s settings changed by %s", label(group), u.Username))
		}
		if group == "leads" && vals["lead_paused"] == "0" && a.Jobs != nil {
			// Resume: send the queue now rather than at the next tick
			go a.Jobs.SendLeadMail(context.Background(), clampInt(sysOrDefault(vals["lead_send_per_tick"], old["lead_send_per_tick"]), 30, 1, 500))
		}
		if group == "mail" {
			for k := range vals {
				if strings.HasPrefix(k, "smtp_") && k != "smtp_from" {
					a.sysSyncFromSettings(ctx) // the settings form edits the first SMTP server
					break
				}
			}
		}
		set, _ := store.Settings(ctx, a.DB)
		ok(w, sysSettingsView(group, set))
	}
}

// ---------------------------------------------------------------- system events

// event records one line on the System Events page; critical ones go to Telegram when that alert is on.
func (a *API) sysEvent(ctx context.Context, severity, scope, msg string) {
	if a.DB == nil {
		return
	}
	if _, err := a.DB.ExecContext(context.WithoutCancel(ctx), `INSERT INTO system_events (severity, scope, message) VALUES (?,?,?)`, severity, trimTo(scope, 40), trimTo(msg, 500)); err != nil {
		log.Printf("system event not saved (%v): %s: %s", err, scope, msg)
	}
	if severity == "critical" {
		a.sysAlert("events", "Critical: "+msg)
	}
}

// alert sends a Telegram message to the admin chat when that kind of alert is switched on.
func (a *API) sysAlert(kind, text string) {
	if a.Notify == nil || a.DB == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		set, err := store.Settings(ctx, a.DB)
		if err != nil || set["telegram_alert_"+kind] != "1" || set["telegram_admin_chat"] == "" || set["telegram_bot_token"] == "" {
			return
		}
		a.Notify.Telegram(ctx, set["telegram_admin_chat"], text)
	}()
}

func (a *API) sysEvents(w http.ResponseWriter, r *http.Request) {
	qv := r.URL.Query()
	where, args := []string{"created_at >= UTC_TIMESTAMP() - INTERVAL ? DAY"}, []any{clampInt(qv.Get("days"), 30, 1, 365)}
	sev, okk := sysMultiEnum(w, qv, "severity", "Severity", "info", "warning", "critical")
	if !okk {
		return
	}
	if len(sev) > 0 {
		cl, ca := sysIn("severity", sev)
		where, args = append(where, cl), append(args, ca...)
	}
	if q := strings.TrimSpace(qv.Get("q")); q != "" {
		where = append(where, "(message LIKE ? OR scope LIKE ?)")
		args = append(args, "%"+q+"%", "%"+q+"%")
	}
	wsql := " WHERE " + strings.Join(where, " AND ")
	limit := clampInt(qv.Get("limit"), 100, 1, 1000)
	offset := clampInt(qv.Get("offset"), 0, 0, 1<<30)
	ctx := r.Context()
	var total int64
	if err := a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM system_events`+wsql, args...).Scan(&total); err != nil {
		serverError(w, err)
		return
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT id, severity, scope, message, created_at FROM system_events`+wsql+` ORDER BY id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id int64
		var sev, scope, msg string
		var at time.Time
		if err := rows.Scan(&id, &sev, &scope, &msg, &at); err != nil {
			serverError(w, err)
			return
		}
		list = append(list, map[string]any{"id": id, "severity": sev, "scope": scope, "message": msg, "created_at": at.Format(time.RFC3339)})
	}
	kpis := map[string]int64{"info": 0, "warning": 0, "critical": 0}
	if krows, err := a.DB.QueryContext(ctx, `SELECT severity, COUNT(*) FROM system_events WHERE created_at >= UTC_TIMESTAMP() - INTERVAL 1 DAY GROUP BY severity`); err == nil {
		for krows.Next() {
			var s string
			var n int64
			krows.Scan(&s, &n)
			kpis[s] = n
		}
		krows.Close()
	}
	ok(w, map[string]any{"rows": list, "total": total, "last_day": kpis})
}

// sysHousekeeping runs the system jobs now (recording retention, signup bonus, ticket auto-close, lead mail queue).
func (a *API) sysHousekeeping(w http.ResponseWriter, r *http.Request) {
	if a.Jobs == nil {
		fail(w, http.StatusServiceUnavailable, "The job runner is not available.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	set, err := store.Settings(ctx, a.DB)
	if err != nil {
		serverError(w, err)
		return
	}
	if err := a.Jobs.ModSystem(ctx, time.Now().UTC(), set); err != nil {
		fail(w, http.StatusInternalServerError, "Housekeeping stopped: "+err.Error())
		return
	}
	a.audit(r, currentUser(r), "system_housekeeping", "", "")
	ok(w, map[string]string{"message": "Done."})
}

// ---------------------------------------------------------------- access control

// sysAccess: the role × screen matrix, with how many staff use each role.
func (a *API) sysAccess(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := a.DB.QueryContext(ctx, `SELECT r.id, r.name, r.permissions, r.hide_prices, r.created_at,
		(SELECT COUNT(*) FROM admin_users u WHERE u.role_id=r.id), r.description FROM staff_roles r ORDER BY r.name`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	roles := []map[string]any{}
	for rows.Next() {
		var id, n int64
		var name, perms, desc string
		var hide bool
		var at time.Time
		if err := rows.Scan(&id, &name, &perms, &hide, &at, &n, &desc); err != nil {
			serverError(w, err)
			return
		}
		p := map[string]string{}
		json.Unmarshal([]byte(perms), &p)
		roles = append(roles, map[string]any{"id": id, "name": name, "description": desc, "permissions": p, "hide_prices": hide, "created_at": at.Format(time.RFC3339), "admins": n})
	}
	builtin := map[string]map[string]string{}
	for _, role := range []string{"admin", "manager", "support"} {
		builtin[role] = builtinPerms(role)
	}
	counts := map[string]int64{}
	if crow, err := a.DB.QueryContext(ctx, `SELECT role, COUNT(*) FROM admin_users WHERE role_id IS NULL GROUP BY role`); err == nil {
		for crow.Next() {
			var role string
			var n int64
			crow.Scan(&role, &n)
			counts[role] = n
		}
		crow.Close()
	}
	ok(w, map[string]any{"screens": Screens, "roles": roles, "builtin": builtin, "builtin_admins": counts})
}

// sysRoleDescription sets the line that says what a custom role is for.
func (a *API) sysRoleDescription(w http.ResponseWriter, r *http.Request) {
	id, okid := pathID(w, r)
	if !okid {
		return
	}
	var in struct {
		Description string `json:"description"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	d := strings.TrimSpace(in.Description)
	if len(d) > 160 {
		fail(w, http.StatusBadRequest, "Keep the description under 160 characters.")
		return
	}
	res, err := a.DB.ExecContext(r.Context(), `UPDATE staff_roles SET description=? WHERE id=?`, d, id)
	if err != nil {
		serverError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var x int
		if a.DB.QueryRowContext(r.Context(), `SELECT 1 FROM staff_roles WHERE id=?`, id).Scan(&x) != nil {
			fail(w, http.StatusNotFound, "No such role.")
			return
		}
	}
	a.audit(r, currentUser(r), "staff_role_description", fmt.Sprint(id), d)
	ok(w, map[string]any{"id": id, "description": d})
}

// readJSONLarge is readJSON with a larger limit (uploads sent as base64).
func sysReadJSONLarge(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	if err := json.NewDecoder(io.LimitReader(r.Body, limit)).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "The request is not valid JSON or is too large.")
		return false
	}
	return true
}

// created answers 201 with a JSON body.
func sysCreated(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(v)
}
