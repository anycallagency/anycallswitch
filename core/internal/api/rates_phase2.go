package api

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"anycall-switch/internal/clock"
	"anycall-switch/internal/lerg"
	"anycall-switch/internal/money"
	"anycall-switch/internal/rating"
)

// Rates module, phase 2: dated rates, caller-ID rates, surcharge versions, the rate sheet, the deck overview,
// the import worker heartbeat and the buy-price index. Owned by the rates module.

func (a *API) rtPhase2Routes(mux *http.ServeMux) {
	g := a.guard
	for _, res := range a.rtPhase2Resources() {
		a.mount(mux, res)
	}
	mux.HandleFunc("GET /api/cid-rates-view", g("plans", a.rtCidRatesView))
	mux.HandleFunc("GET /api/rate-cid-groups-view", g("plans", a.rtCidGroupsView))
	mux.HandleFunc("GET /api/surcharge-versions", g("plans", a.rtVersionList))
	mux.HandleFunc("POST /api/surcharge-versions", g("plans", a.rtVersionCreate))
	mux.HandleFunc("GET /api/surcharge-versions/{id}/validate", g("plans", a.rtVersionValidate))
	mux.HandleFunc("POST /api/surcharge-versions/{id}/publish", g("plans", a.rtVersionPublish))
	mux.HandleFunc("DELETE /api/surcharge-versions/{id}", g("plans", a.rtVersionDelete))
	mux.HandleFunc("GET /api/rate-sheet", g("plans", a.rtRateSheet))
	mux.HandleFunc("GET /api/rates-overview", g("plans", a.rtRatesOverview))
	mux.HandleFunc("GET /api/rates-worker", g("plans", a.rtWorker))
	mux.HandleFunc("GET /api/provider-decks", g("carriers", a.rtProviderDecks))
}

// rtProviderDecks is one row per trunk: its provider and the buy prices it owns (the trunk's cost deck), with the
// last import that wrote them. Admin cost data: refused to roles that hide prices.
func (a *API) rtProviderDecks(w http.ResponseWriter, r *http.Request) {
	if rtNoPrices(w, r) {
		return
	}
	rows, err := rtRows(r.Context(), a.DB, map[string]bool{"provider_id": true, "rates": true},
		`SELECT c.id, c.name, c.status, c.provider_id, p.name AS provider_name, p.status AS provider_status,
		(SELECT COUNT(*) FROM carrier_rates cr WHERE cr.carrier_id=c.id) AS rates,
		(SELECT MIN(cr.rate) FROM carrier_rates cr WHERE cr.carrier_id=c.id) AS min_rate,
		(SELECT MAX(cr.rate) FROM carrier_rates cr WHERE cr.carrier_id=c.id) AS max_rate,
		(SELECT MAX(j.finished_at) FROM import_jobs j WHERE j.carrier_id=c.id AND j.status='done') AS last_import,
		(SELECT j.file_name FROM import_jobs j WHERE j.carrier_id=c.id AND j.status='done' ORDER BY j.id DESC LIMIT 1) AS last_file
		FROM carriers c LEFT JOIN providers p ON p.id=c.provider_id ORDER BY p.name IS NULL, p.name, c.name`)
	if err != nil {
		serverError(w, err)
		return
	}
	st := map[string]int{"trunks": len(rows)}
	for _, x := range rows {
		if x["rates"].(int64) > 0 {
			st["with_deck"]++
		} else {
			st["no_deck"]++
		}
		if x["provider_id"] == nil {
			st["unassigned"]++
		}
	}
	ok(w, map[string]any{"rows": rows, "total": len(rows), "stats": st})
}

func (a *API) rtPhase2Resources() []*resource {
	return []*resource{
		{Path: "rate-cid-groups", Table: "rate_cid_groups", Screen: "plans", HasCreated: true, Search: []string{"name", "description"}, Order: "name",
			Fields: []field{
				{Name: "name", Kind: kStr, Required: true, Max: 80},
				{Name: "description", Kind: kStr, Max: 255},
				{Name: "status", Kind: kEnum, Enum: []string{"active", "disabled"}, Filter: true},
			}, OnSaved: rtInvalidate, OnDeleted: rtInvalidateDel},
		{Path: "rate-cid-members", Table: "rate_cid_members", Screen: "plans", Search: []string{"prefix", "note"}, Order: "prefix",
			Fields: []field{
				{Name: "group_id", Kind: kInt, Required: true, Filter: true},
				{Name: "prefix", Kind: kStr, Required: true, Max: 20},
				{Name: "note", Kind: kStr, Max: 80},
			}, OnSaved: rtInvalidate, OnDeleted: rtInvalidateDel,
			Check: func(ctx context.Context, r *http.Request, id int64, v map[string]any) error {
				if s, ok := v["prefix"].(string); ok {
					v["prefix"] = strings.TrimPrefix(strings.TrimSpace(s), "+")
				}
				return rtDigits("prefix")(ctx, r, id, v)
			}},
		{Path: "cid-rates", Table: "cid_rates", Screen: "plans", HasCreated: true, Batch: true, Search: []string{"prefix", "description"}, Order: "prefix",
			Fields: []field{
				{Name: "plan_id", Kind: kInt, Required: true, Filter: true},
				{Name: "group_id", Kind: kInt, Required: true, Filter: true},
				{Name: "prefix", Kind: kStr, Required: true, Max: 20},
				{Name: "description", Kind: kStr, Max: 80},
				{Name: "rate", Kind: kMoney, Required: true},
				{Name: "connect_fee", Kind: kMoney},
				{Name: "increment", Kind: kInt},
				{Name: "min_seconds", Kind: kInt},
				{Name: "status", Kind: kEnum, Enum: []string{"active", "disabled"}, Filter: true},
			}, OnSaved: rtInvalidate, OnDeleted: rtInvalidateDel,
			Check: func(ctx context.Context, r *http.Request, id int64, v map[string]any) error {
				if err := rtDigits("prefix")(ctx, r, id, v); err != nil {
					return err
				}
				if n, ok := v["increment"].(int64); ok && n < 1 {
					return badInput("%s", "Billing increment must be at least 1 second")
				}
				return nil
			}},
	}
}

// ---------------------------------------------------------------- dated rates

// rtEffStatus sets the status a dated rate should have now. "disabled" is a person's choice and stays.
func (a *API) rtEffStatus(ctx context.Context, table string, id int64, v map[string]any) error {
	_, hs := v["status"]
	_, hf := v["effective_from"]
	_, ht := v["effective_to"]
	if !hs && !hf && !ht {
		return nil
	}
	var st, from, to sql.NullString
	if id > 0 {
		a.DB.QueryRowContext(ctx, `SELECT status, effective_from, effective_to FROM `+table+` WHERE id=?`, id).Scan(&st, &from, &to)
	}
	day := func(n sql.NullString) string {
		if !n.Valid || len(n.String) < 10 {
			return ""
		}
		return n.String[:10]
	}
	status, f, t := st.String, day(from), day(to)
	if s, ok := v["status"].(string); ok && s != "" {
		status = s
	}
	if hf {
		f, _ = v["effective_from"].(string)
	}
	if ht {
		t, _ = v["effective_to"].(string)
	}
	if f != "" && t != "" && t <= f {
		return badInput("%s", "Effective to must be after effective from")
	}
	if status != "disabled" {
		v["status"] = lerg.DatedStatus(f, t, time.Now())
	}
	return nil
}

// ---------------------------------------------------------------- surcharge versions

// rtAnnexSaved gives a new annexe its first (draft) version.
func (a *API) rtAnnexSaved(ctx context.Context, id int64, old map[string]any) error {
	if old == nil {
		if _, err := lerg.NewVersion(ctx, a.DB, id, "First version", "", false); err != nil {
			return err
		}
	}
	lerg.Invalidate()
	return nil
}

// rtRuleVersion: a rule belongs to a draft version; a published or retired version never changes.
func (a *API) rtRuleVersion(ctx context.Context, id int64, v map[string]any) error {
	vid, _ := v["version_id"].(int64)
	if vid == 0 && id > 0 {
		a.DB.QueryRowContext(ctx, `SELECT COALESCE(version_id,0) FROM surcharges WHERE id=?`, id).Scan(&vid)
	}
	var annex int64
	var state string
	var n int
	if err := a.DB.QueryRowContext(ctx, `SELECT annex_id, state, version FROM surcharge_versions WHERE id=?`, vid).Scan(&annex, &state, &n); err != nil {
		return badInput("%s", "Choose the version these rules belong to")
	}
	if state != "draft" {
		return badInput("Version %d is %s and cannot change. Duplicate it to a new draft, edit that, then publish it", n, state)
	}
	v["annex_id"], v["version_id"] = annex, vid
	return nil
}

// rtMountRules mounts the surcharge rules like any resource, except that a rule of a published version cannot be deleted.
func (a *API) rtMountRules(mux *http.ServeMux, res *resource) {
	g := a.guard
	p := "/api/" + res.Path
	mux.HandleFunc("GET "+p, g(res.Screen, a.list(res)))
	mux.HandleFunc("POST "+p, g(res.Screen, a.create(res)))
	mux.HandleFunc("GET "+p+"/{id}", g(res.Screen, a.get(res)))
	mux.HandleFunc("PATCH "+p+"/{id}", g(res.Screen, a.update(res)))
	del := a.remove(res)
	mux.HandleFunc("DELETE "+p+"/{id}", g(res.Screen, func(w http.ResponseWriter, r *http.Request) {
		id, okID := pathID(w, r)
		if !okID {
			return
		}
		if err := a.rtRuleVersion(r.Context(), id, map[string]any{}); err != nil {
			fail(w, http.StatusConflict, err.Error()+".")
			return
		}
		del(w, r)
	}))
}

func (a *API) rtVersionList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	where, args := "1=1", []any{}
	annexes, okA := rsMulti(w, r, "annex_id", "annexe", rsID)
	states, okS := rsMulti(w, r, "state", "version state", rsEnum("draft", "published", "retired"))
	if !okA || !okS {
		return
	}
	if len(annexes) > 0 {
		where, args = where+" AND "+rsIn("v.annex_id", annexes), append(args, annexes...)
	}
	if len(states) > 0 {
		where, args = where+" AND "+rsIn("v.state", states), append(args, states...)
	}
	rows, err := rtRows(ctx, a.DB, map[string]bool{"annex_id": true, "version": true, "rules": true, "active_rules": true, "plans_bound": true},
		`SELECT v.id, v.annex_id, x.name AS annex_name, v.version, v.state, v.note, v.created_by, v.created_at, v.published_at, v.published_by,
		(SELECT COUNT(*) FROM surcharges s WHERE s.version_id=v.id) AS rules,
		(SELECT COUNT(*) FROM surcharges s WHERE s.version_id=v.id AND s.status='active') AS active_rules,
		(SELECT COUNT(*) FROM rate_plans p WHERE p.surcharge_annex_id=v.annex_id) AS plans_bound
		FROM surcharge_versions v JOIN surcharge_annexes x ON x.id=v.annex_id WHERE `+where+` ORDER BY x.name, v.version DESC LIMIT 500`, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows, "total": len(rows)})
}

func (a *API) rtVersionCreate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AnnexID int64  `json:"annex_id"`
		FromID  int64  `json:"from_id"`
		Note    string `json:"note"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	u := currentUser(r)
	var id int64
	var err error
	if in.FromID > 0 {
		id, err = lerg.CopyVersion(ctx, a.DB, in.FromID, u.Username)
	} else {
		note := strings.TrimSpace(in.Note)
		if note == "" {
			note = "New draft"
		}
		id, err = lerg.NewVersion(ctx, a.DB, in.AnnexID, note, u.Username, false)
	}
	if err != nil {
		fail(w, http.StatusBadRequest, strings.ToUpper(err.Error()[:1])+err.Error()[1:]+".")
		return
	}
	a.audit(r, u, "surcharge_version_new", fmt.Sprintf("surcharge_versions #%d", id), "")
	ok(w, map[string]any{"id": id})
}

// rtVersionProblems lists what would make a version wrong to publish.
func (a *API) rtVersionProblems(ctx context.Context, id int64) ([]string, []string, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT name, kind, mode, amount, priority, origin_cc, dest_cc, dest_prefix, npa, nxx, jurisdiction, billing_type,
		COALESCE(effective_to,''), status FROM surcharges WHERE version_id=? ORDER BY priority DESC, id`, id)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var problems, warnings []string
	today := clock.Day(time.Now())
	seen := map[string]string{}
	active := 0
	for rows.Next() {
		var name, kind, mode, amt, oc, dc, dp, npa, nxx, jur, bt, to, st string
		var prio int
		if err := rows.Scan(&name, &kind, &mode, &amt, &prio, &oc, &dc, &dp, &npa, &nxx, &jur, &bt, &to, &st); err != nil {
			return nil, nil, err
		}
		if st != "active" {
			continue
		}
		active++
		if m, _ := money.Parse(amt); m == 0 {
			warnings = append(warnings, fmt.Sprintf("Rule %q adds nothing (amount 0).", name))
		} else if kind == "percent" && m > 100*1_000_000 {
			problems = append(problems, fmt.Sprintf("Rule %q adds more than 100%%.", name))
		}
		if to != "" && to[:min(len(to), 10)] <= today {
			warnings = append(warnings, fmt.Sprintf("Rule %q has already ended.", name))
		}
		if mode == "override" {
			k := strings.Join([]string{strconv.Itoa(prio), oc, dc, dp, npa, nxx, jur, bt}, "|")
			if other, dup := seen[k]; dup {
				problems = append(problems, fmt.Sprintf("Override rules %q and %q have the same priority and conditions; which one wins would depend on the order they were added.", other, name))
			}
			seen[k] = name
		}
	}
	if active == 0 {
		problems = append(problems, "The version has no active rule. Publishing it would stop every surcharge of this annexe.")
	}
	return problems, warnings, rows.Err()
}

func (a *API) rtVersionValidate(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	p, warn, err := a.rtVersionProblems(r.Context(), id)
	if err != nil {
		serverError(w, err)
		return
	}
	if p == nil {
		p = []string{}
	}
	if warn == nil {
		warn = []string{}
	}
	ok(w, map[string]any{"ok": len(p) == 0, "problems": p, "warnings": warn})
}

func (a *API) rtVersionPublish(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	ctx := r.Context()
	p, _, err := a.rtVersionProblems(ctx, id)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(p) > 0 {
		fail(w, http.StatusBadRequest, p[0])
		return
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	if err := lerg.Publish(ctx, tx, id, currentUser(r).Username); err != nil {
		fail(w, http.StatusConflict, strings.ToUpper(err.Error()[:1])+err.Error()[1:]+".")
		return
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	lerg.Invalidate()
	a.audit(r, currentUser(r), "surcharge_version_publish", fmt.Sprintf("surcharge_versions #%d", id), "")
	ok(w, map[string]bool{"ok": true})
}

func (a *API) rtVersionDelete(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	res, err := a.DB.ExecContext(r.Context(), `DELETE FROM surcharge_versions WHERE id=? AND state='draft'`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, http.StatusConflict, "Only a draft can be deleted. A published or retired version stays as the record of what was charged.")
		return
	}
	a.audit(r, currentUser(r), "surcharge_version_delete", fmt.Sprintf("surcharge_versions #%d", id), "")
	ok(w, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- caller-ID rates

func (a *API) rtCidRatesView(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	pg := rtPaging(r, 50)
	where := []string{"1=1"}
	var args []any
	planF, okP := rsMulti(w, r, "plan_id", "plan", rsID)
	stats, okS := rsMulti(w, r, "status", "status", rsEnum("active", "disabled"))
	groups, okG := rsMulti(w, r, "group_id", "caller-ID group", rsID)
	if !okP || !okS || !okG {
		return
	}
	if len(planF) > 0 {
		where, args = append(where, rsIn("c.plan_id", planF)), append(args, planF...)
	}
	if len(stats) > 0 {
		where, args = append(where, rsIn("c.status", stats)), append(args, stats...)
	}
	if len(groups) > 0 {
		where, args = append(where, rsIn("c.group_id", groups)), append(args, groups...)
	}
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		where = append(where, "(c.prefix LIKE ? OR c.description LIKE ? OR g.name LIKE ?)")
		args = append(args, s+"%", "%"+s+"%", "%"+s+"%")
	}
	w2 := strings.Join(where, " AND ")
	from := ` FROM cid_rates c JOIN rate_plans p ON p.id=c.plan_id JOIN rate_cid_groups g ON g.id=c.group_id WHERE `
	var total int
	if err := a.DB.QueryRowContext(ctx, `SELECT COUNT(*)`+from+w2, args...).Scan(&total); err != nil {
		serverError(w, err)
		return
	}
	rows, err := rtRows(ctx, a.DB, map[string]bool{"plan_id": true, "group_id": true, "increment": true, "min_seconds": true, "members": true},
		`SELECT c.id, c.plan_id, p.name AS plan_name, c.group_id, g.name AS group_name, g.status AS group_status, c.prefix, c.description, c.rate,
		c.connect_fee, c.increment, c.min_seconds, c.status, c.created_at,
		(SELECT COUNT(*) FROM rate_cid_members m WHERE m.group_id=c.group_id) AS members`+from+w2+` ORDER BY p.name, c.prefix, g.name LIMIT ? OFFSET ?`,
		append(args, pg.limit, pg.offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	if !currentUser(r).HidePrices {
		if idx, err := a.rtBuyIndex(ctx); err == nil {
			for _, row := range rows {
				if b, ok := idx.find(row["prefix"].(string), 0); ok {
					s, _ := money.Parse(row["rate"].(string))
					row["buy"], row["margin"], row["below_buy"] = b.rate.String(), (s - b.rate).String(), s <= b.rate
				}
			}
		}
	}
	ok(w, map[string]any{"rows": rows, "total": total})
}

func (a *API) rtCidGroupsView(w http.ResponseWriter, r *http.Request) {
	rows, err := rtRows(r.Context(), a.DB, map[string]bool{"members": true, "rates": true},
		`SELECT g.id, g.name, g.description, g.status, g.created_at,
		(SELECT COUNT(*) FROM rate_cid_members m WHERE m.group_id=g.id) AS members,
		(SELECT COUNT(*) FROM cid_rates c WHERE c.group_id=g.id) AS rates,
		(SELECT GROUP_CONCAT(m.prefix ORDER BY m.prefix SEPARATOR ', ') FROM rate_cid_members m WHERE m.group_id=g.id) AS prefixes
		FROM rate_cid_groups g ORDER BY g.name`)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows, "total": len(rows)})
}

// ---------------------------------------------------------------- rate sheet and overview

// rtRateSheet is one plan's selling prices (or every active plan's) as CSV: Prefix, Destination, Sell price,
// Initial block, Billing block, Plan. It never holds a buy price.
func (a *API) rtRateSheet(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	where, args := "r.status='active'", []any{}
	name := "all-plans"
	if id := rtID(r.URL.Query().Get("plan_id")); id > 0 {
		where, args = where+" AND r.plan_id=?", []any{id}
		if a.DB.QueryRowContext(ctx, `SELECT name FROM rate_plans WHERE id=?`, id).Scan(&name) != nil {
			fail(w, http.StatusNotFound, "Plan not found.")
			return
		}
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT r.prefix, r.description, r.rate, r.min_seconds, r.increment, p.name FROM rates r JOIN rate_plans p ON p.id=r.plan_id
		WHERE `+where+` ORDER BY p.name, r.prefix LIMIT 500000`, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	var b strings.Builder
	b.WriteString("Prefix,Destination,Sell price,Initial block,Billing block,Plan\n")
	cell := func(s string) string {
		if strings.ContainsAny(s, ",\"\n") || strings.HasPrefix(s, "=") || strings.HasPrefix(s, "+") || strings.HasPrefix(s, "-") || strings.HasPrefix(s, "@") {
			return `"` + strings.ReplaceAll(strings.TrimLeft(s, "=+-@"), `"`, `""`) + `"`
		}
		return s
	}
	for rows.Next() {
		var pre, desc, rate, plan string
		var minS, inc int
		if rows.Scan(&pre, &desc, &rate, &minS, &inc, &plan) != nil {
			continue
		}
		fmt.Fprintf(&b, "%s,%s,%s,%d,%d,%s\n", pre, cell(desc), rate, minS, inc, cell(plan))
	}
	safe := strings.Map(func(c rune) rune {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' {
			return c
		}
		return '-'
	}, name)
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="rate-sheet-`+safe+`.csv"`)
	w.Write([]byte(b.String()))
}

// rtRatesOverview is the deck overview: per plan, what prices it and how.
func (a *API) rtRatesOverview(w http.ResponseWriter, r *http.Request) {
	rows, err := rtRows(r.Context(), a.DB, map[string]bool{"rates": true, "active": true, "jurisdiction": true, "npanxx": true, "cid": true, "scheduled": true, "customers": true},
		`SELECT p.id, p.name,
		(SELECT COUNT(*) FROM rates r WHERE r.plan_id=p.id) AS rates,
		(SELECT COUNT(*) FROM rates r WHERE r.plan_id=p.id AND r.status='active') AS active,
		(SELECT COUNT(*) FROM rates r WHERE r.plan_id=p.id AND r.status='scheduled') AS scheduled,
		(SELECT COUNT(*) FROM rates r WHERE r.plan_id=p.id AND (r.rate_inter>0 OR r.rate_intra>0 OR r.rate_indet>0)) AS jurisdiction,
		(SELECT COUNT(*) FROM npanxx_rates n WHERE n.plan_id=p.id) AS npanxx,
		(SELECT COUNT(*) FROM cid_rates c WHERE c.plan_id=p.id) AS cid,
		(SELECT MIN(rate) FROM rates r WHERE r.plan_id=p.id AND r.status='active') AS min_rate,
		(SELECT MAX(rate) FROM rates r WHERE r.plan_id=p.id AND r.status='active') AS max_rate,
		(SELECT x.name FROM surcharge_annexes x WHERE x.id=p.surcharge_annex_id) AS annex,
		(SELECT MAX(j.created_at) FROM import_jobs j WHERE j.plan_id=p.id AND j.status='done') AS last_import,
		(SELECT COUNT(*) FROM customers c WHERE c.rate_plan_id=p.id) AS customers
		FROM rate_plans p ORDER BY p.name`)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows, "total": len(rows)})
}

// rtWorker tells Import Jobs whether the background worker is alive (it runs once a minute).
func (a *API) rtWorker(w http.ResponseWriter, r *http.Request) {
	seen := lerg.WorkerSeen(r.Context(), a.DB)
	ago := -1
	if !seen.IsZero() {
		ago = int(time.Since(seen).Seconds())
	}
	ok(w, map[string]any{"seen_at": seen, "seconds_ago": ago, "running": ago >= 0 && ago < 180})
}

// ---------------------------------------------------------------- buy-price index

type rtBuyHit struct {
	rate    money.Micro
	carrier string
}

// rtBuyIdx: prefix -> cheapest active-carrier buy price, for all carriers (key 0) and per trunk group.
type rtBuyIdx map[int64]map[string]rtBuyHit

// find walks prefixes longest first, like the routing does. gid 0: any active carrier.
func (x rtBuyIdx) find(prefix string, gid int64) (rtBuyHit, bool) {
	m := x[gid]
	if m == nil {
		return rtBuyHit{}, false
	}
	for _, p := range rating.Prefixes(prefix) {
		if h, ok := m[p]; ok {
			return h, true
		}
	}
	return rtBuyHit{}, false
}

var rtBuyCache struct {
	sync.Mutex
	at  time.Time
	gen int64
	idx rtBuyIdx
}

func (a *API) rtBuyIndex(ctx context.Context) (rtBuyIdx, error) {
	rtBuyCache.Lock()
	defer rtBuyCache.Unlock()
	if rtBuyCache.idx != nil && rtBuyCache.gen == lerg.Generation() && time.Since(rtBuyCache.at) < 20*time.Second {
		return rtBuyCache.idx, nil
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT cr.prefix, cr.rate, c.name, COALESCE(g.route_group_id, 0) FROM carrier_rates cr
		JOIN carriers c ON c.id=cr.carrier_id AND c.status='active' LEFT JOIN route_group_carriers g ON g.carrier_id=cr.carrier_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	idx := rtBuyIdx{0: {}}
	put := func(gid int64, pre string, h rtBuyHit) {
		m := idx[gid]
		if m == nil {
			m = map[string]rtBuyHit{}
			idx[gid] = m
		}
		if old, ok := m[pre]; !ok || h.rate < old.rate || (h.rate == old.rate && h.carrier < old.carrier) {
			m[pre] = h
		}
	}
	for rows.Next() {
		var pre, rate, name string
		var gid int64
		if err := rows.Scan(&pre, &rate, &name, &gid); err != nil {
			return nil, err
		}
		m, _ := money.Parse(rate)
		h := rtBuyHit{m, name}
		put(0, pre, h)
		if gid > 0 {
			put(gid, pre, h)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rtBuyCache.idx, rtBuyCache.at, rtBuyCache.gen = idx, time.Now(), lerg.Generation()
	return idx, nil
}
