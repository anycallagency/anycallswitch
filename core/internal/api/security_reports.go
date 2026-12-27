package api

import (
	"database/sql"
	"encoding/csv"
	"fmt"
	"net/http"
	"strings"
	"time"

	"anycall-switch/internal/clock"
)

// Failed Calls and Blocked Calls: CDR views with their tiles computed over the whole filter, not the page.

// blockedBySQL names the rule that refused a BLOCKED call, read back from the reason the engine wrote.
const blockedBySQL = `CASE
	WHEN d.reason LIKE 'Signature check failed:%' THEN 'stir_verification'
	WHEN d.reason LIKE 'Caller ID % is not registered at attestation A or B%' THEN 'stir_attestation'
	WHEN d.reason LIKE '%Caller ID Blocklist%' THEN 'callerid_blocklist'
	WHEN d.reason LIKE '%Caller ID Allowlist%' THEN 'callerid_allowlist'
	WHEN d.reason LIKE '%Calling Number Blocklist%' THEN 'calling_number_blocklist'
	WHEN d.reason LIKE '%NPA-NXX Blocklist%' THEN 'npanxx_blocklist'
	WHEN d.reason LIKE '%NPA-NXX Allowlist%' THEN 'npanxx_allowlist'
	WHEN d.reason LIKE 'Caller ID pool %' THEN 'callerid_pool_empty'
	WHEN d.reason LIKE '%customer''s rule%' OR d.reason LIKE '%customer''s allowed list%' THEN 'customer_number_rule'
	WHEN d.reason LIKE 'Account expired%' THEN 'account_expired'
	WHEN d.reason LIKE 'Number is suspended%' THEN 'number_suspended'
	ELSE 'other' END`

type cdrView struct {
	where []string
	args  []any
}

// cdrFilter reads the shared report filters. customer_id and direction may list several values; ok=false means
// the 400 for a bad value has been written.
func cdrFilter(w http.ResponseWriter, r *http.Request) (cdrView, bool) {
	q := r.URL.Query()
	from, to := dateRange(q.Get("from"), q.Get("to"))
	v := cdrView{where: []string{"d.started_at >= ?", "d.started_at < ?"}, args: []any{from, to}}
	add := func(c string, a any) { v.where, v.args = append(v.where, c), append(v.args, a) }
	if s := strings.TrimPrefix(strings.TrimSpace(q.Get("q")), "+"); s != "" {
		// one search box: destination or source number (prefix), or the SIP user's name
		v.where = append(v.where, "(d.dst LIKE ? OR d.src LIKE ? OR d.sip_account_id IN (SELECT id FROM sip_accounts WHERE username LIKE ?))")
		v.args = append(v.args, s+"%", s+"%", "%"+s+"%")
	}
	if s := strings.TrimSpace(q.Get("sip_user")); s != "" {
		add("d.sip_account_id IN (SELECT id FROM sip_accounts WHERE username LIKE ?)", "%"+s+"%")
	}
	custF, okC := rsMulti(w, r, "customer_id", "customer", rsID)
	dirF, okD := rsMulti(w, r, "direction", "direction", rsEnum("in", "out"))
	if !okC || !okD {
		return v, false
	}
	if len(custF) > 0 {
		v.where, v.args = append(v.where, rsIn("d.customer_id", custF)), append(v.args, custF...)
	}
	if len(dirF) > 0 {
		v.where, v.args = append(v.where, rsIn("d.direction", dirF)), append(v.args, dirF...)
	}
	sw, sa := custScope(r, "d.customer_id")
	if sw != "" {
		v.where = append(v.where, strings.TrimPrefix(sw, " AND "))
		v.args = append(v.args, sa...)
	}
	return v, true
}

func (v cdrView) sql() string { return strings.Join(v.where, " AND ") }

var cdrViewSelect = `SELECT d.id, d.uniqueid, d.started_at, d.src, d.dst, d.direction, d.duration, d.billsec, d.disposition, d.sip_code,
	d.hangup_cause, d.reason, ` + custNameSQL("c", "d.customer_id") + `, COALESCE(s.username,''), COALESCE(k.name,''), COALESCE(p.name,''), d.attempts, ` + blockedBySQL + `,
	(SELECT MAX(sl.attest) FROM stir_sign_log sl WHERE sl.uniqueid=d.uniqueid AND sl.signed=1)
	FROM cdrs d LEFT JOIN customers c ON c.id=d.customer_id LEFT JOIN sip_accounts s ON s.id=d.sip_account_id
	LEFT JOIN carriers k ON k.id=d.carrier_id LEFT JOIN rate_plans p ON p.id=d.rate_plan_id WHERE `

func (a *API) cdrViewRows(w http.ResponseWriter, r *http.Request, where string, args []any, csvName string) ([]map[string]any, bool) {
	qv := r.URL.Query()
	limit := clampInt(qv.Get("limit"), 100, 1, 1000)
	offset := clampInt(qv.Get("offset"), 0, 0, 1<<30)
	if csvName != "" {
		limit, offset = 50000, 0
	}
	rows, err := a.DB.QueryContext(r.Context(), cdrViewSelect+where+` ORDER BY d.started_at DESC, d.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return nil, false
	}
	defer rows.Close()
	u := currentUser(r)
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var uid, src, dst, dir, disp, reason, cust, sip, carrier, plan, by string
		var started time.Time
		var dur, bill, attempts int
		var code, cause sql.NullInt64
		var attest sql.NullString
		if err := rows.Scan(&id, &uid, &started, &src, &dst, &dir, &dur, &bill, &disp, &code, &cause, &reason, &cust, &sip, &carrier, &plan, &attempts, &by, &attest); err != nil {
			serverError(w, err)
			return nil, false
		}
		row := map[string]any{"id": id, "uniqueid": uid, "started_at": started, "src": src, "clid": src, "dst": dst, "direction": dir,
			"duration": dur, "billsec": bill, "disposition": disp, "sip_code": nil, "hangup_cause": nil, "reason": reason,
			"customer": cust, "sip_account": sip, "sip_user": sip, "trunk": carrier, "carrier": carrier, "plan_name": plan, "attempts": attempts}
		if code.Valid {
			row["sip_code"] = code.Int64
		}
		if cause.Valid {
			row["hangup_cause"] = cause.Int64
		}
		if disp == "BLOCKED" {
			row["blocked_by"] = by
		}
		// STIR/SHAKEN: the attestation the switch signed this call with; nil = sent unsigned
		row["stir_attest"] = nil
		if attest.Valid && attest.String != "" {
			row["stir_attest"] = attest.String
		}
		if u != nil && u.HidePrices {
			delete(row, "trunk")
			delete(row, "carrier")
		}
		out = append(out, row)
	}
	if csvName != "" {
		cols := []string{"started_at", "sip_user", "clid", "dst", "direction", "duration", "plan_name", "disposition", "sip_code", "hangup_cause", "stir_attest", "reason"}
		if csvName == "blocked-calls" {
			cols = []string{"started_at", "sip_user", "clid", "dst", "direction", "plan_name", "blocked_by", "hangup_cause", "reason"}
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+csvName+`.csv"`)
		cw := csv.NewWriter(w)
		cw.Write(cols)
		for _, row := range out {
			rec := make([]string, len(cols))
			for i, c := range cols {
				switch t := row[c].(type) {
				case nil:
				case time.Time:
					rec[i] = t.In(clock.Loc()).Format("2006-01-02 15:04:05")
				default:
					rec[i] = csvSafe(fmt.Sprint(t))
				}
			}
			cw.Write(rec)
		}
		cw.Flush()
		return nil, false
	}
	return out, true
}

// cdrSignedSQL: the switch signed this call (STIR/SHAKEN Identity header sent).
const cdrSignedSQL = "EXISTS (SELECT 1 FROM stir_sign_log sl WHERE sl.uniqueid=d.uniqueid AND sl.signed=1)"

// cdrFailed is the Failed Calls report: every call in the filter, with the hangup cause; the chips narrow it
// to answered / not answered / signed / unsigned, and disposition= to one outcome. Tiles cover the whole filter.
func (a *API) cdrFailed(w http.ResponseWriter, r *http.Request) {
	v, okF := cdrFilter(w, r)
	if !okF {
		return
	}
	qv := r.URL.Query()
	var calls, answered, signed sql.NullInt64
	if err := a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*), SUM(d.disposition IN ('ANSWERED','ON-NET')), SUM(`+cdrSignedSQL+`) FROM cdrs d WHERE `+v.sql(), v.args...).Scan(&calls, &answered, &signed); err != nil {
		serverError(w, err)
		return
	}
	notAnswered := append([]string{}, v.where...)
	notAnswered = append(notAnswered, "d.disposition NOT IN ('ANSWERED','ON-NET')")
	var topCause string
	var topHits int64
	a.DB.QueryRowContext(r.Context(), `SELECT d.disposition, COUNT(*) n FROM cdrs d WHERE `+strings.Join(notAnswered, " AND ")+` GROUP BY d.disposition ORDER BY n DESC LIMIT 1`, v.args...).Scan(&topCause, &topHits)
	list := v
	list.where = append([]string{}, v.where...)
	notAns := "d.disposition NOT IN ('ANSWERED','ON-NET')"
	resSQL, okR := rsChips(w, r, "result", "result", map[string]string{"answered": "d.disposition IN ('ANSWERED','ON-NET')",
		"failed": notAns, "not_answered": notAns}, map[string]string{"signed": cdrSignedSQL, "unsigned": "NOT " + cdrSignedSQL})
	dispF, okD := rsMulti(w, r, "disposition", "outcome", func(s string) (any, bool) {
		d := strings.ToUpper(strings.ReplaceAll(s, "_", " "))
		switch d {
		case "ANSWERED", "NO ANSWER", "BUSY", "FAILED", "CONGESTION", "CANCEL", "NO CREDIT", "NO ROUTE", "BLOCKED", "ON-NET":
			return d, true
		}
		return "Use one or more of: answered, no_answer, busy, failed, congestion, cancel, no_credit, no_route, blocked, on-net.", false
	})
	if !okR || !okD {
		return
	}
	if resSQL != "" {
		list.where = append(list.where, resSQL)
	}
	if len(dispF) > 0 {
		list.where, list.args = append(list.where, rsIn("d.disposition", dispF)), append(list.args, dispF...)
	}
	var total int64
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM cdrs d WHERE `+list.sql(), list.args...).Scan(&total)
	csvName := ""
	if qv.Get("format") == "csv" {
		csvName = "failed-calls"
	}
	rows, okk := a.cdrViewRows(w, r, list.sql(), list.args, csvName)
	if !okk {
		return
	}
	ok(w, map[string]any{"rows": rows, "total": total, "summary": map[string]any{"calls": calls.Int64, "answered": answered.Int64,
		"not_answered": calls.Int64 - answered.Int64, "signed": signed.Int64, "unsigned": calls.Int64 - signed.Int64, "top_cause": topCause, "top_hits": topHits}})
}

func (a *API) cdrBlocked(w http.ResponseWriter, r *http.Request) {
	v, okF := cdrFilter(w, r)
	if !okF {
		return
	}
	v.where = append(v.where, "d.disposition='BLOCKED'")
	var blocked, rules sql.NullInt64
	if err := a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*), COUNT(DISTINCT `+blockedBySQL+`) FROM cdrs d WHERE `+v.sql(), v.args...).Scan(&blocked, &rules); err != nil {
		serverError(w, err)
		return
	}
	var topRule sql.NullString
	var topHits int64
	a.DB.QueryRowContext(r.Context(), `SELECT `+blockedBySQL+` b, COUNT(*) n FROM cdrs d WHERE `+v.sql()+` GROUP BY b ORDER BY n DESC LIMIT 1`, v.args...).Scan(&topRule, &topHits)
	byF, okB := rsMulti(w, r, "blocked_by", "rule", rsEnum("callerid_blocklist", "callerid_allowlist", "calling_number_blocklist",
		"npanxx_blocklist", "npanxx_allowlist", "callerid_pool_empty", "customer_number_rule", "account_expired", "number_suspended", "stir_attestation", "stir_verification", "other"))
	if !okB {
		return
	}
	if len(byF) > 0 {
		v.where, v.args = append(v.where, rsIn(blockedBySQL, byF)), append(v.args, byF...)
	}
	var total int64
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM cdrs d WHERE `+v.sql(), v.args...).Scan(&total)
	csvName := ""
	if r.URL.Query().Get("format") == "csv" {
		csvName = "blocked-calls"
	}
	rows, okk := a.cdrViewRows(w, r, v.sql(), v.args, csvName)
	if !okk {
		return
	}
	var top any
	if topRule.Valid {
		top = topRule.String
	}
	ok(w, map[string]any{"rows": rows, "total": total, "summary": map[string]any{"blocked": blocked.Int64, "rules": rules.Int64,
		"top_rule": top, "top_hits": topHits}})
}
