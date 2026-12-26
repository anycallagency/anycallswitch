package api

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"anycall-switch/internal/store"
)

// The desktop and mobile apps sign in here with the customer's portal email and
// password and get a bearer token. Each sign-in is one row in app_sessions, with
// the device name the app sends; Admin › App Users reads the platform from it.

type appCtxKey int

const appSessionKey appCtxKey = 1

func (a *API) mobileLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if a.portalLim.blocked(ip) {
		fail(w, http.StatusTooManyRequests, "Too many attempts. Try again later.")
		return
	}
	var in struct {
		Identifier string `json:"identifier"`
		Email      string `json:"email"`
		Password   string `json:"password"`
		Device     string `json:"device"`
		AppVersion string `json:"app_version"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	login := strings.TrimSpace(in.Email)
	if login == "" {
		login = strings.TrimSpace(in.Identifier)
	}
	if login == "" || in.Password == "" {
		fail(w, http.StatusUnprocessableEntity, "Enter your email and password.")
		return
	}
	if a.portalLim.acctBlocked(login) {
		fail(w, http.StatusTooManyRequests, msgAcctPaused)
		return
	}
	var id int64
	var hash, name, status string
	var enabled bool
	err := a.DB.QueryRowContext(r.Context(), `SELECT id, name, portal_password_hash, portal_enabled, status FROM customers WHERE email=? AND email<>''`, login).
		Scan(&id, &name, &hash, &enabled, &status)
	if err != nil || hash == "" || !enabled || status != "active" || bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil {
		if err != nil || hash == "" {
			bcrypt.CompareHashAndPassword(a.dummyHash, []byte(in.Password))
		}
		a.portalLim.fail(ip)
		a.portalLim.acctFail(login)
		a.noteLogin(r, "app", 0, trimTo(login, 120), false)
		fail(w, http.StatusUnauthorized, "Email or password is incorrect.")
		return
	}
	a.portalLim.clear(ip)
	a.portalLim.acctClear(login)
	device := trimTo(strings.TrimSpace(in.Device), 80)
	days := 90
	if set, _ := store.Settings(r.Context(), a.DB); set["app_session_days"] != "" {
		if d, err := strconv.Atoi(set["app_session_days"]); err == nil && d > 0 && d <= 3650 {
			days = d
		}
	}
	expires := time.Now().UTC().AddDate(0, 0, days)
	token := newToken()
	platform := cliPlatform(device)
	if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO app_sessions (customer_id, token_hash, device, platform, app_version, ip, expires_at) VALUES (?,?,?,?,?,?,?)`,
		id, hashToken(token), device, platform, trimTo(strings.TrimSpace(in.AppVersion), 40), ip, expires); err != nil {
		serverError(w, err)
		return
	}
	a.noteLogin(r, "app", id, trimTo(login, 120), true)
	ok(w, map[string]any{"token": token, "token_type": "Bearer", "customer_id": id, "display_name": name, "platform": platform,
		"expires_at": expires})
}

// mobileGuard accepts "Authorization: Bearer <token>" from a signed-in app.
func (a *API) mobileGuard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !found || strings.TrimSpace(tok) == "" {
			fail(w, http.StatusUnauthorized, "Please sign in.")
			return
		}
		var sid, cust int64
		var seen time.Time
		err := a.DB.QueryRowContext(r.Context(), `SELECT s.id, s.customer_id, s.last_seen_at FROM app_sessions s JOIN customers c ON c.id=s.customer_id
			WHERE s.token_hash=? AND s.revoked_at IS NULL AND s.expires_at > UTC_TIMESTAMP() AND c.status='active' AND c.portal_enabled=1`,
			hashToken(strings.TrimSpace(tok))).Scan(&sid, &cust, &seen)
		if err != nil {
			fail(w, http.StatusUnauthorized, "Your session ended. Please sign in again.")
			return
		}
		if time.Since(seen) > time.Minute {
			a.DB.ExecContext(r.Context(), `UPDATE app_sessions SET last_seen_at=UTC_TIMESTAMP(), ip=? WHERE id=?`, clientIP(r), sid)
		}
		ctx := context.WithValue(context.WithValue(r.Context(), custKey, cust), appSessionKey, sid)
		next(w, r.WithContext(ctx))
	}
}

func (a *API) mobileLogout(w http.ResponseWriter, r *http.Request) {
	sid, _ := r.Context().Value(appSessionKey).(int64)
	a.DB.ExecContext(r.Context(), `UPDATE app_sessions SET revoked_at=UTC_TIMESTAMP() WHERE id=?`, sid)
	ok(w, map[string]bool{"ok": true})
}

// mobileMe is what the app needs after sign-in: the account, balance and the lines it can register.
func (a *API) mobileMe(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := portalCustomer(r)
	me, err := cliRow(ctx, a.DB, `SELECT c.id, c.name, c.email, c.company, c.billing, c.balance, c.credit_limit, c.currency, p.name AS plan
		FROM customers c LEFT JOIN rate_plans p ON p.id=c.rate_plan_id WHERE c.id=?`, id)
	if err != nil || me == nil {
		fail(w, http.StatusUnauthorized, "Please sign in.")
		return
	}
	lines, _ := cliRows(ctx, a.DB, `SELECT username, alias, secret, auth_type, callerid, status FROM sip_accounts WHERE customer_id=? ORDER BY username`, id)
	set, _ := store.Settings(ctx, a.DB)
	host := strings.TrimPrefix(strings.TrimPrefix(set["portal_url"], "https://"), "http://")
	if host == "" {
		host, _, _ = strings.Cut(r.Host, ":")
	}
	for _, l := range lines {
		if l["auth_type"] != "password" {
			delete(l, "secret")
		}
		l["server"], l["port"] = strings.TrimSuffix(host, "/"), 5060
	}
	me["lines"] = lines
	sid, _ := ctx.Value(appSessionKey).(int64)
	me["session"], _ = cliRow(ctx, a.DB, `SELECT device, platform, app_version, created_at, expires_at FROM app_sessions WHERE id=?`, sid)
	ok(w, me)
}

// mobileCalls is the portal call list for the signed-in app.
func (a *API) mobileCalls(w http.ResponseWriter, r *http.Request) { a.portalCalls(w, r) }

// ---------------------------------------------------------------- admin › app users

var appPlatforms = []struct{ Key, Label, Badge string }{
	{"windows", "Windows app", "WIN"}, {"ios", "iOS app", "iOS"}, {"android", "Android app", "AND"}, {"unknown", "Unknown client", "—"},
}

// appUsers: one row per customer per platform, plus one card per platform.
// "Devices" counts sign-ins that still hold a live token, not installs; a signed-out
// device still counts the person as a user of the app.
func (a *API) appUsers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sw, sa := custScope(r, "s.customer_id")
	list, err := cliRows(ctx, a.DB, `SELECT s.customer_id, c.name AS customer, c.email, c.status, c.balance, c.currency, p.name AS plan,
		s.platform, s.device, s.app_version, s.created_at, s.last_seen_at, s.revoked_at, s.expires_at,
		(s.revoked_at IS NULL AND s.expires_at > UTC_TIMESTAMP()) AS live
		FROM app_sessions s JOIN customers c ON c.id=s.customer_id LEFT JOIN rate_plans p ON p.id=c.rate_plan_id
		WHERE 1=1`+sw+` ORDER BY s.customer_id, s.id`, sa...)
	if err != nil {
		serverError(w, err)
		return
	}
	cards := map[string]map[string]any{}
	for _, p := range appPlatforms {
		cards[p.Key] = map[string]any{"key": p.Key, "label": p.Label, "badge": p.Badge, "users": 0, "devices": 0, "live": 0, "active_7d": 0}
	}
	week := time.Now().UTC().AddDate(0, 0, -7)
	byKey := map[string]map[string]any{}
	order := []string{}
	people := map[int64]bool{}
	for _, s := range list {
		plat, _ := s["platform"].(string)
		cust, _ := s["customer_id"].(int64)
		people[cust] = true
		k := fmt.Sprintf("%d|%s", cust, plat)
		card := cards[plat]
		card["devices"] = card["devices"].(int) + 1
		live := s["live"] == int64(1)
		if live {
			card["live"] = card["live"].(int) + 1
		}
		e, seen := byKey[k]
		if !seen {
			e = map[string]any{"customer_id": cust, "customer": s["customer"], "email": s["email"], "status": s["status"], "plan": s["plan"],
				"balance": s["balance"], "currency": s["currency"], "platform": plat, "client": s["device"], "app_version": s["app_version"],
				"devices": 0, "live_devices": 0, "first_seen": s["created_at"], "last_seen": s["last_seen_at"]}
			byKey[k] = e
			order = append(order, k)
			card["users"] = card["users"].(int) + 1
		}
		e["devices"] = e["devices"].(int) + 1
		if live {
			e["live_devices"] = e["live_devices"].(int) + 1
		}
		if v, _ := s["app_version"].(string); v != "" {
			e["app_version"] = v
		}
		if d, _ := s["device"].(string); d != "" {
			e["client"] = d
		}
		if t, ok := s["last_seen_at"].(time.Time); ok {
			if prev, _ := e["last_seen"].(time.Time); t.After(prev) {
				e["last_seen"] = t
			}
		}
	}
	rows := make([]map[string]any, 0, len(order))
	for _, k := range order {
		e := byKey[k]
		if t, _ := e["last_seen"].(time.Time); t.After(week) {
			c := cards[e["platform"].(string)]
			c["active_7d"] = c["active_7d"].(int) + 1
		}
		rows = append(rows, e)
	}
	// filters
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	// platform=windows,ios and signed_in=1,0 take several values (any of them matches)
	pkeys := make([]string, 0, len(appPlatforms))
	for _, p := range appPlatforms {
		pkeys = append(pkeys, p.Key)
	}
	plats, okk := sysMultiEnum(w, r.URL.Query(), "platform", "Platform", pkeys...)
	if !okk {
		return
	}
	signed, okk := sysMultiEnum(w, r.URL.Query(), "signed_in", "Signed in", "1", "0")
	if !okk {
		return
	}
	filtered := rows[:0:0]
	for _, e := range rows {
		if len(plats) > 0 && !sysHas(plats, fmt.Sprint(e["platform"])) {
			continue
		}
		live := e["live_devices"].(int) > 0
		if len(signed) == 1 && (signed[0] == "1") != live {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(fmt.Sprint(e["customer"], " ", e["email"], " ", e["client"])), q) {
			continue
		}
		filtered = append(filtered, e)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		ti, _ := filtered[i]["last_seen"].(time.Time)
		tj, _ := filtered[j]["last_seen"].(time.Time)
		return ti.After(tj)
	})
	cardList := make([]map[string]any, 0, len(appPlatforms))
	live := 0
	for _, p := range appPlatforms {
		cardList = append(cardList, cards[p.Key])
		live += cards[p.Key]["live"].(int)
	}
	ok(w, map[string]any{"cards": cardList, "rows": filtered,
		"totals": map[string]any{"people": len(people), "users": len(rows), "devices": len(list), "live": live}})
}

func (a *API) appUserDevices(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	if !a.ownsCustomer(r, id) {
		fail(w, http.StatusNotFound, "Customer not found.")
		return
	}
	rows, err := cliRows(r.Context(), a.DB, `SELECT id, device, platform, app_version, ip, created_at, last_seen_at, expires_at, revoked_at,
		(revoked_at IS NULL AND expires_at > UTC_TIMESTAMP()) AS live FROM app_sessions WHERE customer_id=? ORDER BY last_seen_at DESC LIMIT 200`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows})
}

// appUserSignOut ends a customer's app sign-ins: one device (session_id), one platform, or all.
func (a *API) appUserSignOut(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	if !a.ownsCustomer(r, id) {
		fail(w, http.StatusNotFound, "Customer not found.")
		return
	}
	var in struct {
		SessionID int64  `json:"session_id"`
		Platform  string `json:"platform"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	q, args := `UPDATE app_sessions SET revoked_at=UTC_TIMESTAMP() WHERE customer_id=? AND revoked_at IS NULL`, []any{id}
	if in.SessionID > 0 {
		q, args = q+" AND id=?", append(args, in.SessionID)
	}
	if in.Platform != "" {
		q, args = q+" AND platform=?", append(args, in.Platform)
	}
	res, err := a.DB.ExecContext(r.Context(), q, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	n, _ := res.RowsAffected()
	a.audit(r, currentUser(r), "app_sign_out", fmt.Sprintf("customer #%d", id), fmt.Sprintf("%d devices", n))
	ok(w, map[string]any{"ok": true, "signed_out": n})
}
