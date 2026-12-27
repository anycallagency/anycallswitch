package anycall

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"anycall-switch/internal/money"
)

// Numbers through the linked Any Call key. Any Call's numbers on sale are copied into the switch's own
// stock (dids, provider "Any Call", anycall_id = Any Call's id), priced at Any Call's price + markup.
// When a customer buys one, BuyNumber buys that number at Any Call with the key before the switch
// sells it, then asks Any Call to send its calls to this switch.

// AfterProviderIPs is set by the jobs package: it brings the SIP whitelist of number providers in line
// with the stored addresses. changed says the stored list is new.
var AfterProviderIPs func(ctx context.Context, db *sql.DB, changed bool)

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
	// a new provider row has no addresses yet: check in now, so calls are accepted from the first number
	var ips string
	if db.QueryRowContext(ctx, `SELECT ips FROM number_providers WHERE id=?`, provID).Scan(&ips) == nil && ips == "" {
		RecheckLicense()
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

// sentIPsKV keeps the addresses Any Call sent last, to tell them from the ones the owner typed.
const sentIPsKV = "anycall_sip_ips"

// SetProviderIPs stores the addresses Any Call sends calls from (licence check-in reply) on the Any Call
// number provider, so calls to bought numbers are accepted. Addresses the owner typed there stay.
func SetProviderIPs(ctx context.Context, db *sql.DB, ips []string) {
	var cur, prev string
	err := db.QueryRowContext(ctx, `SELECT ips FROM number_providers WHERE source=? ORDER BY id LIMIT 1`, Source).Scan(&cur)
	if err == sql.ErrNoRows {
		return // no Any Call numbers loaded yet; SyncNumbers asks for a new check-in when it makes the row
	}
	if err == nil {
		if err = db.QueryRowContext(ctx, `SELECT v FROM settings WHERE k=?`, sentIPsKV).Scan(&prev); err == sql.ErrNoRows {
			err = nil
		}
	}
	if err != nil {
		log.Printf("anycall: reading the addresses Any Call sends calls from: %v", err)
		return
	}
	v, sent := mergeIPs(cur, prev, ips)
	if v != cur {
		_, err = db.ExecContext(ctx, `UPDATE number_providers SET ips=? WHERE source=?`, v, Source)
	}
	if err == nil && sent != prev {
		_, err = db.ExecContext(ctx, `INSERT INTO settings (k, v) VALUES (?, ?) ON DUPLICATE KEY UPDATE v=VALUES(v)`, sentIPsKV, sent)
	}
	if err != nil {
		log.Printf("anycall: storing the addresses Any Call sends calls from: %v", err)
		return
	}
	if AfterProviderIPs != nil {
		AfterProviderIPs(ctx, db, v != cur) // every check-in, so a whitelist that was not written gets repaired
	}
}

// mergeIPs is the new address list: what Any Call sends now, then what the owner typed (everything in cur
// that Any Call did not send last time). sent is the clean list Any Call sent. Only valid addresses of
// Any Call's are kept, 20 at most, and the list never outgrows its 255-character column.
func mergeIPs(cur, prev string, ips []string) (list, sent string) {
	split := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == ';' || r == '\n' || r == '\r' })
	}
	var out []string
	size := 0
	have := map[string]bool{}
	add := func(ip string) {
		if have[ip] || size+len(ip)+1 > 255 {
			return
		}
		have[ip] = true
		size += len(ip) + 1
		out = append(out, ip)
	}
	for _, ip := range ips {
		if p := net.ParseIP(strings.TrimSpace(ip)); p != nil && len(out) < 20 {
			add(p.String())
		}
	}
	sent = strings.Join(out, ",")
	old := map[string]bool{}
	for _, ip := range split(prev) {
		old[ip] = true
	}
	for _, ip := range split(cur) {
		if !old[ip] {
			add(ip)
		}
	}
	return strings.Join(out, ","), sent
}

var (
	seenMu   sync.RWMutex
	seenIP   string
	mismatch string // the last "seen at X, sent to Y" pair, and how often in a row
	misses   int
)

func isIPv4(ip string) bool { p := net.ParseIP(ip); return p != nil && p.To4() != nil }

// noteSeenIP keeps the address Any Call saw this check-in come from. After one check-in that slipped
// through over IPv6 it checks in again soon; when the address keeps differing from this switch's public one
// while it holds Any Call numbers, it warns on the System page, once per pair of addresses.
func noteSeenIP(ctx context.Context, db *sql.DB, ip string) {
	was := SeenIP()
	setSeenIP(ip)
	seen, pub := SeenIP(), PublicIP()
	if isIPv4(was) && seen != "" && !isIPv4(seen) {
		time.AfterFunc(30*time.Second, func() {
			viaIPv4.CloseIdleConnections() // or the next check-in would use the same IPv6 connection
			RecheckLicense()
		})
	}
	if !addressMismatch(seen, pub) {
		return
	}
	var held int
	db.QueryRowContext(ctx, `SELECT COUNT(*) FROM dids WHERE anycall_owned=1`).Scan(&held)
	if held == 0 {
		return
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO system_events (severity, scope, message) VALUES ('warning', 'numbers', ?)`,
		fmt.Sprintf("Calls to numbers bought from Any Call may be refused: Any Call sees this switch at %s, but its public address is %s. Both must be the same IPv4 address.", seen, pub)); err != nil {
		log.Printf("anycall: system event not saved: %v", err)
	}
}

// addressMismatch is true the second time in a row the same two different addresses are seen.
func addressMismatch(seen, pub string) bool {
	seenMu.Lock()
	defer seenMu.Unlock()
	if seen == "" || pub == "" || seen == pub {
		mismatch, misses = "", 0
		return false
	}
	if p := seen + " " + pub; p != mismatch {
		mismatch, misses = p, 0
	}
	misses++
	return misses == 2
}

func setSeenIP(ip string) {
	p := net.ParseIP(strings.TrimSpace(ip))
	seenMu.Lock()
	defer seenMu.Unlock()
	seenIP = ""
	if p != nil {
		seenIP = p.String()
	}
}

// SeenIP is the address Any Call saw the last check-in come from ("" when not known). Any Call sends calls
// for bought numbers from its trusted address only to a switch at this address.
func SeenIP() string {
	seenMu.RLock()
	defer seenMu.RUnlock()
	return seenIP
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
func BuyNumber(ctx context.Context, db dbtx, set map[string]string, anycallID int64, ref string) (BoughtNumber, error) {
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
