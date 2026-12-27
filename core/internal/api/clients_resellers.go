package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"anycall-switch/internal/currency"
	"anycall-switch/internal/money"
)

// Admin › Resellers: businesses that resell calls under their own brand. Each has
// its own sign-in to /reseller, a wallet, a buy-rate plan and its own customers.

const resellerCols = `r.id, r.name, r.slug, r.username, r.email, r.status, r.balance, r.credit_limit, r.currency,
	r.buy_plan_id, p.name AS buy_plan, r.total_funded, r.refilled_total, r.refill_factor, r.max_customers, r.numbers_enabled,
	r.phone, r.country, r.notes, r.custom_domain, r.domain_status, r.brand_name, r.last_login_at, r.created_at,
	(SELECT COUNT(*) FROM customers c WHERE c.reseller_id=r.id) AS client_count,
	(SELECT COUNT(*) FROM customers c WHERE c.reseller_id=r.id AND c.status='active') AS active_clients,
	(SELECT COUNT(*) FROM reseller_topups t WHERE t.reseller_id=r.id AND t.status='pending') AS pending_topups`

func (a *API) resellerList(w http.ResponseWriter, r *http.Request) {
	where, args := []string{"1=1"}, []any{}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		like := "%" + q + "%"
		where = append(where, "(r.name LIKE ? OR r.slug LIKE ? OR r.username LIKE ? OR r.email LIKE ?)")
		args = append(args, like, like, like, like)
	}
	if s := r.URL.Query().Get("status"); s == "active" || s == "suspended" || s == "closed" {
		where = append(where, "r.status=?")
		args = append(args, s)
	}
	rows, err := cliRows(r.Context(), a.DB, `SELECT `+resellerCols+` FROM resellers r LEFT JOIN rate_plans p ON p.id=r.buy_plan_id
		WHERE `+strings.Join(where, " AND ")+` ORDER BY r.name`, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	totals := map[string]any{}
	t, err := cliRow(r.Context(), a.DB, `SELECT COUNT(*) AS count, COALESCE(SUM(status='active'),0) AS active,
		COALESCE(SUM(status='suspended'),0) AS suspended, COALESCE(SUM(status='closed'),0) AS closed,
		COALESCE(SUM(balance),0) AS wallets,
		(SELECT COUNT(*) FROM reseller_topups WHERE status='pending') AS pending_topups,
		(SELECT COUNT(*) FROM customers WHERE reseller_id IS NOT NULL) AS clients FROM resellers`)
	if err == nil && t != nil {
		totals = t
	}
	for _, row := range rows {
		delete(row, "notes")
	}
	plans, _ := a.platformPlans(r.Context())
	ok(w, map[string]any{"rows": rows, "totals": totals, "platform_plans": plans})
}

// platformPlans lists the rate plans a reseller can buy at (not the resellers' own plans).
func (a *API) platformPlans(ctx context.Context) ([]map[string]any, error) {
	return cliRows(ctx, a.DB, `SELECT p.id, p.name, (SELECT COUNT(*) FROM rates t WHERE t.plan_id=p.id) AS rates FROM rate_plans p
		WHERE p.id NOT IN (SELECT rate_plan_id FROM reseller_plans) ORDER BY p.name`)
}

// resellerCandidates finds customers that belong to no reseller, to link one.
func (a *API) resellerCandidates(w http.ResponseWriter, r *http.Request) {
	like := "%" + strings.TrimSpace(r.URL.Query().Get("q")) + "%"
	rows, err := cliRows(r.Context(), a.DB, `SELECT id, name, email, company, balance, status FROM customers
		WHERE reseller_id IS NULL AND (name LIKE ? OR email LIKE ? OR company LIKE ?) ORDER BY name LIMIT 20`, like, like, like)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows})
}

type resellerInput struct {
	Name           *string `json:"name"`
	Username       *string `json:"username"`
	Email          *string `json:"email"`
	Password       string  `json:"password"`
	Generate       bool    `json:"generate"`
	BuyPlanID      *int64  `json:"buy_plan_id"`
	CreditLimit    *string `json:"credit_limit"`
	RefillFactor   *string `json:"refill_factor"` // "" = default, "unlimited" or "-1" = no cap
	MaxCustomers   *int    `json:"max_customers"`
	NumbersEnabled *bool   `json:"numbers_enabled"`
	Phone          *string `json:"phone"`
	Country        *string `json:"country"`
	Notes          *string `json:"notes"`
	Currency       *string `json:"currency"`
	OpeningBalance string  `json:"opening_balance"`
}

// checkResellerInput validates the fields present and returns the column values to write.
func (a *API) checkResellerInput(ctx context.Context, id int64, in resellerInput) (map[string]any, error) {
	v := map[string]any{}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || len(n) > 120 {
			return nil, badInput("Company name is required (at most 120 characters).")
		}
		v["name"] = n
	}
	if in.Username != nil {
		u := strings.TrimSpace(*in.Username)
		if !reCliLogin.MatchString(u) {
			return nil, badInput("Admin username must be 3 to 100 letters, digits, dots, underscores or hyphens.")
		}
		var n int
		a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM resellers WHERE username=? AND id<>?`, u, id).Scan(&n)
		if n > 0 {
			return nil, badInput("Another reseller already uses this username.")
		}
		v["username"] = u
	}
	if in.Email != nil {
		e := strings.TrimSpace(*in.Email)
		if !strings.Contains(e, "@") || len(e) > 160 {
			return nil, badInput("Admin email must be an address like name@example.com.")
		}
		var n int
		a.DB.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM resellers WHERE email=? AND id<>?) + (SELECT COUNT(*) FROM admin_users WHERE email=?)`, e, id, e).Scan(&n)
		if n > 0 {
			return nil, badInput("This email is already used by another sign-in.")
		}
		v["email"] = e
	}
	if in.BuyPlanID != nil {
		if *in.BuyPlanID == 0 {
			v["buy_plan_id"] = nil
		} else {
			var n int
			a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM rate_plans WHERE id=? AND id NOT IN (SELECT rate_plan_id FROM reseller_plans)`, *in.BuyPlanID).Scan(&n)
			if n == 0 {
				return nil, badInput("Pick a platform rate plan as the buy-rate plan.")
			}
			v["buy_plan_id"] = *in.BuyPlanID
		}
	}
	if in.CreditLimit != nil {
		m, err := money.Parse(orZero(strings.TrimSpace(*in.CreditLimit)))
		if err != nil || m < 0 {
			return nil, badInput("Credit limit must be an amount of 0 or more.")
		}
		v["credit_limit"] = m.String()
	}
	if in.RefillFactor != nil {
		s := strings.ToLower(strings.TrimSpace(*in.RefillFactor))
		switch s {
		case "":
			v["refill_factor"] = nil
		case "unlimited", "-1":
			v["refill_factor"] = "-1"
		default:
			f, err := strconv.ParseFloat(s, 64)
			if err != nil || f <= 0 || f > 1000 {
				return nil, badInput("Refill limit must be a number above 0 (times the total funded), blank for the default, or unlimited.")
			}
			v["refill_factor"] = strconv.FormatFloat(f, 'f', 2, 64)
		}
	}
	if in.MaxCustomers != nil {
		if *in.MaxCustomers < 0 {
			return nil, badInput("Customer limit must be 0 (no limit) or more.")
		}
		v["max_customers"] = *in.MaxCustomers
	}
	if in.NumbersEnabled != nil {
		v["numbers_enabled"] = *in.NumbersEnabled
	}
	if in.Phone != nil {
		v["phone"] = trimTo(strings.TrimSpace(*in.Phone), 40)
	}
	if in.Country != nil {
		v["country"] = trimTo(strings.TrimSpace(*in.Country), 80)
	}
	if in.Notes != nil {
		v["notes"] = trimTo(*in.Notes, 5000)
	}
	if in.Currency != nil {
		c := strings.ToUpper(strings.TrimSpace(*in.Currency))
		if !currency.Known(c) {
			return nil, badInput("Currency must be a 3-letter code such as USD.")
		}
		v["currency"] = c
	} else if id == 0 {
		v["currency"] = currency.Code()
	}
	return v, nil
}

func (a *API) resellerCreate(w http.ResponseWriter, r *http.Request) {
	var in resellerInput
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	if in.Name == nil || in.Username == nil || in.Email == nil {
		fail(w, http.StatusBadRequest, "Company name, admin username and admin email are required.")
		return
	}
	v, err := a.checkResellerInput(ctx, 0, in)
	if err != nil {
		a.writeError(w, err)
		return
	}
	shown := ""
	if in.Generate || in.Password == "" {
		in.Password = randomString(14, pwAlphabet)
		shown = in.Password
	}
	if len(in.Password) < minPasswordLen {
		fail(w, http.StatusBadRequest, fmt.Sprintf("Use at least %d characters for the password.", minPasswordLen))
		return
	}
	opening := money.Micro(0)
	if strings.TrimSpace(in.OpeningBalance) != "" {
		if opening, err = money.Parse(in.OpeningBalance); err != nil || opening < 0 {
			fail(w, http.StatusBadRequest, "Opening balance must be an amount of 0 or more.")
			return
		}
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte(in.Password), 12)
	slug := cliSlug(v["name"].(string))
	for i := 2; ; i++ {
		var n int
		a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM resellers WHERE slug=?`, slug).Scan(&n)
		if n == 0 {
			break
		}
		slug = fmt.Sprintf("%s-%d", cliSlug(v["name"].(string)), i)
	}
	v["slug"] = slug
	v["password_hash"] = string(hash)
	cols, ph, args := []string{}, []string{}, []any{}
	for k, val := range v {
		cols, ph, args = append(cols, quoteCol(k)), append(ph, "?"), append(args, val)
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO resellers (`+strings.Join(cols, ",")+`) VALUES (`+strings.Join(ph, ",")+`)`, args...)
	if err != nil {
		dbError(w, err)
		return
	}
	id, _ := res.LastInsertId()
	by := currentUser(r).Username
	if opening > 0 {
		if _, _, err := walletMove(ctx, tx, id, opening, "topup", "Opening balance", by); err != nil {
			a.writeError(w, err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, currentUser(r), "reseller_create", fmt.Sprintf("reseller #%d", id), v["name"].(string))
	ok(w, map[string]any{"id": id, "slug": slug, "password": shown})
}

func (a *API) resellerGet(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	ctx := r.Context()
	row, err := cliRow(ctx, a.DB, `SELECT `+resellerCols+` FROM resellers r LEFT JOIN rate_plans p ON p.id=r.buy_plan_id WHERE r.id=?`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	if row == nil {
		fail(w, http.StatusNotFound, "Reseller not found.")
		return
	}
	factor := refillFactor(ctx, a.DB, row["refill_factor"])
	room, limit, unlimited := cliRefillRoom(factor, cliMoney(row["total_funded"]), cliMoney(row["refilled_total"]))
	row["refill"] = map[string]any{"factor": factor, "limit": limit.String(), "room": room.String(), "unlimited": unlimited,
		"default": row["refill_factor"] == nil}
	month := time.Now().UTC().AddDate(0, 0, -30)
	kpi, _ := cliRow(ctx, a.DB, `SELECT COUNT(*) AS calls, COALESCE(SUM(billsec),0) AS seconds, COALESCE(SUM(charge),0) AS revenue,
		COALESCE(SUM(cost),0) AS cost, COALESCE(SUM(charge-cost),0) AS margin FROM reseller_charges WHERE reseller_id=? AND started_at>=?`, id, month)
	row["month"] = kpi
	var sip int64
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sip_accounts s JOIN customers c ON c.id=s.customer_id WHERE c.reseller_id=?`, id).Scan(&sip)
	row["sip_count"] = sip
	plans, _ := cliRows(ctx, a.DB, `SELECT rp.id, rp.name, rp.markup_percent, rp.status, rp.rate_plan_id,
		(SELECT COUNT(*) FROM customers c WHERE c.rate_plan_id=rp.rate_plan_id) AS customers,
		(SELECT COUNT(*) FROM rates x WHERE x.plan_id=rp.rate_plan_id) AS rates
		FROM reseller_plans rp WHERE rp.reseller_id=? ORDER BY rp.name`, id)
	row["plans"] = plans
	sessions, _ := cliRows(ctx, a.DB, `SELECT ip, user_agent, created_at, last_seen_at FROM reseller_sessions
		WHERE reseller_id=? AND expires_at > UTC_TIMESTAMP() ORDER BY last_seen_at DESC LIMIT 20`, id)
	row["sessions"] = sessions
	row["platform_plans"], _ = a.platformPlans(ctx)
	ok(w, row)
}

func (a *API) resellerUpdate(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var in resellerInput
	if !readJSON(w, r, &in) {
		return
	}
	v, err := a.checkResellerInput(r.Context(), id, in)
	if err != nil {
		a.writeError(w, err)
		return
	}
	if len(v) == 0 {
		fail(w, http.StatusBadRequest, "Nothing to change.")
		return
	}
	sets, args := []string{}, []any{}
	for k, val := range v {
		sets, args = append(sets, quoteCol(k)+"=?"), append(args, val)
	}
	res, err := a.DB.ExecContext(r.Context(), `UPDATE resellers SET `+strings.Join(sets, ",")+` WHERE id=?`, append(args, id)...)
	if err != nil {
		dbError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var e int
		if a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM resellers WHERE id=?`, id).Scan(&e); e == 0 {
			fail(w, http.StatusNotFound, "Reseller not found.")
			return
		}
	}
	a.audit(r, currentUser(r), "reseller_update", fmt.Sprintf("reseller #%d", id), strings.Join(keys(v), ","))
	ok(w, map[string]bool{"ok": true})
}

func (a *API) resellerPassword(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var in struct {
		Password string `json:"new_password"`
		Generate bool   `json:"generate"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	shown := ""
	if in.Generate {
		in.Password = randomString(14, pwAlphabet)
		shown = in.Password
	}
	if len(in.Password) < minPasswordLen {
		fail(w, http.StatusBadRequest, fmt.Sprintf("Use at least %d characters for the password.", minPasswordLen))
		return
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte(in.Password), 12)
	res, err := a.DB.ExecContext(r.Context(), `UPDATE resellers SET password_hash=? WHERE id=?`, string(hash), id)
	if err != nil {
		serverError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, http.StatusNotFound, "Reseller not found.")
		return
	}
	a.DB.ExecContext(r.Context(), `DELETE FROM reseller_sessions WHERE reseller_id=?`, id)
	a.audit(r, currentUser(r), "reseller_password", fmt.Sprintf("reseller #%d", id), "")
	ok(w, map[string]any{"ok": true, "password": shown})
}

func (a *API) resellerStatus(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var in struct{ Action string }
	if !readJSON(w, r, &in) {
		return
	}
	status := map[string]string{"activate": "active", "suspend": "suspended", "close": "closed"}[in.Action]
	if status == "" {
		fail(w, http.StatusBadRequest, "Action must be activate, suspend or close.")
		return
	}
	res, err := a.DB.ExecContext(r.Context(), `UPDATE resellers SET status=? WHERE id=?`, status, id)
	if err != nil {
		serverError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var e int
		if a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM resellers WHERE id=?`, id).Scan(&e); e == 0 {
			fail(w, http.StatusNotFound, "Reseller not found.")
			return
		}
	}
	if status != "active" {
		a.DB.ExecContext(r.Context(), `DELETE FROM reseller_sessions WHERE reseller_id=?`, id)
	}
	a.audit(r, currentUser(r), "reseller_"+in.Action, fmt.Sprintf("reseller #%d", id), "")
	ok(w, map[string]any{"ok": true, "status": status})
}

// resellerDelete removes a reseller and all its customers. It is refused while the
// reseller or any of its customers has call history or paid money in: close it instead.
func (a *API) resellerDelete(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	ctx := r.Context()
	var exists, charges, wallet, cdrs int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM resellers WHERE id=?`, id).Scan(&exists)
	if exists == 0 {
		fail(w, http.StatusNotFound, "Reseller not found.")
		return
	}
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM reseller_charges WHERE reseller_id=?`, id).Scan(&charges)
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM reseller_ledger WHERE reseller_id=?`, id).Scan(&wallet)
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM cdrs WHERE customer_id IN (SELECT id FROM customers WHERE reseller_id=?)`, id).Scan(&cdrs)
	if charges+wallet+cdrs > 0 {
		fail(w, http.StatusConflict, "This reseller has call or money history, so it cannot be deleted. Close the account instead: history is kept.")
		return
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	var custs []int64
	rows, err := tx.QueryContext(ctx, `SELECT id FROM customers WHERE reseller_id=?`, id)
	if err != nil {
		serverError(w, err)
		return
	}
	for rows.Next() {
		var c int64
		rows.Scan(&c)
		custs = append(custs, c)
	}
	rows.Close()
	for _, c := range custs {
		if err := deleteCustomer(ctx, tx, c, currentUser(r).Username, false); err != nil {
			dbError(w, err)
			return
		}
	}
	for _, q := range []string{
		`DELETE rp FROM rate_plans rp JOIN reseller_plans x ON x.rate_plan_id=rp.id WHERE x.reseller_id=?`,
		`DELETE FROM resellers WHERE id=?`,
	} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			dbError(w, err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	if err := a.customersGone(ctx, custs...); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, currentUser(r), "reseller_delete", fmt.Sprintf("reseller #%d", id), "")
	ok(w, map[string]bool{"ok": true})
}

// walletMove changes a reseller's wallet inside tx and writes the ledger row. A
// top-up also raises the total funded, which sets how much credit it may give customers.
func walletMove(ctx context.Context, tx *sql.Tx, resID int64, amt money.Micro, kind, note, by string) (int64, money.Micro, error) {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT balance FROM resellers WHERE id=? FOR UPDATE`, resID).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, 0, badInput("Reseller not found.")
		}
		return 0, 0, err
	}
	before, _ := money.Parse(string(raw))
	after := before + amt
	funded := money.Micro(0)
	if kind == "topup" {
		funded = amt
	}
	if _, err := tx.ExecContext(ctx, `UPDATE resellers SET balance=?, total_funded=total_funded+? WHERE id=?`, after.String(), funded.String(), resID); err != nil {
		return 0, 0, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO reseller_ledger (reseller_id, kind, amount, balance_before, balance_after, note, created_by)
		VALUES (?,?,?,?,?,?,?)`, resID, kind, amt.String(), before.String(), after.String(), trimTo(note, 255), trimTo(by, 64))
	if err != nil {
		return 0, 0, err
	}
	lid, _ := res.LastInsertId()
	return lid, after, nil
}

// resellerBalance: staff add money to (or correct) a reseller's wallet.
func (a *API) resellerBalance(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var in struct{ Amount, Kind, Note string }
	if !readJSON(w, r, &in) {
		return
	}
	amt, err := money.Parse(in.Amount)
	if err != nil || amt == 0 {
		fail(w, http.StatusBadRequest, "Enter an amount like 100 or -5.50.")
		return
	}
	if in.Kind == "" {
		in.Kind = "topup"
	}
	if in.Kind != "topup" && in.Kind != "adjust" && in.Kind != "refund" {
		fail(w, http.StatusBadRequest, "Type must be topup, adjust or refund.")
		return
	}
	if in.Kind == "topup" && amt < 0 {
		fail(w, http.StatusBadRequest, "A top-up must be positive. Use an adjustment to take money off.")
		return
	}
	if in.Kind == "refund" && amt > 0 {
		amt = -amt // a refund pays money back out of the wallet
	}
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	key, done := a.idemClaim(w, r, tx, idemPrint("reseller", id, amt, in.Kind, in.Note))
	if done {
		return
	}
	lid, after, err := walletMove(r.Context(), tx, id, amt, in.Kind, in.Note, currentUser(r).Username)
	if err != nil {
		a.writeError(w, err)
		return
	}
	answer := map[string]any{"ok": true, "ledger_id": lid, "balance": after.String()}
	if err := idemStore(r.Context(), tx, key, answer); err != nil {
		serverError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, currentUser(r), "reseller_balance", fmt.Sprintf("reseller #%d", id), in.Kind+" "+amt.String())
	ok(w, answer)
}

func (a *API) resellerLedgerAdmin(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	rows, err := cliRows(r.Context(), a.DB, `SELECT l.id, l.kind, l.amount, l.balance_before, l.balance_after, l.customer_id, `+custNameSQL("c", "l.customer_id")+` AS customer,
		l.customer_balance_after, l.note, l.created_by, l.created_at
		FROM reseller_ledger l LEFT JOIN customers c ON c.id=l.customer_id WHERE l.reseller_id=? ORDER BY l.id DESC LIMIT ?`,
		id, clampInt(r.URL.Query().Get("limit"), 200, 1, 2000))
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows})
}

func (a *API) resellerCustomersAdmin(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	since := time.Now().UTC().AddDate(0, 0, -30)
	rows, err := cliRows(r.Context(), a.DB, `SELECT c.id, c.name, c.email, c.company, c.billing, c.balance, c.credit_limit, c.status,
		c.portal_enabled, c.rate_plan_id, p.name AS plan, c.created_at,
		(SELECT COUNT(*) FROM sip_accounts s WHERE s.customer_id=c.id) AS sip_count,
		(SELECT COUNT(*) FROM reseller_charges x WHERE x.customer_id=c.id AND x.started_at>=?) AS calls,
		(SELECT COALESCE(SUM(x.charge),0) FROM reseller_charges x WHERE x.customer_id=c.id AND x.started_at>=?) AS revenue,
		(SELECT COALESCE(SUM(x.cost),0) FROM reseller_charges x WHERE x.customer_id=c.id AND x.started_at>=?) AS cost
		FROM customers c LEFT JOIN rate_plans p ON p.id=c.rate_plan_id WHERE c.reseller_id=? ORDER BY c.name`, since, since, since, id)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows})
}

// resellerAssign links an existing customer to the reseller.
func (a *API) resellerAssign(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var in struct {
		CustomerID int64 `json:"customer_id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	var n int
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM resellers WHERE id=?`, id).Scan(&n)
	if n == 0 {
		fail(w, http.StatusNotFound, "Reseller not found.")
		return
	}
	var owner sql.NullInt64
	err := a.DB.QueryRowContext(r.Context(), `SELECT reseller_id FROM customers WHERE id=?`, in.CustomerID).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, http.StatusNotFound, "Customer not found.")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if owner.Valid && owner.Int64 != id {
		// moving a customer between resellers would move its money and calls without either reseller agreeing
		fail(w, http.StatusConflict, "This customer belongs to another reseller. Unlink it there first.")
		return
	}
	if _, err := a.DB.ExecContext(r.Context(), `UPDATE customers SET reseller_id=? WHERE id=?`, id, in.CustomerID); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, currentUser(r), "reseller_assign", fmt.Sprintf("reseller #%d", id), fmt.Sprintf("customer #%d", in.CustomerID))
	ok(w, map[string]bool{"ok": true})
}

func (a *API) resellerUnassign(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	cid, err := strconv.ParseInt(r.PathValue("cid"), 10, 64)
	if err != nil {
		fail(w, http.StatusBadRequest, "Bad customer id.")
		return
	}
	res, err := a.DB.ExecContext(r.Context(), `UPDATE customers SET reseller_id=NULL WHERE id=? AND reseller_id=?`, cid, id)
	if err != nil {
		serverError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, http.StatusNotFound, "That customer is not linked to this reseller.")
		return
	}
	a.audit(r, currentUser(r), "reseller_unassign", fmt.Sprintf("reseller #%d", id), fmt.Sprintf("customer #%d", cid))
	ok(w, map[string]bool{"ok": true})
}

func (a *API) resellerTopupsAdmin(w http.ResponseWriter, r *http.Request) {
	where, args := "1=1", []any{}
	if s := r.URL.Query().Get("status"); s == "pending" || s == "approved" || s == "rejected" {
		where, args = "t.status=?", append(args, s)
	}
	if rid := r.URL.Query().Get("reseller_id"); rid != "" {
		where += " AND t.reseller_id=?"
		args = append(args, intOf(rid))
	}
	rows, err := cliRows(r.Context(), a.DB, `SELECT t.id, t.reseller_id, r.name AS reseller, t.amount, t.reference, t.note, t.status,
		m.name AS method, t.decided_by, t.decided_at, t.created_at
		FROM reseller_topups t JOIN resellers r ON r.id=t.reseller_id LEFT JOIN payment_methods m ON m.id=t.payment_method_id
		WHERE `+where+` ORDER BY t.id DESC LIMIT 500`, args...)
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"rows": rows})
}

func (a *API) resellerTopupDecide(approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, okID := pathID(w, r)
		if !okID {
			return
		}
		ctx := r.Context()
		tx, err := a.DB.BeginTx(ctx, nil)
		if err != nil {
			serverError(w, err)
			return
		}
		defer tx.Rollback()
		var resID int64
		var amtRaw []byte
		var status, ref string
		err = tx.QueryRowContext(ctx, `SELECT reseller_id, amount, status, reference FROM reseller_topups WHERE id=? FOR UPDATE`, id).Scan(&resID, &amtRaw, &status, &ref)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, http.StatusNotFound, "Recharge request not found.")
			return
		}
		if err != nil {
			serverError(w, err)
			return
		}
		if status != "pending" {
			fail(w, http.StatusConflict, "This recharge request was already "+status+".")
			return
		}
		by := currentUser(r).Username
		var lid sql.NullInt64
		newStatus := "rejected"
		if approve {
			amt, _ := money.Parse(string(amtRaw))
			l, _, err := walletMove(ctx, tx, resID, amt, "topup", trimTo("Recharge #"+strconv.FormatInt(id, 10)+" "+ref, 255), by)
			if err != nil {
				a.writeError(w, err)
				return
			}
			lid, newStatus = sql.NullInt64{Int64: l, Valid: true}, "approved"
		}
		if _, err := tx.ExecContext(ctx, `UPDATE reseller_topups SET status=?, ledger_id=?, decided_by=?, decided_at=UTC_TIMESTAMP() WHERE id=?`,
			newStatus, lid, by, id); err != nil {
			serverError(w, err)
			return
		}
		if err := tx.Commit(); err != nil {
			serverError(w, err)
			return
		}
		a.audit(r, currentUser(r), "reseller_topup_"+newStatus, fmt.Sprintf("recharge #%d", id), fmt.Sprintf("reseller #%d", resID))
		ok(w, map[string]any{"ok": true, "status": newStatus})
	}
}
