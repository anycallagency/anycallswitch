package anycall

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"anycall-switch/internal/money"
)

// Numbers through the linked Any Call key. Any Call's numbers on sale are copied into the switch's own
// stock (dids, provider "Any Call", anycall_id = Any Call's id), priced at Any Call's price + markup.
// When a customer buys one, BuyNumber buys that number at Any Call with the key before the switch
// sells it, then asks Any Call to send its calls to this switch.

// AfterProviderIPs is set by the jobs package: it re-writes the SIP whitelist of number providers.
// (jobs imports this package, so the call goes through a hook.)
var AfterProviderIPs func(ctx context.Context, db *sql.DB)

type acNumber struct {
	ID         int64  `json:"id"`
	Number     string `json:"number"`
	Type       string `json:"type"`
	Country    string `json:"country"`
	State      string `json:"state"`
	AreaCode   string `json:"area_code"`
	Setup      Amount `json:"setup_price"`
	Monthly    Amount `json:"monthly_price"`
	PerMinute  Amount `json:"incoming_per_minute"`
	NeedsCheck bool   `json:"needs_id_check"`
}

type acNumberList struct {
	Numbers []acNumber `json:"numbers"`
	Total   int        `json:"total"`
	Types   []struct {
		Value string `json:"value"`
		Count int    `json:"count"`
	} `json:"types"`
	States []struct {
		Value string `json:"value"`
		Count int    `json:"count"`
	} `json:"states"`
}

func (c *Client) availableNumbers(ctx context.Context, q url.Values) (acNumberList, error) {
	var out acNumberList
	p := "/numbers/available"
	if len(q) > 0 {
		p += "?" + q.Encode()
	}
	err := c.Call(ctx, http.MethodGet, p, nil, &out)
	return out, err
}

// allAvailable reads every number on sale. Any Call returns at most 200 per question, so a type with
// more is read page by page with offset (or state by state from an older Any Call).
func (c *Client) allAvailable(ctx context.Context) ([]acNumber, error) {
	first, err := c.availableNumbers(ctx, nil)
	if err != nil {
		return nil, err
	}
	seen := map[int64]bool{}
	var all []acNumber
	add := func(list []acNumber) int {
		n0 := len(all)
		for _, n := range list {
			if n.ID > 0 && !seen[n.ID] {
				seen[n.ID] = true
				all = append(all, n)
			}
		}
		return len(all) - n0
	}
	add(first.Numbers)
	for _, t := range first.Types {
		if t.Value == "" {
			continue
		}
		byType, err := c.availableNumbers(ctx, url.Values{"type": {t.Value}})
		if err != nil {
			return nil, err
		}
		got := add(byType.Numbers)
		// Any Call returns 200 a page: walk the pages with offset (26 Dec). An older
		// Any Call that ignores offset sends page one again (nothing new), so fall back
		// to one query per state, as before.
		paged := true
		for off, pages := len(byType.Numbers), 0; off < byType.Total && pages < 100; pages++ {
			page, err := c.availableNumbers(ctx, url.Values{"type": {t.Value}, "offset": {strconv.Itoa(off)}})
			if err != nil {
				return nil, err
			}
			off += len(page.Numbers)
			n := add(page.Numbers)
			got += n
			if n == 0 {
				paged = len(page.Numbers) == 0
				break
			}
		}
		if paged || got >= byType.Total {
			continue
		}
		for _, s := range byType.States {
			if s.Value == "" {
				continue
			}
			byState, err := c.availableNumbers(ctx, url.Values{"type": {t.Value}, "state": {s.Value}})
			if err != nil {
				return nil, err
			}
			add(byState.Numbers)
		}
	}
	return all, nil
}

func numberType(t string) string {
	switch strings.ToUpper(t) {
	case "LOCAL":
		return "local"
	case "TOLLFREE", "TOLL_FREE":
		return "tollfree"
	case "MOBILE":
		return "mobile"
	case "NATIONAL":
		return "national"
	}
	return "other"
}

func upsertNumberProvider(ctx context.Context, db *sql.DB) (int64, error) {
	var id int64
	err := db.QueryRowContext(ctx, `SELECT id FROM number_providers WHERE source=? ORDER BY id LIMIT 1`, Source).Scan(&id)
	if err == sql.ErrNoRows {
		err = db.QueryRowContext(ctx, `SELECT id FROM number_providers WHERE name='Any Call' LIMIT 1`).Scan(&id)
	}
	if err == nil {
		_, err = db.ExecContext(ctx, `UPDATE number_providers SET name='Any Call', source=?, enabled=1, sms_only=0 WHERE id=?`, Source, id)
		return id, err
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	res, err := db.ExecContext(ctx, `INSERT INTO number_providers (name, source, enabled, note) VALUES ('Any Call', ?, 1, ?)`,
		Source, "Numbers from your Any Call account, bought through the API key when a customer buys one.")
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// SyncNumbers refreshes the Any Call numbers on sale: new ones are added, prices follow Any Call's, and
// numbers Any Call no longer sells are taken off sale. Numbers a customer holds are never touched.
func SyncNumbers(ctx context.Context, db *sql.DB, c *Client, markup float64) (Part, error) {
	list, err := c.allAvailable(ctx)
	if err != nil {
		note, closed := unavailable(err)
		p := Part{Status: "error", Note: note}
		if closed {
			p.Status = "unavailable"
		}
		return p, err
	}
	provID, err := upsertNumberProvider(ctx, db)
	if err != nil {
		return Part{Status: "error", Note: err.Error()}, err
	}
	keep := []any{}
	taken := 0
	for _, n := range list {
		digits := strings.TrimLeft(strings.TrimSpace(n.Number), "+")
		if digits == "" || strings.Trim(digits, "0123456789") != "" || len(digits) > 20 {
			continue
		}
		setup, _ := money.Parse(string(n.Setup))
		monthly, _ := money.Parse(string(n.Monthly))
		minute, _ := money.Parse(string(n.PerMinute))
		kyc := 0
		if n.NeedsCheck {
			kyc = 1
		}
		// a number the switch already has from another provider keeps that row
		var other sql.NullInt64
		var otherAC sql.NullInt64
		if err := db.QueryRowContext(ctx, `SELECT provider_id, anycall_id FROM dids WHERE number=?`, digits).Scan(&other, &otherAC); err == nil && !otherAC.Valid {
			taken++
			continue
		}
		_, err := db.ExecContext(ctx, `INSERT INTO dids (number, country, number_type, area_code, kyc_required, listed, provider_id, status,
				setup_price, monthly_price, minute_price, setup_cost, monthly_cost, minute_cost, anycall_id)
			VALUES (?, ?, ?, ?, ?, 1, ?, 'available', ?, ?, ?, ?, ?, ?, ?)
			ON DUPLICATE KEY UPDATE
				country=IF(customer_id IS NULL AND status='available', VALUES(country), country),
				number_type=IF(customer_id IS NULL AND status='available', VALUES(number_type), number_type),
				area_code=IF(customer_id IS NULL AND status='available', VALUES(area_code), area_code),
				kyc_required=IF(customer_id IS NULL AND status='available', VALUES(kyc_required), kyc_required),
				listed=IF(customer_id IS NULL AND status='available', 1, listed),
				setup_price=IF(customer_id IS NULL AND status='available', VALUES(setup_price), setup_price),
				monthly_price=IF(customer_id IS NULL AND status='available', VALUES(monthly_price), monthly_price),
				minute_price=IF(customer_id IS NULL AND status='available', VALUES(minute_price), minute_price),
				setup_cost=IF(customer_id IS NULL AND status='available', VALUES(setup_cost), setup_cost),
				monthly_cost=IF(customer_id IS NULL AND status='available', VALUES(monthly_cost), monthly_cost),
				minute_cost=IF(customer_id IS NULL AND status='available', VALUES(minute_cost), minute_cost),
				anycall_id=VALUES(anycall_id), provider_id=VALUES(provider_id)`,
			digits, trim(n.Country, 60), numberType(n.Type), trim(strings.TrimSpace(n.AreaCode), 10), kyc, provID,
			withMarkup(setup, markup, 10000).String(), withMarkup(monthly, markup, 10000).String(), withMarkup(minute, markup, 100).String(),
			setup.String(), monthly.String(), minute.String(), n.ID)
		if err != nil {
			return Part{Status: "error", Note: err.Error()}, err
		}
		keep = append(keep, n.ID)
	}
	// off sale: Any Call numbers still unsold here that Any Call no longer offers
	q := `UPDATE dids SET listed=0 WHERE provider_id=? AND anycall_id IS NOT NULL AND anycall_owned=0 AND customer_id IS NULL AND status='available'`
	args := []any{provID}
	if len(keep) > 0 {
		q += ` AND anycall_id NOT IN (` + strings.TrimSuffix(strings.Repeat("?,", len(keep)), ",") + `)`
		args = append(args, keep...)
	}
	db.ExecContext(ctx, q, args...)
	note := ""
	if len(keep) == 0 {
		note = "Any Call has no numbers on sale for your account right now."
	}
	if taken > 0 {
		note = strings.TrimSpace(note + fmt.Sprintf(" %d numbers were already in your stock from another provider and were left as they are.", taken))
	}
	return Part{Status: "ready", Note: note, Count: len(keep), SyncedAt: now()}, nil
}

// SetProviderIPs stores the addresses Any Call sends calls from (licence check-in reply) on the Any Call
// number provider, so calls to bought numbers are accepted. Only valid IPv4/IPv6 addresses are kept.
func SetProviderIPs(ctx context.Context, db *sql.DB, ips []string) {
	clean := []string{}
	for _, ip := range ips {
		if p := net.ParseIP(strings.TrimSpace(ip)); p != nil && len(clean) < 20 {
			clean = append(clean, p.String())
		}
	}
	v := strings.Join(clean, ",")
	res, err := db.ExecContext(ctx, `UPDATE number_providers SET ips=? WHERE source=? AND ips<>?`, v, Source, v)
	if err != nil {
		return
	}
	if n, _ := res.RowsAffected(); n > 0 && AfterProviderIPs != nil {
		AfterProviderIPs(ctx, db)
	}
}

// BoughtNumber is Any Call's reply to a purchase.
type BoughtNumber struct {
	Number  string `json:"number"`
	Status  string `json:"status"`
	Charged string `json:"charged"`
	Message string `json:"message"`
}

// BuyNumber buys one Any Call number with the linked key. ref makes a retry safe: Any Call charges once
// per idempotency key.
func BuyNumber(ctx context.Context, db *sql.DB, set map[string]string, anycallID int64, ref string) (BoughtNumber, error) {
	var out BoughtNumber
	if set["anycall_api_key"] == "" {
		return out, fmt.Errorf("this switch is not linked to Any Call")
	}
	c := New(set["anycall_api_url"], set["anycall_api_key"])
	body := map[string]any{"number_id": anycallID, "idempotency_key": "sw-" + installID(ctx, db) + "-num-" + ref}
	err := c.Call(ctx, http.MethodPost, "/numbers/buy", body, &out)
	return out, err
}

// RouteNumberHere asks Any Call to send calls for a bought number to this switch (host = this switch's
// public address).
func RouteNumberHere(ctx context.Context, set map[string]string, anycallID int64, host string) error {
	if host == "" {
		return fmt.Errorf("the switch's public address is not known yet")
	}
	c := New(set["anycall_api_url"], set["anycall_api_key"])
	return c.Call(ctx, http.MethodPost, fmt.Sprintf("/numbers/%d/routing", anycallID), map[string]any{"answer": "did_at_ip", "host": host}, nil)
}

var configuredIP string

// SetPublicIP sets the address from anycall.env (ANYCALL_PUBLIC_IP); the service user
// cannot read pjsip.conf, which is Asterisk's own file.
func SetPublicIP(ip string) {
	if p := net.ParseIP(strings.TrimSpace(ip)); p != nil {
		configuredIP = p.String()
	}
}

// PublicIP is the address SIP clients reach this switch on: ANYCALL_PUBLIC_IP, else
// what the installer wrote into pjsip.conf (when this process may read it).
func PublicIP() string {
	if configuredIP != "" {
		return configuredIP
	}
	b, err := os.ReadFile("/etc/asterisk/pjsip.conf")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(k) == "external_signaling_address" {
			if ip := net.ParseIP(strings.TrimSpace(v)); ip != nil {
				return ip.String()
			}
		}
	}
	return ""
}
