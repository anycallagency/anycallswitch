package agi

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/currency"
	"anycall-switch/internal/jobs"
	"anycall-switch/internal/money"
	"anycall-switch/internal/pjsip"
	"anycall-switch/internal/rating"
	"anycall-switch/internal/store"
)

// causeUnallocated tells the carrier the number does not exist here (SIP 404).
const causeUnallocated = 1

// didInfo is one inbound number and its owner, read when a call arrives.
type didInfo struct {
	id, custID                   int64
	number, status, destType     string
	forwardTo, forwardIP, failTo string
	sipAllowed                   bool
	sipID, planID, ivrID         sql.NullInt64
	in, cost                     rating.Rate
	custMax                      int
	custName, billing, custState string
	restriction                  string
	balance, credit              money.Micro
	verify                       bool   // the plan checks the signature of incoming calls
	onFail                       string // none, sip403 or sip503
}

// DIDCandidates lists the ways a carrier may send the same number: with or without the North American 1.
func DIDCandidates(raw string) []string {
	n := rating.Normalize(raw)
	if n == "" {
		return nil
	}
	out := []string{n}
	if len(n) == 10 {
		out = append(out, "1"+n)
	}
	if len(n) == 11 && n[0] == '1' {
		out = append(out, n[1:])
	}
	return out
}

func (e *Engine) loadDID(ctx context.Context, candidates []string) (didInfo, error) {
	var d didInfo
	if len(candidates) == 0 {
		return d, sql.ErrNoRows
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(candidates)), ",")
	args := make([]any, len(candidates))
	for i, c := range candidates {
		args[i] = c
	}
	var cust, custMax sql.NullInt64
	var price, cost, bal, credit []byte
	var name, billing, cstate, restriction sql.NullString
	err := e.DB.QueryRowContext(ctx, `SELECT d.id, d.number, d.status, d.dest_type, d.forward_to, d.forward_ip, d.failover_to, d.sip_allowed, d.sip_account_id, d.ivr_id, d.minute_price, d.minute_cost, d.customer_id,
			c.name, c.billing, c.status, c.balance, c.credit_limit, c.max_channels, c.rate_plan_id, c.restriction,
			COALESCE(p.stir_verify,0), COALESCE(p.stir_verify_action,'none')
		FROM dids d LEFT JOIN customers c ON c.id=d.customer_id LEFT JOIN rate_plans p ON p.id=c.rate_plan_id
		WHERE d.number IN (`+ph+`) ORDER BY LENGTH(d.number) DESC LIMIT 1`, args...).
		Scan(&d.id, &d.number, &d.status, &d.destType, &d.forwardTo, &d.forwardIP, &d.failTo, &d.sipAllowed, &d.sipID, &d.ivrID, &price, &cost, &cust,
			&name, &billing, &cstate, &bal, &credit, &custMax, &d.planID, &restriction,
			&d.verify, &d.onFail)
	if err != nil {
		return d, err
	}
	d.custID = cust.Int64
	d.custName, d.billing, d.custState, d.custMax = name.String, billing.String, cstate.String, int(custMax.Int64)
	d.restriction = restriction.String
	d.in.RatePerMin, _ = money.Parse(string(price))
	d.cost.RatePerMin, _ = money.Parse(string(cost))
	if cust.Valid {
		// a custom price for this customer wins over the number's own price per minute
		if p, err := jobs.PriceOf(ctx, e.DB, cust.Int64, d.id); err == nil {
			d.in.RatePerMin = p.Minute
			d.in.ConnectFee = p.Connect
		}
	}
	d.in.Increment, d.cost.Increment = 1, 1 // inbound minutes are billed per second
	d.balance, _ = money.Parse(string(bal))
	d.credit, _ = money.Parse(string(credit))
	return d, nil
}

// inbound answers a call a carrier sends to one of our numbers: to the owner's SIP account or IVR,
// or forwarded to an outside number through the owner's normal routing and price.
func (e *Engine) inbound(s *session) {
	qctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	started := time.Now().UTC()
	e.mu.Lock()
	e.lastCall = started
	e.mu.Unlock()
	settings, _ := store.Settings(qctx, e.DB)
	capSecs := atoiDef(settings["max_call_seconds"], 7200)

	rec := &callRecord{uniqueid: s.env["agi_uniqueid"], src: rating.Normalize(s.env["agi_callerid"]), started: started}
	rec.dst = rating.Normalize(s.env["agi_extension"])
	var carrierName string
	if ep := s.get("${CHANNEL(endpoint)}"); strings.HasPrefix(ep, "carrier-") {
		if id, err := strconv.ParseInt(strings.TrimPrefix(ep, "carrier-"), 10, 64); err == nil {
			rec.carrierID = sql.NullInt64{Int64: id, Valid: true}
			e.DB.QueryRowContext(qctx, `SELECT name FROM carriers WHERE id=?`, id).Scan(&carrierName)
		}
	}
	rec.dir = "in"
	var live *LiveCall  // set once the call holds money and a channel
	var fwd *callRecord // the record of a forward leg, written together with this one
	finish := func(disp string, cause int, reason string) {
		rec.disposition, rec.reason = disp, reason
		rec.ended = time.Now().UTC()
		rec.duration = int(rec.ended.Sub(rec.started).Seconds())
		if disp != "ANSWERED" {
			rec.billsec = 0
		}
		if fwd != nil {
			e.end(s, live, *fwd, *rec)
		} else if live != nil {
			e.end(s, live, *rec)
		} else {
			e.writeCDR(*rec)
		}
		if cause > 0 && !s.hungUp {
			s.hangup(cause)
		}
	}

	d, err := e.loadDID(qctx, DIDCandidates(s.env["agi_extension"]))
	if err == sql.ErrNoRows {
		finish("NO ROUTE", causeUnallocated, "Number "+rec.dst+" is not on this switch.")
		return
	}
	if err != nil {
		log.Printf("inbound %s: %v", rec.dst, err)
		finish("FAILED", causeCongestion, "Database error while looking up the number.")
		return
	}
	rec.did = sql.NullInt64{Int64: d.id, Valid: true}
	rec.dst, rec.prefix, rec.destination = d.number, d.number, "Inbound "+d.number
	if d.custID > 0 {
		rec.custID = sql.NullInt64{Int64: d.custID, Valid: true}
		rec.planID = d.planID
	}
	rec.sell, rec.buy = d.in, d.cost
	switch {
	case d.custID == 0 || d.status == "available":
		finish("NO ROUTE", causeUnallocated, "Number "+d.number+" is not given to a customer.")
		return
	case d.status == "reserved":
		finish("BLOCKED", causeRejected, "Number is waiting for KYC approval by staff.")
		return
	case d.status == "blocked":
		finish("BLOCKED", causeRejected, "Number is blocked by staff.")
		return
	case d.status != "active":
		finish("BLOCKED", causeRejected, "Number is suspended (unpaid monthly fee or by staff).")
		return
	case d.custState != "active":
		finish("BLOCKED", causeRejected, "The customer who owns this number is suspended.")
		return
	case d.destType == "sip" && !d.sipID.Valid, d.destType == "forward" && d.forwardTo == "", d.destType == "ip" && d.forwardIP == "", d.destType == "none":
		finish("NO ROUTE", causeNoRoute, "Number has no destination. Set one in My numbers.")
		return
	case !d.sipAllowed && (d.destType == "sip" || d.destType == "ip") && d.failTo == "":
		finish("NO ROUTE", causeNoRoute, "SIP delivery is switched off for this number; it can only forward to a phone number.")
		return
	}

	// the caller's STIR/SHAKEN signature, when the plan asks for it: hooks_stir.go
	if d.verify {
		if cause, why := e.verifyCaller(s, rec, d); cause > 0 {
			finish("BLOCKED", cause, why)
			return
		}
	}

	// money and limits, under one lock like outbound calls
	available := d.balance
	if d.billing == "postpaid" {
		available += d.credit
	}
	e.mu.Lock()
	available -= e.reserved[d.custID] + e.aiHeld(d.custID) + e.postedSince(d.custID, started)
	maxSecs := capSecs
	if d.in.RatePerMin > 0 || d.in.ConnectFee > 0 {
		maxSecs = rating.MaxSeconds(d.in, available, capSecs)
	}
	if maxSecs <= 0 {
		e.mu.Unlock()
		finish("NO CREDIT", causeRejected, "Not enough money for incoming calls. Available: "+currency.Exact(available, currency.Code())+".")
		return
	}
	if d.custMax > 0 && e.custCh[d.custID] >= d.custMax {
		e.mu.Unlock()
		finish("CONGESTION", causeCongestion, fmt.Sprintf("Customer limit of %s at once reached.", plural(d.custMax, "call")))
		return
	}
	live = &LiveCall{Channel: s.env["agi_channel"], CustomerID: d.custID, Customer: d.custName,
		SIPAccount: "inbound " + d.number, Src: rec.src, Dst: d.number, Carrier: carrierName, CarrierID: rec.carrierID.Int64,
		SellRate: d.in.RatePerMin.String(), MaxSeconds: maxSecs, StartedAt: started, uid: rec.uniqueid, hold: rating.Charge(d.in, maxSecs), rec: *rec}
	e.begin(live)
	e.noteStart()
	e.mu.Unlock()
	defer e.leave(live)

	var status string
	switch {
	case (d.destType == "sip" || d.destType == "ip") && !d.sipAllowed:
		status = "NOROUTE" // SIP delivery switched off: only the failover number rings
		rec.reason = "SIP delivery is switched off for this number."
	case d.destType == "sip":
		status = e.inboundToSIP(s, rec, d, live, maxSecs)
	case d.destType == "ip":
		status = e.inboundToIP(s, rec, d, live, maxSecs)
	case d.destType == "ivr":
		if status = e.inboundIVR(s, rec, d, live, maxSecs, settings); status == "" {
			return // answered: its records are written, or will be from the report of a lost call
		}
	default:
		status, fwd = e.inboundForward(s, rec, d, live, forwardTo{number: d.forwardTo, uid: rec.uniqueid + "-fwd", ring: 60, maxSecs: maxSecs}, settings)
	}
	if s.lost != nil && live.saved { // it was dialled and may still be up
		return
	}
	// a SIP or IP destination that did not answer, or an IVR that is missing, rings the failover number instead
	if d.failTo != "" && (d.destType == "sip" || d.destType == "ip" || d.destType == "ivr") && status != "ANSWER" && status != "CANCEL" {
		first := rec.reason
		status, fwd = e.inboundForward(s, rec, d, live, forwardTo{number: d.failTo, uid: rec.uniqueid + "-fwd", ring: 60, maxSecs: maxSecs}, settings)
		if s.lost != nil && live.saved {
			return
		}
		if status == "ANSWER" {
			rec.reason = strings.TrimSuffix(first, ".") + "; answered on the failover number " + d.failTo + "."
		}
	}
	disp := dispositionOf(status)
	if status == "NOROUTE" {
		disp = "NO ROUTE"
	}
	cause := 0
	switch disp {
	case "FAILED", "CONGESTION":
		cause = causeCongestion
	case "NO ROUTE":
		cause = causeNoRoute
	case "BUSY":
		cause = 17
	}
	if rec.reason == "" {
		rec.reason = "Inbound call to " + d.number + "."
	}
	finish(disp, cause, rec.reason)
}

// inboundToSIP rings the owner's SIP account.
func (e *Engine) inboundToSIP(s *session, rec *callRecord, d didInfo, live *LiveCall, maxSecs int) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var user, st string
	var sipMax int
	id := d.sipID.Int64
	if err := e.DB.QueryRowContext(ctx, `SELECT username, status, max_channels FROM sip_accounts WHERE id=? AND customer_id=?`, id, d.custID).
		Scan(&user, &st, &sipMax); err != nil || st != "active" {
		rec.reason = "The SIP account for this number is missing or turned off."
		return "NOROUTE"
	}
	e.mu.Lock()
	if e.lineFull(member{id: id, max: sipMax}) {
		e.mu.Unlock()
		rec.reason = fmt.Sprintf("SIP account %s is at its limit of %d calls at once.", user, sipMax)
		return "BUSY"
	}
	e.useLine(live, id)
	live.SIPAccount = user
	e.mu.Unlock()
	defer func() {
		if s.lost == nil { // else the call may still be up: the sweeper frees the line
			e.mu.Lock()
			e.useLine(live, 0)
			e.mu.Unlock()
		}
	}()
	rec.sipID = sql.NullInt64{Int64: id, Valid: true}
	at := attempt{seq: 1, started: time.Now().UTC()}
	status, _ := e.dial(s, live, rec, nil, at, maxSecs, "PJSIP/"+user+",30,S("+strconv.Itoa(maxSecs)+")")
	rec.billsec = atoiDef(s.get("${ANSWEREDTIME}"), 0)
	at.dialStatus, at.seconds = status, int(time.Since(at.started).Seconds())
	at.note = "Rang SIP account " + user + ": " + outcome(status) + "."
	rec.tries = append(rec.tries, at)
	if status != "ANSWER" && status != "CANCEL" {
		rec.reason = "SIP account " + user + " did not answer (" + strings.ToLower(status) + ")."
	}
	return status
}

// inboundToIP rings a bare SIP address (an IP with an optional port) through the IP-forward endpoint.
func (e *Engine) inboundToIP(s *session, rec *callRecord, d didInfo, live *LiveCall, maxSecs int) string {
	e.mu.Lock()
	live.SIPAccount = "ip " + d.forwardIP
	e.mu.Unlock()
	at := attempt{seq: 1, started: time.Now().UTC()}
	status, _ := e.dial(s, live, rec, nil, at, maxSecs, "PJSIP/"+jobs.IPForwardEndpoint+"/sip:"+d.number+"@"+d.forwardIP+",30,S("+strconv.Itoa(maxSecs)+")")
	rec.billsec = atoiDef(s.get("${ANSWEREDTIME}"), 0)
	at.dialStatus, at.seconds = status, int(time.Since(at.started).Seconds())
	at.note = "Rang " + d.forwardIP + ": " + outcome(status) + "."
	rec.tries = append(rec.tries, at)
	if status != "ANSWER" && status != "CANCEL" {
		rec.reason = "The IP address " + d.forwardIP + " did not answer (" + strings.ToLower(status) + ")."
	}
	return status
}

// forwardTo is where and how inboundForward calls.
type forwardTo struct {
	number  string
	uid     string // unique id of the forward's own record
	ring    int    // seconds each carrier may ring
	maxSecs int    // the most the incoming leg may last
}

// fitForward finds the most seconds a forward may talk: room must pay for them together with the incoming
// leg, which costs already spent seconds, and ring seconds more while the forward rings. The incoming leg
// may last maxSecs at most.
func fitForward(room money.Micro, in, out rating.Rate, spent, ring, maxSecs int) (secs int, hold money.Micro) {
	cost := func(secs int) money.Micro {
		return rating.Charge(in, spent+ring+secs) + rating.Charge(out, secs)
	}
	if room <= 0 {
		return 0, 0
	}
	// the cost never goes down with the time
	secs = sort.Search(maxSecs-spent-ring, func(i int) bool { return cost(i+1) > room })
	if secs <= out.FreeSeconds && cost(secs+1) > room {
		return 0, 0 // money for the free seconds only: it must pay for the first billed block
	}
	return secs, cost(secs)
}

// holdForward holds the money for a forward from what the customer has now, and returns how long the
// forward may talk (0 = not enough).
func (e *Engine) holdForward(ctx context.Context, l *LiveCall, in, out rating.Rate, to forwardTo) (int, error) {
	began := time.Now()
	var billing string
	var bal, credit []byte
	if err := e.DB.QueryRowContext(ctx, `SELECT billing, balance, credit_limit FROM customers WHERE id=?`, l.CustomerID).Scan(&billing, &bal, &credit); err != nil {
		return 0, err
	}
	room, _ := money.Parse(string(bal))
	if billing == "postpaid" {
		c, _ := money.Parse(string(credit))
		room += c
	}
	capped := e.capAvailable(ctx, account{custID: l.CustomerID}, room) // a reseller's wallet pays for the forward
	e.mu.Lock()
	defer e.mu.Unlock()
	spent, ring := 0, 0
	if l.ivr != nil { // the caller pays since the IVR answered, also while the forward rings
		spent, ring = int(time.Since(l.ivr.Answered).Seconds())+1, to.ring+2
	}
	room = min(capped, room-e.aiHeld(l.CustomerID)) - (e.reserved[l.CustomerID] - l.hold) - e.postedSince(l.CustomerID, began)
	secs, hold := fitForward(room, in, out, spent, ring, to.maxSecs)
	if secs <= 0 {
		return 0, nil
	}
	e.setHold(l, max(hold, rating.Charge(in, to.maxSecs)))
	l.MaxSeconds = spent + ring + secs
	return secs, nil
}

// outcome is a dial status in words, for the lines of a call's record.
func outcome(status string) string {
	if w, ok := map[string]string{"ANSWER": "answered", "NOANSWER": "no answer", "CANCEL": "the call ended while it rang",
		"CHANUNAVAIL": "not reachable", "CONGESTION": "refused"}[status]; ok {
		return w
	}
	return strings.ToLower(status)
}

// inboundForward sends the call on to an outside number through the owner's own routing and price.
// The forward leg is its own outbound call record, billed like any outbound call. It returns the
// dial status and that record (nil when nothing was dialled).
func (e *Engine) inboundForward(s *session, rec *callRecord, d didInfo, live *LiveCall, to forwardTo, settings map[string]string) (string, *callRecord) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	num := rating.Normalize(to.number)
	// what the customer may not call, he may not forward to
	why := e.numberRule(ctx, d.custID, d.restriction, num)
	if why == "" {
		why = e.jurisdiction(ctx, d.planID, num)
	}
	if why != "" {
		rec.reason = strings.TrimSuffix(why, ".") + " (forward to " + num + ")."
		return "NOROUTE", nil
	}
	sell, ok, err := lookupRate(ctx, e.DB, `SELECT prefix, description, rate, connect_fee, increment, min_seconds, 0, NULL
		FROM customer_rates WHERE customer_id=? AND prefix IN `, d.custID, num)
	if (err != nil || !ok) && d.planID.Valid {
		sell, ok, err = lookupRate(ctx, e.DB, `SELECT prefix, description, rate, connect_fee, increment, min_seconds, free_seconds, route_group_id
			FROM rates WHERE status='active' AND plan_id=? AND prefix IN `, d.planID.Int64, num)
	}
	if err != nil || !ok {
		rec.reason = "No price for forward number " + num + " in the customer's rate plan."
		return "NOROUTE", nil
	}
	group, mode := sell.group, ""
	if !group.Valid && d.planID.Valid {
		e.DB.QueryRowContext(ctx, `SELECT route_group_id FROM rate_plans WHERE id=?`, d.planID.Int64).Scan(&group)
	}
	if group.Valid {
		e.DB.QueryRowContext(ctx, `SELECT mode FROM route_groups WHERE id=?`, group.Int64).Scan(&mode)
	}
	carriers, skipped, err := e.carriersFor(ctx, group, mode, num, sell.Rate, settings["block_negative_margin"] == "1")
	if err != nil || len(carriers) == 0 {
		rec.reason = "No carrier can take the forward to " + num + "."
		return "NOROUTE", nil
	}
	// both legs must fit in the money: inbound minute + forward minute
	secs, err := e.holdForward(ctx, live, d.in, sell.Rate, to)
	if err != nil {
		rec.reason = "Database error while checking the money for the forward to " + num + "."
		return "NOROUTE", nil
	}
	if secs <= 0 {
		rec.reason = "Not enough money to forward the call to " + num + "."
		return "NOROUTE", nil
	}

	fwd := callRecord{uniqueid: to.uid, dir: "out", did: rec.did, src: rec.src, dst: num, started: time.Now().UTC(),
		custID: rec.custID, planID: d.planID, sell: sell.Rate, prefix: sell.Prefix, destination: sell.Description}
	if fwd.destination == "" {
		fwd.destination = destinationName(ctx, e.DB, num)
	}
	for _, sk := range skipped {
		fwd.tries = append(fwd.tries, attempt{seq: len(fwd.tries) + 1, carrierID: sql.NullInt64{Int64: sk.id, Valid: true}, started: time.Now().UTC(), dialStatus: "SKIPPED", note: sk.why})
	}
	status, options := "FAILED", ""
	if live.ivr != nil {
		options = "U(" + talkContext + ")" // notes when the forward is answered: Asterisk counts from the IVR's own answer
	}
	dialled := false
	failover := codeSet(settings["failover_sip_codes"])
	for _, k := range carriers {
		if s.hungUp {
			status = "CANCEL"
			break
		}
		at := attempt{seq: len(fwd.tries) + 1, carrierID: sql.NullInt64{Int64: k.id, Valid: true}, started: time.Now().UTC()}
		if k.maxCh > 0 && e.carrierBusy(k.id) >= k.maxCh {
			at.dialStatus, at.note = "SKIPPED", fmt.Sprintf("Carrier at its limit of %d calls at once.", k.maxCh)
			fwd.tries = append(fwd.tries, at)
			continue
		}
		if dialled && live.ivr != nil { // the caller paid while the last carrier rang
			mctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			secs, err = e.holdForward(mctx, live, d.in, sell.Rate, to)
			cancel()
			if err != nil || secs <= 0 {
				at.dialStatus, at.note = "SKIPPED", "Not enough money left for another try."
				fwd.tries = append(fwd.tries, at)
				break
			}
		}
		dialled = true
		fwd.carrierID, fwd.buy = at.carrierID, k.buy
		cli := rec.src // the person called sees the original caller
		if k.cliStrip > 0 && k.cliStrip < len(cli) {
			cli = cli[k.cliStrip:]
		}
		if cli = k.cliPrefix + cli; cli != "" {
			s.set("CALLERID(num)", cli)
		}
		out := num
		if k.strip > 0 && k.strip < len(out) {
			out = out[k.strip:]
		}
		status, _ = e.dial(s, live, rec, &fwd, at, secs+to.ring, "PJSIP/"+k.techPrefix+out+"@"+pjsip.CarrierID(k.id)+","+strconv.Itoa(to.ring)+",S("+strconv.Itoa(secs)+")"+options)
		if live.ivr != nil {
			fwd.billsec = min(e.talkSecs(s, live, status), secs)
		} else {
			fwd.billsec = atoiDef(s.get("${ANSWEREDTIME}"), 0)
		}
		at.dialStatus = status
		at.seconds = int(time.Since(at.started).Seconds())
		code := 0
		if keys := s.get("${HANGUPCAUSE_KEYS()}"); keys != "" {
			first, _, _ := strings.Cut(keys, ",")
			code = atoiDef(sipCodeOf(s.get("${HANGUPCAUSE("+first+",tech)}")), 0)
			at.sipCode = sql.NullInt64{Int64: int64(code), Valid: code > 0}
		}
		if s.lost != nil {
			return status, nil
		}
		final := status == "ANSWER" || status == "CANCEL" || s.hungUp ||
			((status == "BUSY" || status == "NOANSWER") && !failover[code]) || (code != 0 && !failover[code])
		if final {
			at.note = "Forward: " + outcome(status) + "."
			fwd.tries = append(fwd.tries, at)
			break
		}
		at.note = "Carrier failed: trying the next carrier."
		fwd.tries = append(fwd.tries, at)
	}
	disp := dispositionOf(status)
	if disp != "ANSWERED" {
		fwd.billsec = 0
	}
	rec.billsec = fwd.billsec // the inbound leg is paid for as long as the forward talks
	fwd.disposition = disp
	fwd.reason = "Forward of inbound number " + d.number + "."
	fwd.ended = time.Now().UTC()
	fwd.duration = int(fwd.ended.Sub(fwd.started).Seconds())
	// without the carrier: its try is in the forward's own record
	rec.tries = append(rec.tries, attempt{seq: len(rec.tries) + 1, started: fwd.started, seconds: fwd.duration, dialStatus: status,
		note: "Forwarded to " + num + ": " + outcome(status) + "."})
	if status != "ANSWER" && status != "CANCEL" {
		rec.reason = "Forward to " + num + " did not connect (" + strings.ToLower(status) + ")."
	}
	if status == "FAILED" {
		status = "CONGESTION"
	}
	return status, &fwd
}
