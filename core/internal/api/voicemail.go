package api

// Voicemail messages callers left in an IVR: list, listen, mark heard, delete. The call engine stores them;
// jobs/voicemail.go mails them and clears old ones.

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// mayHear says who may listen to messages: the customer, and staff with the right to change numbers, also
// when they opened the customer's portal.
func (a *API) mayHear(s dscope) bool {
	u := currentUser(s.r)
	if s.cust > 0 {
		name := portalStaff(s.r)
		if name == "" {
			return true
		}
		var status string
		if u, status = a.loadStaff(s.r.Context(), "a.username=?", name); status != "active" {
			return false
		}
	}
	return u != nil && u.can("numbers", "edit")
}

func (a *API) vmList(w http.ResponseWriter, r *http.Request, s dscope) {
	ctx, qv := r.Context(), r.URL.Query()
	own, ownArgs := s.filter("v.customer_id")
	mf := newMF(qv).oneOf("heard", map[string]string{"0": "v.heard_at IS NULL", "1": "v.heard_at IS NOT NULL"}, false).in("ivr_id", "v.ivr_id", mfID)
	if s.cust == 0 {
		mf.in("customer_id", "v.customer_id", mfID)
	}
	if mf.refuse(w) {
		return
	}
	where, args := own+mf.sql, append(append([]any{}, ownArgs...), mf.args...)
	if q := strings.TrimSpace(qv.Get("q")); q != "" {
		like := "%" + strings.TrimPrefix(q, "+") + "%"
		or := "v.number LIKE ? OR v.caller LIKE ? OR i.name LIKE ?"
		args = append(args, like, like, like)
		if s.cust == 0 {
			or, args = or+" OR c.name LIKE ?", append(args, like)
		}
		where += " AND (" + or + ")"
	}
	from := ` FROM voicemails v LEFT JOIN ivrs i ON i.id=v.ivr_id AND i.customer_id=v.customer_id LEFT JOIN customers c ON c.id=v.customer_id WHERE 1=1`
	var total, unheard int64
	if err := a.DB.QueryRowContext(ctx, `SELECT COUNT(*)`+from+where, args...).Scan(&total); err != nil {
		serverError(w, err)
		return
	}
	// what waits altogether, whatever the list is filtered by
	if err := a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM voicemails v WHERE v.heard_at IS NULL`+own, ownArgs...).Scan(&unheard); err != nil {
		serverError(w, err)
		return
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT v.id, v.customer_id, COALESCE(c.name,''), v.number, v.caller, v.ivr_id, COALESCE(i.name,''), v.seconds, v.heard_at, v.created_at`+
		from+where+` ORDER BY v.created_at DESC, v.id DESC LIMIT ? OFFSET ?`,
		append(args, clampInt(qv.Get("limit"), 50, 1, 500), clampInt(qv.Get("offset"), 0, 0, 1<<30))...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out, hear := []map[string]any{}, a.mayHear(s)
	for rows.Next() {
		var id, cust int64
		var customer, number, caller, name string
		var ivrID sql.NullInt64
		var secs int
		var heard sql.NullTime
		var at time.Time
		if err := rows.Scan(&id, &cust, &customer, &number, &caller, &ivrID, &name, &secs, &heard, &at); err != nil {
			serverError(w, err)
			return
		}
		row := map[string]any{"id": id, "customer_id": cust, "customer": customer, "number": number, "caller": strings.TrimPrefix(caller, "+"), "ivr_id": nil, "ivr": name,
			"seconds": secs, "heard_at": nil, "created_at": at, "url": nil}
		if hear {
			row["url"] = fmt.Sprintf("%svoicemails/%d/audio", s.base(), id)
		}
		if ivrID.Valid {
			row["ivr_id"] = ivrID.Int64
		}
		if heard.Valid {
			row["heard_at"] = heard.Time
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	// staff: listening leaves a message new
	ok(w, map[string]any{"rows": out, "total": total, "unheard": unheard, "staff": s.cust == 0 || portalStaff(r) != ""})
}

func (a *API) vmAudio(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	if !a.mayHear(s) {
		fail(w, http.StatusForbidden, "Your role can see the messages but not listen to them.")
		return
	}
	ctx := r.Context()
	where, args := s.filter("customer_id")
	var audio []byte
	if err := a.DB.QueryRowContext(ctx, `SELECT audio FROM voicemails WHERE id=?`+where, append([]any{id}, args...)...).Scan(&audio); err != nil {
		a.ivrError(w, err)
		return
	}
	if s.cust > 0 && portalStaff(r) == "" { // staff who listen leave the message new for the customer
		a.DB.ExecContext(ctx, `UPDATE voicemails SET heard_at=UTC_TIMESTAMP() WHERE id=? AND heard_at IS NULL`, id)
	} else if r.URL.Query().Get("download") == "1" {
		a.dlAudit(s, "voicemail_download", fmt.Sprintf("voicemail:%d", id), "")
	}
	serveWAV(w, r, fmt.Sprintf("voicemail-%d", id), audio)
}

func (a *API) vmHeard(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	var in struct {
		Heard *bool `json:"heard"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Heard == nil {
		fail(w, http.StatusBadRequest, "Say heard: true or false.")
		return
	}
	ctx := r.Context()
	where, args := s.filter("customer_id")
	if dlCount(ctx, a.DB, `SELECT COUNT(*) FROM voicemails WHERE id=?`+where, append([]any{id}, args...)...) == 0 {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	if _, err := a.DB.ExecContext(ctx, `UPDATE voicemails SET heard_at=IF(?, COALESCE(heard_at, UTC_TIMESTAMP()), NULL) WHERE id=?`, *in.Heard, id); err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"id": id, "heard": *in.Heard})
}

func (a *API) vmDelete(w http.ResponseWriter, r *http.Request, s dscope) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	n, err := a.vmRemove(r, s, []int64{id})
	if err != nil {
		serverError(w, err)
		return
	}
	if n == 0 {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	ok(w, map[string]bool{"ok": true})
}

func (a *API) vmDeleteMany(w http.ResponseWriter, r *http.Request, s dscope) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.IDs) == 0 || len(in.IDs) > 1200 {
		fail(w, http.StatusBadRequest, "Choose between 1 and 1200 messages.")
		return
	}
	n, err := a.vmRemove(r, s, in.IDs)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"ok": true, "deleted": n})
}

// vmRemove deletes those of the messages the person may delete and says how many that were.
func (a *API) vmRemove(r *http.Request, s dscope, ids []int64) (int64, error) {
	in, args := sysIn("id", ids)
	where, sa := s.filter("customer_id")
	res, err := a.DB.ExecContext(r.Context(), `DELETE FROM voicemails WHERE `+in+where, append(args, sa...)...)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		a.dlAudit(s, "voicemail_delete", trimTo(fmt.Sprintf("voicemail:%d", ids[0]), 128), fmt.Sprintf("%d messages", n))
	}
	return n, nil
}
