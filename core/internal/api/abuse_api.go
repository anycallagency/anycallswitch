package api

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"anycall-switch/internal/clock"
)

var abuseCategories = []string{"robocall", "spam", "fraud", "spoofing", "harassment", "other"}

// abuseLimit allows a few reports per address per hour, so the public form cannot be used to flood the table.
var abuseLimit = struct {
	sync.Mutex
	hits map[string][]time.Time
}{hits: map[string][]time.Time{}}

func abuseAllowed(ip string) bool {
	abuseLimit.Lock()
	defer abuseLimit.Unlock()
	cut := time.Now().Add(-time.Hour)
	keep := abuseLimit.hits[ip][:0]
	for _, t := range abuseLimit.hits[ip] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	if len(keep) >= 5 {
		abuseLimit.hits[ip] = keep
		return false
	}
	abuseLimit.hits[ip] = append(keep, time.Now())
	if len(abuseLimit.hits) > 10000 { // keep memory bounded
		for k := range abuseLimit.hits {
			delete(abuseLimit.hits, k)
			break
		}
	}
	return true
}

type abuseIn struct {
	Name         string `json:"name"`
	Email        string `json:"email"`
	Category     string `json:"category"`
	Number       string `json:"number"`
	CalledNumber string `json:"called_number"`
	CallTime     string `json:"call_time"`
	Account      string `json:"reported_account"`
	Contact      string `json:"reporter_contact"`
	Details      string `json:"details"`
	Website      string `json:"website"` // honeypot: people leave it empty
}

// abusePublic takes a report from the public form (JSON or a plain HTML form post).
func (a *API) abusePublic(w http.ResponseWriter, r *http.Request) {
	form := !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json")
	reply := func(code int, msg string) {
		if form {
			abusePage(w, code, msg)
			return
		}
		if code >= 400 {
			fail(w, code, msg)
			return
		}
		ok(w, map[string]any{"ok": true, "message": msg})
	}
	var in abuseIn
	var ev *abuseFile
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		r.Body = http.MaxBytesReader(w, r.Body, abuseMaxFile+64<<10)
		if err := r.ParseMultipartForm(abuseMaxFile + 64<<10); err != nil {
			reply(http.StatusBadRequest, "The form could not be read. Attachments can be at most 2 MB.")
			return
		}
		v := r.MultipartForm.Value
		get := func(k string) string {
			if len(v[k]) > 0 {
				return v[k][0]
			}
			return ""
		}
		in = abuseIn{Name: get("name"), Email: get("email"), Category: get("category"), Number: get("number"), CalledNumber: get("called_number"),
			CallTime: get("call_time"), Account: get("reported_account"), Contact: get("reporter_contact"), Details: get("details"), Website: get("website")}
		var msg string
		if ev, msg = abuseReadFile(r, "evidence"); msg != "" {
			reply(http.StatusBadRequest, msg)
			return
		}
	} else if form {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		v, err := url.ParseQuery(string(body))
		if err != nil {
			reply(http.StatusBadRequest, "The form could not be read.")
			return
		}
		in = abuseIn{Name: v.Get("name"), Email: v.Get("email"), Category: v.Get("category"), Number: v.Get("number"),
			CalledNumber: v.Get("called_number"), CallTime: v.Get("call_time"), Account: v.Get("reported_account"), Contact: v.Get("reporter_contact"),
			Details: v.Get("details"), Website: v.Get("website")}
	} else if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
		reply(http.StatusBadRequest, "The request body is not valid JSON.")
		return
	}
	ip := clientIP(r)
	if !abuseAllowed(ip) {
		reply(http.StatusTooManyRequests, "Too many reports from your address. Try again in an hour.")
		return
	}
	if in.Website != "" { // a bot filled the hidden field: accept silently, store nothing
		reply(http.StatusOK, "Thank you. Your report has been received.")
		return
	}
	in.Details = strings.TrimSpace(in.Details)
	in.Number = strings.TrimSpace(in.Number)
	in.Email = strings.TrimSpace(in.Email)
	if len(in.Details) < 10 {
		reply(http.StatusBadRequest, "Describe what happened (at least a sentence).")
		return
	}
	if in.Number == "" {
		reply(http.StatusBadRequest, "Enter the number that called you or sent the message.")
		return
	}
	if in.Email != "" && (!strings.Contains(in.Email, "@") || len(in.Email) > 160) {
		reply(http.StatusBadRequest, "Enter a valid email address, or leave it empty.")
		return
	}
	if !contains(abuseCategories, in.Category) {
		in.Category = "other"
	}
	// link to a customer when the number is one of ours
	digits := digitsOnly(in.Number)
	var cust sql.NullInt64
	if len(digits) >= 6 {
		a.DB.QueryRowContext(r.Context(), `SELECT customer_id FROM (
			SELECT customer_id FROM dids WHERE customer_id IS NOT NULL AND (number=? OR number=CONCAT('+',?))
			UNION ALL SELECT customer_id FROM sip_accounts WHERE callerid IN (?, CONCAT('+',?))
			UNION ALL SELECT customer_id FROM stir_tns WHERE tn=? AND customer_id IS NOT NULL) x LIMIT 1`,
			digits, digits, digits, digits, digits).Scan(&cust)
	}
	var custArg any
	if cust.Valid {
		custArg = cust.Int64
	}
	res, err := a.DB.ExecContext(r.Context(), `INSERT INTO abuse_reports (name, email, reporter_contact, category, number, called_number, reported_account, call_time, details, ip, customer_id, notes)
		VALUES (?,?,?,?,?,?,?,?,?,?,?, '')`, trimTo(strings.TrimSpace(in.Name), 120), trimTo(in.Email, 160), trimTo(strings.TrimSpace(in.Contact), 120), in.Category, trimTo(in.Number, 40),
		trimTo(strings.TrimSpace(in.CalledNumber), 40), trimTo(strings.TrimSpace(in.Account), 120), trimTo(strings.TrimSpace(in.CallTime), 60), trimTo(in.Details, 8000), trimTo(ip, 45), custArg)
	if err != nil {
		serverError(w, err)
		return
	}
	id, _ := res.LastInsertId()
	if ev != nil {
		a.DB.ExecContext(r.Context(), `UPDATE abuse_reports SET evidence_name=?, evidence_type=?, evidence_size=?, evidence=? WHERE id=?`, ev.Name, ev.Type, len(ev.Data), ev.Data, id)
	}
	reply(http.StatusOK, fmt.Sprintf("Thank you. Your report has been received (reference AR-%d). We review every report.", id))
}

func digitsOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

const abuseHead = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Report abuse</title><link rel="stylesheet" href="/app.css"><link rel="stylesheet" href="/stir.css"></head><body class="abuse-public"><main class="abuse-wrap">`

// abuseForm is the public report form. It works without JavaScript.
func (a *API) abuseForm(w http.ResponseWriter, r *http.Request) {
	var company string
	a.DB.QueryRowContext(r.Context(), `SELECT v FROM settings WHERE k='company_name'`).Scan(&company)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	opts := ""
	for _, c := range abuseCategories {
		opts += `<option value="` + c + `">` + strings.ToUpper(c[:1]) + c[1:] + `</option>`
	}
	fmt.Fprint(w, abuseHead+`<div class="card abuse-card"><div class="card-head"><h1>Report abuse</h1></div><div class="card-body">
<p class="note">Received an unwanted call or message from a number on `+html.EscapeString(def2(company, "our network"))+`? Tell us. Reports go straight to our abuse desk.</p>
<form method="post" action="/api/public/abuse" class="abuse-form" enctype="multipart/form-data">
<label>What happened<select name="category">`+opts+`</select></label>
<label>Number that called you <input name="number" required maxlength="40" inputmode="tel" placeholder="1 202 555 0100"></label>
<label>Your number (optional) <input name="called_number" maxlength="40" inputmode="tel"></label>
<label>When (optional) <input name="call_time" maxlength="60" placeholder="2026-12-26 14:05 UTC"></label>
<label>Account or sender name, if you know it (optional) <input name="reported_account" maxlength="120"></label>
<label>Details <textarea name="details" required minlength="10" maxlength="8000" rows="6"></textarea></label>
<label>Your name (optional) <input name="name" maxlength="120"></label>
<label>Your email (optional, for a reply) <input name="email" type="email" maxlength="160"></label>
<label>Other contact (optional: phone or messenger) <input name="reporter_contact" maxlength="120"></label>
<label>Evidence (optional: screenshot, recording or PDF, up to 2 MB) <input name="evidence" type="file" accept="image/png,image/jpeg,application/pdf,audio/mpeg,audio/wav,text/plain"></label>
<label class="hp" aria-hidden="true">Website <input name="website" tabindex="-1" autocomplete="off"></label>
<button class="btn primary" type="submit">Send report</button></form></div></div></main></body></html>`)
}

func abusePage(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	cls := stirPick(code >= 400, "banner err", "banner ok")
	fmt.Fprint(w, abuseHead+`<div class="card abuse-card"><div class="card-body"><div class="`+cls+`">`+html.EscapeString(msg)+`</div>
<p><a href="/abuse">Send another report</a></p></div></div></main></body></html>`)
}

// ---------------------------------------------------------------- admin triage

var abuseStatuses = []string{"new", "investigating", "actioned", "not_ours", "closed"}

const abuseMaxFile = 2 << 20

var abuseFileTypes = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "application/pdf": ".pdf", "audio/mpeg": ".mp3",
	"audio/wav": ".wav", "audio/x-wav": ".wav", "text/plain": ".txt"}

type abuseFile struct {
	Name, Type string
	Data       []byte
}

// abuseReadFile takes an optional attachment from a multipart form. The type is sniffed, not trusted.
func abuseReadFile(r *http.Request, field string) (*abuseFile, string) {
	f, hdr, err := r.FormFile(field)
	if err != nil {
		return nil, ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, abuseMaxFile+1))
	if err != nil {
		return nil, "The attachment could not be read."
	}
	return abuseCheckFile(hdr.Filename, data)
}

// abuseCheckFile sniffs the bytes (the sender's type is never trusted) and cleans the file name.
func abuseCheckFile(filename string, data []byte) (*abuseFile, string) {
	if len(data) == 0 {
		return nil, ""
	}
	if len(data) > abuseMaxFile {
		return nil, "Attachments can be at most 2 MB."
	}
	typ := http.DetectContentType(data)
	if i := strings.Index(typ, ";"); i > 0 {
		typ = typ[:i]
	}
	if typ == "application/octet-stream" && strings.HasSuffix(strings.ToLower(filename), ".mp3") {
		typ = "audio/mpeg"
	}
	if _, okT := abuseFileTypes[typ]; !okT {
		return nil, "Attach a PNG or JPEG picture, a PDF, an MP3 or WAV recording, or a text file."
	}
	name := strings.Map(func(c rune) rune {
		if c < 32 || c == '"' || c == '\\' || c == '/' {
			return '_'
		}
		return c
	}, filename)
	return &abuseFile{Name: trimTo(name, 160), Type: typ, Data: data}, ""
}

func abuseStatus(s string) string { // older names still accepted
	switch s {
	case "resolved":
		return "actioned"
	case "rejected":
		return "closed"
	}
	return s
}

const abuseCols = `ar.id, ar.created_at, ar.name, ar.email, ar.reporter_contact, ar.category, ar.number, ar.called_number, ar.reported_account, ar.call_time,
	ar.details, ar.ip, ar.status, ar.customer_id, COALESCE(cu.name,''), ar.notes, ar.handled_by, ar.handled_at, ar.evidence_name, ar.evidence_type, ar.evidence_size`

func scanAbuse(sc interface{ Scan(...any) error }) (map[string]any, error) {
	var id int64
	var at time.Time
	var name, email, contact, cat, num, called, acct, when, det, ip, st, cname, notes, by, evName, evType string
	var evSize int
	var cust sql.NullInt64
	var handled sql.NullTime
	if err := sc.Scan(&id, &at, &name, &email, &contact, &cat, &num, &called, &acct, &when, &det, &ip, &st, &cust, &cname, &notes, &by, &handled, &evName, &evType, &evSize); err != nil {
		return nil, err
	}
	m := map[string]any{"id": id, "ref": fmt.Sprintf("AR-%d", id), "created_at": at, "name": name, "email": email, "reporter_contact": contact,
		"category": cat, "number": num, "called_number": called, "reported_account": acct, "call_time": when, "details": det, "ip": ip, "status": st,
		"customer_id": cust.Int64, "customer": cname, "notes": notes, "handled_by": by, "handled_at": nullTime(handled), "evidence": nil}
	if evSize > 0 {
		m["evidence"] = map[string]any{"name": evName, "type": evType, "size": evSize}
	}
	return m, nil
}

func (a *API) abuseList(w http.ResponseWriter, r *http.Request) {
	where, args := "WHERE 1=1", []any{}
	// status may list several ("new,investigating"); "open" stands for both of those, "all" for every status
	stF, okS := rsMulti(w, r, "status", "status", func(s string) (any, bool) {
		if st := abuseStatus(s); rsHas([]any{"all", "open", "new", "investigating", "actioned", "not_ours", "closed"}, st) {
			return st, true
		}
		return "Use one or more of: open, new, investigating, actioned, not_ours, closed.", false
	})
	catF, okC := rsMulti(w, r, "category", "category", rsEnum("robocall", "spam", "fraud", "spoofing", "harassment", "other"))
	if !okS || !okC {
		return
	}
	if len(stF) > 0 && !rsHas(stF, "all") {
		var sts []any
		for _, v := range stF {
			if v == "open" {
				sts = append(sts, "new", "investigating")
			} else {
				sts = append(sts, v)
			}
		}
		where, args = where+" AND "+rsIn("ar.status", sts), append(args, sts...)
	}
	if len(catF) > 0 {
		where, args = where+" AND "+rsIn("ar.category", catF), append(args, catF...)
	}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		ref := strings.TrimPrefix(strings.ToUpper(q), "AR-")
		where += " AND (ar.number LIKE ? OR ar.details LIKE ? OR ar.email LIKE ? OR cu.name LIKE ? OR ar.reported_account LIKE ? OR ar.id=?)"
		l := "%" + q + "%"
		args = append(args, l, l, l, l, l, digitsOnly(ref))
	}
	limit := stirClamp(stirAtoiQ(r, "limit", 50), 1, 500)
	offset := stirClamp(stirAtoiQ(r, "offset", 0), 0, 1<<30)
	var total int
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM abuse_reports ar LEFT JOIN customers cu ON cu.id=ar.customer_id `+where, args...).Scan(&total)
	rows, err := a.DB.QueryContext(r.Context(), `SELECT `+abuseCols+` FROM abuse_reports ar LEFT JOIN customers cu ON cu.id=ar.customer_id `+where+
		` ORDER BY ar.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		if m, err := scanAbuse(rows); err == nil {
			out = append(out, m)
		}
	}
	counts := map[string]int{}
	cr, err := a.DB.QueryContext(r.Context(), `SELECT status, COUNT(*) FROM abuse_reports GROUP BY status`)
	if err == nil {
		for cr.Next() {
			var s string
			var n int
			cr.Scan(&s, &n)
			counts[s] = n
			counts["all"] += n
		}
		cr.Close()
	}
	counts["open"] = counts["new"] + counts["investigating"]
	var week int
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM abuse_reports WHERE created_at > NOW() - INTERVAL 7 DAY`).Scan(&week)
	counts["week"] = week
	ok(w, map[string]any{"rows": out, "total": total, "counts": counts})
}

func (a *API) abuseGet(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	m, err := scanAbuse(a.DB.QueryRowContext(r.Context(), `SELECT `+abuseCols+` FROM abuse_reports ar LEFT JOIN customers cu ON cu.id=ar.customer_id WHERE ar.id=?`, id))
	if err != nil {
		fail(w, http.StatusNotFound, "That report does not exist.")
		return
	}
	// other reports about the same number
	related := []map[string]any{}
	if d := digitsOnly(m["number"].(string)); len(d) >= 6 {
		rr, err := a.DB.QueryContext(r.Context(), `SELECT id, created_at, status, category FROM abuse_reports WHERE id<>? AND REPLACE(REPLACE(REPLACE(number,'+',''),' ',''),'-','')=? ORDER BY id DESC LIMIT 20`, id, d)
		if err == nil {
			for rr.Next() {
				var rid int64
				var at time.Time
				var st, cat string
				rr.Scan(&rid, &at, &st, &cat)
				related = append(related, map[string]any{"id": rid, "ref": fmt.Sprintf("AR-%d", rid), "created_at": at, "status": st, "category": cat})
			}
			rr.Close()
		}
	}
	m["related"] = related
	ok(w, m)
}

// abuseCalls finds calls on this switch that match the reported number, around the reported time.
func (a *API) abuseCalls(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var num, called string
	var at time.Time
	if err := a.DB.QueryRowContext(r.Context(), `SELECT number, called_number, created_at FROM abuse_reports WHERE id=?`, id).Scan(&num, &called, &at); err != nil {
		fail(w, http.StatusNotFound, "That report does not exist.")
		return
	}
	from, to := at.AddDate(0, 0, -7), at.Add(24*time.Hour)
	if t, err := time.ParseInLocation("2006-01-02", r.URL.Query().Get("from"), clock.Server()); err == nil {
		from = t
	}
	if t, err := time.ParseInLocation("2006-01-02", r.URL.Query().Get("to"), clock.Server()); err == nil {
		to = t.AddDate(0, 0, 1)
	}
	if to.Sub(from) > 92*24*time.Hour {
		fail(w, http.StatusBadRequest, "Search at most 92 days at a time.")
		return
	}
	d := digitsOnly(num)
	if len(d) < 6 {
		ok(w, map[string]any{"rows": []any{}, "from": from, "to": to})
		return
	}
	// the number a called party sees is the SIP account's caller ID when one is set, else the channel's
	q := `SELECT d.id, d.started_at, COALESCE(NULLIF(s.callerid,''), d.src), d.dst, d.disposition, d.billsec, ` + custNameSQL("cu", "d.customer_id") + `, cu.id IS NULL, d.customer_id, COALESCE(s.username,'')
		FROM cdrs d LEFT JOIN customers cu ON cu.id=d.customer_id LEFT JOIN sip_accounts s ON s.id=d.sip_account_id
		WHERE d.started_at BETWEEN ? AND ? AND (d.src LIKE ? OR d.dst LIKE ? OR s.callerid LIKE ?)`
	args := []any{from, to, "%" + d, "%" + d, "%" + d}
	if c := digitsOnly(called); len(c) >= 6 {
		q += " AND (d.dst LIKE ? OR d.src LIKE ?)"
		args = append(args, "%"+c, "%"+c)
	}
	rows, err := a.DB.QueryContext(r.Context(), q+` ORDER BY d.started_at DESC LIMIT 200`, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var cid int64
		var st time.Time
		var src, dst, disp, cname, acct string
		var bs int
		var cust sql.NullInt64
		var gone bool
		rows.Scan(&cid, &st, &src, &dst, &disp, &bs, &cname, &gone, &cust, &acct)
		out = append(out, map[string]any{"id": cid, "started_at": st, "src": src, "dst": dst, "disposition": disp, "billsec": bs,
			"customer": cname, "customer_deleted": gone, "customer_id": cust.Int64, "sip_account": acct})
	}
	ok(w, map[string]any{"rows": out, "from": from, "to": to})
}

// abuseEvidenceAdd attaches (or replaces) a file on a report from the staff side.
func (a *API) abuseEvidenceAdd(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	// staff writes are JSON only (the panel's cross-site guard), so the file comes base64-encoded
	var in struct {
		Name string `json:"name"`
		Data string `json:"data"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, abuseMaxFile*4/3+64<<10)
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, "Attachments can be at most 2 MB.")
		return
	}
	raw, err := base64.StdEncoding.DecodeString(in.Data)
	if err != nil {
		fail(w, http.StatusBadRequest, "The attachment could not be read.")
		return
	}
	f, msg := abuseCheckFile(in.Name, raw)
	if msg != "" {
		fail(w, http.StatusBadRequest, msg)
		return
	}
	if f == nil {
		fail(w, http.StatusBadRequest, "Choose a file to attach.")
		return
	}
	res, err := a.DB.ExecContext(r.Context(), `UPDATE abuse_reports SET evidence_name=?, evidence_type=?, evidence_size=?, evidence=? WHERE id=?`, f.Name, f.Type, len(f.Data), f.Data, id)
	if err != nil {
		serverError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, http.StatusNotFound, "That report does not exist.")
		return
	}
	a.audit(r, currentUser(r), "abuse_evidence", fmt.Sprintf("AR-%d", id), f.Name)
	ok(w, map[string]any{"id": id, "evidence": map[string]any{"name": f.Name, "type": f.Type, "size": len(f.Data)}})
}

// abuseEvidence downloads the attachment. Always as a download, never rendered inline.
func (a *API) abuseEvidence(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var name, typ string
	var data []byte
	if err := a.DB.QueryRowContext(r.Context(), `SELECT evidence_name, evidence_type, evidence FROM abuse_reports WHERE id=? AND evidence_size>0`, id).Scan(&name, &typ, &data); err != nil {
		fail(w, http.StatusNotFound, "This report has no attachment.")
		return
	}
	ext := abuseFileTypes[typ]
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="AR-%d-evidence%s"`, id, ext))
	w.Write(data)
}

func (a *API) abuseUpdate(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var in struct {
		Status     *string `json:"status"`
		Notes      *string `json:"notes"`
		CustomerID *int64  `json:"customer_id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	var cur string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT status FROM abuse_reports WHERE id=?`, id).Scan(&cur); err != nil {
		fail(w, http.StatusNotFound, "That report does not exist.")
		return
	}
	if in.Status != nil {
		st := abuseStatus(*in.Status)
		if !contains(abuseStatuses, st) {
			fail(w, http.StatusBadRequest, "Status must be new, investigating, actioned, not ours or closed.")
			return
		}
		in.Status = &st
		a.DB.ExecContext(r.Context(), `UPDATE abuse_reports SET status=?, handled_by=?, handled_at=NOW() WHERE id=?`, st, stirUser(r), id)
	}
	if in.Notes != nil {
		a.DB.ExecContext(r.Context(), `UPDATE abuse_reports SET notes=? WHERE id=?`, trimTo(*in.Notes, 8000), id)
	}
	if in.CustomerID != nil {
		var c any
		if *in.CustomerID != 0 {
			var x int
			if a.DB.QueryRowContext(r.Context(), `SELECT 1 FROM customers WHERE id=?`, *in.CustomerID).Scan(&x) != nil {
				fail(w, http.StatusBadRequest, "That customer does not exist.")
				return
			}
			c = *in.CustomerID
		}
		a.DB.ExecContext(r.Context(), `UPDATE abuse_reports SET customer_id=? WHERE id=?`, c, id)
	}
	a.audit(r, currentUser(r), "abuse_update", fmt.Sprintf("AR-%d", id), stirPick(in.Status != nil, derefS(in.Status), "notes"))
	ok(w, map[string]any{"id": id})
}

func derefS(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
