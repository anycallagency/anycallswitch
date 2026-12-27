package api

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"strings"

	"anycall-switch/internal/currency"
	"anycall-switch/internal/lerg"
	"anycall-switch/internal/money"
	"anycall-switch/internal/rating"
)

func init() {
	settingKeys[lerg.SetCrossCountryInter] = "bool"
	settingKeys[lerg.SetUnresolvedInter] = "bool"
}

// ratesRoutes: prefix rates, surcharges, imports, LERG, providers. Owned by the rates module.
func (a *API) ratesRoutes(mux *http.ServeMux) {
	g := a.guard
	for _, res := range a.rtResources() {
		if res.Path == "surcharges" {
			a.rtMountRules(mux, res) // rules of a published version cannot change (rates_phase2.go)
			continue
		}
		a.mount(mux, res)
	}
	a.rtPhase2Routes(mux)
	// rates
	mux.HandleFunc("GET /api/prefix-rates-view", g("plans", a.rtPrefixView))
	mux.HandleFunc("GET /api/npanxx-rates-view", g("plans", a.rtNpanxxView))
	mux.HandleFunc("GET /api/rates-quote", g("plans", a.rtQuote))
	mux.HandleFunc("GET /api/rates-settings", g("plans", a.rtSettingsGet))
	mux.HandleFunc("PUT /api/rates-settings", g("plans", a.rtSettingsPut))
	mux.HandleFunc("GET /api/surcharges-view", g("plans", a.rtSurchargesView))
	mux.HandleFunc("POST /api/surcharge-bindings", g("plans", a.rtSurchargeBind))
	// imports
	mux.HandleFunc("POST /api/imports/preview", g("plans", a.rtImportPreview))
	mux.HandleFunc("POST /api/imports", g("plans", a.rtImportCreate))
	mux.HandleFunc("GET /api/imports", g("plans", a.rtImportList))
	mux.HandleFunc("GET /api/imports/{id}", g("plans", a.rtImportGet))
	mux.HandleFunc("POST /api/imports/{id}/cancel", g("plans", a.rtImportCancel))
	mux.HandleFunc("POST /api/imports/{id}/revert", g("plans", a.rtImportRevert))
	mux.HandleFunc("GET /api/import-rejects", g("plans", a.rtRejects))
	mux.HandleFunc("GET /api/lerg-view", g("plans", a.rtLergView))
	mux.HandleFunc("GET /api/lerg", g("plans", a.rtLergList))
	// providers
	mux.HandleFunc("GET /api/providers-view", g("carriers", a.rtProvidersView))
	mux.HandleFunc("POST /api/providers/{id}/refill", g("carriers", a.rtProviderRefill))
	mux.HandleFunc("GET /api/providers/{id}/entries", g("carriers", a.rtProviderEntries))
	mux.HandleFunc("POST /api/provider-trunks", g("carriers", a.rtProviderTrunks))
	mux.HandleFunc("GET /api/provider-rates-view", g("carriers", a.rtProviderRatesView))
}

func rtInvalidate(context.Context, int64, map[string]any) error { lerg.Invalidate(); return nil }
func rtInvalidateDel(context.Context, map[string]any) error     { lerg.Invalidate(); return nil }

func rtDigits(names ...string) func(context.Context, *http.Request, int64, map[string]any) error {
	return func(_ context.Context, _ *http.Request, _ int64, v map[string]any) error {
		for _, n := range names {
			s, ok := v[n].(string)
			if !ok || s == "" {
				continue
			}
			for _, c := range s {
				if c < '0' || c > '9' {
					return badInput("%s", label(n)+" must be digits only")
				}
			}
		}
		return nil
	}
}

func (a *API) rtResources() []*resource {
	prefixFields := []field{
		{Name: "plan_id", Kind: kInt, Required: true, Filter: true},
		{Name: "prefix", Kind: kStr, Required: true, Max: 20},
		{Name: "description", Kind: kStr, Max: 80},
		{Name: "rate", Kind: kMoney, Required: true},
		{Name: "rate_inter", Kind: kMoney},
		{Name: "rate_intra", Kind: kMoney},
		{Name: "rate_indet", Kind: kMoney},
		{Name: "connect_fee", Kind: kMoney},
		{Name: "increment", Kind: kInt},
		{Name: "min_seconds", Kind: kInt},
		{Name: "free_seconds", Kind: kInt},
		{Name: "route_group_id", Kind: kInt},
		{Name: "status", Kind: kEnum, Enum: []string{"active", "disabled", "scheduled", "expired"}, Filter: true},
		{Name: "effective_from", Kind: kDate},
		{Name: "effective_to", Kind: kDate},
	}
	return []*resource{
		{Path: "prefix-rates", Table: "rates", Screen: "plans", Batch: true, Search: []string{"prefix", "description"}, Order: "prefix",
			Fields: prefixFields, OnSaved: rtInvalidate, OnDeleted: rtInvalidateDel,
			Check: func(ctx context.Context, r *http.Request, id int64, v map[string]any) error {
				if err := rtDigits("prefix")(ctx, r, id, v); err != nil {
					return err
				}
				if n, ok := v["increment"].(int64); ok && n < 1 {
					return badInput("%s", "Billing increment must be at least 1 second")
				}
				return a.rtEffStatus(ctx, "rates", id, v)
			}},
		{Path: "npanxx-rates", Table: "npanxx_rates", Screen: "plans", Batch: true, Search: []string{"npa", "nxx", "description"}, Order: "npa, nxx",
			Fields: []field{
				{Name: "plan_id", Kind: kInt, Required: true, Filter: true},
				{Name: "npa", Kind: kStr, Required: true, Max: 3, Filter: true},
				{Name: "nxx", Kind: kStr, Required: true, Max: 3},
				{Name: "description", Kind: kStr, Max: 80},
				{Name: "rate_inter", Kind: kMoney, Required: true},
				{Name: "rate_intra", Kind: kMoney},
				{Name: "rate_indet", Kind: kMoney},
				{Name: "connect_fee", Kind: kMoney},
				{Name: "increment", Kind: kInt},
				{Name: "min_seconds", Kind: kInt},
				{Name: "status", Kind: kEnum, Enum: []string{"active", "disabled", "scheduled", "expired"}, Filter: true},
				{Name: "effective_from", Kind: kDate},
				{Name: "effective_to", Kind: kDate},
			}, OnSaved: rtInvalidate, OnDeleted: rtInvalidateDel,
			Check: func(ctx context.Context, r *http.Request, id int64, v map[string]any) error {
				for _, n := range []string{"npa", "nxx"} {
					if s, ok := v[n].(string); ok && (len(s) != 3 || s[0] < '2' || s[0] > '9' || rtDigits(n)(ctx, r, id, v) != nil) {
						return badInput("%s", strings.ToUpper(n)+" must be 3 digits starting 2-9")
					}
				}
				if n, ok := v["increment"].(int64); ok && n < 1 {
					return badInput("%s", "Billing increment must be at least 1 second")
				}
				return a.rtEffStatus(ctx, "npanxx_rates", id, v)
			}},
		{Path: "providers", Table: "providers", Screen: "carriers", HasCreated: true, Batch: true, Search: []string{"name", "account_ref", "noc_email"}, Order: "name",
			Fields: []field{
				{Name: "name", Kind: kStr, Required: true, Max: 80},
				{Name: "currency", Kind: kStr, Max: 3},
				{Name: "balance", Kind: kMoney, ReadOnly: true, Signed: true},
				{Name: "balance_updated_at", Kind: kStr, ReadOnly: true},
				{Name: "account_ref", Kind: kStr, Max: 80},
				{Name: "noc_email", Kind: kStr, Max: 160},
				{Name: "noc_phone", Kind: kStr, Max: 40},
				{Name: "notes", Kind: kStr, Max: 500},
				{Name: "status", Kind: kEnum, Enum: []string{"active", "disabled"}, Filter: true},
			},
			Check: func(_ context.Context, r *http.Request, id int64, v map[string]any) error {
				if currentUser(r).HidePrices {
					return badInput("%s", "Your role does not show carrier prices")
				}
				if _, has := v["currency"]; !has && id == 0 {
					v["currency"] = currency.Code()
				}
				if c, ok := v["currency"].(string); ok {
					c = strings.ToUpper(strings.TrimSpace(c))
					if c == "" {
						c = currency.Code()
					}
					if len(c) != 3 {
						return badInput("%s", "Currency must be a 3-letter code like USD")
					}
					v["currency"] = c
				}
				if e, ok := v["noc_email"].(string); ok && e != "" && !strings.Contains(e, "@") {
					return badInput("%s", "NOC email is not an email address")
				}
				return nil
			}},
		{Path: "surcharge-annexes", Table: "surcharge_annexes", Screen: "plans", HasCreated: true, Search: []string{"name"}, Order: "name",
			Fields: []field{
				{Name: "name", Kind: kStr, Required: true, Max: 80},
				{Name: "provider_id", Kind: kInt},
				{Name: "currency", Kind: kStr, Max: 3},
				{Name: "notes", Kind: kStr, Max: 255},
				{Name: "status", Kind: kEnum, Enum: []string{"active", "disabled"}, Filter: true},
			}, OnSaved: a.rtAnnexSaved, OnDeleted: rtInvalidateDel},
		{Path: "surcharges", Table: "surcharges", Screen: "plans", HasCreated: true, Search: []string{"name", "dest_prefix", "origin_cc", "dest_cc"},
			Order: "priority DESC, id",
			Fields: []field{
				{Name: "annex_id", Kind: kInt, Filter: true},
				{Name: "version_id", Kind: kInt, Required: true, Filter: true},
				{Name: "name", Kind: kStr, Required: true, Max: 80},
				{Name: "kind", Kind: kEnum, Enum: []string{"per_minute", "percent", "per_call"}, Filter: true},
				{Name: "mode", Kind: kEnum, Enum: []string{"additive", "override"}, Filter: true},
				{Name: "amount", Kind: kMoney, Required: true},
				{Name: "priority", Kind: kInt, Signed: true},
				{Name: "origin_cc", Kind: kStr, Max: 6},
				{Name: "dest_cc", Kind: kStr, Max: 6},
				{Name: "dest_prefix", Kind: kStr, Max: 20},
				{Name: "npa", Kind: kStr, Max: 3},
				{Name: "nxx", Kind: kStr, Max: 3},
				{Name: "jurisdiction", Kind: kEnum, Enum: []string{"any", "inter", "intra", "indeterminate"}},
				{Name: "billing_type", Kind: kEnum, Enum: []string{"any", "prefix", "npanxx"}},
				{Name: "effective_from", Kind: kDate},
				{Name: "effective_to", Kind: kDate},
				{Name: "status", Kind: kEnum, Enum: []string{"active", "disabled"}, Filter: true},
			}, OnSaved: rtInvalidate, OnDeleted: rtInvalidateDel,
			Check: func(ctx context.Context, r *http.Request, id int64, v map[string]any) error {
				for _, n := range []string{"origin_cc", "dest_cc", "dest_prefix", "npa", "nxx"} {
					if s, ok := v[n].(string); ok {
						v[n] = strings.TrimPrefix(s, "+")
					}
				}
				if err := rtDigits("origin_cc", "dest_cc", "dest_prefix", "npa", "nxx")(ctx, r, id, v); err != nil {
					return err
				}
				f, _ := v["effective_from"].(string)
				t, _ := v["effective_to"].(string)
				if f != "" && t != "" && t <= f {
					return badInput("%s", "Effective to must be after effective from")
				}
				return a.rtRuleVersion(ctx, id, v)
			}},
	}
}

// ---------------------------------------------------------------- shared helpers

type rtPage struct{ limit, offset int }

func rtPaging(r *http.Request, def int) rtPage {
	q := r.URL.Query()
	return rtPage{clampInt(q.Get("limit"), def, 1, 1000), clampInt(q.Get("offset"), 0, 0, 1<<30)}
}

func rtID(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	if n < 0 {
		return 0
	}
	return n
}

func rtOnlyDigits(s string) string {
	return strings.Map(func(c rune) rune {
		if c >= '0' && c <= '9' {
			return c
		}
		return -1
	}, s)
}

// rtRows reads any query into maps (NULL as nil; "id" and listed columns as numbers, the rest as strings).
func rtRows(ctx context.Context, db *sql.DB, ints map[string]bool, q string, args ...any) ([]map[string]any, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	out := []map[string]any{}
	for rows.Next() {
		vals := make([]sql.NullString, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := map[string]any{}
		for i, c := range cols {
			switch {
			case !vals[i].Valid:
				m[c] = nil
			case ints[c] || c == "id":
				n, _ := strconv.ParseInt(vals[i].String, 10, 64)
				m[c] = n
			default:
				m[c] = vals[i].String
			}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func rtNoPrices(w http.ResponseWriter, r *http.Request) bool {
	if currentUser(r).HidePrices {
		fail(w, http.StatusForbidden, "Your role does not show carrier prices.")
		return true
	}
	return false
}

// ---------------------------------------------------------------- prefix rates

// rtPrefixView lists prefix rates with plan names, the cheapest carrier buy price and margin.
// below=1 keeps only rates sold at or under their buy price (counted over every row, not one page).
func (a *API) rtPrefixView(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	pg := rtPaging(r, 50)
	where := []string{"1=1"}
	var args []any
	planF, okP := rsMulti(w, r, "plan_id", "plan", rsID)
	stats, okS := rsMulti(w, r, "status", "status", rsEnum("active", "disabled", "scheduled", "expired"))
	shapes, okH := rsMulti(w, r, "shape", "rate shape", rsEnum("jurisdiction", "prefix"))
	if !okP || !okS || !okH {
		return
	}
	if len(planF) > 0 {
		where, args = append(where, rsIn("r.plan_id", planF)), append(args, planF...)
	}
	if len(stats) > 0 {
		where, args = append(where, rsIn("r.status", stats)), append(args, stats...)
	}
	if len(shapes) == 1 { // both shapes = every rate
		if shapes[0] == "jurisdiction" {
			where = append(where, "(r.rate_inter>0 OR r.rate_intra>0 OR r.rate_indet>0)")
		} else {
			where = append(where, "r.rate_inter=0 AND r.rate_intra=0 AND r.rate_indet=0")
		}
	}
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		where = append(where, "(r.prefix LIKE ? OR r.description LIKE ? OR p.name LIKE ?)")
		args = append(args, s+"%", "%"+s+"%", "%"+s+"%")
	}
	w2 := strings.Join(where, " AND ")
	from := ` FROM rates r JOIN rate_plans p ON p.id=r.plan_id WHERE `
	var total, active, disabled, jur, plans int
	if err := a.DB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(r.status='active'),0), COALESCE(SUM(r.status='disabled'),0),
		COALESCE(SUM(r.rate_inter>0 OR r.rate_intra>0 OR r.rate_indet>0),0), COUNT(DISTINCT r.plan_id)`+from+w2, args...).Scan(&total, &active, &disabled, &jur, &plans); err != nil {
		serverError(w, err)
		return
	}
	hide := currentUser(r).HidePrices
	var idx rtBuyIdx
	negative := -1 // -1: not counted (prices hidden, or too many rows to count on every load)
	var belowIDs []int64
	if !hide {
		var err error
		if idx, err = a.rtBuyIndex(ctx); err != nil {
			serverError(w, err)
			return
		}
		if total <= 300000 {
			all, err := a.DB.QueryContext(ctx, `SELECT r.id, r.prefix, r.rate, COALESCE(r.route_group_id, p.route_group_id, 0)`+from+w2+` ORDER BY p.name, r.prefix`, args...)
			if err != nil {
				serverError(w, err)
				return
			}
			negative = 0
			for all.Next() {
				var id, gid int64
				var pre, rate string
				all.Scan(&id, &pre, &rate, &gid)
				if b, ok := idx.find(pre, gid); ok {
					if s, _ := money.Parse(rate); s <= b.rate {
						negative++
						belowIDs = append(belowIDs, id)
					}
				}
			}
			all.Close()
		}
	}
	sel := `SELECT r.id, r.plan_id, p.name AS plan_name, r.prefix, r.description, r.rate, r.rate_inter, r.rate_intra, r.rate_indet, r.connect_fee,
		r.increment, r.min_seconds, r.free_seconds, r.route_group_id, r.status, r.effective_from, r.effective_to,
		COALESCE(r.route_group_id, p.route_group_id) AS group_id`
	ints := map[string]bool{"plan_id": true, "increment": true, "min_seconds": true, "free_seconds": true, "route_group_id": true, "group_id": true}
	var rows []map[string]any
	var err error
	shown := total
	if q.Get("below") == "1" && negative >= 0 {
		shown = len(belowIDs)
		page := belowIDs[min(pg.offset, len(belowIDs)):min(pg.offset+pg.limit, len(belowIDs))]
		rows = []map[string]any{}
		if len(page) > 0 {
			ph := strings.TrimSuffix(strings.Repeat("?,", len(page)), ",")
			ids := make([]any, len(page))
			for i, v := range page {
				ids[i] = v
			}
			rows, err = rtRows(ctx, a.DB, ints, sel+from+`r.id IN (`+ph+`) ORDER BY p.name, r.prefix`, ids...)
		}
	} else {
		rows, err = rtRows(ctx, a.DB, ints, sel+from+w2+` ORDER BY p.name, r.prefix LIMIT ? OFFSET ?`, append(args, pg.limit, pg.offset)...)
	}
	if err != nil {
		serverError(w, err)
		return
	}
	for _, row := range rows {
		if hide {
			continue
		}
		gid, _ := row["group_id"].(int64)
		if b, ok := idx.find(row["prefix"].(string), gid); ok {
			s, _ := money.Parse(row["rate"].(string))
			row["buy"], row["buy_carrier"], row["margin"] = b.rate.String(), b.carrier, (s - b.rate).String()
			if s <= b.rate {
				row["below_buy"] = true
			}
		}
	}
	var npanxx, cid int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM npanxx_rates`).Scan(&npanxx)
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM cid_rates`).Scan(&cid)
	ok(w, map[string]any{"rows": rows, "total": shown, "stats": map[string]int{"total": total, "active": active, "disabled": disabled, "jurisdiction": jur,
		"plans": plans, "negative": negative, "npanxx": npanxx, "cid": cid}})
}

func (a *API) rtNpanxxView(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	pg := rtPaging(r, 50)
	where := []string{"1=1"}
	var args []any
	planF, okP := rsMulti(w, r, "plan_id", "plan", rsID)
	stats, okS := rsMulti(w, r, "status", "status", rsEnum("active", "disabled", "scheduled", "expired"))
	if !okP || !okS {
		return
	}
	if len(planF) > 0 {
		where, args = append(where, rsIn("n.plan_id", planF)), append(args, planF...)
	}
	if len(stats) > 0 {
		where, args = append(where, rsIn("n.status", stats)), append(args, stats...)
	}
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		d := rtOnlyDigits(s)
		if len(d) >= 3 {
			where, args = append(where, "n.npa=?"), append(args, d[:3])
			if len(d) >= 6 {
				where, args = append(where, "n.nxx=?"), append(args, d[3:6])
			}
		} else {
			where, args = append(where, "n.description LIKE ?"), append(args, "%"+s+"%")
		}
	}
	w2 := strings.Join(where, " AND ")
	var total int
	if err := a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM npanxx_rates n WHERE `+w2, args...).Scan(&total); err != nil {
		serverError(w, err)
		return
	}
	rows, err := rtRows(ctx, a.DB, map[string]bool{"plan_id": true, "increment": true, "min_seconds": true},
		`SELECT n.id, n.plan_id, p.name AS plan_name, n.npa, n.nxx, n.description, n.rate_inter, n.rate_intra, n.rate_indet, n.connect_fee,
		n.increment, n.min_seconds, n.status, n.effective_from, n.effective_to, l.state, l.country, l.rate_center
		FROM npanxx_rates n JOIN rate_plans p ON p.id=n.plan_id LEFT JOIN lerg l ON l.npa=n.npa AND l.nxx=n.nxx
		WHERE `+w2+` ORDER BY p.name, n.npa, n.nxx LIMIT ? OFFSET ?`, append(args, pg.limit, pg.offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows, "total": total})
}

// rtQuote prices a test call the way the engine would: longest prefix rate on the plan, then adjust.
func (a *API) rtQuote(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	plan := rtID(q.Get("plan_id"))
	dst := rtOnlyDigits(q.Get("dst"))
	src := q.Get("src")
	if plan == 0 || dst == "" {
		fail(w, http.StatusBadRequest, "Choose a plan and enter a called number.")
		return
	}
	pre := rating.Prefixes(dst)
	ph := strings.TrimSuffix(strings.Repeat("?,", len(pre)), ",")
	args := []any{plan}
	for _, p := range pre {
		args = append(args, p)
	}
	var base rating.Rate
	var rate, fee string
	err := a.DB.QueryRowContext(ctx, `SELECT prefix, description, rate, connect_fee, increment, min_seconds, free_seconds FROM rates
		WHERE status='active' AND plan_id=? AND prefix IN (`+ph+`) ORDER BY LENGTH(prefix) DESC LIMIT 1`, args...).
		Scan(&base.Prefix, &base.Description, &rate, &fee, &base.Increment, &base.MinSeconds, &base.FreeSeconds)
	if err == sql.ErrNoRows {
		ok(w, map[string]any{"found": false, "reason": "NO_RATE: no prefix rate on this plan reaches the number, so the call is refused before any jurisdiction or surcharge rule is looked at."})
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	base.RatePerMin, _ = money.Parse(rate)
	base.ConnectFee, _ = money.Parse(fee)
	out, tr, err := lerg.Adjust(ctx, a.DB, lerg.In{PlanID: plan, Src: src, Dst: dst, Sell: base})
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"found": true, "matched_prefix": base.Prefix, "base_rate": base.RatePerMin.String(), "rate": out.RatePerMin.String(),
		"connect_fee": out.ConnectFee.String(), "increment": out.Increment, "min_seconds": out.MinSeconds, "description": out.Description, "trace": tr})
}

func (a *API) rtSettingsGet(w http.ResponseWriter, r *http.Request) {
	out := map[string]string{lerg.SetCrossCountryInter: "0", lerg.SetUnresolvedInter: "0"}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT k, v FROM settings WHERE k IN (?,?)`, lerg.SetCrossCountryInter, lerg.SetUnresolvedInter)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		rows.Scan(&k, &v)
		out[k] = v
	}
	ok(w, out)
}

func (a *API) rtSettingsPut(w http.ResponseWriter, r *http.Request) {
	var in map[string]string
	if !readJSON(w, r, &in) {
		return
	}
	for k, v := range in {
		if k != lerg.SetCrossCountryInter && k != lerg.SetUnresolvedInter {
			fail(w, http.StatusBadRequest, "Unknown setting "+k+".")
			return
		}
		if v != "0" && v != "1" {
			fail(w, http.StatusBadRequest, label(k)+" must be 0 or 1.")
			return
		}
	}
	for k, v := range in {
		if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO settings (k, v) VALUES (?,?) ON DUPLICATE KEY UPDATE v=VALUES(v)`, k, v); err != nil {
			serverError(w, err)
			return
		}
		a.audit(r, currentUser(r), "setting", k, v)
	}
	lerg.Invalidate()
	a.rtSettingsGet(w, r)
}

// ---------------------------------------------------------------- surcharges

func (a *API) rtSurchargesView(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	annexes, err := rtRows(ctx, a.DB, map[string]bool{"provider_id": true, "rules": true, "active_rules": true, "plans_bound": true, "versions": true,
		"live_version": true, "live_version_id": true, "drafts": true},
		`SELECT x.id, x.name, x.provider_id, pr.name AS provider_name, x.currency, x.notes, x.status, x.created_at,
		(SELECT COUNT(*) FROM surcharge_versions v WHERE v.annex_id=x.id) AS versions,
		(SELECT COUNT(*) FROM surcharge_versions v WHERE v.annex_id=x.id AND v.state='draft') AS drafts,
		(SELECT v.version FROM surcharge_versions v WHERE v.annex_id=x.id AND v.state='published' ORDER BY v.version DESC LIMIT 1) AS live_version,
		(SELECT v.id FROM surcharge_versions v WHERE v.annex_id=x.id AND v.state='published' ORDER BY v.version DESC LIMIT 1) AS live_version_id,
		(SELECT COUNT(*) FROM surcharges s JOIN surcharge_versions v ON v.id=s.version_id AND v.state='published' WHERE s.annex_id=x.id) AS rules,
		(SELECT COUNT(*) FROM surcharges s JOIN surcharge_versions v ON v.id=s.version_id AND v.state='published' WHERE s.annex_id=x.id AND s.status='active') AS active_rules,
		(SELECT COUNT(*) FROM rate_plans p WHERE p.surcharge_annex_id=x.id) AS plans_bound,
		(SELECT GROUP_CONCAT(p.name ORDER BY p.name SEPARATOR ', ') FROM rate_plans p WHERE p.surcharge_annex_id=x.id) AS plan_names
		FROM surcharge_annexes x LEFT JOIN providers pr ON pr.id=x.provider_id ORDER BY x.name`)
	if err != nil {
		serverError(w, err)
		return
	}
	plans, err := rtRows(ctx, a.DB, map[string]bool{"surcharge_annex_id": true},
		`SELECT p.id, p.name, p.surcharge_annex_id, x.name AS annex_name,
		CASE WHEN EXISTS (SELECT 1 FROM npanxx_rates n WHERE n.plan_id=p.id) THEN 'NPA-NXX + prefix' ELSE 'Prefix' END AS method
		FROM rate_plans p LEFT JOIN surcharge_annexes x ON x.id=p.surcharge_annex_id ORDER BY p.name`)
	if err != nil {
		serverError(w, err)
		return
	}
	live, bound, versions := 0, 0, 0
	for _, x := range annexes {
		versions += int(x["versions"].(int64))
		if x["status"] == "active" && x["active_rules"].(int64) > 0 {
			live++
		}
	}
	for _, p := range plans {
		if p["surcharge_annex_id"] != nil {
			bound++
		}
	}
	ok(w, map[string]any{"annexes": annexes, "plans": plans, "stats": map[string]int{"annexes": len(annexes), "versions": versions, "live": live, "plans_surcharged": bound}})
}

func (a *API) rtSurchargeBind(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PlanID  int64  `json:"plan_id"`
		AnnexID *int64 `json:"annex_id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	var annex any
	detail := "none"
	if in.AnnexID != nil && *in.AnnexID > 0 {
		annex, detail = *in.AnnexID, "annexe #"+strconv.FormatInt(*in.AnnexID, 10)
	}
	var x int
	if a.DB.QueryRowContext(r.Context(), `SELECT 1 FROM rate_plans WHERE id=?`, in.PlanID).Scan(&x) != nil {
		fail(w, http.StatusNotFound, "Plan not found.")
		return
	}
	if _, err := a.DB.ExecContext(r.Context(), `UPDATE rate_plans SET surcharge_annex_id=? WHERE id=?`, annex, in.PlanID); err != nil {
		dbError(w, err)
		return
	}
	lerg.Invalidate()
	a.audit(r, currentUser(r), "surcharge_binding", "rate_plans #"+strconv.FormatInt(in.PlanID, 10), detail)
	ok(w, map[string]bool{"ok": true})
}
