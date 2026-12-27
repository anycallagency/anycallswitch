package agi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"anycall-switch/internal/anycall"
	"anycall-switch/internal/clock"
	"anycall-switch/internal/currency"
	"anycall-switch/internal/lerg"
	"anycall-switch/internal/money"
	"anycall-switch/internal/pjsip"
	"anycall-switch/internal/rating"
	"anycall-switch/internal/stir"
	"anycall-switch/internal/store"
	"anycall-switch/internal/text"
)

// Q.850 causes we answer with. Asterisk maps them to SIP codes.
const (
	causeNoRoute     = 3  // 404 no route to destination
	causeRejected    = 21 // 403 call rejected (no credit, suspended, blocked)
	causeCongestion  = 34 // 503 no circuit available (channel limits, all carriers failed)
	causeNormalClear = 16
)

// LiveCall is a call in progress, shown on the Live calls screen.
type LiveCall struct {
	ID         string    `json:"id"`
	Channel    string    `json:"channel"`
	CustomerID int64     `json:"customer_id"`
	Customer   string    `json:"customer"`
	SIPAccount string    `json:"sip_account"`
	Src        string    `json:"src"`
	Dst        string    `json:"dst"`
	Carrier    string    `json:"carrier"`
	CarrierID  int64     `json:"carrier_id"`
	SellRate   string    `json:"sell_rate"`
	MaxSeconds int       `json:"max_seconds"`
	StartedAt  time.Time `json:"started_at"`

	// bookkeeping (opencalls.go), guarded by Engine.mu
	uid                   string      // Asterisk's unique id of the caller's channel
	hold                  money.Micro // money held while the call runs
	line                  int64       // SIP account whose limit it counts against
	onNet                 bool        // between the customer's own lines: outside the customer's limit
	rec                   callRecord  // as saved before the last Dial
	fwd                   *callRecord
	try                   attempt
	ivr                   *ivrCall // set once an IVR answered the call (ivrcall.go)
	saved, closed, orphan bool
	answered, seen        time.Time    // when the called side picked up; the last proof the call was up
	noted                 bool         // answered is in the database
	final                 []callRecord // the finished records, still to be written
	fails                 int          // how often the database refused them
	retry                 time.Time    // not before this
	off                   bool         // its channels are free again and it left Live Calls
}

type Engine struct {
	DB *sql.DB

	mu        sync.Mutex
	live      map[string]*LiveCall
	byUID     map[string]*LiveCall  // by Asterisk's unique id: the same calls, and ended ones whose record is not written yet
	reserved  map[int64]money.Micro // money held by calls in progress, per customer
	custCh    map[int64]int
	sipCh     map[int64]int
	cps       map[int64][]time.Time // recent call starts per customer
	seq       int64
	secStarts int
	cur       Sample
	samples   []Sample
	lastCall  time.Time
	refused   atomic.Int64                // calls refused because the switch has no valid Any Call key
	posted    map[int64][]posting         // charges of the last minute, per customer
	ai        map[int64]aiHold            // money held for AI minutes (ai.go)
	aiSum     map[int64]money.Micro       // the same per customer
	aiMu      sync.Mutex                  // one AI leg starts at a time
	queues    map[queueKey][]*queueCaller // callers waiting in IVR queues, in order (ivrqueue.go)
	rings     map[string]ringing          // SIP accounts an IVR is ringing now, by the caller's unique id
	verifier  *stir.Verifier              // checks the signature of incoming calls (hooks_stir.go)
}

func New(db *sql.DB) *Engine {
	return &Engine{DB: db, live: map[string]*LiveCall{}, reserved: map[int64]money.Micro{},
		custCh: map[int64]int{}, sipCh: map[int64]int{}, cps: map[int64][]time.Time{},
		byUID: map[string]*LiveCall{}, posted: map[int64][]posting{}, ai: map[int64]aiHold{}, aiSum: map[int64]money.Micro{},
		queues: map[queueKey][]*queueCaller{}, rings: map[string]ringing{},
		verifier: &stir.Verifier{DB: db}}
}

// Live returns a copy of the calls in progress, newest first.
func (e *Engine) Live() []LiveCall {
	e.mu.Lock()
	out := make([]LiveCall, 0, len(e.live))
	for _, c := range e.live {
		out = append(out, *c)
	}
	e.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt.After(out[j].StartedAt) })
	return out
}

// LiveByID finds one call in progress.
func (e *Engine) LiveByID(id string) (LiveCall, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, ok := e.live[id]
	if !ok {
		return LiveCall{}, false
	}
	return *c, true
}

// LastCall is when the engine last received a call.
func (e *Engine) LastCall() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.lastCall
}

// Serve accepts FastAGI connections until ctx ends.
func (e *Engine) Serve(ctx context.Context, addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	go func() { <-ctx.Done(); ln.Close() }()
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			log.Printf("agi accept: %v", err)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go e.handle(c)
	}
}

func (e *Engine) handle(c net.Conn) {
	defer c.Close()
	defer func() {
		if r := recover(); r != nil {
			log.Printf("agi panic: %v", r)
		}
	}()
	s, err := newSession(c)
	if err != nil {
		return
	}
	script := s.env["agi_network_script"]
	// Licence (internal/anycall/license.go): no valid Any Call API key, no calls. 503 so phones and
	// dialers try elsewhere; the reason is in the panel and the switch log.
	if ok, why := anycall.Allowed(); !ok {
		e.refused.Add(1)
		if e.refused.Load()%100 == 1 {
			log.Printf("agi: call refused, switch not licensed: %s", why)
		}
		s.hangup(causeCongestion)
		return
	}
	switch strings.Trim(script, "/") {
	case "route":
		e.route(s)
	case "inbound":
		e.inbound(s) // calls to our numbers from carriers (inbound.go)
	default:
		log.Printf("agi: unknown script %q", script)
		s.hangup(causeNormalClear)
	}
}

type account struct {
	sipID, custID                  int64
	sipUser, callerID, techPrefix  string
	authType, ipAllow              string
	sipMax, custMax, cpsLimit      int
	custName, billing, restriction string
	balance, credit                money.Micro
	planID                         sql.NullInt64
	expires                        sql.NullTime
}

type carrierChoice struct {
	id                     int64
	name, techPrefix       string
	cliPrefix              string
	strip, cliStrip, maxCh int
	weight                 int
	stopAtZero             bool
	balance                money.Micro
	buy                    rating.Rate
	hasBuy                 bool
}

type attempt struct {
	seq        int
	carrierID  sql.NullInt64
	started    time.Time
	seconds    int
	dialStatus string
	sipCode    sql.NullInt64
	cause      sql.NullInt64
	note       string
}

type callRecord struct {
	uniqueid, src, dst, prefix, destination, disposition, hangupSide, reason string
	started, ended                                                           time.Time
	custID, sipID, carrierID, planID                                         sql.NullInt64
	duration, billsec                                                        int
	sipCode, cause                                                           sql.NullInt64
	sell, buy                                                                rating.Rate
	tries                                                                    []attempt
	did                                                                      sql.NullInt64
	dir                                                                      string // "in"; "out" for the forward leg of a call to a number; "" for a call by a customer
}

// attempts counts the carriers tried. The other lines, such as a SIP account that was rung, have no carrier.
func (r *callRecord) attempts() int {
	n := 0
	for _, a := range r.tries {
		if a.carrierID.Valid && a.dialStatus != "SKIPPED" {
			n++
		}
	}
	return n
}

func (e *Engine) route(s *session) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	started := time.Now().UTC()
	e.mu.Lock()
	e.lastCall = started
	e.mu.Unlock()
	settings, _ := store.Settings(ctx, e.DB)
	capSecs := atoiDef(settings["max_call_seconds"], 7200)

	endpoint := s.get("${CHANNEL(endpoint)}")
	if endpoint == "" && s.getErr != nil {
		// Asterisk did not answer in time: the box is overloaded. 503 (busy), not 403, so the
		// customer's dialer tries again or elsewhere instead of treating the number as refused.
		log.Printf("agi: no answer from Asterisk for the caller's line (%v): call refused as busy", s.getErr)
		s.hangup(causeCongestion)
		return
	}
	rec := callRecord{uniqueid: s.env["agi_uniqueid"], src: s.env["agi_callerid"], started: started}
	rec.dst = rating.Normalize(s.env["agi_extension"])

	var live *LiveCall // set once the call holds money and a channel
	finish := func(disposition string, cause int, reason string) {
		rec.disposition = disposition
		if reason != "" {
			rec.reason = reason
		}
		rec.ended = time.Now().UTC()
		rec.duration = int(rec.ended.Sub(rec.started).Seconds())
		if live != nil {
			e.end(s, live, rec)
		} else {
			e.writeCDR(rec)
		}
		if cause > 0 && !s.hungUp {
			s.hangup(cause)
		}
	}

	// Calls the switch itself starts for an account bill that account (ACS_DIAL_AS, set only in the dialplan):
	//   anycall-webrtc: the browser line web-<user> belongs to SIP account <user>, and must match it;
	//   anycall-dialas: campaign legs and press-1 transfers placed through Local channels (no endpoint).
	// A phone can never set a channel variable, and its own endpoint context is never one of these two.
	billAs := endpoint
	webLine := false
	switch s.env["agi_context"] {
	case "anycall-webrtc":
		if as := s.get("${ACS_DIAL_AS}"); as != "" && endpoint == "web-"+as {
			billAs = as
			webLine = true
		} else {
			log.Printf("agi: web dialer line %q does not match %q", endpoint, as)
			s.hangup(causeRejected)
			return
		}
	case "anycall-dialas":
		if as := s.get("${ACS_DIAL_AS}"); as != "" && endpoint == "" {
			billAs = as
		}
	}
	acc, err := e.loadAccount(ctx, "s.username=?", billAs)
	if err != nil {
		log.Printf("agi: endpoint %q (as %q): %v", endpoint, billAs, err)
		s.hangup(causeRejected) // unknown endpoint: no CDR, nobody to bill
		return
	}
	// a browser presents its line name (web-<user>) as caller ID: the call is the SIP account's, so is its number
	if webLine {
		rec.src = acc.callerID
	}
	// IP sign-in accounts that share an address are told apart by a tech prefix
	if acc.authType == "ip" {
		var other string
		e.DB.QueryRowContext(ctx, `SELECT username FROM sip_accounts WHERE auth_type='ip' AND ip_allow=? AND status='active'
			AND tech_prefix<>'' AND ? LIKE CONCAT(tech_prefix,'%') ORDER BY LENGTH(tech_prefix) DESC LIMIT 1`, acc.ipAllow, rec.dst).Scan(&other)
		if other != "" && other != acc.sipUser {
			if a2, err := e.loadAccount(ctx, "s.username=?", other); err == nil {
				acc = a2
			}
		}
	}
	if acc.techPrefix != "" && strings.HasPrefix(rec.dst, acc.techPrefix) {
		rec.dst = rec.dst[len(acc.techPrefix):]
	}
	rec.custID = sql.NullInt64{Int64: acc.custID, Valid: true}
	rec.sipID = sql.NullInt64{Int64: acc.sipID, Valid: true}
	rec.planID = acc.planID

	if acc.expires.Valid && clock.Day(started) > acc.expires.Time.Format("2006-01-02") { // the last day itself still works
		finish("BLOCKED", causeRejected, "Account expired on "+acc.expires.Time.Format("2006-01-02")+".")
		return
	}
	// calls between this customer's own SIP accounts never leave the switch; checked first, since a
	// line may be dialled by its username (letters), which is not a phone number
	if target := e.onNetTarget(ctx, acc, s.env["agi_extension"]); target != "" {
		if acc.callerID != "" {
			rec.src = acc.callerID // as on calls to carriers: the line's own number, not the phone's From
		}
		e.onNet(s, &rec, acc, target, capSecs)
		return
	}
	// formatting (+, spaces, dashes, brackets) is dropped by Normalize; letters mean it is not a
	// phone number at all, and must not reach a carrier with the letters silently removed
	if strings.IndexFunc(s.env["agi_extension"], unicode.IsLetter) >= 0 {
		finish("NO ROUTE", causeNoRoute, "Not a phone number: "+trim(s.env["agi_extension"], 40)+".")
		return
	}
	if rec.dst == "" {
		finish("NO ROUTE", causeNoRoute, "No number was dialled.")
		return
	}

	if why := e.numberRule(ctx, acc.custID, acc.restriction, rec.dst); why != "" {
		finish("BLOCKED", causeRejected, why)
		return
	}

	// a plan tech prefix in front of the number picks that plan for this call
	var plan struct {
		id     int64
		prefix string
	}
	e.DB.QueryRowContext(ctx, `SELECT id, tech_prefix FROM rate_plans WHERE tech_prefix<>'' AND ? LIKE CONCAT(tech_prefix,'%')
		ORDER BY LENGTH(tech_prefix) DESC LIMIT 1`, rec.dst).Scan(&plan.id, &plan.prefix)
	if plan.id > 0 && len(rec.dst) > len(plan.prefix) {
		rec.dst = rec.dst[len(plan.prefix):]
		rec.planID = sql.NullInt64{Int64: plan.id, Valid: true}
	}
	// later hooks see the plan this call is really priced on (a tech prefix may have picked another one)
	planAcc := acc
	planAcc.planID = rec.planID

	// global security lists (caller ID / calling number / NPA-NXX, with groups): hooks_policy.go.
	// Screened after the tech prefix is removed, so the lists match the real number and the call's plan.
	if why := e.policy(ctx, planAcc, rec.src, rec.dst); why != "" {
		finish("BLOCKED", causeRejected, why)
		return
	}
	if why := e.jurisdiction(ctx, rec.planID, rec.dst); why != "" {
		finish("BLOCKED", causeRejected, why)
		return
	}

	// price: the customer's own price first, then the plan
	sell, ok, err := e.sellRate(ctx, e.DB, acc.custID, rec.planID, rec.dst)
	if err != nil || !ok {
		why := "The customer has no rate plan."
		if rec.planID.Valid {
			why = "No price for this number in the customer's rate plan."
		}
		finish("NO ROUTE", causeNoRoute, why)
		return
	}
	// LERG jurisdiction and surcharges may change the price: hooks_rating.go
	sell = e.adjustSell(ctx, e.DB, planAcc, rec.src, rec.dst, sell)
	rec.sell, rec.prefix = sell.Rate, sell.Prefix
	rec.destination = sell.Description
	if rec.destination == "" {
		rec.destination = destinationName(ctx, e.DB, rec.dst)
	}

	// caller ID: the SIP account's own, else what the phone sent; checked against the customer's list. Worked out
	// before routing, so caller-ID routes match what really goes out, and before money is held: it can refuse the call
	cli := acc.callerID
	if cli == "" {
		cli = rec.src
	}
	if allowed := e.callerIDs(ctx, acc.custID); len(allowed) > 0 && !contains(allowed, cli) {
		cli = allowed[0]
	}
	// caller-ID pools may replace it: hooks_callerid.go
	cli = e.pickCallerID(ctx, acc, rec.dst, cli)
	// the plan may want one that is registered at level A or B: hooks_stir.go
	if why, err := e.attestRule(ctx, rec.planID, acc.custID, cli); err != nil || why != "" {
		if cli != "" {
			rec.src = cli
		}
		if err != nil {
			log.Printf("agi: attestation of caller ID %q: %v", cli, err)
			finish("FAILED", causeCongestion, "Database error while checking the attestation of the caller ID.")
			return
		}
		finish("BLOCKED", causeRejected, why)
		return
	}

	// money, channel and calls-per-second limits, held under one lock so parallel calls cannot overspend
	available := acc.balance
	if acc.billing == "postpaid" {
		available += acc.credit
	}
	own := available
	// a reseller's own balance can cap its customers' calls: hooks_cdr.go
	available = e.capAvailable(ctx, acc, available)
	if v := s.dialVar("${ACS_MAX_SECS}"); v != "" { // a campaign leg to an AI agent never needs longer than this
		capSecs = min(capSecs, max(atoiDef(v, capSecs), 60))
	}
	e.mu.Lock()
	// money held for AI minutes is the customer's own, never the reseller's
	available = min(available, own-e.aiHeld(acc.custID)) - e.reserved[acc.custID] - e.postedSince(acc.custID, started)
	if acc.custMax > 0 && e.custCh[acc.custID] >= acc.custMax {
		e.mu.Unlock()
		finish("CONGESTION", causeCongestion, fmt.Sprintf("Customer limit of %s at once reached.", plural(acc.custMax, "call")))
		return
	}
	if acc.sipMax > 0 && e.sipCh[acc.sipID] >= acc.sipMax {
		e.mu.Unlock()
		finish("CONGESTION", causeCongestion, fmt.Sprintf("SIP account limit of %s at once reached.", plural(acc.sipMax, "call")))
		return
	}
	if acc.cpsLimit > 0 {
		keep := e.cps[acc.custID][:0]
		for _, t := range e.cps[acc.custID] {
			if started.Sub(t) < time.Second {
				keep = append(keep, t)
			}
		}
		e.cps[acc.custID] = keep
		if len(keep) >= acc.cpsLimit {
			e.mu.Unlock()
			finish("CONGESTION", causeCongestion, fmt.Sprintf("Customer limit of %d new calls per second reached.", acc.cpsLimit))
			return
		}
		e.cps[acc.custID] = append(keep, started)
	}
	maxSecs := rating.MaxSeconds(sell.Rate, available, capSecs)
	if maxSecs <= 0 {
		e.mu.Unlock()
		finish("NO CREDIT", causeRejected, "Not enough money for the first billed block. Available: "+currency.Exact(available, currency.Code())+".")
		return
	}
	live = &LiveCall{Channel: s.env["agi_channel"], CustomerID: acc.custID, Customer: acc.custName,
		SIPAccount: acc.sipUser, Src: rec.src, Dst: rec.dst, SellRate: sell.RatePerMin.String(), MaxSeconds: maxSecs, StartedAt: started,
		uid: rec.uniqueid, hold: rating.Charge(sell.Rate, maxSecs), line: acc.sipID, rec: rec}
	e.begin(live)
	e.noteStart()
	e.mu.Unlock()
	defer e.leave(live)

	// the CDR shows the caller ID the call went out with (before per-trunk strip/prefix), as the
	// customer and the carrier see it, not whatever the phone put in its From header
	if cli != "" {
		rec.src = cli
		e.mu.Lock()
		live.Src = cli
		e.mu.Unlock()
	}

	// route group: the plan's caller-ID route, then its prefix route (plan page → routing tabs),
	// then the price's own route group, then the plan's
	group, mode := sell.group, ""
	if rec.planID.Valid {
		if rt, ok, err := lerg.PlanRoute(ctx, e.DB, rec.planID.Int64, cli, rec.dst); err != nil {
			log.Printf("calls: plan routes for %s skipped: %v", rec.dst, err)
		} else if ok {
			group = sql.NullInt64{Int64: rt.GroupID, Valid: true}
			rec.tries = append(rec.tries, attempt{seq: len(rec.tries) + 1, started: time.Now().UTC(), dialStatus: "ROUTED", note: "Plan " + rt.Why + "."})
		}
	}
	if !group.Valid && rec.planID.Valid {
		e.DB.QueryRowContext(ctx, `SELECT route_group_id FROM rate_plans WHERE id=?`, rec.planID.Int64).Scan(&group)
	}
	if group.Valid {
		e.DB.QueryRowContext(ctx, `SELECT mode FROM route_groups WHERE id=?`, group.Int64).Scan(&mode)
	}
	carriers, skipped, err := e.carriersFor(ctx, group, mode, rec.dst, sell.Rate, settings["block_negative_margin"] == "1")
	for _, sk := range skipped {
		rec.tries = append(rec.tries, attempt{seq: len(rec.tries) + 1, carrierID: sql.NullInt64{Int64: sk.id, Valid: true}, started: time.Now().UTC(), dialStatus: "SKIPPED", note: sk.why})
	}
	if err != nil || len(carriers) == 0 {
		why := "The route group has no active carriers."
		if !group.Valid {
			why = "The rate plan has no route group."
		} else if len(skipped) == 1 {
			why = "The only carrier in the route group was skipped: " + skipped[0].why
		} else if len(skipped) > 0 {
			why = fmt.Sprintf("All %d carriers in the route group were skipped. First reason: %s", len(skipped), skipped[0].why)
		}
		finish("NO ROUTE", causeNoRoute, why)
		return
	}

	failover := codeSet(settings["failover_sip_codes"])

	// call recording when switched on: hooks_record.go
	e.recordCall(ctx, s, acc, rec.uniqueid)
	status := "FAILED"
	for _, c := range carriers {
		if s.hungUp {
			break
		}
		at := attempt{seq: len(rec.tries) + 1, carrierID: sql.NullInt64{Int64: c.id, Valid: true}, started: time.Now().UTC()}
		if c.maxCh > 0 && e.carrierBusy(c.id) >= c.maxCh {
			at.dialStatus, at.note = "SKIPPED", fmt.Sprintf("Carrier at its limit of %d calls at once.", c.maxCh)
			rec.tries = append(rec.tries, at)
			continue
		}
		rec.carrierID = at.carrierID
		rec.buy = c.buy
		e.mu.Lock()
		live.Carrier, live.CarrierID = c.name, c.id
		e.mu.Unlock()

		out := cli
		if c.cliStrip > 0 && c.cliStrip < len(out) {
			out = out[c.cliStrip:]
		}
		out = c.cliPrefix + out
		if out != "" {
			s.set("CALLERID(num)", out)
		}
		num := rec.dst
		if c.strip > 0 && c.strip < len(num) {
			num = num[c.strip:]
		}
		// per-trunk extra SIP headers (STIR/SHAKEN identity): hooks_dial.go
		e.beforeDial(ctx, s, planAcc, c.id, out, rec.dst)
		// b(): pre-dial handler on the carrier leg adds the signed STIR/SHAKEN Identity header (if beforeDial set one)
		dial := "PJSIP/" + c.techPrefix + num + "@" + pjsip.CarrierID(c.id) + ",60,S(" + strconv.Itoa(maxSecs) + ")b(anycall-stir^s^1)"
		var lost bool
		if status, lost = e.dial(s, live, &rec, nil, at, maxSecs, dial); lost {
			return
		}
		rec.billsec = atoiDef(s.get("${ANSWEREDTIME}"), 0)
		rec.cause = nullInt(s.get("${HANGUPCAUSE}"))
		rec.sipCode = sql.NullInt64{}
		if keys := s.get("${HANGUPCAUSE_KEYS()}"); keys != "" {
			first, _, _ := strings.Cut(keys, ",")
			rec.sipCode = nullInt(sipCodeOf(s.get("${HANGUPCAUSE(" + first + ",tech)}")))
		}
		at.dialStatus, at.sipCode, at.cause = status, rec.sipCode, rec.cause
		at.seconds = int(time.Since(at.started).Seconds())
		code := int(rec.sipCode.Int64)
		stop := true
		switch {
		case status == "ANSWER":
			rec.hangupSide, at.note = answeredBy(s.get("${CHANNEL(hangupsource)}"), s.get("${ACS_HANGUP_BY}"), rec.billsec, maxSecs)
		case status == "CANCEL" || s.hungUp:
			rec.hangupSide, at.note = "caller", "The caller hung up before an answer."
		case status == "BUSY" || status == "NOANSWER":
			// stop unless the admin listed that SIP code for failover
			if failover[code] {
				stop, at.note = false, fmt.Sprintf("SIP %d is on the failover list: trying the next carrier.", code)
			} else {
				rec.hangupSide, at.note = "callee", "The called number was busy or did not answer."
			}
		default:
			// CHANUNAVAIL / CONGESTION: next carrier when the code is listed or unknown
			if code != 0 && !failover[code] {
				at.note = fmt.Sprintf("SIP %d is not on the failover list: stopped here.", code)
			} else {
				stop, at.note = false, "Carrier failed: trying the next carrier."
				if code != 0 {
					at.note = fmt.Sprintf("Carrier answered SIP %d: trying the next carrier.", code)
				}
			}
		}
		if s.lost != nil { // the answers above are not complete
			return
		}
		rec.tries = append(rec.tries, at)
		if stop {
			break
		}
	}
	disp := dispositionOf(status)
	if disp != "ANSWERED" {
		rec.billsec = 0
	}
	cause := 0
	reason := ""
	if disp == "FAILED" || disp == "CONGESTION" {
		cause = causeCongestion
		reason = "No carrier completed the call."
	}
	finish(disp, cause, reason)
}

// numberRule says why the customer's own number rules refuse a number, "" when they do not.
func (e *Engine) numberRule(ctx context.Context, custID int64, restriction, dst string) string {
	if restriction == "off" {
		return ""
	}
	var rule string
	e.DB.QueryRowContext(ctx, `SELECT prefix FROM number_rules WHERE customer_id=? AND ? LIKE CONCAT(prefix,'%')
		ORDER BY LENGTH(prefix) DESC LIMIT 1`, custID, dst).Scan(&rule)
	if restriction == "block_listed" && rule != "" {
		return "Number blocked by the customer's rule " + rule + "."
	}
	if restriction == "only_listed" && rule == "" {
		return "Number is not on the customer's allowed list."
	}
	return ""
}

// jurisdiction says why the plan's rules for North American states and provinces refuse a number
// (plan page → Jurisdiction), "" when they do not.
func (e *Engine) jurisdiction(ctx context.Context, planID sql.NullInt64, dst string) string {
	if !planID.Valid {
		return ""
	}
	g, err := lerg.GeoCheck(ctx, e.DB, planID.Int64, dst)
	if err != nil {
		log.Printf("calls: jurisdiction check for %s skipped: %v", dst, err)
	} else if g.Blocked {
		return "Jurisdiction: " + g.Why + "."
	}
	return ""
}

// answeredBy says who ended an answered call, and the note for its try.
func answeredBy(hangupSource, byOperator string, secs, maxSecs int) (side, note string) {
	switch {
	case byOperator == "operator":
		return "system", "Answered; hung up by an operator from Live Calls."
	case secs >= maxSecs-1:
		return "system", "Answered; cut at the money/time limit."
	case strings.Contains(hangupSource, "carrier-"):
		return "callee", "Answered; the called side hung up."
	}
	return "caller", "Answered; the caller hung up."
}

func dispositionOf(status string) string {
	switch status {
	case "ANSWER":
		return "ANSWERED"
	case "NOANSWER":
		return "NO ANSWER"
	case "BUSY", "CANCEL", "CONGESTION":
		return status
	}
	return "FAILED"
}

// onNetTarget returns the SIP username when the number is one of the customer's own accounts.
func (e *Engine) onNetTarget(ctx context.Context, acc account, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == acc.sipUser {
		return ""
	}
	var user string
	e.DB.QueryRowContext(ctx, `SELECT username FROM sip_accounts WHERE customer_id=? AND status='active' AND id<>?
		AND (username=? OR (alias<>'' AND alias=?)) LIMIT 1`, acc.custID, acc.sipID, raw, raw).Scan(&user)
	return user
}

func (e *Engine) onNet(s *session, rec *callRecord, acc account, target string, capSecs int) {
	e.mu.Lock()
	if acc.sipMax > 0 && e.sipCh[acc.sipID] >= acc.sipMax {
		e.mu.Unlock()
		rec.disposition, rec.reason = "CONGESTION", fmt.Sprintf("SIP account limit of %s at once reached.", plural(acc.sipMax, "call"))
		rec.ended = time.Now().UTC()
		e.writeCDR(*rec)
		s.hangup(causeCongestion)
		return
	}
	rec.dst, rec.disposition = target, "ON-NET"
	live := &LiveCall{Channel: s.env["agi_channel"], CustomerID: acc.custID, Customer: acc.custName,
		SIPAccount: acc.sipUser, Src: rec.src, Dst: target, Carrier: "on-net", SellRate: "0", MaxSeconds: capSecs, StartedAt: rec.started,
		uid: rec.uniqueid, line: acc.sipID, onNet: true, rec: *rec}
	e.begin(live)
	e.noteStart()
	e.mu.Unlock()
	defer e.leave(live)
	status, lost := e.dial(s, live, rec, nil, attempt{seq: 1, started: rec.started}, capSecs, "PJSIP/"+target+",60,S("+strconv.Itoa(capSecs)+")")
	rec.billsec = atoiDef(s.get("${ANSWEREDTIME}"), 0)
	if lost || s.lost != nil {
		return
	}
	if status != "ANSWER" {
		rec.billsec = 0
	}
	rec.reason = "Call between the customer's own SIP accounts (" + strings.ToLower(status) + "). Not charged."
	rec.ended = time.Now().UTC()
	rec.duration = int(rec.ended.Sub(rec.started).Seconds())
	rec.sell = rating.Rate{}
	e.end(s, live, *rec)
}

func (e *Engine) callerIDs(ctx context.Context, custID int64) []string {
	rows, err := e.DB.QueryContext(ctx, `SELECT number FROM caller_ids WHERE customer_id=? AND status='active' ORDER BY id`, custID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		rows.Scan(&n)
		out = append(out, n)
	}
	return out
}

// carrierBusy counts the calls at once on a carrier, in both directions. A forwarded call can be there
// twice: it came in over one carrier and goes out over the same or another one.
func (e *Engine) carrierBusy(id int64) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, c := range e.live {
		if c.CarrierID == id {
			n++
		}
		if c.fwd != nil && c.fwd.carrierID.Int64 == id {
			n++
		}
	}
	return n
}

func (e *Engine) loadAccount(ctx context.Context, where string, arg any) (account, error) {
	var a account
	if s, ok := arg.(string); ok && s == "" {
		return a, errors.New("no endpoint")
	}
	var bal, credit []byte
	var sipStatus, custStatus string
	err := e.DB.QueryRowContext(ctx, `SELECT s.id, s.username, s.callerid, s.tech_prefix, s.auth_type, s.ip_allow, s.max_channels, s.status,
			c.id, c.name, c.billing, c.balance, c.credit_limit, c.max_channels, c.cps_limit, c.status, c.restriction,
			c.expires_on, c.rate_plan_id
		FROM sip_accounts s JOIN customers c ON c.id=s.customer_id
		WHERE `+where, arg).
		Scan(&a.sipID, &a.sipUser, &a.callerID, &a.techPrefix, &a.authType, &a.ipAllow, &a.sipMax, &sipStatus,
			&a.custID, &a.custName, &a.billing, &bal, &credit, &a.custMax, &a.cpsLimit, &custStatus, &a.restriction,
			&a.expires, &a.planID)
	if err != nil {
		return a, err
	}
	if sipStatus != "active" || custStatus != "active" {
		return a, errors.New("account not active")
	}
	a.balance, _ = money.Parse(string(bal))
	a.credit, _ = money.Parse(string(credit))
	return a, nil
}

type pricedRate struct {
	rating.Rate
	group sql.NullInt64
}

// sellRate is a customer's price for a number: the customer's own, else the plan's.
func (e *Engine) sellRate(ctx context.Context, db store.Querier, custID int64, planID sql.NullInt64, dst string) (pricedRate, bool, error) {
	sell, ok, err := lookupRate(ctx, db, `SELECT prefix, description, rate, connect_fee, increment, min_seconds, 0, NULL
		FROM customer_rates WHERE customer_id=? AND prefix IN `, custID, dst)
	if (err != nil || !ok) && planID.Valid {
		sell, ok, err = lookupRate(ctx, db, `SELECT prefix, description, rate, connect_fee, increment, min_seconds, free_seconds, route_group_id
			FROM rates WHERE status='active' AND plan_id=? AND prefix IN `, planID.Int64, dst)
	}
	return sell, ok, err
}

// lookupRate finds the longest matching prefix. The query selects
// prefix, description, rate, connect_fee, increment, min_seconds, free_seconds, route_group_id.
func lookupRate(ctx context.Context, db store.Querier, base string, owner int64, dst string) (pricedRate, bool, error) {
	pre := rating.Prefixes(dst)
	args := []any{owner}
	ph := make([]string, len(pre))
	for i, p := range pre {
		ph[i] = "?"
		args = append(args, p)
	}
	q := base + "(" + strings.Join(ph, ",") + ") ORDER BY LENGTH(prefix) DESC LIMIT 1"
	var r pricedRate
	var rate, fee []byte
	err := db.QueryRowContext(ctx, q, args...).Scan(&r.Prefix, &r.Description, &rate, &fee, &r.Increment, &r.MinSeconds, &r.FreeSeconds, &r.group)
	if err == sql.ErrNoRows {
		return r, false, nil
	}
	if err != nil {
		return r, false, err
	}
	r.RatePerMin, _ = money.Parse(string(rate))
	r.ConnectFee, _ = money.Parse(string(fee))
	return r, true, nil
}

func destinationName(ctx context.Context, db *sql.DB, dst string) string {
	pre := rating.Prefixes(dst)
	if len(pre) == 0 {
		return ""
	}
	args := make([]any, len(pre))
	ph := make([]string, len(pre))
	for i, p := range pre {
		ph[i], args[i] = "?", p
	}
	var name string
	db.QueryRowContext(ctx, `SELECT name FROM destinations WHERE prefix IN (`+strings.Join(ph, ",")+`) ORDER BY LENGTH(prefix) DESC LIMIT 1`, args...).Scan(&name)
	return name
}

type skip struct {
	id  int64
	why string
}

func (e *Engine) carriersFor(ctx context.Context, group sql.NullInt64, mode, dst string, sell rating.Rate, blockLoss bool) ([]carrierChoice, []skip, error) {
	if !group.Valid {
		return nil, nil, nil
	}
	rows, err := e.DB.QueryContext(ctx, `SELECT c.id, c.name, c.tech_prefix, c.strip_digits, c.cli_prefix, c.cli_strip, c.max_channels,
			c.stop_at_zero, c.balance, rc.weight
		FROM route_group_carriers rc JOIN carriers c ON c.id=rc.carrier_id
		WHERE rc.route_group_id=? AND c.status='active' ORDER BY rc.priority, c.id`, group.Int64)
	if err != nil {
		return nil, nil, err
	}
	var list []carrierChoice
	for rows.Next() {
		var c carrierChoice
		var bal []byte
		if err := rows.Scan(&c.id, &c.name, &c.techPrefix, &c.strip, &c.cliPrefix, &c.cliStrip, &c.maxCh, &c.stopAtZero, &bal, &c.weight); err != nil {
			rows.Close()
			return nil, nil, err
		}
		c.balance, _ = money.Parse(string(bal))
		list = append(list, c)
	}
	rows.Close()
	var out []carrierChoice
	var skipped []skip
	for _, c := range list {
		buy, ok, err := lookupRate(ctx, e.DB, `SELECT prefix, description, rate, 0, increment, min_seconds, 0, NULL FROM carrier_rates WHERE carrier_id=? AND prefix IN `, c.id, dst)
		if err != nil {
			return nil, nil, err
		}
		c.buy, c.hasBuy = buy.Rate, ok
		switch {
		case c.stopAtZero && c.balance <= 0:
			skipped = append(skipped, skip{c.id, "Carrier balance is used up (stop at zero is on)."})
			continue
		case mode == "lcr" && !ok:
			skipped = append(skipped, skip{c.id, "No buy price for this number (cheapest-first needs one)."})
			continue
		case ok && blockLoss && buy.RatePerMin > sell.RatePerMin:
			skipped = append(skipped, skip{c.id, fmt.Sprintf("Costs %s/min, more than the selling price %s/min.", currency.Exact(buy.RatePerMin, currency.Code()), currency.Exact(sell.RatePerMin, currency.Code()))})
			continue
		}
		out = append(out, c)
	}
	switch mode {
	case "lcr":
		sort.SliceStable(out, func(i, j int) bool { return out[i].buy.RatePerMin < out[j].buy.RatePerMin })
	case "weighted":
		out = weightedOrder(out)
	}
	return out, skipped, nil
}

// weightedOrder shuffles carriers so each is first in proportion to its weight.
func weightedOrder(in []carrierChoice) []carrierChoice {
	pool := append([]carrierChoice(nil), in...)
	out := make([]carrierChoice, 0, len(in))
	for len(pool) > 0 {
		total := 0
		for _, c := range pool {
			total += max(c.weight, 1)
		}
		pick := rand.IntN(total)
		for i, c := range pool {
			pick -= max(c.weight, 1)
			if pick < 0 {
				out = append(out, c)
				pool = append(pool[:i], pool[i+1:]...)
				break
			}
		}
	}
	return out
}

// writeCDR stores a call that was never dialled (refused, no price, no money).
func (e *Engine) writeCDR(r callRecord) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		log.Printf("cdr %s: %v", r.uniqueid, err)
		return
	}
	defer tx.Rollback()
	if _, err = e.cdrTx(ctx, tx, r); err == nil {
		err = tx.Commit()
	}
	if err != nil {
		log.Printf("cdr %s: %v", r.uniqueid, err)
	}
}

// charge is what the customer pays for the call.
func (r *callRecord) charge() money.Micro {
	if r.disposition == "ON-NET" {
		return 0
	}
	return rating.Charge(r.sell, r.billsec)
}

// cdrTx stores the call with its tries and takes the charge from the customer (and the cost from
// the carrier balance) in the caller's transaction. It returns the charge.
func (e *Engine) cdrTx(ctx context.Context, tx *sql.Tx, r callRecord) (money.Micro, error) {
	charge, cost := r.charge(), rating.Charge(r.buy, r.billsec)
	if r.disposition == "ON-NET" {
		cost = 0
	}
	if r.ended.IsZero() {
		r.ended = time.Now().UTC()
	}
	var answered sql.NullTime
	if r.billsec > 0 {
		answered = sql.NullTime{Time: r.ended.Add(-time.Duration(r.billsec) * time.Second), Valid: true}
	}
	dir := r.dir
	if dir == "" {
		dir = "out"
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO cdrs (uniqueid, direction, did_id, started_at, answered_at, ended_at, customer_id, sip_account_id,
		src, dst, carrier_id, prefix, destination, duration, billsec, disposition, sip_code, hangup_cause, hangup_side, attempts,
		reason, rate_plan_id, sell_rate, buy_rate, charge, cost) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.uniqueid, dir, r.did, r.started, answered, r.ended, r.custID, r.sipID, trim(r.src, 40), trim(r.dst, 40), r.carrierID, trim(r.prefix, 20),
		trim(r.destination, 80), r.duration, r.billsec, r.disposition, r.sipCode, r.cause, r.hangupSide, r.attempts(),
		trim(r.reason, 200), r.planID, r.sell.RatePerMin.String(), r.buy.RatePerMin.String(), charge.String(), cost.String())
	for i := 0; err == nil && i < len(r.tries); i++ {
		t := r.tries[i]
		_, err = tx.ExecContext(ctx, `INSERT INTO cdr_attempts (uniqueid, seq, carrier_id, started_at, seconds, dial_status, sip_code, hangup_cause, note)
			VALUES (?,?,?,?,?,?,?,?,?)`, r.uniqueid, t.seq, t.carrierID, t.started, t.seconds, t.dialStatus, t.sipCode, t.cause, trim(t.note, 200))
	}
	if err == nil && charge > 0 && r.custID.Valid {
		_, err = tx.ExecContext(ctx, `UPDATE customers SET balance = balance - ? WHERE id=?`, charge.String(), r.custID.Int64)
	}
	// an incoming call's cost is what the number's provider charges per minute: it is owed to the
	// provider (Numbers > Provider), not taken from the carrier that delivered the call
	if err == nil && cost > 0 && r.carrierID.Valid && dir == "out" {
		_, err = tx.ExecContext(ctx, `UPDATE carriers SET balance = balance - ? WHERE id=?`, cost.String(), r.carrierID.Int64)
	}
	// extra money moves in the same transaction (reseller charge): hooks_cdr.go. A forward is paid like
	// any call to a carrier; there is no reseller price for the minutes of an incoming call.
	if err == nil && r.dir != "in" {
		err = e.onCDRTx(ctx, tx, r, charge, cost)
	}
	return charge, err
}

func atoiDef(s string, def int) int {
	if v, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
		return v
	}
	return def
}

func nullInt(s string) sql.NullInt64 {
	if v, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
		return sql.NullInt64{Int64: v, Valid: true}
	}
	return sql.NullInt64{}
}

// sipCodeOf reads "SIP 503 Service Unavailable" -> "503".
func sipCodeOf(tech string) string {
	f := strings.Fields(tech)
	if len(f) >= 2 && f[0] == "SIP" {
		return f[1]
	}
	return ""
}

func codeSet(list string) map[int]bool {
	out := map[int]bool{}
	for _, p := range strings.Split(list, ",") {
		if v, err := strconv.Atoi(strings.TrimSpace(p)); err == nil {
			out[v] = true
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func trim(s string, n int) string { return text.Cut(s, n) }

// plural writes "1 call" / "3 calls" for messages people read.
func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}
