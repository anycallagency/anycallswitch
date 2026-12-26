package api

// One account's sign-in safety, for the Security tab of a customer (or reseller / staff) record:
// tiles, signup facts, last login, last device, and that account's sessions.

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// secAccountKinds: a customer signs in to the portal and to the apps, so its record covers both session kinds.
func secAccountKinds(actor string) []any {
	if actor == "customer" {
		return []any{"customer", "app"}
	}
	return []any{actor}
}

func (a *API) secAccountTarget(w http.ResponseWriter, r *http.Request) (string, int64, bool) {
	actor := r.PathValue("actor")
	if actor == "staff" {
		actor = "admin"
	}
	if _, known := secActors[actor]; !known || actor == "app" {
		fail(w, http.StatusNotFound, "Not found.")
		return "", 0, false
	}
	id, okk := pathID(w, r)
	return actor, id, okk
}

// GET /api/security/account/{actor}/{id}  (actor: customer, reseller, admin)
func (a *API) secAccount(w http.ResponseWriter, r *http.Request) {
	actor, id, okk := a.secAccountTarget(w, r)
	if !okk {
		return
	}
	ctx := r.Context()
	acct := map[string]any{"actor_type": actor, "id": id}
	var name, email, status string
	var created time.Time
	var lastLogin sql.NullTime
	var err error
	switch actor {
	case "customer":
		var portal bool
		err = a.DB.QueryRowContext(ctx, `SELECT name, email, status, created_at, portal_enabled FROM customers WHERE id=?`, id).Scan(&name, &email, &status, &created, &portal)
		acct["portal_enabled"] = portal
	case "reseller":
		var user string
		err = a.DB.QueryRowContext(ctx, `SELECT name, email, status, created_at, username, last_login_at FROM resellers WHERE id=?`, id).Scan(&name, &email, &status, &created, &user, &lastLogin)
		acct["username"] = user
	default:
		err = a.DB.QueryRowContext(ctx, `SELECT username, '', status, created_at, last_login_at FROM admin_users WHERE id=?`, id).
			Scan(&name, &email, &status, &created, &lastLogin)
	}
	if err == sql.ErrNoRows {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	acct["name"], acct["email"], acct["status"], acct["created_at"] = name, email, status, created

	kinds := secAccountKinds(actor)
	in := "x.actor_type IN (" + placeholders(len(kinds)) + ") AND x.user_id=?"
	args := append(append([]any{}, kinds...), id)
	count := func(q string, extra ...any) int64 {
		var n sql.NullInt64
		a.DB.QueryRowContext(ctx, q, append(append([]any{}, args...), extra...)...).Scan(&n)
		return n.Int64
	}
	since := time.Now().UTC().AddDate(0, 0, -30)
	kpis := map[string]int64{
		"active_sessions":   count(`SELECT COUNT(*) FROM sec_sessions x WHERE ` + in + ` AND ` + secStatusSQL("active")),
		"recent_devices":    count(`SELECT COUNT(DISTINCT x.device_id) FROM sec_sessions x WHERE `+in+` AND x.created_at>=?`, since),
		"failed_logins_30d": count(`SELECT COUNT(*) FROM sec_login_events x WHERE `+in+` AND x.event_type='login_failed' AND x.created_at>=?`, since),
		"revoked_sessions":  count(`SELECT COUNT(*) FROM sec_sessions x WHERE ` + in + ` AND x.revoked_at IS NOT NULL`),
	}

	var last any
	var at time.Time
	var ip, br, osn, dt, dev, route string
	if a.DB.QueryRowContext(ctx, `SELECT x.created_at, x.ip_address, x.browser, x.os, x.device_type, x.device_id, x.route FROM sec_login_events x
		WHERE `+in+` AND x.event_type='login_success' ORDER BY x.id DESC LIMIT 1`, args...).Scan(&at, &ip, &br, &osn, &dt, &dev, &route) == nil {
		last = map[string]any{"created_at": at, "ip_address": ip, "browser": br, "os": osn, "device_type": dt, "device_id": dev, "route": route, "ip_info": nil}
	} else if lastLogin.Valid {
		last = map[string]any{"created_at": lastLogin.Time, "ip_address": "", "browser": "", "os": "", "device_type": "", "device_id": "", "route": "", "ip_info": nil}
	}
	var lastDev any
	if a.DB.QueryRowContext(ctx, `SELECT x.last_seen_at, x.ip_address, x.browser, x.os, x.device_type, x.device_id FROM sec_sessions x
		WHERE `+in+` ORDER BY x.last_seen_at DESC, x.id DESC LIMIT 1`, args...).Scan(&at, &ip, &br, &osn, &dt, &dev) == nil {
		lastDev = map[string]any{"last_seen_at": at, "ip_address": ip, "browser": br, "os": osn, "device_type": dt, "device_id": dev}
	}
	limit := clampInt(r.URL.Query().Get("limit"), 50, 1, 200)
	sessions, total, err := a.sessionRows(r, []string{in}, args, limit, 0)
	if err != nil {
		serverError(w, err)
		return
	}
	types := make([]string, len(kinds))
	for i, k := range kinds {
		types[i] = k.(string)
	}
	ok(w, map[string]any{
		"account": acct,
		"kpis":    kpis,
		// no self-signup and no IP lookups in this switch: the record's creation is the signup
		"signup":         map[string]any{"created_at": created, "ip_address": nil, "ip_info": nil, "email_verified_at": nil},
		"last_login":     last,
		"last_device":    lastDev,
		"sessions":       sessions,
		"sessions_total": total,
		"actor_types":    types,
		"ip_lookups":     false,
		"links": map[string]string{
			"activity": "#/acct-activity?user_id=" + strconv.FormatInt(id, 10) + "&actor_type=" + strings.Join(types, ","),
			"devices":  "#/acct-devices?user_id=" + strconv.FormatInt(id, 10) + "&actor_type=" + strings.Join(types, ","),
		},
	})
}

// POST /api/security/account/{actor}/{id}/revoke-all — every session of the account (a customer's portal and apps), except the caller's own.
func (a *API) secAccountRevokeAll(w http.ResponseWriter, r *http.Request) {
	actor, id, okk := a.secAccountTarget(w, r)
	if !okk {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength > 0 && !readJSON(w, r, &in) {
		return
	}
	total := 0
	for _, k := range secAccountKinds(actor) {
		n, err := a.revokeAccount(r, k.(string), id, in.Reason)
		if err != nil {
			serverError(w, err)
			return
		}
		total += n
	}
	ok(w, map[string]any{"ended": total})
}
