package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/lerg"
	"anycall-switch/internal/money"
)

const rtMaxUpload = 40 << 20

var rtKindLabel = map[string]string{
	lerg.KindRates:         "Prefix rates",
	lerg.KindNPANXX:        "NPA-NXX + jurisdiction",
	lerg.KindProviderRates: "Provider rates",
	lerg.KindSurcharges:    "Surcharges",
	lerg.KindLERG:          "Jurisdiction (LERG)",
}

// rtImportInput reads the CSV body and the screen's choices from the query string.
func rtImportInput(w http.ResponseWriter, r *http.Request) (string, []byte, lerg.Options, bool) {
	q := r.URL.Query()
	kind := q.Get("kind")
	if _, known := lerg.Columns[kind]; !known {
		fail(w, http.StatusBadRequest, "Choose what the file holds: rates, npanxx, provider_rates, surcharges or lerg.")
		return "", nil, lerg.Options{}, false
	}
	if kind == lerg.KindProviderRates && (!currentUser(r).can("carriers", "edit") || currentUser(r).HidePrices) {
		fail(w, http.StatusForbidden, "Importing provider rates needs edit access to carriers.")
		return "", nil, lerg.Options{}, false
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, rtMaxUpload+1))
	if err != nil {
		fail(w, http.StatusBadRequest, "The file could not be read.")
		return "", nil, lerg.Options{}, false
	}
	if len(body) > rtMaxUpload {
		fail(w, http.StatusRequestEntityTooLarge, "The file is larger than 40 MB. Split it into parts.")
		return "", nil, lerg.Options{}, false
	}
	var o lerg.Options
	if m := q.Get("map"); m != "" {
		if err := json.Unmarshal([]byte(m), &o.Map); err != nil {
			fail(w, http.StatusBadRequest, "The column mapping is not valid.")
			return "", nil, lerg.Options{}, false
		}
		for k, v := range o.Map {
			if v < 0 {
				delete(o.Map, k)
			}
		}
	}
	o.StripCC = rtOnlyDigits(q.Get("strip_cc"))
	o.Increment = clampInt(q.Get("increment"), 60, 1, 3600)
	o.MinSeconds = clampInt(q.Get("min_seconds"), 0, 0, 3600)
	if f := strings.TrimSpace(q.Get("connect_fee")); f != "" {
		m, err := money.Parse(f)
		if err != nil || m < 0 {
			fail(w, http.StatusBadRequest, "Connection fee must be an amount like 0.01.")
			return "", nil, lerg.Options{}, false
		}
		o.ConnectFee = m.String()
	}
	o.Country = strings.ToUpper(strings.TrimSpace(q.Get("country")))
	o.Currency = strings.ToUpper(strings.TrimSpace(q.Get("currency")))
	if o.Currency != "" && o.Currency != rtCurrency && kind != lerg.KindLERG && kind != lerg.KindSurcharges {
		fail(w, http.StatusBadRequest, "This switch bills in "+rtCurrency+". Convert the file's prices to "+rtCurrency+" before importing it.")
		return "", nil, lerg.Options{}, false
	}
	switch q.Get("on_reject") {
	case "abort":
		o.OnReject = "abort"
	case "", "skip":
		o.OnReject = "skip"
	default:
		fail(w, http.StatusBadRequest, "If a row fails validation: choose abort or skip.")
		return "", nil, lerg.Options{}, false
	}
	for _, d := range []struct {
		name string
		dst  *string
	}{{"effective_from", &o.EffectiveFrom}, {"effective_to", &o.EffectiveTo}} {
		v := strings.TrimSpace(q.Get(d.name))
		if v == "" {
			continue
		}
		if _, err := time.Parse("2006-01-02", v); err != nil {
			fail(w, http.StatusBadRequest, label(d.name)+" must be a date like 2027-01-31.")
			return "", nil, lerg.Options{}, false
		}
		*d.dst = v
	}
	if o.EffectiveFrom != "" && o.EffectiveTo != "" && o.EffectiveTo <= o.EffectiveFrom {
		fail(w, http.StatusBadRequest, "Effective to must be after effective from.")
		return "", nil, lerg.Options{}, false
	}
	return kind, body, o, true
}

// rtCurrency is the currency the switch bills in. Prices are stored in it; nothing converts them.
const rtCurrency = "USD"

func (a *API) rtImportPreview(w http.ResponseWriter, r *http.Request) {
	kind, body, o, okIn := rtImportInput(w, r)
	if !okIn {
		return
	}
	// rejects=all reads every row (the "Download rejected rows" button before a commit)
	o.CheckAll = r.URL.Query().Get("rejects") == "all"
	p, o, err := lerg.MakePreview(kind, body, o)
	if err != nil {
		fail(w, http.StatusBadRequest, "The file was not read: "+err.Error()+".")
		return
	}
	if o.CheckAll {
		list := p.AllBad
		if list == nil {
			list = []lerg.PreviewBad{}
		}
		ok(w, map[string]any{"rejects": list, "rejected": p.Rejected, "rows": p.Rows})
		return
	}
	ok(w, map[string]any{"preview": p, "options": o, "checks": a.rtPreviewChecks(r.Context(), kind, r, p)})
}

// rtPreviewChecks compares the checked rows with what is stored: conflicts (a row that changes an existing price),
// new rows, and for NPA-NXX files how many exchanges the jurisdiction data knows.
func (a *API) rtPreviewChecks(ctx context.Context, kind string, r *http.Request, p lerg.Preview) map[string]any {
	q := r.URL.Query()
	out := map[string]any{"conflicts": nil, "new": nil, "known_exchanges": nil, "checked": len(p.Keys)}
	var table, target, keySQL, valSQL string
	var tid int64
	switch kind {
	case lerg.KindRates:
		table, target, keySQL, valSQL, tid = "rates", "plan_id", "prefix", "rate", rtID(q.Get("plan_id"))
	case lerg.KindNPANXX:
		table, target, keySQL, valSQL, tid = "npanxx_rates", "plan_id", "CONCAT(npa,nxx)", "rate_inter", rtID(q.Get("plan_id"))
	case lerg.KindProviderRates:
		table, target, keySQL, valSQL, tid = "carrier_rates", "carrier_id", "prefix", "rate", rtID(q.Get("carrier_id"))
	}
	if kind == lerg.KindNPANXX || kind == lerg.KindLERG {
		known := 0
		for i := 0; i < len(p.Keys); i += 500 {
			part := p.Keys[i:min(i+500, len(p.Keys))]
			ph := strings.TrimSuffix(strings.Repeat("(?,?),", len(part)), ",")
			args := make([]any, 0, 2*len(part))
			for _, k := range part {
				if len(k.Key) >= 6 {
					args = append(args, k.Key[:3], k.Key[3:6])
				} else {
					args = append(args, "", "")
				}
			}
			var n int
			a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM lerg WHERE (npa,nxx) IN (`+ph+`)`, args...).Scan(&n)
			known += n
		}
		out["known_exchanges"] = known
	}
	if table == "" || tid == 0 {
		return out
	}
	conflicts, existing := 0, 0
	for i := 0; i < len(p.Keys); i += 500 {
		part := p.Keys[i:min(i+500, len(p.Keys))]
		ph := strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")
		args := []any{tid}
		want := map[string]money.Micro{}
		for _, k := range part {
			args = append(args, k.Key)
			want[k.Key], _ = money.Parse(k.Value)
		}
		rows, err := a.DB.QueryContext(ctx, `SELECT `+keySQL+`, `+valSQL+` FROM `+table+` WHERE `+target+`=? AND `+keySQL+` IN (`+ph+`)`, args...)
		if err != nil {
			return out
		}
		for rows.Next() {
			var k, v string
			rows.Scan(&k, &v)
			existing++
			if m, _ := money.Parse(v); m != want[k] {
				conflicts++
			}
		}
		rows.Close()
	}
	out["conflicts"], out["new"], out["existing"] = conflicts, len(p.Keys)-existing, existing
	return out
}

// rtTarget checks the target a kind needs and returns it.
func (a *API) rtTarget(ctx context.Context, kind string, r *http.Request) (lerg.Target, error) {
	q := r.URL.Query()
	t := lerg.Target{PlanID: rtID(q.Get("plan_id")), CarrierID: rtID(q.Get("carrier_id")), AnnexID: rtID(q.Get("annex_id")), Dataset: strings.TrimSpace(q.Get("dataset"))}
	var x int
	switch kind {
	case lerg.KindRates, lerg.KindNPANXX:
		t.CarrierID, t.AnnexID = 0, 0
		if t.PlanID == 0 || a.DB.QueryRowContext(ctx, `SELECT 1 FROM rate_plans WHERE id=?`, t.PlanID).Scan(&x) != nil {
			return t, errors.New("Choose the plan this file prices.")
		}
	case lerg.KindProviderRates:
		t.PlanID, t.AnnexID = 0, 0
		if t.CarrierID == 0 || a.DB.QueryRowContext(ctx, `SELECT 1 FROM carriers WHERE id=?`, t.CarrierID).Scan(&x) != nil {
			return t, errors.New("Choose the trunk whose buy prices this file holds.")
		}
	case lerg.KindSurcharges:
		t.PlanID, t.CarrierID = 0, 0
		if t.AnnexID == 0 {
			name := strings.TrimSpace(q.Get("annex_name"))
			if name == "" {
				return t, errors.New("Choose an annexe or type a new annexe name.")
			}
			if len(name) > 80 {
				return t, errors.New("The annexe name is longer than 80 characters.")
			}
			var provider any
			if p := rtID(q.Get("provider_id")); p > 0 {
				provider = p
			}
			cur := strings.ToUpper(strings.TrimSpace(q.Get("currency")))
			if len(cur) != 3 {
				cur = "USD"
			}
			if err := a.DB.QueryRowContext(ctx, `SELECT id FROM surcharge_annexes WHERE name=?`, name).Scan(&t.AnnexID); err == sql.ErrNoRows {
				res, err := a.DB.ExecContext(ctx, `INSERT INTO surcharge_annexes (name, provider_id, currency) VALUES (?,?,?)`, name, provider, cur)
				if err != nil {
					return t, err
				}
				t.AnnexID, _ = res.LastInsertId()
			} else if err != nil {
				return t, err
			}
		} else if a.DB.QueryRowContext(ctx, `SELECT 1 FROM surcharge_annexes WHERE id=?`, t.AnnexID).Scan(&x) != nil {
			return t, errors.New("That annexe does not exist.")
		}
	case lerg.KindLERG:
		t.PlanID, t.CarrierID, t.AnnexID = 0, 0, 0
	}
	return t, nil
}

func (a *API) rtImportCreate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	kind, body, o, okIn := rtImportInput(w, r)
	if !okIn {
		return
	}
	p, o, err := lerg.MakePreview(kind, body, o)
	if err != nil {
		fail(w, http.StatusBadRequest, "The file was not read: "+err.Error()+".")
		return
	}
	if len(p.Missing) > 0 {
		fail(w, http.StatusBadRequest, "Map these columns first: "+strings.Join(p.Missing, ", ")+".")
		return
	}
	if o.OnReject == "abort" && p.Rows > p.Checked {
		// the abort policy reads every row before anything is staged
		all := o
		all.CheckAll = true
		if p, _, err = lerg.MakePreview(kind, body, all); err != nil {
			fail(w, http.StatusBadRequest, "The file was not read: "+err.Error()+".")
			return
		}
	}
	t, err := a.rtTarget(ctx, kind, r)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	q := r.URL.Query()
	mode := q.Get("mode")
	if mode == "replace" && kind == lerg.KindLERG {
		fail(w, http.StatusBadRequest, "Jurisdiction data loads add and update; remove an older load from Load history instead.")
		return
	}
	file := q.Get("file")
	if file == "" {
		file = kind + ".csv"
	}
	if o.OnReject == "abort" && p.Rejected > 0 {
		id, err := lerg.Refuse(ctx, a.DB, kind, file, mode, currentUser(r).Username, t, o, p)
		if err != nil {
			serverError(w, err)
			return
		}
		a.audit(r, currentUser(r), "import_refused", fmt.Sprintf("import_jobs #%d", id), fmt.Sprintf("%s · %s · %d rows rejected", rtKindLabel[kind], file, p.Rejected))
		a.rtJob(w, r, id)
		return
	}
	id, err := lerg.Stage(ctx, a.DB, kind, file, mode, currentUser(r).Username, t, o, body)
	if err != nil {
		fail(w, http.StatusBadRequest, "The import was not created: "+err.Error()+".")
		return
	}
	a.audit(r, currentUser(r), "import_start", fmt.Sprintf("import_jobs #%d", id), rtKindLabel[kind]+" · "+file)
	go lerg.Run(context.WithoutCancel(ctx), a.DB, id)
	a.rtJob(w, r, id)
}

func (a *API) rtJob(w http.ResponseWriter, r *http.Request, id int64) {
	rows, err := a.rtJobs(r.Context(), "j.id=?", []any{id}, 1, 0)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(rows) == 0 {
		fail(w, http.StatusNotFound, "Import not found.")
		return
	}
	ok(w, rows[0])
}

type rtJobRow struct {
	lerg.Job
	KindLabel  string   `json:"kind_label"`
	Target     string   `json:"target"`
	Percent    int      `json:"percent"`
	Seconds    *int64   `json:"seconds"`
	Reversible bool     `json:"reversible"`
	TopReasons []string `json:"top_reasons,omitempty"`
}

func (a *API) rtJobs(ctx context.Context, where string, args []any, limit, offset int) ([]rtJobRow, error) {
	cols := strings.ReplaceAll(lerg.JobCols, "\n", " ")
	var pre []string
	for _, c := range strings.Split(cols, ",") {
		pre = append(pre, "j."+strings.TrimSpace(c))
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT `+strings.Join(pre, ", ")+`,
		COALESCE(p.name, c.name, x.name, ''), TIMESTAMPDIFF(SECOND, j.started_at, COALESCE(j.finished_at, NOW()))
		FROM import_jobs j LEFT JOIN rate_plans p ON p.id=j.plan_id LEFT JOIN carriers c ON c.id=j.carrier_id
		LEFT JOIN surcharge_annexes x ON x.id=j.annex_id WHERE `+where+` ORDER BY j.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []rtJobRow
	for rows.Next() {
		var target string
		var secs sql.NullInt64
		job, err := lerg.ScanJob(rtExtra{rows, []any{&target, &secs}})
		if err != nil {
			return nil, err
		}
		jr := rtJobRow{Job: job, KindLabel: rtKindLabel[job.Kind], Target: target}
		if job.Kind == lerg.KindLERG {
			jr.Target = job.Dataset
		}
		if secs.Valid {
			s := secs.Int64
			jr.Seconds = &s
		}
		if job.Total > 0 {
			jr.Percent = job.Processed * 100 / job.Total
		}
		if job.Status == "done" {
			jr.Percent = 100
		}
		out = append(out, jr)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// only the newest import of a target can be reversed (an older one would undo newer data)
	for i := range out {
		j := out[i]
		if j.Status != "done" && j.Status != "failed" && j.Status != "cancelled" {
			continue
		}
		q := `SELECT COUNT(*) FROM import_jobs WHERE id>? AND kind=? AND status<>'reverted'`
		qa := []any{j.ID, j.Kind}
		switch {
		case j.PlanID != nil:
			q, qa = q+` AND plan_id=?`, append(qa, *j.PlanID)
		case j.CarrierID != nil:
			q, qa = q+` AND carrier_id=?`, append(qa, *j.CarrierID)
		case j.AnnexID != nil:
			q, qa = q+` AND annex_id=?`, append(qa, *j.AnnexID)
		}
		var n int
		if a.DB.QueryRowContext(ctx, q, qa...).Scan(&n) == nil && n == 0 {
			out[i].Reversible = true
		}
	}
	return out, nil
}

// rtExtra scans the job columns plus extra trailing columns in one Scan.
type rtExtra struct {
	rows  *sql.Rows
	extra []any
}

func (e rtExtra) Scan(dest ...any) error { return e.rows.Scan(append(dest, e.extra...)...) }

func (a *API) rtImportList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pg := rtPaging(r, 50)
	where := []string{"1=1"}
	var args []any
	kinds, okK := rsMulti(w, r, "kind", "import type", rtKindCheck)
	stats, okS := rsMulti(w, r, "status", "status", rsEnum("queued", "running", "done", "failed", "cancelled", "reverted"))
	if !okK || !okS {
		return
	}
	if len(kinds) > 0 {
		where, args = append(where, rsIn("j.kind", kinds)), append(args, kinds...)
	}
	if len(stats) > 0 {
		where, args = append(where, rsIn("j.status", stats)), append(args, stats...)
	}
	if currentUser(r).HidePrices {
		where = append(where, "j.kind<>'provider_rates'")
	}
	w2 := strings.Join(where, " AND ")
	var total, committed, written, rejected, running int
	if err := a.DB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(j.status='done'),0), COALESCE(SUM(CASE WHEN j.status='done' THEN j.written ELSE 0 END),0),
		COALESCE(SUM(j.rejected),0), COALESCE(SUM(j.status IN ('queued','running')),0) FROM import_jobs j WHERE `+w2, args...).
		Scan(&total, &committed, &written, &rejected, &running); err != nil {
		serverError(w, err)
		return
	}
	rows, err := a.rtJobs(ctx, w2, args, pg.limit, pg.offset)
	if err != nil {
		serverError(w, err)
		return
	}
	if rows == nil {
		rows = []rtJobRow{}
	}
	ok(w, map[string]any{"rows": rows, "total": total, "stats": map[string]int{"imports": total, "committed": committed, "written": written, "rejected": rejected, "running": running}})
}

func (a *API) rtImportGet(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	a.rtJob(w, r, id)
}

func (a *API) rtImportCancel(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	res, err := a.DB.ExecContext(r.Context(), `UPDATE import_jobs SET status='cancelled', finished_at=NOW(), lease_until=NULL WHERE id=? AND status IN ('queued','running')`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, http.StatusConflict, "Only a queued or running import can be cancelled.")
		return
	}
	a.DB.ExecContext(r.Context(), `DELETE FROM import_chunks WHERE job_id=?`, id)
	lerg.Invalidate()
	a.audit(r, currentUser(r), "import_cancel", fmt.Sprintf("import_jobs #%d", id), "")
	a.rtJob(w, r, id)
}

func (a *API) rtImportRevert(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var kind string
	if a.DB.QueryRowContext(r.Context(), `SELECT kind FROM import_jobs WHERE id=?`, id).Scan(&kind) != nil {
		fail(w, http.StatusNotFound, "Import not found.")
		return
	}
	if kind == lerg.KindProviderRates && (!currentUser(r).can("carriers", "edit") || currentUser(r).HidePrices) {
		fail(w, http.StatusForbidden, "Reversing provider rates needs edit access to carriers.")
		return
	}
	n, err := lerg.Revert(r.Context(), a.DB, id, currentUser(r).Username)
	if err != nil {
		if errors.Is(err, lerg.ErrNotLatest) || strings.Contains(err.Error(), "already") || strings.Contains(err.Error(), "running") {
			fail(w, http.StatusConflict, strings.ToUpper(err.Error()[:1])+err.Error()[1:]+".")
			return
		}
		serverError(w, err)
		return
	}
	a.audit(r, currentUser(r), "import_revert", fmt.Sprintf("import_jobs #%d", id), strconv.Itoa(n)+" changes undone")
	rows, err := a.rtJobs(r.Context(), "j.id=?", []any{id}, 1, 0)
	if err != nil || len(rows) == 0 {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"job": rows[0], "undone": n})
}

// rtKindCheck accepts an import type the importer knows; rtCodeCheck a reject code's shape (letters, digits, _).
func rtKindCheck(s string) (any, bool) {
	if _, known := lerg.Columns[s]; known {
		return s, true
	}
	return "Use one or more of: rates, npanxx, provider_rates, surcharges, lerg.", false
}
func rtCodeCheck(s string) (any, bool) {
	if len(s) > 40 {
		return "A code is at most 40 characters.", false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_') {
			return "A code has only letters, digits and _.", false
		}
	}
	return s, true
}

func (a *API) rtRejects(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	pg := rtPaging(r, 100)
	where := []string{"1=1"}
	var args []any
	jobF, okJ := rsMulti(w, r, "job_id", "import", rsID)
	kinds, okK := rsMulti(w, r, "kind", "import type", rtKindCheck)
	codeF, okC := rsMulti(w, r, "code", "reject code", rtCodeCheck)
	if !okJ || !okK || !okC {
		return
	}
	if len(jobF) > 0 {
		where, args = append(where, rsIn("e.job_id", jobF)), append(args, jobF...)
	}
	if len(kinds) > 0 {
		where, args = append(where, rsIn("j.kind", kinds)), append(args, kinds...)
	}
	if len(codeF) > 0 {
		where, args = append(where, rsIn("e.code", codeF)), append(args, codeF...)
	}
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		where, args = append(where, "(e.reason LIKE ? OR e.raw LIKE ?)"), append(args, "%"+s+"%", "%"+s+"%")
	}
	if currentUser(r).HidePrices {
		where = append(where, "j.kind<>'provider_rates'")
	}
	w2 := strings.Join(where, " AND ")
	var total, distinct, jobs int
	if err := a.DB.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(DISTINCT e.code), COUNT(DISTINCT e.job_id) FROM import_rejects e JOIN import_jobs j ON j.id=e.job_id WHERE `+w2, args...).
		Scan(&total, &distinct, &jobs); err != nil {
		serverError(w, err)
		return
	}
	var common string
	var commonN int
	a.DB.QueryRowContext(ctx, `SELECT e.code, COUNT(*) n FROM import_rejects e JOIN import_jobs j ON j.id=e.job_id WHERE `+w2+` GROUP BY e.code ORDER BY n DESC LIMIT 1`, args...).Scan(&common, &commonN)
	codes, err := rtRows(ctx, a.DB, map[string]bool{"n": true}, `SELECT e.code, COUNT(*) n FROM import_rejects e JOIN import_jobs j ON j.id=e.job_id WHERE `+w2+` GROUP BY e.code ORDER BY n DESC LIMIT 50`, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	rows, err := rtRows(ctx, a.DB, map[string]bool{"job_id": true, "line": true},
		`SELECT e.id, e.job_id, j.file_name, j.kind, j.status AS job_status, COALESCE(p.name, c.name, x.name, j.dataset) AS target,
		e.line, e.code, e.field, e.reason, e.raw
		FROM import_rejects e JOIN import_jobs j ON j.id=e.job_id LEFT JOIN rate_plans p ON p.id=j.plan_id LEFT JOIN carriers c ON c.id=j.carrier_id
		LEFT JOIN surcharge_annexes x ON x.id=j.annex_id
		WHERE `+w2+` ORDER BY e.job_id DESC, e.line LIMIT ? OFFSET ?`, append(args, pg.limit, pg.offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, row := range rows {
		row["kind_label"] = rtKindLabel[row["kind"].(string)]
	}
	ok(w, map[string]any{"rows": rows, "total": total, "codes": codes,
		"stats": map[string]any{"rejected": total, "distinct": distinct, "most_common": common, "most_common_n": commonN, "imports": jobs}})
}

// ---------------------------------------------------------------- jurisdiction data

func (a *API) rtLergView(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var exchanges, states, noCountry, rules, billable int
	if err := a.DB.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(DISTINCT state), COALESCE(SUM(country IS NULL),0) FROM lerg`).Scan(&exchanges, &states, &noCountry); err != nil {
		serverError(w, err)
		return
	}
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(l.npa IS NOT NULL),0) FROM npanxx_rates n LEFT JOIN lerg l ON l.npa=n.npa AND l.nxx=n.nxx WHERE n.status='active'`).
		Scan(&rules, &billable)
	coverage, err := rtRows(ctx, a.DB, map[string]bool{"exchanges": true, "npas": true},
		`SELECT state, COALESCE(country,'') AS country, COUNT(*) AS exchanges, COUNT(DISTINCT npa) AS npas FROM lerg GROUP BY state, country ORDER BY country, state LIMIT 300`)
	if err != nil {
		serverError(w, err)
		return
	}
	loads, err := a.rtJobs(ctx, "j.kind='lerg'", nil, 50, 0)
	if err != nil {
		serverError(w, err)
		return
	}
	if loads == nil {
		loads = []rtJobRow{}
	}
	ok(w, map[string]any{"stats": map[string]int{"exchanges": exchanges, "states": states, "no_country": noCountry, "rules": rules, "billable": billable, "unreachable": rules - billable},
		"coverage": coverage, "loads": loads})
}

func (a *API) rtLergList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	pg := rtPaging(r, 50)
	where := []string{"1=1"}
	var args []any
	s := strings.TrimSpace(q.Get("q"))
	if d := strings.TrimPrefix(rtOnlyDigits(s), "1"); len(d) >= 3 { // an NPA never starts with 1: a leading 1 is the country code
		where, args = append(where, "npa=?"), append(args, d[:3])
		if len(d) >= 6 {
			where, args = append(where, "nxx=?"), append(args, d[3:6])
		}
	} else if len(s) == 2 {
		where, args = append(where, "state=?"), append(args, strings.ToUpper(s))
	} else if s != "" {
		where, args = append(where, "(rate_center LIKE ? OR company LIKE ?)"), append(args, "%"+s+"%", "%"+s+"%")
	}
	w2 := strings.Join(where, " AND ")
	var total int
	if err := a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM lerg WHERE `+w2, args...).Scan(&total); err != nil {
		serverError(w, err)
		return
	}
	rows, err := rtRows(ctx, a.DB, map[string]bool{"job_id": true},
		`SELECT npa, nxx, state, country, ocn, company, rate_center, lata, kind, eff_from, eff_to, job_id FROM lerg WHERE `+w2+` ORDER BY npa, nxx LIMIT ? OFFSET ?`, append(args, pg.limit, pg.offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows, "total": total})
}
