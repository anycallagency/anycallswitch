package api

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/csv"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/dialer"
	"anycall-switch/internal/money"
	"anycall-switch/internal/store"
)

const maxListContacts = 100000

var reHHMM = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// parseContacts reads pasted text or CSV: number[,name[,anything else]]. A header row is skipped.
func parseContacts(text string, limit int) (rows [][3]string, skipped int, problems []string) {
	rd := csv.NewReader(strings.NewReader(text))
	rd.FieldsPerRecord = -1
	rd.LazyQuotes = true
	rd.TrimLeadingSpace = true
	seen := map[string]bool{}
	line := 0
	for {
		rec, err := rd.Read()
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			problems = append(problems, fmt.Sprintf("line %d: %v", line+1, err))
			break
		}
		line++
		if len(rec) == 0 || strings.TrimSpace(strings.Join(rec, "")) == "" {
			continue
		}
		// one number per line also works with ; or tab between fields
		if len(rec) == 1 && strings.ContainsAny(rec[0], ";\t") {
			rec = strings.FieldsFunc(rec[0], func(r rune) bool { return r == ';' || r == '\t' })
		}
		num := dlDigits(rec[0])
		if num == "" || len(num) < 5 || len(num) > 20 {
			if line == 1 {
				continue // header
			}
			skipped++
			if len(problems) < 50 {
				problems = append(problems, fmt.Sprintf("line %d: %q is not a phone number", line, trimTo(rec[0], 40)))
			}
			continue
		}
		if seen[num] {
			skipped++
			continue
		}
		seen[num] = true
		var name, extra string
		if len(rec) > 1 {
			name = trimTo(strings.TrimSpace(rec[1]), 80)
		}
		if len(rec) > 2 {
			extra = trimTo(strings.Join(rec[2:], ", "), 500)
		}
		rows = append(rows, [3]string{num, name, extra})
		if len(rows) >= limit {
			problems = append(problems, fmt.Sprintf("Stopped at %d numbers (the most one list can hold).", limit))
			break
		}
	}
	return rows, skipped, problems
}

// ---------------------------------------------------------------- contact lists

func (a *API) listList(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx := r.Context()
	q := r.URL.Query()
	where, args := s.filter("l.customer_id")
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		where += " AND l.name LIKE ?"
		args = append(args, "%"+v+"%")
	}
	if !s.portal() {
		if mf := newMF(q).in("customer_id", "l.customer_id", mfID); mf.refuse(w) {
			return
		} else {
			where, args = where+mf.sql, append(args, mf.args...)
		}
	}
	total := dlCount(ctx, a.DB, `SELECT COUNT(*) FROM contact_lists l WHERE 1=1`+where, args...)
	limit, offset := clampInt(q.Get("limit"), 100, 1, 1000), clampInt(q.Get("offset"), 0, 0, 1<<30)
	rows, err := dlRows(ctx, a.DB, `SELECT l.id, l.customer_id, COALESCE(c.name,'') AS owner, l.name, l.description, l.created_at,
			(SELECT COUNT(*) FROM contacts x WHERE x.list_id=l.id) AS contacts,
			(SELECT COUNT(*) FROM campaigns x WHERE x.list_id=l.id) AS campaigns
		FROM contact_lists l LEFT JOIN customers c ON c.id=l.customer_id WHERE 1=1`+where+` ORDER BY l.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows, "total": total})
}

func (a *API) listInScope(ctx context.Context, s dscope, id int64) (sql.NullInt64, error) {
	where, args := s.filter("customer_id")
	var cust sql.NullInt64
	err := a.DB.QueryRowContext(ctx, `SELECT customer_id FROM contact_lists WHERE id=?`+where, append([]any{id}, args...)...).Scan(&cust)
	return cust, err
}

func (a *API) listSave(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx := r.Context()
	var id int64
	if r.PathValue("id") != "" {
		var good bool
		if id, good = pathID(w, r); !good {
			return
		}
	}
	var in struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		CustomerID  *int64 `json:"customer_id"`
		Text        string `json:"text"`
	}
	if !readBody(w, r, 8<<20, &in) {
		return
	}
	in.Name, in.Description = strings.TrimSpace(in.Name), strings.TrimSpace(in.Description)
	if in.Name == "" || len(in.Name) > 80 {
		fail(w, http.StatusBadRequest, "Give the list a name (up to 80 characters).")
		return
	}
	var cust sql.NullInt64
	if id > 0 {
		var err error
		if cust, err = a.listInScope(ctx, s, id); err != nil {
			fail(w, http.StatusNotFound, "Contact list not found.")
			return
		}
	}
	if s.portal() {
		cust = sql.NullInt64{Int64: s.cust, Valid: true}
	} else if in.CustomerID != nil {
		cust = sql.NullInt64{}
		if *in.CustomerID > 0 {
			if err := s.mayUse(ctx, a.DB, *in.CustomerID); err != nil {
				a.dlError(w, err)
				return
			}
			cust = sql.NullInt64{Int64: *in.CustomerID, Valid: true}
		}
	}
	if id == 0 {
		res, err := a.DB.ExecContext(ctx, `INSERT INTO contact_lists (customer_id, name, description) VALUES (?,?,?)`, cust, in.Name, trimTo(in.Description, 255))
		if err != nil {
			a.dlError(w, err)
			return
		}
		id, _ = res.LastInsertId()
		a.dlAudit(s, "contact_list.create", fmt.Sprintf("contact_list:%d", id), in.Name)
		w.WriteHeader(http.StatusCreated)
	} else {
		if _, err := a.DB.ExecContext(ctx, `UPDATE contact_lists SET customer_id=?, name=?, description=? WHERE id=?`, cust, in.Name, trimTo(in.Description, 255), id); err != nil {
			a.dlError(w, err)
			return
		}
	}
	out := map[string]any{"id": id}
	if strings.TrimSpace(in.Text) != "" {
		added, skipped, problems, err := a.addContacts(ctx, id, in.Text)
		if err != nil {
			a.dlError(w, err)
			return
		}
		out["added"], out["skipped"], out["problems"] = added, skipped, problems
	}
	ok(w, out)
}

func (a *API) addContacts(ctx context.Context, listID int64, text string) (int64, int, []string, error) {
	have := dlCount(ctx, a.DB, `SELECT COUNT(*) FROM contacts WHERE list_id=?`, listID)
	room := maxListContacts - int(have)
	if room <= 0 {
		return 0, 0, nil, badInput("This list is full (%d numbers). Make another list.", maxListContacts)
	}
	rows, skipped, problems := parseContacts(text, room)
	var added int64
	for i := 0; i < len(rows); i += 500 {
		part := rows[i:min(i+500, len(rows))]
		q := "INSERT IGNORE INTO contacts (list_id, number, name, extra) VALUES " + strings.TrimSuffix(strings.Repeat("(?,?,?,?),", len(part)), ",")
		args := make([]any, 0, 4*len(part))
		for _, c := range part {
			args = append(args, listID, c[0], c[1], c[2])
		}
		res, err := a.DB.ExecContext(ctx, q, args...)
		if err != nil {
			return added, skipped, problems, err
		}
		n, _ := res.RowsAffected()
		added += n
		skipped += len(part) - int(n)
	}
	if problems == nil {
		problems = []string{}
	}
	return added, skipped, problems, nil
}

func (a *API) listDelete(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	if _, err := a.listInScope(ctx, s, id); err != nil {
		fail(w, http.StatusNotFound, "Contact list not found.")
		return
	}
	a.DB.ExecContext(ctx, `DELETE FROM contacts WHERE list_id=?`, id)
	a.DB.ExecContext(ctx, `DELETE FROM contact_lists WHERE id=?`, id)
	a.DB.ExecContext(ctx, `UPDATE campaigns SET list_id=NULL WHERE list_id=?`, id)
	a.dlAudit(s, "contact_list.delete", fmt.Sprintf("contact_list:%d", id), "")
	ok(w, map[string]any{"deleted": true})
}

func (a *API) contactList(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	if _, err := a.listInScope(ctx, s, id); err != nil {
		fail(w, http.StatusNotFound, "Contact list not found.")
		return
	}
	q := r.URL.Query()
	where, args := "", []any{id}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		where = " AND (number LIKE ? OR name LIKE ?)"
		args = append(args, "%"+v+"%", "%"+v+"%")
	}
	total := dlCount(ctx, a.DB, `SELECT COUNT(*) FROM contacts WHERE list_id=?`+where, args...)
	limit, offset := clampInt(q.Get("limit"), 100, 1, 1000), clampInt(q.Get("offset"), 0, 0, 1<<30)
	rows, err := dlRows(ctx, a.DB, `SELECT id, number, name, extra, created_at FROM contacts WHERE list_id=?`+where+` ORDER BY id LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows, "total": total})
}

func (a *API) contactAdd(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	if _, err := a.listInScope(ctx, s, id); err != nil {
		fail(w, http.StatusNotFound, "Contact list not found.")
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if !readBody(w, r, 8<<20, &in) {
		return
	}
	added, skipped, problems, err := a.addContacts(ctx, id, in.Text)
	if err != nil {
		a.dlError(w, err)
		return
	}
	a.dlAudit(s, "contact_list.add", fmt.Sprintf("contact_list:%d", id), fmt.Sprintf("%d added", added))
	ok(w, map[string]any{"added": added, "skipped": skipped, "problems": problems})
}

func (a *API) contactClear(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	if _, err := a.listInScope(ctx, s, id); err != nil {
		fail(w, http.StatusNotFound, "Contact list not found.")
		return
	}
	res, err := a.DB.ExecContext(ctx, `DELETE FROM contacts WHERE list_id=?`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	n, _ := res.RowsAffected()
	a.dlAudit(s, "contact_list.clear", fmt.Sprintf("contact_list:%d", id), fmt.Sprintf("%d removed", n))
	ok(w, map[string]any{"removed": n})
}

// ---------------------------------------------------------------- campaigns

const campCols = `c.id, c.customer_id, COALESCE(cu.name,'') AS owner, c.sip_account_id, COALESCE(s.username,'') AS sip_username, c.name, c.status,
	c.status_note, c.list_id, COALESCE(l.name,'') AS list_name, c.answer_with, c.agent_id, COALESCE(g.name,'') AS agent, c.message_type, c.message_text,
	c.voice_id, c.audio_name, c.audio_seconds, (c.audio IS NOT NULL AND LENGTH(c.audio) > 44) AS has_audio, c.press1_action, c.press1_target,
	c.press1_agent_id, COALESCE(pg.name,'') AS press1_agent, c.caller_id, c.cps, c.max_concurrent, c.attempts, c.retry_minutes, c.start_at,
	TIME_FORMAT(c.hours_from,'%H:%i') AS hours_from, TIME_FORMAT(c.hours_to,'%H:%i') AS hours_to, c.fee_per_call, c.started_at, c.finished_at, c.created_at`

const campJoins = ` FROM campaigns c LEFT JOIN customers cu ON cu.id=c.customer_id LEFT JOIN sip_accounts s ON s.id=c.sip_account_id
	LEFT JOIN contact_lists l ON l.id=c.list_id LEFT JOIN ai_agents g ON g.id=c.agent_id LEFT JOIN ai_agents pg ON pg.id=c.press1_agent_id`

func (a *API) campList(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx := r.Context()
	q := r.URL.Query()
	where, args := s.filter("c.customer_id")
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		where += " AND c.name LIKE ?"
		args = append(args, "%"+v+"%")
	}
	// status, customer (staff only), answer type and agent take comma lists (ANY of the values)
	mf := newMF(q).in("status", "c.status", mfEnum("draft", "running", "paused", "stopped", "done")).
		in("answer_with", "c.answer_with", mfEnum("ivr", "ai")).in("agent_id", "c.agent_id", mfID)
	if !s.portal() {
		mf.in("customer_id", "c.customer_id", mfID)
	}
	if mf.refuse(w) {
		return
	}
	where, args = where+mf.sql, append(args, mf.args...)
	total := dlCount(ctx, a.DB, `SELECT COUNT(*) FROM campaigns c WHERE 1=1`+where, args...)
	limit, offset := clampInt(q.Get("limit"), 50, 1, 500), clampInt(q.Get("offset"), 0, 0, 1<<30)
	rows, err := dlRows(ctx, a.DB, `SELECT `+campCols+`,
			(SELECT COUNT(*) FROM campaign_calls x WHERE x.campaign_id=c.id) AS numbers,
			(SELECT COUNT(*) FROM campaign_calls x WHERE x.campaign_id=c.id AND x.status='pending') AS pending,
			(SELECT COUNT(*) FROM campaign_calls x WHERE x.campaign_id=c.id AND x.status IN ('answered','pressed','optout')) AS answered,
			(SELECT COUNT(*) FROM campaign_calls x WHERE x.campaign_id=c.id AND x.status='pressed') AS pressed,
			(SELECT COUNT(*) FROM campaign_calls x WHERE x.campaign_id=c.id AND x.status IN ('noanswer','busy','failed','dnc')) AS failed,
			(SELECT COUNT(*) FROM campaign_calls x WHERE x.campaign_id=c.id AND x.finished_at IS NULL AND x.status IN ('dialing','answered','pressed','optout')) AS active`+
		campJoins+` WHERE 1=1`+where+` ORDER BY c.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows, "total": total})
}

func (a *API) campLoad(ctx context.Context, s dscope, id int64) (map[string]any, error) {
	where, args := s.filter("c.customer_id")
	rows, err := dlRows(ctx, a.DB, `SELECT `+campCols+campJoins+` WHERE c.id=?`+where, append([]any{id}, args...)...)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, sql.ErrNoRows
	}
	return rows[0], nil
}

func (a *API) campGet(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	c, err := a.campLoad(ctx, s, id)
	if err != nil {
		fail(w, http.StatusNotFound, "Campaign not found.")
		return
	}
	counts := map[string]int64{}
	rows, err := a.DB.QueryContext(ctx, `SELECT status, COUNT(*) FROM campaign_calls WHERE campaign_id=? GROUP BY status`, id)
	if err == nil {
		for rows.Next() {
			var st string
			var n int64
			rows.Scan(&st, &n)
			counts[st] = n
		}
		rows.Close()
	}
	var fees string
	var billsec, attempts int64
	a.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(fee),0), COALESCE(SUM(billsec),0), COALESCE(SUM(attempts),0) FROM campaign_calls WHERE campaign_id=?`, id).
		Scan(&fees, &billsec, &attempts)
	// call minutes are billed by the route script on the campaign's SIP account
	var callCharges string
	started, _ := c["started_at"].(time.Time)
	if !started.IsZero() {
		a.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(d.charge),0) FROM cdrs d WHERE d.sip_account_id=? AND d.started_at>=?
			AND d.dst IN (SELECT number FROM campaign_calls WHERE campaign_id=?)`, c["sip_account_id"], started, id).Scan(&callCharges)
	}
	active := dlCount(ctx, a.DB, `SELECT COUNT(*) FROM campaign_calls WHERE campaign_id=? AND finished_at IS NULL AND status IN ('dialing','answered','pressed','optout')`, id)
	ok(w, map[string]any{"campaign": c, "counts": counts, "active": active, "fees": fees, "call_charges": orZero(callCharges),
		"billsec": billsec, "attempts": attempts, "server_time": time.Now().Format("15:04 MST")})
}

type campIn struct {
	CustomerID    int64   `json:"customer_id"`
	SIPAccountID  int64   `json:"sip_account_id"`
	Name          string  `json:"name"`
	ListID        *int64  `json:"list_id"`
	AnswerWith    string  `json:"answer_with"`
	AgentID       *int64  `json:"agent_id"`
	MessageType   string  `json:"message_type"`
	MessageText   string  `json:"message_text"`
	VoiceID       string  `json:"voice_id"`
	Press1Action  string  `json:"press1_action"`
	Press1Target  string  `json:"press1_target"`
	Press1AgentID *int64  `json:"press1_agent_id"`
	CallerID      string  `json:"caller_id"`
	CPS           float64 `json:"cps"`
	MaxConcurrent int     `json:"max_concurrent"`
	Attempts      int     `json:"attempts"`
	RetryMinutes  int     `json:"retry_minutes"`
	StartAt       string  `json:"start_at"`
	HoursFrom     string  `json:"hours_from"`
	HoursTo       string  `json:"hours_to"`
	FeePerCall    *string `json:"fee_per_call"`
	Numbers       string  `json:"numbers"`
}

// i64p reads a nullable integer column from dlRows.
func i64p(v any) *int64 {
	switch x := v.(type) {
	case int64:
		return &x
	case string:
		if n, err := strconv.ParseInt(x, 10, 64); err == nil {
			return &n
		}
	}
	return nil
}

func asI64(v any) int64 {
	if p := i64p(v); p != nil {
		return *p
	}
	return 0
}

func asStr(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func (a *API) campSave(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx := r.Context()
	var id int64
	if r.PathValue("id") != "" {
		var good bool
		if id, good = pathID(w, r); !good {
			return
		}
	}
	set, _ := store.Settings(ctx, a.DB)
	in := campIn{AnswerWith: "ivr", MessageType: "tts", Press1Action: "number", CPS: 1, MaxConcurrent: 2, Attempts: 1, RetryMinutes: 30}
	var old map[string]any
	if id > 0 {
		var err error
		if old, err = a.campLoad(ctx, s, id); err != nil {
			fail(w, http.StatusNotFound, "Campaign not found.")
			return
		}
		in = campIn{CustomerID: asI64(old["customer_id"]), SIPAccountID: asI64(old["sip_account_id"]), Name: asStr(old["name"]),
			ListID: i64p(old["list_id"]), AnswerWith: asStr(old["answer_with"]), AgentID: i64p(old["agent_id"]), MessageType: asStr(old["message_type"]),
			MessageText: asStr(old["message_text"]), VoiceID: asStr(old["voice_id"]), Press1Action: asStr(old["press1_action"]),
			Press1Target: asStr(old["press1_target"]), Press1AgentID: i64p(old["press1_agent_id"]), CallerID: asStr(old["caller_id"]),
			MaxConcurrent: int(asI64(old["max_concurrent"])), Attempts: int(asI64(old["attempts"])), RetryMinutes: int(asI64(old["retry_minutes"]))}
		in.CPS, _ = strconv.ParseFloat(asStr(old["cps"]), 64)
		if t, isT := old["start_at"].(time.Time); isT {
			in.StartAt = t.Format(time.RFC3339)
		}
		in.HoursFrom, in.HoursTo = asStr(old["hours_from"]), asStr(old["hours_to"])
	}
	if !readBody(w, r, 8<<20, &in) {
		return
	}
	if s.portal() {
		in.CustomerID = s.cust
		in.FeePerCall = nil
	}
	in.Name = strings.TrimSpace(in.Name)
	in.MessageText = strings.TrimSpace(in.MessageText)
	if in.VoiceID == "" {
		in.VoiceID = set["ai_default_voice"]
	}
	bad := ""
	switch {
	case in.Name == "" || len(in.Name) > 80:
		bad = "Give the campaign a name (up to 80 characters)."
	case in.CustomerID <= 0:
		bad = "Pick the owner (the customer who is billed)."
	case in.SIPAccountID <= 0:
		bad = "Pick the SIP account the calls are made from."
	case in.AnswerWith != "ivr" && in.AnswerWith != "ai":
		bad = "Answer with must be the IVR message or an AI agent."
	case in.MessageType != "tts" && in.MessageType != "audio":
		bad = "The message must be text to speech or an uploaded recording."
	case len(in.MessageText) > 1000:
		bad = "The message text is too long (1,000 characters at most)."
	case !reVoiceID.MatchString(in.VoiceID):
		bad = "Pick a voice."
	case in.Press1Action != "number" && in.Press1Action != "sip" && in.Press1Action != "ai" && in.Press1Action != "none":
		bad = "Pick what happens when the person presses 1."
	case in.CPS < 0.1 || in.CPS > 50:
		bad = "Calls per second must be between 0.1 and 50."
	case in.MaxConcurrent < 1 || in.MaxConcurrent > 500:
		bad = "Max simultaneous calls must be between 1 and 500."
	case in.Attempts < 1 || in.Attempts > 5:
		bad = "Attempts per number must be between 1 and 5."
	case in.RetryMinutes < 1 || in.RetryMinutes > 1440:
		bad = "Minutes between attempts must be between 1 and 1440."
	case (in.HoursFrom != "" && !reHHMM.MatchString(in.HoursFrom)) || (in.HoursTo != "" && !reHHMM.MatchString(in.HoursTo)):
		bad = "Calling hours must look like 09:00."
	case (in.HoursFrom == "") != (in.HoursTo == ""):
		bad = "Give both calling-hours times, or neither."
	}
	if bad != "" {
		fail(w, http.StatusBadRequest, bad)
		return
	}
	if err := s.mayUse(ctx, a.DB, in.CustomerID); err != nil {
		a.dlError(w, err)
		return
	}
	if dlCount(ctx, a.DB, `SELECT COUNT(*) FROM sip_accounts WHERE id=? AND customer_id=?`, in.SIPAccountID, in.CustomerID) == 0 {
		fail(w, http.StatusBadRequest, "That SIP account does not belong to the campaign's owner.")
		return
	}
	var callerID string
	if strings.TrimSpace(in.CallerID) != "" {
		if callerID = dlDigits(in.CallerID); len(callerID) < 3 || len(callerID) > 20 {
			fail(w, http.StatusBadRequest, "Caller ID must be a phone number (digits only).")
			return
		}
	}
	var startAt sql.NullTime
	if v := strings.TrimSpace(in.StartAt); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			fail(w, http.StatusBadRequest, "Start time must look like 2027-01-31T09:00:00Z.")
			return
		}
		startAt = sql.NullTime{Time: t.UTC(), Valid: true}
	}
	var listID, agentID, p1Agent sql.NullInt64
	if in.ListID != nil && *in.ListID > 0 {
		var lc sql.NullInt64
		if err := a.DB.QueryRowContext(ctx, `SELECT customer_id FROM contact_lists WHERE id=?`, *in.ListID).Scan(&lc); err != nil ||
			(lc.Valid && lc.Int64 != in.CustomerID) || (!lc.Valid && s.portal()) {
			fail(w, http.StatusBadRequest, "That contact list does not belong to the campaign's owner.")
			return
		}
		listID = sql.NullInt64{Int64: *in.ListID, Valid: true}
	}
	agentOK := func(id int64) bool {
		var gc sql.NullInt64
		var status string
		if err := a.DB.QueryRowContext(ctx, `SELECT customer_id, status FROM ai_agents WHERE id=?`, id).Scan(&gc, &status); err != nil || status != "enabled" {
			return false
		}
		if gc.Valid {
			return gc.Int64 == in.CustomerID
		}
		return !s.portal() // house agents: staff only
	}
	if in.AnswerWith == "ai" {
		if in.AgentID == nil || *in.AgentID <= 0 || !agentOK(*in.AgentID) {
			fail(w, http.StatusBadRequest, "Pick an enabled AI agent that belongs to the campaign's owner.")
			return
		}
		agentID = sql.NullInt64{Int64: *in.AgentID, Valid: true}
	}
	target := ""
	switch in.Press1Action {
	case "number":
		if target = dlDigits(in.Press1Target); len(target) < 3 || len(target) > 20 {
			fail(w, http.StatusBadRequest, "Enter the number calls go to when the person presses 1.")
			return
		}
	case "sip":
		target = strings.TrimSpace(in.Press1Target)
		if dlCount(ctx, a.DB, `SELECT COUNT(*) FROM sip_accounts WHERE username=? AND customer_id=? AND status='active'`, target, in.CustomerID) == 0 {
			fail(w, http.StatusBadRequest, "Press 1 must ring an active SIP account of the campaign's owner.")
			return
		}
	case "ai":
		if in.Press1AgentID == nil || *in.Press1AgentID <= 0 || !agentOK(*in.Press1AgentID) {
			fail(w, http.StatusBadRequest, "Pick the AI agent that takes the call when the person presses 1.")
			return
		}
		p1Agent = sql.NullInt64{Int64: *in.Press1AgentID, Valid: true}
	}
	var hf, ht sql.NullString
	if in.HoursFrom != "" {
		hf, ht = sql.NullString{String: in.HoursFrom + ":00", Valid: true}, sql.NullString{String: in.HoursTo + ":00", Valid: true}
	}
	fee := moneyOf(orZero(set["campaign_fee_per_1k"])) / 1000
	if old != nil {
		fee = moneyOf(old["fee_per_call"])
	}
	if in.FeePerCall != nil {
		f, err := money.Parse(orZero(*in.FeePerCall))
		if err != nil || f < 0 {
			fail(w, http.StatusBadRequest, "Fee per call must be an amount like 0.20.")
			return
		}
		fee = f
	}
	vals := []any{in.CustomerID, in.SIPAccountID, in.Name, listID, in.AnswerWith, agentID, in.MessageType, in.MessageText, in.VoiceID,
		in.Press1Action, target, p1Agent, callerID, in.CPS, in.MaxConcurrent, in.Attempts, in.RetryMinutes, startAt, hf, ht, fee.String()}
	if id == 0 {
		res, err := a.DB.ExecContext(ctx, `INSERT INTO campaigns (customer_id, sip_account_id, name, list_id, answer_with, agent_id, message_type, message_text,
			voice_id, press1_action, press1_target, press1_agent_id, caller_id, cps, max_concurrent, attempts, retry_minutes, start_at, hours_from, hours_to,
			fee_per_call) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, vals...)
		if err != nil {
			a.dlError(w, err)
			return
		}
		id, _ = res.LastInsertId()
		a.dlAudit(s, "campaign.create", fmt.Sprintf("campaign:%d", id), in.Name)
		w.WriteHeader(http.StatusCreated)
	} else {
		// a new text or voice needs new speech; an old recording stays when switching back to "audio"
		if in.MessageType == "tts" && (in.MessageText != asStr(old["message_text"]) || in.VoiceID != asStr(old["voice_id"]) || asStr(old["message_type"]) != "tts") {
			a.DB.ExecContext(ctx, `UPDATE campaigns SET audio=NULL, audio_name='', audio_seconds=0, audio_token='' WHERE id=?`, id)
		}
		if _, err := a.DB.ExecContext(ctx, `UPDATE campaigns SET customer_id=?, sip_account_id=?, name=?, list_id=?, answer_with=?, agent_id=?, message_type=?,
			message_text=?, voice_id=?, press1_action=?, press1_target=?, press1_agent_id=?, caller_id=?, cps=?, max_concurrent=?, attempts=?, retry_minutes=?,
			start_at=?, hours_from=?, hours_to=?, fee_per_call=? WHERE id=?`, append(vals, id)...); err != nil {
			a.dlError(w, err)
			return
		}
		a.dlAudit(s, "campaign.update", fmt.Sprintf("campaign:%d", id), in.Name)
	}
	out := map[string]any{"id": id}
	if strings.TrimSpace(in.Numbers) != "" {
		added, skipped, problems := a.campAddNumbers(ctx, id, in.Numbers)
		out["added"], out["skipped"], out["problems"] = added, skipped, problems
	}
	ok(w, out)
}

func (a *API) campAddNumbers(ctx context.Context, id int64, text string) (int64, int, []string) {
	rows, skipped, problems := parseContacts(text, maxListContacts)
	var added int64
	for i := 0; i < len(rows); i += 500 {
		part := rows[i:min(i+500, len(rows))]
		q := "INSERT IGNORE INTO campaign_calls (campaign_id, number, name) VALUES " + strings.TrimSuffix(strings.Repeat("(?,?,?),", len(part)), ",")
		args := make([]any, 0, 3*len(part))
		for _, c := range part {
			args = append(args, id, c[0], c[1])
		}
		if res, err := a.DB.ExecContext(ctx, q, args...); err == nil {
			n, _ := res.RowsAffected()
			added += n
			skipped += len(part) - int(n)
		}
	}
	if problems == nil {
		problems = []string{}
	}
	return added, skipped, problems
}

func (a *API) campNumbers(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	if _, err := a.campLoad(ctx, s, id); err != nil {
		fail(w, http.StatusNotFound, "Campaign not found.")
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if !readBody(w, r, 8<<20, &in) {
		return
	}
	added, skipped, problems := a.campAddNumbers(ctx, id, in.Text)
	ok(w, map[string]any{"added": added, "skipped": skipped, "problems": problems})
}

func (a *API) campDelete(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	c, err := a.campLoad(ctx, s, id)
	if err != nil {
		fail(w, http.StatusNotFound, "Campaign not found.")
		return
	}
	if asStr(c["status"]) == "running" {
		fail(w, http.StatusConflict, "Stop the campaign before deleting it.")
		return
	}
	a.DB.ExecContext(ctx, `DELETE FROM campaign_calls WHERE campaign_id=?`, id)
	a.DB.ExecContext(ctx, `DELETE FROM campaigns WHERE id=?`, id)
	a.dlAudit(s, "campaign.delete", fmt.Sprintf("campaign:%d", id), fmt.Sprint(c["name"]))
	ok(w, map[string]any{"deleted": true})
}

// speak makes the campaign's message with ElevenLabs and stores it.
func (a *API) speak(ctx context.Context, id int64, text, voice string) (int, error) {
	if strings.TrimSpace(text) == "" {
		return 0, badInput("Write the message the person will hear first.")
	}
	set, _ := store.Settings(ctx, a.DB)
	if set["elevenlabs_api_key"] == "" {
		return 0, badInput("Text to speech needs the ElevenLabs API key on AI Setup. Add it there, or upload a recording instead.")
	}
	if voice == "" {
		voice = set["ai_default_voice"]
	}
	if voice == "" {
		return 0, badInput("Pick a voice for the message.")
	}
	wav, err := dialer.NewElevenLabs(set).Speech(ctx, voice, setOr(set, "elevenlabs_model", "eleven_multilingual_v2"), text)
	if err != nil {
		return 0, err
	}
	secs := dialer.WAVSeconds(wav)
	_, err = a.DB.ExecContext(ctx, `UPDATE campaigns SET audio=?, audio_name='Text to speech', audio_seconds=?, audio_token=? WHERE id=?`,
		wav, secs, dialer.RandHex(16), id)
	return secs, err
}

func (a *API) campTTS(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	c, err := a.campLoad(ctx, s, id)
	if err != nil {
		fail(w, http.StatusNotFound, "Campaign not found.")
		return
	}
	secs, err := a.speak(ctx, id, asStr(c["message_text"]), asStr(c["voice_id"]))
	if err != nil {
		a.dlError(w, err)
		return
	}
	a.DB.ExecContext(ctx, `UPDATE campaigns SET message_type='tts' WHERE id=?`, id)
	ok(w, map[string]any{"seconds": secs})
}

func (a *API) campAudio(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	if _, err := a.campLoad(ctx, s, id); err != nil {
		fail(w, http.StatusNotFound, "Campaign not found.")
		return
	}
	var in struct {
		Name string `json:"name"`
		Data string `json:"data"`
	}
	if !readBody(w, r, 12<<20, &in) {
		return
	}
	if i := strings.Index(in.Data, "base64,"); i >= 0 {
		in.Data = in.Data[i+7:]
	}
	raw, err := base64.StdEncoding.DecodeString(in.Data)
	if err != nil || len(raw) == 0 {
		fail(w, http.StatusBadRequest, "The file did not arrive. Pick it again.")
		return
	}
	if len(raw) > 8<<20 {
		fail(w, http.StatusBadRequest, "The file is too large (8 MB at most).")
		return
	}
	wav, secs, err := dialer.NormalizeWAV(raw)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	name := trimTo(strings.TrimSpace(in.Name), 120)
	if name == "" {
		name = "recording.wav"
	}
	if _, err := a.DB.ExecContext(ctx, `UPDATE campaigns SET audio=?, audio_name=?, audio_seconds=?, audio_token=?, message_type='audio' WHERE id=?`,
		wav, name, secs, dialer.RandHex(16), id); err != nil {
		serverError(w, err)
		return
	}
	a.dlAudit(s, "campaign.audio", fmt.Sprintf("campaign:%d", id), name)
	ok(w, map[string]any{"seconds": secs, "name": name})
}

func (a *API) campAudioFile(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	where, args := s.filter("customer_id")
	var audio []byte
	if err := a.DB.QueryRowContext(ctx, `SELECT audio FROM campaigns WHERE id=?`+where, append([]any{id}, args...)...).Scan(&audio); err != nil || len(audio) <= 44 {
		fail(w, http.StatusNotFound, "This campaign has no message audio yet.")
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(audio)
}

func (a *API) campControl(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	ctx := r.Context()
	c, err := a.campLoad(ctx, s, id)
	if err != nil {
		fail(w, http.StatusNotFound, "Campaign not found.")
		return
	}
	action := r.PathValue("action")
	now := time.Now().UTC()
	status := asStr(c["status"])
	msg := ""
	switch action {
	case "start", "resume":
		if status == "running" {
			msg = "The campaign is already running."
			break
		}
		if err := a.campStart(ctx, c, now); err != nil {
			a.dlError(w, err)
			return
		}
		msg = "Campaign started."
	case "pause":
		if status != "running" {
			fail(w, http.StatusConflict, "Only a running campaign can be paused.")
			return
		}
		a.DB.ExecContext(ctx, `UPDATE campaigns SET status='paused', status_note='Paused. Calls in progress finish normally.' WHERE id=?`, id)
		msg = "Campaign paused."
	case "stop":
		if status == "draft" || status == "stopped" || status == "done" {
			fail(w, http.StatusConflict, "The campaign is not running.")
			return
		}
		a.DB.ExecContext(ctx, `UPDATE campaign_calls SET status='cancelled', note='Campaign stopped.' WHERE campaign_id=? AND status='pending'`, id)
		a.DB.ExecContext(ctx, `UPDATE campaigns SET status='stopped', status_note='Stopped. Calls in progress finish normally.', finished_at=? WHERE id=?`, now, id)
		msg = "Campaign stopped."
	case "requeue":
		if status == "running" {
			fail(w, http.StatusConflict, "Pause the campaign first.")
			return
		}
		res, _ := a.DB.ExecContext(ctx, `UPDATE campaign_calls SET status='pending', attempts=0, next_at=NULL, finished_at=NULL, note='' WHERE campaign_id=?
			AND status IN ('noanswer','busy','failed','cancelled')`, id)
		n, _ := res.RowsAffected()
		ok(w, map[string]any{"requeued": n, "message": fmt.Sprintf("%d numbers will be called again. Start the campaign to call them.", n)})
		a.dlAudit(s, "campaign.requeue", fmt.Sprintf("campaign:%d", id), "")
		return
	default:
		fail(w, http.StatusNotFound, "Unknown action.")
		return
	}
	a.dlAudit(s, "campaign."+action, fmt.Sprintf("campaign:%d", id), "")
	ok(w, map[string]any{"message": msg})
}

func (a *API) campStart(ctx context.Context, c map[string]any, now time.Time) error {
	id := asI64(c["id"])
	if l := i64p(c["list_id"]); l != nil {
		a.DB.ExecContext(ctx, `INSERT IGNORE INTO campaign_calls (campaign_id, number, name) SELECT ?, number, name FROM contacts WHERE list_id=?`, id, *l)
	}
	a.DB.ExecContext(ctx, `UPDATE campaign_calls SET status='pending', next_at=NULL, note='' WHERE campaign_id=? AND status='cancelled'`, id)
	total := dlCount(ctx, a.DB, `SELECT COUNT(*) FROM campaign_calls WHERE campaign_id=?`, id)
	pending := dlCount(ctx, a.DB, `SELECT COUNT(*) FROM campaign_calls WHERE campaign_id=? AND status='pending'`, id)
	if total == 0 {
		return badInput("Add numbers or pick a contact list first.")
	}
	if pending == 0 {
		return badInput("Every number has been called. Use \"Call again\" to queue the unanswered ones.")
	}
	if asStr(c["answer_with"]) == "ivr" {
		if !truthy(c["has_audio"]) || dlCount(ctx, a.DB, `SELECT COUNT(*) FROM campaigns WHERE id=? AND audio_token<>''`, id) == 0 {
			if asStr(c["message_type"]) != "tts" {
				return badInput("Upload the message recording first.")
			}
			if _, err := a.speak(ctx, id, asStr(c["message_text"]), asStr(c["voice_id"])); err != nil {
				return err
			}
		}
		if asStr(c["press1_action"]) == "ai" && dlCount(ctx, a.DB, `SELECT COUNT(*) FROM ai_agents WHERE id=? AND sip_uri<>''`, c["press1_agent_id"]) == 0 {
			return badInput("The press-1 AI agent has no SIP address yet. Add it on the AI agents page.")
		}
	} else if dlCount(ctx, a.DB, `SELECT COUNT(*) FROM ai_agents WHERE id=? AND sip_uri<>''`, c["agent_id"]) == 0 {
		return badInput("The AI agent has no SIP address yet. Add it on the AI agents page.")
	}
	if dlCount(ctx, a.DB, `SELECT COUNT(*) FROM sip_accounts s JOIN customers c ON c.id=s.customer_id WHERE s.id=? AND s.status='active' AND c.status='active'`,
		c["sip_account_id"]) == 0 {
		return badInput("The SIP account (or its customer) is not active.")
	}
	avail, err := dialer.Available(ctx, a.DB, asI64(c["customer_id"]))
	if err != nil {
		return err
	}
	if avail <= 0 {
		return payErr{"Not enough balance. Top up, then start the campaign."}
	}
	_, err = a.DB.ExecContext(ctx, `UPDATE campaigns SET status='running', status_note='', started_at=COALESCE(started_at, ?), finished_at=NULL WHERE id=?`, now, id)
	return err
}

type payErr struct{ msg string }

func (e payErr) Error() string { return e.msg }

func truthy(v any) bool {
	switch x := v.(type) {
	case int64:
		return x != 0
	case bool:
		return x
	case string:
		return x == "1"
	}
	return false
}

var callStatusSets = map[string][]string{
	"answered": {"answered", "pressed", "optout"},
	"pressed":  {"pressed"},
	"failed":   {"noanswer", "busy", "failed", "dnc"},
	"pending":  {"pending", "dialing"},
}

// campCallsQuery: the campaign's call filter. bad is a refusal of the status filter (400).
func (a *API) campCallsQuery(r *http.Request, s dscope) (id int64, where string, args []any, found bool, bad string) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, "", nil, false, ""
	}
	if _, err := a.campLoad(r.Context(), s, id); err != nil {
		return 0, "", nil, false, ""
	}
	where, args = " WHERE campaign_id=?", []any{id}
	// status takes a comma list: the groups (answered, failed, pending, pressed) and the raw call states; "all" = every call
	var set []any
	sts, err := listValues(r.URL.Query(), "status")
	if err != nil {
		return id, "", nil, true, err.Error()
	}
	for _, st := range sts {
		if st == "all" {
			continue
		}
		if g, isSet := callStatusSets[st]; isSet {
			for _, x := range g {
				set = append(set, x)
			}
		} else if campCallStates[st] {
			set = append(set, st)
		} else {
			return id, "", nil, true, fmt.Sprintf("Unknown status: %s. Use one or more of: all, answered, failed, pending, pressed, or a call state.", st)
		}
	}
	if len(set) > 0 {
		where += " AND status IN (" + strings.TrimSuffix(strings.Repeat("?,", len(set)), ",") + ")"
		args = append(args, set...)
	}
	if v := strings.TrimSpace(r.URL.Query().Get("q")); v != "" {
		where += " AND (number LIKE ? OR name LIKE ?)"
		args = append(args, "%"+v+"%", "%"+v+"%")
	}
	return id, where, args, true, ""
}

func (a *API) campCalls(w http.ResponseWriter, r *http.Request, s dscope) {
	_, where, args, found, bad := a.campCallsQuery(r, s)
	if !found {
		fail(w, http.StatusNotFound, "Campaign not found.")
		return
	}
	if bad != "" {
		fail(w, http.StatusBadRequest, bad)
		return
	}
	ctx := r.Context()
	q := r.URL.Query()
	total := dlCount(ctx, a.DB, `SELECT COUNT(*) FROM campaign_calls`+where, args...)
	limit, offset := clampInt(q.Get("limit"), 50, 1, 1000), clampInt(q.Get("offset"), 0, 0, 1<<30)
	rows, err := dlRows(ctx, a.DB, `SELECT id, number, name, status, attempts, dtmf, next_at, dialed_at, answered_at, finished_at, billsec, fee, note
		FROM campaign_calls`+where+` ORDER BY COALESCE(dialed_at, '9999-01-01') DESC, id LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows, "total": total})
}

func (a *API) campCallsCSV(w http.ResponseWriter, r *http.Request, s dscope) {
	id, where, args, found, bad := a.campCallsQuery(r, s)
	if !found {
		fail(w, http.StatusNotFound, "Campaign not found.")
		return
	}
	if bad != "" {
		fail(w, http.StatusBadRequest, bad)
		return
	}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT number, name, status, attempts, dtmf, dialed_at, answered_at, billsec, fee, note FROM campaign_calls`+where+
		` ORDER BY id LIMIT 200000`, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"campaign-%d-calls.csv\"", id))
	cw := csv.NewWriter(w)
	cw.Write([]string{"number", "name", "result", "attempts", "key", "dialed_at", "answered_at", "billsec", "fee", "note"})
	for rows.Next() {
		var num, name, st, dtmf, fee, note string
		var att, bs int
		var dialed, answered sql.NullTime
		rows.Scan(&num, &name, &st, &att, &dtmf, &dialed, &answered, &bs, &fee, &note)
		ts := func(t sql.NullTime) string {
			if !t.Valid {
				return ""
			}
			return t.Time.UTC().Format(time.RFC3339)
		}
		cw.Write([]string{num, dlCSVSafe(name), st, strconv.Itoa(att), dtmf, ts(dialed), ts(answered), strconv.Itoa(bs), fee, dlCSVSafe(note)})
	}
	cw.Flush()
}

// dlCSVSafe stops a spreadsheet from running a cell as a formula.
func dlCSVSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@", rune(s[0])) {
		return "'" + s
	}
	return s
}

// ---------------------------------------------------------------- do not call

func (a *API) dncList(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx := r.Context()
	q := r.URL.Query()
	where, args := "", []any{}
	if s.portal() {
		where, args = " AND d.customer_id=?", []any{s.cust}
	} else if sw, sa := custScope(r, "d.customer_id"); sw != "" {
		where, args = " AND (d.customer_id=0"+strings.Replace(sw, " AND ", " OR ", 1)+")", sa
	}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		where += " AND d.number LIKE ?"
		args = append(args, "%"+v+"%")
	}
	total := dlCount(ctx, a.DB, `SELECT COUNT(*) FROM dnc_numbers d WHERE 1=1`+where, args...)
	limit, offset := clampInt(q.Get("limit"), 100, 1, 1000), clampInt(q.Get("offset"), 0, 0, 1<<30)
	rows, err := dlRows(ctx, a.DB, `SELECT d.customer_id, COALESCE(c.name,'') AS customer, d.number, d.source, d.created_at FROM dnc_numbers d
		LEFT JOIN customers c ON c.id=d.customer_id WHERE 1=1`+where+` ORDER BY d.created_at DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows, "total": total})
}

func (a *API) dncAdd(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx := r.Context()
	var in struct {
		Text       string `json:"text"`
		CustomerID int64  `json:"customer_id"`
	}
	if !readBody(w, r, 4<<20, &in) {
		return
	}
	cust := in.CustomerID
	if s.portal() {
		cust = s.cust
	} else if cust > 0 {
		if err := s.mayUse(ctx, a.DB, cust); err != nil {
			a.dlError(w, err)
			return
		}
	} else if u := currentUser(r); u != nil && u.OwnOnly {
		fail(w, http.StatusForbidden, "Pick one of your customers; only full staff can block a number for everyone.")
		return
	}
	rows, skipped, problems := parseContacts(in.Text, 100000)
	var added int64
	for _, c := range rows {
		res, err := a.DB.ExecContext(ctx, `INSERT IGNORE INTO dnc_numbers (customer_id, number, source) VALUES (?,?,'added by hand')`, cust, c[0])
		if err != nil {
			serverError(w, err)
			return
		}
		n, _ := res.RowsAffected()
		added += n
	}
	a.dlAudit(s, "dnc.add", fmt.Sprintf("customer:%d", cust), fmt.Sprintf("%d numbers", added))
	ok(w, map[string]any{"added": added, "skipped": skipped, "problems": problems})
}

func (a *API) dncDelete(w http.ResponseWriter, r *http.Request, s dscope) {
	num := dlDigits(r.PathValue("number"))
	cust, _ := strconv.ParseInt(r.URL.Query().Get("customer_id"), 10, 64)
	if s.portal() {
		cust = s.cust
	} else if cust > 0 {
		if err := s.mayUse(r.Context(), a.DB, cust); err != nil {
			a.dlError(w, err)
			return
		}
	} else if u := currentUser(r); u != nil && u.OwnOnly {
		fail(w, http.StatusForbidden, "Only full staff can change the list for everyone.")
		return
	}
	res, err := a.DB.ExecContext(r.Context(), `DELETE FROM dnc_numbers WHERE customer_id=? AND number=?`, cust, num)
	if err != nil {
		serverError(w, err)
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		fail(w, http.StatusNotFound, "That number is not on the list.")
		return
	}
	a.dlAudit(s, "dnc.delete", fmt.Sprintf("customer:%d", cust), num)
	ok(w, map[string]any{"deleted": true})
}

// ---------------------------------------------------------------- Asterisk's side

// dialerHook takes the dialplan's reports for one campaign call (see install/asterisk/extensions.conf).
func (a *API) dialerHook(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	token := r.PathValue("token")
	ctx := r.Context()
	var status, stored, number string
	var campID, custID int64
	err := a.DB.QueryRowContext(ctx, `SELECT cc.status, cc.token, cc.number, cc.campaign_id, c.customer_id FROM campaign_calls cc JOIN campaigns c ON c.id=cc.campaign_id
		WHERE cc.id=?`, id).Scan(&status, &stored, &number, &campID, &custID)
	if err != nil || len(token) < 16 || stored == "" || subtle.ConstantTimeCompare([]byte(token), []byte(stored)) != 1 {
		http.Error(w, "unknown call", http.StatusNotFound)
		return
	}
	q := r.URL.Query()
	now := time.Now().UTC()
	switch q.Get("ev") {
	case "answered":
		a.DB.ExecContext(ctx, `UPDATE campaign_calls SET status='answered', answered_at=? WHERE id=? AND status='dialing'`, now, id)
	case "key":
		k := strings.Map(func(r rune) rune {
			if (r >= '0' && r <= '9') || r == '*' || r == '#' {
				return r
			}
			return -1
		}, q.Get("k"))
		k = trimTo(k, 10)
		switch k {
		case "1":
			a.DB.ExecContext(ctx, `UPDATE campaign_calls SET status='pressed', dtmf='1', answered_at=COALESCE(answered_at, ?), note='Pressed 1.' WHERE id=? AND status IN ('dialing','answered')`, now, id)
		case "9":
			a.DB.ExecContext(ctx, `UPDATE campaign_calls SET status='optout', dtmf='9', answered_at=COALESCE(answered_at, ?), note='Pressed 9: added to do-not-call.' WHERE id=? AND status IN ('dialing','answered')`, now, id)
			a.DB.ExecContext(ctx, `INSERT IGNORE INTO dnc_numbers (customer_id, number, source) VALUES (?,?,?)`, custID, number, fmt.Sprintf("pressed 9 in campaign #%d", campID))
		case "":
		default:
			a.DB.ExecContext(ctx, `UPDATE campaign_calls SET dtmf=?, note=? WHERE id=? AND status='answered'`, k, "Pressed "+k+".", id)
		}
	case "nokey":
		a.DB.ExecContext(ctx, `UPDATE campaign_calls SET note='Answered, no key pressed.' WHERE id=? AND status='answered'`, id)
	case "ai":
		a.DB.ExecContext(ctx, `UPDATE campaign_calls SET note='Connected to the AI agent.' WHERE id=? AND status IN ('answered','pressed')`, id)
	case "end":
		if status == "dialing" {
			dialer.FinishAttempt(ctx, a.DB, id, "noanswer", "Not answered.", now)
			break
		}
		secs, _ := strconv.Atoi(q.Get("secs"))
		a.DB.ExecContext(ctx, `UPDATE campaign_calls SET billsec=?, finished_at=COALESCE(finished_at, ?) WHERE id=?`, max(0, min(secs, 86400)), now, id)
	case "leg":
		if status != "dialing" {
			break
		}
		st := strings.ToUpper(q.Get("st"))
		cause := q.Get("cause")
		switch st {
		case "NOANSWER", "CANCEL":
			dialer.FinishAttempt(ctx, a.DB, id, "noanswer", "No answer.", now)
		case "BUSY":
			dialer.FinishAttempt(ctx, a.DB, id, "busy", "Busy.", now)
		case "ANSWER":
			// the far end answered but the campaign side never reported; the end report closes it
		default:
			note := "The call failed"
			if st != "" {
				note += " (" + trimTo(st, 20) + ")"
			} else {
				note = "The switch refused the call"
			}
			if c := dlDigits(cause); c != "" {
				note += ", cause " + c
			}
			dialer.FinishAttempt(ctx, a.DB, id, "failed", note+".", now)
		}
	default:
		http.Error(w, "unknown event", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	w.Write([]byte("ok"))
}

// dialerAudio serves a campaign's message to Asterisk (Playback of an http address).
func (a *API) dialerAudio(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	token := strings.TrimSuffix(r.PathValue("file"), ".wav")
	var stored string
	var audio []byte
	err := a.DB.QueryRowContext(r.Context(), `SELECT audio_token, audio FROM campaigns WHERE id=?`, id).Scan(&stored, &audio)
	if err != nil || len(token) < 16 || stored == "" || subtle.ConstantTimeCompare([]byte(token), []byte(stored)) != 1 || len(audio) <= 44 {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "max-age=3600")
	w.Write(audio)
}
