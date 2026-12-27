package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"anycall-switch/internal/text"
)

const (
	cookieName  = "acs_session"
	sessionTTL  = 12 * time.Hour
	maxFailures = 5
	// one account, any number of addresses: guessing spread over many IPs is paused too
	maxAcctFailures = 20
	failureWindow   = 15 * time.Minute
	minPasswordLen  = 10
)

// Screens are the permission keys. Every API route belongs to one.
var Screens = []string{"dashboard", "live", "dialer", "customers", "sip", "resellers", "carriers", "routes", "plans", "billing", "cdrs", "reports", "numbers", "ai", "messaging", "security", "stir", "support", "system", "settings", "staff"}

type adminUser struct {
	ID         int64             `json:"id"`
	Username   string            `json:"username"`
	Role       string            `json:"role"`
	RoleName   string            `json:"role_name"`
	MustChange bool              `json:"must_change_password"`
	OwnOnly    bool              `json:"own_customers_only"`
	HidePrices bool              `json:"hide_prices"`
	Perms      map[string]string `json:"permissions"`
	APIKey     bool              `json:"-"`
}

func (u *adminUser) can(screen, level string) bool {
	if screen == "" {
		return true
	}
	p := u.Perms[screen]
	if level == "view" {
		return p == "view" || p == "edit"
	}
	return p == "edit"
}

func builtinPerms(role string) map[string]string {
	p := map[string]string{}
	for _, s := range Screens {
		switch role {
		case "admin":
			p[s] = "edit"
		case "manager":
			p[s] = "edit"
			if s == "settings" {
				p[s] = "view"
			}
			if s == "staff" {
				p[s] = "none"
			}
		default: // support
			p[s] = "view"
			if s == "settings" || s == "staff" {
				p[s] = "none"
			}
		}
	}
	return p
}

type ctxKey int

const userKey ctxKey = 1

func currentUser(r *http.Request) *adminUser {
	u, _ := r.Context().Value(userKey).(*adminUser)
	return u
}

// limiter blocks an address after repeated failed logins.
type limiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

func (l *limiter) blocked(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cut := time.Now().Add(-failureWindow)
	keep := l.hits[ip][:0]
	for _, t := range l.hits[ip] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	if len(keep) == 0 {
		delete(l.hits, ip)
		return false
	}
	l.hits[ip] = keep
	return len(keep) >= maxFailures
}

func (l *limiter) fail(ip string) {
	l.mu.Lock()
	if len(l.hits) > 100000 { // a flood of addresses must not grow memory without end
		l.hits = map[string][]time.Time{}
	}
	l.hits[ip] = append(l.hits[ip], time.Now())
	l.mu.Unlock()
}

func acctKey(name string) string { return "acct:" + strings.ToLower(strings.TrimSpace(name)) }

// acctBlocked: this account had maxAcctFailures wrong passwords in failureWindow, from anywhere.
func (l *limiter) acctBlocked(name string) bool {
	if strings.TrimSpace(name) == "" {
		return false
	}
	l.blocked(acctKey(name)) // drops old entries
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.hits[acctKey(name)]) >= maxAcctFailures
}

func (l *limiter) acctFail(name string) {
	if strings.TrimSpace(name) != "" {
		l.fail(acctKey(name))
	}
}

func (l *limiter) acctClear(name string) { l.clear(acctKey(name)) }

const msgAcctPaused = "Too many wrong passwords for this account. Wait 15 minutes and try again."

func (l *limiter) clear(ip string) {
	l.mu.Lock()
	delete(l.hits, ip)
	l.mu.Unlock()
}

// trustProxy (ANYCALL_TRUST_PROXY=1, set by the installer when the panel sits behind nginx for HTTPS):
// a request that comes from this machine's own proxy carries the visitor's address in X-Real-IP and
// "https" in X-Forwarded-Proto. Both headers are believed only from a loopback peer, so nobody on the
// internet can pick their own address or fake HTTPS.
var trustProxy = os.Getenv("ANYCALL_TRUST_PROXY") == "1"

// SetTrustProxy is called at start-up with the setting from /etc/anycall-switch/anycall.env.
func SetTrustProxy(on bool) { trustProxy = trustProxy || on }

func fromLocalProxy(r *http.Request) bool {
	if !trustProxy {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func clientIP(r *http.Request) string {
	if fromLocalProxy(r) {
		if v := strings.TrimSpace(r.Header.Get("X-Real-IP")); net.ParseIP(v) != nil {
			return v
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// isHTTPS: the browser reached the panel over HTTPS, directly or through the local proxy.
func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || (fromLocalProxy(r) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"))
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func newToken() string {
	buf := make([]byte, 32)
	rand.Read(buf)
	return hex.EncodeToString(buf)
}

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if a.lim.blocked(ip) {
		fail(w, http.StatusTooManyRequests, "Too many failed sign-ins. Wait 15 minutes and try again.")
		return
	}
	var in struct{ Username, Password string }
	if !readJSON(w, r, &in) {
		return
	}
	if a.lim.acctBlocked(in.Username) {
		fail(w, http.StatusTooManyRequests, msgAcctPaused)
		return
	}
	var id int64
	var hash, status string
	err := a.DB.QueryRowContext(r.Context(), `SELECT id, password_hash, status FROM admin_users WHERE username=?`, strings.TrimSpace(in.Username)).
		Scan(&id, &hash, &status)
	if err != nil || status != "active" || bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil {
		if err == sql.ErrNoRows {
			bcrypt.CompareHashAndPassword(a.dummyHash, []byte(in.Password)) // same timing for unknown names
		}
		a.lim.fail(ip)
		a.lim.acctFail(in.Username)
		a.audit(r, nil, "login_failed", in.Username, "")
		a.noteLogin(r, "staff", 0, in.Username, false)
		fail(w, http.StatusUnauthorized, "Wrong username or password.")
		return
	}
	a.lim.clear(ip)
	a.lim.acctClear(in.Username)
	token := newToken()
	if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO sessions (token_hash, user_id, ip, expires_at) VALUES (?, ?, ?, ?)`,
		hashToken(token), id, ip, time.Now().UTC().Add(sessionTTL)); err != nil {
		serverError(w, err)
		return
	}
	a.DB.ExecContext(r.Context(), `UPDATE admin_users SET last_login_at=UTC_TIMESTAMP() WHERE id=?`, id)
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true,
		Secure: isHTTPS(r), SameSite: http.SameSiteStrictMode, MaxAge: int(sessionTTL.Seconds())})
	u, _ := a.loadStaff(r.Context(), "a.id=?", id)
	a.audit(r, u, "login", u.Username, "")
	a.noteLogin(r, "staff", id, u.Username, true)
	ok(w, u)
}

// loadStaff reads a staff member with the permissions of their role.
func (a *API) loadStaff(ctx context.Context, where string, arg any) (*adminUser, string) {
	var u adminUser
	var status string
	var roleName, perms sql.NullString
	var hide sql.NullBool
	err := a.DB.QueryRowContext(ctx, `SELECT a.id, a.username, a.role, a.must_change_password, a.own_customers_only, a.status,
			r.name, r.permissions, r.hide_prices
		FROM admin_users a LEFT JOIN staff_roles r ON r.id=a.role_id WHERE `+where, arg).
		Scan(&u.ID, &u.Username, &u.Role, &u.MustChange, &u.OwnOnly, &status, &roleName, &perms, &hide)
	if err != nil {
		return nil, ""
	}
	u.Perms = builtinPerms(u.Role)
	u.RoleName = u.Role
	if roleName.Valid && u.Role != "admin" {
		u.RoleName = roleName.String
		custom := map[string]string{}
		json.Unmarshal([]byte(perms.String), &custom)
		for _, s := range Screens {
			p := custom[s]
			if p != "view" && p != "edit" {
				p = "none"
			}
			if s == "staff" {
				p = "none" // only admins manage staff
			}
			u.Perms[s] = p
		}
		u.HidePrices = hide.Bool
	}
	if u.Role == "admin" {
		u.OwnOnly = false
	}
	return &u, status
}

func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		a.DB.ExecContext(r.Context(), `DELETE FROM sessions WHERE token_hash=?`, hashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	ok(w, map[string]bool{"ok": true})
}

func (a *API) me(w http.ResponseWriter, r *http.Request) { ok(w, currentUser(r)) }

func (a *API) changePassword(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if u.APIKey {
		fail(w, http.StatusForbidden, "API keys have no password.")
		return
	}
	var in struct{ Current, New string }
	if !readJSON(w, r, &in) {
		return
	}
	var hash string
	a.DB.QueryRowContext(r.Context(), `SELECT password_hash FROM admin_users WHERE id=?`, u.ID).Scan(&hash)
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Current)) != nil {
		fail(w, http.StatusBadRequest, "Your current password is not right.")
		return
	}
	if len(in.New) < minPasswordLen {
		fail(w, http.StatusBadRequest, "Use at least 10 characters for the new password.")
		return
	}
	if in.New == in.Current || strings.EqualFold(in.New, "anycallagency") {
		fail(w, http.StatusBadRequest, "Choose a password different from the current one.")
		return
	}
	nh, err := bcrypt.GenerateFromPassword([]byte(in.New), 12)
	if err != nil {
		serverError(w, err)
		return
	}
	a.DB.ExecContext(r.Context(), `UPDATE admin_users SET password_hash=?, must_change_password=0 WHERE id=?`, string(nh), u.ID)
	// sign out every other session of this admin
	if c, err := r.Cookie(cookieName); err == nil {
		a.DB.ExecContext(r.Context(), `DELETE FROM sessions WHERE user_id=? AND token_hash<>?`, u.ID, hashToken(c.Value))
	}
	a.audit(r, u, "password_changed", u.Username, "")
	ok(w, map[string]bool{"ok": true})
}

// apiKeyUser checks "Authorization: Bearer <key id>.<secret>".
func (a *API) apiKeyUser(r *http.Request) (*adminUser, string) {
	h := r.Header.Get("Authorization")
	tok, found := strings.CutPrefix(h, "Bearer ")
	if !found {
		return nil, "Please sign in."
	}
	keyID, secret, okCut := strings.Cut(strings.TrimSpace(tok), ".")
	if !okCut {
		return nil, "Bad API key."
	}
	var id int64
	var name, hash, access, ips, status string
	err := a.DB.QueryRowContext(r.Context(), `SELECT id, name, secret_hash, access, allowed_ips, status FROM api_keys WHERE key_id=?`, keyID).
		Scan(&id, &name, &hash, &access, &ips, &status)
	if err != nil || status != "active" || subtle.ConstantTimeCompare([]byte(hash), []byte(hashToken(secret))) != 1 {
		a.lim.fail(clientIP(r))
		return nil, "Bad API key."
	}
	if strings.TrimSpace(ips) != "" && !ipAllowed(clientIP(r), ips) {
		return nil, "This API key cannot be used from your address."
	}
	a.DB.ExecContext(r.Context(), `UPDATE api_keys SET last_used_at=UTC_TIMESTAMP() WHERE id=?`, id)
	u := &adminUser{ID: 0, Username: "api:" + name, Role: "api", RoleName: "API key (" + access + ")", APIKey: true, Perms: map[string]string{}}
	for _, s := range Screens {
		u.Perms[s] = "view"
		if access == "write" {
			u.Perms[s] = "edit"
		}
		if s == "staff" {
			u.Perms[s] = "none"
		}
		if s == "settings" {
			u.Perms[s] = "view"
		}
	}
	return u, ""
}

func ipAllowed(ip, list string) bool {
	addr := net.ParseIP(ip)
	for _, p := range strings.Split(list, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if strings.Contains(p, "/") {
			if _, n, err := net.ParseCIDR(p); err == nil && addr != nil && n.Contains(addr) {
				return true
			}
		} else if p == ip {
			return true
		}
	}
	return false
}

// guard signs the request in (session cookie or API key) and checks the screen permission:
// reading needs "view", any change needs "edit".
func (a *API) guard(screen string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var u *adminUser
		if c, err := r.Cookie(cookieName); err == nil {
			var status string
			u, status = a.loadStaff(r.Context(), "a.id=(SELECT user_id FROM sessions WHERE token_hash=? AND expires_at > UTC_TIMESTAMP())", hashToken(c.Value))
			if u == nil || status != "active" {
				fail(w, http.StatusUnauthorized, "Your session ended. Please sign in again.")
				return
			}
			// "Last active" on Account Security; written at most every 5 minutes per session
			a.DB.ExecContext(r.Context(), `UPDATE sec_sessions SET last_seen_at=UTC_TIMESTAMP(), ip_address=?
				WHERE token_hash=? AND actor_type='admin' AND revoked_at IS NULL AND last_seen_at < UTC_TIMESTAMP() - INTERVAL 5 MINUTE`,
				trimTo(clientIP(r), 64), hashToken(c.Value))
		} else if r.Header.Get("Authorization") != "" {
			if a.lim.blocked(clientIP(r)) {
				fail(w, http.StatusTooManyRequests, "Too many failed attempts. Wait 15 minutes.")
				return
			}
			var msg string
			if u, msg = a.apiKeyUser(r); u == nil {
				fail(w, http.StatusUnauthorized, msg)
				return
			}
		} else {
			fail(w, http.StatusUnauthorized, "Please sign in.")
			return
		}
		path := r.URL.Path
		if u.MustChange && path != "/api/me" && path != "/api/password" && path != "/api/logout" {
			fail(w, http.StatusForbidden, "password_change_required")
			return
		}
		level := "view"
		if r.Method != http.MethodGet && path != "/api/ivrs/simulate" { // the simulator only reads
			level = "edit"
		}
		if !u.can(screen, level) {
			if level == "edit" && u.can(screen, "view") {
				fail(w, http.StatusForbidden, "Your role can view this but not change it.")
			} else {
				fail(w, http.StatusForbidden, "Your role cannot open this.")
			}
			return
		}
		if r.Method != http.MethodGet {
			// JSON-only writes plus SameSite=Strict cookies block cross-site form posts
			ct := r.Header.Get("Content-Type")
			upload := strings.HasSuffix(path, "/receipt") && (strings.HasPrefix(ct, "image/") || strings.HasPrefix(ct, "application/pdf"))
			if r.ContentLength != 0 && !upload && !strings.HasPrefix(ct, "application/json") && !strings.HasPrefix(ct, "text/csv") {
				fail(w, http.StatusUnsupportedMediaType, "Send JSON.")
				return
			}
		}
		next(w, r.WithContext(context.WithValue(r.Context(), userKey, u)))
	}
}

func (a *API) audit(r *http.Request, u *adminUser, action, target, detail string) {
	var uid sql.NullInt64
	name := ""
	if u != nil {
		uid = sql.NullInt64{Int64: u.ID, Valid: u.ID > 0}
		name = u.Username
	}
	target = text.Cut(target, 128)
	a.DB.ExecContext(context.Background(), `INSERT INTO audit_log (user_id, username, action, target, detail, ip) VALUES (?,?,?,?,?,?)`,
		uid, name, action, target, detail, clientIP(r))
}
