package api

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"anycall-switch/internal/text"
)

// List filters of the system, portal and app-users endpoints take several values: name=v1,v2 (or the name
// repeated) matches ANY of them, like SQL IN. An empty value means no filter. Each value is checked; an unknown
// one is refused with 400 and a plain message; at most 200 values (core's listValues).

// sysMulti reads one list filter through core's listValues (listfilters.go). valid nil accepts any value
// up to 120 characters. It answers 400 itself (core's wording) and returns ok=false when a value is refused.
func sysMulti(w http.ResponseWriter, qv url.Values, name, label string, valid func(string) bool) ([]string, bool) {
	vals, err := listValues(qv, name)
	if badFilter(w, err) {
		return nil, false
	}
	for _, v := range vals {
		if len(v) > 120 || (valid != nil && !valid(v)) {
			fail(w, http.StatusBadRequest, fmt.Sprintf("Unknown %s: %s.", strings.ToLower(label), sysClip(v, 40)))
			return nil, false
		}
	}
	return vals, true
}

// sysMultiEnum reads a list filter whose values must come from list (core's enumValues and message).
func sysMultiEnum(w http.ResponseWriter, qv url.Values, name, label string, list ...string) ([]string, bool) {
	vals, err := enumValues(qv, name, list)
	return vals, !badFilter(w, err)
}

// sysMultiIDs reads a list filter of positive whole numbers (ids).
func sysMultiIDs(w http.ResponseWriter, qv url.Values, name, label string) ([]int64, bool) {
	vals, okk := sysMulti(w, qv, name, label, func(v string) bool { n, err := strconv.ParseInt(v, 10, 64); return err == nil && n > 0 })
	if !okk {
		return nil, false
	}
	ids := make([]int64, 0, len(vals))
	for _, v := range vals {
		n, _ := strconv.ParseInt(v, 10, 64)
		ids = append(ids, n)
	}
	return ids, true
}

// sysIn builds "col IN (?,?,…)" and its arguments for a non-empty list.
func sysIn[T any](col string, vals []T) (string, []any) {
	args := make([]any, len(vals))
	for i, v := range vals {
		args[i] = v
	}
	return col + " IN (" + strings.TrimSuffix(strings.Repeat("?,", len(vals)), ",") + ")", args
}

func sysClip(s string, n int) string {
	if c := text.Cut(s, n); len(c) < len(s) {
		return c + "…"
	}
	return s
}

// sysHas reports whether v is one of vals.
func sysHas(vals []string, v string) bool { return sysInList(v, vals) }
