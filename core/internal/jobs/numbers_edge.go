package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strings"
	"sync"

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

func splitIPs(s string) []string {
	var out []string
	for _, ip := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' || r == ' ' || r == ';' }) {
		if ip = strings.TrimSpace(ip); ip != "" {
			out = append(out, ip)
		}
	}
	return out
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
		p.ips = splitIPs(ips)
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

// UnbanSIP lifts a SIP ban on one address (set by main: fail2ban). nil = not set up.
var UnbanSIP func(ctx context.Context, ip string)

// anycallEdgeMissing lists the Any Call provider's addresses that are not whitelisted at the SIP edge.
func anycallEdgeMissing(ctx context.Context, db *sql.DB) (missing, all []string, err error) {
	rows, err := db.QueryContext(ctx, `SELECT id, ips FROM number_providers WHERE source=? AND enabled=1`, anycall.Source)
	if err != nil {
		return nil, nil, err
	}
	want := map[int64][]string{}
	for rows.Next() {
		var id int64
		var ips string
		if err := rows.Scan(&id, &ips); err != nil {
			rows.Close()
			return nil, nil, err
		}
		want[id] = splitIPs(ips)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	for id, ips := range want {
		ep := NumberProviderEndpoint(id)
		for _, ip := range ips {
			all = append(all, ip)
			var n int
			if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ps_endpoint_id_ips i JOIN ps_endpoints e ON e.id=i.endpoint WHERE i.endpoint=? AND i.`match`=?", ep, ip).Scan(&n); err != nil {
				return nil, nil, err
			}
			if n == 0 {
				missing = append(missing, ip)
			}
		}
	}
	return missing, all, nil
}

// afterProviderIPs runs at each good check-in. It writes the whitelist when the addresses changed or one is
// missing (an earlier write failed, or the provider was switched back on), and lifts a ban such an address
// got while the switch did not know it yet: calls it refused look like break-in attempts to fail2ban.
func afterProviderIPs(ctx context.Context, db *sql.DB, changed bool) {
	missing, all, err := anycallEdgeMissing(ctx, db)
	if err != nil {
		log.Printf("numbers: checking the addresses Any Call sends calls from: %v", err)
		return
	}
	if !changed && len(missing) == 0 {
		return
	}
	if _, err := SyncNumberProviders(ctx, db); err != nil {
		log.Printf("numbers: could not whitelist the addresses Any Call sends calls from, trying again at the next check-in: %v", err)
		return
	}
	if UnbanSIP != nil && unbanning.TryLock() {
		go func() { // on its own: a fail2ban that hangs must not hold up the check-ins
			defer unbanning.Unlock()
			for _, ip := range all {
				UnbanSIP(context.WithoutCancel(ctx), ip)
			}
		}()
	}
}

var unbanning sync.Mutex

func init() {
	// Any Call tells the switch, at its licence check-in, which addresses its calls come from
	anycall.AfterProviderIPs = afterProviderIPs
}
