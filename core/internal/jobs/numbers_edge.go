package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"anycall-switch/internal/anycall"
	"anycall-switch/internal/pjsip"
)

// IPForwardEndpoint is the SIP endpoint inbound calls use when a number forwards to a bare IP address
// (Dial PJSIP/acs-ipfwd/sip:<number>@<ip:port>). It has no address of its own and accepts no calls.
const IPForwardEndpoint = "acs-ipfwd"

// NumberProviderEndpoint is the inbound-only endpoint for one number provider's IPs.
func NumberProviderEndpoint(id int64) string { return fmt.Sprintf("numprov-%d", id) }

// EnsureIPForwardEndpoint creates the IP-forward endpoint once; calling it again changes nothing.
func EnsureIPForwardEndpoint(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `INSERT IGNORE INTO ps_endpoints (id, transport, context, disallow, allow, direct_media, rtp_symmetric,
		force_rport, rewrite_contact, send_rpid) VALUES (?, 'transport-udp', ?, 'all', 'ulaw,alaw', 'no', 'yes', 'yes', 'no', 'yes')`,
		IPForwardEndpoint, pjsip.CarrierContext)
	return err
}

// SyncNumberProviders whitelists every enabled number provider's IPs at the SIP edge: calls from them are
// identified by source IP and land in the carriers' inbound context, where numbers are looked up.
// A provider turned off, or with no IPs, loses its endpoint. It returns how many IPs are whitelisted.
func SyncNumberProviders(ctx context.Context, db *sql.DB) (int, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, ips, enabled FROM number_providers`)
	if err != nil {
		return 0, err
	}
	type prov struct {
		id  int64
		ips []string
		on  bool
	}
	var list []prov
	for rows.Next() {
		var p prov
		var ips string
		if err := rows.Scan(&p.id, &ips, &p.on); err != nil {
			rows.Close()
			return 0, err
		}
		for _, ip := range strings.FieldsFunc(ips, func(r rune) bool { return r == ',' || r == '\n' || r == ' ' || r == ';' }) {
			p.ips = append(p.ips, strings.TrimSpace(ip))
		}
		list = append(list, p)
	}
	rows.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	// drop every number-provider endpoint, then write the current ones
	if _, err := tx.ExecContext(ctx, `DELETE FROM ps_endpoint_id_ips WHERE endpoint LIKE 'numprov-%'`); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM ps_endpoints WHERE id LIKE 'numprov-%'`); err != nil {
		return 0, err
	}
	n := 0
	for _, p := range list {
		if !p.on || len(p.ips) == 0 {
			continue
		}
		id := NumberProviderEndpoint(p.id)
		if _, err := tx.ExecContext(ctx, `INSERT INTO ps_endpoints (id, transport, context, disallow, allow, direct_media, rtp_symmetric,
			force_rport, rewrite_contact, identify_by) VALUES (?, 'transport-udp', ?, 'all', 'ulaw,alaw', 'no', 'yes', 'yes', 'no', 'ip')`,
			id, pjsip.CarrierContext); err != nil {
			return 0, err
		}
		for i, ip := range p.ips {
			if _, err := tx.ExecContext(ctx, "INSERT INTO ps_endpoint_id_ips (id, endpoint, `match`) VALUES (?, ?, ?)",
				fmt.Sprintf("ip-%s-%d", id, i), id, ip); err != nil {
				return 0, err
			}
			n++
		}
	}
	return n, tx.Commit()
}

func init() {
	// Any Call tells the switch, at its licence check-in, which addresses its calls come from
	anycall.AfterProviderIPs = func(ctx context.Context, db *sql.DB) { SyncNumberProviders(ctx, db) }
}
