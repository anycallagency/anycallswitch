package api

import (
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// Comma-separated list filters (round 3 contract, numbers / SMS / eSIM / dialer / AI lists):
// ?status=active,suspended matches ANY of the values, like SQL IN. One value works as before.
// Every value is checked; an unknown one is refused with 400 and a plain message. At most 200 values.

// mfBad is a filter refusal; its text goes to the caller as is.
type mfBad string

func (e mfBad) Error() string { return string(e) }

// mfSplit returns the values of ?name (comma lists, and repeated ?name=a&name=b): trimmed, empty ones dropped,
// duplicates removed. It is core's listValues, so the refusal text matches core's lists.
func mfSplit(qv url.Values, name string) ([]string, error) { return listValues(qv, name) }

// mfValid checks one value; hint ends the refusal ("Use one or more of: …").
type mfValid func(string) (ok bool, hint string)

// mfEnum accepts only the listed values.
func mfEnum(list ...string) mfValid {
	hint := "Use one or more of: " + strings.Join(list, ", ") + "."
	return func(v string) (bool, string) { return inList(v, list), hint }
}

// mfID accepts a positive whole number.
func mfID(v string) (bool, string) {
	n, err := strconv.ParseInt(v, 10, 64)
	return err == nil && n > 0, "Use whole numbers separated by commas."
}

// mfMaxLen accepts free text up to n characters (a country name, a voice id).
func mfMaxLen(n int) mfValid {
	return func(v string) (bool, string) { return len(v) <= n, fmt.Sprintf("At most %d characters.", n) }
}

var mfBool = mfEnum("0", "1")

func mfRefuse(param, v string, valid mfValid) error {
	_, hint := valid(v)
	return mfBad(strings.TrimSpace(fmt.Sprintf("Unknown %s: %s. %s", param, v, hint)))
}

// mfIn turns ?param=v1,v2 into "(col IN (?,?))". valid checks each value. nullTok, when set, is the value that
// means "col IS NULL" (e.g. provider_id=0 for numbers with no provider). Empty param: "" and no args.
func mfIn(qv url.Values, param, col string, valid mfValid, nullTok string) (string, []any, error) {
	vals, err := mfSplit(qv, param)
	if err != nil || len(vals) == 0 {
		return "", nil, err
	}
	var args []any
	null := false
	for _, v := range vals {
		if nullTok != "" && v == nullTok {
			null = true
			continue
		}
		if valid != nil {
			if good, _ := valid(v); !good {
				return "", nil, mfRefuse(param, v, valid)
			}
		}
		args = append(args, v)
	}
	var parts []string
	if len(args) > 0 {
		parts = append(parts, col+" IN ("+strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")+")")
	}
	if null {
		parts = append(parts, col+" IS NULL")
	}
	return "(" + strings.Join(parts, " OR ") + ")", args, nil
}

// mfWhere collects list filters into " AND ..." SQL; the first refusal is kept in err.
type mfWhere struct {
	qv   url.Values
	sql  string
	args []any
	err  error
}

func newMF(qv url.Values) *mfWhere { return &mfWhere{qv: qv} }

// in adds a comma-list filter (see mfIn).
func (m *mfWhere) in(param, col string, valid mfValid) *mfWhere {
	return m.inNull(param, col, valid, "")
}

func (m *mfWhere) inNull(param, col string, valid mfValid, nullTok string) *mfWhere {
	if m.err != nil {
		return m
	}
	s, a, err := mfIn(m.qv, param, col, valid, nullTok)
	if err != nil {
		m.err = err
		return m
	}
	if s != "" {
		m.sql += " AND " + s
		m.args = append(m.args, a...)
	}
	return m
}

// oneOf maps each value of ?param to its own SQL condition (no args) and ORs them: chips such as
// ?chip=callerid,texting. "all" (when allowAll) means no filter.
func (m *mfWhere) oneOf(param string, conds map[string]string, allowAll bool) *mfWhere {
	names := make([]string, 0, len(conds))
	for k := range conds {
		names = append(names, k)
	}
	sort.Strings(names)
	if m.err != nil {
		return m
	}
	vals, err := mfSplit(m.qv, param)
	if err != nil {
		m.err = err
		return m
	}
	var or []string
	for _, v := range vals {
		if allowAll && v == "all" {
			return m
		}
		c, ok := conds[v]
		if !ok {
			m.err = mfRefuse(param, v, mfEnum(names...))
			return m
		}
		or = append(or, "("+c+")")
	}
	if len(or) > 0 {
		m.sql += " AND (" + strings.Join(or, " OR ") + ")"
	}
	return m
}

// list returns the values of ?param after checking them (for filters that are not a plain column).
func (m *mfWhere) list(param string, valid mfValid) []string {
	if m.err != nil {
		return nil
	}
	vals, err := mfSplit(m.qv, param)
	if err != nil {
		m.err = err
		return nil
	}
	for _, v := range vals {
		if valid != nil {
			if good, _ := valid(v); !good {
				m.err = mfRefuse(param, v, valid)
				return nil
			}
		}
	}
	return vals
}

// refuse writes the refusal (400) and reports whether there was one.
func (m *mfWhere) refuse(w http.ResponseWriter) bool {
	if m.err == nil {
		return false
	}
	fail(w, http.StatusBadRequest, m.err.Error())
	return true
}

var numberStatuses = []string{"available", "reserved", "active", "suspended", "blocked"}

var smsStatuses = []string{"queued", "sending", "sent", "delivered", "failed", "received"}

// campCallStates are the raw campaign_calls.status values a calls filter may name.
var campCallStates = map[string]bool{"pending": true, "dialing": true, "answered": true, "pressed": true, "optout": true, "noanswer": true,
	"busy": true, "failed": true, "dnc": true, "cancelled": true}
