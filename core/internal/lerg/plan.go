package lerg

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"anycall-switch/internal/rating"
)

// CallerIDDigits turns a caller ID into the digits routing rules match on:
// "+1 (747) 555-0123" → "17475550123", a 10-digit North American number gets its leading 1.
func CallerIDDigits(cli string) string {
	var b strings.Builder
	for _, r := range cli {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	d = strings.TrimPrefix(d, "00")
	if len(d) == 10 && d[0] >= '2' && d[0] <= '9' {
		d = "1" + d
	}
	return d
}

// Route is the plan routing rule a call matched.
type Route struct {
	GroupID int64
	MatchOn string // "callerid" or "dialled"
	Prefix  string
	Why     string
}

// PlanRoute finds the plan's routing rule for a call: a caller-ID rule first, then a
// dialled-number rule; the longest matching prefix wins. ok=false: no rule matched.
func PlanRoute(ctx context.Context, db *sql.DB, planID int64, cli, dst string) (Route, bool, error) {
	if planID == 0 {
		return Route{}, false, nil
	}
	try := func(matchOn, num string) (Route, bool, error) {
		if num == "" {
			return Route{}, false, nil
		}
		pre := rating.Prefixes(num)
		ph := strings.TrimSuffix(strings.Repeat("?,", len(pre)), ",")
		args := []any{planID, matchOn}
		for _, p := range pre {
			args = append(args, p)
		}
		var r Route
		err := db.QueryRowContext(ctx, `SELECT route_group_id, prefix FROM plan_routes
			WHERE plan_id=? AND match_on=? AND status='active' AND prefix IN (`+ph+`) ORDER BY LENGTH(prefix) DESC LIMIT 1`, args...).
			Scan(&r.GroupID, &r.Prefix)
		if errors.Is(err, sql.ErrNoRows) {
			return Route{}, false, nil
		}
		if err != nil {
			return Route{}, false, err
		}
		r.MatchOn = matchOn
		if matchOn == "callerid" {
			r.Why = "caller ID route " + r.Prefix
		} else {
			r.Why = "prefix route " + r.Prefix
		}
		return r, true, nil
	}
	if r, ok, err := try("callerid", CallerIDDigits(cli)); ok || err != nil {
		return r, ok, err
	}
	return try("dialled", dst)
}

// GeoDecision is the plan's jurisdiction verdict for one called number.
type GeoDecision struct {
	Checked bool // the plan checks jurisdiction and the number is North American
	Blocked bool
	State   string // as the LERG gives it; "" when the exchange is not known
	Why     string
}

// GeoCheck applies the plan's state / province rules to a North American (+1) number.
func GeoCheck(ctx context.Context, db *sql.DB, planID int64, dst string) (GeoDecision, error) {
	var d GeoDecision
	if planID == 0 || len(dst) != 11 || dst[0] != '1' {
		return d, nil
	}
	var on int
	var def, unknown string
	err := db.QueryRowContext(ctx, `SELECT geo_enabled, geo_default, geo_unknown FROM rate_plans WHERE id=?`, planID).Scan(&on, &def, &unknown)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && on != 1) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	d.Checked = true
	places, err := Lookup(ctx, db, [2]string{dst[1:4], dst[4:7]})
	if err != nil {
		return d, err
	}
	p, found := places[[2]string{dst[1:4], dst[4:7]}]
	if !found || p.State == "" {
		d.Blocked = unknown == "block"
		d.Why = "the exchange " + dst[1:4] + "-" + dst[4:7] + " is not in the LERG, so its state is unknown"
		return d, nil
	}
	d.State = strings.ToUpper(p.State)
	var action string
	err = db.QueryRowContext(ctx, `SELECT action FROM plan_geo_rules WHERE plan_id=? AND state=?`, planID, d.State).Scan(&action)
	if errors.Is(err, sql.ErrNoRows) {
		d.Blocked = def == "block"
		d.Why = d.State + " has no rule, so the plan default applies"
		return d, nil
	}
	if err != nil {
		return d, err
	}
	d.Blocked = action == "block"
	d.Why = d.State + " is set to " + action + " on this plan"
	return d, nil
}
