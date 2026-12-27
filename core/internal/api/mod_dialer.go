package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/clock"
	"anycall-switch/internal/dialer"
	"anycall-switch/internal/money"
	"anycall-switch/internal/store"
)

// Settings for the dialer module (web dialer, AI, campaigns).
func init() {
	for k, kind := range map[string]string{
		"ai_provider":             "str",
		"elevenlabs_api_key":      "secret",
		"elevenlabs_base_url":     "str",
		"elevenlabs_model":        "str",
		"elevenlabs_llm":          "str",
		"ai_default_voice":        "str",
		"ai_sell_per_min":         "money",
		"ai_cost_per_min":         "money",
		"ai_sip_host":             "str",
		"ai_customers":            "bool",
		"campaign_customers":      "bool",
		"campaign_fee_per_1k":     "money",
		"campaign_max_cps":        "int",
		"campaign_max_concurrent": "int",
		"webrtc_ws_url":           "str",
		"webrtc_asterisk_ws":      "str",
		"webrtc_ice_servers":      "str",
		"dialer_hook_url":         "str",
		"ivr_voice_chars_day":     "int",
	} {
		settingKeys[k] = kind
	}
}

const defaultAISIPHost = "sip.rtc.elevenlabs.io"

// dscope says who is asking: staff (cust 0, maybe limited to their own customers) or one portal customer.
type dscope struct {
	cust     int64
	reseller int64 // reseller portal: only SIP accounts of this reseller's customers
	r        *http.Request
}

type dhandler func(w http.ResponseWriter, r *http.Request, s dscope)

func (s dscope) portal() bool { return s.cust > 0 || s.reseller > 0 }

// filter limits a customer column to what this person may see.
func (s dscope) filter(col string) (string, []any) {
	if s.cust > 0 {
		return " AND " + col + "=?", []any{s.cust}
	}
	if s.reseller > 0 {
		return " AND " + col + " IN (SELECT id FROM customers WHERE reseller_id=?)", []any{s.reseller}
	}
	return custScope(s.r, col)
}

// hideCost is true for customers, resellers and staff who must not see buying prices.
func (s dscope) hideCost() bool {
	if s.cust > 0 || s.reseller > 0 {
		return true
	}
	u := currentUser(s.r)
	return u != nil && u.HidePrices
}

// mayUse checks that this person may act for custID.
func (s dscope) mayUse(ctx context.Context, db *sql.DB, custID int64) error {
	if s.cust > 0 {
		if custID != s.cust {
			return errNotOwn
		}
		return nil
	}
	if s.reseller > 0 {
		var n int
		db.QueryRowContext(ctx, `SELECT COUNT(*) FROM customers WHERE id=? AND reseller_id=?`, custID, s.reseller).Scan(&n)
		if n == 0 {
			return errNotOwn
		}
		return nil
	}
	w, args := custScope(s.r, "id")
	var n int
	db.QueryRowContext(ctx, `SELECT COUNT(*) FROM customers WHERE id=?`+w, append([]any{custID}, args...)...).Scan(&n)
	if n == 0 {
		return badInput("Customer not found.")
	}
	return nil
}

func (a *API) dlAudit(s dscope, action, target, detail string) {
	u := currentUser(s.r)
	if s.reseller > 0 {
		u = &adminUser{Username: fmt.Sprintf("reseller #%d", s.reseller)}
	} else if s.portal() {
		u = &adminUser{Username: fmt.Sprintf("customer #%d", s.cust)}
	}
	a.audit(s.r, u, action, target, detail)
}

// dlGate: what customers may use, from AI Setup.
func (a *API) dlGate(ctx context.Context, gate string) bool {
	set, _ := store.Settings(ctx, a.DB)
	switch gate {
	case "ai":
		return set["ai_customers"] != "0"
	case "campaigns":
		return set["campaign_customers"] != "0"
	}
	return true
}

func (a *API) dialerRoutes(mux *http.ServeMux) {
	if a.AMI != nil {
		dialer.SetManager(a.AMI)
	}
	staff := func(screen string, h dhandler) http.HandlerFunc {
		return a.guard(screen, func(w http.ResponseWriter, r *http.Request) { h(w, r, dscope{r: r}) })
	}
	cust := func(gate string, h dhandler) http.HandlerFunc {
		return a.portalGuard(func(w http.ResponseWriter, r *http.Request) {
			if !a.dlGate(r.Context(), gate) {
				fail(w, http.StatusForbidden, "This is not available on your account. Ask support to turn it on.")
				return
			}
			h(w, r, dscope{cust: portalCustomer(r), r: r})
		})
	}
	both := func(method, path, screen, gate string, h dhandler) {
		mux.HandleFunc(method+" /api/"+path, staff(screen, h))
		mux.HandleFunc(method+" /api/portal/"+path, cust(gate, h))
	}

	// web dialer
	// reseller portal: the same web dialer on its own customers' SIP accounts
	res := func(h dhandler) http.HandlerFunc {
		return a.resellerGuard(func(w http.ResponseWriter, r *http.Request) { h(w, r, dscope{reseller: resellerID(r), r: r}) })
	}
	mux.HandleFunc("GET /api/reseller/dialer/accounts", res(a.dlAccounts))
	mux.HandleFunc("GET /api/reseller/dialer/line/{id}", res(a.dlLine))
	mux.HandleFunc("POST /api/reseller/dialer/line/{id}/reset", res(a.dlLineReset))
	mux.HandleFunc("GET /api/reseller/dialer/recent", res(a.dlRecent))
	mux.HandleFunc("POST /api/reseller/dialer/line/{id}/callerid", res(a.dlCallerID))
	mux.HandleFunc("GET /api/reseller/dialer/ws", res(a.dlSocket))

	both("GET", "dialer/accounts", "dialer", "", a.dlAccounts)
	both("GET", "dialer/line/{id}", "dialer", "", a.dlLine)
	both("POST", "dialer/line/{id}/reset", "dialer", "", a.dlLineReset)
	both("GET", "dialer/recent", "dialer", "", a.dlRecent)
	both("GET", "dialer/ws", "dialer", "", a.dlSocket)

	// AI
	mux.HandleFunc("GET /api/ai/setup", staff("ai", a.aiSetupGet))
	mux.HandleFunc("PUT /api/ai/setup", staff("ai", a.aiSetupPut))
	mux.HandleFunc("POST /api/ai/test", staff("ai", a.aiTest))
	mux.HandleFunc("GET /api/ai/overview", staff("ai", a.aiOverview))
	mux.HandleFunc("POST /api/ai-calls/sync", staff("ai", a.aiCallsSync))
	both("GET", "ai/info", "ai", "", a.aiInfo)
	both("GET", "ai/voices", "ai", "ai", a.aiVoices)
	both("GET", "ai/voices/{id}/preview", "ai", "ai", a.aiVoicePreview)
	both("GET", "ai-agents", "ai", "ai", a.agentList)
	both("POST", "ai-agents", "ai", "ai", a.agentSave)
	both("PUT", "ai-agents/{id}", "ai", "ai", a.agentSave)
	both("DELETE", "ai-agents/{id}", "ai", "ai", a.agentDelete)
	both("POST", "ai-agents/{id}/sync", "ai", "ai", a.agentSync)
	both("GET", "ai-calls", "ai", "ai", a.aiCallList)
	both("GET", "ai-calls/{id}", "ai", "ai", a.aiCallGet)
	both("GET", "ai-calls/{id}/audio", "ai", "ai", a.aiCallAudio)

	// contact lists
	both("GET", "contact-lists", "ai", "campaigns", a.listList)
	both("POST", "contact-lists", "ai", "campaigns", a.listSave)
	both("PUT", "contact-lists/{id}", "ai", "campaigns", a.listSave)
	both("DELETE", "contact-lists/{id}", "ai", "campaigns", a.listDelete)
	both("GET", "contact-lists/{id}/contacts", "ai", "campaigns", a.contactList)
	both("POST", "contact-lists/{id}/contacts", "ai", "campaigns", a.contactAdd)
	both("DELETE", "contact-lists/{id}/contacts", "ai", "campaigns", a.contactClear)

	// campaigns
	both("GET", "campaigns", "ai", "campaigns", a.campList)
	both("POST", "campaigns", "ai", "campaigns", a.campSave)
	both("GET", "campaigns/{id}", "ai", "campaigns", a.campGet)
	both("PUT", "campaigns/{id}", "ai", "campaigns", a.campSave)
	both("DELETE", "campaigns/{id}", "ai", "campaigns", a.campDelete)
	both("POST", "campaigns/{id}/{action}", "ai", "campaigns", a.campControl)
	both("POST", "campaigns/{id}/numbers", "ai", "campaigns", a.campNumbers)
	both("POST", "campaigns/{id}/audio", "ai", "campaigns", a.campAudio)
	both("POST", "campaigns/{id}/tts", "ai", "campaigns", a.campTTS)
	both("GET", "campaigns/{id}/audio.wav", "ai", "campaigns", a.campAudioFile)
	both("GET", "campaigns/{id}/calls", "ai", "campaigns", a.campCalls)
	both("GET", "campaigns/{id}/calls.csv", "ai", "campaigns", a.campCallsCSV)
	both("GET", "dnc", "ai", "campaigns", a.dncList)
	both("POST", "dnc", "ai", "campaigns", a.dncAdd)
	both("DELETE", "dnc/{number}", "ai", "campaigns", a.dncDelete)

	// AI plans and the dialer's line settings (ai_plans.go)
	a.aiPlanRoutes(mux, staff, cust)

	// Asterisk's side of a campaign call: the random per-call token is the password
	mux.HandleFunc("GET /api/dialer/hook/{id}/{token}", a.dialerHook)
	mux.HandleFunc("GET /api/dialer/audio/{id}/{file}", a.dialerAudio)
}

// ---------------------------------------------------------------- shared helpers

// dlRows runs a query and returns its rows as maps (bytes become strings).
func dlRows(ctx context.Context, db *sql.DB, q string, args ...any) ([]map[string]any, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	out := []map[string]any{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(map[string]any, len(cols))
		for i, c := range cols {
			if b, isB := vals[i].([]byte); isB {
				m[c] = string(b)
			} else {
				m[c] = vals[i]
			}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func dlCount(ctx context.Context, db *sql.DB, q string, args ...any) int64 {
	var n int64
	db.QueryRowContext(ctx, q, args...).Scan(&n)
	return n
}

// readBody decodes a JSON body up to n bytes.
func readBody(w http.ResponseWriter, r *http.Request, n int64, v any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, n))
	if err := dec.Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "The request body is not valid JSON (or is too large).")
		return false
	}
	return true
}

func (a *API) dlError(w http.ResponseWriter, err error) {
	var pe dialer.ProviderError
	var pay payErr
	switch {
	case errors.As(err, &pay):
		fail(w, http.StatusPaymentRequired, pay.msg)
	case errors.Is(err, dialer.ErrNoKey):
		fail(w, http.StatusConflict, err.Error())
	case errors.As(err, &pe):
		fail(w, http.StatusBadGateway, pe.Error())
	case errors.Is(err, sql.ErrNoRows):
		fail(w, http.StatusNotFound, "Not found.")
	case strings.HasPrefix(err.Error(), "could not reach ElevenLabs"):
		fail(w, http.StatusBadGateway, "Could not reach ElevenLabs. Check the address under AI Setup and the server's internet access.")
	default:
		a.writeError(w, err)
	}
}

func dlDigits(s string) string {
	s = strings.TrimPrefix(strings.TrimSpace(s), "+")
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if r != ' ' && r != '-' && r != '(' && r != ')' && r != '.' {
			return ""
		}
	}
	return b.String()
}

func moneyOf(v any) money.Micro {
	m, _ := money.Parse(fmt.Sprint(v))
	return m
}

// ---------------------------------------------------------------- web dialer

func (a *API) dlAccounts(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx := r.Context()
	where, args := s.filter("s.customer_id")
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		where += " AND (s.username LIKE ? OR c.name LIKE ?)"
		args = append(args, "%"+q+"%", "%"+q+"%")
	}
	rows, err := dlRows(ctx, a.DB, `SELECT s.id, s.username, s.alias, s.callerid, s.status, c.id AS customer_id, c.name AS customer,
			COALESCE(p.name,'') AS plan, c.rate_plan_id AS plan_id, c.status AS customer_status
		FROM sip_accounts s JOIN customers c ON c.id=s.customer_id LEFT JOIN rate_plans p ON p.id=c.rate_plan_id
		WHERE 1=1`+where+` ORDER BY s.status='active' DESC, c.name, s.username LIMIT 500`, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows})
}

// sipInScope finds a SIP account the caller may use and returns its customer.
func (a *API) sipInScope(ctx context.Context, s dscope, id int64) (int64, error) {
	where, args := s.filter("customer_id")
	var cust int64
	err := a.DB.QueryRowContext(ctx, `SELECT customer_id FROM sip_accounts WHERE id=?`+where, append([]any{id}, args...)...).Scan(&cust)
	return cust, err
}

func (a *API) dlLine(w http.ResponseWriter, r *http.Request, s dscope) { a.dlLineOut(w, r, s, false) }

func (a *API) dlLineReset(w http.ResponseWriter, r *http.Request, s dscope) {
	a.dlLineOut(w, r, s, true)
}

func (a *API) dlLineOut(w http.ResponseWriter, r *http.Request, s dscope, reset bool) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	if sipHidden(r) || !s.portal() && !showSecrets(r, "dialer") {
		fail(w, http.StatusForbidden, msgHidden+" The line's password lets anyone call on the customer's balance.")
		return
	}
	ctx := r.Context()
	if _, err := a.sipInScope(ctx, s, id); err != nil {
		fail(w, http.StatusNotFound, "SIP account not found.")
		return
	}
	line, err := dialer.EnsureWebLine(ctx, a.DB, id, reset)
	if errors.Is(err, dialer.ErrLineOff) || errors.Is(err, dialer.ErrNameLong) {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if reset {
		a.dlAudit(s, "dialer.line.reset", line.Endpoint, "")
	}
	ok(w, a.WebDialerConfig(r, line))
}

// WebDialerConfig is what dialerWidget() needs for one line. The reseller portal can reuse it.
func (a *API) WebDialerConfig(r *http.Request, line dialer.WebLine) map[string]any {
	set, _ := store.Settings(r.Context(), a.DB)
	ws := strings.TrimSpace(set["webrtc_ws_url"])
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if ws == "" {
		// same address as the page: the switch passes the socket on to Asterisk (dlSocket)
		scheme := "ws"
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "wss"
		}
		path := "/api/dialer/ws"
		if strings.HasPrefix(r.URL.Path, "/api/portal/") {
			path = "/api/portal/dialer/ws"
		} else if strings.HasPrefix(r.URL.Path, "/api/reseller/") {
			path = "/api/reseller/dialer/ws"
		}
		ws = scheme + "://" + r.Host + path
	}
	domain := host
	if i := strings.Index(ws, "://"); i >= 0 {
		rest := ws[i+3:]
		if j := strings.IndexAny(rest, ":/"); j >= 0 {
			rest = rest[:j]
		}
		if rest != "" {
			domain = rest
		}
	}
	ice := []string{}
	for _, u := range strings.FieldsFunc(set["webrtc_ice_servers"], func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		if strings.HasPrefix(u, "stun:") || strings.HasPrefix(u, "turn:") || strings.HasPrefix(u, "turns:") {
			ice = append(ice, u)
		}
	}
	var callerid, plan, customer string
	a.DB.QueryRowContext(r.Context(), `SELECT s.callerid, COALESCE(p.name,''), c.name FROM sip_accounts s JOIN customers c ON c.id=s.customer_id
		LEFT JOIN rate_plans p ON p.id=c.rate_plan_id WHERE s.id=?`, line.SIPID).Scan(&callerid, &plan, &customer)
	return map[string]any{
		"ws_url": ws, "domain": domain, "user": line.Endpoint, "password": line.Secret, "sip_id": line.SIPID,
		"sip_username": line.SIPUser, "display": line.SIPUser, "ice_servers": ice, "callerid": callerid, "plan": plan, "customer": customer,
	}
}

func (a *API) dlRecent(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx := r.Context()
	id, _ := strconv.ParseInt(r.URL.Query().Get("sip_id"), 10, 64)
	if _, err := a.sipInScope(ctx, s, id); err != nil {
		fail(w, http.StatusNotFound, "SIP account not found.")
		return
	}
	limit := clampInt(r.URL.Query().Get("limit"), 20, 1, 200)
	rows, err := dlRows(ctx, a.DB, `SELECT id, started_at, direction, src, dst, duration, billsec, disposition, charge FROM cdrs
		WHERE sip_account_id=? ORDER BY started_at DESC, id DESC LIMIT ?`, id, limit+1)
	if err != nil {
		serverError(w, err)
		return
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	ok(w, map[string]any{"rows": rows, "has_more": more, "server_today": clock.Day(time.Now())})
}
