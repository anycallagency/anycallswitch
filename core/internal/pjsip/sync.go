// Package pjsip writes Asterisk's realtime PJSIP rows (ps_endpoints, ps_auths,
// ps_aors, ps_endpoint_id_ips). Asterisk reads them live, so a change to one
// account touches only that account: no file rewrite, no reload.
package pjsip

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"strings"
)

const (
	CustomerContext = "anycall-customers"
	CarrierContext  = "anycall-carriers"
)

// CarrierID is the endpoint name Asterisk uses for a carrier.
func CarrierID(id int64) string { return fmt.Sprintf("carrier-%d", id) }

func codecs(c string) string {
	var out []string
	for _, p := range strings.Split(c, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return "ulaw,alaw"
	}
	return strings.Join(out, ",")
}

func remove(ctx context.Context, tx *sql.Tx, id string) error {
	for _, q := range []string{
		`DELETE FROM ps_endpoints WHERE id=?`,
		`DELETE FROM ps_auths WHERE id=?`,
		`DELETE FROM ps_aors WHERE id=?`,
		`DELETE FROM ps_endpoint_id_ips WHERE endpoint=?`,
		`DELETE FROM ps_registrations WHERE id=?`,
	} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	return nil
}

func inTx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// ReservedName reports whether a customer SIP username would take the id of one of the switch's own
// Asterisk endpoints: carrier trunks (carrier-N), number providers (numprov-N), browser lines (web-...),
// the switch's fixed endpoints (acs-..., anycall-...), the transports and Asterisk's "anonymous".
// A customer line with such a name would replace that endpoint and receive its calls.
func ReservedName(u string) bool {
	l := strings.ToLower(strings.TrimSpace(u))
	for _, p := range []string{"carrier-", "numprov-", "web-", "acs-", "anycall-", "transport-"} {
		if strings.HasPrefix(l, p) {
			return true
		}
	}
	switch l {
	case "anonymous", "global", "system", "default":
		return true
	}
	return false
}

// identifyMatch keeps the entries of an IP sign-in list that may stand for a line or trunk. Loopback
// and "any" addresses are dropped: the Web Dialer's WebSocket reaches Asterisk from 127.0.0.1, so a
// line matched by that address would take every browser's calls without a password.
func identifyMatch(list string) string {
	var out []string
	for _, e := range strings.Split(strings.ReplaceAll(list, " ", ""), ",") {
		if e == "" || strings.EqualFold(e, "localhost") {
			continue
		}
		if _, n, err := net.ParseCIDR(e); err == nil {
			if ones, _ := n.Mask.Size(); ones == 0 || n.Contains(net.IPv4(127, 0, 0, 1)) || n.Contains(net.IPv6loopback) {
				continue
			}
		} else if ip := net.ParseIP(e); ip != nil && (ip.IsLoopback() || ip.IsUnspecified()) {
			continue
		}
		out = append(out, e)
	}
	return strings.Join(out, ",")
}

// CleanIdentify runs at start-up: IP sign-in rows written before identifyMatch existed lose their
// loopback and "any" entries, and a row left with nothing is removed.
func CleanIdentify(ctx context.Context, db *sql.DB) (int, error) {
	rows, err := db.QueryContext(ctx, "SELECT id, `match` FROM ps_endpoint_id_ips")
	if err != nil {
		return 0, err
	}
	type fix struct{ id, match string }
	var fixes []fix
	for rows.Next() {
		var id, m string
		if rows.Scan(&id, &m) == nil {
			if c := identifyMatch(m); c != strings.ReplaceAll(m, " ", "") {
				fixes = append(fixes, fix{id, c})
			}
		}
	}
	rows.Close()
	for _, f := range fixes {
		if f.match == "" {
			_, err = db.ExecContext(ctx, `DELETE FROM ps_endpoint_id_ips WHERE id=?`, f.id)
		} else {
			_, err = db.ExecContext(ctx, "UPDATE ps_endpoint_id_ips SET `match`=? WHERE id=?", f.match, f.id)
		}
		if err != nil {
			return 0, err
		}
	}
	return len(fixes), nil
}

// ErrReservedName: SyncSIPAccount refuses to write a customer line under a reserved name.
var ErrReservedName = errors.New("this SIP username is reserved for the switch's own trunks")

// SyncSIPAccount mirrors one customer SIP account. Disabled or deleted
// accounts (and accounts of suspended customers) are removed from Asterisk.
func SyncSIPAccount(ctx context.Context, db *sql.DB, sipID int64, oldUsername string) error {
	var user, secret, authType, ipAllow, codec, status, custStatus, nat, dtmf, deny, permit string
	var qualify, maxContacts int
	err := db.QueryRowContext(ctx, `SELECT s.username, s.secret, s.auth_type, s.ip_allow, s.codecs, s.status, c.status,
			s.nat, s.dtmf_mode, s.deny, s.permit, s.qualify_seconds, s.max_contacts
		FROM sip_accounts s JOIN customers c ON c.id=s.customer_id WHERE s.id=?`, sipID).
		Scan(&user, &secret, &authType, &ipAllow, &codec, &status, &custStatus, &nat, &dtmf, &deny, &permit, &qualify, &maxContacts)
	missing := err == sql.ErrNoRows
	if err != nil && !missing {
		return err
	}
	// never touch a switch endpoint because a customer row carries its name (import, old data, any path)
	if ReservedName(user) {
		return ErrReservedName
	}
	if ReservedName(oldUsername) {
		oldUsername = ""
	}
	return inTx(ctx, db, func(tx *sql.Tx) error {
		if oldUsername != "" && oldUsername != user {
			if err := remove(ctx, tx, oldUsername); err != nil {
				return err
			}
		}
		if missing {
			return nil
		}
		if err := remove(ctx, tx, user); err != nil {
			return err
		}
		if status != "active" || custStatus != "active" {
			return nil
		}
		auth := sql.NullString{String: user, Valid: authType == "password"}
		identify := "username"
		if authType == "ip" {
			identify = "ip"
		}
		if maxContacts <= 0 {
			maxContacts = 1
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO ps_endpoints
			(id, transport, aors, auth, context, disallow, allow, direct_media, rtp_symmetric, force_rport, rewrite_contact, trust_id_inbound, identify_by,
			 dtmf_mode, deny, permit)
			VALUES (?, 'transport-udp', ?, ?, ?, 'all', ?, 'no', ?, ?, ?, 'no', ?, ?, ?, ?)`,
			user, user, auth, CustomerContext, codecs(codec), nat, nat, nat, identify, dtmf, nullStr(acl(deny)), nullStr(acl(permit))); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO ps_aors (id, max_contacts, remove_existing, qualify_frequency, default_expiration)
			VALUES (?, ?, 'yes', ?, 600)`, user, maxContacts, qualify); err != nil {
			return err
		}
		if authType == "password" {
			if _, err := tx.ExecContext(ctx, `INSERT INTO ps_auths (id, auth_type, username, password) VALUES (?, 'userpass', ?, ?)`,
				user, user, secret); err != nil {
				return err
			}
		} else if m := identifyMatch(ipAllow); m != "" {
			if _, err := tx.ExecContext(ctx, `INSERT INTO ps_endpoint_id_ips (id, endpoint, `+"`match`"+`) VALUES (?, ?, ?)`,
				"ip-"+user, user, m); err != nil {
				return err
			}
		}
		return nil
	})
}

// SyncCarrier mirrors one carrier trunk (outbound by host, inbound identified by IP).
func SyncCarrier(ctx context.Context, db *sql.DB, carrierID int64) error {
	var host, transport, username, secret, codec, status, fromUser, fromDomain, dtmf, inboundIPs string
	var port, qualify int
	var register bool
	err := db.QueryRowContext(ctx, `SELECT host, port, transport, username, secret, codecs, status, from_user, from_domain, dtmf_mode,
			qualify_seconds, register, inbound_ips FROM carriers WHERE id=?`, carrierID).
		Scan(&host, &port, &transport, &username, &secret, &codec, &status, &fromUser, &fromDomain, &dtmf, &qualify, &register, &inboundIPs)
	missing := err == sql.ErrNoRows
	if err != nil && !missing {
		return err
	}
	id := CarrierID(carrierID)
	return inTx(ctx, db, func(tx *sql.Tx) error {
		if err := remove(ctx, tx, id); err != nil {
			return err
		}
		if missing || status != "active" {
			return nil
		}
		outAuth := sql.NullString{String: id, Valid: username != ""}
		if fromUser == "" {
			fromUser = username
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO ps_endpoints
			(id, transport, aors, outbound_auth, context, disallow, allow, direct_media, rtp_symmetric, force_rport, rewrite_contact, from_user, from_domain,
			 send_rpid, identify_by, dtmf_mode)
			VALUES (?, ?, ?, ?, ?, 'all', ?, 'no', 'yes', 'yes', 'no', ?, ?, 'yes', 'ip', ?)`,
			id, "transport-"+transport, id, outAuth, CarrierContext, codecs(codec), nullStr(fromUser), nullStr(fromDomain), dtmf); err != nil {
			return err
		}
		contact := fmt.Sprintf("sip:%s:%d", host, port)
		if transport == "tcp" {
			contact += ";transport=tcp"
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO ps_aors (id, contact, qualify_frequency) VALUES (?, ?, ?)`, id, contact, qualify); err != nil {
			return err
		}
		if register && username != "" {
			server := fmt.Sprintf("sip:%s:%d", host, port)
			client := fmt.Sprintf("sip:%s@%s:%d", username, host, port)
			if transport == "tcp" {
				server += ";transport=tcp"
				client += ";transport=tcp"
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO ps_registrations (id, server_uri, client_uri, contact_user, outbound_auth, transport,
				expiration, retry_interval, forbidden_retry_interval, max_retries, auth_rejection_permanent, line, endpoint)
				VALUES (?, ?, ?, ?, ?, ?, 3600, 60, 600, 10000, 'no', 'yes', ?)`,
				id, server, client, username, id, "transport-"+transport, id); err != nil {
				return err
			}
		}
		if username != "" {
			if _, err := tx.ExecContext(ctx, `INSERT INTO ps_auths (id, auth_type, username, password) VALUES (?, 'userpass', ?, ?)`,
				id, username, secret); err != nil {
				return err
			}
		}
		// The host (resolved by Asterisk) plus any extra addresses the carrier sends calls from.
		match := host
		if extra := strings.ReplaceAll(strings.TrimSpace(inboundIPs), " ", ""); extra != "" {
			match += "," + extra
		}
		if match = identifyMatch(match); match == "" {
			return nil
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO ps_endpoint_id_ips (id, endpoint, `+"`match`"+`) VALUES (?, ?, ?)`, "ip-"+id, id, match)
		return err
	})
}

// SyncCustomer re-syncs every SIP account of a customer (status changes).
func SyncCustomer(ctx context.Context, db *sql.DB, customerID int64) error {
	rows, err := db.QueryContext(ctx, `SELECT id FROM sip_accounts WHERE customer_id=?`, customerID)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err := SyncSIPAccount(ctx, db, id, ""); err != nil {
			return err
		}
	}
	return nil
}

// RemoveEndpoint deletes an endpoint by name (used after a hard delete).
func RemoveEndpoint(ctx context.Context, db *sql.DB, id string) error {
	return inTx(ctx, db, func(tx *sql.Tx) error { return remove(ctx, tx, id) })
}

func nullStr(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

// acl tidies "1.2.3.4, 10.0.0.0/8" into Asterisk's comma list.
func acl(s string) string { return strings.ReplaceAll(strings.TrimSpace(s), " ", "") }

// Prune removes customer endpoints whose SIP account no longer exists
// (after a customer and its accounts are deleted).
func Prune(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `SELECT e.id FROM ps_endpoints e LEFT JOIN sip_accounts s ON s.username=e.id
		WHERE e.context=? AND s.id IS NULL`, CustomerContext)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err := RemoveEndpoint(ctx, db, id); err != nil {
			return err
		}
	}
	return nil
}
