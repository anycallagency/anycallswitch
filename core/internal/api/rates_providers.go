package api

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"anycall-switch/internal/clock"
	"anycall-switch/internal/money"
)

// rtProvidersView lists providers with their trunks and this month's call cost.
func (a *API) rtProvidersView(w http.ResponseWriter, r *http.Request) {
	if rtNoPrices(w, r) {
		return
	}
	ctx := r.Context()
	q := r.URL.Query()
	where := []string{"1=1"}
	var args []any
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		where, args = append(where, "(p.name LIKE ? OR p.account_ref LIKE ? OR p.noc_email LIKE ?)"), append(args, "%"+s+"%", "%"+s+"%", "%"+s+"%")
	}
	rows, err := rtRows(ctx, a.DB, map[string]bool{"trunks": true, "calls": true, "entries": true, "rated_trunks": true},
		`SELECT p.id, p.name, p.currency, p.balance, p.balance_updated_at, p.account_ref, p.noc_email, p.noc_phone, p.notes, p.status, p.created_at,
		(SELECT COUNT(*) FROM carriers c WHERE c.provider_id=p.id) AS trunks,
		(SELECT GROUP_CONCAT(c.name ORDER BY c.name SEPARATOR ', ') FROM carriers c WHERE c.provider_id=p.id) AS trunk_names,
		(SELECT COUNT(DISTINCT cr.carrier_id) FROM carrier_rates cr JOIN carriers c ON c.id=cr.carrier_id WHERE c.provider_id=p.id) AS rated_trunks,
		(SELECT COUNT(*) FROM provider_refills f WHERE f.provider_id=p.id) AS entries
		FROM providers p WHERE `+strings.Join(where, " AND ")+` ORDER BY p.name`, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	// this month's usage per provider, one grouped query over the cdr index on (carrier_id, started_at)
	usage := map[int64][2]string{}
	if u, err := rtRows(ctx, a.DB, map[string]bool{"provider_id": true, "calls": true},
		`SELECT c.provider_id, COUNT(*) AS calls, COALESCE(SUM(d.cost),0) AS cost FROM cdrs d JOIN carriers c ON c.id=d.carrier_id
		WHERE c.provider_id IS NOT NULL AND d.started_at >= `+clock.SQLMonthStart()+` GROUP BY c.provider_id`); err == nil {
		for _, x := range u {
			usage[x["provider_id"].(int64)] = [2]string{fmt.Sprint(x["calls"]), x["cost"].(string)}
		}
	}
	var total money.Micro
	stats := map[string]int{"providers": len(rows)}
	for _, row := range rows {
		id := row["id"].(int64)
		u := usage[id]
		if u[0] == "" {
			u = [2]string{"0", "0.000000"}
		}
		row["calls"], row["usage"] = u[0], u[1]
		b, _ := money.Parse(row["balance"].(string))
		used, _ := money.Parse(u[1])
		row["remaining"] = (b - used).String()
		total += b
		if row["status"] == "disabled" {
			stats["disabled"]++
		}
		if b < 0 {
			stats["negative"]++
		}
		if row["trunks"].(int64) == 0 {
			stats["no_trunks"]++
		}
		stats["trunks_assigned"] += int(row["trunks"].(int64))
	}
	var unassigned int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM carriers WHERE provider_id IS NULL`).Scan(&unassigned)
	stats["unassigned"] = unassigned
	stats["active"] = len(rows) - stats["disabled"]
	var priced int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(DISTINCT cr.carrier_id) FROM carrier_rates cr JOIN carriers c ON c.id=cr.carrier_id`).Scan(&priced)
	stats["services"] = priced
	trunks, err := rtRows(ctx, a.DB, map[string]bool{"provider_id": true}, `SELECT id, name, provider_id, status FROM carriers ORDER BY name`)
	if err != nil {
		serverError(w, err)
		return
	}
	// chips: negative balance / no trunks narrow the list after the counts are taken over all rows
	shown := rows
	stF, okS := rsMulti(w, r, "status", "status", rsEnum("active", "disabled"))
	chipF, okC := rsMulti(w, r, "filter", "filter", rsEnum("negative", "no_trunks"))
	if !okS || !okC {
		return
	}
	if len(stF) > 0 {
		shown = nil
		for _, row := range rows {
			if s, _ := row["status"].(string); rsHas(stF, s) {
				shown = append(shown, row)
			}
		}
	}
	if len(chipF) > 0 { // negative balance / no trunks: a row shows when it meets ANY chosen condition
		kept := []map[string]any{}
		for _, row := range shown {
			b, _ := money.Parse(row["balance"].(string))
			if (rsHas(chipF, "negative") && b < 0) || (rsHas(chipF, "no_trunks") && row["trunks"].(int64) == 0) {
				kept = append(kept, row)
			}
		}
		shown = kept
	}
	if shown == nil {
		shown = []map[string]any{}
	}
	ok(w, map[string]any{"rows": shown, "total": len(shown), "stats": stats, "total_balance": total.String(), "trunks": trunks})
}

// rtProviderRefill records money paid to a provider (credit) or a correction (adjust).
func (a *API) rtProviderRefill(w http.ResponseWriter, r *http.Request) {
	if rtNoPrices(w, r) {
		return
	}
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var in struct{ Kind, Amount, Reference, Reason, Note string }
	if !readJSON(w, r, &in) {
		return
	}
	amt, err := money.Parse(in.Amount)
	if err != nil || amt == 0 {
		fail(w, http.StatusBadRequest, "Enter an amount like 500 or -20.")
		return
	}
	in.Reference, in.Reason = strings.TrimSpace(in.Reference), strings.TrimSpace(in.Reason)
	switch in.Kind {
	case "credit":
		if amt < 0 {
			fail(w, http.StatusBadRequest, "A credit is money paid to the provider, so it must be positive. Use Adjust for a correction.")
			return
		}
	case "adjust":
		if in.Reason == "" {
			fail(w, http.StatusBadRequest, "An adjustment needs a reason: it is the only record of why the figure moved.")
			return
		}
	default:
		fail(w, http.StatusBadRequest, "Choose credit or adjust.")
		return
	}
	if in.Reference == "" {
		fail(w, http.StatusBadRequest, "Enter the wire or invoice reference this corresponds to.")
		return
	}
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	key, done := a.idemClaim(w, r, tx, idemPrint("provider", id, amt, in.Kind, in.Reference, in.Reason, in.Note))
	if done {
		return
	}
	var balRaw string
	if err := tx.QueryRowContext(r.Context(), `SELECT balance FROM providers WHERE id=? FOR UPDATE`, id).Scan(&balRaw); err != nil {
		fail(w, http.StatusNotFound, "Provider not found.")
		return
	}
	bal, _ := money.Parse(balRaw)
	after := bal + amt
	if _, err := tx.ExecContext(r.Context(), `UPDATE providers SET balance=?, balance_updated_at=NOW() WHERE id=?`, after.String(), id); err != nil {
		serverError(w, err)
		return
	}
	if _, err := tx.ExecContext(r.Context(), `INSERT INTO provider_refills (provider_id, kind, amount, balance_after, reference, reason, note, created_by) VALUES (?,?,?,?,?,?,?,?)`,
		id, in.Kind, amt.String(), after.String(), trimTo(in.Reference, 80), trimTo(in.Reason, 255), trimTo(strings.TrimSpace(in.Note), 255), currentUser(r).Username); err != nil {
		serverError(w, err)
		return
	}
	answer := map[string]string{"balance": after.String()}
	if err := idemStore(r.Context(), tx, key, answer); err != nil {
		serverError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, currentUser(r), "provider_"+in.Kind, fmt.Sprintf("providers #%d", id), amt.String()+" ref "+trimTo(in.Reference, 80))
	ok(w, answer)
}

// rtProviderEntries is the provider's account: refills and adjustments, plus this month's call costs.
func (a *API) rtProviderEntries(w http.ResponseWriter, r *http.Request) {
	if rtNoPrices(w, r) {
		return
	}
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	ctx := r.Context()
	limit := clampInt(r.URL.Query().Get("limit"), 200, 1, 1000)
	refills, err := rtRows(ctx, a.DB, nil, `SELECT id, kind AS type, created_at AS at, amount, balance_after, reference, reason, note, created_by
		FROM provider_refills WHERE provider_id=? ORDER BY id DESC LIMIT ?`, id, limit)
	if err != nil {
		serverError(w, err)
		return
	}
	calls, err := rtRows(ctx, a.DB, map[string]bool{"billsec": true}, `SELECT d.id, 'call' AS type, d.started_at AS at, d.uniqueid, c.name AS trunk, d.dst, d.prefix,
		d.buy_rate, d.billsec, d.cost FROM cdrs d JOIN carriers c ON c.id=d.carrier_id
		WHERE c.provider_id=? AND d.started_at >= `+clock.SQLMonthStart()+` AND d.cost > 0 ORDER BY d.started_at DESC LIMIT ?`, id, limit)
	if err != nil {
		serverError(w, err)
		return
	}
	all := append(refills, calls...)
	sort.SliceStable(all, func(i, j int) bool { return fmt.Sprint(all[i]["at"]) > fmt.Sprint(all[j]["at"]) })
	if len(all) > limit {
		all = all[:limit]
	}
	var usage money.Micro
	for _, c := range calls {
		m, _ := money.Parse(c["cost"].(string))
		usage += m
	}
	ok(w, map[string]any{"rows": all, "usage_shown": usage.String(), "calls_shown": len(calls)})
}

// rtProviderTrunks assigns trunks to a provider (provider_id null: unassign).
func (a *API) rtProviderTrunks(w http.ResponseWriter, r *http.Request) {
	if rtNoPrices(w, r) {
		return
	}
	var in struct {
		ProviderID *int64  `json:"provider_id"`
		CarrierIDs []int64 `json:"carrier_ids"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.CarrierIDs) == 0 || len(in.CarrierIDs) > 500 {
		fail(w, http.StatusBadRequest, "Choose one or more trunks.")
		return
	}
	var prov any
	detail := "unassigned"
	if in.ProviderID != nil && *in.ProviderID > 0 {
		var x int
		if a.DB.QueryRowContext(r.Context(), `SELECT 1 FROM providers WHERE id=?`, *in.ProviderID).Scan(&x) != nil {
			fail(w, http.StatusNotFound, "Provider not found.")
			return
		}
		prov, detail = *in.ProviderID, fmt.Sprintf("provider #%d", *in.ProviderID)
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(in.CarrierIDs)), ",")
	args := []any{prov}
	for _, id := range in.CarrierIDs {
		args = append(args, id)
	}
	res, err := a.DB.ExecContext(r.Context(), `UPDATE carriers SET provider_id=? WHERE id IN (`+ph+`)`, args...)
	if err != nil {
		dbError(w, err)
		return
	}
	n, _ := res.RowsAffected()
	a.audit(r, currentUser(r), "provider_trunks", fmt.Sprintf("%d trunks", len(in.CarrierIDs)), detail)
	ok(w, map[string]int64{"changed": n})
}

// rtProviderRatesView lists buy prices per trunk with provider names.
func (a *API) rtProviderRatesView(w http.ResponseWriter, r *http.Request) {
	if rtNoPrices(w, r) {
		return
	}
	ctx := r.Context()
	q := r.URL.Query()
	pg := rtPaging(r, 50)
	where := []string{"1=1"}
	var args []any
	provs, okP := rsMulti(w, r, "provider_id", "provider", rsIDOr("none"))
	trunkF, okT := rsMulti(w, r, "carrier_id", "trunk", rsID)
	if !okP || !okT {
		return
	}
	if len(provs) > 0 {
		c, ids := rsInOrNull("c.provider_id", provs)
		where, args = append(where, c), append(args, ids...)
	}
	if len(trunkF) > 0 {
		where, args = append(where, rsIn("cr.carrier_id", trunkF)), append(args, trunkF...)
	}
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		where, args = append(where, "(cr.prefix LIKE ? OR cr.description LIKE ?)"), append(args, s+"%", "%"+s+"%")
	}
	w2 := strings.Join(where, " AND ")
	var total, trunks int
	var minRate, maxRate string
	if err := a.DB.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(DISTINCT cr.carrier_id), COALESCE(MIN(cr.rate),0), COALESCE(MAX(cr.rate),0)
		FROM carrier_rates cr JOIN carriers c ON c.id=cr.carrier_id WHERE `+w2, args...).Scan(&total, &trunks, &minRate, &maxRate); err != nil {
		serverError(w, err)
		return
	}
	rows, err := rtRows(ctx, a.DB, map[string]bool{"carrier_id": true, "provider_id": true, "increment": true, "min_seconds": true},
		`SELECT cr.id, cr.carrier_id, c.name AS trunk, c.provider_id, p.name AS provider, c.status AS trunk_status, cr.prefix, cr.description, cr.rate,
		cr.increment, cr.min_seconds FROM carrier_rates cr JOIN carriers c ON c.id=cr.carrier_id LEFT JOIN providers p ON p.id=c.provider_id
		WHERE `+w2+` ORDER BY p.name, c.name, cr.prefix LIMIT ? OFFSET ?`, append(args, pg.limit, pg.offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows, "total": total, "stats": map[string]any{"rates": total, "trunks": trunks, "min": minRate, "max": maxRate}})
}
