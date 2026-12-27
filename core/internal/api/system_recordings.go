package api

// Call recordings: list, play, download, delete, per-customer switch, retention and purge.

import (
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"anycall-switch/internal/jobs"
	"anycall-switch/internal/store"
)

func (a *API) recordingRoutes(mux *http.ServeMux) {
	g := a.guard
	mux.HandleFunc("GET /api/recordings", g("system", a.recList))
	mux.HandleFunc("GET /api/recordings/info", g("system", a.recInfo))
	mux.HandleFunc("GET /api/recordings/{id}/audio", g("system", a.recAudio))
	mux.HandleFunc("DELETE /api/recordings/{id}", g("system", a.recDelete))
	mux.HandleFunc("POST /api/recordings/purge", g("system", a.recPurge))
	mux.HandleFunc("GET /api/recording-overrides", g("system", a.recOverrides))
	mux.HandleFunc("PUT /api/recording-overrides/{id}", g("system", a.recOverrideSet))
}

func (a *API) recDir(r *http.Request) string {
	set, _ := store.Settings(r.Context(), a.DB)
	return jobs.RecordingDir(set)
}

func (a *API) recList(w http.ResponseWriter, r *http.Request) {
	qv := r.URL.Query()
	where, args := []string{"1=1"}, []any{}
	cids, okk := sysMultiIDs(w, qv, "customer_id", "Customer")
	if !okk {
		return
	}
	if len(cids) > 0 {
		cl, ca := sysIn("rc.customer_id", cids)
		where, args = append(where, cl), append(args, ca...)
	}
	if q := strings.TrimSpace(qv.Get("q")); q != "" {
		where = append(where, "(rc.src LIKE ? OR rc.dst LIKE ? OR rc.uniqueid=? OR "+custNameSQL("c", "rc.customer_id")+" LIKE ?)")
		args = append(args, "%"+q+"%", "%"+q+"%", q, "%"+q+"%")
	}
	if d := qv.Get("from"); d != "" {
		if t, err := time.Parse("2006-01-02", d); err == nil {
			where = append(where, "rc.created_at >= ?")
			args = append(args, t)
		}
	}
	if d := qv.Get("to"); d != "" {
		if t, err := time.Parse("2006-01-02", d); err == nil {
			where = append(where, "rc.created_at < ?")
			args = append(args, t.Add(24*time.Hour))
		}
	}
	sw, sa := custScope(r, "rc.customer_id")
	args = append(args, sa...)
	wsql := " WHERE " + strings.Join(where, " AND ") + sw
	ctx := r.Context()
	var total int64
	if err := a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM recordings rc LEFT JOIN customers c ON c.id=rc.customer_id`+wsql, args...).Scan(&total); err != nil {
		serverError(w, err)
		return
	}
	limit := clampInt(qv.Get("limit"), 50, 1, 500)
	offset := clampInt(qv.Get("offset"), 0, 0, 1<<30)
	rows, err := a.DB.QueryContext(ctx, `SELECT rc.id, rc.uniqueid, rc.customer_id, `+custNameSQL("c", "rc.customer_id")+`, COALESCE(s.username,''), rc.src, rc.dst,
			rc.bytes, rc.billsec, rc.disposition, rc.checked, rc.created_at
		FROM recordings rc LEFT JOIN customers c ON c.id=rc.customer_id LEFT JOIN sip_accounts s ON s.id=rc.sip_account_id`+wsql+
		` ORDER BY rc.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id, bytes int64
		var cid sql.NullInt64
		var uid, cname, sip, src, dst, disp string
		var billsec int
		var checked bool
		var at time.Time
		if err := rows.Scan(&id, &uid, &cid, &cname, &sip, &src, &dst, &bytes, &billsec, &disp, &checked, &at); err != nil {
			serverError(w, err)
			return
		}
		list = append(list, map[string]any{"id": id, "uniqueid": uid, "customer_id": cid.Int64, "customer": cname, "sip": sip, "src": src, "dst": dst,
			"bytes": bytes, "billsec": billsec, "disposition": disp, "checked": checked, "created_at": at.Format(time.RFC3339)})
	}
	ok(w, map[string]any{"rows": list, "total": total})
}

func (a *API) recInfo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	set, _ := store.Settings(ctx, a.DB)
	var n, bytes int64
	var oldest, newest sql.NullTime
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(bytes),0), MIN(created_at), MAX(created_at) FROM recordings`).Scan(&n, &bytes, &oldest, &newest)
	out := map[string]any{"count": n, "total_bytes": bytes, "oldest": nil, "newest": nil,
		"enabled": set["recording_enabled"] == "1", "keep_days": set["recording_keep_days"], "voicemail_keep_days": set["voicemail_keep_days"], "warn_pct": set["recording_disk_warn_pct"], "dir": jobs.RecordingDir(set)}
	if oldest.Valid {
		out["oldest"], out["newest"] = oldest.Time.Format(time.RFC3339), newest.Time.Format(time.RFC3339)
	}
	warn, crit := jobs.DiskThresholds(set)
	out["warn_pct"], out["crit_pct"] = warn, crit
	disk := map[string]any{"total_bytes": 0, "free_bytes": 0, "used_bytes": 0, "used_pct": 0, "free_pct": 0, "status": "unknown"}
	var total, free uint64
	var derr error
	if total, free, derr = jobs.DiskUsage(jobs.RecordingDir(set)); derr == nil && total > 0 {
		used := total - free
		pct := int(used * 100 / total)
		status := "ok"
		if pct >= crit {
			status = "critical"
		} else if pct >= warn {
			status = "warning"
		}
		disk = map[string]any{"total_bytes": total, "free_bytes": free, "used_bytes": used, "used_pct": pct, "free_pct": 100 - pct, "status": status}
	}
	out["disk"] = disk
	// growth: recordings made in the last 7 days (or since the first one, when that is sooner)
	var week int64
	var first sql.NullTime
	a.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(bytes),0), MIN(created_at) FROM recordings WHERE created_at >= UTC_TIMESTAMP() - INTERVAL 7 DAY`).Scan(&week, &first)
	days, basis := 7.0, "last 7 days"
	if first.Valid {
		if d := time.Since(first.Time).Hours() / 24; d < 7 {
			days, basis = max(d, 1), "since the first recording this week"
		}
	}
	perDay := float64(week) / days
	growth := map[string]any{"per_day_bytes": int64(perDay), "month_bytes": int64(perDay * 30), "basis": basis, "runway_days": nil}
	if derr == nil && total > 0 && perDay > 0 {
		limit := float64(total) * float64(crit) / 100
		if left := limit - float64(total-free); left > 0 {
			growth["runway_days"] = int64(left / perDay)
		} else {
			growth["runway_days"] = 0
		}
	}
	out["growth"] = growth
	var overrides int64
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM recording_overrides`).Scan(&overrides)
	out["overrides"] = overrides
	ok(w, out)
}

// recFile finds a recording's file; ok=false has answered.
func (a *API) recFile(w http.ResponseWriter, r *http.Request) (int64, string, string, bool) {
	id, okid := pathID(w, r)
	if !okid {
		return 0, "", "", false
	}
	var file, uid string
	var cid sql.NullInt64
	err := a.DB.QueryRowContext(r.Context(), `SELECT file, uniqueid, customer_id FROM recordings WHERE id=?`, id).Scan(&file, &uid, &cid)
	if err == sql.ErrNoRows || (err == nil && cid.Valid && !a.ownsCustomer(r, cid.Int64)) {
		fail(w, http.StatusNotFound, "No such recording.")
		return 0, "", "", false
	}
	if err != nil {
		serverError(w, err)
		return 0, "", "", false
	}
	full, okp := jobs.RecordingPath(a.recDir(r), file)
	if !okp {
		fail(w, http.StatusNotFound, "No such recording.")
		return 0, "", "", false
	}
	return id, full, uid, true
}

func (a *API) recAudio(w http.ResponseWriter, r *http.Request) {
	id, full, uid, found := a.recFile(w, r)
	if !found {
		return
	}
	f, err := os.Open(full)
	if err != nil {
		fail(w, http.StatusNotFound, "The sound file is not on this server (it may have been removed).")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		fail(w, http.StatusNotFound, "The sound file is not on this server.")
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	name := "recording-" + strings.Map(func(c rune) rune {
		if c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '.' || c == '-' {
			return c
		}
		return '_'
	}, uid) + ".wav"
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
		a.audit(r, currentUser(r), "recording_download", fmt.Sprint(id), uid)
	} else {
		w.Header().Set("Content-Disposition", `inline; filename="`+name+`"`)
	}
	http.ServeContent(w, r, name, st.ModTime(), f)
}

func (a *API) recDelete(w http.ResponseWriter, r *http.Request) {
	id, full, uid, found := a.recFile(w, r)
	if !found {
		return
	}
	os.Remove(full)
	a.DB.ExecContext(r.Context(), `DELETE FROM recordings WHERE id=?`, id)
	a.audit(r, currentUser(r), "recording_delete", fmt.Sprint(id), uid)
	ok(w, map[string]bool{"ok": true})
}

// recPurge previews or deletes recordings before a date, or all of them.
// recPurge previews (apply=false) or deletes recordings made in a time range (from, to: RFC 3339 or
// 2027-01-31T14:05 in UTC), before a day (before: 2027-01-31) or all of them. Deleting all needs confirm "DELETE ALL".
func (a *API) recPurge(w http.ResponseWriter, r *http.Request) {
	var in struct {
		From    string `json:"from"`
		To      string `json:"to"`
		Before  string `json:"before"`
		All     bool   `json:"all"`
		Apply   bool   `json:"apply"`
		Confirm string `json:"confirm"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	parse := func(v string) (time.Time, bool) {
		for _, f := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02"} {
			if t, err := time.Parse(f, strings.TrimSpace(v)); err == nil {
				return t.UTC(), true
			}
		}
		return time.Time{}, false
	}
	var from, to time.Time
	what := ""
	switch {
	case in.All:
		to = time.Now().UTC().Add(time.Second)
		what = "every recording"
		if in.Apply && in.Confirm != "DELETE ALL" {
			fail(w, http.StatusBadRequest, "Type DELETE ALL to confirm.")
			return
		}
	case in.To != "":
		t, okt := parse(in.To)
		if !okt {
			fail(w, http.StatusBadRequest, "Pick the end time: recordings made before it are deleted.")
			return
		}
		to = t
		what = "made before " + to.Format("2006-01-02 15:04")
		if in.From != "" {
			f, okf := parse(in.From)
			if !okf {
				fail(w, http.StatusBadRequest, "The start time must look like 2027-01-31 14:05.")
				return
			}
			if !f.Before(to) {
				fail(w, http.StatusBadRequest, "The start time must be before the end time.")
				return
			}
			from = f
			what = "made from " + from.Format("2006-01-02 15:04") + " to " + to.Format("2006-01-02 15:04")
		}
	default:
		t, err := time.Parse("2006-01-02", in.Before)
		if err != nil {
			fail(w, http.StatusBadRequest, "Pick the date: recordings made before it are deleted.")
			return
		}
		to = t
		what = "made before " + to.Format("2006-01-02")
	}
	ctx := r.Context()
	var scanned int64
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM recordings`).Scan(&scanned)
	n, bytes, err := jobs.PurgeRecordingsRange(ctx, a.DB, a.recDir(r), from, to, in.Apply)
	if err != nil {
		serverError(w, err)
		return
	}
	plural := map[bool]string{true: "recording", false: "recordings"}[n == 1]
	msg := fmt.Sprintf("%d %s matching %s, freeing %s. Scanned %d files.", n, plural, what, sysHumanBytes(bytes), scanned)
	if in.Apply {
		msg = fmt.Sprintf("%d %s deleted (%s freed).", n, plural, sysHumanBytes(bytes))
		u := currentUser(r)
		a.audit(r, u, "recordings_purge", what, fmt.Sprint(n))
		a.sysEvent(ctx, "warning", "recordings", fmt.Sprintf("%s deleted %d recordings %s", u.Username, n, what))
	}
	ok(w, map[string]any{"count": n, "bytes": bytes, "scanned": scanned, "applied": in.Apply, "message": msg})
}

func sysHumanBytes(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(b)/(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(b)/(1<<10))
	}
	return fmt.Sprintf("%d bytes", b)
}

func (a *API) recOverrides(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT o.customer_id, c.name, o.mode FROM recording_overrides o JOIN customers c ON c.id=o.customer_id ORDER BY c.name`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id int64
		var name, mode string
		rows.Scan(&id, &name, &mode)
		list = append(list, map[string]any{"customer_id": id, "customer": name, "mode": mode})
	}
	ok(w, list)
}

func (a *API) recOverrideSet(w http.ResponseWriter, r *http.Request) {
	id, okid := pathID(w, r)
	if !okid {
		return
	}
	var in struct{ Mode string }
	if !readJSON(w, r, &in) {
		return
	}
	var name string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT name FROM customers WHERE id=?`, id).Scan(&name); err != nil || !a.ownsCustomer(r, id) {
		fail(w, http.StatusNotFound, "No such customer.")
		return
	}
	switch in.Mode {
	case "on", "off":
		_, err := a.DB.ExecContext(r.Context(), `INSERT INTO recording_overrides (customer_id, mode) VALUES (?,?) ON DUPLICATE KEY UPDATE mode=VALUES(mode)`, id, in.Mode)
		if err != nil {
			serverError(w, err)
			return
		}
	case "default", "":
		a.DB.ExecContext(r.Context(), `DELETE FROM recording_overrides WHERE customer_id=?`, id)
	default:
		fail(w, http.StatusBadRequest, "Recording for a customer is on, off or default.")
		return
	}
	a.audit(r, currentUser(r), "recording_override", fmt.Sprint(id), sysOrDefault(in.Mode, "default"))
	ok(w, map[string]any{"customer_id": id, "customer": name, "mode": sysOrDefault(in.Mode, "default")})
}
