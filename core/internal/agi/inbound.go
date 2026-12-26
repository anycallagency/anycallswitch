package agi

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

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
	sipID, planID                sql.NullInt64
	in, cost                     rating.Rate
	custMax                      int
	custName, billing, custState string
	balance, credit              money.Micro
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
	var name, billing, cstate sql.NullString
	err := e.DB.QueryRowContext(ctx, `SELECT d.id, d.number, d.status, d.dest_type, d.forward_to, d.forward_ip, d.failover_to, d.sip_allowed, d.sip_account_id, d.minute_price, d.minute_cost, d.customer_id,
			c.name, c.billing, c.status, c.balance, c.credit_limit, c.max_channels, c.rate_plan_id
		FROM dids d LEFT JOIN customers c ON c.id=d.customer_id
		WHERE d.number IN (`+ph+`) ORDER BY LENGTH(d.number) DESC LIMIT 1`, args...).
		Scan(&d.id, &d.number, &d.status, &d.destType, &d.forwardTo, &d.forwardIP, &d.failTo, &d.sipAllowed, &d.sipID, &price, &cost, &cust,
			&name, &billing, &cstate, &bal, &credit, &custMax, &d.planID)
	if err != nil {
		return d, err
	}
	d.custID = cust.Int64
	d.custName, d.billing, d.custState, d.custMax = name.String, billing.String, cstate.String, int(custMax.Int64)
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

// inbound answers a call a carrier sends to one of our numbers: to the owner's SIP account,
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
	var did sql.NullInt64
	finish := func(disp string, cause int, reason string) {
		rec.disposition, rec.reason = disp, reason
		rec.ended = time.Now().UTC()
		rec.duration = int(rec.ended.Sub(rec.started).Seconds())
		if disp != "ANSWERED" {
			rec.billsec = 0
		}
		e.writeDirCDR(*rec, "in", did)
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
	did = sql.NullInt64{Int64: d.id, Valid: true}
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

	// money and limits, under one lock like outbound calls
	available := d.balance
	if d.billing == "postpaid" {
		available += d.credit
	}
	e.mu.Lock()
	available -= e.reserved[d.custID]
	maxSecs := capSecs
	if d.in.RatePerMin > 0 {
		maxSecs = rating.MaxSeconds(d.in, available, capSecs)
	}
	if maxSecs <= 0 {
		e.mu.Unlock()
		finish("NO CREDIT", causeRejected, "Not enough money for incoming calls. Available: $"+available.String()+".")
		return
	}
	if d.custMax > 0 && e.custCh[d.custID] >= d.custMax {
		e.mu.Unlock()
		finish("CONGESTION", causeCongestion, fmt.Sprintf("Customer limit of %s at once reached.", plural(d.custMax, "call")))
		return
	}
	hold := rating.Charge(d.in, maxSecs)
	e.reserved[d.custID] += hold
	e.custCh[d.custID]++
	e.seq++
	e.noteStart()
	callID := strconv.FormatInt(e.seq, 10)
	live := &LiveCall{ID: callID, Channel: s.env["agi_channel"], CustomerID: d.custID, Customer: d.custName,
		SIPAccount: "inbound " + d.number, Src: rec.src, Dst: d.number, Carrier: carrierName, CarrierID: rec.carrierID.Int64,
		SellRate: d.in.RatePerMin.String(), MaxSeconds: maxSecs, StartedAt: started}
	e.live[callID] = live
	e.mu.Unlock()
	var extraHold money.Micro
	defer func() {
		e.mu.Lock()
		e.reserved[d.custID] -= hold + extraHold
		if e.reserved[d.custID] <= 0 {
			delete(e.reserved, d.custID)
		}
		e.custCh[d.custID]--
		delete(e.live, callID)
		e.mu.Unlock()
	}()

	var status string
	switch {
	case (d.destType == "sip" || d.destType == "ip") && !d.sipAllowed:
		status = "NOROUTE" // SIP delivery switched off: only the failover number rings
		rec.reason = "SIP delivery is switched off for this number."
	case d.destType == "sip":
		status = e.inboundToSIP(s, rec, d, live, maxSecs)
	case d.destType == "ip":
		status = e.inboundToIP(s, rec, d, live, maxSecs)
	default:
		status, extraHold = e.inboundForward(s, rec, d, maxSecs, available, settings)
	}
	// a SIP or IP destination that did not answer rings the failover number instead
	if d.failTo != "" && (d.destType == "sip" || d.destType == "ip") && status != "ANSWER" && status != "CANCEL" {
		first := rec.reason
		fd := d
		fd.forwardTo = d.failTo
		status, extraHold = e.inboundForward(s, rec, fd, maxSecs, available, settings)
		if status == "ANSWER" {
			rec.reason = strings.TrimSuffix(first, ".") + "; answered on the failover number " + d.failTo + "."
		}
	}
	disp := map[string]string{"ANSWER": "ANSWERED", "BUSY": "BUSY", "NOANSWER": "NO ANSWER", "CANCEL": "CANCEL", "CONGESTION": "CONGESTION", "NOROUTE": "NO ROUTE"}[status]
	if disp == "" {
		disp = "FAILED"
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
	if sipMax > 0 && e.sipCh[id] >= sipMax {
		e.mu.Unlock()
		rec.reason = fmt.Sprintf("SIP account %s is at its limit of %d calls at once.", user, sipMax)
		return "BUSY"
	}
	e.sipCh[id]++
	live.SIPAccount = user
	e.mu.Unlock()
	defer func() { e.mu.Lock(); e.sipCh[id]--; e.mu.Unlock() }()
	rec.sipID = sql.NullInt64{Int64: id, Valid: true}
	at := attempt{seq: 1, started: time.Now().UTC()}
	s.exec(time.Duration(maxSecs+120)*time.Second, "Dial", "PJSIP/"+user+",30,S("+strconv.Itoa(maxSecs)+")")
	status := s.get("${DIALSTATUS}")
	rec.billsec = atoiDef(s.get("${ANSWEREDTIME}"), 0)
	at.dialStatus, at.seconds = status, int(time.Since(at.started).Seconds())
	at.note = "Rang SIP account " + user + ": " + strings.ToLower(status) + "."
	rec.tries = append(rec.tries, at)
	if status != "ANSWER" && status != "CANCEL" {
		rec.reason = "SIP account " + user + " did not answer (" + strings.ToLower(status) + ")."
	}
	return status
}

// inboundToIP rings a bare SIP address (an IP with an optional port) through the IP-forward endpoint.
func (e *Engine) inboundToIP(s *session, rec *callRecord, d didInfo, live *LiveCall, maxSecs int) string {
	live.SIPAccount = "ip " + d.forwardIP
	at := attempt{seq: 1, started: time.Now().UTC()}
	s.exec(time.Duration(maxSecs+120)*time.Second, "Dial", "PJSIP/"+jobs.IPForwardEndpoint+"/sip:"+d.number+"@"+d.forwardIP+",30,S("+strconv.Itoa(maxSecs)+")")
	status := s.get("${DIALSTATUS}")
	rec.billsec = atoiDef(s.get("${ANSWEREDTIME}"), 0)
	at.dialStatus, at.seconds = status, int(time.Since(at.started).Seconds())
	at.note = "Rang " + d.forwardIP + ": " + strings.ToLower(status) + "."
	rec.tries = append(rec.tries, at)
	if status != "ANSWER" && status != "CANCEL" {
		rec.reason = "The IP address " + d.forwardIP + " did not answer (" + strings.ToLower(status) + ")."
	}
	return status
}

// inboundForward sends the call on to an outside number through the owner's own routing and price.
// The forward leg is its own outbound call record, billed like any outbound call. It returns the
// dial status and the extra money it held while the call ran.
func (e *Engine) inboundForward(s *session, rec *callRecord, d didInfo, maxSecs int, available money.Micro, settings map[string]string) (string, money.Micro) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	num := rating.Normalize(d.forwardTo)
	sell, ok, err := lookupRate(ctx, e.DB, `SELECT prefix, description, rate, connect_fee, increment, min_seconds, 0, NULL
		FROM customer_rates WHERE customer_id=? AND prefix IN `, d.custID, num)
	if (err != nil || !ok) && d.planID.Valid {
		sell, ok, err = lookupRate(ctx, e.DB, `SELECT prefix, description, rate, connect_fee, increment, min_seconds, free_seconds, route_group_id
			FROM rates WHERE status='active' AND plan_id=? AND prefix IN `, d.planID.Int64, num)
	}
	if err != nil || !ok {
		rec.reason = "No price for forward number " + num + " in the customer's rate plan."
		return "NOROUTE", 0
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
		return "NOROUTE", 0
	}
	// both legs must fit in the money: inbound minute + forward minute
	both := sell.Rate
	both.RatePerMin += d.in.RatePerMin
	secs := rating.MaxSeconds(both, available, maxSecs)
	if secs <= 0 {
		rec.reason = "Not enough money to forward the call to " + num + "."
		return "NOROUTE", 0
	}
	extra := rating.Charge(sell.Rate, secs)
	e.mu.Lock()
	e.reserved[d.custID] += extra
	e.mu.Unlock()

	fwd := callRecord{uniqueid: rec.uniqueid + "-fwd", src: rec.src, dst: num, started: time.Now().UTC(),
		custID: rec.custID, planID: d.planID, sell: sell.Rate, prefix: sell.Prefix, destination: sell.Description}
	if fwd.destination == "" {
		fwd.destination = destinationName(ctx, e.DB, num)
	}
	for _, sk := range skipped {
		fwd.tries = append(fwd.tries, attempt{seq: len(fwd.tries) + 1, carrierID: sql.NullInt64{Int64: sk.id, Valid: true}, started: time.Now().UTC(), dialStatus: "SKIPPED", note: sk.why})
	}
	status := "FAILED"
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
		s.exec(time.Duration(secs+120)*time.Second, "Dial", "PJSIP/"+k.techPrefix+out+"@"+pjsip.CarrierID(k.id)+",60,S("+strconv.Itoa(secs)+")")
		status = s.get("${DIALSTATUS}")
		fwd.billsec = atoiDef(s.get("${ANSWEREDTIME}"), 0)
		at.dialStatus = status
		at.seconds = int(time.Since(at.started).Seconds())
		code := 0
		if keys := s.get("${HANGUPCAUSE_KEYS()}"); keys != "" {
			first, _, _ := strings.Cut(keys, ",")
			code = atoiDef(sipCodeOf(s.get("${HANGUPCAUSE("+first+",tech)}")), 0)
			at.sipCode = sql.NullInt64{Int64: int64(code), Valid: code > 0}
		}
		final := status == "ANSWER" || status == "CANCEL" || s.hungUp ||
			((status == "BUSY" || status == "NOANSWER") && !failover[code]) || (code != 0 && !failover[code])
		if final {
			at.note = "Forward: " + strings.ToLower(status) + "."
			fwd.tries = append(fwd.tries, at)
			break
		}
		at.note = "Carrier failed: trying the next carrier."
		fwd.tries = append(fwd.tries, at)
	}
	disp := map[string]string{"ANSWER": "ANSWERED", "BUSY": "BUSY", "NOANSWER": "NO ANSWER", "CANCEL": "CANCEL", "CONGESTION": "CONGESTION"}[status]
	if disp == "" {
		disp = "FAILED"
	}
	if disp != "ANSWERED" {
		fwd.billsec = 0
	}
	rec.billsec = fwd.billsec // the inbound leg is paid for as long as the forward talks
	fwd.disposition = disp
	fwd.reason = "Forward of inbound number " + d.number + "."
	fwd.ended = time.Now().UTC()
	fwd.duration = int(fwd.ended.Sub(fwd.started).Seconds())
	e.writeDirCDR(fwd, "out", sql.NullInt64{Int64: d.id, Valid: true})
	rec.tries = append(rec.tries, attempt{seq: len(rec.tries) + 1, started: fwd.started, seconds: fwd.duration, dialStatus: status,
		carrierID: fwd.carrierID, note: "Forwarded to " + num + ": " + strings.ToLower(status) + "."})
	if status != "ANSWER" && status != "CANCEL" {
		rec.reason = "Forward to " + num + " did not connect (" + strings.ToLower(status) + ")."
	}
	if status == "FAILED" {
		status = "CONGESTION"
	}
	return status, extra
}

// writeDirCDR stores a call record with its direction and number and takes the money, like writeCDR.
func (e *Engine) writeDirCDR(r callRecord, dir string, did sql.NullInt64) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	charge := rating.Charge(r.sell, r.billsec)
	cost := rating.Charge(r.buy, r.billsec)
	if r.ended.IsZero() {
		r.ended = time.Now().UTC()
	}
	var answered sql.NullTime
	if r.billsec > 0 {
		answered = sql.NullTime{Time: r.ended.Add(-time.Duration(r.billsec) * time.Second), Valid: true}
	}
	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		log.Printf("cdr: %v", err)
		return
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO cdrs (uniqueid, direction, did_id, started_at, answered_at, ended_at, customer_id, sip_account_id,
		src, dst, carrier_id, prefix, destination, duration, billsec, disposition, sip_code, hangup_cause, hangup_side, attempts,
		reason, rate_plan_id, sell_rate, buy_rate, charge, cost) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.uniqueid, dir, did, r.started, answered, r.ended, r.custID, r.sipID, trim(r.src, 40), trim(r.dst, 40), r.carrierID, trim(r.prefix, 20),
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
	if err != nil {
		tx.Rollback()
		log.Printf("cdr %s: %v", r.uniqueid, err)
		return
	}
	if err := tx.Commit(); err != nil {
		log.Printf("cdr %s commit: %v", r.uniqueid, err)
	}
}
