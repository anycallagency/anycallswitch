package api

// Support tickets: customers open and answer them in the portal, staff answer,
// set status and priority, and see the customer's matching call records.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"anycall-switch/internal/clock"
	"anycall-switch/internal/money"
)

var (
	ticketFaults      = map[string]string{"NO_AUDIO": "No audio", "ONE_WAY": "One-way audio", "DROPS": "Call drops", "NO_CONNECT": "Fails to connect", "QUALITY": "Poor quality", "CALLER_ID": "Wrong caller ID", "BILLING": "Billing question", "OTHER": "Other"}
	ticketScopes      = map[string]string{"": "", "ALL_CALLS": "All calls failing", "SINGLE_NUMBER": "A single number", "BY_DESTINATION": "Calls to a destination"}
	ticketDetected    = map[string]string{"": "", "CUSTOMER": "I noticed it", "MONITORING": "Monitoring or an alert", "TEST_CALL": "A test call"}
	ticketStatuses    = []string{"OPEN", "IN_PROGRESS", "WAITING_CUSTOMER", "RESOLVED", "CLOSED"}
	ticketPriorities  = []string{"LOW", "NORMAL", "HIGH", "URGENT"}
	sysReTicketNumber = regexp.MustCompile(`^\+?[0-9]{3,20}$`)
)

const sysMaxOpenTickets = 5

func sysStatusText(s string) string {
	s = strings.ToLower(strings.ReplaceAll(s, "_", " "))
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func sysInList(v string, list []string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func (a *API) ticketRoutes(mux *http.ServeMux) {
	g := a.guard
	mux.HandleFunc("GET /api/tickets", g("support", a.ticketList))
	mux.HandleFunc("POST /api/tickets", g("support", a.ticketStaffOpen))
	mux.HandleFunc("GET /api/tickets/{id}", g("support", a.ticketGet))
	mux.HandleFunc("PATCH /api/tickets/{id}", g("support", a.ticketUpdate))
	mux.HandleFunc("POST /api/tickets/{id}/messages", g("support", a.ticketStaffReply))

	p := a.portalGuard
	mux.HandleFunc("GET /api/portal/tickets", p(a.portalTickets))
	mux.HandleFunc("POST /api/portal/tickets", p(a.portalTicketOpen))
	mux.HandleFunc("GET /api/portal/tickets/{id}", p(a.portalTicketGet))
	mux.HandleFunc("POST /api/portal/tickets/{id}/messages", p(a.portalTicketReply))
	mux.HandleFunc("POST /api/portal/tickets/{id}/solved", p(a.portalTicketSolved))
}

type ticketSample struct {
	Number string `json:"number"`
	At     string `json:"at"`
}

type ticketIn struct {
	CustomerID int64          `json:"customer_id"`
	Subject    string         `json:"subject"`
	Fault      string         `json:"fault"`
	Scope      string         `json:"scope"`
	DetectedBy string         `json:"detected_by"`
	Priority   string         `json:"priority"`
	Numbers    string         `json:"numbers"`
	Samples    []ticketSample `json:"samples"`
	IncidentAt string         `json:"incident_at"`
	Timezone   string         `json:"timezone"`
	Message    string         `json:"message"`

	samplesJSON string
}

var sysReTimezone = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+\-/]{0,63}$`)

// sysTicketNumber drops the spacing people type ("+1 (310) 555-0101") and checks what is left.
func sysTicketNumber(n string) (string, bool) {
	n = strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '(' || r == ')' || r == '.' || r == '\t' || r == '\r' {
			return -1
		}
		return r
	}, n)
	return n, n == "" || sysReTicketNumber.MatchString(n)
}

// sysTicketTime reads a reported time: RFC 3339 (the browser sends UTC) or 2027-01-31T14:05 taken as UTC.
func sysTicketTime(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", true
	}
	for _, f := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, err := time.Parse(f, v); err == nil {
			return t.UTC().Format("2006-01-02 15:04:05"), true
		}
	}
	return "", false
}

// clean checks a new ticket; the message is for the person. portal=true applies the customer form's rules:
// a description of 5 to 1000 characters, and a sample number unless all calls fail.
func (in *ticketIn) clean(portal bool) string {
	in.Subject, in.Message = strings.TrimSpace(in.Subject), strings.TrimSpace(in.Message)
	if in.Fault == "" {
		in.Fault = map[bool]string{true: "NO_CONNECT", false: "OTHER"}[portal]
	}
	if _, okf := ticketFaults[in.Fault]; !okf {
		return "Pick what the problem is."
	}
	if in.Subject == "" {
		in.Subject = ticketFaults[in.Fault] // the subject is optional: the problem names it
	}
	if len(in.Subject) > 160 {
		return "Write a short subject (up to 160 characters)."
	}
	if portal {
		if len([]rune(in.Message)) < 5 {
			return "Please describe the problem."
		}
		if len([]rune(in.Message)) > 1000 {
			return "Keep the description under 1000 characters."
		}
	} else if in.Message == "" || len(in.Message) > 5000 {
		return "Describe the problem (up to 5000 characters)."
	}
	if _, oks := ticketScopes[in.Scope]; !oks {
		return "Pick which calls are affected."
	}
	if _, okd := ticketDetected[in.DetectedBy]; !okd {
		return "Pick how the problem was noticed."
	}
	if in.Priority == "" {
		in.Priority = "NORMAL"
	}
	if !sysInList(in.Priority, ticketPriorities) {
		return "Priority must be low, normal, high or urgent."
	}
	in.Timezone = strings.TrimSpace(in.Timezone)
	if in.Timezone != "" && !sysReTimezone.MatchString(in.Timezone) {
		in.Timezone = ""
	}
	var samples []ticketSample
	seen := map[string]bool{}
	add := func(n, at string) string {
		n, okn := sysTicketNumber(n)
		if !okn {
			return "Sample numbers must be phone numbers (digits, may start with +)."
		}
		if n == "" {
			if strings.TrimSpace(at) != "" && portal {
				return "Add the number dialed next to each time."
			}
			return ""
		}
		t, okt := sysTicketTime(at)
		if !okt {
			return "The time of a sample call must look like 2027-01-31 14:05."
		}
		key := strings.TrimPrefix(n, "+") // +1 310… and 1310… are the same number
		if seen[key] {
			return ""
		}
		seen[key] = true
		samples = append(samples, ticketSample{Number: n, At: t})
		return ""
	}
	for _, sm := range in.Samples {
		if msg := add(sm.Number, sm.At); msg != "" {
			return msg
		}
	}
	for _, n := range strings.FieldsFunc(in.Numbers, func(r rune) bool { return r == ',' || r == '\n' || r == ';' }) {
		if msg := add(n, ""); msg != "" {
			return "Sample numbers must be phone numbers (digits, may start with +), separated by commas."
		}
	}
	if len(samples) > 10 || (portal && len(samples) > 6) {
		return fmt.Sprintf("Give at most %d sample numbers.", map[bool]int{true: 6, false: 10}[portal])
	}
	if portal && len(samples) == 0 && (in.Scope == "SINGLE_NUMBER" || in.Scope == "BY_DESTINATION") {
		return `Add at least one sample number, or choose "All calls failing".`
	}
	nums := make([]string, 0, len(samples))
	first := ""
	for _, sm := range samples {
		nums = append(nums, sm.Number)
		if sm.At != "" && (first == "" || sm.At < first) {
			first = sm.At
		}
	}
	in.Numbers = strings.Join(nums, ",")
	if len(samples) > 0 {
		b, _ := json.Marshal(samples)
		in.samplesJSON = string(b)
	}
	if in.IncidentAt != "" {
		t, okt := sysTicketTime(in.IncidentAt)
		if !okt {
			return "The time of the problem must look like 2027-01-31T14:05."
		}
		in.IncidentAt = t
	} else {
		in.IncidentAt = first
	}
	return ""
}

func (a *API) openTicket(ctx context.Context, custID int64, in ticketIn, by, authorName string) (int64, string, error) {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, "", err
	}
	defer tx.Rollback()
	var incident any
	if in.IncidentAt != "" {
		incident = in.IncidentAt
	}
	var samples any
	if in.samplesJSON != "" {
		samples = in.samplesJSON
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO tickets (ref, customer_id, subject, fault, scope, detected_by, priority, numbers, samples, incident_at, timezone, opened_by)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		"new-"+newToken()[:10], custID, in.Subject, in.Fault, in.Scope, in.DetectedBy, in.Priority, in.Numbers, samples, incident, in.Timezone, by)
	if err != nil {
		return 0, "", err
	}
	id, _ := res.LastInsertId()
	ref := fmt.Sprintf("T-%06d", id)
	if _, err := tx.ExecContext(ctx, `UPDATE tickets SET ref=? WHERE id=?`, ref, id); err != nil {
		return 0, "", err
	}
	author := "customer"
	if by == "staff" {
		author = "staff"
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO ticket_messages (ticket_id, author, author_name, body) VALUES (?,?,?,?)`, id, author, trimTo(authorName, 80), in.Message); err != nil {
		return 0, "", err
	}
	return id, ref, tx.Commit()
}

// ticketSampleCalls looks each sample number up in the customer's call records: the calls closest to the reported
// time (within a day of it), or the newest of the last 14 days when no time was given. staff=false leaves out the
// SIP code and the trunk; trunk=false leaves out the trunk for staff who may not see carriers.
func (a *API) ticketSampleCalls(ctx context.Context, cid int64, reported []ticketSample, staff, trunk bool) ([]map[string]any, error) {
	out := []map[string]any{}
	for _, sm := range reported {
		digits := strings.TrimPrefix(sm.Number, "+")
		tail := digits
		if len(tail) > 10 {
			tail = tail[len(tail)-10:]
		}
		q := `SELECT started_at, src, dst, disposition, billsec, COALESCE(sip_code,0), COALESCE(cr.name,'')
			FROM cdrs d LEFT JOIN carriers cr ON cr.id=d.carrier_id WHERE d.customer_id=? AND (d.dst LIKE ? OR d.src LIKE ?)`
		args := []any{cid, "%" + tail, "%" + tail}
		if sm.At != "" {
			q += ` AND d.started_at BETWEEN ? - INTERVAL 1 DAY AND ? + INTERVAL 1 DAY ORDER BY ABS(TIMESTAMPDIFF(SECOND, d.started_at, ?)) LIMIT 5`
			args = append(args, sm.At, sm.At, sm.At)
		} else {
			q += ` AND d.started_at >= UTC_TIMESTAMP() - INTERVAL 14 DAY ORDER BY d.started_at DESC LIMIT 5`
		}
		rows, err := a.DB.QueryContext(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		calls := []map[string]any{}
		for rows.Next() {
			var at time.Time
			var src, dst, disp, carrier string
			var billsec, code int
			rows.Scan(&at, &src, &dst, &disp, &billsec, &code, &carrier)
			c := map[string]any{"start": at.Format(time.RFC3339), "dst": dst, "disposition": disp, "billsec": billsec}
			if staff {
				c["src"], c["sip_code"] = src, code
				if trunk {
					c["carrier"] = carrier
				}
			}
			calls = append(calls, c)
		}
		rows.Close()
		row := map[string]any{"number": sm.Number, "at": nil, "calls": calls}
		if sm.At != "" {
			if t, err := time.Parse("2006-01-02 15:04:05", sm.At); err == nil {
				row["at"] = t.Format(time.RFC3339)
			}
		}
		out = append(out, row)
	}
	return out, nil
}

// ---------------------------------------------------------------- staff side

func (a *API) ticketList(w http.ResponseWriter, r *http.Request) {
	qv := r.URL.Query()
	where, args := []string{"1=1"}, []any{}
	// status: empty = the active queue (not closed); "all" = every ticket; "active" and the statuses combine (status=OPEN,WAITING_CUSTOMER)
	sts, okk := sysMultiEnum(w, qv, "status", "Status", append([]string{"all", "active"}, ticketStatuses...)...)
	if !okk {
		return
	}
	switch {
	case len(sts) == 0:
		where = append(where, "t.status<>'CLOSED'")
	case sysHas(sts, "all"):
	default:
		var or []string
		var list []string
		for _, s := range sts {
			if s == "active" {
				or = append(or, "t.status<>'CLOSED'")
			} else {
				list = append(list, s)
			}
		}
		if len(list) > 0 {
			cl, ca := sysIn("t.status", list)
			or, args = append(or, cl), append(args, ca...)
		}
		where = append(where, "("+strings.Join(or, " OR ")+")")
	}
	prs, okk := sysMultiEnum(w, qv, "priority", "Priority", ticketPriorities...)
	if !okk {
		return
	}
	if len(prs) > 0 {
		cl, ca := sysIn("t.priority", prs)
		where, args = append(where, cl), append(args, ca...)
	}
	if q := strings.TrimSpace(qv.Get("q")); q != "" {
		where = append(where, "(t.ref LIKE ? OR t.subject LIKE ? OR c.name LIKE ? OR c.email LIKE ?)")
		for i := 0; i < 4; i++ {
			args = append(args, "%"+q+"%")
		}
	}
	if u := currentUser(r); u != nil && u.OwnOnly {
		where = append(where, "c.account_manager_id=?")
		args = append(args, u.ID)
	}
	ctx := r.Context()
	rows, err := a.DB.QueryContext(ctx, `SELECT t.id, t.ref, t.subject, t.fault, t.priority, t.status, t.opened_by, t.customer_id, c.name, c.email,
			t.created_at, t.updated_at, COALESCE(au.username,''),
			(SELECT author FROM ticket_messages m WHERE m.ticket_id=t.id AND m.internal=0 ORDER BY m.id DESC LIMIT 1)
		FROM tickets t JOIN customers c ON c.id=t.customer_id LEFT JOIN admin_users au ON au.id=t.assigned_to
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY FIELD(t.status,'OPEN','IN_PROGRESS','WAITING_CUSTOMER','RESOLVED','CLOSED'), FIELD(t.priority,'URGENT','HIGH','NORMAL','LOW'), t.updated_at DESC, t.id DESC
		LIMIT ?`, append(args, clampInt(qv.Get("limit"), 200, 1, 1000))...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id, cid int64
		var ref, subj, fault, prio, status, by, cname, cemail, assignee string
		var last sql.NullString
		var sysCreated, updated time.Time
		if err := rows.Scan(&id, &ref, &subj, &fault, &prio, &status, &by, &cid, &cname, &cemail, &sysCreated, &updated, &assignee, &last); err != nil {
			serverError(w, err)
			return
		}
		list = append(list, map[string]any{"id": id, "ref": ref, "subject": subj, "fault": fault, "fault_label": ticketFaults[fault], "priority": prio,
			"status": status, "opened_by": by, "customer_id": cid, "customer": cname, "email": cemail, "assigned_to": assignee,
			"last_author": last.String, "created_at": sysCreated.Format(time.RFC3339), "updated_at": updated.Format(time.RFC3339)})
	}
	var k struct{ open, prog, wait, today int64 }
	scope, sargs := "", []any{}
	if u := currentUser(r); u != nil && u.OwnOnly {
		scope, sargs = " AND customer_id IN (SELECT id FROM customers WHERE account_manager_id=?)", []any{u.ID}
	}
	a.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(status='OPEN'),0), COALESCE(SUM(status='IN_PROGRESS'),0), COALESCE(SUM(status='WAITING_CUSTOMER'),0),
		COALESCE(SUM(status IN ('RESOLVED','CLOSED') AND resolved_at >= `+clock.SQLDayStart(0)+`),0) FROM tickets WHERE 1=1`+scope, sargs...).Scan(&k.open, &k.prog, &k.wait, &k.today)
	ok(w, map[string]any{"tickets": list, "kpis": map[string]int64{"open": k.open, "in_progress": k.prog, "waiting": k.wait, "resolved_today": k.today},
		"faults": ticketFaults, "scopes": ticketScopes})
}

// ticketDetail loads one ticket with its messages. internal=false hides staff notes.
func (a *API) ticketDetail(ctx context.Context, id int64, internal bool) (map[string]any, int64, error) {
	var ref, subj, fault, scope, detected, prio, status, numbers, by, cname, cemail, ccur, assignee, tz string
	var cid int64
	var assigned sql.NullInt64
	var bal []byte
	var samplesRaw sql.NullString
	var incident, resolved sql.NullTime
	var sysCreated, updated time.Time
	err := a.DB.QueryRowContext(ctx, `SELECT t.ref, t.subject, t.fault, t.scope, t.detected_by, t.priority, t.status, t.numbers, t.samples, t.opened_by, t.incident_at, t.timezone,
			t.resolved_at, t.created_at, t.updated_at, t.customer_id, c.name, c.email, c.currency, c.balance, t.assigned_to, COALESCE(au.username,'')
		FROM tickets t JOIN customers c ON c.id=t.customer_id LEFT JOIN admin_users au ON au.id=t.assigned_to WHERE t.id=?`, id).
		Scan(&ref, &subj, &fault, &scope, &detected, &prio, &status, &numbers, &samplesRaw, &by, &incident, &tz, &resolved, &sysCreated, &updated, &cid, &cname, &cemail, &ccur, &bal, &assigned, &assignee)
	if err != nil {
		return nil, 0, err
	}
	q := `SELECT id, author, author_name, body, internal, created_at FROM ticket_messages WHERE ticket_id=?`
	if !internal {
		q += ` AND internal=0`
	}
	rows, err := a.DB.QueryContext(ctx, q+` ORDER BY id`, id)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	msgs := []map[string]any{}
	for rows.Next() {
		var mid int64
		var author, name, body string
		var in bool
		var at time.Time
		if err := rows.Scan(&mid, &author, &name, &body, &in, &at); err != nil {
			return nil, 0, err
		}
		if !internal && author == "staff" {
			name = "" // customers see "Support", not staff usernames
		}
		msgs = append(msgs, map[string]any{"id": mid, "author": author, "author_name": name, "body": body, "internal": in, "created_at": at.Format(time.RFC3339)})
	}
	// the sample numbers with their reported times (tickets from before the times were kept have numbers only)
	var reported []ticketSample
	if samplesRaw.Valid && samplesRaw.String != "" {
		json.Unmarshal([]byte(samplesRaw.String), &reported)
	}
	if len(reported) == 0 {
		for _, n := range strings.Split(numbers, ",") {
			if n != "" {
				reported = append(reported, ticketSample{Number: n})
			}
		}
	}
	t := map[string]any{"id": id, "ref": ref, "subject": subj, "fault": fault, "fault_label": ticketFaults[fault], "scope": scope, "scope_label": ticketScopes[scope],
		"detected_by": detected, "detected_label": ticketDetected[detected], "timezone": tz,
		"priority": prio, "status": status, "numbers": numbers, "opened_by": by, "created_at": sysCreated.Format(time.RFC3339), "updated_at": updated.Format(time.RFC3339),
		"incident_at": nil, "resolved_at": nil, "messages": msgs, "reported": reported}
	if incident.Valid {
		t["incident_at"] = incident.Time.Format(time.RFC3339)
	}
	if resolved.Valid {
		t["resolved_at"] = resolved.Time.Format(time.RFC3339)
	}
	if internal {
		b, _ := money.Parse(string(bal))
		t["customer_id"], t["customer"], t["email"], t["currency"], t["balance"] = cid, cname, cemail, ccur, b.String()
		t["assigned_to"], t["assignee"] = assigned.Int64, assignee
	}
	return t, cid, nil
}

func (a *API) ticketGet(w http.ResponseWriter, r *http.Request) {
	id, okid := pathID(w, r)
	if !okid {
		return
	}
	ctx := r.Context()
	t, cid, err := a.ticketDetail(ctx, id, true)
	if err == sql.ErrNoRows || (err == nil && !a.ownsCustomer(r, cid)) {
		fail(w, http.StatusNotFound, "No such ticket.")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	u := currentUser(r)
	samples, err := a.ticketSampleCalls(ctx, cid, t["reported"].([]ticketSample), true, u == nil || !u.HidePrices)
	if err != nil {
		serverError(w, err)
		return
	}
	t["samples"] = samples
	ok(w, map[string]any{"ticket": t, "statuses": ticketStatuses, "priorities": ticketPriorities})
}

func (a *API) ticketStaffOpen(w http.ResponseWriter, r *http.Request) {
	var in ticketIn
	if !readJSON(w, r, &in) {
		return
	}
	if msg := in.clean(false); msg != "" {
		fail(w, http.StatusBadRequest, msg)
		return
	}
	var name, email string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT name, email FROM customers WHERE id=?`, in.CustomerID).Scan(&name, &email); err != nil || !a.ownsCustomer(r, in.CustomerID) {
		fail(w, http.StatusBadRequest, "Pick the customer this ticket is for.")
		return
	}
	u := currentUser(r)
	id, ref, err := a.openTicket(r.Context(), in.CustomerID, in, "staff", u.Username)
	if err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, u, "ticket_open", ref, in.Subject)
	a.sendTemplate("ticket_reply", email, map[string]string{"name": name, "ref": ref, "subject": in.Subject, "message": in.Message})
	sysCreated(w, map[string]any{"id": id, "ref": ref})
}

func (a *API) ticketUpdate(w http.ResponseWriter, r *http.Request) {
	id, okid := pathID(w, r)
	if !okid {
		return
	}
	var in struct {
		Status     *string `json:"status"`
		Priority   *string `json:"priority"`
		AssignedTo *int64  `json:"assigned_to"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	var ref, subj, status, prio, name, email string
	var cid int64
	err := a.DB.QueryRowContext(ctx, `SELECT t.ref, t.subject, t.status, t.priority, t.customer_id, c.name, c.email FROM tickets t JOIN customers c ON c.id=t.customer_id WHERE t.id=?`, id).
		Scan(&ref, &subj, &status, &prio, &cid, &name, &email)
	if err == sql.ErrNoRows || (err == nil && !a.ownsCustomer(r, cid)) {
		fail(w, http.StatusNotFound, "No such ticket.")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	u := currentUser(r)
	sets, args, notes := []string{}, []any{}, []string{}
	if in.Status != nil && *in.Status != status {
		if !sysInList(*in.Status, ticketStatuses) {
			fail(w, http.StatusBadRequest, "Unknown status.")
			return
		}
		sets = append(sets, "status=?")
		args = append(args, *in.Status)
		if *in.Status == "RESOLVED" || *in.Status == "CLOSED" {
			sets = append(sets, "resolved_at=COALESCE(resolved_at, UTC_TIMESTAMP())")
		} else {
			sets = append(sets, "resolved_at=NULL")
		}
		notes = append(notes, "Status changed to "+sysStatusText(*in.Status)+".")
	}
	if in.Priority != nil && *in.Priority != prio {
		if !sysInList(*in.Priority, ticketPriorities) {
			fail(w, http.StatusBadRequest, "Unknown priority.")
			return
		}
		sets = append(sets, "priority=?")
		args = append(args, *in.Priority)
		notes = append(notes, "Priority changed to "+strings.ToLower(*in.Priority)+".")
	}
	if in.AssignedTo != nil {
		if *in.AssignedTo == 0 {
			sets = append(sets, "assigned_to=NULL")
		} else {
			var n int
			a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM admin_users WHERE id=? AND status='active'`, *in.AssignedTo).Scan(&n)
			if n == 0 {
				fail(w, http.StatusBadRequest, "Pick an active staff member.")
				return
			}
			sets = append(sets, "assigned_to=?")
			args = append(args, *in.AssignedTo)
		}
	}
	if len(sets) == 0 {
		a.ticketGet(w, r)
		return
	}
	sets = append(sets, "updated_at=UTC_TIMESTAMP()")
	if _, err := a.DB.ExecContext(ctx, `UPDATE tickets SET `+strings.Join(sets, ", ")+` WHERE id=?`, append(args, id)...); err != nil {
		serverError(w, err)
		return
	}
	for _, n := range notes {
		a.DB.ExecContext(ctx, `INSERT INTO ticket_messages (ticket_id, author, author_name, body, internal) VALUES (?,?,?,?,?)`, id, "system", u.Username, n, strings.HasPrefix(n, "Priority"))
	}
	a.audit(r, u, "ticket_update", ref, strings.Join(notes, " "))
	if in.Status != nil && (*in.Status == "RESOLVED" || *in.Status == "CLOSED") && *in.Status != status {
		a.sendTemplate("ticket_status", email, map[string]string{"name": name, "ref": ref, "subject": subj, "status": strings.ToLower(sysStatusText(*in.Status))})
	}
	a.ticketGet(w, r)
}

func (a *API) ticketStaffReply(w http.ResponseWriter, r *http.Request) {
	id, okid := pathID(w, r)
	if !okid {
		return
	}
	var in struct {
		Body     string `json:"body"`
		Internal bool   `json:"internal"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Body = strings.TrimSpace(in.Body)
	if in.Body == "" || len(in.Body) > 5000 {
		fail(w, http.StatusBadRequest, "Write the reply (up to 5000 characters).")
		return
	}
	ctx := r.Context()
	var ref, subj, status, name, email string
	var cid int64
	err := a.DB.QueryRowContext(ctx, `SELECT t.ref, t.subject, t.status, t.customer_id, c.name, c.email FROM tickets t JOIN customers c ON c.id=t.customer_id WHERE t.id=?`, id).
		Scan(&ref, &subj, &status, &cid, &name, &email)
	if err == sql.ErrNoRows || (err == nil && !a.ownsCustomer(r, cid)) {
		fail(w, http.StatusNotFound, "No such ticket.")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	u := currentUser(r)
	if _, err := a.DB.ExecContext(ctx, `INSERT INTO ticket_messages (ticket_id, author, author_name, body, internal) VALUES (?,?,?,?,?)`, id, "staff", u.Username, in.Body, in.Internal); err != nil {
		serverError(w, err)
		return
	}
	if in.Internal {
		a.DB.ExecContext(ctx, `UPDATE tickets SET updated_at=UTC_TIMESTAMP() WHERE id=?`, id)
	} else {
		// a reply to the customer moves the ticket to them, and reopens a solved one
		a.DB.ExecContext(ctx, `UPDATE tickets SET status=IF(status='CLOSED','CLOSED','WAITING_CUSTOMER'), resolved_at=IF(status='CLOSED',resolved_at,NULL),
			updated_at=UTC_TIMESTAMP() WHERE id=?`, id)
		a.sendTemplate("ticket_reply", email, map[string]string{"name": name, "ref": ref, "subject": subj, "message": in.Body})
	}
	a.audit(r, u, map[bool]string{true: "ticket_note", false: "ticket_reply"}[in.Internal], ref, "")
	a.ticketGet(w, r)
}

// ---------------------------------------------------------------- customer side

func (a *API) portalTickets(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT t.id, t.ref, t.subject, t.fault, t.status, t.priority, t.created_at, t.updated_at,
			(SELECT author FROM ticket_messages m WHERE m.ticket_id=t.id AND m.internal=0 ORDER BY m.id DESC LIMIT 1)
		FROM tickets t WHERE t.customer_id=? ORDER BY t.updated_at DESC, t.id DESC LIMIT 200`, portalCustomer(r))
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id int64
		var ref, subj, fault, status, prio string
		var last sql.NullString
		var sysCreated, updated time.Time
		if err := rows.Scan(&id, &ref, &subj, &fault, &status, &prio, &sysCreated, &updated, &last); err != nil {
			serverError(w, err)
			return
		}
		list = append(list, map[string]any{"id": id, "ref": ref, "subject": subj, "fault": fault, "fault_label": ticketFaults[fault], "status": status,
			"priority": prio, "last_author": last.String, "created_at": sysCreated.Format(time.RFC3339), "updated_at": updated.Format(time.RFC3339)})
	}
	ok(w, map[string]any{"tickets": list, "faults": ticketFaults, "scopes": ticketScopes})
}

func (a *API) portalTicketOpen(w http.ResponseWriter, r *http.Request) {
	var in ticketIn
	if !readJSON(w, r, &in) {
		return
	}
	in.Priority = "NORMAL"
	if msg := in.clean(true); msg != "" {
		fail(w, http.StatusBadRequest, msg)
		return
	}
	ctx := r.Context()
	cid := portalCustomer(r)
	var open int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM tickets WHERE customer_id=? AND status NOT IN ('RESOLVED','CLOSED')`, cid).Scan(&open)
	if open >= sysMaxOpenTickets {
		fail(w, http.StatusTooManyRequests, fmt.Sprintf("You already have %d open tickets. Add to one of them, or wait until one is solved.", open))
		return
	}
	var name string
	a.DB.QueryRowContext(ctx, `SELECT name FROM customers WHERE id=?`, cid).Scan(&name)
	id, ref, err := a.openTicket(ctx, cid, in, "customer", name)
	if err != nil {
		serverError(w, err)
		return
	}
	a.sysEvent(ctx, "info", "support", fmt.Sprintf("Ticket %s opened by customer #%d: %s", ref, cid, in.Subject))
	a.notifyStaffTicket(ctx, "New ticket", ref, name, in.Subject, in.Fault, in.Priority, in.Message)
	t, _, err := a.ticketDetail(ctx, id, false)
	if err != nil {
		serverError(w, err)
		return
	}
	sysCreated(w, t)
}

// notifyStaffTicket emails the support address and sends the Telegram alert. event: "New ticket" or "Customer reply".
func (a *API) notifyStaffTicket(ctx context.Context, event, ref, name, subj, fault, prio, msg string) {
	var support string
	a.DB.QueryRowContext(ctx, `SELECT v FROM settings WHERE k='support_email'`).Scan(&support)
	a.sendTemplate("ticket_new_staff", support, map[string]string{"event": event, "ref": ref, "name": name, "subject": subj, "fault": ticketFaults[fault], "priority": strings.ToLower(prio), "message": msg})
	// the message log keeps only the first line
	a.sysAlert("tickets", fmt.Sprintf("%s %s\nFrom %s: %s", event, ref, name, subj))
}

func (a *API) portalTicketID(w http.ResponseWriter, r *http.Request) (int64, string, bool) {
	id, okid := pathID(w, r)
	if !okid {
		return 0, "", false
	}
	var status string
	err := a.DB.QueryRowContext(r.Context(), `SELECT status FROM tickets WHERE id=? AND customer_id=?`, id, portalCustomer(r)).Scan(&status)
	if err == sql.ErrNoRows {
		fail(w, http.StatusNotFound, "No such ticket.")
		return 0, "", false
	}
	if err != nil {
		serverError(w, err)
		return 0, "", false
	}
	return id, status, true
}

func (a *API) portalTicketGet(w http.ResponseWriter, r *http.Request) {
	id, _, okt := a.portalTicketID(w, r)
	if !okt {
		return
	}
	ctx := r.Context()
	t, cid, err := a.ticketDetail(ctx, id, false)
	if err != nil {
		serverError(w, err)
		return
	}
	if t["samples"], err = a.ticketSampleCalls(ctx, cid, t["reported"].([]ticketSample), false, false); err != nil {
		serverError(w, err)
		return
	}
	ok(w, t)
}

func (a *API) portalTicketReply(w http.ResponseWriter, r *http.Request) {
	id, status, okt := a.portalTicketID(w, r)
	if !okt {
		return
	}
	var in struct {
		Body string `json:"body"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Body = strings.TrimSpace(in.Body)
	if in.Body == "" || len(in.Body) > 5000 {
		fail(w, http.StatusBadRequest, "Write your message (up to 5000 characters).")
		return
	}
	if status == "CLOSED" {
		fail(w, http.StatusConflict, "This ticket is closed. Open a new one.")
		return
	}
	ctx := r.Context()
	cid := portalCustomer(r)
	var recent int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM ticket_messages m JOIN tickets t ON t.id=m.ticket_id WHERE t.customer_id=? AND m.author='customer' AND m.created_at >= UTC_TIMESTAMP() - INTERVAL 1 HOUR`, cid).Scan(&recent)
	if recent >= 30 {
		fail(w, http.StatusTooManyRequests, "You sent many messages in the last hour. Wait a little and try again.")
		return
	}
	var name, ref, subj, fault, prio string
	a.DB.QueryRowContext(ctx, `SELECT c.name, t.ref, t.subject, t.fault, t.priority FROM tickets t JOIN customers c ON c.id=t.customer_id WHERE t.id=?`, id).Scan(&name, &ref, &subj, &fault, &prio)
	if _, err := a.DB.ExecContext(ctx, `INSERT INTO ticket_messages (ticket_id, author, author_name, body) VALUES (?,?,?,?)`, id, "customer", trimTo(name, 80), in.Body); err != nil {
		serverError(w, err)
		return
	}
	// the customer answered: back to support, and a solved ticket opens again
	a.DB.ExecContext(ctx, `UPDATE tickets SET status=IF(status IN ('WAITING_CUSTOMER','RESOLVED'),'OPEN',status), resolved_at=NULL, updated_at=UTC_TIMESTAMP() WHERE id=?`, id)
	a.notifyStaffTicket(ctx, "Customer reply", ref, name, subj, fault, prio, in.Body)
	a.portalTicketGet(w, r)
}

func (a *API) portalTicketSolved(w http.ResponseWriter, r *http.Request) {
	id, status, okt := a.portalTicketID(w, r)
	if !okt {
		return
	}
	ctx := r.Context()
	if status != "RESOLVED" && status != "CLOSED" {
		a.DB.ExecContext(ctx, `UPDATE tickets SET status='RESOLVED', resolved_at=UTC_TIMESTAMP(), updated_at=UTC_TIMESTAMP() WHERE id=?`, id)
		a.DB.ExecContext(ctx, `INSERT INTO ticket_messages (ticket_id, author, author_name, body) VALUES (?,?,?,?)`, id, "system", "", "The customer marked this ticket as solved.")
	}
	a.portalTicketGet(w, r)
}
