// Package lerg holds the rates module's pricing rules and background imports:
// NANP exchange data (LERG), US jurisdiction, NPA-NXX rates, surcharges.
package lerg

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"anycall-switch/internal/clock"
	"anycall-switch/internal/money"
	"anycall-switch/internal/rating"
	"anycall-switch/internal/store"
)

// Jurisdictions.
const (
	Intra = "intra"
	Inter = "inter"
	Indet = "indeterminate"
)

// Settings the rates module reads (saved through the Settings screen).
const (
	// "1": a call between two NANP countries (US to Canada) is priced interstate. "0" (default): indeterminate.
	SetCrossCountryInter = "jurisdiction_cross_country_inter"
	// "1": a call whose origin cannot be placed is priced interstate. "0" (default): the indeterminate price.
	SetUnresolvedInter = "jurisdiction_unresolved_inter"
)

// Place is where an NPA-NXX is, from the lerg table.
type Place struct {
	NPA        string `json:"npa"`
	NXX        string `json:"nxx"`
	State      string `json:"state"`
	Country    string `json:"country"`
	RateCenter string `json:"rate_center"`
	Found      bool   `json:"found"`
}

func digits(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// DestNANP splits a called number in 1NPANXXXXXX form. Only the full 11 digits count:
// a 10-digit called number may be a national number of another country.
func DestNANP(num string) (npa, nxx string, ok bool) {
	d := digits(num)
	if len(d) != 11 || d[0] != '1' || d[1] < '2' || d[4] < '2' {
		return "", "", false
	}
	return d[1:4], d[4:7], true
}

// OriginNANP splits a caller ID; 10 digits are taken as NANP (caller IDs often lack the 1).
func OriginNANP(num string) (npa, nxx string, ok bool) {
	d := digits(num)
	if len(d) == 10 {
		d = "1" + d
	}
	return DestNANP(d)
}

// ---------------------------------------------------------------- caches

type cache struct {
	mu     sync.Mutex
	at     time.Time
	set    map[string]string
	npanxx bool // any active NPA-NXX rate
	jur    bool // any prefix rate with jurisdiction prices
	surch  bool // any plan bound to an active annexe with active rules
	cid    bool // any active caller-ID rate
}

var cc cache

var gen atomic.Int64

// Generation changes every time Invalidate runs, so other caches built from rates tables can tell they are stale.
func Generation() int64 { return gen.Load() }

// Invalidate makes the next call re-read settings and feature flags. Call it after any write
// to the rates module's tables.
func Invalidate() {
	gen.Add(1)
	cc.mu.Lock()
	cc.at = time.Time{}
	cc.mu.Unlock()
}

type flags struct {
	set                     map[string]string
	npanxx, jur, surch, cid bool
}

func load(ctx context.Context, db store.Querier) flags {
	cc.mu.Lock()
	defer cc.mu.Unlock()
	if time.Since(cc.at) < time.Minute && cc.set != nil {
		return flags{cc.set, cc.npanxx, cc.jur, cc.surch, cc.cid}
	}
	set := map[string]string{}
	if rows, err := db.QueryContext(ctx, `SELECT k, v FROM settings WHERE k IN (?,?)`, SetCrossCountryInter, SetUnresolvedInter); err == nil {
		for rows.Next() {
			var k, v string
			if rows.Scan(&k, &v) == nil {
				set[k] = v
			}
		}
		rows.Close()
	}
	var n int
	cc.npanxx = db.QueryRowContext(ctx, `SELECT 1 FROM npanxx_rates WHERE status='active' LIMIT 1`).Scan(&n) == nil
	cc.jur = db.QueryRowContext(ctx, `SELECT 1 FROM rates WHERE rate_inter>0 OR rate_intra>0 OR rate_indet>0 LIMIT 1`).Scan(&n) == nil
	cc.surch = db.QueryRowContext(ctx, `SELECT 1 FROM rate_plans p JOIN surcharge_annexes a ON a.id=p.surcharge_annex_id AND a.status='active'
		JOIN surcharges s ON s.annex_id=a.id AND s.status='active' JOIN surcharge_versions v ON v.id=s.version_id AND v.state='published' LIMIT 1`).Scan(&n) == nil
	cc.cid = db.QueryRowContext(ctx, `SELECT 1 FROM cid_rates c JOIN rate_cid_groups g ON g.id=c.group_id AND g.status='active' WHERE c.status='active' LIMIT 1`).Scan(&n) == nil
	cc.set, cc.at = set, time.Now()
	return flags{set, cc.npanxx, cc.jur, cc.surch, cc.cid}
}

// ---------------------------------------------------------------- jurisdiction

// Lookup finds places for NPA-NXX pairs with one query on the (npa,nxx) key.
func Lookup(ctx context.Context, db store.Querier, pairs ...[2]string) (map[[2]string]Place, error) {
	out := map[[2]string]Place{}
	if len(pairs) == 0 {
		return out, nil
	}
	ph := make([]string, 0, len(pairs))
	args := make([]any, 0, 2*len(pairs))
	for _, p := range pairs {
		ph = append(ph, "(?,?)")
		args = append(args, p[0], p[1])
	}
	rows, err := db.QueryContext(ctx, `SELECT npa, nxx, state, COALESCE(country,''), rate_center FROM lerg WHERE (npa,nxx) IN (`+strings.Join(ph, ",")+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p Place
		if err := rows.Scan(&p.NPA, &p.NXX, &p.State, &p.Country, &p.RateCenter); err != nil {
			return nil, err
		}
		p.Found = true
		out[[2]string{p.NPA, p.NXX}] = p
	}
	return out, rows.Err()
}

// Resolution explains a jurisdiction decision.
type Resolution struct {
	Jurisdiction string `json:"jurisdiction"`
	Origin       Place  `json:"origin"`
	Dest         Place  `json:"dest"`
	Why          string `json:"why"`
}

// Resolve decides intra / inter / indeterminate for a NANP called number.
// ok is false when the called number is not a NANP number (no jurisdiction applies).
func Resolve(ctx context.Context, db store.Querier, src, dst string) (Resolution, bool, error) {
	f := load(ctx, db)
	return resolve(ctx, db, f, src, dst)
}

func resolve(ctx context.Context, db store.Querier, f flags, src, dst string) (Resolution, bool, error) {
	var r Resolution
	dnpa, dnxx, ok := DestNANP(dst)
	if !ok {
		return r, false, nil
	}
	onpa, onxx, ook := OriginNANP(src)
	pairs := [][2]string{{dnpa, dnxx}}
	if ook {
		pairs = append(pairs, [2]string{onpa, onxx})
	}
	m, err := Lookup(ctx, db, pairs...)
	if err != nil {
		return r, true, err
	}
	r.Dest = m[[2]string{dnpa, dnxx}]
	r.Dest.NPA, r.Dest.NXX = dnpa, dnxx
	if ook {
		r.Origin = m[[2]string{onpa, onxx}]
		r.Origin.NPA, r.Origin.NXX = onpa, onxx
	}
	unresolved := func(why string) (Resolution, bool, error) {
		r.Jurisdiction, r.Why = Indet, why
		if f.set[SetUnresolvedInter] == "1" {
			r.Jurisdiction, r.Why = Inter, why+" Priced interstate (setting)."
		}
		return r, true, nil
	}
	switch {
	case !r.Dest.Found:
		return unresolved("The called NPA-NXX is not in the jurisdiction data.")
	case r.Dest.Country == "":
		return unresolved("The called NPA-NXX has no country.")
	case !ook:
		return unresolved("The caller ID is not a North American number.")
	case !r.Origin.Found:
		return unresolved("The caller's NPA-NXX is not in the jurisdiction data.")
	case r.Origin.Country == "":
		return unresolved("The caller's NPA-NXX has no country.")
	case r.Origin.Country != r.Dest.Country:
		if f.set[SetCrossCountryInter] == "1" {
			r.Jurisdiction, r.Why = Inter, "Caller and called number are in different countries; priced interstate (setting)."
			return r, true, nil
		}
		r.Jurisdiction, r.Why = Indet, "Caller and called number are in different countries."
		return r, true, nil
	case r.Origin.State == r.Dest.State:
		r.Jurisdiction, r.Why = Intra, "Caller and called number are in the same state."
	default:
		r.Jurisdiction, r.Why = Inter, "Caller and called number are in different states."
	}
	return r, true, nil
}

// Pick chooses the price for a jurisdiction. 0 means not set; base is the fallback.
func Pick(jur string, inter, intra, indet, base money.Micro) money.Micro {
	first := func(v ...money.Micro) money.Micro {
		for _, x := range v {
			if x > 0 {
				return x
			}
		}
		return base
	}
	switch jur {
	case Intra:
		return first(intra, inter)
	case Inter:
		return first(inter)
	default:
		return first(indet, max(inter, intra))
	}
}

// ---------------------------------------------------------------- pricing

// Applied is one surcharge rule that changed the price.
type Applied struct {
	ID     int64       `json:"id"`
	Name   string      `json:"name"`
	Kind   string      `json:"kind"`
	Mode   string      `json:"mode"`
	Amount money.Micro `json:"-"`
	Added  string      `json:"added"`
}

// Trace explains how Adjust priced a call.
type Trace struct {
	Method       string      `json:"method"` // prefix | npanxx | customer
	Resolution   *Resolution `json:"resolution,omitempty"`
	BaseRate     string      `json:"base_rate"`
	Rate         string      `json:"rate"`
	ConnectFee   string      `json:"connect_fee"`
	Prefix       string      `json:"prefix"`
	Description  string      `json:"description"`
	Annex        string      `json:"annex,omitempty"`
	Surcharges   []Applied   `json:"surcharges"`
	Notes        []string    `json:"notes"`
	Jurisdiction string      `json:"jurisdiction"`
	CidGroup     string      `json:"cid_group,omitempty"`
}

// In is what Adjust needs to know about a call.
type In struct {
	PlanID     int64 // the plan that priced the call (0: none)
	CustomerID int64
	Src, Dst   string
	Sell       rating.Rate
}

// Adjust applies NPA-NXX rates, jurisdiction prices and surcharges to a sell rate.
// On any database error it returns the rate it was given.
func Adjust(ctx context.Context, db store.Querier, in In) (rating.Rate, Trace, error) {
	f := load(ctx, db)
	out := in.Sell
	tr := Trace{Method: "prefix", BaseRate: in.Sell.RatePerMin.String(), Surcharges: []Applied{}, Notes: []string{}}
	var res *Resolution
	jurisdiction := func() (*Resolution, error) {
		if res != nil {
			return res, nil
		}
		r, ok, err := resolve(ctx, db, f, in.Src, in.Dst)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, nil
		}
		res = &r
		return res, nil
	}
	_, _, nanp := DestNANP(in.Dst)

	// a customer's own price is never replaced by plan jurisdiction pricing
	customer := false
	if in.CustomerID > 0 && nanp && (f.npanxx || f.jur) {
		var n int
		customer = db.QueryRowContext(ctx, `SELECT 1 FROM customer_rates WHERE customer_id=? AND prefix=? AND rate=? LIMIT 1`,
			in.CustomerID, in.Sell.Prefix, in.Sell.RatePerMin.String()).Scan(&n) == nil
		if customer {
			tr.Method = "customer"
			tr.Notes = append(tr.Notes, "The customer's own price applies; plan jurisdiction prices are not used.")
		}
	}

	// a caller-ID rate narrows the prefix rate: it wins when its prefix is at least as long as the one that priced the call
	cidDone := false
	if !customer && in.PlanID > 0 && f.cid && digits(in.Src) != "" {
		c, ok, err := cidRate(ctx, db, in.PlanID, in.Src, in.Dst)
		if err != nil {
			return in.Sell, tr, err
		}
		if ok && len(c.Prefix) >= len(in.Sell.Prefix) {
			out.RatePerMin, out.ConnectFee, out.Increment, out.MinSeconds, out.Prefix = c.RatePerMin, c.ConnectFee, c.Increment, c.MinSeconds, c.Prefix
			if c.Description != "" {
				out.Description = c.Description
			}
			tr.Method, tr.CidGroup, tr.BaseRate, cidDone = "callerid", c.group, c.RatePerMin.String(), true
			tr.Notes = append(tr.Notes, "The caller's number is in the caller-ID group "+c.group+", so its rate applies.")
		}
	}

	if !customer && !cidDone && in.PlanID > 0 && nanp {
		npa, nxx, _ := DestNANP(in.Dst)
		done := false
		if f.npanxx {
			var desc, inter, intra, indet, fee string
			var inc, minSec int
			err := db.QueryRowContext(ctx, `SELECT description, rate_inter, rate_intra, rate_indet, connect_fee, increment, min_seconds
				FROM npanxx_rates WHERE plan_id=? AND npa=? AND nxx=? AND status='active'`, in.PlanID, npa, nxx).
				Scan(&desc, &inter, &intra, &indet, &fee, &inc, &minSec)
			if err != nil && err != sql.ErrNoRows {
				return in.Sell, tr, err
			}
			if err == nil {
				r, err := jurisdiction()
				if err != nil {
					return in.Sell, tr, err
				}
				mi, ma, md, mf := mustMoney(inter), mustMoney(intra), mustMoney(indet), mustMoney(fee)
				out.RatePerMin = Pick(r.Jurisdiction, mi, ma, md, mi)
				out.ConnectFee, out.Increment, out.MinSeconds = mf, inc, minSec
				out.Prefix = "1" + npa + nxx
				if desc == "" {
					desc = "United States"
					if r.Dest.Found {
						desc = strings.TrimSpace(r.Dest.Country + " " + r.Dest.State + " " + r.Dest.RateCenter)
					}
				}
				out.Description = desc
				tr.Method = "npanxx"
				done = true
			}
		}
		if !done && f.jur {
			var inter, intra, indet string
			err := db.QueryRowContext(ctx, `SELECT rate_inter, rate_intra, rate_indet FROM rates WHERE plan_id=? AND prefix=? AND rate=? AND status='active' LIMIT 1`,
				in.PlanID, in.Sell.Prefix, in.Sell.RatePerMin.String()).Scan(&inter, &intra, &indet)
			if err != nil && err != sql.ErrNoRows {
				return in.Sell, tr, err
			}
			mi, ma, md := mustMoney(inter), mustMoney(intra), mustMoney(indet)
			if err == nil && (mi > 0 || ma > 0 || md > 0) {
				r, err := jurisdiction()
				if err != nil {
					return in.Sell, tr, err
				}
				out.RatePerMin = Pick(r.Jurisdiction, mi, ma, md, in.Sell.RatePerMin)
			}
		}
	}
	base := out.RatePerMin

	if in.PlanID > 0 && f.surch {
		var annex sql.NullInt64
		var annexName sql.NullString
		db.QueryRowContext(ctx, `SELECT a.id, a.name FROM rate_plans p JOIN surcharge_annexes a ON a.id=p.surcharge_annex_id AND a.status='active' WHERE p.id=?`, in.PlanID).
			Scan(&annex, &annexName)
		if annex.Valid {
			tr.Annex = annexName.String
			rules, err := loadRules(ctx, db, annex.Int64)
			if err != nil {
				return in.Sell, tr, err
			}
			var hits []rule
			method := tr.Method
			if method == "callerid" || method == "customer" {
				method = "prefix"
			}
			for _, ru := range rules {
				ok, err := ru.matches(in.Src, in.Dst, method, jurisdiction)
				if err != nil {
					return in.Sell, tr, err
				}
				if ok {
					hits = append(hits, ru)
				}
			}
			// an override rule applies alone: the highest priority one (rules come sorted)
			for _, ru := range hits {
				if ru.mode == "override" {
					hits = []rule{ru}
					break
				}
			}
			for _, ru := range hits {
				a := Applied{ID: ru.id, Name: ru.name, Kind: ru.kind, Mode: ru.mode, Amount: ru.amount}
				switch ru.kind {
				case "per_minute":
					out.RatePerMin += ru.amount
					a.Added = ru.amount.String() + " per minute"
				case "percent":
					add := money.Micro(int64(base) * int64(ru.amount) / 100_000_000)
					out.RatePerMin += add
					a.Added = add.String() + " per minute (" + trimZeros(ru.amount.String()) + "%)"
				case "per_call":
					out.ConnectFee += ru.amount
					a.Added = ru.amount.String() + " per call"
				}
				tr.Surcharges = append(tr.Surcharges, a)
			}
		}
	}
	if res != nil {
		tr.Resolution = res
		tr.Jurisdiction = res.Jurisdiction
	}
	tr.Rate, tr.ConnectFee, tr.Prefix, tr.Description = out.RatePerMin.String(), out.ConnectFee.String(), out.Prefix, out.Description
	return out, tr, nil
}

type cidHit struct {
	rating.Rate
	group string
}

// cidRate finds the longest caller-ID rate on the plan that reaches dst and whose group holds the caller.
func cidRate(ctx context.Context, db store.Querier, plan int64, src, dst string) (cidHit, bool, error) {
	var h cidHit
	d, s := digits(dst), digits(src)
	if d == "" || s == "" {
		return h, false, nil
	}
	srcs := rating.Prefixes(s)
	if len(s) == 10 { // a NANP caller ID without its 1
		srcs = append(srcs, rating.Prefixes("1"+s)...)
	}
	dsts := rating.Prefixes(d)
	args := []any{plan}
	for _, p := range dsts {
		args = append(args, p)
	}
	for _, p := range srcs {
		args = append(args, p)
	}
	ph := func(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }
	var rate, fee string
	err := db.QueryRowContext(ctx, `SELECT c.prefix, c.description, c.rate, c.connect_fee, c.increment, c.min_seconds, g.name
		FROM cid_rates c JOIN rate_cid_groups g ON g.id=c.group_id AND g.status='active'
		WHERE c.plan_id=? AND c.status='active' AND c.prefix IN (`+ph(len(dsts))+`)
		AND EXISTS (SELECT 1 FROM rate_cid_members m WHERE m.group_id=c.group_id AND m.prefix IN (`+ph(len(srcs))+`))
		ORDER BY LENGTH(c.prefix) DESC, c.rate LIMIT 1`, args...).Scan(&h.Prefix, &h.Description, &rate, &fee, &h.Increment, &h.MinSeconds, &h.group)
	if err == sql.ErrNoRows {
		return h, false, nil
	}
	if err != nil {
		return h, false, err
	}
	h.RatePerMin, h.ConnectFee = mustMoney(rate), mustMoney(fee)
	return h, true, nil
}

func trimZeros(s string) string {
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}

func mustMoney(s string) money.Micro {
	m, _ := money.Parse(s)
	return m
}

type rule struct {
	id                                  int64
	name, kind, mode                    string
	amount                              money.Micro
	originCC, destCC, destPrefix        string
	npa, nxx, jurisdiction, billingType string
}

func loadRules(ctx context.Context, db store.Querier, annex int64) ([]rule, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, name, kind, mode, amount, origin_cc, dest_cc, dest_prefix, npa, nxx, jurisdiction, billing_type
		FROM surcharges s WHERE s.annex_id=? AND s.status='active'
		AND s.version_id=(SELECT v.id FROM surcharge_versions v WHERE v.annex_id=s.annex_id AND v.state='published' ORDER BY v.version DESC LIMIT 1)
		AND (s.effective_from IS NULL OR s.effective_from<=`+clock.SQLToday()+`) AND (s.effective_to IS NULL OR s.effective_to>`+clock.SQLToday()+`)
		ORDER BY s.priority DESC, s.id LIMIT 2000`, annex)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []rule
	for rows.Next() {
		var r rule
		var amt string
		if err := rows.Scan(&r.id, &r.name, &r.kind, &r.mode, &amt, &r.originCC, &r.destCC, &r.destPrefix, &r.npa, &r.nxx, &r.jurisdiction, &r.billingType); err != nil {
			return nil, err
		}
		r.amount = mustMoney(amt)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (r rule) matches(src, dst, method string, jur func() (*Resolution, error)) (bool, error) {
	s, d := digits(src), digits(dst)
	if len(s) == 10 { // a NANP caller ID without its 1
		s = "1" + s
	}
	if r.originCC != "" && !strings.HasPrefix(s, r.originCC) {
		return false, nil
	}
	if r.destCC != "" && !strings.HasPrefix(d, r.destCC) {
		return false, nil
	}
	if r.destPrefix != "" && !strings.HasPrefix(d, r.destPrefix) {
		return false, nil
	}
	if r.npa != "" || r.nxx != "" {
		npa, nxx, ok := DestNANP(d)
		if !ok || (r.npa != "" && r.npa != npa) || (r.nxx != "" && r.nxx != nxx) {
			return false, nil
		}
	}
	if r.billingType != "any" {
		m := method
		if m == "customer" {
			m = "prefix"
		}
		if m != r.billingType {
			return false, nil
		}
	}
	if r.jurisdiction != "any" {
		res, err := jur()
		if err != nil {
			return false, err
		}
		if res == nil || res.Jurisdiction != r.jurisdiction {
			return false, nil
		}
	}
	return true, nil
}
