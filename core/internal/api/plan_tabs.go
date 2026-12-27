package api

import (
	"context"
	"database/sql"
	"net/http"
	"strings"

	"anycall-switch/internal/lerg"
	"anycall-switch/internal/rating"
)

// Plan page tabs (migration 150): overview counts and "what would this call do?".

func (a *API) planTabRoutes(mux *http.ServeMux) {
	g := a.guard
	mux.HandleFunc("GET /api/rate-plans/{id}/overview", g("plans", a.planOverview))
	mux.HandleFunc("GET /api/rate-plans/{id}/route-check", g("plans", a.planRouteCheck))
	mux.HandleFunc("GET /api/rate-plans/{id}/stir", g("plans", a.planStir)) // stir_plan.go
}

// upperState checks a jurisdiction rule's state / province code: 2–4 letters, kept upper case.
func upperState(_ context.Context, _ *http.Request, _ int64, v map[string]any) error {
	s, ok := v["state"].(string)
	if !ok {
		return nil
	}
	s = strings.ToUpper(strings.TrimSpace(s))
	if len(s) < 2 || len(s) > 4 {
		return badInput("%s", "State must be a 2-letter code such as CA, NY or ON")
	}
	for _, c := range s {
		if c < 'A' || c > 'Z' {
			return badInput("%s", "State must be letters only, such as CA, NY or ON")
		}
	}
	v["state"] = s
	return nil
}

func (a *API) planOverview(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	ctx := r.Context()
	var name string
	var annex sql.NullString
	if err := a.DB.QueryRowContext(ctx, `SELECT p.name, (SELECT x.name FROM surcharge_annexes x WHERE x.id=p.surcharge_annex_id)
		FROM rate_plans p WHERE p.id=?`, id).Scan(&name, &annex); err != nil {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	count := func(q string, args ...any) int64 {
		var n int64
		a.DB.QueryRowContext(ctx, q, args...).Scan(&n)
		return n
	}
	out := map[string]any{
		"customers":       count(`SELECT COUNT(*) FROM customers WHERE rate_plan_id=?`, id),
		"prices":          count(`SELECT COUNT(*) FROM rates WHERE plan_id=? AND status='active'`, id),
		"cid_routes":      count(`SELECT COUNT(*) FROM plan_routes WHERE plan_id=? AND match_on='callerid' AND status='active'`, id),
		"prefix_routes":   count(`SELECT COUNT(*) FROM plan_routes WHERE plan_id=? AND match_on='dialled' AND status='active'`, id),
		"price_routes":    count(`SELECT COUNT(*) FROM rates WHERE plan_id=? AND status='active' AND route_group_id IS NOT NULL`, id),
		"geo_rules":       count(`SELECT COUNT(*) FROM plan_geo_rules WHERE plan_id=?`, id),
		"cid_rates":       count(`SELECT COUNT(*) FROM cid_rates WHERE plan_id=? AND status='active'`, id),
		"npanxx_rates":    count(`SELECT COUNT(*) FROM npanxx_rates WHERE plan_id=? AND status='active'`, id),
		"security_rules":  count(`SELECT COUNT(*) FROM sec_policy WHERE scope='plan' AND scope_id=?`, id),
		"security_groups": count(`SELECT COUNT(*) FROM sec_group_links WHERE target='plan' AND target_id=?`, id),
		"lerg_exchanges":  count(`SELECT COUNT(*) FROM lerg`),
		"surcharge":       annex.String,
	}
	// states and provinces the LERG knows, for the jurisdiction picker
	states := []map[string]any{}
	if rows, err := a.DB.QueryContext(ctx, `SELECT UPPER(state), COALESCE(MAX(country),''), COUNT(*) FROM lerg WHERE state<>'' GROUP BY UPPER(state) ORDER BY 1`); err == nil {
		for rows.Next() {
			var st, country string
			var n int64
			if rows.Scan(&st, &country, &n) == nil {
				states = append(states, map[string]any{"state": st, "country": country, "exchanges": n})
			}
		}
		rows.Close()
	}
	out["lerg_states"] = states
	ok(w, out)
}

// planRouteCheck answers "what would a call to this number do on this plan?" without placing it.
func (a *API) planRouteCheck(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	ctx := r.Context()
	q := r.URL.Query()
	dst := digitsOnly(q.Get("dst"))
	cli := q.Get("cli")
	if dst == "" {
		fail(w, http.StatusBadRequest, "Enter the number to call.")
		return
	}
	var planGroup sql.NullInt64
	if err := a.DB.QueryRowContext(ctx, `SELECT route_group_id FROM rate_plans WHERE id=?`, id).Scan(&planGroup); err != nil {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	out := map[string]any{"dst": dst, "cli": lerg.CallerIDDigits(cli)}
	steps := []string{}

	geo, err := lerg.GeoCheck(ctx, a.DB, id, dst)
	if err != nil {
		serverError(w, err)
		return
	}
	out["state"] = geo.State
	if geo.Checked {
		steps = append(steps, "Jurisdiction: "+geo.Why+".")
	}
	if geo.Blocked {
		out["result"] = "blocked"
		out["steps"] = steps
		ok(w, out)
		return
	}

	// price: the longest active prefix on the plan
	pre := rating.Prefixes(dst)
	ph := strings.TrimSuffix(strings.Repeat("?,", len(pre)), ",")
	args := []any{id}
	for _, p := range pre {
		args = append(args, p)
	}
	var prefix, desc string
	var rate float64
	var priceGroup sql.NullInt64
	err = a.DB.QueryRowContext(ctx, `SELECT prefix, description, rate, route_group_id FROM rates
		WHERE plan_id=? AND status='active' AND prefix IN (`+ph+`) ORDER BY LENGTH(prefix) DESC LIMIT 1`, args...).
		Scan(&prefix, &desc, &rate, &priceGroup)
	if err == sql.ErrNoRows {
		steps = append(steps, "No price on this plan for "+dst+", so the call is refused.")
		out["result"] = "no_price"
		out["steps"] = steps
		ok(w, out)
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	out["price"] = map[string]any{"prefix": prefix, "description": desc, "rate": rate}
	steps = append(steps, "Priced by prefix "+prefix+" ("+strings.TrimSpace(desc)+").")

	group := sql.NullInt64{}
	rt, matched, err := lerg.PlanRoute(ctx, a.DB, id, cli, dst)
	if err != nil {
		serverError(w, err)
		return
	}
	switch {
	case matched:
		group = sql.NullInt64{Int64: rt.GroupID, Valid: true}
		steps = append(steps, "Matched the plan's "+rt.Why+".")
		out["rule"] = map[string]any{"match_on": rt.MatchOn, "prefix": rt.Prefix}
	case priceGroup.Valid:
		group = priceGroup
		steps = append(steps, "No routing rule matched; the price "+prefix+" has its own route group.")
	default:
		group = planGroup
		steps = append(steps, "No routing rule matched; the plan's route group is used.")
	}
	if !group.Valid {
		steps = append(steps, "The plan has no route group, so the call cannot route.")
		out["result"] = "no_route"
		out["steps"] = steps
		ok(w, out)
		return
	}
	var gname, mode string
	a.DB.QueryRowContext(ctx, `SELECT name, mode FROM route_groups WHERE id=?`, group.Int64).Scan(&gname, &mode)
	out["route_group"] = map[string]any{"id": group.Int64, "name": gname, "mode": mode}
	carriers := []map[string]any{}
	if rows, err := a.DB.QueryContext(ctx, `SELECT c.id, c.name, c.status FROM route_group_carriers rc JOIN carriers c ON c.id=rc.carrier_id
		WHERE rc.route_group_id=? ORDER BY rc.priority, c.id`, group.Int64); err == nil {
		for rows.Next() {
			var cid int64
			var cname, st string
			if rows.Scan(&cid, &cname, &st) == nil {
				carriers = append(carriers, map[string]any{"id": cid, "name": cname, "status": st})
			}
		}
		rows.Close()
	}
	out["carriers"] = carriers
	out["result"] = "routes"
	out["steps"] = steps
	ok(w, out)
}
