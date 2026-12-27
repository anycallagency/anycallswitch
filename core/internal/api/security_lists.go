package api

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// Security lists (caller ID block/allow, calling number block, NPA-NXX allow/block), the Random Caller ID Pool,
// security groups, named caller-ID pools and the screening switches. The call engine reads the same tables.

type secKind struct {
	Label  string // list name
	Col    string // what the value is called in CSV and the panel
	Min    int    // shortest value
	Max    int    // longest value
	Groups bool
}

var secKinds = map[string]secKind{
	"callerid_block": {"Caller ID Blocklist", "callerid", 3, 20, true},
	"callerid_allow": {"Caller ID Allowlist", "callerid", 3, 20, true},
	"calling_block":  {"Calling Number Blocklist", "prefix", 1, 20, true},
	"npanxx_allow":   {"NPA-NXX Allowlist", "npanxx", 6, 6, true},
	"npanxx_block":   {"NPA-NXX Blocklist", "npanxx", 6, 6, true},
	"pool":           {"Random Caller ID Pool", "number", 3, 20, false},
}

// secColLabel names each list's value in messages.
var secColLabel = map[string]string{"callerid": "Caller ID", "prefix": "Destination prefix", "npanxx": "NPA-NXX", "number": "Number"}

// secActions are what a switched-on list does with a matching call.
var secActions = []string{"reject", "random_tollfree", "random_local", "random_mixed"}

func secKindOf(w http.ResponseWriter, r *http.Request, groupsOnly bool) (string, secKind, bool) {
	k := strings.ReplaceAll(r.PathValue("kind"), "-", "_")
	sk, ok := secKinds[k]
	if !ok || (groupsOnly && !sk.Groups) {
		fail(w, http.StatusNotFound, "No such security list.")
		return "", sk, false
	}
	return k, sk, true
}

// ------------------------------------------------------------------ entries

type secEntryIn struct {
	Value       *string          `json:"value"`
	Description *string          `json:"description"`
	CountryCode *string          `json:"country_code"`
	GroupID     *json.RawMessage `json:"group_id"`
	Type        *string          `json:"type"`
	PoolID      *json.RawMessage `json:"pool_id"`
	Status      *json.RawMessage `json:"status"`
}

// nullID reads a JSON id that may be null, "", a number or a numeric string.
func nullID(raw *json.RawMessage) (sql.NullInt64, error) {
	if raw == nil {
		return sql.NullInt64{}, nil
	}
	var v any
	if err := json.Unmarshal(*raw, &v); err != nil {
		return sql.NullInt64{}, badInput("Bad id.")
	}
	switch t := v.(type) {
	case nil:
		return sql.NullInt64{}, nil
	case float64:
		if t <= 0 {
			return sql.NullInt64{}, nil
		}
		return sql.NullInt64{Int64: int64(t), Valid: true}, nil
	case string:
		if t == "" {
			return sql.NullInt64{}, nil
		}
		n, err := strconv.ParseInt(t, 10, 64)
		if err != nil || n < 0 {
			return sql.NullInt64{}, badInput("Bad id.")
		}
		return sql.NullInt64{Int64: n, Valid: n > 0}, nil
	}
	return sql.NullInt64{}, badInput("Bad id.")
}

func flagOf(raw *json.RawMessage, def int) (int, error) {
	if raw == nil {
		return def, nil
	}
	var v any
	if err := json.Unmarshal(*raw, &v); err != nil {
		return 0, badInput("Status must be 1 or 0.")
	}
	switch t := v.(type) {
	case bool:
		if t {
			return 1, nil
		}
		return 0, nil
	case float64:
		if t == 0 || t == 1 {
			return int(t), nil
		}
	case string:
		if t == "0" || t == "1" {
			return int(t[0] - '0'), nil
		}
	}
	return 0, badInput("Status must be 1 or 0.")
}

type secEntry struct {
	value, desc, cc, typ string
	group, pool          sql.NullInt64
	status               int
}

// checkEntry validates one entry and fills defaults. old is nil on create.
func (a *API) checkEntry(ctx context.Context, kind string, sk secKind, in secEntryIn, old *secEntry, id int64) (secEntry, error) {
	e := secEntry{status: 1}
	if kind == "npanxx_allow" || kind == "npanxx_block" {
		e.cc = "1"
	}
	if old != nil {
		e = *old
	}
	if in.Value != nil {
		e.value = strings.TrimPrefix(strings.TrimSpace(*in.Value), "+")
	}
	if !isDigits(e.value) || len(e.value) < sk.Min || len(e.value) > sk.Max {
		if sk.Min == sk.Max {
			return e, badInput("%s must be exactly %d digits.", secColLabel[sk.Col], sk.Min)
		}
		return e, badInput("%s must be %d to %d digits.", secColLabel[sk.Col], sk.Min, sk.Max)
	}
	if kind == "npanxx_allow" || kind == "npanxx_block" {
		if in.CountryCode != nil {
			e.cc = strings.TrimPrefix(strings.TrimSpace(*in.CountryCode), "+")
		}
		if e.cc != "" && (!isDigits(e.cc) || len(e.cc) > 3) {
			return e, badInput("Country code must be 1 to 3 digits.")
		}
	}
	if in.Description != nil {
		e.desc = strings.TrimSpace(*in.Description)
	}
	if len(e.desc) > 255 {
		return e, badInput("Description is too long.")
	}
	st, err := flagOf(in.Status, e.status)
	if err != nil {
		return e, err
	}
	e.status = st
	if sk.Groups && in.GroupID != nil {
		if e.group, err = nullID(in.GroupID); err != nil {
			return e, err
		}
	}
	if e.group.Valid {
		var gk string
		if a.DB.QueryRowContext(ctx, `SELECT kind FROM sec_groups WHERE id=?`, e.group.Int64).Scan(&gk); gk != kind {
			return e, badInput("That group does not exist for this list.")
		}
	}
	if kind == "pool" {
		if in.Type != nil {
			e.typ = *in.Type
		}
		if e.typ == "" {
			e.typ = "toll_free"
		}
		if e.typ != "toll_free" && e.typ != "local" {
			return e, badInput("Type must be toll_free or local.")
		}
		if in.PoolID != nil {
			if e.pool, err = nullID(in.PoolID); err != nil {
				return e, err
			}
		}
		if e.pool.Valid {
			var n int
			if a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sec_pools WHERE id=?`, e.pool.Int64).Scan(&n); n == 0 {
				return e, badInput("That caller ID pool does not exist.")
			}
		}
	}
	var dup int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sec_entries WHERE kind=? AND value=? AND country_code=? AND group_id <=> ? AND id<>?`,
		kind, e.value, e.cc, e.group, id).Scan(&dup)
	if dup > 0 {
		return e, checkError{msg: "That entry is already on this list" + map[bool]string{true: " in that group.", false: "."}[e.group.Valid]}
	}
	return e, nil
}

func (a *API) loadEntry(ctx context.Context, kind string, id int64) (*secEntry, error) {
	var e secEntry
	var typ sql.NullString
	err := a.DB.QueryRowContext(ctx, `SELECT value, description, country_code, group_id, type, pool_id, status FROM sec_entries WHERE id=? AND kind=?`, id, kind).
		Scan(&e.value, &e.desc, &e.cc, &e.group, &typ, &e.pool, &e.status)
	if err != nil {
		return nil, err
	}
	e.typ = typ.String
	return &e, nil
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (a *API) secEntryCreate(w http.ResponseWriter, r *http.Request) {
	kind, sk, okk := secKindOf(w, r, false)
	if !okk {
		return
	}
	var in secEntryIn
	if !readJSON(w, r, &in) {
		return
	}
	if in.Value == nil {
		fail(w, http.StatusBadRequest, secColLabel[sk.Col]+" is required.")
		return
	}
	e, err := a.checkEntry(r.Context(), kind, sk, in, nil, 0)
	if err != nil {
		a.secWriteError(w, err)
		return
	}
	res, err := a.DB.ExecContext(r.Context(), `INSERT INTO sec_entries (kind, value, country_code, description, group_id, type, pool_id, status) VALUES (?,?,?,?,?,?,?,?)`,
		kind, e.value, e.cc, e.desc, e.group, nullStr(e.typ), e.pool, e.status)
	if err != nil {
		dbError(w, err)
		return
	}
	id, _ := res.LastInsertId()
	a.audit(r, currentUser(r), "security_add", sk.Label, e.value)
	w.WriteHeader(http.StatusCreated)
	a.secEntryOut(w, r, kind, id)
}

func (a *API) secEntryUpdate(w http.ResponseWriter, r *http.Request) {
	kind, sk, okk := secKindOf(w, r, false)
	if !okk {
		return
	}
	id, okk := pathID(w, r)
	if !okk {
		return
	}
	old, err := a.loadEntry(r.Context(), kind, id)
	if err == sql.ErrNoRows {
		fail(w, http.StatusNotFound, "Not found.")
		return
	} else if err != nil {
		serverError(w, err)
		return
	}
	var in secEntryIn
	if !readJSON(w, r, &in) {
		return
	}
	e, err := a.checkEntry(r.Context(), kind, sk, in, old, id)
	if err != nil {
		a.secWriteError(w, err)
		return
	}
	if _, err := a.DB.ExecContext(r.Context(), `UPDATE sec_entries SET value=?, country_code=?, description=?, group_id=?, type=?, pool_id=?, status=? WHERE id=?`,
		e.value, e.cc, e.desc, e.group, nullStr(e.typ), e.pool, e.status, id); err != nil {
		dbError(w, err)
		return
	}
	a.audit(r, currentUser(r), "security_change", sk.Label, e.value)
	a.secEntryOut(w, r, kind, id)
}

func (a *API) secEntryDelete(w http.ResponseWriter, r *http.Request) {
	kind, sk, okk := secKindOf(w, r, false)
	if !okk {
		return
	}
	id, okk := pathID(w, r)
	if !okk {
		return
	}
	old, err := a.loadEntry(r.Context(), kind, id)
	if err != nil {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	a.DB.ExecContext(r.Context(), `DELETE FROM sec_entries WHERE id=? AND kind=?`, id, kind)
	a.audit(r, currentUser(r), "security_remove", sk.Label, old.value)
	ok(w, map[string]bool{"ok": true})
}

// secEntryBatch deletes or switches on/off many entries at once.
func (a *API) secEntryBatch(w http.ResponseWriter, r *http.Request) {
	kind, sk, okk := secKindOf(w, r, false)
	if !okk {
		return
	}
	var in struct {
		IDs    []int64 `json:"ids"`
		Delete bool    `json:"delete"`
		Status *int    `json:"status"`
		// the kit's "Change selected" sheet sends {set: {status: "1"}}
		Set map[string]any `json:"set"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if v, has := in.Set["status"]; has && in.Status == nil {
		n := -1
		switch x := v.(type) {
		case string:
			n, _ = strconv.Atoi(x)
		case float64:
			n = int(x)
		case bool:
			if n = 0; x {
				n = 1
			}
		}
		in.Status = &n
	}
	if len(in.IDs) == 0 || len(in.IDs) > 5000 {
		fail(w, http.StatusBadRequest, "Pick 1 to 5000 rows.")
		return
	}
	args := []any{kind}
	for _, id := range in.IDs {
		args = append(args, id)
	}
	where := ` WHERE kind=? AND id IN (` + strings.TrimSuffix(strings.Repeat("?,", len(in.IDs)), ",") + `)`
	var res sql.Result
	var err error
	switch {
	case in.Delete:
		res, err = a.DB.ExecContext(r.Context(), `DELETE FROM sec_entries`+where, args...)
	case in.Status != nil && (*in.Status == 0 || *in.Status == 1):
		res, err = a.DB.ExecContext(r.Context(), `UPDATE sec_entries SET status=?`+where, append([]any{*in.Status}, args...)...)
	default:
		fail(w, http.StatusBadRequest, "Say delete, or a status of 1 or 0.")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	n, _ := res.RowsAffected()
	a.audit(r, currentUser(r), "security_batch", sk.Label, fmt.Sprintf("%d rows", n))
	ok(w, map[string]any{"changed": n})
}

func (a *API) secWriteError(w http.ResponseWriter, err error) {
	if ce, isCheck := err.(checkError); isCheck {
		code := http.StatusBadRequest
		if strings.Contains(ce.msg, "already") {
			code = http.StatusConflict
		}
		fail(w, code, ce.msg)
		return
	}
	serverError(w, err)
}

const secEntrySelect = `SELECT e.id, e.value, e.description, e.country_code, e.group_id, COALESCE(g.group_name,''), e.type, e.pool_id,
	COALESCE(p.pool_name,''), e.status, e.created_at, COALESCE(g.status,1)
	FROM sec_entries e LEFT JOIN sec_groups g ON g.id=e.group_id LEFT JOIN sec_pools p ON p.id=e.pool_id`

func scanSecEntries(rows *sql.Rows, sk secKind) ([]map[string]any, error) {
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var value, desc, cc, gname, pname string
		var group, pool sql.NullInt64
		var typ sql.NullString
		var status, gstatus int
		var created sql.NullTime
		if err := rows.Scan(&id, &value, &desc, &cc, &group, &gname, &typ, &pool, &pname, &status, &created, &gstatus); err != nil {
			return nil, err
		}
		row := map[string]any{"id": id, "value": value, sk.Col: value, "description": desc, "status": status,
			"group_id": nil, "group_name": nil, "group_status": gstatus}
		if group.Valid {
			row["group_id"], row["group_name"] = group.Int64, gname
		}
		if sk.Col == "npanxx" {
			row["country_code"] = cc
		}
		if sk.Col == "number" {
			row["type"] = typ.String
			row["pool_id"], row["pool_name"] = nil, nil
			if pool.Valid {
				row["pool_id"], row["pool_name"] = pool.Int64, pname
			}
		}
		if created.Valid {
			row["created_at"] = created.Time
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (a *API) secEntryOut(w http.ResponseWriter, r *http.Request, kind string, id int64) {
	rows, err := a.DB.QueryContext(r.Context(), secEntrySelect+` WHERE e.id=?`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list, err := scanSecEntries(rows, secKinds[kind])
	if err != nil || len(list) == 0 {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	ok(w, list[0])
}

func (a *API) secEntryGet(w http.ResponseWriter, r *http.Request) {
	kind, _, okk := secKindOf(w, r, false)
	if !okk {
		return
	}
	if id, okk := pathID(w, r); okk {
		if _, err := a.loadEntry(r.Context(), kind, id); err != nil {
			fail(w, http.StatusNotFound, "Not found.")
			return
		}
		a.secEntryOut(w, r, kind, id)
	}
}

// secEntryList is the server-paged list with its tiles. ?chip= narrows the rows, never the tiles.
func (a *API) secEntryList(w http.ResponseWriter, r *http.Request) {
	kind, sk, okk := secKindOf(w, r, false)
	if !okk {
		return
	}
	qv := r.URL.Query()
	where, args := []string{"e.kind=?"}, []any{kind}
	if q := strings.TrimSpace(qv.Get("q")); q != "" {
		where = append(where, "(e.value LIKE ? OR e.description LIKE ? OR g.group_name LIKE ? OR p.pool_name LIKE ?)")
		like := "%" + q + "%"
		args = append(args, like, like, like, like)
	}
	groupF, okG := rsMulti(w, r, "group_id", "group", rsIDOr("none"))
	poolF, okP := rsMulti(w, r, "pool_id", "pool", rsIDOr("none"))
	if !okG || !okP {
		return
	}
	if len(groupF) > 0 {
		c, ids := rsInOrNull("e.group_id", groupF)
		where, args = append(where, c), append(args, ids...)
	}
	if len(poolF) > 0 {
		c, ids := rsInOrNull("e.pool_id", poolF)
		where, args = append(where, c), append(args, ids...)
	}
	enforcedSQL := "e.status=1 AND (e.group_id IS NULL OR g.status=1)"
	chipSQL, okC := rsChips(w, r, "chip", "filter",
		map[string]string{"enforced": enforcedSQL, "usable": enforcedSQL, "inactive": "NOT (" + enforcedSQL + ")"},
		map[string]string{"grouped": "e.group_id IS NOT NULL", "global": "e.group_id IS NULL"},
		map[string]string{"toll_free": "e.type='toll_free'", "local": "e.type='local'"},
		map[string]string{"stir": secStirSQL, "unsigned": "NOT " + secStirSQL})
	if !okC {
		return
	}
	from := ` FROM sec_entries e LEFT JOIN sec_groups g ON g.id=e.group_id LEFT JOIN sec_pools p ON p.id=e.pool_id WHERE `
	base := strings.Join(where, " AND ")
	sum := map[string]any{}
	if kind == "pool" {
		var n, usable, toll, local, stir sql.NullInt64
		a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*), SUM(e.status=1), SUM(e.type='toll_free'), SUM(e.type='local'), SUM(`+secStirSQL+`)`+from+base, args...).Scan(&n, &usable, &toll, &local, &stir)
		sum = map[string]any{"numbers": n.Int64, "usable": usable.Int64, "toll_free": toll.Int64, "local": local.Int64, "stir_eligible": stir.Int64}
	} else {
		var n, enforced, scoped sql.NullInt64
		a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*), SUM(e.status=1 AND (e.group_id IS NULL OR g.status=1)), SUM(e.group_id IS NOT NULL)`+from+base, args...).Scan(&n, &enforced, &scoped)
		var groups int64
		a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM sec_groups WHERE kind=?`, kind).Scan(&groups)
		sum = map[string]any{"entries": n.Int64, "enforced": enforced.Int64, "scoped": scoped.Int64, "groups": groups}
	}
	if chipSQL != "" {
		base += " AND " + chipSQL
	}
	var total int64
	if err := a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*)`+from+base, args...).Scan(&total); err != nil {
		serverError(w, err)
		return
	}
	csvOut := qv.Get("format") == "csv"
	limit := clampInt(qv.Get("limit"), 50, 1, 1000)
	offset := clampInt(qv.Get("offset"), 0, 0, 1<<30)
	if csvOut {
		limit, offset = 200000, 0
	}
	rows, err := a.DB.QueryContext(r.Context(), secEntrySelect+` WHERE `+base+` ORDER BY e.id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	list, err := scanSecEntries(rows, sk)
	if err != nil {
		serverError(w, err)
		return
	}
	if kind == "pool" {
		a.addStirAttest(r.Context(), list)
	}
	if csvOut {
		cols := []string{sk.Col, "description", "group", "status"}
		if sk.Col == "npanxx" {
			cols = []string{"npanxx", "country_code", "description", "group", "status"}
		}
		if kind == "pool" {
			cols = []string{"number", "type", "pool", "description", "status"}
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(kind, "_", "-")+`.csv"`)
		cw := csv.NewWriter(w)
		cw.Write(cols)
		for _, row := range list {
			rec := []string{}
			for _, c := range cols {
				switch c {
				case "group":
					rec = append(rec, fmt.Sprint(nz(row["group_name"])))
				case "pool":
					rec = append(rec, fmt.Sprint(nz(row["pool_name"])))
				default:
					rec = append(rec, csvSafe(fmt.Sprint(nz(row[c]))))
				}
			}
			cw.Write(rec)
		}
		cw.Flush()
		return
	}
	ok(w, map[string]any{"rows": list, "total": total, "summary": sum})
}

func nz(v any) any {
	if v == nil {
		return ""
	}
	return v
}

// csvSafe stops a spreadsheet from reading a cell as a formula.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@", rune(s[0])) {
		return "'" + s
	}
	return s
}

// secEntryImport takes CSV with a header: the value column (callerid, prefix, npanxx or number; "value" also works),
// and optionally description, group (name), status, country_code, type, pool (name).
func (a *API) secEntryImport(w http.ResponseWriter, r *http.Request) {
	kind, sk, okk := secKindOf(w, r, false)
	if !okk {
		return
	}
	rd := csv.NewReader(io.LimitReader(r.Body, 20<<20))
	rd.FieldsPerRecord = -1
	rd.TrimLeadingSpace = true
	head, err := rd.Read()
	if err != nil {
		fail(w, http.StatusBadRequest, "The file is empty.")
		return
	}
	col := map[string]int{}
	for i, h := range head {
		col[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))] = i
	}
	vi, has := col[sk.Col]
	if !has {
		if vi, has = col["value"]; !has {
			fail(w, http.StatusBadRequest, "The first row must name the columns, starting with "+sk.Col+".")
			return
		}
	}
	get := func(rec []string, name string) *string {
		i, ok := col[name]
		if !ok || i >= len(rec) {
			return nil
		}
		v := strings.TrimSpace(rec[i])
		return &v
	}
	groups := map[string]int64{}
	if sk.Groups {
		if rows, err := a.DB.QueryContext(r.Context(), `SELECT id, group_name FROM sec_groups WHERE kind=?`, kind); err == nil {
			for rows.Next() {
				var id int64
				var n string
				rows.Scan(&id, &n)
				groups[strings.ToLower(n)] = id
			}
			rows.Close()
		}
	}
	pools := map[string]int64{}
	if kind == "pool" {
		if rows, err := a.DB.QueryContext(r.Context(), `SELECT id, pool_name FROM sec_pools`); err == nil {
			for rows.Next() {
				var id int64
				var n string
				rows.Scan(&id, &n)
				pools[strings.ToLower(n)] = id
			}
			rows.Close()
		}
	}
	// ?preview=1 checks every row and saves nothing, so the sheet can show what an import would do
	preview := r.URL.Query().Get("preview") == "1"
	sample := []map[string]any{}
	seen := map[string]int{}
	added, line := 0, 1
	problems := []string{}
	for {
		rec, err := rd.Read()
		if err == io.EOF {
			break
		}
		line++
		if err != nil {
			problems = append(problems, fmt.Sprintf("Row %d: %v", line, err))
			continue
		}
		if vi >= len(rec) || strings.TrimSpace(rec[vi]) == "" {
			continue
		}
		v := strings.TrimSpace(rec[vi])
		in := secEntryIn{Value: &v, Description: get(rec, "description"), CountryCode: get(rec, "country_code"), Type: get(rec, "type")}
		if st := get(rec, "status"); st != nil && *st != "" {
			s := strings.ToLower(*st)
			n := "1"
			if s == "0" || s == "inactive" || s == "disabled" || s == "excluded" || s == "no" {
				n = "0"
			}
			raw := json.RawMessage(n)
			in.Status = &raw
		}
		if g := get(rec, "group"); g != nil && *g != "" && sk.Groups {
			id, ok := groups[strings.ToLower(*g)]
			if !ok {
				problems = append(problems, fmt.Sprintf("Row %d: no group named %q.", line, *g))
				continue
			}
			raw := json.RawMessage(strconv.FormatInt(id, 10))
			in.GroupID = &raw
		}
		if p := get(rec, "pool"); p != nil && *p != "" && kind == "pool" {
			id, ok := pools[strings.ToLower(*p)]
			if !ok {
				problems = append(problems, fmt.Sprintf("Row %d: no caller ID pool named %q.", line, *p))
				continue
			}
			raw := json.RawMessage(strconv.FormatInt(id, 10))
			in.PoolID = &raw
		}
		e, err := a.checkEntry(r.Context(), kind, sk, in, nil, 0)
		if err != nil {
			problems = append(problems, fmt.Sprintf("Row %d (%s): %v", line, v, err))
			continue
		}
		if preview {
			key := e.value + "|" + e.cc
			if first, dup := seen[key]; dup {
				problems = append(problems, fmt.Sprintf("Row %d (%s): repeats row %d of the file.", line, v, first))
				continue
			}
			seen[key] = line
			if len(sample) < 20 {
				sample = append(sample, map[string]any{"line": line, "value": e.value, "country_code": e.cc, "description": e.desc, "status": e.status})
			}
			added++
			continue
		}
		if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO sec_entries (kind, value, country_code, description, group_id, type, pool_id, status) VALUES (?,?,?,?,?,?,?,?)`,
			kind, e.value, e.cc, e.desc, e.group, nullStr(e.typ), e.pool, e.status); err != nil {
			problems = append(problems, fmt.Sprintf("Row %d (%s): could not be saved.", line, v))
			continue
		}
		added++
	}
	if preview {
		ok(w, map[string]any{"preview": true, "would_add": added, "problems": problems, "sample": sample, "rows": line - 1})
		return
	}
	a.audit(r, currentUser(r), "security_import", sk.Label, fmt.Sprintf("%d added, %d skipped", added, len(problems)))
	ok(w, map[string]any{"added": added, "problems": problems})
}

// ------------------------------------------------------------------ groups

type secLinksIn struct {
	PlanIDs     *[]int64 `json:"plan_ids"`
	CustomerIDs *[]int64 `json:"customer_ids"`
}

func (a *API) checkTargets(ctx context.Context, in secLinksIn) error {
	check := func(ids *[]int64, table, what string) error {
		if ids == nil {
			return nil
		}
		for _, id := range *ids {
			var n int
			if a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+` WHERE id=?`, id).Scan(&n); n == 0 {
				return badInput("%s %d does not exist.", what, id)
			}
		}
		return nil
	}
	if err := check(in.PlanIDs, "rate_plans", "Plan"); err != nil {
		return err
	}
	return check(in.CustomerIDs, "customers", "Customer")
}

func (a *API) saveGroupLinks(ctx context.Context, id int64, in secLinksIn) error {
	for target, ids := range map[string]*[]int64{"plan": in.PlanIDs, "customer": in.CustomerIDs} {
		if ids == nil {
			continue
		}
		if _, err := a.DB.ExecContext(ctx, `DELETE FROM sec_group_links WHERE group_id=? AND target=?`, id, target); err != nil {
			return err
		}
		for _, t := range *ids {
			if _, err := a.DB.ExecContext(ctx, `INSERT IGNORE INTO sec_group_links (group_id, target, target_id) VALUES (?,?,?)`, id, target, t); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *API) secGroupList(w http.ResponseWriter, r *http.Request) {
	kind, _, okk := secKindOf(w, r, true)
	if !okk {
		return
	}
	qv := r.URL.Query()
	where, args := "g.kind=?", []any{kind}
	if q := strings.TrimSpace(qv.Get("q")); q != "" {
		where += " AND (g.group_name LIKE ? OR g.description LIKE ?)"
		args = append(args, "%"+q+"%", "%"+q+"%")
	}
	inner := `SELECT g.id, g.group_name, g.description, g.status, g.created_at,
		(SELECT COUNT(*) FROM sec_entries e WHERE e.group_id=g.id) AS members,
		(SELECT COUNT(*) FROM sec_group_links l WHERE l.group_id=g.id AND l.target='plan') AS plans,
		(SELECT COUNT(*) FROM sec_group_links l WHERE l.group_id=g.id AND l.target='customer') AS custs
		FROM sec_groups g WHERE ` + where
	var n, enabled, entries, empty sql.NullInt64
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*), SUM(status=1), SUM(members), SUM(members=0) FROM (`+inner+`) x`, args...).Scan(&n, &enabled, &entries, &empty)
	sum := map[string]any{"groups": n.Int64, "enabled": enabled.Int64, "entries": entries.Int64, "empty": empty.Int64}
	filter, okC := rsChips(w, r, "chip", "filter", map[string]string{"enforced": "status=1", "inactive": "status=0"}, map[string]string{"empty": "members=0"})
	if !okC {
		return
	}
	if filter != "" {
		filter = " WHERE " + filter
	}
	var total int64
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM (`+inner+`) x`+filter, args...).Scan(&total)
	limit := clampInt(qv.Get("limit"), 50, 1, 1000)
	offset := clampInt(qv.Get("offset"), 0, 0, 1<<30)
	rows, err := a.DB.QueryContext(r.Context(), `SELECT * FROM (`+inner+`) x`+filter+` ORDER BY group_name LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, members, plans, custs int64
		var name, desc string
		var status int
		var created sql.NullTime
		if err := rows.Scan(&id, &name, &desc, &status, &created, &members, &plans, &custs); err != nil {
			serverError(w, err)
			return
		}
		out = append(out, map[string]any{"id": id, "group_name": name, "description": desc, "status": status, "created_at": created.Time,
			"member_count": members, "plan_count": plans, "customer_count": custs})
	}
	ok(w, map[string]any{"rows": out, "total": total, "summary": sum})
}

func (a *API) secGroupGet(w http.ResponseWriter, r *http.Request) {
	kind, _, okk := secKindOf(w, r, true)
	if !okk {
		return
	}
	id, okk := pathID(w, r)
	if !okk {
		return
	}
	var name, desc string
	var status int
	if err := a.DB.QueryRowContext(r.Context(), `SELECT group_name, description, status FROM sec_groups WHERE id=? AND kind=?`, id, kind).Scan(&name, &desc, &status); err != nil {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	plans, custs := []int64{}, []int64{}
	if rows, err := a.DB.QueryContext(r.Context(), `SELECT target, target_id FROM sec_group_links WHERE group_id=? ORDER BY target_id`, id); err == nil {
		for rows.Next() {
			var t string
			var tid int64
			rows.Scan(&t, &tid)
			if t == "plan" {
				plans = append(plans, tid)
			} else {
				custs = append(custs, tid)
			}
		}
		rows.Close()
	}
	var members int64
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM sec_entries WHERE group_id=?`, id).Scan(&members)
	ok(w, map[string]any{"id": id, "group_name": name, "description": desc, "status": status, "member_count": members,
		"plan_ids": plans, "customer_ids": custs})
}

type secGroupIn struct {
	GroupName   *string          `json:"group_name"`
	Description *string          `json:"description"`
	Status      *json.RawMessage `json:"status"`
	secLinksIn
}

func (a *API) secGroupSave(w http.ResponseWriter, r *http.Request) {
	kind, sk, okk := secKindOf(w, r, true)
	if !okk {
		return
	}
	var id int64
	name, desc, status := "", "", 1
	if r.Method == http.MethodPatch {
		if id, okk = pathID(w, r); !okk {
			return
		}
		if err := a.DB.QueryRowContext(r.Context(), `SELECT group_name, description, status FROM sec_groups WHERE id=? AND kind=?`, id, kind).Scan(&name, &desc, &status); err != nil {
			fail(w, http.StatusNotFound, "Not found.")
			return
		}
	}
	var in secGroupIn
	if !readJSON(w, r, &in) {
		return
	}
	if in.GroupName != nil {
		name = strings.TrimSpace(*in.GroupName)
	}
	if in.Description != nil {
		desc = strings.TrimSpace(*in.Description)
	}
	st, err := flagOf(in.Status, status)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if name == "" || len(name) > 80 {
		fail(w, http.StatusBadRequest, "Group name is required (up to 80 characters).")
		return
	}
	if len(desc) > 255 {
		fail(w, http.StatusBadRequest, "Description is too long.")
		return
	}
	if err := a.checkTargets(r.Context(), in.secLinksIn); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if id == 0 {
		res, err := a.DB.ExecContext(r.Context(), `INSERT INTO sec_groups (kind, group_name, description, status) VALUES (?,?,?,?)`, kind, name, desc, st)
		if err != nil {
			dbError(w, err)
			return
		}
		id, _ = res.LastInsertId()
		w.WriteHeader(http.StatusCreated)
	} else if _, err := a.DB.ExecContext(r.Context(), `UPDATE sec_groups SET group_name=?, description=?, status=? WHERE id=?`, name, desc, st, id); err != nil {
		dbError(w, err)
		return
	}
	if err := a.saveGroupLinks(r.Context(), id, in.secLinksIn); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, currentUser(r), "security_group_save", sk.Label+" group", name)
	ok(w, map[string]any{"id": id, "group_name": name, "description": desc, "status": st})
}

func (a *API) secGroupDelete(w http.ResponseWriter, r *http.Request) {
	kind, sk, okk := secKindOf(w, r, true)
	if !okk {
		return
	}
	id, okk := pathID(w, r)
	if !okk {
		return
	}
	var name string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT group_name FROM sec_groups WHERE id=? AND kind=?`, id, kind).Scan(&name); err != nil {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	// entries become ungrouped (FK SET NULL); links go with the group (CASCADE)
	if _, err := a.DB.ExecContext(r.Context(), `DELETE FROM sec_groups WHERE id=?`, id); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, currentUser(r), "security_group_delete", sk.Label+" group", name)
	ok(w, map[string]bool{"ok": true})
}

func (a *API) secGroupOptions(w http.ResponseWriter, r *http.Request) {
	kind, _, okk := secKindOf(w, r, true)
	if !okk {
		return
	}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT id, group_name, status FROM sec_groups WHERE kind=? ORDER BY group_name`, kind)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var n string
		var st int
		rows.Scan(&id, &n, &st)
		out = append(out, map[string]any{"id": id, "group_name": n, "status": st})
	}
	ok(w, out)
}

// secStirSQL: the pool number e.value is a telephone number the switch can sign for (STIR/SHAKEN TN list).
const secStirSQL = "EXISTS (SELECT 1 FROM stir_tns t WHERE t.tn IN (e.value, CONCAT('+', e.value)))"

// addStirAttest sets stir_attest ("A"/"B"/"C", or nil when the number cannot be signed) on pool rows.
func (a *API) addStirAttest(ctx context.Context, list []map[string]any) {
	if len(list) == 0 {
		return
	}
	args := []any{}
	for _, row := range list {
		row["stir_attest"] = nil
		v := fmt.Sprint(row["value"])
		args = append(args, v, "+"+v)
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT tn, attest FROM stir_tns WHERE tn IN (`+placeholders(len(args))+`)`, args...)
	if err != nil {
		return
	}
	defer rows.Close()
	att := map[string]string{}
	for rows.Next() {
		var tn, at string
		rows.Scan(&tn, &at)
		att[strings.TrimPrefix(tn, "+")] = at
	}
	for _, row := range list {
		if at, has := att[fmt.Sprint(row["value"])]; has {
			row["stir_attest"] = at
		}
	}
}

// ------------------------------------------------------------------ named caller-ID pools

func (a *API) poolUsers(ctx context.Context, poolID int64) (plans, custs []int64) {
	plans, custs = []int64{}, []int64{}
	rows, err := a.DB.QueryContext(ctx, `SELECT scope, scope_id FROM sec_policy WHERE pool_enabled=1 AND pool_id=? ORDER BY scope_id`, poolID)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var sc string
		var id int64
		rows.Scan(&sc, &id)
		if sc == "plan" {
			plans = append(plans, id)
		} else if sc == "customer" {
			custs = append(custs, id)
		}
	}
	return
}

func (a *API) secPoolList(w http.ResponseWriter, r *http.Request) {
	qv := r.URL.Query()
	where, args := "1=1", []any{}
	if q := strings.TrimSpace(qv.Get("q")); q != "" {
		where, args = "(p.pool_name LIKE ? OR p.description LIKE ?)", []any{"%" + q + "%", "%" + q + "%"}
	}
	var pools, enabled, numbers, stirN sql.NullInt64
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*), SUM(p.status=1) FROM sec_pools p WHERE `+where, args...).Scan(&pools, &enabled)
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*), SUM(`+secStirSQL+`) FROM sec_entries e WHERE e.kind='pool' AND e.pool_id IS NOT NULL`).Scan(&numbers, &stirN)
	var used int64
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(DISTINCT pool_id) FROM sec_policy WHERE pool_enabled=1 AND pool_id IS NOT NULL`).Scan(&used)
	chipSQL, okC := rsChips(w, r, "chip", "filter", map[string]string{"enabled": "p.status=1", "disabled": "p.status=0"},
		map[string]string{"unused": "NOT EXISTS (SELECT 1 FROM sec_policy s WHERE s.pool_enabled=1 AND s.pool_id=p.id)"})
	if !okC {
		return
	}
	if chipSQL != "" {
		where += " AND " + chipSQL
	}
	var total int64
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM sec_pools p WHERE `+where, args...).Scan(&total)
	limit := clampInt(qv.Get("limit"), 500, 1, 1000)
	offset := clampInt(qv.Get("offset"), 0, 0, 1<<30)
	rows, err := a.DB.QueryContext(r.Context(), `SELECT p.id, p.pool_name, p.description, p.status, p.created_at,
			(SELECT COUNT(*) FROM sec_entries e WHERE e.kind='pool' AND e.pool_id=p.id AND e.status=1),
			(SELECT COUNT(*) FROM sec_entries e WHERE e.kind='pool' AND e.pool_id=p.id),
			(SELECT COUNT(*) FROM sec_policy s WHERE s.scope='plan' AND s.pool_enabled=1 AND s.pool_id=p.id),
			(SELECT COUNT(*) FROM sec_policy s WHERE s.scope='customer' AND s.pool_enabled=1 AND s.pool_id=p.id),
			(SELECT COUNT(*) FROM sec_entries e WHERE e.kind='pool' AND e.pool_id=p.id AND `+secStirSQL+`)
		FROM sec_pools p WHERE `+where+` ORDER BY p.pool_name LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, active, all, plans, custs, signable int64
		var name, desc string
		var st int
		var created sql.NullTime
		if err := rows.Scan(&id, &name, &desc, &st, &created, &active, &all, &plans, &custs, &signable); err != nil {
			serverError(w, err)
			return
		}
		out = append(out, map[string]any{"id": id, "pool_name": name, "description": desc, "status": st, "created_at": created.Time,
			"active_callerids": active, "total_callerids": all, "plan_count": plans, "customer_count": custs, "stir_eligible": signable})
	}
	ok(w, map[string]any{"rows": out, "total": total, "summary": map[string]any{"pools": pools.Int64, "enabled": enabled.Int64,
		"numbers": numbers.Int64, "stir_eligible": stirN.Int64, "in_use": used}})
}

func (a *API) secPoolGet(w http.ResponseWriter, r *http.Request) {
	id, okk := pathID(w, r)
	if !okk {
		return
	}
	var name, desc string
	var st int
	if err := a.DB.QueryRowContext(r.Context(), `SELECT pool_name, description, status FROM sec_pools WHERE id=?`, id).Scan(&name, &desc, &st); err != nil {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	plans, custs := a.poolUsers(r.Context(), id)
	ok(w, map[string]any{"id": id, "pool_name": name, "description": desc, "status": st, "plan_ids": plans, "customer_ids": custs})
}

type secPoolIn struct {
	PoolName    *string          `json:"pool_name"`
	Description *string          `json:"description"`
	Status      *json.RawMessage `json:"status"`
	secLinksIn
}

func (a *API) secPoolSave(w http.ResponseWriter, r *http.Request) {
	var id int64
	okk := true
	name, desc, st := "", "", 1
	if r.Method == http.MethodPatch {
		if id, okk = pathID(w, r); !okk {
			return
		}
		if err := a.DB.QueryRowContext(r.Context(), `SELECT pool_name, description, status FROM sec_pools WHERE id=?`, id).Scan(&name, &desc, &st); err != nil {
			fail(w, http.StatusNotFound, "Not found.")
			return
		}
	}
	var in secPoolIn
	if !readJSON(w, r, &in) {
		return
	}
	if in.PoolName != nil {
		name = strings.TrimSpace(*in.PoolName)
	}
	if in.Description != nil {
		desc = strings.TrimSpace(*in.Description)
	}
	newSt, err := flagOf(in.Status, st)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if name == "" || len(name) > 80 {
		fail(w, http.StatusBadRequest, "Pool name is required (up to 80 characters).")
		return
	}
	if len(desc) > 255 {
		fail(w, http.StatusBadRequest, "Description is too long.")
		return
	}
	if err := a.checkTargets(r.Context(), in.secLinksIn); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	plans, custs := []int64{}, []int64{}
	if id > 0 {
		plans, custs = a.poolUsers(r.Context(), id)
	}
	if in.PlanIDs != nil {
		plans = *in.PlanIDs
	}
	if in.CustomerIDs != nil {
		custs = *in.CustomerIDs
	}
	if newSt == 0 && len(plans)+len(custs) > 0 {
		fail(w, http.StatusConflict, "Plans or customers present from this pool. Disabling it would turn every call on them into a refusal. Move them to another pool first.")
		return
	}
	if id == 0 {
		res, err := a.DB.ExecContext(r.Context(), `INSERT INTO sec_pools (pool_name, description, status) VALUES (?,?,?)`, name, desc, newSt)
		if err != nil {
			dbError(w, err)
			return
		}
		id, _ = res.LastInsertId()
		w.WriteHeader(http.StatusCreated)
	} else if _, err := a.DB.ExecContext(r.Context(), `UPDATE sec_pools SET pool_name=?, description=?, status=? WHERE id=?`, name, desc, newSt, id); err != nil {
		dbError(w, err)
		return
	}
	if in.PlanIDs != nil || in.CustomerIDs != nil {
		for scope, ids := range map[string][]int64{"plan": plans, "customer": custs} {
			if (scope == "plan" && in.PlanIDs == nil) || (scope == "customer" && in.CustomerIDs == nil) {
				continue
			}
			a.DB.ExecContext(r.Context(), `UPDATE sec_policy SET pool_enabled=NULL, pool_id=NULL WHERE scope=? AND pool_id=?`, scope, id)
			for _, t := range ids {
				a.DB.ExecContext(r.Context(), `INSERT INTO sec_policy (scope, scope_id, pool_enabled, pool_id) VALUES (?,?,1,?)
					ON DUPLICATE KEY UPDATE pool_enabled=1, pool_id=VALUES(pool_id)`, scope, t, id)
			}
		}
		a.tidyPolicy(r.Context())
	}
	a.audit(r, currentUser(r), "security_pool_save", "Caller ID pool", name)
	ok(w, map[string]any{"id": id, "pool_name": name, "description": desc, "status": newSt})
}

func (a *API) secPoolDelete(w http.ResponseWriter, r *http.Request) {
	id, okk := pathID(w, r)
	if !okk {
		return
	}
	var name string
	if err := a.DB.QueryRowContext(r.Context(), `SELECT pool_name FROM sec_pools WHERE id=?`, id).Scan(&name); err != nil {
		fail(w, http.StatusNotFound, "Not found.")
		return
	}
	plans, custs := a.poolUsers(r.Context(), id)
	if len(plans)+len(custs) > 0 {
		fail(w, http.StatusConflict, fmt.Sprintf("%d plans and %d customers present from this pool. Move them first.", len(plans), len(custs)))
		return
	}
	var nums int
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM sec_entries WHERE kind='pool' AND pool_id=?`, id).Scan(&nums)
	if nums > 0 {
		fail(w, http.StatusConflict, fmt.Sprintf("%d caller IDs belong to this pool. Reassign them first.", nums))
		return
	}
	a.DB.ExecContext(r.Context(), `UPDATE sec_policy SET pool_enabled=NULL, pool_id=NULL WHERE pool_id=?`, id)
	a.DB.ExecContext(r.Context(), `DELETE FROM sec_pools WHERE id=?`, id)
	a.tidyPolicy(r.Context())
	a.audit(r, currentUser(r), "security_pool_delete", "Caller ID pool", name)
	ok(w, map[string]bool{"ok": true})
}

func (a *API) secPoolOptions(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT id, pool_name, status FROM sec_pools ORDER BY pool_name`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var n string
		var st int
		rows.Scan(&id, &n, &st)
		out = append(out, map[string]any{"id": id, "pool_name": n, "status": st})
	}
	ok(w, out)
}

// ------------------------------------------------------------------ screening switches

// tidyPolicy drops plan and customer rows that no longer override anything.
func (a *API) tidyPolicy(ctx context.Context) {
	a.DB.ExecContext(ctx, `DELETE FROM sec_policy WHERE scope<>'global' AND callerid_block IS NULL AND callerid_block_action IS NULL
		AND callerid_allow IS NULL AND callerid_allow_action IS NULL AND calling_block IS NULL AND calling_block_action IS NULL
		AND npanxx_allow IS NULL AND npanxx_allow_action IS NULL AND npanxx_block IS NULL AND npanxx_block_action IS NULL
		AND pool_enabled IS NULL AND pool_id IS NULL`)
}

func (a *API) secPolicyGet(w http.ResponseWriter, r *http.Request) {
	kind, _, okk := secKindOf(w, r, true)
	if !okk {
		return
	}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT s.scope, s.scope_id, s.`+kind+`, s.`+kind+`_action,
			COALESCE(p.name, c.name, '')
		FROM sec_policy s LEFT JOIN rate_plans p ON s.scope='plan' AND p.id=s.scope_id LEFT JOIN customers c ON s.scope='customer' AND c.id=s.scope_id
		WHERE s.scope='global' OR s.`+kind+` IS NOT NULL OR s.`+kind+`_action IS NOT NULL ORDER BY s.scope, s.scope_id`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := map[string]any{"global": map[string]any{"on": false, "action": "reject"}, "actions": secActions}
	overrides := []map[string]any{}
	for rows.Next() {
		var scope, name string
		var sid int64
		var on sql.NullInt64
		var action sql.NullString
		if err := rows.Scan(&scope, &sid, &on, &action, &name); err != nil {
			serverError(w, err)
			return
		}
		if scope == "global" {
			out["global"] = map[string]any{"on": on.Int64 == 1, "action": map[bool]string{true: action.String, false: "reject"}[action.String != ""]}
			continue
		}
		row := map[string]any{"scope": scope, "scope_id": sid, "name": name, "on": nil, "action": nil}
		if on.Valid {
			row["on"] = on.Int64 == 1
		}
		if action.Valid {
			row["action"] = action.String
		}
		overrides = append(overrides, row)
	}
	out["overrides"] = overrides
	ok(w, out)
}

func (a *API) secPolicyPut(w http.ResponseWriter, r *http.Request) {
	kind, sk, okk := secKindOf(w, r, true)
	if !okk {
		return
	}
	var in struct {
		Scope   string  `json:"scope"`
		ScopeID int64   `json:"scope_id"`
		On      *bool   `json:"on"`
		Action  *string `json:"action"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	switch in.Scope {
	case "global":
		in.ScopeID = 0
		if in.On == nil {
			fail(w, http.StatusBadRequest, "Say whether the list is enforced.")
			return
		}
	case "plan", "customer":
		ids := []int64{in.ScopeID}
		links := secLinksIn{}
		if in.Scope == "plan" {
			links.PlanIDs = &ids
		} else {
			links.CustomerIDs = &ids
		}
		if err := a.checkTargets(r.Context(), links); err != nil || in.ScopeID <= 0 {
			fail(w, http.StatusBadRequest, "Pick a plan or a customer that exists.")
			return
		}
	default:
		fail(w, http.StatusBadRequest, "Scope must be global, plan or customer.")
		return
	}
	var action any
	if in.Action != nil && *in.Action != "" {
		if !contains(secActions, *in.Action) {
			fail(w, http.StatusBadRequest, "Action must be one of "+strings.Join(secActions, ", ")+".")
			return
		}
		action = *in.Action
	} else if in.Scope == "global" {
		action = "reject"
	}
	var on any
	if in.On != nil {
		on = map[bool]int{true: 1, false: 0}[*in.On]
	}
	if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO sec_policy (scope, scope_id, `+kind+`, `+kind+`_action) VALUES (?,?,?,?)
		ON DUPLICATE KEY UPDATE `+kind+`=VALUES(`+kind+`), `+kind+`_action=VALUES(`+kind+`_action)`, in.Scope, in.ScopeID, on, action); err != nil {
		serverError(w, err)
		return
	}
	a.tidyPolicy(r.Context())
	a.audit(r, currentUser(r), "security_policy", sk.Label, fmt.Sprintf("%s %d on=%v action=%v", in.Scope, in.ScopeID, on, action))
	ok(w, map[string]bool{"ok": true})
}

func (a *API) secPolicyDelete(w http.ResponseWriter, r *http.Request) {
	kind, sk, okk := secKindOf(w, r, true)
	if !okk {
		return
	}
	scope := r.PathValue("scope")
	sid, err := strconv.ParseInt(r.PathValue("sid"), 10, 64)
	if (scope != "plan" && scope != "customer") || err != nil {
		fail(w, http.StatusBadRequest, "Only plan and customer overrides can be removed.")
		return
	}
	a.DB.ExecContext(r.Context(), `UPDATE sec_policy SET `+kind+`=NULL, `+kind+`_action=NULL WHERE scope=? AND scope_id=?`, scope, sid)
	a.tidyPolicy(r.Context())
	a.audit(r, currentUser(r), "security_policy", sk.Label, fmt.Sprintf("%s %d override removed", scope, sid))
	ok(w, map[string]bool{"ok": true})
}
