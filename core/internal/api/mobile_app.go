package api

// The Any Call app (Android, iPhone, Windows) signed in to THIS Switch.
//
// The app speaks the bearer-token API it already uses with anycallagency.org:
// /api/mobile/<name>.php, the same paths, fields, status codes and error shape
// ({"error": "...", "code": "..."}). Here every answer comes from this Switch's
// own customers and rules: the portal sign-in rules and login limiter, the
// portal's balance, plans, numbers, eSIM, SMS and AI. This server never calls,
// proxies to or shares a token with any other server, and answers only for its
// own customers.
//
// Sign-ins are rows of app_sessions (random token, kept only as its sha256), so
// Admin > App Users lists them and can sign them out. A reseller's client is
// refused, as on the Any Call app API: those accounts belong to their reseller.
// Never returned: carrier or supplier names, our cost or buy rates.
//
// Files: mobile_app.go (sign-in, account, calls, money, numbers, discovery),
// mobile_app_store.go (eSIM, SMS), mobile_app_ai.go (ai.php, ai-portal.php).

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"anycall-switch/internal/lerg"
	"anycall-switch/internal/messaging"
	"anycall-switch/internal/money"
	"anycall-switch/internal/rating"
	"anycall-switch/internal/store"
)

type mbCtxKey int

const mbAuthKey mbCtxKey = 1

// mbAuth is the signed-in app: its session row and customer.
type mbAuth struct {
	SID    int64
	Cust   int64
	Device string
}

type mbHandler func(w http.ResponseWriter, r *http.Request, au mbAuth)

func (a *API) mobileAppRoutes(mux *http.ServeMux) {
	// Every method is routed to the handler, which answers a wrong one with the app's JSON 405.
	// (A pattern without a method would clash with the panel's "GET /api/".)
	pub := func(path string, h http.HandlerFunc) {
		for _, m := range []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
			mux.HandleFunc(m+" /api/mobile/"+path, h)
		}
	}
	auth := func(path string, methods []string, h mbHandler) { pub(path, a.mbGuard(methods, h)) }
	get, post, both := []string{"GET"}, []string{"POST"}, []string{"GET", "POST"}

	pub("login.php", a.mbLogin)
	pub("logout.php", a.mbLogout)
	pub("rate.php", a.mbRate)
	pub("version.php", a.mbVersion)
	pub("server.php", a.mbServer)
	pub("connect-qr.svg", a.mbConnectQR)
	auth("me.php", get, a.mbMe)
	auth("calls.php", get, a.mbCalls)
	auth("lines.php", get, a.mbLines)
	auth("transactions.php", get, a.mbTransactions)
	auth("live-calls.php", get, a.mbLiveCalls)
	auth("numbers.php", both, a.mbNumbers)
	auth("number-store.php", both, a.mbNumberStore)
	auth("plan.php", both, a.mbPlan)
	auth("topup.php", both, a.mbTopup)
	auth("account.php", both, a.mbAccount)
	auth("account-delete.php", both, a.mbAccountDelete)
	auth("callerid.php", both, a.mbCallerID)
	auth("push-register.php", []string{"POST", "DELETE"}, a.mbPushRegister)
	auth("call-diag.php", post, a.mbCallDiag)
	auth("esim.php", both, a.mbEsim)
	auth("sms.php", both, a.mbSMS)
	auth("ai.php", get, a.mbAI)
	auth("ai-portal.php", both, a.mbAIPortal)
	// Any Call services this server does not run: the app is told so in the shape it knows.
	auth("vnum.php", both, a.mbVnum)
	auth("subscription.php", both, a.mbNotOffered("Subscriptions"))
	auth("audio.php", both, a.mbAudio)
}

// ---------------------------------------------------------------- replies

func mbJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
}

func mbFail(w http.ResponseWriter, status int, msg, code string) {
	body := map[string]any{"error": msg}
	if code != "" {
		body["code"] = code
	}
	mbJSON(w, status, body)
}

func mbMethod(w http.ResponseWriter, r *http.Request, allowed ...string) bool {
	for _, m := range allowed {
		if r.Method == m {
			return true
		}
	}
	w.Header().Set("Allow", strings.Join(allowed, ", "))
	mbFail(w, http.StatusMethodNotAllowed, "Method not allowed.", "")
	return false
}

// mbBody reads a JSON object; anything else is an empty object, as on the Any Call app API.
func mbBody(r *http.Request) map[string]any {
	out := map[string]any{}
	b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if len(b) > 0 {
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber()
		if d.Decode(&out) != nil || out == nil {
			out = map[string]any{}
		}
	}
	return out
}

func mbStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		switch v := m[k].(type) {
		case string:
			return v
		case json.Number:
			return v.String()
		case bool:
			if v {
				return "1"
			}
			return "0"
		}
	}
	return ""
}

func mbInt(m map[string]any, keys ...string) int64 {
	s := mbStr(m, keys...)
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return int64(f)
	}
	return 0
}

func mbTruthy(m map[string]any, key string) bool {
	switch v := m[key].(type) {
	case bool:
		return v
	case json.Number:
		return v.String() != "0"
	case string:
		return v != "" && v != "0" && v != "false"
	}
	return false
}

// mbMoney is money for the app: a plain decimal string with 4 places.
func mbMoney(v any) string {
	var m money.Micro
	switch x := v.(type) {
	case money.Micro:
		m = x
	case nil:
		m = 0
	default:
		m, _ = money.Parse(orZero(strings.TrimSpace(fmt.Sprint(x))))
	}
	neg := m < 0
	if neg {
		m = -m
	}
	q := int64(math.Round(float64(m) / 100)) // ten-thousandths
	s := fmt.Sprintf("%d.%04d", q/10000, q%10000)
	if neg && q != 0 {
		s = "-" + s
	}
	return s
}

func mbMoneyOrNil(v any) any {
	if v == nil {
		return nil
	}
	return mbMoney(v)
}

// mbTime is a time as the app has always had it: "2006-01-02 15:04:05", or null.
func mbTime(v any) any {
	switch t := v.(type) {
	case time.Time:
		if t.IsZero() {
			return nil
		}
		return t.Format("2006-01-02 15:04:05")
	case sql.NullTime:
		if !t.Valid {
			return nil
		}
		return t.Time.Format("2006-01-02 15:04:05")
	case string:
		if t == "" {
			return nil
		}
		return t
	case []byte:
		return string(t)
	}
	return nil
}

func mbI(v any) int64 { return asI64(v) }

// ---------------------------------------------------------------- sign-in

var reMbToken = regexp.MustCompile(`^acs_[a-f0-9]{64}$`)

// mbToken is the bearer token from the request. Some proxies hide Authorization, so X-Auth-Token also works.
func mbToken(r *http.Request) string {
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		if t := strings.ToLower(strings.TrimSpace(h[7:])); reMbToken.MatchString(t) {
			return t
		}
	}
	if t := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Auth-Token"))); reMbToken.MatchString(t) {
		return t
	}
	return ""
}

// mbAuthOptional resolves the token to its live sign-in: the customer must still be
// active with the portal sign-in on, and must not be a reseller's client.
func (a *API) mbAuthOptional(r *http.Request) (mbAuth, bool) {
	tok := mbToken(r)
	if tok == "" {
		return mbAuth{}, false
	}
	var au mbAuth
	var seen time.Time
	err := a.DB.QueryRowContext(r.Context(), `SELECT s.id, s.customer_id, s.device, s.last_seen_at FROM app_sessions s JOIN customers c ON c.id=s.customer_id
		WHERE s.token_hash=? AND s.revoked_at IS NULL AND s.expires_at > UTC_TIMESTAMP()
			AND c.status='active' AND c.portal_enabled=1 AND c.reseller_id IS NULL`, hashToken(tok)).Scan(&au.SID, &au.Cust, &au.Device, &seen)
	if err != nil {
		return mbAuth{}, false
	}
	ver := trimTo(strings.TrimSpace(r.Header.Get("X-App-Version")), 40)
	if time.Since(seen) > time.Minute || ver != "" {
		a.DB.ExecContext(r.Context(), `UPDATE app_sessions SET last_seen_at=UTC_TIMESTAMP(), ip=?, app_version=IF(?<>'', ?, app_version) WHERE id=?`,
			trimTo(clientIP(r), 45), ver, ver, au.SID)
	}
	return au, true
}

// mbGuard checks the method first (405), then the token (401), then runs h as that customer.
func (a *API) mbGuard(methods []string, h mbHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !mbMethod(w, r, methods...) {
			return
		}
		au, found := a.mbAuthOptional(r)
		if !found {
			mbFail(w, http.StatusUnauthorized, "Please sign in again.", "TOKEN_INVALID")
			return
		}
		ctx := context.WithValue(context.WithValue(r.Context(), custKey, au.Cust), mbAuthKey, au)
		h(w, r.WithContext(ctx), au)
	}
}

func (a *API) mbLogin(w http.ResponseWriter, r *http.Request) {
	if !mbMethod(w, r, "POST") {
		return
	}
	ip := clientIP(r)
	d := mbBody(r)
	login := strings.TrimSpace(mbStr(d, "identifier"))
	if login == "" {
		login = strings.TrimSpace(mbStr(d, "email"))
	}
	password := mbStr(d, "password")
	// A blank device is the Android app: its Kotlin default is left out of the JSON.
	device := trimTo(strings.TrimSpace(mbStr(d, "device")), 80)
	if device == "" {
		device = "Android"
	}
	if a.portalLim.blocked(ip) {
		a.noteLogin(r, "app", 0, trimTo(login, 120), false)
		mbJSON(w, http.StatusTooManyRequests, map[string]any{"error": "Too many attempts. Try again later.", "code": "RATE_LIMITED",
			"retryAfterSeconds": int(failureWindow.Seconds())})
		return
	}
	if login == "" || password == "" {
		mbFail(w, http.StatusUnprocessableEntity, "Enter your email and password.", "MISSING_FIELDS")
		return
	}
	var id int64
	var name, hash, status string
	var enabled bool
	var reseller sql.NullInt64
	err := a.DB.QueryRowContext(r.Context(), `SELECT id, name, portal_password_hash, portal_enabled, status, reseller_id FROM customers WHERE email=? AND email<>''`, login).
		Scan(&id, &name, &hash, &enabled, &status, &reseller)
	// One answer for every refusal, so the endpoint cannot be used to find accounts.
	if err != nil || hash == "" || !enabled || status != "active" || reseller.Valid || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		if err != nil || hash == "" {
			bcrypt.CompareHashAndPassword(a.dummyHash, []byte(password))
		}
		a.portalLim.fail(ip)
		a.noteLogin(r, "app", 0, trimTo(login, 120), false)
		mbFail(w, http.StatusUnauthorized, "Email or password is incorrect.", "BAD_CREDENTIALS")
		return
	}
	a.portalLim.clear(ip)
	days := 90
	if set, _ := store.Settings(r.Context(), a.DB); set["app_session_days"] != "" {
		if n, err := strconv.Atoi(set["app_session_days"]); err == nil && n > 0 && n <= 3650 {
			days = n
		}
	}
	token := "acs_" + newToken()
	if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO app_sessions (customer_id, token_hash, device, platform, app_version, ip, expires_at) VALUES (?,?,?,?,?,?,?)`,
		id, hashToken(token), device, cliPlatform(device), trimTo(strings.TrimSpace(r.Header.Get("X-App-Version")), 40), trimTo(ip, 45),
		time.Now().UTC().AddDate(0, 0, days)); err != nil {
		mbServerError(w, err)
		return
	}
	a.noteLogin(r, "app", id, trimTo(login, 120), true)
	mbJSON(w, http.StatusOK, map[string]any{"token": token, "customerId": id, "displayName": strings.TrimSpace(name)})
}

func mbServerError(w http.ResponseWriter, err error) {
	if err != nil {
		log.Printf("mobile api error: %v", err)
	}
	mbFail(w, http.StatusInternalServerError, "That did not work. Please try again.", "SERVER")
}

// mbLogout signs this device out (idempotent) and stops its pushes.
func (a *API) mbLogout(w http.ResponseWriter, r *http.Request) {
	if !mbMethod(w, r, "POST") {
		return
	}
	if au, found := a.mbAuthOptional(r); found {
		a.DB.ExecContext(r.Context(), `UPDATE app_sessions SET revoked_at=UTC_TIMESTAMP() WHERE id=? AND revoked_at IS NULL`, au.SID)
		a.DB.ExecContext(r.Context(), `UPDATE app_push_tokens SET disabled_at=UTC_TIMESTAMP() WHERE session_id=? AND disabled_at IS NULL`, au.SID)
	}
	mbJSON(w, http.StatusOK, map[string]any{"signedOut": true})
}

// ---------------------------------------------------------------- account, balance

func (a *API) mbMe(w http.ResponseWriter, r *http.Request, au mbAuth) {
	acc, err := a.portalAccount(r.Context(), au.Cust)
	if err != nil {
		mbFail(w, http.StatusUnauthorized, "Please sign in again.", "TOKEN_INVALID")
		return
	}
	cur := acc.Currency
	if cur == "" {
		cur = "USD"
	}
	// available: what new calls may spend, by this Switch's rule (the balance, plus the credit limit on postpaid)
	mbJSON(w, http.StatusOK, map[string]any{"customerId": au.Cust, "displayName": acc.Name, "email": acc.Email,
		"planName": strings.TrimSpace(acc.Plan.String), "currency": cur, "balance": mbMoney(acc.Balance),
		"creditLimit": mbMoney(acc.Credit), "reserved": mbMoney(0), "available": mbMoney(acc.available())})
}

var mbDirections = map[string]string{"in": "inbound", "out": "outbound", "inbound": "inbound", "outbound": "outbound"}

func (a *API) mbCalls(w http.ResponseWriter, r *http.Request, au mbAuth) {
	q := r.URL.Query()
	size := clampInt(q.Get("page_size"), 50, 1, 100)
	page := clampInt(q.Get("page"), 1, 1, 1<<20)
	ctx := r.Context()
	var total int64
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM cdrs WHERE customer_id=?`, au.Cust).Scan(&total)
	rows, err := dlRows(ctx, a.DB, `SELECT id, started_at, src, dst, direction, disposition, billsec, sell_rate, charge, sip_code
		FROM cdrs WHERE customer_id=? ORDER BY started_at DESC, id DESC LIMIT ? OFFSET ?`, au.Cust, size, (page-1)*size)
	if err != nil {
		mbServerError(w, err)
		return
	}
	calls := []map[string]any{}
	for _, c := range rows {
		dir := mbDirections[strings.ToLower(asStr(c["direction"]))]
		if dir == "" {
			dir = "outbound"
		}
		var code any
		if n := mbI(c["sip_code"]); n > 0 {
			code = n
		}
		calls = append(calls, map[string]any{"id": mbI(c["id"]), "startedAt": mbTime(c["started_at"]), "from": asStr(c["src"]), "to": asStr(c["dst"]),
			"direction": dir, "status": asStr(c["disposition"]), "answeredSeconds": mbI(c["billsec"]),
			"charge": mbMoneyOrNil(c["charge"]), "ratePerMinute": mbMoneyOrNil(c["sell_rate"]), "sipCode": code})
	}
	pages := (total + int64(size) - 1) / int64(size)
	if pages < 1 {
		pages = 1
	}
	mbJSON(w, http.StatusOK, map[string]any{"calls": calls, "page": page, "totalPages": pages})
}

// mbSIPHost is the address SIP accounts register to, as the portal's SIP page shows it.
func (a *API) mbSIPHost(r *http.Request, set map[string]string) string {
	host := strings.TrimPrefix(strings.TrimPrefix(set["portal_url"], "https://"), "http://")
	host, _, _ = strings.Cut(host, "/")
	if host == "" {
		host = r.Host
	}
	if h, _, found := strings.Cut(host, ":"); found {
		host = h
	}
	return host
}

func (a *API) mbLines(w http.ResponseWriter, r *http.Request, au mbAuth) {
	set, _ := store.Settings(r.Context(), a.DB)
	host := a.mbSIPHost(r, set)
	rows, err := dlRows(r.Context(), a.DB, `SELECT username, secret, callerid FROM sip_accounts
		WHERE customer_id=? AND status='active' AND auth_type='password' ORDER BY id`, au.Cust)
	if err != nil {
		mbServerError(w, err)
		return
	}
	lines := []map[string]any{}
	for _, s := range rows {
		lines = append(lines, map[string]any{"username": asStr(s["username"]), "password": asStr(s["secret"]), "domain": host,
			"port": 5060, "callerId": asStr(s["callerid"])})
	}
	mbJSON(w, http.StatusOK, map[string]any{"lines": lines})
}

// ---------------------------------------------------------------- prices

// mbQuote is this customer's price for one number, as the call engine prices it: the
// customer's own rate first, then the plan's, then NPA-NXX / jurisdiction / surcharges.
// Only sell prices: never a buy rate, carrier or route.
func (a *API) mbQuote(ctx context.Context, cust, plan int64, number string) map[string]any {
	dst := rating.Normalize(number)
	var planName sql.NullString
	if plan > 0 {
		a.DB.QueryRowContext(ctx, `SELECT name FROM rate_plans WHERE id=?`, plan).Scan(&planName)
	}
	out := map[string]any{"allowed": false, "plan": nil}
	if planName.Valid {
		out["plan"] = strings.TrimSpace(planName.String)
	}
	find := func(q string, owner int64) (rating.Rate, bool) {
		pre := rating.Prefixes(dst)
		if len(pre) == 0 || owner == 0 {
			return rating.Rate{}, false
		}
		args := []any{owner}
		for _, p := range pre {
			args = append(args, p)
		}
		var rt rating.Rate
		var rate, fee string
		err := a.DB.QueryRowContext(ctx, q+"("+strings.TrimSuffix(strings.Repeat("?,", len(pre)), ",")+") ORDER BY LENGTH(prefix) DESC LIMIT 1", args...).
			Scan(&rt.Prefix, &rt.Description, &rate, &fee, &rt.Increment, &rt.MinSeconds)
		if err != nil {
			return rt, false
		}
		rt.RatePerMin, _ = money.Parse(rate)
		rt.ConnectFee, _ = money.Parse(fee)
		return rt, true
	}
	sell, found := find(`SELECT prefix, description, rate, connect_fee, increment, min_seconds FROM customer_rates WHERE customer_id=? AND prefix IN `, cust)
	if !found {
		sell, found = find(`SELECT prefix, description, rate, connect_fee, increment, min_seconds FROM rates WHERE status='active' AND plan_id=? AND prefix IN `, plan)
	}
	if !found {
		out["reason"] = "No rate for this destination on your plan."
		if plan == 0 {
			out["reason"] = "No calling plan."
		}
		return out
	}
	if adj, _, err := lerg.Adjust(ctx, a.DB, lerg.In{PlanID: plan, CustomerID: cust, Dst: dst, Sell: sell}); err == nil {
		sell = adj
	}
	cur := "USD"
	if cust > 0 {
		a.DB.QueryRowContext(ctx, `SELECT currency FROM customers WHERE id=?`, cust).Scan(&cur)
	}
	first := sell.MinSeconds
	if first <= 0 {
		first = sell.Increment
	}
	out["allowed"] = true
	out["destination"] = sell.Description
	out["pricePerMinute"] = mbMoney(sell.RatePerMin)
	out["connectionFee"] = mbMoney(sell.ConnectFee)
	out["firstBlock"] = first
	out["increment"] = sell.Increment
	out["currency"] = cur
	return out
}

// mbRate: signed in, the customer's own price. Signed out there is no signup plan
// on a Switch, so the answer is "sign in" rather than someone else's price.
func (a *API) mbRate(w http.ResponseWriter, r *http.Request) {
	if !mbMethod(w, r, "GET") {
		return
	}
	number := dlDigits(r.URL.Query().Get("number"))
	if len(number) < 4 || len(number) > 16 {
		mbFail(w, http.StatusUnprocessableEntity, "Enter a full number with country code.", "BAD_NUMBER")
		return
	}
	au, found := a.mbAuthOptional(r)
	if !found {
		mbJSON(w, http.StatusOK, map[string]any{"number": number, "allowed": false, "reason": "Sign in to see your price.", "currency": "USD"})
		return
	}
	var plan sql.NullInt64
	a.DB.QueryRowContext(r.Context(), `SELECT rate_plan_id FROM customers WHERE id=?`, au.Cust).Scan(&plan)
	q := a.mbQuote(r.Context(), au.Cust, plan.Int64, number)
	q["number"] = number
	if q["plan"] == nil {
		delete(q, "plan")
	}
	mbJSON(w, http.StatusOK, q)
}

// ---------------------------------------------------------------- wallet

var reMbDigits = regexp.MustCompile(`\+?(\d{7,15})`)

// mbWalletRow is one ledger row as the app's wallet shows it: a title, a short
// customer-safe detail (never the raw note, which can name staff or suppliers) and a kind.
func mbWalletRow(kind, note string, amount money.Micro) (string, string, string) {
	num := ""
	if m := reMbDigits.FindStringSubmatch(note); m != nil {
		num = "+" + m[1]
	}
	switch kind {
	case "topup", "payment", "refill":
		return "Top-up", "", "topup"
	case "voucher":
		return "Top-up", "Voucher", "topup"
	case "starting", "bonus":
		return "Bonus credit", "", "bonus"
	case "refund":
		return "Refund", "", "refund"
	case "adjust":
		if amount >= 0 {
			return "Account credit", "", "adjustment"
		}
		return "Account adjustment", "", "adjustment"
	case "number":
		if strings.Contains(strings.ToLower(note), "month") && !strings.Contains(strings.ToLower(note), "first month") {
			return "Number renewal", num, "number"
		}
		return "Number purchase", num, "number"
	case "sms":
		if amount >= 0 {
			return "Refund", "SMS", "refund"
		}
		return "Text message", num, "sms"
	case "esim":
		if amount >= 0 {
			return "Refund", "eSIM", "refund"
		}
		return "eSIM purchase", "", "esim"
	case "ai", "subscription":
		return "AI plan fee", "", "ai"
	case "campaign":
		return "Campaign", "", "ai"
	case "kyc":
		return "Verification", "", "charge"
	case "reseller":
		return "Transfer", "", "credit"
	}
	if amount >= 0 {
		return "Account credit", "", "credit"
	}
	return "Charge", "", "charge"
}

func (a *API) mbTransactions(w http.ResponseWriter, r *http.Request, au mbAuth) {
	ctx := r.Context()
	rows, err := dlRows(ctx, a.DB, `SELECT kind, amount, balance_after, note, created_at FROM ledger WHERE customer_id=? ORDER BY id DESC LIMIT 300`, au.Cust)
	if err != nil {
		mbServerError(w, err)
		return
	}
	out := []map[string]any{}
	for _, t := range rows {
		amt := moneyOf(t["amount"])
		title, detail, kind := mbWalletRow(asStr(t["kind"]), asStr(t["note"]), amt)
		abs := amt
		if abs < 0 {
			abs = -abs
		}
		out = append(out, map[string]any{"title": title, "detail": detail, "kind": kind, "amount": mbMoney(abs), "isCredit": amt >= 0,
			"balanceAfter": mbMoneyOrNil(t["balance_after"]), "at": mbTime(t["created_at"])})
	}
	// this calendar month (server clock): money in, and money out including calls
	now := time.Now()
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	var added, spentL, spentC sql.NullString
	a.DB.QueryRowContext(ctx, `SELECT SUM(IF(amount>0, amount, 0)), SUM(IF(amount<0, -amount, 0)) FROM ledger WHERE customer_id=? AND created_at>=?`, au.Cust, month).
		Scan(&added, &spentL)
	a.DB.QueryRowContext(ctx, `SELECT SUM(charge) FROM cdrs WHERE customer_id=? AND started_at>=?`, au.Cust, month).Scan(&spentC)
	spent := moneyOf(orZero(spentL.String)) + moneyOf(orZero(spentC.String))
	mbJSON(w, http.StatusOK, map[string]any{"transactions": out, "month": map[string]any{"added": mbMoney(orZero(added.String)), "spent": mbMoney(spent)}})
}

// mbLiveCalls: calls in progress from the call engine. Without an engine the state
// is unknown, so calls is null (never [], which would claim "no calls").
func (a *API) mbLiveCalls(w http.ResponseWriter, r *http.Request, au mbAuth) {
	if a.Engine == nil {
		mbJSON(w, http.StatusOK, map[string]any{"calls": nil, "error": "Live call data is temporarily unavailable."})
		return
	}
	calls := []map[string]any{}
	for _, c := range a.liveFor(au.Cust) {
		var started any
		if t, isT := c["started_at"].(time.Time); isT {
			started = mbTime(t)
		}
		calls = append(calls, map[string]any{"id": fmt.Sprint(c["id"]), "status": "ANSWERED", "line": asStr(c["sip_account"]),
			"callerId": c["caller_id"], "destination": c["destination"], "startedAt": started, "answeredAt": nil, "seconds": c["seconds"]})
	}
	mbJSON(w, http.StatusOK, map[string]any{"calls": calls, "error": nil})
}

// ---------------------------------------------------------------- the bridge onto portal handlers

// mbCall runs one of the portal's own handlers for the signed-in customer, so the app and
// the portal enforce the same rules. It returns the status and the decoded JSON reply.
func (a *API) mbCall(r *http.Request, method, target string, body any, pv map[string]string, h http.HandlerFunc) (int, any, *httptest.ResponseRecorder) {
	var rd io.Reader = http.NoBody
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequestWithContext(r.Context(), method, target, rd)
	req.RemoteAddr = r.RemoteAddr
	req.Host = r.Host
	req.TLS = r.TLS
	req.Header.Set("User-Agent", r.UserAgent())
	// behind the local HTTPS proxy the visitor's address and scheme travel in these headers
	for _, k := range []string{"X-Real-IP", "X-Forwarded-Proto"} {
		if v := r.Header.Get(k); v != "" {
			req.Header.Set(k, v)
		}
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range pv {
		req.SetPathValue(k, v)
	}
	rec := httptest.NewRecorder()
	// the admin's per-section off switches apply to the app as to the portal
	if a.portalBlocked(r.Context(), req) {
		fail(rec, http.StatusForbidden, "This part of the portal is switched off. Ask support if you need it.")
	} else {
		h(rec, req)
	}
	var out any
	if strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		d := json.NewDecoder(bytes.NewReader(rec.Body.Bytes()))
		d.UseNumber()
		d.Decode(&out)
	}
	return rec.Code, out, rec
}

// dsc wraps a web-dialer/AI handler for the signed-in customer.
func (a *API) dsc(h dhandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { h(w, r, dscope{cust: portalCustomer(r), r: r}) }
}

func mbObj(v any) map[string]any {
	m, _ := v.(map[string]any)
	if m == nil {
		m = map[string]any{}
	}
	return m
}

func mbArr(v any) []map[string]any {
	out := []map[string]any{}
	if l, isL := v.([]any); isL {
		for _, e := range l {
			if m, isM := e.(map[string]any); isM {
				out = append(out, m)
			}
		}
	}
	return out
}

var reMbSupplier = regexp.MustCompile(`(?i)eleven ?labs|openai|twilio|telnyx|stripe|paypal|provider said|supplier|carrier`)

// mbErrText is the sentence of a portal error reply. A reply that would name a supplier
// or pass on a supplier's own words is replaced by a plain sentence.
func mbErrText(v any, def string) string {
	m := mbObj(v)
	if s := mbStr(m, "error", "message"); s != "" {
		if reMbSupplier.MatchString(s) {
			return "The service could not do that right now. Please try again later."
		}
		return s
	}
	return def
}

// ---------------------------------------------------------------- idempotent purchases

var reMbIdem = regexp.MustCompile(`[^A-Za-z0-9_\-]`)

func mbIdemKey(d map[string]any, scope string) string {
	k := reMbIdem.ReplaceAllString(mbStr(d, "idempotencyKey"), "")
	if k == "" {
		return ""
	}
	return trimTo(scope+":"+k, 80)
}

// mbReplay answers a purchase key that was already used with the first answer.
func (a *API) mbReplay(w http.ResponseWriter, r *http.Request, cust int64, key string) bool {
	if key == "" {
		return false
	}
	var status int
	var body string
	if a.DB.QueryRowContext(r.Context(), `SELECT status, response FROM app_idempotency WHERE customer_id=? AND idem_key=?`, cust, key).Scan(&status, &body) != nil {
		return false
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	io.WriteString(w, body)
	return true
}

func (a *API) mbRemember(r *http.Request, cust int64, key string, status int, v any) {
	if key == "" {
		return
	}
	b, _ := json.Marshal(v)
	a.DB.ExecContext(r.Context(), `INSERT IGNORE INTO app_idempotency (customer_id, idem_key, status, response) VALUES (?,?,?,?)`, cust, key, status, string(b))
}

// ---------------------------------------------------------------- numbers

func mbPlus(n string) string { return "+" + strings.TrimPrefix(strings.TrimSpace(n), "+") }

func (a *API) mbNumberList(r *http.Request) []map[string]any {
	_, v, _ := a.mbCall(r, "GET", "/api/portal/numbers", nil, nil, a.portalNumbers)
	out := []map[string]any{}
	for _, n := range mbArr(mbObj(v)["rows"]) {
		answer, sipUser := "other", any(nil)
		switch asStr(n["dest_type"]) {
		case "sip":
			answer, sipUser = "app", asStr(n["sip_account"])
		case "none", "":
			answer = "none"
		}
		out = append(out, map[string]any{"id": mbInt(n, "id"), "number": mbPlus(asStr(n["number"])), "status": strings.ToUpper(asStr(n["status"])),
			"type": strings.ToUpper(asStr(n["number_type"])), "monthlyPrice": mbMoney(asStr(n["monthly_price"])), "nextBillDate": n["next_bill_on"],
			"answer": answer, "agentId": nil, "sipUsername": sipUser})
	}
	return out
}

// mbNumbers: the customer's numbers and who answers each. On a Switch a number rings a
// SIP account ("app"); numbers do not hand calls to AI agents here, so agents is empty.
func (a *API) mbNumbers(w http.ResponseWriter, r *http.Request, au mbAuth) {
	ctx := r.Context()
	if r.Method == "POST" {
		d := mbBody(r)
		id := mbInt(d, "numberId")
		var failover string
		if a.DB.QueryRowContext(ctx, `SELECT failover_to FROM dids WHERE id=? AND customer_id=? AND status='active'`, id, au.Cust).Scan(&failover) != nil {
			mbFail(w, http.StatusNotFound, "That number is not on your account or is not active.", "NUMBER_NOT_FOUND")
			return
		}
		switch mbStr(d, "answer") {
		case "ai":
			mbFail(w, http.StatusUnprocessableEntity, "Answering a number with an AI agent is not offered on this server.", "FORWARD_REJECTED")
			return
		case "app":
		default:
			mbFail(w, http.StatusUnprocessableEntity, "Choose who answers: app or ai.", "BAD_ANSWER")
			return
		}
		var sipID int64
		user := strings.TrimSpace(mbStr(d, "sipUsername"))
		if user != "" {
			if a.DB.QueryRowContext(ctx, `SELECT id FROM sip_accounts WHERE customer_id=? AND username=? AND status='active'`, au.Cust, user).Scan(&sipID) != nil {
				mbFail(w, http.StatusUnprocessableEntity, "Choose one of your own SIP accounts.", "FORWARD_REJECTED")
				return
			}
		} else if a.DB.QueryRowContext(ctx, `SELECT id FROM sip_accounts WHERE customer_id=? AND status='active' ORDER BY id LIMIT 1`, au.Cust).Scan(&sipID) != nil {
			mbFail(w, http.StatusUnprocessableEntity, "You have no SIP account for calls to ring.", "FORWARD_REJECTED")
			return
		}
		st, v, _ := a.mbCall(r, "PATCH", fmt.Sprintf("/api/portal/numbers/%d", id), map[string]any{"dest_type": "sip", "sip_account_id": sipID, "failover_to": failover},
			map[string]string{"id": strconv.FormatInt(id, 10)}, a.portalNumberSet)
		if st != http.StatusOK {
			mbFail(w, http.StatusUnprocessableEntity, mbErrText(v, "That number could not be changed."), "FORWARD_REJECTED")
			return
		}
	}
	mbJSON(w, http.StatusOK, map[string]any{"numbers": a.mbNumberList(r), "agents": []any{}})
}

func (a *API) mbNumberStore(w http.ResponseWriter, r *http.Request, au mbAuth) {
	ctx := r.Context()
	if r.Method == "POST" {
		d := mbBody(r)
		id := mbInt(d, "numberId")
		if id <= 0 {
			mbFail(w, http.StatusUnprocessableEntity, "Choose a number.", "NUMBER_MISSING")
			return
		}
		key := mbIdemKey(d, "number")
		if a.mbReplay(w, r, au.Cust, key) {
			return
		}
		st, v, _ := a.mbCall(r, "POST", fmt.Sprintf("/api/portal/numbers/%d/buy", id), map[string]any{}, map[string]string{"id": strconv.FormatInt(id, 10)}, a.portalNumberBuy)
		if st != http.StatusOK {
			// a refusal: nothing was charged
			mbFail(w, http.StatusConflict, mbErrText(v, "That number could not be bought."), "BUY_REFUSED")
			return
		}
		m := mbObj(v)
		msg := "Number bought and active."
		if s := mbStr(m, "message"); s != "" {
			msg = s
		}
		out := map[string]any{"number": mbPlus(mbStr(m, "number")), "status": strings.ToUpper(mbStr(m, "status")), "charged": mbMoney(mbStr(m, "charged")), "message": msg}
		a.mbRemember(r, au.Cust, key, http.StatusOK, out)
		mbJSON(w, http.StatusOK, out)
		return
	}
	q := r.URL.Query()
	typ := strings.ToLower(strings.TrimSpace(q.Get("type")))
	path := "/api/portal/numbers/available?limit=200"
	if typ != "" {
		if !sysHas(numberTypes, typ) {
			mbJSON(w, http.StatusOK, map[string]any{"numbers": []any{}, "total": 0, "types": a.mbStoreTypes(ctx), "states": []any{}, "idCheck": a.mbKYC(r, au.Cust)})
			return
		}
		path += "&type=" + typ
	}
	if v := dlDigits(q.Get("q")); v != "" {
		path += "&q=" + v
	}
	ac := dlDigits(q.Get("areaCode"))
	st, v, _ := a.mbCall(r, "GET", path, nil, nil, a.portalNumbersAvailable)
	if st != http.StatusOK {
		mbFail(w, http.StatusInternalServerError, "Could not load numbers right now. Please try again.", "SERVER")
		return
	}
	m := mbObj(v)
	var cur string
	a.DB.QueryRowContext(ctx, `SELECT currency FROM customers WHERE id=?`, au.Cust).Scan(&cur)
	if cur == "" {
		cur = "USD"
	}
	nums := []map[string]any{}
	for _, n := range mbArr(m["rows"]) {
		area := asStr(n["area_code"])
		if ac != "" && area != ac {
			continue
		}
		var areaV any
		if area != "" {
			areaV = area
		}
		nums = append(nums, map[string]any{"id": mbInt(n, "id"), "number": mbPlus(asStr(n["number"])), "type": strings.ToUpper(asStr(n["number_type"])),
			"country": asStr(n["country"]), "state": nil, "areaCode": areaV, "setupPrice": mbMoney(asStr(n["setup_price"])),
			"monthlyPrice": mbMoney(asStr(n["monthly_price"])), "incomingPerMinute": mbMoney(asStr(n["minute_price"])), "currency": cur,
			"needsIdCheck": mbTruthy(n, "kyc_required")})
	}
	total := mbInt(m, "total")
	if ac != "" {
		total = int64(len(nums))
	}
	mbJSON(w, http.StatusOK, map[string]any{"numbers": nums, "total": total, "types": a.mbStoreTypes(ctx), "states": []any{}, "idCheck": a.mbKYC(r, au.Cust)})
}

func (a *API) mbStoreTypes(ctx context.Context) []map[string]any {
	rows, _ := dlRows(ctx, a.DB, `SELECT number_type AS v, COUNT(*) AS n FROM dids WHERE status='available' AND customer_id IS NULL AND listed=1 GROUP BY number_type ORDER BY n DESC`)
	out := []map[string]any{}
	for _, t := range rows {
		out = append(out, map[string]any{"value": strings.ToUpper(asStr(t["v"])), "count": mbI(t["n"])})
	}
	return out
}

func (a *API) mbKYC(r *http.Request, cust int64) string {
	st := strings.ToUpper(a.kycStatus(r, cust))
	if st == "" {
		st = "NONE"
	}
	return st
}

// ---------------------------------------------------------------- plan

var mbPlanSamples = []struct{ Label, Number string }{{"USA", "12125550123"}, {"India", "919876543210"}}

func (a *API) mbPlanView(r *http.Request, au mbAuth) (map[string]any, error) {
	st, v, _ := a.mbCall(r, "GET", "/api/portal/plan", nil, nil, a.portalPlan)
	if st != http.StatusOK {
		return nil, errors.New(mbErrText(v, "plan"))
	}
	m := mbObj(v)
	mode := mbStr(m, "change_mode")
	samples := func(plan int64, cust int64) []map[string]any {
		out := []map[string]any{}
		for _, s := range mbPlanSamples {
			q := a.mbQuote(r.Context(), cust, plan, s.Number)
			var p any
			if q["allowed"] == true {
				p = q["pricePerMinute"]
			}
			out = append(out, map[string]any{"label": s.Label, "pricePerMinute": p})
		}
		return out
	}
	var current any
	plans := []map[string]any{}
	pending := mbObj(m["pending"])
	for _, p := range mbArr(m["plans"]) {
		id := mbInt(p, "id")
		isCur := mbTruthy(p, "current")
		var reason any
		switch {
		case isCur:
		case mode == "off":
			reason = "Plan changes are made by your provider. Open a ticket to ask for one."
		case len(pending) > 0:
			reason = "You already have a plan change waiting."
		}
		if isCur {
			current = map[string]any{"id": id, "name": strings.TrimSpace(mbStr(p, "name")), "samples": samples(id, au.Cust)}
		}
		plans = append(plans, map[string]any{"id": id, "name": strings.TrimSpace(mbStr(p, "name")), "current": isCur,
			"selectable": !isCur && reason == nil, "reason": reason, "samples": samples(id, 0)})
	}
	sort.SliceStable(plans, func(i, j int) bool {
		pi, pj := plans[i], plans[j]
		if pi["current"] != pj["current"] {
			return pi["current"] == true
		}
		if pi["selectable"] != pj["selectable"] {
			return pi["selectable"] == true
		}
		return fmt.Sprint(pi["name"]) < fmt.Sprint(pj["name"])
	})
	note := "A new plan applies from your next call. Calls already made keep their price."
	switch mode {
	case "off":
		note = "Your plan is set by your provider. Open a ticket to ask for a change."
	case "request":
		note = "A plan change is a request: your provider approves it, then it applies from your next call."
	}
	return map[string]any{"current": current, "canChange": mode != "off", "plans": plans, "note": note}, nil
}

func (a *API) mbPlan(w http.ResponseWriter, r *http.Request, au mbAuth) {
	if r.Method == "POST" {
		d := mbBody(r)
		st, v, _ := a.mbCall(r, "POST", "/api/portal/plan/change", map[string]any{"plan_id": mbInt(d, "planId"), "note": "Changed in the app"}, nil, a.portalPlanChange)
		if st != http.StatusOK {
			code := st
			if code == http.StatusBadRequest {
				code = http.StatusUnprocessableEntity
			}
			mbFail(w, code, mbErrText(v, "Your plan was not changed."), "PLAN_REFUSED")
			return
		}
		res := mbObj(v)
		view, err := a.mbPlanView(r, au)
		if err != nil {
			mbServerError(w, err)
			return
		}
		view["message"] = "Your plan is now " + mbStr(res, "plan") + "."
		if !mbTruthy(res, "applied") {
			view["message"] = "Your request to move to " + mbStr(res, "plan") + " was sent. Your provider will confirm it."
		}
		mbJSON(w, http.StatusOK, view)
		return
	}
	view, err := a.mbPlanView(r, au)
	if err != nil {
		mbServerError(w, err)
		return
	}
	mbJSON(w, http.StatusOK, view)
}

// ---------------------------------------------------------------- top-up

// mbPortalURL is this server's own customer portal address.
func (a *API) mbPortalURL(r *http.Request) string { return a.baseURL(r) }

// mbTopup: a Switch takes top-ups on its customer portal (card / PayPal / bank), not in the
// app. GET says so and where; GET ?id reads one of the customer's own payments.
func (a *API) mbTopup(w http.ResponseWriter, r *http.Request, au mbAuth) {
	ctx := r.Context()
	url := a.mbPortalURL(r) + "/portal#/billing"
	if r.Method == "POST" {
		mbJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Top up on the website: " + url, "code": "RAIL_OFF", "url": url})
		return
	}
	acc, _ := a.portalAccount(ctx, au.Cust)
	cur := acc.Currency
	if cur == "" {
		cur = "USD"
	}
	if id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64); err == nil && id > 0 {
		rows, _ := dlRows(ctx, a.DB, `SELECT id, amount, status, paid_at FROM payments WHERE id=? AND customer_id=?`, id, au.Cust)
		if len(rows) == 0 {
			mbFail(w, http.StatusNotFound, "That payment was not found.", "NOT_FOUND")
			return
		}
		p := rows[0]
		st := asStr(p["status"])
		var reason any
		if st == "failed" || st == "cancelled" {
			reason = "This payment did not go through."
		}
		mbJSON(w, http.StatusOK, map[string]any{"id": id, "amount": mbMoney(p["amount"]), "currency": cur, "status": strings.ToUpper(st),
			"credited": st == "paid", "settled": st != "pending", "failed": st == "failed" || st == "cancelled", "reason": reason,
			"balance": mbMoney(acc.Balance), "creditedAt": mbTime(p["paid_at"])})
		return
	}
	var n int64
	var lo, hi sql.NullString
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*), MIN(min_amount), MAX(max_amount) FROM payment_methods WHERE status='active'`).Scan(&n, &lo, &hi)
	mbJSON(w, http.StatusOK, map[string]any{"cryptoEnabled": false, "cardOnWebsite": n > 0, "currency": cur,
		"minAmount": mbMoney(orZero(lo.String)), "maxAmount": mbMoney(orZero(hi.String)), "presets": []int{10, 20, 50, 100},
		"firstDepositBonus": nil, "assets": []any{}, "url": url,
		"note": "Top up on the website: " + url + ". Your balance goes up as soon as the payment is confirmed."})
}

// ---------------------------------------------------------------- account security

func (a *API) mbTelegram(ctx context.Context, cust int64) map[string]any {
	var chat string
	a.DB.QueryRowContext(ctx, `SELECT telegram_chat_id FROM customers WHERE id=?`, cust).Scan(&chat)
	return map[string]any{"connected": chat != "", "username": nil, "linkedAt": nil, "bot": ""}
}

func (a *API) mbAccount(w http.ResponseWriter, r *http.Request, au mbAuth) {
	ctx := r.Context()
	if r.Method == "GET" {
		mbJSON(w, http.StatusOK, map[string]any{"telegram": a.mbTelegram(ctx, au.Cust)})
		return
	}
	d := mbBody(r)
	switch mbStr(d, "action") {
	case "password":
		lk := fmt.Sprintf("app-password:%d", au.Cust)
		if a.portalLim.blocked(lk) {
			mbFail(w, http.StatusTooManyRequests, "Too many wrong attempts. Try again in 15 minutes.", "THROTTLED")
			return
		}
		cur, nw, conf := mbStr(d, "current"), mbStr(d, "new"), mbStr(d, "confirm")
		if cur == "" || nw == "" || conf == "" {
			mbFail(w, http.StatusUnprocessableEntity, "Fill in your current password and the new one twice.", "MISSING")
			return
		}
		var hash, email string
		a.DB.QueryRowContext(ctx, `SELECT portal_password_hash, email FROM customers WHERE id=?`, au.Cust).Scan(&hash, &email)
		if bcrypt.CompareHashAndPassword([]byte(hash), []byte(cur)) != nil {
			a.portalLim.fail(lk)
			mbFail(w, http.StatusForbidden, "Current password is incorrect.", "WRONG_PASSWORD")
			return
		}
		var errs []string
		if nw != conf {
			errs = append(errs, "The new passwords do not match.")
		}
		if len(nw) < minPasswordLen {
			errs = append(errs, fmt.Sprintf("Use at least %d characters.", minPasswordLen))
		}
		if len(nw) > 200 {
			errs = append(errs, "Use 200 characters or fewer.")
		}
		if nw == cur {
			errs = append(errs, "Choose a password different from the current one.")
		}
		if email != "" && strings.Contains(strings.ToLower(nw), strings.ToLower(email)) {
			errs = append(errs, "It must not contain your login.")
		}
		if len(errs) > 0 {
			mbFail(w, http.StatusUnprocessableEntity, strings.Join(errs, " "), "POLICY")
			return
		}
		a.portalLim.clear(lk)
		nh, _ := bcrypt.GenerateFromPassword([]byte(nw), 12)
		if _, err := a.DB.ExecContext(ctx, `UPDATE customers SET portal_password_hash=? WHERE id=?`, string(nh), au.Cust); err != nil {
			mbServerError(w, err)
			return
		}
		// Browsers and other phones signed in with the old password are signed out; this one stays.
		a.DB.ExecContext(ctx, `DELETE FROM portal_sessions WHERE customer_id=?`, au.Cust)
		a.DB.ExecContext(ctx, `UPDATE app_sessions SET revoked_at=UTC_TIMESTAMP() WHERE customer_id=? AND id<>? AND revoked_at IS NULL`, au.Cust, au.SID)
		a.audit(r, &adminUser{Username: fmt.Sprintf("customer #%d", au.Cust)}, "portal_password_change", fmt.Sprintf("customer #%d", au.Cust), "from the app")
		mbJSON(w, http.StatusOK, map[string]any{"message": "Password changed. Use the new password on the website and other phones."})
	case "telegram_link":
		mbFail(w, http.StatusNotFound, "Connecting Telegram from the app is not offered on this server. Use the website.", "NOT_AVAILABLE")
	case "telegram_unlink":
		a.DB.ExecContext(ctx, `UPDATE customers SET telegram_chat_id='' WHERE id=?`, au.Cust)
		mbJSON(w, http.StatusOK, map[string]any{"message": "Telegram disconnected.", "telegram": a.mbTelegram(ctx, au.Cust)})
	default:
		mbFail(w, http.StatusUnprocessableEntity, "Unknown action.", "BAD_ACTION")
	}
}

const mbDeletionNote = "We will close the account and remove your personal details. Call records and payment history are kept for the period " +
	"we are required to keep them. Numbers you rent are released and stop ringing. Any remaining balance is dealt with before the account closes: " +
	"contact support if you want it refunded."

var mbPlatformLabel = map[string]string{"android": "Android app", "ios": "iOS app", "windows": "Windows app", "unknown": "App"}

// mbAccountDelete records a deletion request for the staff to review (nothing is deleted here).
func (a *API) mbAccountDelete(w http.ResponseWriter, r *http.Request, au mbAuth) {
	ctx := r.Context()
	out := func(msg string) {
		var req any
		rows, _ := dlRows(ctx, a.DB, `SELECT id, status, reason, created_at, decided_at, decision_note FROM deletion_requests WHERE customer_id=? ORDER BY id DESC LIMIT 1`, au.Cust)
		open := false
		if len(rows) > 0 {
			q := rows[0]
			open = asStr(q["status"]) == "pending"
			req = map[string]any{"id": mbI(q["id"]), "status": asStr(q["status"]), "reason": asStr(q["reason"]), "requested_at": mbTime(q["created_at"]),
				"decided_at": mbTime(q["decided_at"]), "decision_note": asStr(q["decision_note"])}
		}
		body := map[string]any{"success": true, "data": map[string]any{"request": req, "open": open, "note": mbDeletionNote, "policy_url": a.mbPortalURL(r)}}
		if msg != "" {
			body["message"] = msg
		}
		mbJSON(w, http.StatusOK, body)
	}
	if r.Method == "GET" {
		out("")
		return
	}
	d := mbBody(r)
	switch act := mbStr(d, "action"); act {
	case "cancel":
		res, _ := a.DB.ExecContext(ctx, `UPDATE deletion_requests SET status='cancelled', decided_at=NOW(), decided_by='customer' WHERE customer_id=? AND status='pending'`, au.Cust)
		if n, _ := res.RowsAffected(); n == 0 {
			mbJSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "You have no deletion request to withdraw.", "error": "You have no deletion request to withdraw."})
			return
		}
		out("Your request has been withdrawn. Your account stays open.")
	case "", "request":
		var pending int
		a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM deletion_requests WHERE customer_id=? AND status='pending'`, au.Cust).Scan(&pending)
		if pending > 0 {
			out("You have already asked us to delete this account. We will be in touch.")
			return
		}
		label := mbPlatformLabel[cliPlatform(au.Device)]
		if _, err := a.DB.ExecContext(ctx, `INSERT INTO deletion_requests (customer_id, reason, source, source_detail, ip) VALUES (?,?,'app',?,?)`,
			au.Cust, trimTo(strings.TrimSpace(mbStr(d, "reason")), 2000), label, trimTo(clientIP(r), 45)); err != nil {
			mbServerError(w, err)
			return
		}
		a.DB.ExecContext(ctx, `INSERT INTO audit_log (username, action, target, detail, ip) VALUES (?, 'deletion_request', ?, ?, ?)`,
			fmt.Sprintf("customer:%d", au.Cust), fmt.Sprintf("customer %d", au.Cust), label, trimTo(clientIP(r), 64))
		out("We have your request. Your account stays open until we have dealt with it.")
	default:
		mbJSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "Unknown action.", "error": "Unknown action."})
	}
}

// ---------------------------------------------------------------- caller ID

func (a *API) mbCallerID(w http.ResponseWriter, r *http.Request, au mbAuth) {
	ctx := r.Context()
	if r.Method == "POST" {
		d := mbBody(r)
		line := strings.TrimSpace(mbStr(d, "line", "sip_username"))
		num := strings.TrimSpace(mbStr(d, "callerId", "callerid_number"))
		st, v := a.mbSetCallerID(r, au, line, num)
		if st != http.StatusOK {
			mbFail(w, st, mbErrText(v, "The caller ID was not saved."), "CALLERID_REFUSED")
			return
		}
		mbJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Caller ID saved. It applies from your next call.", "line": line, "callerId": num})
		return
	}
	rows, err := dlRows(ctx, a.DB, `SELECT username, callerid, status FROM sip_accounts WHERE customer_id=? ORDER BY id`, au.Cust)
	if err != nil {
		mbServerError(w, err)
		return
	}
	lines := []map[string]any{}
	for _, s := range rows {
		raw := asStr(s["callerid"])
		lines = append(lines, map[string]any{"line": asStr(s["username"]), "callerId": strings.TrimSpace(raw), "needsTidy": strings.TrimSpace(raw) != raw,
			"enabled": asStr(s["status"]) == "active"})
	}
	mbJSON(w, http.StatusOK, map[string]any{"lines": lines,
		"rule": map[string]any{"pattern": `^\+?[0-9]{2,20}$`, "help": "2 to 20 digits, with an optional leading +. No spaces or dashes."},
		"note": "The number applies to your next call. Calls already in progress keep the number they started with."})
}

// mbSetCallerID is the portal's own caller-ID write for one of the customer's SIP accounts.
func (a *API) mbSetCallerID(r *http.Request, au mbAuth, line, num string) (int, any) {
	var id int64
	if line == "" || a.DB.QueryRowContext(r.Context(), `SELECT id FROM sip_accounts WHERE customer_id=? AND username=?`, au.Cust, line).Scan(&id) != nil {
		return http.StatusNotFound, map[string]any{"error": "That SIP account is not on your account."}
	}
	st, v, _ := a.mbCall(r, "POST", fmt.Sprintf("/api/portal/dialer/line/%d/callerid", id), map[string]any{"callerid": num},
		map[string]string{"id": strconv.FormatInt(id, 10)}, a.dsc(a.dlCallerID))
	if st == http.StatusBadRequest {
		st = http.StatusUnprocessableEntity
	}
	return st, v
}

// ---------------------------------------------------------------- push tokens (stored only)

var (
	reMbFCM    = regexp.MustCompile(`^[A-Za-z0-9_:\-]{100,255}$`)
	reMbAPNs   = regexp.MustCompile(`^[0-9a-f]{32,200}$`)
	reMbBundle = regexp.MustCompile(`^[A-Za-z0-9.\-]{3,120}$`)
)

func (a *API) mbPushRegister(w http.ResponseWriter, r *http.Request, au mbAuth) {
	ctx := r.Context()
	if r.Method == "DELETE" {
		a.DB.ExecContext(ctx, `UPDATE app_push_tokens SET disabled_at=UTC_TIMESTAMP() WHERE session_id=? AND disabled_at IS NULL`, au.SID)
		mbJSON(w, http.StatusOK, map[string]any{"push": false})
		return
	}
	b := mbBody(r)
	plat, kind, env := "ios", "voip", mbStr(b, "env")
	token := strings.TrimSpace(mbStr(b, "token"))
	bundle := strings.TrimSpace(mbStr(b, "bundle"))
	if mbStr(b, "platform") == "android" {
		plat, kind, env = "android", "fcm", "production"
		if bundle == "" {
			bundle = "com.anycallagency.org"
		}
		if !reMbFCM.MatchString(token) {
			mbFail(w, http.StatusUnprocessableEntity, "That push token is not valid.", "bad_token")
			return
		}
	} else {
		token = strings.ToLower(token)
		if env == "" {
			env = "production"
		}
		if !reMbAPNs.MatchString(token) {
			mbFail(w, http.StatusUnprocessableEntity, "That push token is not valid.", "bad_token")
			return
		}
		if env != "production" && env != "sandbox" {
			mbFail(w, http.StatusUnprocessableEntity, "env must be production or sandbox.", "bad_env")
			return
		}
	}
	if !reMbBundle.MatchString(bundle) {
		mbFail(w, http.StatusUnprocessableEntity, "bundle is not valid.", "bad_bundle")
		return
	}
	// a token belongs to one phone: it leaves any other sign-in first
	a.DB.ExecContext(ctx, `DELETE FROM app_push_tokens WHERE token=? AND session_id<>?`, token, au.SID)
	if _, err := a.DB.ExecContext(ctx, `INSERT INTO app_push_tokens (session_id, customer_id, platform, push_type, token, env, bundle_id) VALUES (?,?,?,?,?,?,?)
		ON DUPLICATE KEY UPDATE customer_id=VALUES(customer_id), platform=VALUES(platform), push_type=VALUES(push_type), token=VALUES(token),
			env=VALUES(env), bundle_id=VALUES(bundle_id), disabled_at=NULL`, au.SID, au.Cust, plat, kind, token, env, bundle); err != nil {
		mbServerError(w, err)
		return
	}
	mbJSON(w, http.StatusOK, map[string]any{"push": true})
}

// mbCallDiag accepts the Android call-audio report and keeps nothing: this server has no use for it yet.
func (a *API) mbCallDiag(w http.ResponseWriter, r *http.Request, au mbAuth) {
	io.Copy(io.Discard, io.LimitReader(r.Body, 64<<10))
	mbJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------------------------------------------------------------- services this server does not run

func (a *API) mbNotOffered(what string) mbHandler {
	return func(w http.ResponseWriter, r *http.Request, au mbAuth) {
		if r.Method == "GET" {
			mbJSON(w, http.StatusOK, map[string]any{"available": false, "message": what + " are not offered on this server."})
			return
		}
		mbFail(w, http.StatusNotFound, what+" are not offered on this server.", "NOT_AVAILABLE")
	}
}

func (a *API) mbVnum(w http.ResponseWriter, r *http.Request, au mbAuth) {
	msg := "Verification numbers are not offered on this server."
	if r.Method == "GET" {
		if r.URL.Query().Get("view") == "order" {
			mbFail(w, http.StatusNotFound, msg, "NOT_AVAILABLE")
			return
		}
		mbJSON(w, http.StatusOK, map[string]any{"available": false, "message": msg, "rules": "", "items": []any{}})
		return
	}
	mbFail(w, http.StatusNotFound, msg, "NOT_AVAILABLE")
}

// mbAudio: a Switch has no customer audio library; the list is empty and changes are refused.
func (a *API) mbAudio(w http.ResponseWriter, r *http.Request, au mbAuth) {
	msg := "Custom audio files are not offered on this server."
	if r.Method == "GET" && r.URL.Query().Get("play") == "" {
		mbJSON(w, http.StatusOK, map[string]any{"audio": []any{}, "available": false, "message": msg})
		return
	}
	mbFail(w, http.StatusNotFound, msg, "NOT_AVAILABLE")
}

// ---------------------------------------------------------------- version and discovery (public)

func mbVerCmp(a, b string) int {
	split := func(s string) []string { return regexp.MustCompile(`[.\-+]`).Split(s, -1) }
	pa, pb := split(a), split(b)
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	num := func(p []string, i int) int {
		if i >= len(p) {
			return 0
		}
		v, _ := strconv.Atoi(regexp.MustCompile(`\D`).ReplaceAllString(p[i], ""))
		return v
	}
	for i := 0; i < n; i++ {
		if x, y := num(pa, i), num(pb, i); x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

// mbVersion: what the latest app is, from this server's settings app.<platform>.latest_version,
// .minimum_version, .download_url and .release_notes. Nothing set = everyone is current.
func (a *API) mbVersion(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		mbJSON(w, http.StatusMethodNotAllowed, map[string]any{"success": false, "message": "Method not allowed."})
		return
	}
	plat := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("platform")))
	if plat == "" {
		plat = strings.ToLower(strings.TrimSpace(r.Header.Get("X-App-Platform")))
	}
	if plat != "android" && plat != "ios" && plat != "windows" {
		mbJSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "platform must be android, ios or windows."})
		return
	}
	mine := r.URL.Query().Get("version")
	if mine == "" {
		mine = r.Header.Get("X-App-Version")
	}
	mine = trimTo(strings.TrimSpace(mine), 24)
	set, _ := store.Settings(r.Context(), a.DB)
	get := func(k string) any {
		if v := strings.TrimSpace(set["app."+plat+"."+k]); v != "" {
			return v
		}
		return nil
	}
	latest, minimum := strings.TrimSpace(set["app."+plat+".latest_version"]), strings.TrimSpace(set["app."+plat+".minimum_version"])
	var yours any
	if mine != "" {
		yours = mine
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=300")
	json.NewEncoder(w).Encode(map[string]any{"success": true, "platform": plat, "your_version": yours, "latest": get("latest_version"),
		"minimum": get("minimum_version"), "update_available": latest != "" && mine != "" && mbVerCmp(mine, latest) < 0,
		"update_required": minimum != "" && mine != "" && mbVerCmp(mine, minimum) < 0, "url": get("download_url"), "notes": get("release_notes")})
}

// mbFeatures is what THIS server offers the app, so the app hides everything else.
func (a *API) mbFeatures(ctx context.Context, set map[string]string) []string {
	f := []string{"calls", "wallet", "rates", "lines", "live-calls", "plan", "numbers", "callerid", "account", "account-delete", "push"}
	var n int64
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM dids WHERE status='available' AND customer_id IS NULL AND listed=1`).Scan(&n)
	if n > 0 {
		f = append(f, "number-store")
	}
	if set["esim_enabled"] == "1" {
		f = append(f, "esim")
	}
	if set["sms_enabled"] == "1" {
		f = append(f, "sms")
	}
	if set["ai_customers"] != "0" {
		var plans int64
		a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_plans WHERE status='enabled'`).Scan(&plans)
		if plans > 0 {
			f = append(f, "ai")
			if set["campaign_customers"] != "0" {
				f = append(f, "campaigns")
			}
		}
	}
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM payment_methods WHERE status='active'`).Scan(&n)
	if n > 0 {
		f = append(f, "topup")
	}
	return f
}

// mbServer is public: an app checks a typed server address with it and shows the brand.
func (a *API) mbServer(w http.ResponseWriter, r *http.Request) {
	if !mbMethod(w, r, "GET") {
		return
	}
	set, _ := store.Settings(r.Context(), a.DB)
	b := a.brandView(set)
	base := a.mbPortalURL(r)
	name := strings.TrimSpace(set["company_name"])
	if name == "" {
		name = "Any Call Switch"
	}
	logo := ""
	if u, _ := b["logo_url"].(string); u != "" {
		logo = base + u
	}
	color := strings.TrimSpace(set["brand_accent"])
	if color == "" {
		color = "#0b6bcb"
	}
	w.Header().Set("Access-Control-Allow-Origin", "*")
	mbJSON(w, http.StatusOK, map[string]any{"kind": "anycall-switch", "name": name, "brandColor": color, "logoUrl": logo,
		"version": a.Version, "apiBase": base + "/api/mobile/", "portalUrl": base + "/portal", "supportEmail": set["support_email"],
		"sipDomain": a.mbSIPHost(r, set), "connectUrl": mbConnectURL(base), "features": a.mbFeatures(r.Context(), set)})
}

// mbConnectURL is the link that sets the app to this server: anycall://connect?server=<https base URL>.
func mbConnectURL(base string) string { return "anycall://connect?server=" + url.QueryEscape(base) }

// mbConnectQR is the QR code of mbConnectURL, drawn here (no library in the page, CSP 'self'),
// for the portal's "Use the Any Call app" card.
func (a *API) mbConnectQR(w http.ResponseWriter, r *http.Request) {
	if !mbMethod(w, r, "GET") {
		return
	}
	svg, err := messaging.QRSVG(mbConnectURL(a.mbPortalURL(r)))
	if err != nil {
		mbServerError(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(svg)
}
