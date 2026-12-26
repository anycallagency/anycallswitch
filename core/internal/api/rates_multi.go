package api

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
)

// Multi-value list filters (round 3 contract): a filter param may be "v1,v2" and the list then matches ANY of the
// values, like SQL IN. One value works as before; an empty value means every row. Each value is checked; an unknown
// value, or more than 200 of them, is refused with 400 and a plain message. Shared by the rates, security and STIR lists.

const rsMultiCap = 200

// rsCheck validates one value and returns what to bind (a normalised string or an int64). When the value is
// unknown it returns false, and may return a hint string (what is allowed) for the refusal.
type rsCheck func(string) (any, bool)

// rsMulti reads the comma-separated filter `name`. what names the filter in the refusal ("status", "plan").
// It returns nil when the filter is off. ok=false means the 400 has been written.
func rsMulti(w http.ResponseWriter, r *http.Request, name, what string, check rsCheck) (vals []any, ok bool) {
	raw := strings.TrimSpace(strings.Join(r.URL.Query()[name], ",")) // ?x=a,b and ?x=a&x=b both work
	if raw == "" {
		return nil, true
	}
	var list []string
	seen := map[string]bool{}
	for _, one := range strings.Split(raw, ",") {
		if one = strings.TrimSpace(one); one != "" && !seen[one] {
			seen[one] = true
			list = append(list, one)
		}
	}
	if len(list) > rsMultiCap {
		fail(w, http.StatusBadRequest, "Choose at most 200 values for "+what+".")
		return nil, false
	}
	for _, one := range list {
		v, good := check(one)
		if !good {
			msg := "Unknown " + what + ": " + trimTo(one, 40) + "."
			if hint, isHint := v.(string); isHint && hint != "" {
				msg += " " + hint
			}
			fail(w, http.StatusBadRequest, msg)
			return nil, false
		}
		vals = append(vals, v)
	}
	return vals, true
}

// rsEnum accepts only the listed values (case as written).
func rsEnum(allowed ...string) rsCheck {
	return func(s string) (any, bool) {
		for _, a := range allowed {
			if s == a {
				return s, true
			}
		}
		return "Use one or more of: " + strings.Join(allowed, ", ") + ".", false
	}
}

// rsID accepts a positive whole number.
func rsID(s string) (any, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return "Use whole numbers (ids).", false
	}
	return n, true
}

// rsIDOr accepts a positive id or one of the named words (for example "none" for "not set").
func rsIDOr(words ...string) rsCheck {
	return func(s string) (any, bool) {
		for _, w := range words {
			if s == w {
				return s, true
			}
		}
		if v, ok := rsID(s); ok {
			return v, true
		}
		return "Use ids or " + strings.Join(words, ", ") + ".", false
	}
}

// rsIn is "col IN (?,?,…)" for vals (callers append vals to their args).
func rsIn(col string, vals []any) string {
	return col + " IN (" + strings.TrimSuffix(strings.Repeat("?,", len(vals)), ",") + ")"
}

// rsSplit takes the named words out of vals: ids keeps the rest, has reports which words were present.
func rsSplit(vals []any, words ...string) (ids []any, has map[string]bool) {
	has = map[string]bool{}
	for _, v := range vals {
		s, isStr := v.(string)
		named := false
		if isStr {
			for _, w := range words {
				if s == w {
					has[w], named = true, true
				}
			}
		}
		if !named {
			ids = append(ids, v)
		}
	}
	return ids, has
}

// rsInOrNull is "(col IN (…) OR col IS NULL)" when "none" is among vals, else rsIn. args are the ids to bind.
func rsInOrNull(col string, vals []any) (clause string, args []any) {
	ids, has := rsSplit(vals, "none")
	var or []string
	if len(ids) > 0 {
		or = append(or, rsIn(col, ids))
	}
	if has["none"] {
		or = append(or, col+" IS NULL")
	}
	return "(" + strings.Join(or, " OR ") + ")", ids
}

// rsHas reports whether a string value is among vals (an empty vals is "every value").
func rsHas(vals []any, s string) bool {
	if len(vals) == 0 {
		return true
	}
	for _, v := range vals {
		if v == s {
			return true
		}
	}
	return false
}

// rsChips reads a facet param whose values each stand for a fixed SQL condition (no bound args). Each map is one
// dimension (for example enforced/inactive, and grouped/global): values of one dimension join with OR, dimensions
// with AND, so "enforced,grouped" is enforced AND grouped while "grouped,global" is either. "" when the facet is off.
// ok=false means the 400 has been written.
func rsChips(w http.ResponseWriter, r *http.Request, name, what string, dims ...map[string]string) (string, bool) {
	dimOf := func(v string) int {
		for i, d := range dims {
			if _, known := d[v]; known {
				return i
			}
		}
		return -1
	}
	var known []string
	for _, d := range dims {
		for k := range d {
			known = append(known, k)
		}
	}
	sort.Strings(known)
	vals, ok := rsMulti(w, r, name, what, func(s string) (any, bool) {
		if dimOf(s) >= 0 {
			return s, true
		}
		return "Use one or more of: " + strings.Join(known, ", ") + ".", false
	})
	if !ok || len(vals) == 0 {
		return "", ok
	}
	ors := make([][]string, len(dims))
	for _, v := range vals {
		i := dimOf(v.(string))
		ors[i] = append(ors[i], "("+dims[i][v.(string)]+")")
	}
	var and []string
	for _, o := range ors {
		if len(o) > 0 {
			and = append(and, "("+strings.Join(o, " OR ")+")")
		}
	}
	return "(" + strings.Join(and, " AND ") + ")", true
}
