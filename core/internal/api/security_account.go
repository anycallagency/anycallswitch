package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Account Security: every staff and customer sign-in (Activity Log) and every signed-in session (Login Devices).
// Ending a session deletes its row from sessions / portal_sessions, so its next request is refused.

// uaParts reads browser, operating system and device type from a User-Agent header.
func uaParts(ua string) (browser, os, device string) {
	l := strings.ToLower(ua)
	switch {
	case ua == "":
		browser = ""
	case strings.Contains(l, "edg/"):
		browser = "Edge"
	case strings.Contains(l, "opr/") || strings.Contains(l, "opera"):
		browser = "Opera"
	case strings.Contains(l, "firefox/"):
		browser = "Firefox"
	case strings.Contains(l, "chrome/") || strings.Contains(l, "crios/"):
		browser = "Chrome"
	case strings.Contains(l, "safari/"):
		browser = "Safari"
	case strings.Contains(l, "curl/"):
		browser = "curl"
	case strings.Contains(l, "python"):
		browser = "Python"
	case strings.Contains(l, "okhttp") || strings.Contains(l, "dalvik"):
		browser = "Android app"
	default:
		browser = "Other"
	}
	switch {
	case strings.Contains(l, "windows"):
		os = "Windows"
	case strings.Contains(l, "android"):
		os = "Android"
	case strings.Contains(l, "iphone") || strings.Contains(l, "ipad") || strings.Contains(l, "ios"):
		os = "iOS"
	case strings.Contains(l, "mac os") || strings.Contains(l, "macintosh"):
		os = "macOS"
	case strings.Contains(l, "cros"):
		os = "ChromeOS"
	case strings.Contains(l, "linux"):
		os = "Linux"
	}
	switch {
	case ua == "":
		device = ""
	case strings.Contains(l, "ipad") || strings.Contains(l, "tablet"):
		device = "tablet"
	case strings.Contains(l, "mobi") || strings.Contains(l, "iphone") || strings.Contains(l, "android"):
		device = "mobile"
	case browser == "curl" || browser == "Python" || browser == "Other":
		device = "script"
	default:
		device = "desktop"
	}
	return
}

// deviceID names a browser without a cookie: the same browser and language give the same id. It authenticates nothing.
func deviceID(r *http.Request) string {
	h := sha256.Sum256([]byte(r.UserAgent() + "|" + r.Header.Get("Accept-Language")))
	return hex.EncodeToString(h[:16])
}

// secActor describes one kind of account that signs in: where its sessions live and how its name is found.
type secActor struct {
	label    string // role shown on Login Devices
	table    string // session table; token_hash is its key
	col      string // account column in that table
	byName   string // account id from the name typed at sign-in
	nameOf   string // display name from the account id
	softDrop bool   // sessions are ended by stamping revoked_at instead of deleting the row
}

var secActors = map[string]secActor{
	"admin": {"Staff", "sessions", "user_id", `SELECT id FROM admin_users WHERE username=? AND ?<>''`,
		`SELECT username FROM admin_users WHERE id=?`, false},
	"customer": {"Customer", "portal_sessions", "customer_id", `SELECT id FROM customers WHERE email=? AND ?<>'' ORDER BY id LIMIT 1`,
		`SELECT COALESCE(NULLIF(email,''), name) FROM customers WHERE id=?`, false},
	"reseller": {"Reseller", "reseller_sessions", "reseller_id", `SELECT id FROM resellers WHERE (username=? OR email=?) ORDER BY id LIMIT 1`,
		`SELECT COALESCE(NULLIF(username,''), email) FROM resellers WHERE id=?`, false},
	"app": {"App user", "app_sessions", "customer_id", `SELECT id FROM customers WHERE email=? AND ?<>'' ORDER BY id LIMIT 1`,
		`SELECT COALESCE(NULLIF(email,''), name) FROM customers WHERE id=?`, true},
}

// secActorOrder fixes the order SQL is built in, so queries are stable.
var secActorOrder = []string{"admin", "customer", "reseller", "app"}

// actorOf maps the kind a login handler reports to the account type stored here.
func actorOf(kind string) string {
	switch kind {
	case "customer", "reseller", "app":
		return kind
	}
	return "admin"
}

// liveSQL is true while session x still exists and has not expired in its own table.
func liveSQL(actor string) string {
	d := secActors[actor]
	c := `EXISTS (SELECT 1 FROM ` + d.table + ` s WHERE s.token_hash=x.token_hash AND s.expires_at>UTC_TIMESTAMP()`
	if d.softDrop {
		c += ` AND s.revoked_at IS NULL`
	}
	return c + `)`
}

type loginEvent struct {
	actor, username, eventType, category, detail string
	userID                                       sql.NullInt64
	success                                      bool
	actorID                                      sql.NullInt64
	actorName                                    string
}

func (a *API) addLoginEvent(ctx context.Context, r *http.Request, ev loginEvent) {
	ua := r.UserAgent()
	b, o, d := uaParts(ua)
	dev := ""
	if ua != "" {
		dev = deviceID(r)
	}
	a.DB.ExecContext(ctx, `INSERT INTO sec_login_events (created_at, actor_type, user_id, username, event_type, event_category, success,
			ip_address, user_agent, browser, os, device_type, device_id, route, actor_user_id, actor_username, detail)
		VALUES (UTC_TIMESTAMP(),?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		ev.actor, ev.userID, trimTo(ev.username, 160), ev.eventType, ev.category, ev.success, clientIP(r), trimTo(ua, 255), b, o, d, dev,
		trimTo(r.Method+" "+r.URL.Path, 120), ev.actorID, trimTo(ev.actorName, 64), trimTo(ev.detail, 255))
}

// noteLogin records a sign-in attempt for Account Security (devices, activity). kind is "staff", "customer",
// "reseller" or "app" (the mobile and desktop apps).
// It runs right after a successful login has written its session row, and links the device to that session.
func (a *API) noteLogin(r *http.Request, kind string, id int64, name string, success bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	actor := actorOf(kind)
	uid := sql.NullInt64{Int64: id, Valid: id > 0}
	if !uid.Valid && name != "" {
		// a failed sign-in against a real account still belongs to that account
		a.DB.QueryRowContext(ctx, secActors[actor].byName, name, name).Scan(&uid)
	}
	if !success {
		a.addLoginEvent(ctx, r, loginEvent{actor: actor, userID: uid, username: name, eventType: "login_failed", category: "auth", success: false})
		return
	}
	ip := clientIP(r)
	dev := deviceID(r)
	var seen int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sec_sessions WHERE actor_type=? AND user_id=? AND device_id=?`, actor, id, dev).Scan(&seen)
	var lastIP string
	a.DB.QueryRowContext(ctx, `SELECT ip_address FROM sec_login_events WHERE actor_type=? AND user_id=? AND event_type='login_success'
		ORDER BY id DESC LIMIT 1`, actor, id).Scan(&lastIP)

	// the session this login just created: the newest one for the account not registered yet
	table, col := secActors[actor].table, secActors[actor].col
	var token sql.NullString
	var created, expires sql.NullTime
	a.DB.QueryRowContext(ctx, `SELECT s.token_hash, s.created_at, s.expires_at FROM `+table+` s WHERE s.`+col+`=?
		AND NOT EXISTS (SELECT 1 FROM sec_sessions x WHERE x.token_hash=s.token_hash) ORDER BY s.created_at DESC LIMIT 1`, id).Scan(&token, &created, &expires)
	ua := r.UserAgent()
	b, o, d := uaParts(ua)
	a.DB.ExecContext(ctx, `INSERT INTO sec_sessions (actor_type, user_id, username, token_hash, device_id, browser, os, device_type, user_agent,
			ip_address, created_at, last_seen_at, expires_at) VALUES (?,?,?,?,?,?,?,?,?,?,UTC_TIMESTAMP(),UTC_TIMESTAMP(),?)`,
		actor, id, trimTo(name, 160), token, dev, b, o, d, trimTo(ua, 255), ip, expires)

	a.addLoginEvent(ctx, r, loginEvent{actor: actor, userID: uid, username: name, eventType: "login_success", category: "auth", success: true})
	if seen == 0 {
		a.addLoginEvent(ctx, r, loginEvent{actor: actor, userID: uid, username: name, eventType: "new_device", category: "security", success: true,
			detail: strings.TrimSpace(b + " on " + o)})
	}
	if lastIP != "" && lastIP != ip {
		a.addLoginEvent(ctx, r, loginEvent{actor: actor, userID: uid, username: name, eventType: "ip_changed", category: "security", success: true,
			detail: "Was " + lastIP})
	}
}

// ------------------------------------------------------------------ overview

func (a *API) secOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	count := func(q string, args ...any) int64 {
		var n sql.NullInt64
		a.DB.QueryRowContext(ctx, q, args...).Scan(&n)
		return n.Int64
	}
	day := time.Now().UTC().Truncate(24 * time.Hour)
	ev := func(t string, success int) int64 {
		return count(`SELECT COUNT(*) FROM sec_login_events WHERE event_type=? AND success=? AND created_at>=?`, t, success, day)
	}
	today := map[string]int64{
		"signups":       count(`SELECT COUNT(*) FROM customers WHERE created_at>=CURDATE()`),
		"logins":        ev("login_success", 1),
		"failed_logins": ev("login_failed", 0),
		"new_devices":   ev("new_device", 1),
		"ip_changes":    ev("ip_changed", 1),
	}
	sessions := map[string]int64{
		"active":  count(`SELECT COUNT(*) FROM sec_sessions x WHERE ` + secStatusSQL("active")),
		"revoked": count(`SELECT COUNT(*) FROM sec_sessions x WHERE revoked_at IS NOT NULL`),
	}
	d := day.Format("2006-01-02")
	ok(w, map[string]any{"today": today, "sessions": sessions, "day": d, "ip_lookups": false,
		"filters": map[string]map[string]string{
			"logins":        {"event_type": "login_success", "from": d, "to": d},
			"failed_logins": {"event_type": "login_failed", "from": d, "to": d},
			"new_devices":   {"event_type": "new_device", "from": d, "to": d},
			"ip_changes":    {"event_type": "ip_changed", "from": d, "to": d},
		}})
}

// ------------------------------------------------------------------ activity log

var secEventTypes = []string{"login_success", "login_failed", "new_device", "ip_changed", "session_revoked", "admin_forced_logout"}

func (a *API) secActivity(w http.ResponseWriter, r *http.Request) {
	qv := r.URL.Query()
	where, args := []string{"1=1"}, []any{}
	add := func(cond string, v any) { where, args = append(where, cond), append(args, v) }
	if v := strings.TrimSpace(qv.Get("q")); v != "" {
		// one search box covers the account name, the IP address and the device id
		where = append(where, "(username LIKE ? OR ip_address LIKE ? OR device_id LIKE ?)")
		args = append(args, "%"+v+"%", v+"%", v+"%")
	}
	userF, okU := rsMulti(w, r, "user_id", "account", rsID)
	typeF, okT := rsMulti(w, r, "event_type", "event", rsEnum(secEventTypes...))
	catF, okC := rsMulti(w, r, "event_category", "category", rsEnum("auth", "security"))
	actF, okA := rsMulti(w, r, "actor_type", "account type", secActorCheck)
	succF, okS := rsMulti(w, r, "success", "result", rsEnum("0", "1"))
	if !okU || !okT || !okC || !okA || !okS {
		return
	}
	for _, f := range []struct {
		col  string
		vals []any
	}{{"user_id", userF}, {"event_type", typeF}, {"event_category", catF}, {"actor_type", actF}, {"success", succF}} {
		if len(f.vals) > 0 {
			where, args = append(where, rsIn(f.col, f.vals)), append(args, f.vals...)
		}
	}
	if v := strings.TrimSpace(qv.Get("ip")); v != "" {
		add("ip_address=?", v)
	}
	if v := strings.TrimSpace(qv.Get("device_id")); v != "" {
		add("device_id LIKE ?", v+"%")
	}
	if v := qv.Get("from"); v != "" {
		if t, err := time.Parse("2006-01-02", v); err == nil {
			add("created_at>=?", t)
		}
	}
	if v := qv.Get("to"); v != "" {
		if t, err := time.Parse("2006-01-02", v); err == nil {
			add("created_at<?", t.AddDate(0, 0, 1))
		}
	}
	w2 := strings.Join(where, " AND ")
	var total int64
	if err := a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM sec_login_events WHERE `+w2, args...).Scan(&total); err != nil {
		serverError(w, err)
		return
	}
	limit := clampInt(qv.Get("limit"), 50, 1, 500)
	offset := clampInt(qv.Get("offset"), 0, 0, 1<<30)
	rows, err := a.DB.QueryContext(r.Context(), `SELECT id, created_at, actor_type, user_id, username, event_type, event_category, success,
			ip_address, user_agent, browser, os, device_type, device_id, route, actor_user_id, actor_username, detail
		FROM sec_login_events WHERE `+w2+` ORDER BY id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var at time.Time
		var actor, user, et, cat, ip, ua, br, osn, dt, dev, route, actorName, detail string
		var uid, actorID sql.NullInt64
		var success bool
		if err := rows.Scan(&id, &at, &actor, &uid, &user, &et, &cat, &success, &ip, &ua, &br, &osn, &dt, &dev, &route, &actorID, &actorName, &detail); err != nil {
			serverError(w, err)
			return
		}
		row := map[string]any{"id": id, "created_at": at, "actor_type": actor, "user_id": nil, "username": user, "event_type": et,
			"event_category": cat, "success": success, "ip_address": ip, "user_agent": ua, "browser": br, "os": osn, "device_type": dt,
			"device_id": dev, "route": route, "actor_user_id": nil, "actor_username": actorName, "detail": detail}
		if uid.Valid {
			row["user_id"] = uid.Int64
		}
		if actorID.Valid {
			row["actor_user_id"] = actorID.Int64
		}
		out = append(out, row)
	}
	ok(w, map[string]any{"rows": out, "total": total,
		"facets": map[string]any{"event_types": secEventTypes, "categories": []string{"auth", "security"}}})
}

// ------------------------------------------------------------------ login devices

// secStatusSQL is the condition for a session status over sec_sessions x.
func secStatusSQL(status string) string {
	parts := make([]string, 0, len(secActorOrder))
	for _, k := range secActorOrder {
		parts = append(parts, `(x.actor_type='`+k+`' AND `+liveSQL(k)+`)`)
	}
	live := "(" + strings.Join(parts, " OR ") + ")"
	switch status {
	case "active":
		return "x.revoked_at IS NULL AND " + live
	case "revoked":
		return "x.revoked_at IS NOT NULL"
	case "expired":
		return "x.revoked_at IS NULL AND NOT " + live
	}
	return "1=1"
}

func (a *API) secSessions(w http.ResponseWriter, r *http.Request) {
	qv := r.URL.Query()
	stF, okS := rsMulti(w, r, "status", "status", rsEnum("active", "revoked", "expired"))
	actF, okA := rsMulti(w, r, "actor_type", "account type", secActorCheck)
	userF, okU := rsMulti(w, r, "user_id", "account", rsID)
	if !okS || !okA || !okU {
		return
	}
	where, args := []string{"1=1"}, []any{}
	if len(stF) > 0 {
		var or []string
		for _, s := range stF {
			or = append(or, "("+secStatusSQL(s.(string))+")")
		}
		where = append(where, "("+strings.Join(or, " OR ")+")")
	}
	if v := strings.TrimSpace(qv.Get("q")); v != "" {
		like := "%" + v + "%"
		where, args = append(where, "(x.username LIKE ? OR x.ip_address LIKE ? OR x.browser LIKE ? OR x.os LIKE ?)"), append(args, like, like, like, like)
	}
	// actor_type may name several account types: "customer,app" is one customer's portal and app sessions
	if len(actF) > 0 {
		where, args = append(where, rsIn("x.actor_type", actF)), append(args, actF...)
	}
	if len(userF) > 0 {
		where, args = append(where, rsIn("x.user_id", userF)), append(args, userF...)
	}
	limit := clampInt(qv.Get("limit"), 50, 1, 500)
	offset := clampInt(qv.Get("offset"), 0, 0, 1<<30)
	rows, total, err := a.sessionRows(r, where, args, limit, offset)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows, "total": total})
}

// secActorList reads a comma-separated list of account types, keeping only known ones.
// secActorCheck accepts a known account type (admin, customer, app, …).
func secActorCheck(s string) (any, bool) {
	if _, known := secActors[s]; known {
		return s, true
	}
	return "Use one or more of: " + strings.Join(secActorOrder, ", ") + ".", false
}

func secActorList(v string) []any {
	var out []any
	for _, k := range strings.Split(v, ",") {
		if _, known := secActors[strings.TrimSpace(k)]; known {
			out = append(out, strings.TrimSpace(k))
		}
	}
	return out
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

// sessionRows lists registered sessions matching where (over sec_sessions x), newest first.
func (a *API) sessionRows(r *http.Request, where []string, args []any, limit, offset int) ([]map[string]any, int64, error) {
	w2 := strings.Join(where, " AND ")
	var total int64
	if err := a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM sec_sessions x WHERE `+w2, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT x.id, x.actor_type, x.user_id, x.username, x.device_id, x.browser, x.os, x.device_type,
			x.ip_address, COALESCE(ps.ip, s.ip, rs.ip, aps.ip, ''), x.created_at, COALESCE(ps.last_seen, rs.last_seen_at, aps.last_seen_at, x.last_seen_at),
			COALESCE(s.expires_at, ps.expires_at, rs.expires_at, aps.expires_at, x.expires_at),
			x.revoked_at, x.revoked_by_username, x.revoked_reason,
			CASE WHEN x.revoked_at IS NOT NULL THEN 'revoked' WHEN `+secStatusSQL("active")+` THEN 'active' ELSE 'expired' END,
			(x.token_hash IS NOT NULL AND x.token_hash=?)
		FROM sec_sessions x
		LEFT JOIN sessions s ON x.actor_type='admin' AND s.token_hash=x.token_hash
		LEFT JOIN portal_sessions ps ON x.actor_type='customer' AND ps.token_hash=x.token_hash
		LEFT JOIN reseller_sessions rs ON x.actor_type='reseller' AND rs.token_hash=x.token_hash
		LEFT JOIN app_sessions aps ON x.actor_type='app' AND aps.token_hash=x.token_hash
		WHERE `+w2+` ORDER BY x.id DESC LIMIT ? OFFSET ?`, append(append([]any{a.currentToken(r)}, args...), limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, uid int64
		var actor, user, dev, br, osn, dt, ip, lastIP, by, reason, status string
		var created, seen time.Time
		var expires, revoked sql.NullTime
		var mine bool
		if err := rows.Scan(&id, &actor, &uid, &user, &dev, &br, &osn, &dt, &ip, &lastIP, &created, &seen, &expires, &revoked, &by, &reason, &status, &mine); err != nil {
			return nil, 0, err
		}
		row := map[string]any{"id": id, "actor_type": actor, "role": secActors[actor].label,
			"user_id": uid, "username": user, "device_id": dev, "browser": br, "os": osn, "device_type": dt, "ip_address": ip, "last_ip": lastIP,
			"created_at": created, "last_seen_at": seen, "expires_at": nil, "revoked_at": nil, "revoked_by_username": by,
			"revoked_reason": reason, "status": status, "current": mine}
		if lastIP == "" {
			row["last_ip"] = ip
		}
		if expires.Valid {
			row["expires_at"] = expires.Time
		}
		if revoked.Valid {
			row["revoked_at"] = revoked.Time
		}
		out = append(out, row)
	}
	return out, total, rows.Err()
}

// currentToken is the hash of the session cookie this request came with.
func (a *API) currentToken(r *http.Request) string {
	if c, err := r.Cookie(cookieName); err == nil {
		return hashToken(c.Value)
	}
	return ""
}

// endSession revokes one registered session. It reports false when the session had already ended.
func (a *API) endSession(ctx context.Context, r *http.Request, id int64, reason string) (bool, error) {
	var actor, user string
	var uid int64
	var token sql.NullString
	var revoked sql.NullTime
	if err := a.DB.QueryRowContext(ctx, `SELECT actor_type, user_id, username, token_hash, revoked_at FROM sec_sessions WHERE id=?`, id).
		Scan(&actor, &uid, &user, &token, &revoked); err != nil {
		return false, err
	}
	if revoked.Valid {
		return false, nil
	}
	d, known := secActors[actor]
	if !known {
		return false, nil
	}
	var live int
	if token.Valid {
		a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sec_sessions x WHERE x.id=? AND `+liveSQL(actor), id).Scan(&live)
		if d.softDrop {
			a.DB.ExecContext(ctx, `UPDATE `+d.table+` SET revoked_at=UTC_TIMESTAMP() WHERE token_hash=? AND revoked_at IS NULL`, token.String)
		} else {
			a.DB.ExecContext(ctx, `DELETE FROM `+d.table+` WHERE token_hash=?`, token.String)
		}
	}
	if live == 0 {
		return false, nil
	}
	u := currentUser(r)
	a.DB.ExecContext(ctx, `UPDATE sec_sessions SET revoked_at=UTC_TIMESTAMP(), revoked_by_username=?, revoked_reason=? WHERE id=?`,
		u.Username, trimTo(reason, 120), id)
	return true, nil
}

func (a *API) secRevoke(w http.ResponseWriter, r *http.Request) {
	id, okk := pathID(w, r)
	if !okk {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength > 0 && !readJSON(w, r, &in) {
		return
	}
	var token sql.NullString
	var actor, user string
	var uid int64
	if err := a.DB.QueryRowContext(r.Context(), `SELECT token_hash, actor_type, user_id, username FROM sec_sessions WHERE id=?`, id).Scan(&token, &actor, &uid, &user); err != nil {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	if actor == "admin" && token.Valid && token.String == a.currentToken(r) {
		fail(w, http.StatusConflict, "This is the session you are using. Use Sign out instead.")
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		reason = "Ended by an administrator"
	}
	done, err := a.endSession(r.Context(), r, id, reason)
	if err != nil {
		serverError(w, err)
		return
	}
	if !done {
		fail(w, http.StatusConflict, "This session has already ended.")
		return
	}
	u := currentUser(r)
	a.addLoginEvent(r.Context(), r, loginEvent{actor: actor, userID: sql.NullInt64{Int64: uid, Valid: true}, username: user,
		eventType: "session_revoked", category: "security", success: true, actorID: sql.NullInt64{Int64: u.ID, Valid: true}, actorName: u.Username, detail: reason})
	a.audit(r, u, "session_revoked", user, reason)
	ok(w, map[string]bool{"ok": true})
}

// secRevokeAll ends every active session of one account (except the one making the request).
func (a *API) secRevokeAll(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ActorType string `json:"actor_type"`
		UserID    int64  `json:"user_id"`
		Reason    string `json:"reason"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if _, known := secActors[in.ActorType]; !known || in.UserID <= 0 {
		fail(w, http.StatusBadRequest, "Pick a staff member, customer, reseller or app user.")
		return
	}
	n, err := a.revokeAccount(r, in.ActorType, in.UserID, in.Reason)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"ended": n})
}

// revokeAccount ends every active session of one account of one type, except the caller's own, and logs it.
func (a *API) revokeAccount(r *http.Request, actor string, userID int64, reason string) (int, error) {
	d := secActors[actor]
	rows, err := a.DB.QueryContext(r.Context(), `SELECT x.id, x.username FROM sec_sessions x WHERE x.actor_type=? AND x.user_id=? AND `+secStatusSQL("active")+`
		AND NOT (x.token_hash <=> ?)`, actor, userID, a.currentToken(r))
	if err != nil {
		return 0, err
	}
	var ids []int64
	user := ""
	for rows.Next() {
		var id int64
		rows.Scan(&id, &user)
		ids = append(ids, id)
	}
	rows.Close()
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "All sessions ended by an administrator"
	}
	n := 0
	for _, id := range ids {
		if done, _ := a.endSession(r.Context(), r, id, reason); done {
			n++
		}
	}
	// sessions created before the registry existed are ended too
	if d.softDrop {
		a.DB.ExecContext(r.Context(), `UPDATE `+d.table+` SET revoked_at=UTC_TIMESTAMP() WHERE `+d.col+`=? AND revoked_at IS NULL`, userID)
	} else {
		a.DB.ExecContext(r.Context(), `DELETE FROM `+d.table+` WHERE `+d.col+`=? AND token_hash<>?`, userID, a.currentToken(r))
	}
	u := currentUser(r)
	if user == "" {
		a.DB.QueryRowContext(r.Context(), d.nameOf, userID).Scan(&user)
	}
	a.addLoginEvent(r.Context(), r, loginEvent{actor: actor, userID: sql.NullInt64{Int64: userID, Valid: true}, username: user,
		eventType: "admin_forced_logout", category: "security", success: true, actorID: sql.NullInt64{Int64: u.ID, Valid: true}, actorName: u.Username,
		detail: fmt.Sprintf("%d sessions ended", n)})
	a.audit(r, u, "sessions_revoked", user, fmt.Sprintf("%d sessions", n))
	return n, nil
}
