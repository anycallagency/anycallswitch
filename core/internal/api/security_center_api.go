package api

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// ---------------------------------------------------------------- servers and IPs

// asteriskConf reads "key = value" pairs from one section of an Asterisk config file.
func asteriskConf(path, section string) map[string]string {
	out := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	cur := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if i := strings.Index(line, ";"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		if strings.HasPrefix(line, "[") {
			cur = strings.Trim(line, "[]")
			if i := strings.Index(cur, "]"); i >= 0 {
				cur = cur[:i]
			}
			continue
		}
		if cur != section {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok {
			out[strings.TrimSpace(strings.TrimPrefix(k, ">"))] = strings.TrimSpace(strings.TrimPrefix(v, ">"))
		}
	}
	return out
}

func astDir() string {
	if d := os.Getenv("ANYCALL_ASTERISK_DIR"); d != "" {
		return d
	}
	return "/etc/asterisk"
}

func (a *API) systemServers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	host, _ := os.Hostname()
	ifaces := []map[string]any{}
	list, _ := net.Interfaces()
	for _, it := range list {
		addrs, _ := it.Addrs()
		var v4, v6 []string
		for _, ad := range addrs {
			ipn, ok := ad.(*net.IPNet)
			if !ok {
				continue
			}
			if ipn.IP.To4() != nil {
				v4 = append(v4, ad.String())
			} else if !ipn.IP.IsLinkLocalUnicast() {
				v6 = append(v6, ad.String())
			}
		}
		if len(v4)+len(v6) == 0 {
			continue
		}
		ifaces = append(ifaces, map[string]any{"name": it.Name, "up": it.Flags&net.FlagUp != 0,
			"loopback": it.Flags&net.FlagLoopback != 0, "ipv4": v4, "ipv6": v6, "mac": it.HardwareAddr.String()})
	}

	dir := astDir()
	_, statErr := os.Stat(dir + "/pjsip.conf")
	confRead := statErr == nil
	transports := []map[string]any{}
	for _, t := range []string{"transport-udp", "transport-tcp", "transport-tls"} {
		c := asteriskConf(dir+"/pjsip.conf", t)
		if len(c) == 0 {
			continue
		}
		clean := func(v string) string { // install templates carry @PLACEHOLDERS@ until set up
			if strings.Contains(v, "@") {
				return ""
			}
			return v
		}
		transports = append(transports, map[string]any{"name": t, "protocol": c["protocol"], "bind": c["bind"],
			"external_signaling": clean(c["external_signaling_address"]), "external_media": clean(c["external_media_address"])})
	}
	if len(transports) == 0 {
		transports = append(transports, map[string]any{"name": "transport-udp", "protocol": "udp", "bind": "0.0.0.0:5060", "default": true},
			map[string]any{"name": "transport-tcp", "protocol": "tcp", "bind": "0.0.0.0:5060", "default": true})
	}
	rtp := asteriskConf(dir+"/rtp.conf", "general")
	rtpStart, rtpEnd := def2(rtp["rtpstart"], "10000"), def2(rtp["rtpend"], "20000")

	public := func(addr string) bool { // listening on every address, or on a non-loopback one
		h, _, err := net.SplitHostPort(addr)
		if err != nil || h == "" || h == "0.0.0.0" || h == "::" {
			return true
		}
		ip := net.ParseIP(h)
		return h != "localhost" && (ip == nil || !ip.IsLoopback())
	}
	listen := def2(os.Getenv("ANYCALL_LISTEN"), ":8080")
	agiAddr := def2(os.Getenv("ANYCALL_AGI_LISTEN"), "127.0.0.1:4573")
	amiAddr := def2(os.Getenv("ANYCALL_AMI"), "127.0.0.1:5038")
	ports := []map[string]any{
		{"service": "SIP signalling", "proto": "UDP/TCP", "port": "5060", "public": true},
		{"service": "RTP media", "proto": "UDP", "port": rtpStart + "–" + rtpEnd, "public": true},
		{"service": "Web panel and API", "proto": "TCP", "port": listen, "public": public(listen)},
		{"service": "Call engine (FastAGI)", "proto": "TCP", "port": agiAddr, "public": public(agiAddr)},
		{"service": "Asterisk manager (AMI)", "proto": "TCP", "port": amiAddr, "public": public(amiAddr)},
	}
	for _, t := range transports {
		if b, _ := t["bind"].(string); b != "" {
			if _, p, err := net.SplitHostPort(b); err == nil && p != "5060" {
				ports[0]["port"] = p
			}
		}
	}

	// trunks and where they resolve to
	type trunk struct {
		ID        int64    `json:"id"`
		Name      string   `json:"name"`
		Host      string   `json:"host"`
		Port      int      `json:"port"`
		Transport string   `json:"transport"`
		Status    string   `json:"status"`
		Resolved  []string `json:"resolved"`
		Error     string   `json:"error"`
		Sign      bool     `json:"stir_sign"`
	}
	trunks := []*trunk{}
	rows, err := a.DB.QueryContext(ctx, `SELECT c.id, c.name, c.host, c.port, c.transport, c.status, COALESCE(t.sign,0) FROM carriers c
		LEFT JOIN stir_trunks t ON t.carrier_id=c.id ORDER BY c.name LIMIT 500`)
	if err != nil {
		serverError(w, err)
		return
	}
	for rows.Next() {
		t := &trunk{}
		rows.Scan(&t.ID, &t.Name, &t.Host, &t.Port, &t.Transport, &t.Status, &t.Sign)
		trunks = append(trunks, t)
	}
	rows.Close()
	rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for _, t := range trunks {
		if ip := net.ParseIP(t.Host); ip != nil {
			t.Resolved = []string{ip.String()}
			continue
		}
		wg.Add(1)
		go func(t *trunk) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			addrs, err := net.DefaultResolver.LookupHost(rctx, t.Host)
			if err != nil {
				t.Error = "does not resolve"
				return
			}
			t.Resolved = addrs
		}(t)
	}
	wg.Wait()

	// health
	t0 := time.Now()
	dbErr := a.DB.PingContext(ctx)
	dbMs := time.Since(t0).Milliseconds()
	ami := "not configured"
	if a.AMI.Configured() {
		ami = stirPick(a.AMI.Connected(), "connected", "not connected")
	}
	var publicIP string
	for _, t := range transports {
		if s, _ := t["external_signaling"].(string); s != "" && !strings.Contains(s, "@") {
			publicIP = s
		}
	}
	fctx, fcancel := context.WithTimeout(ctx, 3*time.Second)
	_, f2bErr := a.fail2ban(fctx, "status")
	fcancel()
	ok(w, map[string]any{
		"traffic": a.serverTraffic(ctx), "fail2ban": stirPick(f2bErr == nil, "running", "not answering"), "firewall": "not managed here",
		"hostname": host, "public_ip": publicIP, "interfaces": ifaces, "transports": transports, "config_read": confRead,
		"rtp": map[string]string{"start": rtpStart, "end": rtpEnd}, "ports": ports, "trunks": trunks,
		"health": map[string]any{"server": serverStats(a.DataDir), "db_ok": dbErr == nil, "db_ms": dbMs, "ami": ami, "version": a.Version},
	})
}

func def2(s, d string) string {
	if strings.TrimSpace(s) == "" {
		return d
	}
	return s
}

// ---------------------------------------------------------------- security center

func (a *API) securityCenter(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out := map[string]any{}

	// active bans from fail2ban
	bctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	bans := []map[string]any{}
	var banProblems []string
	for _, j := range jails {
		text, err := a.fail2ban(bctx, "status", j)
		if err != nil {
			banProblems = append(banProblems, j+": "+err.Error())
			continue
		}
		for _, line := range strings.Split(text, "\n") {
			if _, l, found := strings.Cut(line, "Banned IP list:"); found {
				for _, ip := range strings.Fields(l) {
					bans = append(bans, map[string]any{"jail": j, "ip": ip})
				}
			}
		}
	}
	cancel()
	// who blocked what: a ban made from this panel is in the audit log, anything else came from a jail filter
	manual := map[string]map[string]any{}
	mr, err := a.DB.QueryContext(ctx, `SELECT detail, target, username, created_at FROM audit_log WHERE action='banip' ORDER BY id DESC LIMIT 500`)
	if err == nil {
		for mr.Next() {
			var ip, jail, by string
			var at time.Time
			mr.Scan(&ip, &jail, &by, &at)
			if _, seen := manual[jail+" "+ip]; !seen {
				manual[jail+" "+ip] = map[string]any{"by": by, "at": at}
			}
		}
		mr.Close()
	}
	manualN, scannerN := 0, 0
	for _, b := range bans {
		key := b["jail"].(string) + " " + b["ip"].(string)
		if m, isManual := manual[key]; isManual {
			manualN++
			b["source"], b["reason"], b["by"], b["at"] = "Manual", "Blocked by "+m["by"].(string), m["by"], m["at"]
		} else {
			scannerN++
			b["source"] = "Scanner"
			b["reason"] = stirPick(b["jail"] == "sshd", "Repeated SSH sign-in failures", "Repeated SIP authentication failures")
		}
		b["expires"] = stirPick(b["source"] == "Manual", "Until unblocked", "Jail ban time")
	}
	out["bans"], out["ban_problems"] = bans, banProblems
	trusted := a.scTrustedRows(ctx)
	out["trusted"] = trusted

	// failed sign-ins in the last 24 hours, grouped by address
	type failRow struct {
		IP    string    `json:"ip"`
		Count int       `json:"count"`
		Users string    `json:"users"`
		Kind  string    `json:"kind"`
		Last  time.Time `json:"last"`
	}
	fails := []failRow{}
	rows, err := a.DB.QueryContext(ctx, `SELECT ip, COUNT(*), GROUP_CONCAT(DISTINCT target ORDER BY target SEPARATOR ', '),
		GROUP_CONCAT(DISTINCT action), MAX(created_at)
		FROM audit_log WHERE action IN ('login_failed','portal_login_failed','reseller_login_failed') AND created_at > NOW() - INTERVAL 1 DAY
		GROUP BY ip ORDER BY COUNT(*) DESC LIMIT 50`)
	if err != nil {
		serverError(w, err)
		return
	}
	total := 0
	for rows.Next() {
		var f failRow
		var users, kinds *string
		rows.Scan(&f.IP, &f.Count, &users, &kinds, &f.Last)
		if users != nil {
			f.Users = trimTo(*users, 200)
		}
		if kinds != nil {
			f.Kind = strings.NewReplacer("portal_login_failed", "customer portal", "reseller_login_failed", "reseller portal", "login_failed", "admin").Replace(*kinds)
		}
		total += f.Count
		fails = append(fails, f)
	}
	rows.Close()
	out["failed_logins"], out["failed_24h"] = fails, total

	recent := []map[string]any{}
	rr, err := a.DB.QueryContext(ctx, `SELECT created_at, username, action, target, ip FROM audit_log
		WHERE action IN ('login','login_failed','portal_login','portal_login_failed','password_change','api_key_create','stir_key_generated','stir_key_uploaded','stir_key_shred','banip','unbanip','deletion_approve')
		ORDER BY id DESC LIMIT 20`)
	if err == nil {
		for rr.Next() {
			var at time.Time
			var u, act, tg, ip string
			rr.Scan(&at, &u, &act, &tg, &ip)
			recent = append(recent, map[string]any{"at": at, "user": u, "action": act, "target": tg, "ip": ip})
		}
		rr.Close()
	}
	out["recent"] = recent

	// staff accounts
	staff := []map[string]any{}
	sr, err := a.DB.QueryContext(ctx, `SELECT a.id, a.username, a.role, COALESCE(sr.name,''), a.status, a.must_change_password, a.last_login_at, a.created_at
		FROM admin_users a LEFT JOIN staff_roles sr ON sr.id=a.role_id ORDER BY a.status, a.username`)
	if err != nil {
		serverError(w, err)
		return
	}
	activeStaff := 0
	for sr.Next() {
		var id int64
		var u, role, rname, st string
		var must bool
		var last *time.Time
		var created time.Time
		sr.Scan(&id, &u, &role, &rname, &st, &must, &last, &created)
		if st == "active" {
			activeStaff++
		}
		staff = append(staff, map[string]any{"id": id, "username": u, "role": def2(rname, role), "status": st, "must_change": must,
			"last_login": last, "created_at": created, "two_factor": "not available"})
	}
	sr.Close()
	out["staff"] = staff

	// checks
	var rootHash string
	a.DB.QueryRowContext(ctx, `SELECT password_hash FROM admin_users WHERE username='root' AND status='active'`).Scan(&rootHash)
	defaultPw := rootHash != "" && bcrypt.CompareHashAndPassword([]byte(rootHash), []byte("anycallagency")) == nil
	var apiKeys, openKeys int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(allowed_ips=''),0) FROM api_keys WHERE status='active'`).Scan(&apiKeys, &openKeys)
	var portalURL string
	a.DB.QueryRowContext(ctx, `SELECT v FROM settings WHERE k='portal_url'`).Scan(&portalURL)
	var sessions int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions WHERE expires_at > UTC_TIMESTAMP()`).Scan(&sessions)
	var stirOn string
	a.DB.QueryRowContext(ctx, `SELECT v FROM settings WHERE k='stir_enabled'`).Scan(&stirOn)
	var openAbuse, pendingDel int
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM abuse_reports WHERE status IN ('new','investigating')`).Scan(&openAbuse)
	a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM deletion_requests WHERE status='pending'`).Scan(&pendingDel)
	https := r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" || strings.HasPrefix(portalURL, "https://")
	f2bOK := len(banProblems) == 0
	checks := []map[string]any{
		{"key": "default_password", "name": "Default root password changed", "ok": !defaultPw, "level": stirPick(defaultPw, "err", "ok"),
			"note": stirPick(defaultPw, "The root account still uses the install password. Change it now.", "The install password no longer works.")},
		{"key": "https", "name": "Panel served over HTTPS", "ok": https, "level": stirPick(https, "ok", "warn"),
			"note": stirPick(https, "Sign-ins are encrypted in transit.", "Put the panel behind HTTPS (a reverse proxy with a certificate) and set the portal address in Settings.")},
		{"key": "fail2ban", "name": "Brute-force bans (fail2ban)", "ok": f2bOK, "level": stirPick(f2bOK, "ok", "warn"),
			"note": stirPick(f2bOK, "SIP and SSH jails answer.", strings.Join(banProblems, "; "))},
		{"key": "login_limit", "name": "Sign-in lockout", "ok": true, "level": "ok",
			"note": "5 failed sign-ins from one address within 15 minutes locks that address out."},
		{"key": "api_keys", "name": "API keys limited to known addresses", "ok": openKeys == 0, "level": stirPick(openKeys == 0, "ok", "warn"),
			"note": stirPick(apiKeys == 0, "No active API keys.", stirPick(openKeys == 0, "Every active key has an address allowlist.", "Some active keys accept requests from any address."))},
		{"key": "two_factor", "name": "Two-factor sign-in for staff", "ok": false, "level": "info",
			"note": "Not available in this version. Use strong passwords and restrict the panel by address."},
		{"key": "stir", "name": "STIR/SHAKEN signing", "ok": stirOn == "1", "level": stirPick(stirOn == "1", "ok", "info"),
			"note": stirPick(stirOn == "1", "Outbound calls on signing trunks carry an Identity header.", "Off. Needed for US carriers that require attestation.")},
		{"key": "abuse", "name": "Open abuse reports", "ok": openAbuse == 0, "level": stirPick(openAbuse == 0, "ok", "warn"),
			"note": stirPick(openAbuse == 0, "Nothing waiting.", "Reports waiting for triage on Abuse Reports.")},
		{"key": "deletion", "name": "Pending deletion requests", "ok": pendingDel == 0, "level": stirPick(pendingDel == 0, "ok", "warn"),
			"note": stirPick(pendingDel == 0, "Nothing waiting.", "Customers waiting for an answer on Deletion requests.")},
	}
	score, max := 0, 0
	for _, c := range checks {
		if c["level"] == "info" {
			continue
		}
		max++
		if c["ok"] == true {
			score++
		}
	}
	out["checks"] = checks
	out["score"], out["score_max"] = score, max
	out["protection"] = []map[string]any{
		{"name": "SIP authentication", "value": "Digest auth on every SIP account; IP-auth lines answer only from their listed addresses.", "ok": true},
		{"name": "SIP brute-force jail", "value": stirPick(f2bOK, "The asterisk jail bans addresses that fail SIP authentication.", "The asterisk jail does not answer."), "ok": f2bOK},
		{"name": "Channel limits", "value": "Each SIP account and customer has its own concurrent-call limit.", "ok": true},
		{"name": "Out-of-credit calls", "value": "Calls are refused before they reach a carrier when the balance runs out.", "ok": true},
		{"name": "Destination rules", "value": "Only prefixes with a rate in the customer's plan can be dialled.", "ok": true},
	}
	out["levels"] = []map[string]any{
		{"key": "panel", "name": "Panel access", "state": stirPick(https && !defaultPw, "Protected", "Needs attention"), "ok": https && !defaultPw,
			"note": "Sign-in lockout, staff roles, " + stirPick(https, "HTTPS", "no HTTPS yet")},
		{"key": "sip", "name": "SIP edge", "state": stirPick(f2bOK, "Protected", "Partial"), "ok": f2bOK, "note": "Digest auth, fail2ban asterisk jail"},
		{"key": "network", "name": "Network firewall", "state": "Not managed here", "ok": false, "info": true, "note": "Set firewall rules on the host or at your provider."},
		{"key": "ddos", "name": "DDoS filtering", "state": "Planned", "ok": false, "info": true, "note": "Put the panel behind a filtering proxy; SIP rate limits come later."},
	}
	out["settings"] = []map[string]any{
		{"name": "Sign-in lockout", "value": "5 failures in 15 minutes"},
		{"name": "Session length", "value": "Staff sessions expire after inactivity"},
		{"name": "Audit log", "value": "Every staff change is recorded with user, address and time"},
		{"name": "Two-factor sign-in", "value": "Not available in this version"},
	}
	out["kpis"] = map[string]any{"bans": len(bans), "failed_24h": total, "trusted": len(trusted), "scanner_bans": scannerN, "manual_bans": manualN,
		"managed_rules": len(jails), "staff": activeStaff, "sessions": sessions,
		"api_keys": apiKeys, "open_abuse": openAbuse, "pending_deletion": pendingDel}
	var lastChange *time.Time
	a.DB.QueryRowContext(ctx, `SELECT MAX(created_at) FROM audit_log WHERE action IN ('banip','unbanip','password_change','stir_settings','api_key_create')`).Scan(&lastChange)
	out["last_change"] = lastChange
	ok(w, out)
}
