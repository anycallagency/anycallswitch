package agi

import (
	"context"
	"database/sql"
	"strings"
)

// Security screening: the five lists (caller ID block/allow, calling number block, NPA-NXX allow/block),
// their groups, and the caller-ID pools. Screening runs before rating, so a refused call is never charged.
//
// Which switches apply: the customer's sec_policy row, else the plan's, else the global row, list by list.
// Which entries apply: the active groups linked to the customer, else the active groups linked to the plan, else only
// the entries that are in no group. A grouped entry never applies to a customer or plan its group is not attached to.
// Entries in a disabled group never apply, and a disabled group does not hide the plan's groups.

// screenOrder is the order the lists are checked in.
var screenOrder = []string{"callerid_block", "callerid_allow", "calling_block", "npanxx_block", "npanxx_allow"}

// ListNames are the list names used in CDR reasons; the Blocked Calls report reads them back.
var ListNames = map[string]string{
	"callerid_block": "Caller ID Blocklist",
	"callerid_allow": "Caller ID Allowlist",
	"calling_block":  "Calling Number Blocklist",
	"npanxx_block":   "NPA-NXX Blocklist",
	"npanxx_allow":   "NPA-NXX Allowlist",
}

type secSwitch struct {
	on     bool
	action string
}

type secPolicy struct {
	lists   map[string]secSwitch
	poolOn  bool
	poolID  sql.NullInt64
	planID  int64
	custID  int64
	enabled bool // any list switched on
}

type secHit struct {
	list, reason, action string
}

// loadSecPolicy merges the global, plan and customer rows.
func (e *Engine) loadSecPolicy(ctx context.Context, acc account) (secPolicy, error) {
	p := secPolicy{lists: map[string]secSwitch{}, custID: acc.custID}
	if acc.planID.Valid {
		p.planID = acc.planID.Int64
	}
	rows, err := e.DB.QueryContext(ctx, `SELECT scope, callerid_block, callerid_block_action, callerid_allow, callerid_allow_action,
			calling_block, calling_block_action, npanxx_allow, npanxx_allow_action, npanxx_block, npanxx_block_action, pool_enabled, pool_id
		FROM sec_policy WHERE (scope='global' AND scope_id=0) OR (scope='plan' AND scope_id=?) OR (scope='customer' AND scope_id=?)`,
		p.planID, acc.custID)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	type level struct {
		on     map[string]sql.NullInt64
		action map[string]sql.NullString
		poolOn sql.NullInt64
		poolID sql.NullInt64
	}
	levels := map[string]level{}
	for rows.Next() {
		var scope string
		lv := level{on: map[string]sql.NullInt64{}, action: map[string]sql.NullString{}}
		var cb, ca, nb, na, xb sql.NullInt64
		var cba, caa, nba, naa, xba sql.NullString
		if err := rows.Scan(&scope, &cb, &cba, &ca, &caa, &nb, &nba, &na, &naa, &xb, &xba, &lv.poolOn, &lv.poolID); err != nil {
			return p, err
		}
		lv.on["callerid_block"], lv.action["callerid_block"] = cb, cba
		lv.on["callerid_allow"], lv.action["callerid_allow"] = ca, caa
		lv.on["calling_block"], lv.action["calling_block"] = nb, nba
		lv.on["npanxx_allow"], lv.action["npanxx_allow"] = na, naa
		lv.on["npanxx_block"], lv.action["npanxx_block"] = xb, xba
		levels[scope] = lv
	}
	if err := rows.Err(); err != nil {
		return p, err
	}
	order := []string{"customer", "plan", "global"}
	for _, k := range screenOrder {
		sw := secSwitch{action: "reject"}
		gotOn, gotAction := false, false
		for _, sc := range order {
			lv, ok := levels[sc]
			if !ok {
				continue
			}
			if !gotOn && lv.on[k].Valid {
				sw.on, gotOn = lv.on[k].Int64 == 1, true
			}
			if !gotAction && lv.action[k].Valid && lv.action[k].String != "" {
				sw.action, gotAction = lv.action[k].String, true
			}
		}
		p.lists[k] = sw
		if sw.on {
			p.enabled = true
		}
	}
	for _, sc := range order {
		if lv, ok := levels[sc]; ok && lv.poolOn.Valid {
			p.poolOn = lv.poolOn.Int64 == 1
			p.poolID = lv.poolID
			break
		}
	}
	return p, nil
}

// digitsOnly keeps 0-9.
func digitsOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// numberForms is the number as written, with and without a leading North American 1.
func numberForms(n string) []string {
	n = digitsOnly(n)
	out := []string{n}
	if len(n) == 10 {
		out = append(out, "1"+n)
	} else if len(n) == 11 && n[0] == '1' {
		out = append(out, n[1:])
	}
	return out
}

func placeholders(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

// groupFilter limits entries to the groups the customer holds, else the groups the plan holds.
func (e *Engine) groupFilter(ctx context.Context, kind string, p secPolicy) (string, []any) {
	rows, err := e.DB.QueryContext(ctx, `SELECT l.group_id, l.target FROM sec_group_links l JOIN sec_groups g ON g.id=l.group_id
		WHERE g.kind=? AND g.status=1 AND ((l.target='customer' AND l.target_id=?) OR (l.target='plan' AND l.target_id=?))`, kind, p.custID, p.planID)
	if err != nil {
		return "", nil
	}
	defer rows.Close()
	var cust, plan []any
	for rows.Next() {
		var id int64
		var t string
		if rows.Scan(&id, &t) == nil {
			if t == "customer" {
				cust = append(cust, id)
			} else {
				plan = append(plan, id)
			}
		}
	}
	ids := cust
	if len(ids) == 0 {
		ids = plan
	}
	if len(ids) == 0 {
		return " AND e.group_id IS NULL", nil
	}
	return " AND e.group_id IN (" + placeholders(len(ids)) + ")", ids
}

const entryBase = ` FROM sec_entries e LEFT JOIN sec_groups g ON g.id=e.group_id
	WHERE e.kind=? AND e.status=1 AND (e.group_id IS NULL OR g.status=1)`

// screenCall runs the switched-on lists in order and returns the first refusal.
func (e *Engine) screenCall(ctx context.Context, acc account, p secPolicy, cli, dst string) *secHit {
	cliForms := numberForms(cli)
	num := digitsOnly(dst)
	nanp := num
	if len(nanp) == 10 {
		nanp = "1" + nanp
	}
	for _, kind := range screenOrder {
		sw := p.lists[kind]
		if !sw.on {
			continue
		}
		gsql, gargs := e.groupFilter(ctx, kind, p)
		args := append([]any{kind}, gargs...)
		var hit string
		switch kind {
		case "callerid_block", "callerid_allow":
			for _, f := range cliForms {
				args = append(args, f)
			}
			e.DB.QueryRowContext(ctx, `SELECT e.value`+entryBase+gsql+` AND e.value IN (`+placeholders(len(cliForms))+`) LIMIT 1`, args...).Scan(&hit)
			if kind == "callerid_block" && hit != "" {
				return &secHit{kind, "Caller ID " + cli + " is on the " + ListNames[kind] + ".", sw.action}
			}
			if kind == "callerid_allow" && hit == "" && !e.ownsNumber(ctx, acc.custID, cliForms) {
				return &secHit{kind, "Caller ID " + cli + " is not on the " + ListNames[kind] + ".", sw.action}
			}
		case "calling_block":
			e.DB.QueryRowContext(ctx, `SELECT e.value`+entryBase+gsql+` AND ? LIKE CONCAT(e.value,'%') ORDER BY LENGTH(e.value) DESC LIMIT 1`,
				append(args, num)...).Scan(&hit)
			if hit != "" {
				return &secHit{kind, "Number " + num + " matches prefix " + hit + " on the " + ListNames[kind] + ".", sw.action}
			}
		case "npanxx_block", "npanxx_allow":
			var cc string
			e.DB.QueryRowContext(ctx, `SELECT e.country_code, e.value`+entryBase+gsql+` AND ? LIKE CONCAT(e.country_code, e.value, '%')
				ORDER BY LENGTH(e.value) DESC LIMIT 1`, append(args, nanp)...).Scan(&cc, &hit)
			if kind == "npanxx_block" && hit != "" {
				return &secHit{kind, "Number " + num + " is in NPA-NXX " + cc + "-" + hit + " on the " + ListNames[kind] + ".", sw.action}
			}
			if kind == "npanxx_allow" && hit == "" {
				return &secHit{kind, "Number " + num + " is not in an NPA-NXX on the " + ListNames[kind] + ".", sw.action}
			}
		}
	}
	return nil
}

// ownsNumber is true when the caller ID is one of the customer's own active numbers.
func (e *Engine) ownsNumber(ctx context.Context, custID int64, forms []string) bool {
	if custID == 0 {
		return false
	}
	args := []any{custID}
	for _, f := range forms {
		args = append(args, f, "+"+f)
	}
	var n int
	e.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM dids WHERE customer_id=? AND status='active' AND number IN (`+placeholders(2*len(forms))+`)`, args...).Scan(&n)
	return n > 0
}

// randomType maps a random_* action to the pool number type ("" = either).
func randomType(action string) (string, bool) {
	switch action {
	case "random_tollfree":
		return "toll_free", true
	case "random_local":
		return "local", true
	case "random_mixed":
		return "", true
	}
	return "", false
}

// randomPoolNumber picks a number from the global Random Caller ID Pool (numbers with no named pool).
func (e *Engine) randomPoolNumber(ctx context.Context, typ string) string {
	var n string
	if typ == "" {
		e.DB.QueryRowContext(ctx, `SELECT value FROM sec_entries WHERE kind='pool' AND status=1 AND pool_id IS NULL ORDER BY RAND() LIMIT 1`).Scan(&n)
	} else {
		e.DB.QueryRowContext(ctx, `SELECT value FROM sec_entries WHERE kind='pool' AND status=1 AND pool_id IS NULL AND type=? ORDER BY RAND() LIMIT 1`, typ).Scan(&n)
	}
	return n
}

// namedPoolNumber picks a number from a named caller-ID pool; "" when the pool is disabled or empty.
func (e *Engine) namedPoolNumber(ctx context.Context, poolID int64) string {
	var n string
	e.DB.QueryRowContext(ctx, `SELECT e.value FROM sec_entries e JOIN sec_pools p ON p.id=e.pool_id
		WHERE e.kind='pool' AND e.status=1 AND p.status=1 AND e.pool_id=? ORDER BY RAND() LIMIT 1`, poolID).Scan(&n)
	return n
}

// presentedCallerID is the caller ID the engine will send before any pool substitution (same steps as route()).
func (e *Engine) presentedCallerID(ctx context.Context, acc account, src string) string {
	cli := acc.callerID
	if cli == "" {
		cli = src
	}
	if allowed := e.callerIDs(ctx, acc.custID); len(allowed) > 0 && !contains(allowed, cli) {
		cli = allowed[0]
	}
	return cli
}

// policy returns a reason when global security lists refuse the call, or "" to let it through.
// Owned by the security module.
func (e *Engine) policy(ctx context.Context, acc account, src, dst string) string {
	p, err := e.loadSecPolicy(ctx, acc)
	if err != nil {
		return "" // screening tables unreadable: the call is still rated, capped and logged
	}
	if p.enabled {
		cli := e.presentedCallerID(ctx, acc, src)
		if hit := e.screenCall(ctx, acc, p, cli, dst); hit != nil {
			typ, random := randomType(hit.action)
			if !random {
				return hit.reason
			}
			if e.randomPoolNumber(ctx, typ) == "" {
				return hit.reason + " The Random Caller ID Pool has no usable number to present instead."
			}
		}
	}
	if p.poolOn && p.poolID.Valid && e.namedPoolNumber(ctx, p.poolID.Int64) == "" {
		var name string
		e.DB.QueryRowContext(ctx, `SELECT pool_name FROM sec_pools WHERE id=?`, p.poolID.Int64).Scan(&name)
		return "Caller ID pool " + name + " has no usable number to present."
	}
	return ""
}
