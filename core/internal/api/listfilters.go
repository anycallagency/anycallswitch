package api

// Comma lists in list filters (round 3 contract): ?status=active,suspended&plan=3,7 matches ANY of the values,
// like SQL IN. A single value works as before. Every value is checked; an unknown one is refused with 400 and a
// plain message, and a list holds at most 200 values.

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

const maxListValues = 200

// paramError is a refusal of a filter value; the handler answers 400 with its text.
type paramError string

func (e paramError) Error() string { return string(e) }

// listValues splits ?name=v1,v2 (and repeated ?name=v1&name=v2) into trimmed, de-duplicated values.
func listValues(q url.Values, name string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, raw := range q[name] {
		for _, v := range strings.Split(raw, ",") {
			v = strings.TrimSpace(v)
			if v == "" || seen[v] {
				continue
			}
			seen[v] = true
			out = append(out, v)
			if len(out) > maxListValues {
				return nil, paramError(fmt.Sprintf("Too many values for %s: at most %d.", name, maxListValues))
			}
		}
	}
	return out, nil
}

// intValues reads a comma list of ids. Each must be a whole number.
func intValues(q url.Values, name string) ([]any, error) {
	vals, err := listValues(q, name)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(vals))
	for _, v := range vals {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			return nil, paramError(fmt.Sprintf("Unknown %s: %s. Use whole numbers separated by commas.", name, v))
		}
		out = append(out, n)
	}
	return out, nil
}

// enumValues reads a comma list where every value must be one of allowed.
func enumValues(q url.Values, name string, allowed []string) ([]string, error) {
	vals, err := listValues(q, name)
	if err != nil {
		return nil, err
	}
	for _, v := range vals {
		if !inList(v, allowed) {
			return nil, paramError(fmt.Sprintf("Unknown %s: %s. Use one or more of: %s.", name, v, strings.Join(allowed, ", ")))
		}
	}
	return vals, nil
}

func inList(v string, list []string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// inSQL is "col=?" for one value and "col IN (?,?,…)" for more.
func inSQL(col string, n int) string {
	if n == 1 {
		return col + "=?"
	}
	return col + " IN (" + strings.TrimSuffix(strings.Repeat("?,", n), ",") + ")"
}

func strArgs(vals []string) []any {
	out := make([]any, len(vals))
	for i, v := range vals {
		out[i] = v
	}
	return out
}

// badFilter answers 400 for a paramError and reports whether it did.
func badFilter(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	fail(w, http.StatusBadRequest, err.Error())
	return true
}

// filterCond builds the condition of one generic-resource filter field from its comma list.
func filterCond(f *field, vals []string) (string, []any, error) {
	col := "t." + quoteCol(f.Name)
	var args []any
	none := false
	for _, v := range vals {
		switch f.Kind {
		case kInt:
			if v == "none" {
				none = true
				continue
			}
			if _, err := strconv.ParseInt(v, 10, 64); err != nil {
				return "", nil, paramError(fmt.Sprintf("Unknown %s: %s. Use whole numbers separated by commas.", f.Name, v))
			}
		case kBool:
			if v != "0" && v != "1" {
				return "", nil, paramError(fmt.Sprintf("Unknown %s: %s. Use 0 or 1.", f.Name, v))
			}
		case kEnum:
			if !inList(v, f.Enum) {
				return "", nil, paramError(fmt.Sprintf("Unknown %s: %s. Use one or more of: %s.", f.Name, v, strings.Join(f.Enum, ", ")))
			}
		case kMoney, kDec:
			if _, err := strconv.ParseFloat(v, 64); err != nil {
				return "", nil, paramError(fmt.Sprintf("Unknown %s: %s. Use numbers separated by commas.", f.Name, v))
			}
		case kDate:
			if !reDay.MatchString(v) {
				return "", nil, paramError(fmt.Sprintf("Unknown %s: %s. Use dates like 2026-12-26.", f.Name, v))
			}
		default:
			if f.Max > 0 && len(v) > f.Max {
				return "", nil, paramError(fmt.Sprintf("Unknown %s: the value is longer than %d characters.", f.Name, f.Max))
			}
		}
		args = append(args, v)
	}
	var or []string
	if len(args) > 0 {
		or = append(or, inSQL(col, len(args)))
	}
	if none {
		or = append(or, col+" IS NULL")
	}
	if len(or) == 1 {
		return or[0], args, nil
	}
	return "(" + strings.Join(or, " OR ") + ")", args, nil
}

var reDay = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// columnEnum reads the allowed values of an ENUM column once (migrations add values over time).
var enumCache sync.Map

func (a *API) columnEnum(ctx context.Context, table, col string) []string {
	key := table + "." + col
	if v, found := enumCache.Load(key); found {
		return v.([]string)
	}
	var ct string
	if err := a.DB.QueryRowContext(ctx, `SELECT COLUMN_TYPE FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME=? AND COLUMN_NAME=?`, table, col).Scan(&ct); err != nil {
		return nil
	}
	var out []string
	for _, m := range regexp.MustCompile(`'((?:[^']|'')*)'`).FindAllStringSubmatch(ct, -1) {
		out = append(out, strings.ReplaceAll(m[1], "''", "'"))
	}
	if len(out) > 0 {
		enumCache.Store(key, out)
	}
	return out
}

// cdrStatus maps the CDR "status" filter values to conditions on d.disposition.
var cdrStatus = map[string]string{
	"answered": "d.disposition='ANSWERED'", "failed": "d.disposition<>'ANSWERED'",
	"busy": "d.disposition='BUSY'", "no_answer": "d.disposition='NO ANSWER'", "congestion": "d.disposition='CONGESTION'",
	"blocked": "d.disposition='BLOCKED'", "no_credit": "d.disposition='NO CREDIT'", "no_route": "d.disposition='NO ROUTE'",
	"on-net": "d.disposition='ON-NET'", "cancel": "d.disposition='CANCEL'",
}

// cdrIDFilters reads the comma-list filters shared by the CDR list and the summary report (table alias d).
func cdrIDFilters(q url.Values, names ...string) ([]string, []any, error) {
	var where []string
	var args []any
	for _, name := range names {
		switch name {
		case "direction":
			vals, err := enumValues(q, name, []string{"in", "out"})
			if err != nil {
				return nil, nil, err
			}
			if len(vals) == 1 { // both directions = no filter
				where, args = append(where, "d.direction=?"), append(args, vals[0])
			}
		case "status":
			vals, err := listValues(q, name)
			if err != nil {
				return nil, nil, err
			}
			var or []string
			for _, v := range vals {
				k := strings.ToLower(strings.ReplaceAll(v, " ", "_"))
				c, found := cdrStatus[k]
				if !found {
					return nil, nil, paramError(fmt.Sprintf("Unknown status: %s. Use one or more of: answered, failed, busy, no_answer, congestion, blocked, no_credit, no_route, on-net, cancel.", v))
				}
				or = append(or, c)
			}
			if len(or) > 0 {
				where = append(where, "("+strings.Join(or, " OR ")+")")
			}
		default:
			ids, err := intValues(q, name)
			if err != nil {
				return nil, nil, err
			}
			if len(ids) > 0 {
				where, args = append(where, inSQL("d."+name, len(ids))), append(args, ids...)
			}
		}
	}
	return where, args, nil
}
