package api

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/money"
)

// field kinds
const (
	kStr   = "str"
	kInt   = "int"
	kMoney = "money"
	kEnum  = "enum"
	kDate  = "date" // YYYY-MM-DD or empty for none
	kBool  = "bool" // 0 or 1
	kDec   = "dec"  // decimal number such as a percentage
)

type field struct {
	Name     string
	Kind     string
	Required bool
	Enum     []string
	Max      int  // max length for strings
	ReadOnly bool // shown, never written through the generic endpoints
	Filter   bool // allowed as ?name= in lists
	Secret   bool // never sent back; an empty value on update keeps the stored one
	EditOnly bool // sent only to users who may edit the screen; others get "" and secret_hidden (secrets.go)
	Signed   bool // ints and money may be negative
}

// resource is a table edited through the generic list/get/create/update/delete,
// batch-update and CSV-import endpoints.
type resource struct {
	Path       string
	Table      string
	Screen     string // permission key
	Fields     []field
	Search     []string // columns matched by ?q=
	HasCreated bool
	Order      string
	CustCol    string // column holding the customer id ("id" for customers); used to limit staff to their own customers
	Import     bool   // accepts CSV import
	Batch      bool   // accepts batch update
	// Check validates a write before it happens. id is 0 on create.
	Check func(ctx context.Context, r *http.Request, id int64, vals map[string]any) error
	// OnSaved runs after create/update with the old row (nil on create).
	OnSaved func(ctx context.Context, id int64, old map[string]any) error
	// Delete removes one row in place of a plain DELETE.
	Delete func(ctx context.Context, r *http.Request, id int64) error
	// OnDeleted runs after a delete with the deleted row.
	OnDeleted func(ctx context.Context, old map[string]any) error
}

func (res *resource) columns() []string {
	cols := []string{"id"}
	for _, f := range res.Fields {
		cols = append(cols, f.Name)
	}
	if res.HasCreated {
		cols = append(cols, "created_at")
	}
	return cols
}

func (res *resource) field(name string) *field {
	for i := range res.Fields {
		if res.Fields[i].Name == name {
			return &res.Fields[i]
		}
	}
	return nil
}

func quoteCol(c string) string { return "`" + c + "`" }

func (res *resource) scanRows(rows *sql.Rows) ([]map[string]any, error) {
	cols := res.columns()
	var out []map[string]any
	for rows.Next() {
		raw := make([]sql.NullString, len(cols))
		ptrs := make([]any, len(cols))
		for i := range raw {
			ptrs[i] = &raw[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := map[string]any{}
		for i, c := range cols {
			f := res.field(c)
			if f != nil && f.Secret {
				row[c] = ""
				row["has_"+c] = raw[i].Valid && raw[i].String != ""
				continue
			}
			if !raw[i].Valid {
				row[c] = nil
				continue
			}
			v := raw[i].String
			kind := kStr
			if c == "id" {
				kind = kInt
			} else if f != nil {
				kind = f.Kind
			}
			switch kind {
			case kInt, kBool:
				n, _ := strconv.ParseInt(v, 10, 64)
				row[c] = n
			case kDate:
				if len(v) >= 10 {
					v = v[:10]
				}
				row[c] = v
			default:
				row[c] = v
			}
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (res *resource) selectSQL() string {
	q := make([]string, 0)
	for _, c := range res.columns() {
		q = append(q, "t."+quoteCol(c))
	}
	return "SELECT " + strings.Join(q, ",") + " FROM " + res.Table + " t"
}

// scope limits rows to the staff member's own customers when that is set.
func (a *API) scope(r *http.Request, res *resource) (string, []any) {
	u := currentUser(r)
	if u == nil || !u.OwnOnly || res.CustCol == "" {
		return "", nil
	}
	return " AND t." + quoteCol(res.CustCol) + " IN (SELECT id FROM customers WHERE account_manager_id=?)", []any{u.ID}
}

// ownsCustomer is false when a staff member limited to their own customers asks for someone else's.
// Their deleted customers stay theirs: the money history of those can still be opened.
func (a *API) ownsCustomer(r *http.Request, custID int64) bool {
	u := currentUser(r)
	if u == nil || !u.OwnOnly {
		return true
	}
	var n int
	a.DB.QueryRowContext(r.Context(), `SELECT (SELECT COUNT(*) FROM customers WHERE id=? AND account_manager_id=?)
		+ (SELECT COUNT(*) FROM deleted_customers WHERE id=? AND account_manager_id=?)`, custID, u.ID, custID, u.ID).Scan(&n)
	return n > 0
}

func (a *API) list(res *resource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		where, args := []string{"1=1"}, []any{}
		qv := r.URL.Query()
		if q := strings.TrimSpace(qv.Get("q")); q != "" && len(res.Search) > 0 {
			var or []string
			for _, c := range res.searchCols(r) {
				or = append(or, "t."+quoteCol(c)+" LIKE ?")
				args = append(args, "%"+q+"%")
			}
			where = append(where, "("+strings.Join(or, " OR ")+")")
		}
		// every filter takes a comma list (?status=active,suspended) and matches ANY of its values
		for i := range res.Fields {
			f := &res.Fields[i]
			if !f.Filter {
				continue
			}
			vals, err := listValues(qv, f.Name)
			if badFilter(w, err) {
				return
			}
			if len(vals) == 0 {
				continue
			}
			cond, ca, err := filterCond(f, vals)
			if badFilter(w, err) {
				return
			}
			where, args = append(where, cond), append(args, ca...)
		}
		sw, sa := a.scope(r, res)
		limit := clampInt(qv.Get("limit"), 50, 1, 1000)
		offset := clampInt(qv.Get("offset"), 0, 0, 1<<30)
		w2 := " WHERE " + strings.Join(where, " AND ") + sw
		args = append(args, sa...)
		var total int64
		if err := a.DB.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM "+res.Table+" t"+w2, args...).Scan(&total); err != nil {
			serverError(w, err)
			return
		}
		order := res.Order
		if order == "" {
			order = "id DESC"
		}
		rows, err := a.DB.QueryContext(r.Context(), res.selectSQL()+w2+" ORDER BY t."+order+" LIMIT ? OFFSET ?", append(args, limit, offset)...)
		if err != nil {
			serverError(w, err)
			return
		}
		defer rows.Close()
		list, err := res.scanRows(rows)
		if err != nil {
			serverError(w, err)
			return
		}
		if list == nil {
			list = []map[string]any{}
		}
		res.hideSecrets(r, list...)
		ok(w, map[string]any{"rows": list, "total": total})
	}
}

func (a *API) getRow(ctx context.Context, res *resource, id int64) (map[string]any, error) {
	rows, err := a.DB.QueryContext(ctx, res.selectSQL()+" WHERE t.id=?", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, err := res.scanRows(rows)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return list[0], nil
}

// rowCustomer is the customer a row belongs to, for the own-customers check.
func (res *resource) rowCustomer(row map[string]any) int64 {
	if res.CustCol == "" || row == nil {
		return 0
	}
	return intOf(row[res.CustCol])
}

func (a *API) get(res *resource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, okID := pathID(w, r)
		if !okID {
			return
		}
		row, err := a.getRow(r.Context(), res, id)
		if err != nil {
			serverError(w, err)
			return
		}
		if row == nil || (res.CustCol != "" && !a.ownsCustomer(r, res.rowCustomer(row))) {
			fail(w, http.StatusNotFound, "Not found.")
			return
		}
		res.hideSecrets(r, row)
		ok(w, row)
	}
}

// values validates input into column -> value. create=true enforces required fields.
func (res *resource) values(in map[string]json.RawMessage, create bool) (map[string]any, error) {
	out := map[string]any{}
	// a row read while its secrets were hidden and sent back whole: the empty values are not a change
	hidden := string(in["secret_hidden"]) == "true"
	for _, f := range res.Fields {
		raw, present := in[f.Name]
		if f.ReadOnly || (hidden && f.EditOnly && !create) {
			continue
		}
		if !present {
			if create && f.Required {
				return nil, fmt.Errorf("%s is required", label(f.Name))
			}
			continue
		}
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, fmt.Errorf("%s: bad value", label(f.Name))
		}
		if f.Secret && (v == nil || strings.TrimSpace(fmt.Sprint(v)) == "") {
			continue // keep the stored secret
		}
		val, err := f.parse(v)
		if err != nil {
			return nil, err
		}
		if val == skipValue {
			continue
		}
		out[f.Name] = val
	}
	return out, nil
}

type skipT struct{}

var skipValue = skipT{}

// parse checks one value against its field.
func (f *field) parse(v any) (any, error) {
	if v == nil {
		if f.Required {
			return nil, fmt.Errorf("%s is required", label(f.Name))
		}
		if f.Kind == kStr || f.Kind == kEnum {
			return "", nil
		}
		return nil, nil
	}
	switch f.Kind {
	case kStr, kEnum:
		s := strings.TrimSpace(fmt.Sprint(v))
		if f.Required && s == "" {
			return nil, fmt.Errorf("%s is required", label(f.Name))
		}
		if f.Max > 0 && len(s) > f.Max {
			return nil, fmt.Errorf("%s is longer than %d characters", label(f.Name), f.Max)
		}
		if f.Kind == kEnum && !contains(f.Enum, s) {
			if s == "" && !f.Required {
				return skipValue, nil
			}
			return nil, fmt.Errorf("%s must be one of: %s", label(f.Name), strings.Join(f.Enum, ", "))
		}
		return s, nil
	case kInt, kBool:
		var n int64
		switch t := v.(type) {
		case float64:
			n = int64(t)
		case bool:
			if t {
				n = 1
			}
		case string:
			t = strings.TrimSpace(t)
			if t == "" {
				if f.Required {
					return nil, fmt.Errorf("%s is required", label(f.Name))
				}
				if f.Kind == kBool {
					return int64(0), nil
				}
				return nil, nil
			}
			if f.Kind == kBool && (t == "true" || t == "yes") {
				n = 1
				break
			}
			if f.Kind == kBool && (t == "false" || t == "no") {
				break
			}
			p, err := strconv.ParseInt(t, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("%s must be a whole number", label(f.Name))
			}
			n = p
		default:
			return nil, fmt.Errorf("%s must be a whole number", label(f.Name))
		}
		if f.Kind == kBool && n != 0 {
			n = 1
		}
		if n < 0 && !f.Signed {
			return nil, fmt.Errorf("%s cannot be negative", label(f.Name))
		}
		return n, nil
	case kMoney:
		var m money.Micro
		switch t := v.(type) {
		case float64:
			m = money.FromFloat(t)
		case string:
			if strings.TrimSpace(t) == "" && !f.Required {
				return "0", nil
			}
			p, err := money.Parse(t)
			if err != nil {
				return nil, fmt.Errorf("%s must be an amount like 0.0125", label(f.Name))
			}
			m = p
		default:
			return nil, fmt.Errorf("%s must be an amount", label(f.Name))
		}
		if m < 0 && !f.Signed {
			return nil, fmt.Errorf("%s cannot be negative", label(f.Name))
		}
		return m.String(), nil
	case kDec:
		var x float64
		switch t := v.(type) {
		case float64:
			x = t
		case string:
			if strings.TrimSpace(t) == "" {
				return "0", nil
			}
			p, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
			if err != nil {
				return nil, fmt.Errorf("%s must be a number", label(f.Name))
			}
			x = p
		default:
			return nil, fmt.Errorf("%s must be a number", label(f.Name))
		}
		if x < 0 {
			return nil, fmt.Errorf("%s cannot be negative", label(f.Name))
		}
		return strconv.FormatFloat(x, 'f', 3, 64), nil
	case kDate:
		s := strings.TrimSpace(fmt.Sprint(v))
		if s == "" {
			return nil, nil
		}
		if _, err := time.Parse("2006-01-02", s); err != nil {
			return nil, fmt.Errorf("%s must be a date like 2027-01-31", label(f.Name))
		}
		return s, nil
	}
	return nil, fmt.Errorf("%s: unknown field kind", f.Name)
}

func (a *API) insertRow(ctx context.Context, r *http.Request, res *resource, vals map[string]any) (int64, error) {
	if res.CustCol == "customer_id" {
		if cid, ok := vals["customer_id"].(int64); ok && !a.ownsCustomer(r, cid) {
			return 0, errNotOwn
		}
	}
	if res.Check != nil {
		if err := res.Check(ctx, r, 0, vals); err != nil {
			return 0, err
		}
	}
	cols, ph, args := []string{}, []string{}, []any{}
	for k, v := range vals {
		cols = append(cols, quoteCol(k))
		ph = append(ph, "?")
		args = append(args, v)
	}
	if res.Path == "customers" && currentUser(r) != nil && currentUser(r).OwnOnly {
		cols, ph, args = append(cols, "`account_manager_id`"), append(ph, "?"), append(args, currentUser(r).ID)
	}
	result, err := a.DB.ExecContext(ctx, "INSERT INTO "+res.Table+" ("+strings.Join(cols, ",")+") VALUES ("+strings.Join(ph, ",")+")", args...)
	if err != nil {
		return 0, err
	}
	id, _ := result.LastInsertId()
	if res.OnSaved != nil {
		if err := res.OnSaved(ctx, id, nil); err != nil {
			return id, err
		}
	}
	return id, nil
}

var errNotOwn = errors.New("That customer is not one of yours.")

// checkError reports a validation problem from Check in plain words: a 400, or the code it names.
type checkError struct {
	msg  string
	code int
}

func (e checkError) Error() string { return e.msg }

func badInput(format string, args ...any) error { return checkError{msg: fmt.Sprintf(format, args...)} }

// badConflict is badInput for a value that does not go with what is stored: a 409.
func badConflict(format string, args ...any) error {
	return checkError{msg: fmt.Sprintf(format, args...), code: http.StatusConflict}
}

func (a *API) writeError(w http.ResponseWriter, err error) {
	var ce checkError
	switch {
	case errors.As(err, &ce):
		fail(w, cmp.Or(ce.code, http.StatusBadRequest), ce.msg)
	case errors.Is(err, errNotOwn):
		fail(w, http.StatusForbidden, err.Error())
	case errors.Is(err, errCustomerGone):
		fail(w, http.StatusConflict, err.Error())
	default:
		dbError(w, err)
	}
}

func (a *API) create(res *resource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in map[string]json.RawMessage
		if !readJSON(w, r, &in) {
			return
		}
		vals, err := res.values(in, true)
		if err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		id, err := a.insertRow(r.Context(), r, res, vals)
		if err != nil {
			a.writeError(w, err)
			return
		}
		a.audit(r, currentUser(r), "create", fmt.Sprintf("%s #%d", res.Path, id), "")
		row, _ := a.getRow(r.Context(), res, id)
		w.WriteHeader(http.StatusCreated)
		ok(w, row)
	}
}

func (a *API) updateRow(ctx context.Context, r *http.Request, res *resource, id int64, vals map[string]any) (map[string]any, error) {
	old, err := a.getRow(ctx, res, id)
	if err != nil {
		return nil, err
	}
	if old == nil || (res.CustCol != "" && !a.ownsCustomer(r, res.rowCustomer(old))) {
		return nil, sql.ErrNoRows
	}
	if cid, ok := vals["customer_id"].(int64); ok && res.CustCol == "customer_id" && !a.ownsCustomer(r, cid) {
		return nil, errNotOwn
	}
	if res.Check != nil {
		if err := res.Check(ctx, r, id, vals); err != nil {
			return nil, err
		}
	}
	if len(vals) > 0 {
		sets, args := []string{}, []any{}
		for k, v := range vals {
			sets = append(sets, quoteCol(k)+"=?")
			args = append(args, v)
		}
		args = append(args, id)
		if _, err := a.DB.ExecContext(ctx, "UPDATE "+res.Table+" SET "+strings.Join(sets, ",")+" WHERE id=?", args...); err != nil {
			return nil, err
		}
	}
	if res.OnSaved != nil {
		if err := res.OnSaved(ctx, id, old); err != nil {
			return nil, err
		}
	}
	return old, nil
}

func (a *API) update(res *resource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, okID := pathID(w, r)
		if !okID {
			return
		}
		var in map[string]json.RawMessage
		if !readJSON(w, r, &in) {
			return
		}
		vals, err := res.values(in, false)
		if err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		if _, err := a.updateRow(r.Context(), r, res, id, vals); err != nil {
			if err == sql.ErrNoRows {
				fail(w, http.StatusNotFound, "Not found.")
				return
			}
			a.writeError(w, err)
			return
		}
		a.audit(r, currentUser(r), "update", fmt.Sprintf("%s #%d", res.Path, id), strings.Join(keys(vals), ","))
		row, _ := a.getRow(r.Context(), res, id)
		ok(w, row)
	}
}

func (a *API) deleteRow(r *http.Request, res *resource, id int64) error {
	if res.Delete != nil {
		return res.Delete(r.Context(), r, id)
	}
	_, err := a.DB.ExecContext(r.Context(), "DELETE FROM "+res.Table+" WHERE id=?", id)
	return err
}

func (a *API) remove(res *resource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, okID := pathID(w, r)
		if !okID {
			return
		}
		old, err := a.getRow(r.Context(), res, id)
		if err != nil || old == nil || (res.CustCol != "" && !a.ownsCustomer(r, res.rowCustomer(old))) {
			fail(w, http.StatusNotFound, "Not found.")
			return
		}
		if err := a.deleteRow(r, res, id); err != nil {
			a.writeError(w, err)
			return
		}
		if res.OnDeleted != nil {
			if err := res.OnDeleted(r.Context(), old); err != nil {
				serverError(w, err)
				return
			}
		}
		a.audit(r, currentUser(r), "delete", fmt.Sprintf("%s #%d", res.Path, id), "")
		ok(w, map[string]bool{"ok": true})
	}
}

// batch sets the same values on many rows: {"ids":[1,2,3],"set":{"status":"disabled"}}.
// "delete": true removes them instead.
func (a *API) batch(res *resource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			IDs    []int64                    `json:"ids"`
			Set    map[string]json.RawMessage `json:"set"`
			Delete bool                       `json:"delete"`
		}
		if !readJSON(w, r, &in) {
			return
		}
		if len(in.IDs) == 0 || len(in.IDs) > 5000 {
			fail(w, http.StatusBadRequest, "Choose between 1 and 5000 rows.")
			return
		}
		var vals map[string]any
		if !in.Delete {
			var err error
			vals, err = res.values(in.Set, false)
			if err != nil {
				fail(w, http.StatusBadRequest, err.Error())
				return
			}
			for k := range vals {
				if f := res.field(k); f != nil && (f.Name == "username" || f.Name == "prefix" || f.Name == "code") {
					fail(w, http.StatusBadRequest, label(k)+" must be different on every row, so it cannot be set in a batch.")
					return
				}
			}
			if len(vals) == 0 {
				fail(w, http.StatusBadRequest, "Choose at least one field to change.")
				return
			}
		}
		done, skipped := 0, 0
		var firstErr string
		for _, id := range in.IDs {
			var err error
			if in.Delete {
				old, gerr := a.getRow(r.Context(), res, id)
				if gerr != nil || old == nil || (res.CustCol != "" && !a.ownsCustomer(r, res.rowCustomer(old))) {
					skipped++
					continue
				}
				if err = a.deleteRow(r, res, id); err == nil && res.OnDeleted != nil {
					err = res.OnDeleted(r.Context(), old)
				}
			} else {
				_, err = a.updateRow(r.Context(), r, res, id, vals)
			}
			if err != nil {
				skipped++
				if firstErr == "" {
					firstErr = err.Error()
					var ce checkError
					if !errors.As(err, &ce) && err != sql.ErrNoRows {
						firstErr = "a row could not be changed (see the server log)"
					}
				}
				continue
			}
			done++
		}
		action := "batch_update"
		if in.Delete {
			action = "batch_delete"
		}
		a.audit(r, currentUser(r), action, res.Path, fmt.Sprintf("%d rows %s", done, strings.Join(keys(vals), ",")))
		ok(w, map[string]any{"changed": done, "skipped": skipped, "first_error": firstErr})
	}
}

// importCSV adds rows from a CSV whose first line names the fields.
// Rows with errors are reported by line; the good rows are kept.
func (a *API) importCSV(res *resource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rd := csv.NewReader(io.LimitReader(r.Body, 20<<20))
		rd.FieldsPerRecord = -1
		rd.TrimLeadingSpace = true
		head, err := rd.Read()
		if err != nil {
			fail(w, http.StatusBadRequest, "The file is empty or not CSV.")
			return
		}
		for i, h := range head {
			h = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))
			if res.field(h) == nil || res.field(h).ReadOnly {
				fail(w, http.StatusBadRequest, fmt.Sprintf("Column %q is not a field here. Use: %s.", h, strings.Join(res.importable(), ", ")))
				return
			}
			head[i] = h
		}
		// fixed values from the query, e.g. ?customer_id=5
		fixed := map[string]string{}
		for k, v := range r.URL.Query() {
			if f := res.field(k); f != nil && f.Filter && len(v) > 0 {
				fixed[k] = v[0]
			}
		}
		added, line := 0, 1
		var problems []string
		for {
			rec, err := rd.Read()
			if err == io.EOF {
				break
			}
			line++
			if err != nil {
				problems = append(problems, fmt.Sprintf("line %d: %v", line, err))
				break
			}
			in := map[string]json.RawMessage{}
			for i, h := range head {
				if i < len(rec) {
					b, _ := json.Marshal(strings.TrimSpace(rec[i]))
					in[h] = b
				}
			}
			for k, v := range fixed {
				b, _ := json.Marshal(v)
				in[k] = b
			}
			vals, err := res.values(in, true)
			if err == nil {
				_, err = a.insertRow(r.Context(), r, res, vals)
			}
			if err != nil {
				msg := err.Error()
				var ce checkError
				if !errors.As(err, &ce) && !strings.Contains(msg, "required") && !strings.Contains(msg, "must") && !strings.Contains(msg, "longer") {
					msg = "could not be saved (duplicate or invalid link)"
				}
				if len(problems) < 50 {
					problems = append(problems, fmt.Sprintf("line %d: %s", line, msg))
				}
				continue
			}
			added++
		}
		a.audit(r, currentUser(r), "import", res.Path, fmt.Sprintf("%d rows, %d problems", added, len(problems)))
		ok(w, map[string]any{"added": added, "problems": problems})
	}
}

func (res *resource) importable() []string {
	var out []string
	for _, f := range res.Fields {
		if !f.ReadOnly {
			out = append(out, f.Name)
		}
	}
	return out
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func label(col string) string {
	s := strings.ReplaceAll(col, "_", " ")
	s = strings.TrimSuffix(s, " id")
	if s == "" {
		return col
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func clampInt(s string, def, lo, hi int) int {
	v, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
