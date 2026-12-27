package api

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"anycall-switch/internal/currency"
	"anycall-switch/internal/store"
)

// Customer self sign-up on the portal.
//
// Off by default. Settings → Customer portal → "Customers can create an account" turns it on, and
// "Plan for new sign-ups" picks the rate plan they start on (0: none, staff give one later).
// /api/brand says signup:true|false, so the sign-in page shows the "Create account" tab only when on.
// A new account is an ordinary prepaid customer with the portal switched on: it gets the plan's
// starting credit, and the signup bonus job (Promotions) pays its bonus like for any new customer.
// It has no SIP account yet: the customer makes one in the portal.
// The form asks what Any Call's sign-up asks: username, email, password twice, then full name, company,
// phone, country, Telegram and WhatsApp (required unless the owner says otherwise) and a plan.
// The customer signs in with the email or the username.

func init() {
	settingKeys["portal_signup"] = "bool"
	settingDefaults["portal_signup"] = "0"
	settingKeys["portal_signup_plan"] = "int0"
	settingDefaults["portal_signup_plan"] = "0"
	settingKeys["portal_signup_contacts"] = "str" // required | optional | off (Telegram and WhatsApp)
	settingDefaults["portal_signup_contacts"] = "required"
}

// signupLim: at most maxFailures new accounts per address in failureWindow, counted on every try.
var signupLim = &limiter{hits: map[string][]time.Time{}}

func signupOn(set map[string]string) bool { return set["portal_signup"] == "1" }

var (
	reSignupUser = regexp.MustCompile(`^[A-Za-z0-9_]{4,32}$`)
	reSignupTG   = regexp.MustCompile(`^[A-Za-z0-9_]{3,64}$`)
	reSignupWA   = regexp.MustCompile(`^[0-9+][0-9 ()\-]{4,31}$`)
)

// signupContacts: Telegram and WhatsApp on the sign-up form are "required" (as on Any Call), "optional" or "off".
func signupContacts(set map[string]string) string {
	switch set["portal_signup_contacts"] {
	case "optional", "off":
		return set["portal_signup_contacts"]
	}
	return "required"
}

type signupPlan struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Note string `json:"note"`
}

// signupPlans: what a new customer may pick. The plan set for new sign-ups comes first and is the default;
// after it the plans published for customers ("Plans customers can see") that have at least one active rate.
func (a *API) signupPlans(ctx context.Context, set map[string]string) []signupPlan {
	out := []signupPlan{}
	seen := map[int64]bool{}
	if pid := clampInt(set["portal_signup_plan"], 0, 0, 1<<30); pid > 0 {
		var p signupPlan
		if a.DB.QueryRowContext(ctx, `SELECT id, name FROM rate_plans WHERE id=?`, pid).Scan(&p.ID, &p.Name) == nil {
			out = append(out, p)
			seen[p.ID] = true
		}
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT p.id, p.name, pp.note FROM portal_plans pp JOIN rate_plans p ON p.id=pp.plan_id
		WHERE EXISTS (SELECT 1 FROM rates r WHERE r.plan_id=p.id AND r.status='active') ORDER BY pp.sort, p.name`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var p signupPlan
		if rows.Scan(&p.ID, &p.Name, &p.Note) == nil && !seen[p.ID] {
			out = append(out, p)
			seen[p.ID] = true
		}
	}
	return out
}

// portalSignupForm: what the Create account form needs before anyone signs in.
func (a *API) portalSignupForm(w http.ResponseWriter, r *http.Request) {
	set, err := store.Settings(r.Context(), a.DB)
	if err != nil {
		serverError(w, err)
		return
	}
	if !signupOn(set) {
		ok(w, map[string]any{"open": false})
		return
	}
	ok(w, map[string]any{"open": true, "contacts": signupContacts(set), "plans": a.signupPlans(r.Context(), set), "min_password": minPasswordLen})
}

// portalSignupUsername answers whether a username is free. Only usernames: there is no email probe.
func (a *API) portalSignupUsername(w http.ResponseWriter, r *http.Request) {
	set, _ := store.Settings(r.Context(), a.DB)
	u := strings.TrimSpace(r.URL.Query().Get("u"))
	if set == nil || !signupOn(set) || !reSignupUser.MatchString(u) {
		ok(w, map[string]any{"available": nil})
		return
	}
	var n int
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM customers WHERE username=?`, u).Scan(&n)
	ok(w, map[string]any{"available": n == 0})
}

func (a *API) portalSignup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	set, err := store.Settings(ctx, a.DB)
	if err != nil {
		serverError(w, err)
		return
	}
	if !signupOn(set) {
		fail(w, http.StatusForbidden, "New accounts are not open here. Ask your provider for an account.")
		return
	}
	ip := clientIP(r)
	if signupLim.blocked(ip) {
		fail(w, http.StatusTooManyRequests, "Too many new accounts from this address. Wait 15 minutes and try again.")
		return
	}
	var in struct {
		Username, Email, Password, PasswordConfirm, Name, Company, Phone, Country, Telegram, Whatsapp string
		PlanID                                                                                        int64
	}
	if !readJSON(w, r, &in) {
		return
	}
	signupLim.fail(ip)
	bad := func(msg string) { fail(w, http.StatusBadRequest, msg) }
	username := strings.TrimSpace(in.Username)
	if !reSignupUser.MatchString(username) {
		bad("Choose a username of 4 to 32 letters, digits or _.")
		return
	}
	m, err := mail.ParseAddress(strings.TrimSpace(in.Email))
	if err != nil || m.Name != "" || len(m.Address) > 160 || !strings.Contains(m.Address[strings.LastIndex(m.Address, "@")+1:], ".") {
		bad("Enter a valid email address, like you@example.com.")
		return
	}
	email := strings.ToLower(m.Address)
	if len(in.Password) < minPasswordLen || len(in.Password) > 200 {
		bad("Choose a password of at least 10 characters.")
		return
	}
	if in.PasswordConfirm != "" && in.PasswordConfirm != in.Password {
		bad("The two passwords are different.")
		return
	}
	if strings.EqualFold(in.Password, email) || strings.EqualFold(in.Password, username) {
		bad("Choose a password that is not your email or username.")
		return
	}
	name, company := strings.Join(strings.Fields(in.Name), " "), strings.Join(strings.Fields(in.Company), " ")
	if utf8.RuneCountInString(name) < 2 || utf8.RuneCountInString(name) > 100 {
		bad("Enter your full name (2 to 100 characters).")
		return
	}
	phone, country := strings.TrimSpace(in.Phone), strings.TrimSpace(in.Country)
	if utf8.RuneCountInString(company) > 160 || len(phone) > 40 || utf8.RuneCountInString(country) > 80 {
		bad("The company, phone or country is too long.")
		return
	}
	if phone != "" && !reSignupWA.MatchString(phone) {
		bad("Enter the phone number with digits only, like 1 555 000 0000.")
		return
	}
	tg, wa := strings.TrimPrefix(strings.TrimSpace(in.Telegram), "@"), strings.TrimSpace(in.Whatsapp)
	switch mode := signupContacts(set); mode {
	case "off":
		tg, wa = "", ""
	default:
		if mode == "required" && (tg == "" || wa == "") {
			bad("Enter your Telegram username and your WhatsApp number. They are how we reach you.")
			return
		}
		if tg != "" && !reSignupTG.MatchString(tg) {
			bad("Enter your Telegram username, like @yourname.")
			return
		}
		if wa != "" && !reSignupWA.MatchString(wa) {
			bad("Enter your WhatsApp number with the country code, like 1 555 000 0000.")
			return
		}
	}
	if tg != "" {
		tg = "@" + tg
	}
	var plan any
	plans := a.signupPlans(ctx, set)
	for _, p := range plans {
		if p.ID == in.PlanID {
			plan = p.ID
		}
	}
	if plan == nil && len(plans) > 0 {
		if in.PlanID != 0 {
			bad("That plan cannot be chosen. Pick one from the list.")
			return
		}
		plan = plans[0].ID
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		serverError(w, err)
		return
	}
	id, msg, err := a.signupInsert(ctx, signupRow{name, username, company, email, phone, country, tg, wa, string(hash), plan})
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		fail(w, http.StatusConflict, msg)
		return
	}
	a.startingCredit(ctx, id)
	a.audit(r, nil, "portal_signup", trimTo(email, 120), fmt.Sprintf("customer %d, username %s", id, username))
	a.sysEvent(ctx, "info", "customers", fmt.Sprintf("New customer signed up on the portal: customer #%d", id))
	if err := a.portalStartSession(w, r, id); err != nil {
		serverError(w, err)
		return
	}
	a.noteLogin(r, "customer", id, trimTo(email, 120), true)
	a.portalMe(w, r.WithContext(context.WithValue(ctx, custKey, id)))
}

type signupRow struct {
	name, username, company, email, phone, country, telegram, whatsapp, hash string
	plan                                                                     any
}

// signupInsert creates the customer under a lock, so two sign-ups with one email cannot both pass.
// A name already used by another customer gets a number added, as bulk create does.
func (a *API) signupInsert(ctx context.Context, in signupRow) (int64, string, error) {
	conn, err := a.DB.Conn(ctx)
	if err != nil {
		return 0, "", err
	}
	defer conn.Close()
	var got sql.NullInt64
	if err := conn.QueryRowContext(ctx, `SELECT GET_LOCK('acs_portal_signup', 10)`).Scan(&got); err != nil || got.Int64 != 1 {
		return 0, "", fmt.Errorf("signup lock: %v", err)
	}
	defer conn.ExecContext(context.Background(), `SELECT RELEASE_LOCK('acs_portal_signup')`)
	var n int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM customers WHERE username=?`, in.username).Scan(&n); err != nil {
		return 0, "", err
	}
	if n > 0 {
		return 0, "That username is taken. Choose another.", nil
	}
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM customers WHERE email=?`, in.email).Scan(&n); err != nil {
		return 0, "", err
	}
	if n > 0 {
		return 0, "An account with this email already exists. Sign in instead.", nil
	}
	name := in.name
	use := name
	for i := 2; i < 1000; i++ {
		if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM customers WHERE name=?`, use).Scan(&n); err != nil {
			return 0, "", err
		}
		if n == 0 {
			break
		}
		use = fmt.Sprintf("%s %d", name, i)
	}
	res, err := conn.ExecContext(ctx, `INSERT INTO customers (name, username, email, company, phone, country, telegram, whatsapp,
			billing, currency, rate_plan_id, status, portal_enabled, portal_password_hash)
		VALUES (?,?,?,?,?,?,?,?,'prepaid',?,?,'active',1,?)`, use, in.username, in.email, in.company, in.phone, in.country, in.telegram, in.whatsapp, currency.Code(), in.plan, in.hash)
	if err != nil {
		return 0, "", err
	}
	id, err := res.LastInsertId()
	return id, "", err
}

// portalStartSession signs the customer in: a new session row and its cookie.
func (a *API) portalStartSession(w http.ResponseWriter, r *http.Request, id int64) error {
	token, agent := newToken(), r.UserAgent()
	if strings.HasPrefix(agent, staffAgent) { // only portalLoginAs makes staff sessions
		agent = "Browser " + agent
	}
	if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO portal_sessions (token_hash, customer_id, ip, user_agent, last_seen, expires_at) VALUES (?,?,?,?,UTC_TIMESTAMP(),?)`,
		hashToken(token), id, clientIP(r), trimTo(agent, 200), time.Now().UTC().Add(sessionTTL)); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: portalCookie, Value: token, Path: "/", HttpOnly: true, Secure: isHTTPS(r),
		SameSite: http.SameSiteStrictMode, MaxAge: int(sessionTTL.Seconds())})
	return nil
}
