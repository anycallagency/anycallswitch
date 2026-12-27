// Package api is the JSON API behind the web panel. Every screen uses it,
// so everything in the panel can also be scripted (with an API key).
package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"

	"anycall-switch/internal/agi"
	"anycall-switch/internal/ami"
	"anycall-switch/internal/currency"
	"anycall-switch/internal/jobs"
	"anycall-switch/internal/money"
	"anycall-switch/internal/notify"
	"anycall-switch/internal/pjsip"
)

type API struct {
	DB      *sql.DB
	Engine  *agi.Engine
	AMI     *ami.Client
	Notify  *notify.Sender
	Backups *jobs.Backups
	Jobs    *jobs.Runner
	Version string
	DataDir string
	// Fail2ban is the command that talks to fail2ban, e.g. "sudo -n /usr/bin/fail2ban-client".
	Fail2ban string
	// PayAPI overrides payment provider addresses in tests.
	StripeAPI, PayPalAPI string

	translateOff atomic.Bool // Settings → Google Translate button turned off (translate.go)

	lim       *limiter
	portalLim *limiter
	dummyHash []byte

	stirDay stirDay // counts for the STIR/SHAKEN pages (stir_plan.go)

	voices     sync.Map      // customer id -> *voiceGate (ivr_audio.go)
	stockTurns sync.Map      // customer id -> chan struct{} (readStock in ivr.go)
	uploads    sync.Map      // customer id -> bool, a sound file is on its way (readWAV in ivr_audio.go)
	wavReads   chan struct{} // sound files read at the same time
	wavTurn    chan struct{} // one sound file at a time is converted
}

func New(db *sql.DB, eng *agi.Engine, version string) *API {
	h, _ := bcrypt.GenerateFromPassword([]byte("timing-equaliser"), 12)
	return &API{DB: db, Engine: eng, Version: version, dummyHash: h,
		lim: &limiter{hits: map[string][]time.Time{}}, portalLim: &limiter{hits: map[string][]time.Time{}},
		StripeAPI: "https://api.stripe.com", wavReads: make(chan struct{}, 2), wavTurn: make(chan struct{}, 1)}
}

// ---------------------------------------------------------------- helpers

func ok(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func serverError(w http.ResponseWriter, err error) {
	log.Printf("api error: %v", err)
	fail(w, http.StatusInternalServerError, "Something went wrong on the server. The details are in the server log.")
}

// dbError turns common database refusals into plain messages.
func dbError(w http.ResponseWriter, err error) {
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		switch me.Number {
		case 1062:
			fail(w, http.StatusConflict, "That already exists. Use a different name, number or prefix.")
			return
		case 1451:
			fail(w, http.StatusConflict, "This is still in use. Remove what uses it first.")
			return
		case 1452:
			fail(w, http.StatusBadRequest, "A linked item does not exist.")
			return
		case 1406:
			fail(w, http.StatusBadRequest, "A value is too long.")
			return
		}
	}
	serverError(w, err)
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "The request body is not valid JSON.")
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusBadRequest, "Bad id.")
		return 0, false
	}
	return id, true
}

func intOf(v any) int64 {
	switch t := v.(type) {
	case int64:
		return t
	case string:
		n, _ := strconv.ParseInt(t, 10, 64)
		return n
	}
	return 0
}

// errSIPReserved: names that belong to the switch's own Asterisk endpoints (see pjsip.ReservedName)
const errSIPReserved = "That SIP username is reserved for the switch (names starting carrier-, numprov-, web-, acs-, anycall-, transport-, or anonymous). Pick another."

var (
	reUsername = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,40}$`)
	reDigits   = regexp.MustCompile(`^[0-9]+$`)
	reNumber   = regexp.MustCompile(`^\+?[0-9]{2,20}$`)
)

// ---------------------------------------------------------------- resources

func (a *API) resources() []*resource {
	syncCarrier := func(ctx context.Context, id int64, old map[string]any) error {
		if err := pjsip.SyncCarrier(ctx, a.DB, id); err != nil {
			return err
		}
		var reg int
		a.DB.QueryRowContext(ctx, `SELECT register FROM carriers WHERE id=?`, id).Scan(&reg)
		if reg == 1 || (old != nil && intOf(old["register"]) == 1) {
			a.reloadRegistrations(ctx)
		}
		return nil
	}
	digitsOnly := func(name string) func(context.Context, *http.Request, int64, map[string]any) error {
		return func(_ context.Context, _ *http.Request, _ int64, v map[string]any) error {
			if s, ok := v[name].(string); ok && s != "" && !reDigits.MatchString(s) {
				return badInput("%s must be digits only.", label(name))
			}
			return nil
		}
	}
	return []*resource{
		{Path: "customers", Table: "customers", Screen: "customers", HasCreated: true, CustCol: "id", Import: true, Batch: true,
			Search: []string{"name", "username", "email", "company", "phone", "telegram", "whatsapp"},
			Fields: []field{
				{Name: "name", Kind: kStr, Required: true, Max: 120},
				{Name: "username", Kind: kStr, ReadOnly: true, Max: 32},
				{Name: "email", Kind: kStr, Max: 160},
				{Name: "company", Kind: kStr, Max: 160},
				{Name: "phone", Kind: kStr, Max: 40},
				{Name: "address", Kind: kStr, Max: 200},
				{Name: "city", Kind: kStr, Max: 80},
				{Name: "country", Kind: kStr, Max: 80},
				{Name: "vat_number", Kind: kStr, Max: 40},
				{Name: "telegram_chat_id", Kind: kStr, Max: 32},
				{Name: "telegram", Kind: kStr, Max: 64},
				{Name: "whatsapp", Kind: kStr, Max: 32},
				{Name: "billing", Kind: kEnum, Enum: []string{"prepaid", "postpaid"}, Filter: true},
				{Name: "balance", Kind: kMoney, ReadOnly: true, Signed: true},
				{Name: "credit_limit", Kind: kMoney},
				{Name: "currency", Kind: kStr, Max: 3},
				{Name: "rate_plan_id", Kind: kInt, Filter: true},
				{Name: "max_channels", Kind: kInt},
				{Name: "cps_limit", Kind: kInt},
				{Name: "max_sip_accounts", Kind: kInt},
				{Name: "expires_on", Kind: kDate},
				{Name: "low_balance_alert", Kind: kMoney},
				{Name: "restriction", Kind: kEnum, Enum: []string{"off", "block_listed", "only_listed"}},
				{Name: "account_manager_id", Kind: kInt, Filter: true},
				// set only through Resellers (link/unlink), which refuses taking a customer from another reseller
				{Name: "reseller_id", Kind: kInt, ReadOnly: true, Filter: true},
				{Name: "portal_enabled", Kind: kBool, Filter: true},
				{Name: "status", Kind: kEnum, Enum: []string{"active", "suspended"}, Filter: true},
			},
			Check: func(ctx context.Context, r *http.Request, id int64, v map[string]any) error {
				if _, set := v["account_manager_id"]; set && currentUser(r).OwnOnly {
					return badInput("You can only manage your own customers, so you cannot change the account manager.")
				}
				if c, has := v["currency"].(string); has && strings.TrimSpace(c) != "" {
					c = strings.ToUpper(strings.TrimSpace(c))
					v["currency"] = c
					if !currency.Known(c) {
						var same int // older versions took any text: it stays valid while nobody changes it
						a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM customers WHERE id=? AND currency=?`, id, c).Scan(&same)
						if same == 0 {
							return badInput("Currency must be a 3-letter code like USD or EUR.")
						}
					}
				} else if has || id == 0 {
					v["currency"] = currency.Code()
				}
				if e, ok := v["email"].(string); ok && e != "" && !strings.Contains(e, "@") {
					return badInput("Email must be an address like name@example.com.")
				}
				if e, ok := v["email"].(string); ok && e != "" {
					var n int
					a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM customers WHERE email=? AND id<>?`, e, id).Scan(&n)
					if n > 0 {
						return badInput("Another customer already uses this email. Emails sign customers in to the portal, so each must be different.")
					}
				}
				return nil
			},
			OnSaved: func(ctx context.Context, id int64, old map[string]any) error {
				if old == nil {
					a.startingCredit(ctx, id)
				}
				return pjsip.SyncCustomer(ctx, a.DB, id) // suspending takes every line off Asterisk at once
			},
			Delete:    a.removeCustomer,
			OnDeleted: func(ctx context.Context, _ map[string]any) error { return pjsip.Prune(ctx, a.DB) },
		},
		{Path: "sip-accounts", Table: "sip_accounts", Screen: "sip", HasCreated: true, CustCol: "customer_id", Import: true, Batch: true,
			Search: []string{"username", "alias", "callerid", "ip_allow", "description"},
			Fields: []field{
				{Name: "customer_id", Kind: kInt, Required: true, Filter: true},
				{Name: "username", Kind: kStr, Required: true, Max: 40},
				{Name: "alias", Kind: kStr, Max: 20},
				{Name: "secret", Kind: kStr, Max: 64, EditOnly: true},
				{Name: "auth_type", Kind: kEnum, Enum: []string{"password", "ip"}, Filter: true},
				{Name: "ip_allow", Kind: kStr, Max: 255},
				{Name: "callerid", Kind: kStr, Max: 40},
				{Name: "tech_prefix", Kind: kStr, Max: 20},
				{Name: "max_channels", Kind: kInt},
				{Name: "codecs", Kind: kStr, Max: 80},
				{Name: "nat", Kind: kEnum, Enum: []string{"yes", "no"}},
				{Name: "dtmf_mode", Kind: kEnum, Enum: []string{"rfc4733", "inband", "info", "auto"}},
				{Name: "qualify_seconds", Kind: kInt},
				{Name: "max_contacts", Kind: kInt},
				{Name: "deny", Kind: kStr, Max: 255},
				{Name: "permit", Kind: kStr, Max: 255},
				{Name: "description", Kind: kStr, Max: 160},
				{Name: "status", Kind: kEnum, Enum: []string{"active", "disabled"}, Filter: true},
			},
			Check: func(ctx context.Context, r *http.Request, id int64, v map[string]any) error {
				if u, ok := v["username"].(string); ok && !reUsername.MatchString(u) {
					return badInput("Username must be 3 to 40 letters, digits, dots, dashes or underscores.")
				}
				if u, ok := v["username"].(string); ok && pjsip.ReservedName(u) {
					return badInput(errSIPReserved)
				}
				if s, ok := v["alias"].(string); ok && s != "" && !reDigits.MatchString(s) {
					return badInput("Short number must be digits only.")
				}
				if s, ok := v["tech_prefix"].(string); ok && s != "" && !reDigits.MatchString(s) {
					return badInput("Tech prefix must be digits only.")
				}
				if s, ok := v["secret"].(string); ok && s == "" && id > 0 {
					delete(v, "secret") // an empty box keeps the stored password
				}
				if s, ok := v["secret"].(string); ok && s != "" && len(s) < 8 {
					return badInput("Use at least 8 characters for the SIP password.")
				}
				if id == 0 {
					if cid, ok := v["customer_id"].(int64); ok {
						var limit, have int
						a.DB.QueryRowContext(ctx, `SELECT max_sip_accounts, (SELECT COUNT(*) FROM sip_accounts WHERE customer_id=?) FROM customers WHERE id=?`, cid, cid).Scan(&limit, &have)
						if limit > 0 && have >= limit {
							return badInput("This customer may have at most %d SIP accounts.", limit)
						}
					}
				}
				return nil
			},
			OnSaved: func(ctx context.Context, id int64, old map[string]any) error {
				oldUser := ""
				if old != nil {
					oldUser, _ = old["username"].(string)
				}
				return pjsip.SyncSIPAccount(ctx, a.DB, id, oldUser)
			},
			OnDeleted: func(ctx context.Context, old map[string]any) error {
				u, _ := old["username"].(string)
				return pjsip.RemoveEndpoint(ctx, a.DB, u)
			},
		},
		{Path: "carriers", Table: "carriers", Screen: "carriers", HasCreated: true, Batch: true, Search: []string{"name", "company", "host"},
			Fields: []field{
				{Name: "name", Kind: kStr, Required: true, Max: 80},
				{Name: "company", Kind: kStr, Max: 120},
				{Name: "provider_id", Kind: kInt, Filter: true},
				{Name: "host", Kind: kStr, Required: true, Max: 255},
				{Name: "port", Kind: kInt},
				{Name: "transport", Kind: kEnum, Enum: []string{"udp", "tcp"}},
				{Name: "inbound_ips", Kind: kStr, Max: 500},
				{Name: "username", Kind: kStr, Max: 80},
				{Name: "secret", Kind: kStr, Max: 128, EditOnly: true},
				{Name: "from_user", Kind: kStr, Max: 80},
				{Name: "from_domain", Kind: kStr, Max: 255},
				{Name: "register", Kind: kBool},
				{Name: "tech_prefix", Kind: kStr, Max: 20},
				{Name: "strip_digits", Kind: kInt},
				{Name: "cli_prefix", Kind: kStr, Max: 20},
				{Name: "cli_strip", Kind: kInt},
				{Name: "max_channels", Kind: kInt},
				{Name: "codecs", Kind: kStr, Max: 80},
				{Name: "dtmf_mode", Kind: kEnum, Enum: []string{"rfc4733", "inband", "info", "auto"}},
				{Name: "qualify_seconds", Kind: kInt},
				{Name: "balance", Kind: kMoney, ReadOnly: true, Signed: true},
				{Name: "stop_at_zero", Kind: kBool},
				{Name: "status", Kind: kEnum, Enum: []string{"active", "disabled"}, Filter: true},
			},
			Check: func(ctx context.Context, r *http.Request, id int64, v map[string]any) error {
				if s, ok := v["secret"].(string); ok && s == "" && id > 0 {
					// an empty box keeps the stored password; a trunk that loses its username loses the password too
					if u, set := v["username"].(string); !set || u != "" {
						delete(v, "secret")
					}
				}
				if h, ok := v["host"].(string); ok && strings.ContainsAny(h, " ;,@<>\"") {
					return badInput("Host must be a hostname or IP address only.")
				}
				if s, ok := v["inbound_ips"].(string); ok {
					clean, err := cleanIPList(s)
					if err != nil {
						return badInput("Inbound IPs: %s", err.Error())
					}
					v["inbound_ips"] = clean
				}
				return digitsOnly("tech_prefix")(ctx, r, id, v)
			},
			OnSaved: syncCarrier,
			OnDeleted: func(ctx context.Context, old map[string]any) error {
				return pjsip.RemoveEndpoint(ctx, a.DB, pjsip.CarrierID(intOf(old["id"])))
			},
		},
		{Path: "carrier-rates", Table: "carrier_rates", Screen: "carriers", Batch: true, Search: []string{"prefix", "description"}, Order: "prefix",
			Fields: []field{
				{Name: "carrier_id", Kind: kInt, Required: true, Filter: true},
				{Name: "prefix", Kind: kStr, Required: true, Max: 20},
				{Name: "description", Kind: kStr, Max: 80},
				{Name: "rate", Kind: kMoney, Required: true},
				{Name: "increment", Kind: kInt},
				{Name: "min_seconds", Kind: kInt},
			}, Check: digitsOnly("prefix")},
		{Path: "route-groups", Table: "route_groups", Screen: "routes", HasCreated: true, Search: []string{"name"},
			Fields: []field{
				{Name: "name", Kind: kStr, Required: true, Max: 80},
				{Name: "mode", Kind: kEnum, Enum: []string{"priority", "lcr", "weighted"}},
			}},
		{Path: "rate-plans", Table: "rate_plans", Screen: "plans", HasCreated: true, Search: []string{"name", "tech_prefix"},
			Fields: []field{
				{Name: "name", Kind: kStr, Required: true, Max: 80},
				{Name: "route_group_id", Kind: kInt},
				{Name: "tech_prefix", Kind: kStr, Max: 20},
				{Name: "starting_credit", Kind: kMoney},
				{Name: "geo_enabled", Kind: kBool},
				{Name: "geo_default", Kind: kEnum, Enum: []string{"allow", "block"}},
				{Name: "geo_unknown", Kind: kEnum, Enum: []string{"allow", "block"}},
				{Name: "stir_mode", Kind: kEnum, Enum: []string{"switch", "off"}},
				{Name: "stir_max", Kind: kEnum, Enum: []string{"none", "A", "B", "C"}},
				{Name: "stir_min", Kind: kEnum, Enum: []string{"A", "B", "C"}},
				{Name: "stir_require_ab", Kind: kBool},
				{Name: "stir_verify", Kind: kBool},
				{Name: "stir_verify_action", Kind: kEnum, Enum: []string{"none", "sip403", "sip503"}},
				{Name: "surcharge_annex_id", Kind: kInt, ReadOnly: true},
			},
			Check: func(ctx context.Context, r *http.Request, id int64, v map[string]any) error {
				if err := a.checkPlanStir(ctx, id, v); err != nil {
					return err
				}
				return digitsOnly("tech_prefix")(ctx, r, id, v)
			}},
		// plan page → Prefix routing / Caller ID routing tabs (migration 150)
		{Path: "plan-routes", Table: "plan_routes", Screen: "plans", HasCreated: true, Batch: true, Search: []string{"prefix", "description"}, Order: "match_on, prefix",
			Fields: []field{
				{Name: "plan_id", Kind: kInt, Required: true, Filter: true},
				{Name: "match_on", Kind: kEnum, Enum: []string{"callerid", "dialled"}, Required: true, Filter: true},
				{Name: "prefix", Kind: kStr, Required: true, Max: 20},
				{Name: "route_group_id", Kind: kInt, Required: true, Filter: true},
				{Name: "description", Kind: kStr, Max: 120},
				{Name: "status", Kind: kEnum, Enum: []string{"active", "disabled"}, Filter: true},
			}, Check: digitsOnly("prefix")},
		// plan page → Jurisdiction tab: allow or block a state / province (migration 150)
		{Path: "plan-geo-rules", Table: "plan_geo_rules", Screen: "plans", HasCreated: true, Batch: true, Search: []string{"state", "note"}, Order: "state",
			Fields: []field{
				{Name: "plan_id", Kind: kInt, Required: true, Filter: true},
				{Name: "state", Kind: kStr, Required: true, Max: 4},
				{Name: "action", Kind: kEnum, Enum: []string{"allow", "block"}, Required: true, Filter: true},
				{Name: "note", Kind: kStr, Max: 120},
			}, Check: upperState},
		{Path: "rates", Table: "rates", Screen: "plans", Batch: true, Search: []string{"prefix", "description"}, Order: "prefix",
			Fields: []field{
				{Name: "plan_id", Kind: kInt, Required: true, Filter: true},
				{Name: "prefix", Kind: kStr, Required: true, Max: 20},
				{Name: "description", Kind: kStr, Max: 80},
				{Name: "rate", Kind: kMoney, Required: true},
				{Name: "connect_fee", Kind: kMoney},
				{Name: "increment", Kind: kInt},
				{Name: "min_seconds", Kind: kInt},
				{Name: "free_seconds", Kind: kInt},
				{Name: "route_group_id", Kind: kInt},
				{Name: "status", Kind: kEnum, Enum: []string{"active", "disabled"}, Filter: true},
			}, Check: digitsOnly("prefix")},
		{Path: "destinations", Table: "destinations", Screen: "plans", Import: true, Batch: true, Search: []string{"prefix", "name"}, Order: "prefix",
			Fields: []field{
				{Name: "prefix", Kind: kStr, Required: true, Max: 20},
				{Name: "name", Kind: kStr, Required: true, Max: 80},
			}, Check: digitsOnly("prefix")},
		{Path: "customer-rates", Table: "customer_rates", Screen: "customers", CustCol: "customer_id", Import: true, Batch: true,
			Search: []string{"prefix", "description"}, Order: "prefix",
			Fields: []field{
				{Name: "customer_id", Kind: kInt, Required: true, Filter: true},
				{Name: "prefix", Kind: kStr, Required: true, Max: 20},
				{Name: "description", Kind: kStr, Max: 80},
				{Name: "rate", Kind: kMoney, Required: true},
				{Name: "connect_fee", Kind: kMoney},
				{Name: "increment", Kind: kInt},
				{Name: "min_seconds", Kind: kInt},
			}, Check: digitsOnly("prefix")},
		{Path: "caller-ids", Table: "caller_ids", Screen: "customers", CustCol: "customer_id", HasCreated: true, Import: true, Batch: true,
			Search: []string{"number", "name", "description"},
			Fields: []field{
				{Name: "customer_id", Kind: kInt, Required: true, Filter: true},
				{Name: "number", Kind: kStr, Required: true, Max: 40},
				{Name: "name", Kind: kStr, Max: 80},
				{Name: "description", Kind: kStr, Max: 160},
				{Name: "status", Kind: kEnum, Enum: []string{"active", "disabled"}, Filter: true},
			},
			Check: func(_ context.Context, _ *http.Request, _ int64, v map[string]any) error {
				if n, ok := v["number"].(string); ok && !reNumber.MatchString(n) {
					return badInput("Caller ID must be a phone number of 2 to 20 digits.")
				}
				return nil
			}},
		{Path: "number-rules", Table: "number_rules", Screen: "customers", CustCol: "customer_id", HasCreated: true, Import: true, Batch: true,
			Search: []string{"prefix", "description"}, Order: "prefix",
			Fields: []field{
				{Name: "customer_id", Kind: kInt, Required: true, Filter: true},
				{Name: "prefix", Kind: kStr, Required: true, Max: 40},
				{Name: "description", Kind: kStr, Max: 160},
			}, Check: digitsOnly("prefix")},
		{Path: "customer-notes", Table: "customer_notes", Screen: "customers", CustCol: "customer_id", HasCreated: true, Search: []string{"note"},
			Fields: []field{
				{Name: "customer_id", Kind: kInt, Required: true, Filter: true},
				{Name: "note", Kind: kStr, Required: true, Max: 5000},
				{Name: "created_by", Kind: kStr, ReadOnly: true},
			},
			Check: func(_ context.Context, r *http.Request, id int64, v map[string]any) error {
				if id == 0 {
					v["created_by"] = currentUser(r).Username
				}
				return nil
			}},
		{Path: "payment-methods", Table: "payment_methods", Screen: "billing", HasCreated: true,
			Fields: []field{
				{Name: "provider", Kind: kEnum, Required: true, Enum: []string{"stripe", "paypal", "manual"}},
				{Name: "name", Kind: kStr, Required: true, Max: 80},
				{Name: "min_amount", Kind: kMoney},
				{Name: "max_amount", Kind: kMoney},
				{Name: "fee_percent", Kind: kDec},
				{Name: "public_key", Kind: kStr, Max: 255},
				{Name: "secret_key", Kind: kStr, Max: 255, Secret: true},
				{Name: "webhook_secret", Kind: kStr, Max: 255, Secret: true},
				{Name: "sandbox", Kind: kBool},
				{Name: "instructions", Kind: kStr, Max: 2000},
				{Name: "manual_kind", Kind: kEnum, Enum: []string{"bank", "crypto"}},
				{Name: "coin", Kind: kStr, Max: 16},
				{Name: "network", Kind: kStr, Max: 40},
				{Name: "address", Kind: kStr, Max: 160},
				{Name: "status", Kind: kEnum, Enum: []string{"active", "disabled"}},
			},
			Check: a.checkPaymentMethod},
		{Path: "vouchers", Table: "vouchers", Screen: "billing", HasCreated: true, Batch: true, Search: []string{"code", "tag"},
			Fields: []field{
				{Name: "code", Kind: kStr, ReadOnly: true, EditOnly: true}, // whoever has the code has the money
				{Name: "amount", Kind: kMoney, ReadOnly: true},
				{Name: "rate_plan_id", Kind: kInt},
				{Name: "tag", Kind: kStr, Max: 80, Filter: true},
				{Name: "used_by", Kind: kInt, ReadOnly: true, Filter: true},
				{Name: "used_at", Kind: kStr, ReadOnly: true},
			}},
		{Path: "alarms", Table: "alarms", Screen: "settings", HasCreated: true,
			Fields: []field{
				{Name: "kind", Kind: kEnum, Required: true, Enum: []string{"asr_below", "acd_below", "no_calls", "carrier_failures", "carrier_balance", "failed_logins"}},
				{Name: "period_minutes", Kind: kInt},
				{Name: "threshold", Kind: kDec},
				{Name: "min_calls", Kind: kInt},
				{Name: "carrier_id", Kind: kInt},
				{Name: "email", Kind: kStr, Max: 200},
				{Name: "telegram_chat_id", Kind: kStr, Max: 32},
				{Name: "status", Kind: kEnum, Enum: []string{"active", "disabled"}},
				{Name: "last_checked_at", Kind: kStr, ReadOnly: true},
				{Name: "last_fired_at", Kind: kStr, ReadOnly: true},
				{Name: "last_value", Kind: kStr, ReadOnly: true},
			},
			Check: func(_ context.Context, _ *http.Request, _ int64, v map[string]any) error {
				if p, ok := v["period_minutes"].(int64); ok && (p < 5 || p > 10080) {
					return badInput("Period must be between 5 minutes and 7 days (10080 minutes).")
				}
				return nil
			}},
		{Path: "staff-roles", Table: "staff_roles", Screen: "staff", HasCreated: true,
			Fields: []field{
				{Name: "name", Kind: kStr, Required: true, Max: 64},
				{Name: "permissions", Kind: kStr, Required: true, Max: 2000},
				{Name: "hide_prices", Kind: kBool},
			},
			Check: func(_ context.Context, _ *http.Request, _ int64, v map[string]any) error {
				if s, ok := v["permissions"].(string); ok {
					m := map[string]string{}
					if json.Unmarshal([]byte(s), &m) != nil {
						return badInput("Permissions must be a JSON object such as {\"customers\":\"edit\"}.")
					}
					for k, p := range m {
						if !contains(Screens, k) || (p != "none" && p != "view" && p != "edit") {
							return badInput("Permission %q: %q is not allowed.", k, p)
						}
					}
				}
				return nil
			}},
	}
}

// startingCredit gives a new customer the plan's starting credit.
func (a *API) startingCredit(ctx context.Context, custID int64) {
	var credit sql.NullString
	a.DB.QueryRowContext(ctx, `SELECT p.starting_credit FROM customers c JOIN rate_plans p ON p.id=c.rate_plan_id WHERE c.id=?`, custID).Scan(&credit)
	a.DB.ExecContext(ctx, `UPDATE customers SET low_balance_alert=COALESCE((SELECT v FROM settings WHERE k='default_low_balance_alert'),0)
		WHERE id=? AND low_balance_alert=0`, custID)
	amt, _ := money.Parse(credit.String)
	if amt <= 0 {
		return
	}
	a.credit(ctx, custID, amt, "starting", "Starting credit of the rate plan", "system", true)
}

// reloadRegistrations asks Asterisk to re-read carrier registrations.
func (a *API) reloadRegistrations(ctx context.Context) {
	if !a.AMI.Connected() {
		return
	}
	c, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := a.AMI.Command(c, "module reload res_pjsip_outbound_registration.so"); err != nil {
		log.Printf("registration reload: %v", err)
	}
}

// ---------------------------------------------------------------- routes

// mount registers the generic list/get/create/update/delete (+batch, +import) endpoints of one resource.
func (a *API) mount(mux *http.ServeMux, res *resource) {
	g := a.guard
	p := "/api/" + res.Path
	mux.HandleFunc("GET "+p, g(res.Screen, a.list(res)))
	if res.Path != "vouchers" {
		mux.HandleFunc("POST "+p, g(res.Screen, a.create(res)))
	}
	mux.HandleFunc("GET "+p+"/{id}", g(res.Screen, a.get(res)))
	mux.HandleFunc("PATCH "+p+"/{id}", g(res.Screen, a.update(res)))
	mux.HandleFunc("DELETE "+p+"/{id}", g(res.Screen, a.remove(res)))
	if res.Batch {
		mux.HandleFunc("POST "+p+"/batch", g(res.Screen, a.batch(res)))
	}
	if res.Import {
		mux.HandleFunc("POST "+p+"/import", g(res.Screen, a.importCSV(res)))
	}
}

// Handler returns the whole HTTP surface: /api/* plus the panel files.
func (a *API) Handler(panel fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/login", a.login)
	mux.HandleFunc("POST /api/logout", a.logout)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		ok(w, map[string]any{"ok": true, "version": a.Version})
	})
	g := a.guard
	mux.HandleFunc("GET /api/me", g("", a.me))
	mux.HandleFunc("POST /api/password", g("", a.changePassword))
	mux.HandleFunc("GET /api/anycall-news", g("", a.newsList))
	mux.HandleFunc("GET /api/anycall-news/telegram", g("", a.newsTelegram))
	mux.HandleFunc("POST /api/anycall-news/{id}/read", g("", a.newsRead))

	for _, res := range a.resources() {
		a.mount(mux, res)
	}
	a.numbersRoutes(mux)   // inbound numbers, IVR, KYC (numbers.go)
	a.messagingRoutes(mux) // SMS and eSIM (messaging.go)
	a.anycallRoutes(mux)   // Connect Any Call: SMS + eSIM from one API key (anycall_link.go)
	a.planTabRoutes(mux)   // plan page: overview counts and "what would this call do?" (plan_tabs.go)
	a.v03Routes(mux)       // public brand (v03.go)
	a.ratesRoutes(mux)     // prefix rates, surcharges, imports, LERG, providers, provider rates/refill (mod_rates.go)
	a.securityRoutes(mux)  // caller-ID / number / NPA-NXX lists and groups, pools, account security (mod_security.go)
	a.clientsRoutes(mux)   // resellers, reseller portal API, app users (mod_clients.go)
	a.mobileAppRoutes(mux) // the Any Call app on this server: /api/mobile/*.php (mobile_app.go)
	a.dialerRoutes(mux)    // web dialer, AI setup, P1 campaigns (mod_dialer.go)
	a.systemRoutes(mux)    // tickets, announcements, promotions, branding, mail, templates, telegram, recordings, events (mod_system.go)
	a.stirRoutes(mux)      // STIR/SHAKEN, servers and IPs, security center, abuse reports, deletion requests (mod_stir.go)
	// customers and money
	mux.HandleFunc("POST /api/customers/bulk", g("customers", a.bulkCustomers))
	mux.HandleFunc("POST /api/customers/{id}/topup", g("billing", a.topup))
	mux.HandleFunc("GET /api/deleted-customers", g("customers", a.deletedCustomers))
	mux.HandleFunc("POST /api/deleted-customers/{id}/erase", g("customers", a.deletedCustomerErase))
	mux.HandleFunc("GET /api/customers/{id}/ledger", g("customers", a.ledger))
	mux.HandleFunc("POST /api/customers/{id}/portal", g("customers", a.setPortal))
	mux.HandleFunc("POST /api/customers/{id}/login-as", g("customers", a.portalLoginAs))
	mux.HandleFunc("POST /api/customers/{id}/voucher", g("billing", a.redeemForCustomer))
	mux.HandleFunc("POST /api/sip-accounts/bulk", g("sip", a.bulkSIP))
	mux.HandleFunc("GET /api/ledger", g("billing", a.ledgerAll))
	mux.HandleFunc("GET /api/ledger/{id}", g("billing", a.ledgerEntry))
	mux.HandleFunc("PATCH /api/ledger/{id}", g("billing", a.ledgerUpdate))
	mux.HandleFunc("POST /api/ledger/{id}/receipt", g("billing", a.receiptUpload))
	mux.HandleFunc("GET /api/ledger/{id}/receipt", g("billing", a.receiptDownload))
	mux.HandleFunc("GET /api/payments", g("billing", a.paymentsList))
	mux.HandleFunc("POST /api/payments/{id}/approve", g("billing", a.paymentApprove))
	mux.HandleFunc("POST /api/payments/{id}/reject", g("billing", a.paymentReject))
	mux.HandleFunc("POST /api/vouchers/generate", g("billing", a.vouchersGenerate))
	// routing
	mux.HandleFunc("GET /api/route-groups/{id}/carriers", g("routes", a.groupCarriers))
	mux.HandleFunc("PUT /api/route-groups/{id}/carriers", g("routes", a.setGroupCarriers))
	mux.HandleFunc("POST /api/rate-plans/{id}/import", g("plans", a.importRates("rates", "plan_id", true)))
	mux.HandleFunc("POST /api/rate-plans/{id}/adjust", g("plans", a.adjustRates))
	mux.HandleFunc("POST /api/carriers/{id}/import", g("carriers", a.importRates("carrier_rates", "carrier_id", false)))
	mux.HandleFunc("POST /api/carriers/{id}/topup", g("carriers", a.carrierTopup))
	mux.HandleFunc("GET /api/carriers/{id}/ledger", g("carriers", a.carrierLedger))
	mux.HandleFunc("GET /api/carriers-live", g("carriers", a.carriersLive))
	// numbers
	mux.HandleFunc("GET /api/dashboard", g("dashboard", a.dashboard))
	mux.HandleFunc("GET /api/dashboard/volume", g("dashboard", a.dashVolume))
	mux.HandleFunc("GET /api/stats", g("dashboard", a.stats))
	mux.HandleFunc("GET /api/checks", g("dashboard", a.checks))
	mux.HandleFunc("GET /api/reports/summary", g("reports", a.summary))
	mux.HandleFunc("GET /api/reports/carrier-health", g("reports", a.carrierHealth))
	mux.HandleFunc("GET /api/cdrs", g("cdrs", a.cdrs))
	mux.HandleFunc("GET /api/cdrs/{id}/diagnose", g("cdrs", a.diagnose))
	mux.HandleFunc("GET /api/calls/live", g("live", a.liveCalls))
	mux.HandleFunc("POST /api/calls/live/{id}/hangup", g("live", a.liveHangup))
	mux.HandleFunc("POST /api/calls/live/{id}/listen", g("live", a.liveListen))
	// system
	mux.HandleFunc("GET /api/settings", g("settings", a.getSettings))
	mux.HandleFunc("PUT /api/settings", g("settings", a.putSettings))
	mux.HandleFunc("GET /api/settings/currency", g("settings", a.currencyGet))
	mux.HandleFunc("PUT /api/settings/currency", g("settings", a.currencyPut))
	mux.HandleFunc("GET /api/portal-sections", g("settings", a.portalSectionsGet))
	mux.HandleFunc("PUT /api/portal-sections", g("settings", a.portalSectionsPut))
	mux.HandleFunc("POST /api/settings/test-email", g("settings", a.testEmail))
	mux.HandleFunc("POST /api/settings/test-telegram", g("settings", a.testTelegram))
	mux.HandleFunc("GET /api/email-templates", g("settings", a.templates))
	mux.HandleFunc("PUT /api/email-templates/{k}", g("settings", a.putTemplate))
	mux.HandleFunc("GET /api/notifications", g("settings", a.notifications))
	mux.HandleFunc("POST /api/alarms/{id}/check", g("settings", a.alarmCheck))
	// a backup is the whole database, secrets included: signed-in staff who may edit settings, never an API key
	mux.HandleFunc("GET /api/backups", g("settings", a.staffEditor("settings", a.backupList)))
	mux.HandleFunc("POST /api/backups", g("settings", a.staffEditor("settings", a.backupCreate)))
	mux.HandleFunc("GET /api/backups/{name}", g("settings", a.staffEditor("settings", a.backupDownload)))
	mux.HandleFunc("DELETE /api/backups/{name}", g("settings", a.staffEditor("settings", a.backupDelete)))
	mux.HandleFunc("GET /api/security/blocked", g("settings", a.blockedList))
	mux.HandleFunc("POST /api/security/unban", g("settings", a.unban))
	mux.HandleFunc("POST /api/security/ban", g("settings", a.ban))
	mux.HandleFunc("GET /api/audit", g("staff", a.auditList))
	mux.HandleFunc("GET /api/admins", g("staff", a.listAdmins))
	mux.HandleFunc("POST /api/admins", g("staff", a.createAdmin))
	mux.HandleFunc("PATCH /api/admins/{id}", g("staff", a.updateAdmin))
	mux.HandleFunc("DELETE /api/admins/{id}", g("staff", a.deleteAdmin))
	mux.HandleFunc("GET /api/api-keys", g("staff", a.apiKeys))
	mux.HandleFunc("POST /api/api-keys", g("staff", a.apiKeyCreate))
	mux.HandleFunc("PATCH /api/api-keys/{id}", g("staff", a.apiKeyUpdate))
	mux.HandleFunc("DELETE /api/api-keys/{id}", g("staff", a.apiKeyDelete))
	mux.HandleFunc("GET /api/lookups", g("", a.lookups))
	// customer portal
	a.portalRoutes(mux)
	mux.HandleFunc("GET /api/", func(w http.ResponseWriter, r *http.Request) { fail(w, http.StatusNotFound, "No such API path.") })

	files := http.FileServer(http.FS(panel))
	tags := &staticTags{}
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		// the customer portal is its own single-page app
		// the reseller panel is switched off
		if r.URL.Path == "/reseller" || strings.HasPrefix(r.URL.Path, "/reseller/") || r.URL.Path == "/reseller.html" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/portal" || strings.HasPrefix(r.URL.Path, "/portal/") {
			tags.servePage(w, r, panel, "portal.html")
			return
		}
		// single-page app: unknown paths get index.html
		if r.URL.Path != "/" {
			if _, err := fs.Stat(panel, strings.TrimPrefix(r.URL.Path, "/")); err != nil {
				tags.servePage(w, r, panel, "index.html")
				return
			}
		}
		if r.URL.Path == "/" || strings.HasSuffix(r.URL.Path, ".html") {
			name := strings.TrimPrefix(r.URL.Path, "/")
			if name == "" {
				name = "index.html"
			}
			tags.servePage(w, r, panel, name)
			return
		}
		tags.revalidate(w, panel, r.URL.Path)
		files.ServeHTTP(w, r)
	})
	a.loadTranslate()
	return a.secure(mux)
}
