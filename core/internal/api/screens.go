package api

import (
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"anycall-switch/internal/clock"
	"anycall-switch/internal/currency"
	"anycall-switch/internal/money"
	"anycall-switch/internal/store"
	"anycall-switch/internal/text"
)

// ---------------------------------------------------------------- routing

func (a *API) groupCarriers(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT c.id, c.name, c.host, c.status, rc.priority, rc.weight
		FROM route_group_carriers rc JOIN carriers c ON c.id=rc.carrier_id WHERE rc.route_group_id=? ORDER BY rc.priority, c.id`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var cid int64
		var name, host, status string
		var prio, weight int
		rows.Scan(&cid, &name, &host, &status, &prio, &weight)
		out = append(out, map[string]any{"carrier_id": cid, "name": name, "host": host, "status": status, "priority": prio, "weight": weight})
	}
	ok(w, out)
}

func (a *API) setGroupCarriers(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var in []struct {
		CarrierID int64 `json:"carrier_id"`
		Priority  int   `json:"priority"`
		Weight    int   `json:"weight"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(), `DELETE FROM route_group_carriers WHERE route_group_id=?`, id); err != nil {
		serverError(w, err)
		return
	}
	for i, c := range in {
		p := c.Priority
		if p <= 0 {
			p = i + 1
		}
		wt := c.Weight
		if wt <= 0 {
			wt = 1
		}
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO route_group_carriers (route_group_id, carrier_id, priority, weight) VALUES (?,?,?,?)`, id, c.CarrierID, p, wt); err != nil {
			dbError(w, err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, currentUser(r), "update", fmt.Sprintf("route-groups #%d carriers", id), strconv.Itoa(len(in)))
	a.groupCarriers(w, r)
}

// importRates loads a CSV: prefix,description,rate[,connect_fee],increment,min_seconds.
// A header row is skipped. ?mode=replace removes rates that are not in the file.
func (a *API) importRates(table, owner string, hasFee bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, okID := pathID(w, r)
		if !okID {
			return
		}
		rd := csv.NewReader(io.LimitReader(r.Body, 50<<20))
		rd.FieldsPerRecord = -1
		rd.TrimLeadingSpace = true
		type row struct {
			prefix, desc, rate, fee string
			inc, min                int
		}
		var list []row
		line := 0
		for {
			rec, err := rd.Read()
			if err == io.EOF {
				break
			}
			line++
			if err != nil {
				fail(w, http.StatusBadRequest, fmt.Sprintf("Line %d: %v", line, err))
				return
			}
			if len(rec) < 3 {
				fail(w, http.StatusBadRequest, fmt.Sprintf("Line %d needs at least prefix, description and rate.", line))
				return
			}
			prefix := strings.TrimPrefix(strings.TrimSpace(rec[0]), "+")
			if line == 1 && !isDigits(prefix) {
				continue // header
			}
			if !isDigits(prefix) || len(prefix) > 20 {
				fail(w, http.StatusBadRequest, fmt.Sprintf("Line %d: prefix %q must be digits only.", line, rec[0]))
				return
			}
			rt, err := money.Parse(rec[2])
			if err != nil || rt < 0 {
				fail(w, http.StatusBadRequest, fmt.Sprintf("Line %d: rate %q is not an amount.", line, rec[2]))
				return
			}
			x := row{prefix: prefix, desc: trimTo(strings.TrimSpace(rec[1]), 80), rate: rt.String(), fee: "0", inc: 60, min: 0}
			rest := rec[3:]
			if hasFee && len(rest) > 0 {
				if f, err := money.Parse(rest[0]); err == nil {
					x.fee = f.String()
				}
				rest = rest[1:]
			}
			if len(rest) > 0 {
				if v, err := strconv.Atoi(strings.TrimSpace(rest[0])); err == nil && v > 0 {
					x.inc = v
				}
			}
			if len(rest) > 1 {
				if v, err := strconv.Atoi(strings.TrimSpace(rest[1])); err == nil && v >= 0 {
					x.min = v
				}
			}
			list = append(list, x)
		}
		if len(list) == 0 {
			fail(w, http.StatusBadRequest, "The file has no rates.")
			return
		}
		tx, err := a.DB.BeginTx(r.Context(), nil)
		if err != nil {
			serverError(w, err)
			return
		}
		defer tx.Rollback()
		replace := r.URL.Query().Get("mode") == "replace"
		if replace {
			if _, err := tx.ExecContext(r.Context(), "DELETE FROM "+table+" WHERE "+owner+"=?", id); err != nil {
				serverError(w, err)
				return
			}
		}
		cols := owner + ", prefix, description, rate, increment, min_seconds"
		n := 6
		if hasFee {
			cols += ", connect_fee"
			n = 7
		}
		ph := "(" + strings.TrimSuffix(strings.Repeat("?,", n), ",") + ")"
		upd := " ON DUPLICATE KEY UPDATE description=VALUES(description), rate=VALUES(rate), increment=VALUES(increment), min_seconds=VALUES(min_seconds)"
		if hasFee {
			upd += ", connect_fee=VALUES(connect_fee)"
		}
		for start := 0; start < len(list); start += 500 {
			end := min(start+500, len(list))
			var phs []string
			var args []any
			for _, x := range list[start:end] {
				phs = append(phs, ph)
				args = append(args, id, x.prefix, x.desc, x.rate, x.inc, x.min)
				if hasFee {
					args = append(args, x.fee)
				}
			}
			if _, err := tx.ExecContext(r.Context(), "INSERT INTO "+table+" ("+cols+") VALUES "+strings.Join(phs, ",")+upd, args...); err != nil {
				dbError(w, err)
				return
			}
		}
		if err := tx.Commit(); err != nil {
			serverError(w, err)
			return
		}
		a.audit(r, currentUser(r), "import_rates", fmt.Sprintf("%s %s=%d", table, owner, id), strconv.Itoa(len(list)))
		ok(w, map[string]any{"imported": len(list), "replaced": replace})
	}
}

// ---------------------------------------------------------------- settings, audit, staff

// settingKeys lists what the Settings screen may change and how each value is checked.
var settingKeys = map[string]string{
	"company_name":              "str",
	"company_address":           "text",
	"timezone":                  "timezone",
	"failover_sip_codes":        "codes",
	"max_call_seconds":          "int",
	"cdr_keep_days":             "int",
	"cdr_archive_days":          "int0",
	"block_negative_margin":     "bool",
	"backup_hour":               "hour",
	"backup_keep":               "int",
	"smtp_host":                 "str",
	"smtp_port":                 "int",
	"smtp_user":                 "str",
	"smtp_password":             "secret",
	"smtp_from":                 "str",
	"smtp_security":             "security",
	"telegram_bot_token":        "secret",
	"portal_url":                "url",
	"invoice_prefix":            "str",
	"invoice_next":              "int",
	"default_low_balance_alert": "money",
	"carrier_health_since":      "time",
}

func (a *API) getSettings(w http.ResponseWriter, r *http.Request) {
	s, err := store.Settings(r.Context(), a.DB)
	if err != nil {
		serverError(w, err)
		return
	}
	out := map[string]any{}
	for k, kind := range settingKeys {
		if kind == "secret" {
			out[k] = ""
			out["has_"+k] = s[k] != ""
			continue
		}
		out[k] = s[k]
		if _, saved := s[k]; !saved && settingDefaults[k] != "" {
			out[k] = settingDefaults[k]
		}
	}
	out["currency"], out["usd_rate"] = currency.Code(), currency.Rate() // changed through settings/currency only
	ok(w, out)
}

func (a *API) putSettings(w http.ResponseWriter, r *http.Request) {
	var in map[string]string
	if !readJSON(w, r, &in) {
		return
	}
	for k, v := range in {
		kind, known := settingKeys[k]
		if !known {
			fail(w, http.StatusBadRequest, "Unknown setting "+k+".")
			return
		}
		v = strings.TrimSpace(v)
		switch kind {
		case "int":
			if n, err := strconv.Atoi(v); err != nil || n <= 0 {
				fail(w, http.StatusBadRequest, label(k)+" must be a positive whole number.")
				return
			}
		case "int0":
			if n, err := strconv.Atoi(v); err != nil || n < 0 {
				fail(w, http.StatusBadRequest, label(k)+" must be 0 (off) or a positive whole number.")
				return
			}
		case "hour":
			if n, err := strconv.Atoi(v); err != nil || n < 0 || n > 23 {
				fail(w, http.StatusBadRequest, label(k)+" must be an hour from 0 to 23.")
				return
			}
		case "bool":
			if v != "0" && v != "1" {
				fail(w, http.StatusBadRequest, label(k)+" must be 0 or 1.")
				return
			}
		case "codes":
			for _, c := range strings.Split(v, ",") {
				if n, err := strconv.Atoi(strings.TrimSpace(c)); c != "" && (err != nil || n < 300 || n > 699) {
					fail(w, http.StatusBadRequest, "SIP codes must be numbers between 300 and 699, separated by commas.")
					return
				}
			}
		case "security":
			if v != "none" && v != "starttls" && v != "tls" {
				fail(w, http.StatusBadRequest, "Mail security must be none, starttls or tls.")
				return
			}
		case "timezone":
			if clock.Check(v) != nil {
				fail(w, http.StatusBadRequest, "Choose a time zone from the list, for example Asia/Kolkata.")
				return
			}
		case "money":
			m, err := money.Parse(orZero(v))
			if err != nil || m < 0 {
				fail(w, http.StatusBadRequest, label(k)+" must be an amount like 1 or 2.50.")
				return
			}
			v = m.String()
		case "url":
			if v != "" && !strings.HasPrefix(v, "https://") && !strings.HasPrefix(v, "http://") {
				fail(w, http.StatusBadRequest, "The portal address must start with https://")
				return
			}
			v = strings.TrimRight(trimTo(v, 200), "/")
		case "time":
			if v != "" {
				if _, err := time.Parse(time.RFC3339, v); err != nil {
					fail(w, http.StatusBadRequest, label(k)+" must be a time like 2027-01-31T10:00:00Z.")
					return
				}
			}
		case "secret":
			if v == "" {
				delete(in, k) // empty keeps the stored secret
				continue
			}
			if v == "-" {
				v = "" // "-" clears it
			}
			v = trimTo(v, 255)
		case "text":
			v = trimTo(v, 500)
		default:
			v = trimTo(v, 160)
		}
		in[k] = v
	}
	for k, v := range in {
		if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO settings (k, v) VALUES (?, ?) ON DUPLICATE KEY UPDATE v=VALUES(v)`, k, v); err != nil {
			serverError(w, err)
			return
		}
		shown := v
		if settingKeys[k] == "secret" {
			shown = "(changed)"
		}
		a.audit(r, currentUser(r), "setting", k, shown)
	}
	a.settingsSaved(in)
	a.getSettings(w, r)
}

func (a *API) auditList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := clampInt(q.Get("limit"), 100, 1, 500)
	where, args := "1=1", []any{}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		where += " AND (username LIKE ? OR action LIKE ? OR target LIKE ?)"
		args = append(args, "%"+v+"%", "%"+v+"%", "%"+v+"%")
	}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT id, username, action, target, COALESCE(detail,''), ip, created_at FROM audit_log WHERE `+where+` ORDER BY id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var user, action, target, detail, ip string
		var at time.Time
		rows.Scan(&id, &user, &action, &target, &detail, &ip, &at)
		out = append(out, map[string]any{"id": id, "username": user, "action": action, "target": target, "detail": detail, "ip": ip, "created_at": at})
	}
	ok(w, out)
}

func (a *API) listAdmins(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT a.id, a.username, a.name, a.email, a.role, a.role_id, COALESCE(sr.name,''), a.own_customers_only,
			a.status, a.must_change_password, a.last_login_at, a.created_at,
			(SELECT COUNT(*) FROM customers c WHERE c.account_manager_id=a.id)
		FROM admin_users a LEFT JOIN staff_roles sr ON sr.id=a.role_id ORDER BY a.id`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, managed int64
		var user, name, email, role, roleName, status string
		var roleID sql.NullInt64
		var own, mc bool
		var last sql.NullTime
		var created time.Time
		rows.Scan(&id, &user, &name, &email, &role, &roleID, &roleName, &own, &status, &mc, &last, &created, &managed)
		row := map[string]any{"id": id, "username": user, "name": name, "email": email, "role": role, "role_id": nil, "role_name": roleName,
			"own_customers_only": own, "status": status, "must_change_password": mc, "created_at": created, "last_login_at": nil, "customers": managed}
		if roleID.Valid {
			row["role_id"] = roleID.Int64
		}
		if last.Valid {
			row["last_login_at"] = last.Time
		}
		out = append(out, row)
	}
	ok(w, out)
}

type staffInput struct {
	Username    string  `json:"username"`
	Name        *string `json:"name"`
	Email       *string `json:"email"`
	Password    string  `json:"password"`
	Role        string  `json:"role"`
	RoleID      *int64  `json:"role_id"`
	OwnOnly     *bool   `json:"own_customers_only"`
	Status      string  `json:"status"`
	NewPassword string  `json:"new_password"`
}

func (a *API) createAdmin(w http.ResponseWriter, r *http.Request) {
	var in staffInput
	if !readJSON(w, r, &in) {
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	if !reUsername.MatchString(in.Username) {
		fail(w, http.StatusBadRequest, "Username must be 3 to 40 letters, digits, dots, dashes or underscores.")
		return
	}
	if len(in.Password) < minPasswordLen {
		fail(w, http.StatusBadRequest, "Use at least 10 characters for the password.")
		return
	}
	if in.Role == "" {
		in.Role = "support"
	}
	if !contains([]string{"admin", "manager", "support"}, in.Role) {
		fail(w, http.StatusBadRequest, "Role must be admin, manager or support.")
		return
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte(in.Password), 12)
	email := ""
	if in.Email != nil {
		email = trimTo(strings.TrimSpace(*in.Email), 160)
	}
	res, err := a.DB.ExecContext(r.Context(), `INSERT INTO admin_users (username, email, password_hash, role, must_change_password) VALUES (?,?,?,?,1)`,
		in.Username, email, string(hash), in.Role)
	if err != nil {
		dbError(w, err)
		return
	}
	id, _ := res.LastInsertId()
	if err := a.applyStaff(r, id, in); err != nil {
		a.writeError(w, err)
		return
	}
	a.audit(r, currentUser(r), "create", "staff "+in.Username, in.Role)
	a.listAdmins(w, r)
}

func (a *API) applyStaff(r *http.Request, id int64, in staffInput) error {
	ctx := r.Context()
	if in.RoleID != nil {
		var v any
		if *in.RoleID > 0 {
			var n int
			a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM staff_roles WHERE id=?`, *in.RoleID).Scan(&n)
			if n == 0 {
				return badInput("That custom role does not exist.")
			}
			v = *in.RoleID
		}
		if _, err := a.DB.ExecContext(ctx, `UPDATE admin_users SET role_id=? WHERE id=?`, v, id); err != nil {
			return err
		}
	}
	if in.OwnOnly != nil {
		if _, err := a.DB.ExecContext(ctx, `UPDATE admin_users SET own_customers_only=? WHERE id=?`, *in.OwnOnly, id); err != nil {
			return err
		}
	}
	if in.Name != nil {
		if _, err := a.DB.ExecContext(ctx, `UPDATE admin_users SET name=? WHERE id=?`, trimTo(strings.TrimSpace(*in.Name), 80), id); err != nil {
			return err
		}
	}
	if in.Email != nil {
		e := trimTo(strings.TrimSpace(*in.Email), 160)
		if e != "" && !strings.Contains(e, "@") {
			return badInput("Email must be an address like name@example.com.")
		}
		if _, err := a.DB.ExecContext(ctx, `UPDATE admin_users SET email=? WHERE id=?`, e, id); err != nil {
			return err
		}
	}
	return nil
}

func (a *API) updateAdmin(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var in staffInput
	if !readJSON(w, r, &in) {
		return
	}
	self := id == currentUser(r).ID
	if self && (in.Role != "" || in.Status != "" || in.RoleID != nil || in.OwnOnly != nil) {
		fail(w, http.StatusBadRequest, "You cannot change your own role, scope or status.")
		return
	}
	if in.Role != "" {
		if !contains([]string{"admin", "manager", "support"}, in.Role) {
			fail(w, http.StatusBadRequest, "Role must be admin, manager or support.")
			return
		}
		a.DB.ExecContext(r.Context(), `UPDATE admin_users SET role=? WHERE id=?`, in.Role, id)
	}
	if in.Status != "" {
		if in.Status != "active" && in.Status != "disabled" {
			fail(w, http.StatusBadRequest, "Status must be active or disabled.")
			return
		}
		a.DB.ExecContext(r.Context(), `UPDATE admin_users SET status=? WHERE id=?`, in.Status, id)
		if in.Status == "disabled" {
			a.DB.ExecContext(r.Context(), `DELETE FROM sessions WHERE user_id=?`, id)
		}
	}
	if in.NewPassword != "" {
		if self {
			fail(w, http.StatusBadRequest, "Change your own password from your account menu.")
			return
		}
		if len(in.NewPassword) < minPasswordLen {
			fail(w, http.StatusBadRequest, "Use at least 10 characters for the password.")
			return
		}
		hash, _ := bcrypt.GenerateFromPassword([]byte(in.NewPassword), 12)
		a.DB.ExecContext(r.Context(), `UPDATE admin_users SET password_hash=?, must_change_password=1 WHERE id=?`, string(hash), id)
		a.DB.ExecContext(r.Context(), `DELETE FROM sessions WHERE user_id=?`, id)
	}
	if err := a.applyStaff(r, id, in); err != nil {
		a.writeError(w, err)
		return
	}
	a.audit(r, currentUser(r), "update", fmt.Sprintf("staff #%d", id), strings.TrimSpace(in.Role+" "+in.Status))
	a.listAdmins(w, r)
}

// deleteAdmin removes a staff account. Nobody deletes themselves, and the last active full admin
// (built-in role admin, no custom role) stays, so the switch never loses its owner.
func (a *API) deleteAdmin(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	if id == currentUser(r).ID {
		fail(w, http.StatusBadRequest, "You cannot delete your own account.")
		return
	}
	ctx := r.Context()
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	var user, role, status string
	var roleID sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT username, role, role_id, status FROM admin_users WHERE id=? FOR UPDATE`, id).Scan(&user, &role, &roleID, &status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, http.StatusNotFound, "No such staff account.")
			return
		}
		serverError(w, err)
		return
	}
	if role == "admin" && !roleID.Valid && status == "active" {
		var others int
		// lock every full admin row so two deletes at once cannot remove the last two
		tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT id FROM admin_users WHERE role='admin' AND role_id IS NULL AND status='active' AND id<>? FOR UPDATE) x`, id).Scan(&others)
		if others == 0 {
			fail(w, http.StatusBadRequest, "This is the last full admin. Make someone else an admin first.")
			return
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE customers SET account_manager_id=NULL WHERE account_manager_id=?`, id); err != nil {
		serverError(w, err)
		return
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM admin_users WHERE id=?`, id); err != nil {
		dbError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, currentUser(r), "delete", "staff "+user, role)
	a.listAdmins(w, r)
}

// ---------------------------------------------------------------- small helpers

// dateRange reads two calendar days of the switch's time zone; without them the last 7 days.
func dateRange(from, to string) (time.Time, time.Time) {
	now := time.Now()
	f, err := clock.Parse(from)
	if err != nil {
		f = clock.DayStart(now, -6)
	}
	t, err := clock.Parse(to)
	if err != nil {
		t = now
	}
	return f, clock.DayStart(t, 1) // "to" is inclusive
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func trimTo(s string, n int) string { return text.Cut(s, n) }

func orZero(s string) string {
	if s == "" {
		return "0"
	}
	return s
}
