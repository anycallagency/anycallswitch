package dialer

import (
	"context"
	"database/sql"
	"errors"
)

// WebContext is the dialplan context browser lines call into.
const WebContext = "anycall-webrtc"

// WebLine is what a browser needs to sign in for one SIP account.
type WebLine struct {
	SIPID    int64  `json:"sip_id"`
	SIPUser  string `json:"sip_username"`
	Endpoint string `json:"user"`
	Secret   string `json:"password"`
	CustID   int64  `json:"customer_id"`
}

// ErrNameLong: the browser line is "web-" + username, and Asterisk ids hold 40 characters.
var ErrNameLong = errors.New("This SIP account's username is longer than 36 characters, too long for the web dialer.")

// ErrLineOff means the SIP account (or its customer) is not active.
var ErrLineOff = errors.New("This SIP account or its customer is not active, so it cannot make calls.")

// EnsureWebLine makes sure a SIP account has a browser line in Asterisk and returns its sign-in.
// The line has its own password; the account's real SIP password never reaches a browser.
func EnsureWebLine(ctx context.Context, db *sql.DB, sipID int64, newSecret bool) (WebLine, error) {
	var l WebLine
	var status, custStatus string
	err := db.QueryRowContext(ctx, `SELECT s.username, s.customer_id, s.status, c.status FROM sip_accounts s JOIN customers c ON c.id=s.customer_id WHERE s.id=?`, sipID).
		Scan(&l.SIPUser, &l.CustID, &status, &custStatus)
	if err != nil {
		return l, err
	}
	l.SIPID = sipID
	if status != "active" || custStatus != "active" {
		return l, ErrLineOff
	}
	if len(l.SIPUser) > 36 {
		return l, ErrNameLong
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return l, err
	}
	defer tx.Rollback()
	var oldEndpoint string
	err = tx.QueryRowContext(ctx, `SELECT endpoint, secret FROM webrtc_lines WHERE sip_account_id=? FOR UPDATE`, sipID).Scan(&oldEndpoint, &l.Secret)
	if err != nil && err != sql.ErrNoRows {
		return l, err
	}
	l.Endpoint = clip("web-"+l.SIPUser, 40)
	if l.Secret == "" || newSecret {
		l.Secret = randHex(12)
	}
	if oldEndpoint != "" && oldEndpoint != l.Endpoint {
		if err := removeRealtime(ctx, tx, oldEndpoint); err != nil {
			return l, err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO webrtc_lines (sip_account_id, endpoint, secret, last_used_at) VALUES (?,?,?,UTC_TIMESTAMP())
		ON DUPLICATE KEY UPDATE endpoint=VALUES(endpoint), secret=VALUES(secret), last_used_at=UTC_TIMESTAMP()`, sipID, l.Endpoint, l.Secret); err != nil {
		return l, err
	}
	if err := removeRealtime(ctx, tx, l.Endpoint); err != nil {
		return l, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO ps_endpoints (id, transport, aors, auth, context, disallow, allow, direct_media, rtp_symmetric, force_rport,
			rewrite_contact, trust_id_inbound, identify_by, dtmf_mode, webrtc, dtls_auto_generate_cert)
		VALUES (?, 'transport-ws', ?, ?, ?, 'all', 'ulaw,alaw,opus', 'no', 'yes', 'yes', 'yes', 'no', 'username', 'info', 'yes', 'yes')`,
		l.Endpoint, l.Endpoint, l.Endpoint, WebContext); err != nil {
		return l, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO ps_aors (id, max_contacts, remove_existing, qualify_frequency, default_expiration) VALUES (?, 3, 'yes', 0, 300)`, l.Endpoint); err != nil {
		return l, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO ps_auths (id, auth_type, username, password) VALUES (?, 'userpass', ?, ?)`, l.Endpoint, l.Endpoint, l.Secret); err != nil {
		return l, err
	}
	return l, tx.Commit()
}

func removeRealtime(ctx context.Context, tx *sql.Tx, id string) error {
	for _, q := range []string{`DELETE FROM ps_endpoints WHERE id=?`, `DELETE FROM ps_auths WHERE id=?`, `DELETE FROM ps_aors WHERE id=?`} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	return nil
}

// CleanWebLines removes browser lines whose SIP account was deleted or disabled, or whose customer is not active.
// A line comes back the next time someone opens the dialer for an active account.
func CleanWebLines(ctx context.Context, db *sql.DB) (int, error) {
	rows, err := db.QueryContext(ctx, `SELECT w.sip_account_id, w.endpoint FROM webrtc_lines w
		LEFT JOIN sip_accounts s ON s.id=w.sip_account_id LEFT JOIN customers c ON c.id=s.customer_id
		WHERE s.id IS NULL OR s.status<>'active' OR c.status<>'active' OR w.endpoint <> LEFT(CONCAT('web-', s.username), 40)`)
	if err != nil {
		return 0, err
	}
	type gone struct {
		id       int64
		endpoint string
	}
	var list []gone
	for rows.Next() {
		var g gone
		rows.Scan(&g.id, &g.endpoint)
		list = append(list, g)
	}
	rows.Close()
	for _, g := range list {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return 0, err
		}
		if err := removeRealtime(ctx, tx, g.endpoint); err != nil {
			tx.Rollback()
			return 0, err
		}
		tx.ExecContext(ctx, `DELETE FROM webrtc_lines WHERE sip_account_id=?`, g.id)
		if err := tx.Commit(); err != nil {
			return 0, err
		}
	}
	return len(list), nil
}
