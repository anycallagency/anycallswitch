// Package anycall links this switch to an Any Call account with one API key. From the key it sets up
// SMS (provider, default route, prices per country) and eSIM (supplier and packages) by itself, keeps the
// prices fresh once a day, and reads the account balance. Rows it manages carry source='anycall'; rows an
// admin typed are never changed by a sync.
package anycall

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// DefaultURL is the Any Call customer API.
const DefaultURL = "https://anycallagency.org/api/customer/v1"

// Source marks rows the link manages.
const Source = "anycall"

// APIError is a refusal from Any Call, in its own words.
type APIError struct {
	Status        int
	Code, Message string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("Any Call answered HTTP %d", e.Status)
}

// IsAuth is true when the key itself was refused.
func IsAuth(err error) bool {
	var e *APIError
	return errors.As(err, &e) && (e.Status == 401 || e.Code == "UNAUTHENTICATED")
}

// Client talks to the Any Call customer API with one key. Requests are spaced so a long sync stays
// under the API's limit (120 a minute per key).
type Client struct {
	Base, Key string
	HTTP      *http.Client
	Gap       time.Duration // time between requests; 0 = none

	mu   sync.Mutex
	next time.Time
}

// viaIPv4 reaches Any Call over IPv4 when the server has it. Any Call sends calls for bought numbers to
// the address the check-ins come from, and those calls run over IPv4. On a server without working IPv4
// it falls back to the normal way, so the key check still gets through.
var viaIPv4 = func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	d := &net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}
	t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if conn, err := d.DialContext(ctx, "tcp4", addr); err == nil {
			return conn, nil
		}
		return d.DialContext(ctx, network, addr)
	}
	return t
}()

// New makes a client for the stored settings.
func New(base, key string) *Client {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = DefaultURL
	}
	return &Client{Base: base, Key: strings.TrimSpace(key), HTTP: &http.Client{Timeout: 25 * time.Second, Transport: viaIPv4}, Gap: 600 * time.Millisecond}
}

func (c *Client) wait(ctx context.Context) error {
	if c.Gap <= 0 {
		return nil
	}
	c.mu.Lock()
	now := time.Now()
	at := c.next
	if at.Before(now) {
		at = now
	}
	c.next = at.Add(c.Gap)
	c.mu.Unlock()
	select {
	case <-time.After(time.Until(at)):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Call sends one request and decodes the "data" part of {"ok":true,"data":...} into out.
func (c *Client) Call(ctx context.Context, method, path string, body, out any) error {
	for try := 0; ; try++ {
		err := c.call(ctx, method, path, body, out)
		var e *APIError
		if try == 0 && errors.As(err, &e) && e.Status == 429 && method == http.MethodGet {
			select { // the API's per-minute limit: wait it out once
			case <-time.After(30 * time.Second):
				continue
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return err
	}
}

func (c *Client) call(ctx context.Context, method, path string, body, out any) error {
	if c.Key == "" {
		return &APIError{Status: 401, Code: "UNAUTHENTICATED", Message: "No Any Call API key is set."}
	}
	if err := c.wait(ctx); err != nil {
		return err
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "AnyCallSwitch")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("Any Call could not be reached: %w", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	var env struct {
		OK    bool            `json:"ok"`
		Data  json.RawMessage `json:"data"`
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return &APIError{Status: res.StatusCode, Code: "BAD_REPLY", Message: fmt.Sprintf("Any Call answered HTTP %d with something that is not JSON.", res.StatusCode)}
	}
	if !env.OK || res.StatusCode >= 400 {
		return &APIError{Status: res.StatusCode, Code: env.Error.Code, Message: env.Error.Message}
	}
	if out != nil && len(env.Data) > 0 {
		return json.Unmarshal(env.Data, out)
	}
	return nil
}

// Account is the Any Call account the key belongs to.
type Account struct {
	Name      string `json:"display_name"`
	Email     string `json:"email"`
	Plan      string `json:"plan_name"`
	Currency  string `json:"currency"`
	Balance   string `json:"balance"`
	Available string `json:"available"`
}

// Account reads the key's account; it is also the key check.
func (c *Client) Account(ctx context.Context) (Account, error) {
	var a Account
	err := c.Call(ctx, http.MethodGet, "/account", nil, &a)
	return a, err
}

// ------------------------------------------------------------------ state

// Part is how one service stands.
type Part struct {
	Status   string     `json:"status"` // off, syncing, ready, unavailable, error
	Note     string     `json:"note,omitempty"`
	Count    int        `json:"count"`
	SyncedAt *time.Time `json:"synced_at,omitempty"`
}

// State is kept in the anycall_state setting and shown on the Connect Any Call screen.
type State struct {
	Account   *Account   `json:"account,omitempty"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	KeyError  string     `json:"key_error,omitempty"`
	SMS       Part       `json:"sms"`
	ESIM      Part       `json:"esim"`
	Numbers   Part       `json:"numbers"`
}

var stateMu sync.Mutex

// LoadState reads the stored state.
func LoadState(ctx context.Context, db *sql.DB) State {
	var raw string
	db.QueryRowContext(ctx, `SELECT v FROM settings WHERE k='anycall_state'`).Scan(&raw)
	var s State
	json.Unmarshal([]byte(raw), &s)
	if s.SMS.Status == "" {
		s.SMS.Status = "off"
	}
	if s.ESIM.Status == "" {
		s.ESIM.Status = "off"
	}
	return s
}

// UpdateState changes the stored state under a lock, so the SMS and eSIM syncs do not overwrite each other.
func UpdateState(ctx context.Context, db *sql.DB, fn func(*State)) {
	stateMu.Lock()
	defer stateMu.Unlock()
	s := LoadState(ctx, db)
	fn(&s)
	b, _ := json.Marshal(s)
	db.ExecContext(ctx, `INSERT INTO settings (k, v) VALUES ('anycall_state', ?) ON DUPLICATE KEY UPDATE v=VALUES(v)`, string(b))
}

func now() *time.Time {
	t := time.Now().UTC().Truncate(time.Second)
	return &t
}

// unavailable turns an Any Call refusal into the note shown to the admin, and says whether the service is
// simply not opened for this account (as opposed to a fault worth retrying).
func unavailable(err error) (string, bool) {
	var e *APIError
	if errors.As(err, &e) && (e.Status == 403 || e.Status == 404) {
		return "Any Call has not opened this for your account yet: " + e.Error() + " Ask Any Call support to switch it on, then press Sync now.", true
	}
	return err.Error(), false
}
