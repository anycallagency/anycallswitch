package anycall

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"anycall-switch/internal/currency"
	"anycall-switch/internal/money"
)

// Amount reads a price Any Call sends as a number or as a string.
type Amount string

func (a *Amount) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "null" {
		s = ""
	}
	*a = Amount(s)
	return nil
}

// micro is a price of Any Call, which are all in US dollars, in the switch's own currency.
func (a Amount) micro() (money.Micro, bool) {
	m, err := money.Parse(string(a))
	return currency.FromUSD(m), err == nil && m > 0
}

// withMarkup adds pct per cent and rounds UP to the given step (in micro units), so a sell price never ends
// below cost + markup.
func withMarkup(cost money.Micro, pct float64, step money.Micro) money.Micro {
	if pct < 0 {
		pct = 0
	}
	v := money.Micro(float64(cost) * (100 + pct) / 100)
	if step > 1 {
		v = (v + step - 1) / step * step
	}
	return v
}

func token() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Markup reads a markup setting, in per cent (0 to 1000; anything else means 30).
func Markup(set map[string]string, k string) float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(set[k]), 64)
	if err != nil || f < 0 || f > 1000 {
		return 30
	}
	return f
}

// ------------------------------------------------------------------ SMS

type smsPrice struct {
	Country string `json:"country"`
	Name    string `json:"name"`
	Dial    string `json:"dial"`
	Price   Amount `json:"price"`
}

// SyncSMS makes (or refreshes) the "Any Call" SMS provider, the default route when there is none, and one
// price row per Any Call country: cost = Any Call's price, sell = cost + markup. enable switches SMS on
// for customers when prices were loaded.
func SyncSMS(ctx context.Context, db *sql.DB, c *Client, markup float64, enable bool) (Part, error) {
	var data struct {
		Rows []smsPrice `json:"rows"`
	}
	if err := c.Call(ctx, http.MethodGet, "/sms/prices", nil, &data); err != nil {
		note, closed := unavailable(err)
		db.ExecContext(ctx, `UPDATE sms_providers SET status='disabled' WHERE source=?`, Source)
		p := Part{Status: "error", Note: note}
		if closed {
			p.Status = "unavailable"
		}
		return p, err
	}
	provID, err := upsertSMSProvider(ctx, db, c)
	if err != nil {
		return Part{Status: "error", Note: err.Error()}, err
	}
	notes := []string{}
	var routeProv sql.NullInt64
	var routeName sql.NullString
	db.QueryRowContext(ctx, `SELECT r.provider_id, p.name FROM sms_routes r LEFT JOIN sms_providers p ON p.id=r.provider_id WHERE r.prefix=''`).Scan(&routeProv, &routeName)
	if !routeProv.Valid {
		if _, err := db.ExecContext(ctx, `INSERT INTO sms_routes (prefix, provider_id) VALUES ('', ?)`, provID); err != nil {
			return Part{Status: "error", Note: err.Error()}, err
		}
	} else if routeProv.Int64 != provID {
		notes = append(notes, fmt.Sprintf("The default SMS route still uses %s; change it on SMS → Routing to send through Any Call.", routeName.String))
	}

	// one row per dialling code; USA and Canada share +1, so the dearer of the two is used
	type row struct {
		prefix, country string
		cost            money.Micro
	}
	byPrefix := map[string]*row{}
	for _, r := range data.Rows {
		dial := strings.TrimLeft(strings.TrimSpace(r.Dial), "+")
		cost, ok := r.Price.micro()
		if dial == "" || !ok || strings.Trim(dial, "0123456789") != "" || len(dial) > 16 {
			continue
		}
		name := strings.TrimSpace(r.Name)
		if name == "" {
			name = r.Country
		}
		if x := byPrefix[dial]; x != nil {
			if cost > x.cost {
				x.cost = cost
			}
			x.country += " / " + name
			continue
		}
		byPrefix[dial] = &row{dial, name, cost}
	}
	manual := map[string]bool{}
	if rows, err := db.QueryContext(ctx, `SELECT prefix FROM sms_prices WHERE source<>?`, Source); err == nil {
		for rows.Next() {
			var p string
			rows.Scan(&p)
			manual[p] = true
		}
		rows.Close()
	}
	keep := []any{}
	skipped := 0
	for _, r := range byPrefix {
		if manual[r.prefix] {
			skipped++ // the admin's own price for this code wins
			continue
		}
		sell := withMarkup(r.cost, markup, 100) // 4 decimals
		if _, err := db.ExecContext(ctx, `INSERT INTO sms_prices (prefix, country, price, cost, source) VALUES (?, ?, ?, ?, ?)
			ON DUPLICATE KEY UPDATE country=VALUES(country), price=VALUES(price), cost=VALUES(cost)`,
			r.prefix, trim(r.country, 80), sell.String(), r.cost.String(), Source); err != nil {
			return Part{Status: "error", Note: err.Error()}, err
		}
		keep = append(keep, r.prefix)
	}
	q := `DELETE FROM sms_prices WHERE source=?`
	args := []any{Source}
	if len(keep) > 0 {
		q += ` AND prefix NOT IN (` + strings.TrimSuffix(strings.Repeat("?,", len(keep)), ",") + `)`
		args = append(args, keep...)
	}
	db.ExecContext(ctx, q, args...)
	if skipped > 0 {
		notes = append(notes, fmt.Sprintf("%d countries keep the price you typed yourself.", skipped))
	}
	if len(keep) == 0 {
		notes = append(notes, "Any Call has no SMS prices for your account yet.")
	} else if enable {
		db.ExecContext(ctx, `INSERT INTO settings (k, v) VALUES ('sms_enabled', '1') ON DUPLICATE KEY UPDATE v='1'`)
	}
	return Part{Status: "ready", Note: strings.Join(notes, " "), Count: len(keep), SyncedAt: now()}, nil
}

// installID is a random word kept in settings, put in every idempotency key so a reinstalled switch (whose
// message and order numbers start again at 1) is never taken by Any Call for a repeat of an old request.
type dbtx interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func installID(ctx context.Context, db dbtx) string {
	var v string
	db.QueryRowContext(ctx, `SELECT v FROM settings WHERE k='anycall_install_id'`).Scan(&v)
	if len(v) >= 8 {
		return v
	}
	v = token()[:12]
	db.ExecContext(ctx, `INSERT INTO settings (k, v) VALUES ('anycall_install_id', ?) ON DUPLICATE KEY UPDATE v=VALUES(v)`, v)
	return v
}

func upsertSMSProvider(ctx context.Context, db *sql.DB, c *Client) (int64, error) {
	var id int64
	var tok string
	err := db.QueryRowContext(ctx, `SELECT id, webhook_token FROM sms_providers WHERE source=? ORDER BY id LIMIT 1`, Source).Scan(&id, &tok)
	if err == sql.ErrNoRows { // adopt a provider an admin already called "Any Call"
		err = db.QueryRowContext(ctx, `SELECT id, webhook_token FROM sms_providers WHERE name='Any Call' LIMIT 1`).Scan(&id, &tok)
	}
	if tok == "" {
		tok = token()
	}
	cols := []any{"Any Call", "http", "POST", c.Base + "/sms", "json",
		`{"to":"{to}","text":"{text}","from":"{from}","idempotency_key":"sw-` + installID(ctx, db) + `-sms-{ref}"}`, "", "Authorization", "Bearer " + c.Key,
		"", "data.id", "0", 5, tok, "message.id", "message.status", "delivered", "failed",
		"message.sender", "message.recipient", "message.body", "message.id", c.Base + "/sms/{id}", "data.status", Source, "active"}
	const set = `name=?, kind=?, method=?, url=?, content_type=?, body_template=?, headers=?, auth_header=?, auth_value=?,
		success_contains=?, id_path=?, cost=?, max_per_second=?, webhook_token=?, dlr_id_field=?, dlr_status_field=?, dlr_delivered=?, dlr_failed=?,
		in_from_field=?, in_to_field=?, in_text_field=?, in_id_field=?, poll_url=?, poll_status_path=?, source=?, status=?`
	if err == nil {
		_, err = db.ExecContext(ctx, `UPDATE sms_providers SET `+set+` WHERE id=?`, append(cols, id)...)
		return id, err
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	res, err := db.ExecContext(ctx, `INSERT INTO sms_providers SET `+set, cols...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ------------------------------------------------------------------ eSIM

type esimPlan struct {
	ID             json.Number `json:"id"`
	Name           string      `json:"name"`
	Coverage       string      `json:"coverage"`
	Countries      []string    `json:"countries"`
	Region         *string     `json:"region"`
	DataMB         *float64    `json:"data_mb"`
	Days           *float64    `json:"days"`
	Price          Amount      `json:"price"`
	NoRefund       bool        `json:"no_refund"`
	NeedsStartDate bool        `json:"needs_start_date"`
}

// SyncESIM makes (or refreshes) the "Any Call" eSIM supplier and its packages: every plan Any Call offers
// the account, priced cost + markup (rounded up to the cent). Plans that need a start date are left out
// (the switch cannot ask for one yet). progress is called as places are read.
func SyncESIM(ctx context.Context, db *sql.DB, c *Client, markup float64, enable bool, progress func(done, total int)) (Part, error) {
	var places struct {
		Available bool   `json:"available"`
		Message   string `json:"message"`
		Countries []struct {
			Code string `json:"code"`
		} `json:"countries"`
		Regions []struct {
			Name string `json:"name"`
		} `json:"regions"`
		Global *struct {
			Plans int `json:"plans"`
		} `json:"global"`
	}
	if err := c.Call(ctx, http.MethodGet, "/esim/countries", nil, &places); err != nil {
		note, closed := unavailable(err)
		db.ExecContext(ctx, `UPDATE esim_providers SET status='disabled' WHERE source=?`, Source)
		p := Part{Status: "error", Note: note}
		if closed {
			p.Status = "unavailable"
		}
		return p, err
	}
	if !places.Available {
		db.ExecContext(ctx, `UPDATE esim_providers SET status='disabled' WHERE source=?`, Source)
		msg := strings.TrimSpace(places.Message)
		if msg == "" {
			msg = "eSIM is not offered."
		}
		return Part{Status: "unavailable", Note: "Any Call has not opened eSIM for your account yet: " + msg + " Ask Any Call support to switch it on, then press Sync now."}, nil
	}
	provID, err := upsertESIMProvider(ctx, db, c)
	if err != nil {
		return Part{Status: "error", Note: err.Error()}, err
	}
	queries := []string{}
	for _, x := range places.Countries {
		if x.Code != "" {
			queries = append(queries, "country="+url.QueryEscape(x.Code))
		}
	}
	for _, x := range places.Regions {
		if x.Name != "" {
			queries = append(queries, "region="+url.QueryEscape(x.Name))
		}
	}
	if places.Global != nil && places.Global.Plans > 0 {
		queries = append(queries, "global=1")
	}
	names := countryNames(ctx, c)
	plans := map[string]esimPlan{}
	for i, q := range queries {
		var res struct {
			Plans []esimPlan `json:"plans"`
		}
		if err := c.Call(ctx, http.MethodGet, "/esim/plans?"+q, nil, &res); err != nil {
			if IsAuth(err) || ctx.Err() != nil {
				return Part{Status: "error", Note: err.Error()}, err
			}
			continue // one place failing does not stop the rest
		}
		for _, p := range res.Plans {
			if id := p.ID.String(); id != "" && !p.NeedsStartDate {
				plans[id] = p
			}
		}
		if progress != nil {
			progress(i+1, len(queries))
		}
	}
	ids := make([]string, 0, len(plans))
	for id := range plans {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	kept := 0
	for _, id := range ids {
		p := plans[id]
		cost, ok := p.Price.micro()
		if !ok {
			continue
		}
		price := withMarkup(cost, markup, 10000) // whole cents
		region := ""
		if p.Region != nil {
			region = *p.Region
		}
		switch {
		case region != "":
		case p.Coverage == "global":
			region = "Global"
		case len(p.Countries) == 1: // a one-country plan is filed under its country, not "Worldwide"
			region = names[strings.ToUpper(p.Countries[0])]
			if region == "" {
				region = strings.ToUpper(p.Countries[0])
			}
		case len(p.Countries) > 1:
			region = "Multi-country"
		}
		dataMB, days := 0, 30
		if p.DataMB != nil {
			dataMB = int(*p.DataMB)
		}
		if p.Days != nil && *p.Days > 0 {
			days = int(*p.Days)
		}
		desc := ""
		if p.NoRefund {
			desc = "No refund once bought."
		}
		name := strings.TrimSpace(p.Name)
		if name == "" {
			name = "eSIM " + id
		}
		var pkgID int64
		err := db.QueryRowContext(ctx, `SELECT id FROM esim_packages WHERE provider_id=? AND provider_code=? AND source=? LIMIT 1`, provID, id, Source).Scan(&pkgID)
		switch {
		case err == sql.ErrNoRows:
			_, err = db.ExecContext(ctx, `INSERT INTO esim_packages (provider_id, name, region, countries, data_mb, days, provider_code, cost, price, description, status, source, no_refund)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'active', ?, ?)`, provID, trim(name, 120), trim(region, 80), trim(strings.ToUpper(strings.Join(p.Countries, ",")), 255),
				dataMB, days, id, cost.String(), price.String(), desc, Source, p.NoRefund)
		case err == nil:
			_, err = db.ExecContext(ctx, `UPDATE esim_packages SET name=?, region=?, countries=?, data_mb=?, days=?, cost=?, price=?, description=?, status='active', no_refund=? WHERE id=?`,
				trim(name, 120), trim(region, 80), trim(strings.ToUpper(strings.Join(p.Countries, ",")), 255), dataMB, days, cost.String(), price.String(), desc, p.NoRefund, pkgID)
		}
		if err != nil {
			return Part{Status: "error", Note: err.Error()}, err
		}
		kept++
	}
	// packages Any Call no longer offers stop being sold (kept for old orders)
	q := `UPDATE esim_packages SET status='disabled' WHERE provider_id=? AND source=?`
	args := []any{provID, Source}
	if len(ids) > 0 {
		q += ` AND provider_code NOT IN (` + strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") + `)`
		for _, id := range ids {
			args = append(args, id)
		}
	}
	db.ExecContext(ctx, q, args...)
	note := ""
	if kept == 0 {
		note = "Any Call offers no eSIM plans to your account yet."
	} else if enable {
		db.ExecContext(ctx, `INSERT INTO settings (k, v) VALUES ('esim_enabled', '1') ON DUPLICATE KEY UPDATE v='1'`)
	}
	return Part{Status: "ready", Note: note, Count: kept, SyncedAt: now()}, nil
}

func upsertESIMProvider(ctx context.Context, db *sql.DB, c *Client) (int64, error) {
	var id int64
	err := db.QueryRowContext(ctx, `SELECT id FROM esim_providers WHERE source=? ORDER BY id LIMIT 1`, Source).Scan(&id)
	if err == sql.ErrNoRows {
		err = db.QueryRowContext(ctx, `SELECT id FROM esim_providers WHERE name='Any Call' LIMIT 1`).Scan(&id)
	}
	cols := []any{"Any Call", "http", c.Base + "/esim/buy", "POST", "json",
		`{"package_id":"{package}","idempotency_key":"sw-` + installID(ctx, db) + `-esim-{ref}","accept_no_refund":true}`, "", "Authorization", "Bearer " + c.Key,
		"data.esim.id", "", "data.esim.install_code", "", "data.esim.status", "failed,refunded,cancelled,canceled", c.Base + "/esim/{order_id}", Source, "active"}
	const set = `name=?, kind=?, order_url=?, method=?, content_type=?, body_template=?, headers=?, auth_header=?, auth_value=?,
		path_order_id=?, path_iccid=?, path_lpa=?, path_qr_url=?, path_status=?, status_failed=?, status_url=?, source=?, status=?`
	if err == nil {
		_, err = db.ExecContext(ctx, `UPDATE esim_providers SET `+set+` WHERE id=?`, append(cols, id)...)
		return id, err
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	res, err := db.ExecContext(ctx, `INSERT INTO esim_providers SET `+set, cols...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Disconnect stops using Any Call: its SMS provider and eSIM supplier are switched off (rows and history stay).
func Disconnect(ctx context.Context, db *sql.DB) {
	db.ExecContext(ctx, `UPDATE sms_providers SET status='disabled', auth_value='' WHERE source=?`, Source)
	db.ExecContext(ctx, `UPDATE esim_providers SET status='disabled', auth_value='' WHERE source=?`, Source)
	db.ExecContext(ctx, `UPDATE esim_packages SET status='disabled' WHERE source=?`, Source)
	db.ExecContext(ctx, `DELETE FROM sms_prices WHERE source=?`, Source)
	db.ExecContext(ctx, `UPDATE dids d JOIN number_providers p ON p.id=d.provider_id SET d.listed=0
		WHERE p.source=? AND d.anycall_id IS NOT NULL AND d.anycall_owned=0 AND d.customer_id IS NULL AND d.status='available'`, Source)
	db.ExecContext(ctx, `INSERT INTO settings (k, v) VALUES ('anycall_api_key', '') ON DUPLICATE KEY UPDATE v=''`)
	UpdateState(ctx, db, func(s *State) {
		*s = State{SMS: Part{Status: "off"}, ESIM: Part{Status: "off"}, Numbers: Part{Status: "off"}}
	})
}

func trim(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// countryNames maps ISO codes to names, read from the account's SMS price list (Any Call has no country list of
// its own in the API). Empty when SMS is not open for the account; plans then show the code.
func countryNames(ctx context.Context, c *Client) map[string]string {
	var data struct {
		Rows []smsPrice `json:"rows"`
	}
	out := map[string]string{}
	if c.Call(ctx, http.MethodGet, "/sms/prices", nil, &data) == nil {
		for _, r := range data.Rows {
			if r.Country != "" && strings.TrimSpace(r.Name) != "" {
				out[strings.ToUpper(r.Country)] = strings.TrimSpace(r.Name)
			}
		}
	}
	return out
}
