package api

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"anycall-switch/internal/jobs"
	"anycall-switch/internal/text"
)

// ---------------------------------------------------------------- server health

type server struct {
	Load1     float64 `json:"load1"`
	CPUs      int     `json:"cpus"`
	MemTotal  int64   `json:"mem_total_mb"`
	MemUsed   int64   `json:"mem_used_mb"`
	DiskTotal int64   `json:"disk_total_gb"`
	DiskFree  int64   `json:"disk_free_gb"`
	DiskPct   float64 `json:"disk_used_pct"`
	Uptime    int64   `json:"uptime_seconds"`
}

func serverStats(dir string) server {
	s := server{CPUs: runtime.NumCPU()}
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		f := strings.Fields(string(b))
		if len(f) > 0 {
			s.Load1, _ = strconv.ParseFloat(f[0], 64)
		}
	}
	if f, err := os.Open("/proc/meminfo"); err == nil {
		sc := bufio.NewScanner(f)
		var total, avail int64
		for sc.Scan() {
			fs := strings.Fields(sc.Text())
			if len(fs) < 2 {
				continue
			}
			v, _ := strconv.ParseInt(fs[1], 10, 64)
			switch fs[0] {
			case "MemTotal:":
				total = v
			case "MemAvailable:":
				avail = v
			}
		}
		f.Close()
		s.MemTotal, s.MemUsed = total/1024, (total-avail)/1024
	}
	if b, err := os.ReadFile("/proc/uptime"); err == nil {
		f := strings.Fields(string(b))
		if len(f) > 0 {
			v, _ := strconv.ParseFloat(f[0], 64)
			s.Uptime = int64(v)
		}
	}
	if dir == "" {
		dir = "/"
	}
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil {
		syscall.Statfs("/", &st)
	}
	total := int64(st.Blocks) * int64(st.Bsize)
	free := int64(st.Bavail) * int64(st.Bsize)
	s.DiskTotal, s.DiskFree = total>>30, free>>30
	if total > 0 {
		s.DiskPct = float64(total-free) * 100 / float64(total)
	}
	return s
}

// stats returns per-minute engine samples (calls in progress, call starts, peak CPS).
func (a *API) stats(w http.ResponseWriter, r *http.Request) {
	hours := clampInt(r.URL.Query().Get("hours"), 24, 1, 168)
	ok(w, map[string]any{"samples": a.Engine.Stats(time.Now().UTC().Add(-time.Duration(hours) * time.Hour)), "live": len(a.Engine.Live()),
		"status": a.liveStatus(r.Context())})
}

type check struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ok, warn, fail
	Detail string `json:"detail"`
}

// checks is the health page: everything that should be true on a working switch.
func (a *API) checks(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var out []check
	add := func(name, status, detail string) { out = append(out, check{name, status, detail}) }

	if err := a.DB.PingContext(ctx); err != nil {
		add("Database", "fail", "The database does not answer.")
	} else {
		add("Database", "ok", "Connected.")
	}
	switch {
	case !a.AMI.Configured():
		add("Asterisk manager", "warn", "No manager login is set, so hang-up, listen-in and registration reloads are off.")
	case a.AMI.Connected():
		add("Asterisk manager", "ok", "Connected.")
	default:
		add("Asterisk manager", "fail", "Cannot reach the Asterisk manager. Is Asterisk running?")
	}
	s := serverStats(a.DataDir)
	switch {
	case s.DiskPct >= 95:
		add("Disk", "fail", fmt.Sprintf("%.0f%% used, %d GB free.", s.DiskPct, s.DiskFree))
	case s.DiskPct >= 85:
		add("Disk", "warn", fmt.Sprintf("%.0f%% used, %d GB free.", s.DiskPct, s.DiskFree))
	default:
		add("Disk", "ok", fmt.Sprintf("%.0f%% used, %d GB free.", s.DiskPct, s.DiskFree))
	}
	if s.MemTotal > 0 {
		mp := float64(s.MemUsed) * 100 / float64(s.MemTotal)
		st := "ok"
		if mp >= 95 {
			st = "fail"
		} else if mp >= 85 {
			st = "warn"
		}
		add("Memory", st, fmt.Sprintf("%d of %d MB in use (%.0f%%).", s.MemUsed, s.MemTotal, mp))
	}
	ls := "ok"
	if s.Load1 > float64(s.CPUs)*2 {
		ls = "fail"
	} else if s.Load1 > float64(s.CPUs) {
		ls = "warn"
	}
	add("Load", ls, fmt.Sprintf("%.2f on %d CPU(s).", s.Load1, s.CPUs))

	if a.Backups != nil {
		list, _ := a.Backups.List()
		switch {
		case len(list) == 0:
			add("Backups", "warn", "No backup yet. Make one from the Backups page.")
		case time.Since(list[0].Created) > 36*time.Hour:
			add("Backups", "warn", "The newest backup is "+list[0].Created.Format("2006-01-02 15:04")+" UTC, more than a day old.")
		default:
			add("Backups", "ok", fmt.Sprintf("Newest: %s UTC (%d kept).", list[0].Created.Format("2006-01-02 15:04"), len(list)))
		}
	}

	var empty []string
	rows, err := a.DB.QueryContext(ctx, `SELECT name FROM carriers WHERE status='active' AND stop_at_zero=1 AND balance <= 0`)
	if err == nil {
		for rows.Next() {
			var n string
			rows.Scan(&n)
			empty = append(empty, n)
		}
		rows.Close()
	}
	if len(empty) > 0 {
		add("Carrier balances", "warn", "Skipped until topped up: "+strings.Join(empty, ", ")+".")
	} else {
		add("Carrier balances", "ok", "No carrier is stopped for balance.")
	}

	var failing []string
	rows, err = a.DB.QueryContext(ctx, `SELECT k.name, COUNT(*), SUM(t.dial_status NOT IN ('ANSWER','BUSY','NOANSWER','CANCEL'))
		FROM cdr_attempts t JOIN carriers k ON k.id=t.carrier_id
		WHERE t.started_at >= UTC_TIMESTAMP() - INTERVAL 1 HOUR AND t.dial_status<>'SKIPPED' GROUP BY k.name`)
	if err == nil {
		for rows.Next() {
			var n string
			var tries, bad int64
			rows.Scan(&n, &tries, &bad)
			if tries >= 10 && bad*2 > tries {
				failing = append(failing, fmt.Sprintf("%s (%d of %d failed)", n, bad, tries))
			}
		}
		rows.Close()
	}
	if len(failing) > 0 {
		add("Carriers last hour", "warn", strings.Join(failing, "; ")+".")
	} else {
		add("Carriers last hour", "ok", "No carrier failed more than half its calls.")
	}

	if last := a.Engine.LastCall(); last.IsZero() {
		add("Calls", "warn", "No call has reached the switch since it started.")
	} else {
		add("Calls", "ok", "Last call "+humanAgo(time.Since(last))+" ago.")
	}
	ok(w, out)
}

func humanAgo(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d seconds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d minutes", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d hours", int(d.Hours()))
	}
	return fmt.Sprintf("%d days", int(d.Hours()/24))
}

// ---------------------------------------------------------------- live calls

func (a *API) liveCalls(w http.ResponseWriter, r *http.Request) {
	list := a.Engine.Live()
	u := currentUser(r)
	// ?customer_id=3,7 keeps the calls of those customers
	custs, err := intValues(r.URL.Query(), "customer_id")
	if badFilter(w, err) {
		return
	}
	want := map[int64]bool{}
	for _, c := range custs {
		want[c.(int64)] = true
	}
	out := make([]map[string]any, 0, len(list))
	for _, c := range list {
		if u.OwnOnly && !a.ownsCustomer(r, c.CustomerID) {
			continue
		}
		if len(want) > 0 && !want[c.CustomerID] {
			continue
		}
		row := map[string]any{"id": c.ID, "customer_id": c.CustomerID, "customer": c.Customer, "sip_account": c.SIPAccount, "src": c.Src,
			"dst": c.Dst, "carrier": c.Carrier, "sell_rate": c.SellRate, "max_seconds": c.MaxSeconds, "started_at": c.StartedAt,
			"seconds": int(time.Since(c.StartedAt).Seconds())}
		hide(r, row)
		out = append(out, row)
	}
	ok(w, map[string]any{"rows": out, "can_control": a.AMI.Connected()})
}

func (a *API) liveCall(w http.ResponseWriter, r *http.Request) (agiCall, bool) {
	c, found := a.Engine.LiveByID(r.PathValue("id"))
	if !found || !a.ownsCustomer(r, c.CustomerID) {
		fail(w, http.StatusNotFound, "That call has already ended.")
		return agiCall{}, false
	}
	if !a.AMI.Connected() {
		fail(w, http.StatusServiceUnavailable, "The Asterisk manager is not connected, so calls cannot be controlled from here.")
		return agiCall{}, false
	}
	return agiCall{c.Channel, c.Customer, c.Dst}, true
}

type agiCall struct{ channel, customer, dst string }

func (a *API) liveHangup(w http.ResponseWriter, r *http.Request) {
	c, found := a.liveCall(w, r)
	if !found {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	// tell the call engine who ended it, so the CDR says "operator" rather than "caller"
	a.AMI.Action(ctx, map[string]string{"Action": "Setvar", "Channel": c.channel, "Variable": "ACS_HANGUP_BY", "Value": "operator"})
	if err := a.AMI.Hangup(ctx, c.channel); err != nil {
		fail(w, http.StatusBadGateway, "Asterisk did not hang up the call: "+err.Error())
		return
	}
	a.audit(r, currentUser(r), "hangup", c.customer+" → "+c.dst, c.channel)
	ok(w, map[string]bool{"ok": true})
}

func (a *API) liveListen(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SIPAccount string `json:"sip_account"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	var n int
	a.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM sip_accounts WHERE username=? AND status='active'`, in.SIPAccount).Scan(&n)
	if n == 0 || !reUsername.MatchString(in.SIPAccount) {
		fail(w, http.StatusBadRequest, "Choose an active SIP account to ring for listening.")
		return
	}
	c, found := a.liveCall(w, r)
	if !found {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := a.AMI.Spy(ctx, in.SIPAccount, c.channel); err != nil {
		fail(w, http.StatusBadGateway, "Asterisk could not start listening: "+err.Error())
		return
	}
	a.audit(r, currentUser(r), "listen", c.customer+" → "+c.dst, "rang "+in.SIPAccount)
	ok(w, map[string]string{"message": "Ringing " + in.SIPAccount + ". Answer it to listen in (you cannot be heard)."})
}

// ---------------------------------------------------------------- email and Telegram

func (a *API) testEmail(w http.ResponseWriter, r *http.Request) {
	var in struct{ To string }
	if !readJSON(w, r, &in) {
		return
	}
	if !strings.Contains(in.To, "@") {
		fail(w, http.StatusBadRequest, "Enter the address to send the test to.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	if err := a.Notify.Email(ctx, in.To, "Test from Any Call Switch", "This is a test message. Email from your switch works."); err != nil {
		fail(w, http.StatusBadGateway, "The test email was not sent: "+err.Error())
		return
	}
	a.audit(r, currentUser(r), "test_email", in.To, "")
	ok(w, map[string]string{"message": "Sent. Check the inbox of " + in.To + "."})
}

func (a *API) testTelegram(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ChatID string `json:"chat_id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !regexp.MustCompile(`^-?\d{3,20}$`).MatchString(strings.TrimSpace(in.ChatID)) {
		fail(w, http.StatusBadRequest, "Enter a Telegram chat ID (digits, may start with -).")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if err := a.Notify.Telegram(ctx, strings.TrimSpace(in.ChatID), "Test from Any Call Switch: Telegram alerts work."); err != nil {
		fail(w, http.StatusBadGateway, "The test message was not sent: "+err.Error())
		return
	}
	ok(w, map[string]string{"message": "Sent."})
}

func (a *API) templates(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT k, subject, body, enabled FROM email_templates ORDER BY k`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var k, subj, body string
		var en bool
		rows.Scan(&k, &subj, &body, &en)
		out = append(out, map[string]any{"key": k, "subject": subj, "body": body, "enabled": en, "fields": templateFields[k]})
	}
	ok(w, out)
}

var templateFields = map[string][]string{
	"low_balance": {"name", "balance", "company", "portal_url"},
	"topup":       {"name", "amount", "balance", "company", "portal_url"},
	"welcome":     {"name", "company", "portal_url"},
	"alarm":       {"alarm", "value", "time", "company"},
}

func (a *API) putTemplate(w http.ResponseWriter, r *http.Request) {
	k := r.PathValue("k")
	if templateFields[k] == nil {
		fail(w, http.StatusNotFound, "No such template.")
		return
	}
	var in struct {
		Subject string `json:"subject"`
		Body    string `json:"body"`
		Enabled bool   `json:"enabled"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Subject, in.Body = strings.TrimSpace(in.Subject), strings.TrimSpace(in.Body)
	if in.Subject == "" || in.Body == "" || len(in.Subject) > 200 || len(in.Body) > 10000 {
		fail(w, http.StatusBadRequest, "Write a subject (up to 200 characters) and a message.")
		return
	}
	if _, err := a.DB.ExecContext(r.Context(), `UPDATE email_templates SET subject=?, body=?, enabled=? WHERE k=?`, in.Subject, in.Body, in.Enabled, k); err != nil {
		serverError(w, err)
		return
	}
	a.audit(r, currentUser(r), "update", "email template "+k, "")
	a.templates(w, r)
}

func (a *API) notifications(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT id, channel, recipient, subject, status, error, created_at FROM notifications ORDER BY id DESC LIMIT ?`,
		clampInt(r.URL.Query().Get("limit"), 100, 1, 500))
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var ch, to, subj, status, msg string
		var at time.Time
		rows.Scan(&id, &ch, &to, &subj, &status, &msg, &at)
		out = append(out, map[string]any{"id": id, "channel": ch, "recipient": to, "subject": subj, "status": status, "error": msg, "created_at": at})
	}
	ok(w, out)
}

// alarmCheck evaluates one alarm now without sending anything.
func (a *API) alarmCheck(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var al jobs.Alarm
	var th string
	err := a.DB.QueryRowContext(r.Context(), `SELECT id, kind, period_minutes, threshold, min_calls, carrier_id FROM alarms WHERE id=?`, id).
		Scan(&al.ID, &al.Kind, &al.Period, &th, &al.MinCalls, &al.CarrierID)
	if err != nil {
		fail(w, http.StatusNotFound, "Alarm not found.")
		return
	}
	al.Threshold, _ = strconv.ParseFloat(th, 64)
	tripped, value, text, err := a.Jobs.Check(r.Context(), al, time.Now().UTC())
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, map[string]any{"tripped": tripped, "value": value, "message": text})
}

// ---------------------------------------------------------------- backups

func (a *API) backupList(w http.ResponseWriter, r *http.Request) {
	list, err := a.Backups.List()
	if err != nil {
		serverError(w, err)
		return
	}
	ok(w, list)
}

func (a *API) backupCreate(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	name, err := a.Backups.Create(ctx)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.audit(r, currentUser(r), "backup", name, "")
	a.backupList(w, r)
}

func (a *API) backupDownload(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	f, size, err := a.Backups.Open(name)
	if err != nil {
		fail(w, http.StatusNotFound, "No such backup.")
		return
	}
	defer f.Close()
	a.audit(r, currentUser(r), "backup_download", name, "")
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	io.Copy(w, f)
}

func (a *API) backupDelete(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := a.Backups.Delete(name); err != nil {
		fail(w, http.StatusNotFound, "No such backup.")
		return
	}
	a.audit(r, currentUser(r), "backup_delete", name, "")
	a.backupList(w, r)
}

// ---------------------------------------------------------------- blocked addresses (fail2ban)

var jails = []string{"asterisk", "sshd"}

func (a *API) fail2ban(ctx context.Context, args ...string) (string, error) {
	parts := strings.Fields(a.Fail2ban)
	if len(parts) == 0 {
		return "", errors.New("fail2ban is not set up")
	}
	cmd := exec.CommandContext(ctx, parts[0], append(parts[1:], args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		msg = text.Cut(msg, 200)
		return "", fmt.Errorf("fail2ban: %v %s", err, msg)
	}
	return string(out), nil
}

// UnbanSIP lifts a SIP ban on an address Any Call sends calls from. No ban is not an error.
func (a *API) UnbanSIP(ctx context.Context, ip string) {
	uctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if _, err := a.fail2ban(uctx, "set", "asterisk", "unbanip", ip); err != nil {
		log.Printf("numbers: could not check for a SIP ban on %s: %v", ip, err)
	}
}

func (a *API) blockedList(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	out := []map[string]any{}
	var problems []string
	for _, j := range jails {
		text, err := a.fail2ban(ctx, "status", j)
		if err != nil {
			problems = append(problems, j+": "+err.Error())
			continue
		}
		for _, line := range strings.Split(text, "\n") {
			_, list, found := strings.Cut(line, "Banned IP list:")
			if !found {
				continue
			}
			for _, ip := range strings.Fields(list) {
				out = append(out, map[string]any{"jail": j, "ip": ip})
			}
		}
	}
	ok(w, map[string]any{"rows": out, "problems": problems})
}

func (a *API) banChange(w http.ResponseWriter, r *http.Request, action string) {
	var in struct{ Jail, IP string }
	if !readJSON(w, r, &in) {
		return
	}
	if !contains(jails, in.Jail) {
		fail(w, http.StatusBadRequest, "Jail must be asterisk or sshd.")
		return
	}
	ip := net.ParseIP(strings.TrimSpace(in.IP))
	if ip == nil {
		fail(w, http.StatusBadRequest, "Enter a valid IP address.")
		return
	}
	if action == "banip" && (ip.IsLoopback() || ip.Equal(net.ParseIP(clientIP(r)))) {
		fail(w, http.StatusBadRequest, "You cannot block this server or your own address.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if _, err := a.fail2ban(ctx, "set", in.Jail, action, ip.String()); err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	a.audit(r, currentUser(r), action, in.Jail, ip.String())
	a.blockedList(w, r)
}

func (a *API) unban(w http.ResponseWriter, r *http.Request) { a.banChange(w, r, "unbanip") }
func (a *API) ban(w http.ResponseWriter, r *http.Request)   { a.banChange(w, r, "banip") }

// ---------------------------------------------------------------- API keys

func (a *API) apiKeys(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT id, name, key_id, access, allowed_ips, status, created_by, last_used_at, created_at FROM api_keys ORDER BY id`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var name, kid, access, ips, status, by string
		var last *time.Time
		var at time.Time
		rows.Scan(&id, &name, &kid, &access, &ips, &status, &by, &last, &at)
		out = append(out, map[string]any{"id": id, "name": name, "key_id": kid, "access": access, "allowed_ips": ips, "status": status,
			"created_by": by, "last_used_at": last, "created_at": at})
	}
	ok(w, out)
}

type keyInput struct {
	Name       *string `json:"name"`
	Access     *string `json:"access"`
	AllowedIPs *string `json:"allowed_ips"`
	Status     *string `json:"status"`
}

func (k keyInput) check() error {
	if k.Name != nil && (strings.TrimSpace(*k.Name) == "" || len(*k.Name) > 80) {
		return badInput("Give the key a name of up to 80 characters.")
	}
	if k.Access != nil && *k.Access != "read" && *k.Access != "write" {
		return badInput("Access must be read or write.")
	}
	if k.Status != nil && *k.Status != "active" && *k.Status != "disabled" {
		return badInput("Status must be active or disabled.")
	}
	if k.AllowedIPs != nil {
		for _, p := range strings.Split(*k.AllowedIPs, ",") {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			if _, _, err := net.ParseCIDR(p); err != nil && net.ParseIP(p) == nil {
				return badInput("%q is not an IP address or range.", p)
			}
		}
	}
	return nil
}

func (a *API) apiKeyCreate(w http.ResponseWriter, r *http.Request) {
	var in keyInput
	if !readJSON(w, r, &in) {
		return
	}
	if in.Name == nil {
		fail(w, http.StatusBadRequest, "Give the key a name.")
		return
	}
	if err := in.check(); err != nil {
		a.writeError(w, err)
		return
	}
	access, ips := "read", ""
	if in.Access != nil {
		access = *in.Access
	}
	if in.AllowedIPs != nil {
		ips = strings.ReplaceAll(*in.AllowedIPs, " ", "")
	}
	kid := "ak_" + newToken()[:16]
	secret := newToken()
	if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO api_keys (name, key_id, secret_hash, access, allowed_ips, created_by) VALUES (?,?,?,?,?,?)`,
		strings.TrimSpace(*in.Name), kid, hashToken(secret), access, ips, currentUser(r).Username); err != nil {
		dbError(w, err)
		return
	}
	a.audit(r, currentUser(r), "create", "api key "+kid, access)
	ok(w, map[string]string{"key": kid + "." + secret, "message": "Copy this key now. It is shown only once."})
}

func (a *API) apiKeyUpdate(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	var in keyInput
	if !readJSON(w, r, &in) {
		return
	}
	if err := in.check(); err != nil {
		a.writeError(w, err)
		return
	}
	set := map[string]*string{"name": in.Name, "access": in.Access, "allowed_ips": in.AllowedIPs, "status": in.Status}
	for col, v := range set {
		if v != nil {
			val := strings.TrimSpace(*v)
			if col == "allowed_ips" {
				val = strings.ReplaceAll(val, " ", "")
			}
			a.DB.ExecContext(r.Context(), "UPDATE api_keys SET "+col+"=? WHERE id=?", val, id)
		}
	}
	a.audit(r, currentUser(r), "update", fmt.Sprintf("api key #%d", id), "")
	a.apiKeys(w, r)
}

func (a *API) apiKeyDelete(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(w, r)
	if !okID {
		return
	}
	a.DB.ExecContext(r.Context(), `DELETE FROM api_keys WHERE id=?`, id)
	a.audit(r, currentUser(r), "delete", fmt.Sprintf("api key #%d", id), "")
	a.apiKeys(w, r)
}

// ---------------------------------------------------------------- lookups for dropdowns

func (a *API) lookups(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	list := func(q string, args ...any) []map[string]any {
		out := []map[string]any{}
		rows, err := a.DB.QueryContext(ctx, q, args...)
		if err != nil {
			return out
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var name string
			rows.Scan(&id, &name)
			out = append(out, map[string]any{"id": id, "name": name})
		}
		return out
	}
	u := currentUser(r)
	cs, ca := custScope(r, "id")
	ss, sa := custScope(r, "s.customer_id")
	out := map[string]any{
		"customers": list(`SELECT id, name FROM customers WHERE 1=1`+cs+` ORDER BY name LIMIT 5000`, ca...),
		// names for records that outlive the customer, such as used vouchers
		"deleted_customers": list(`SELECT id, CONCAT(name,' (deleted)') FROM deleted_customers WHERE 1=1`+cs+` ORDER BY id DESC LIMIT 5000`, ca...),
		"rate_plans":        list(`SELECT id, name FROM rate_plans ORDER BY name`),
		"route_groups":      list(`SELECT id, name FROM route_groups ORDER BY name`),
		"staff_roles":       list(`SELECT id, name FROM staff_roles ORDER BY name`),
		"staff":             list(`SELECT id, username FROM admin_users WHERE status='active' ORDER BY username`),
		"sip_accounts":      list(`SELECT s.id, s.username FROM sip_accounts s WHERE s.status='active'`+ss+` ORDER BY s.username LIMIT 5000`, sa...),
		"screens":           Screens,
	}
	if !u.HidePrices && u.can("carriers", "view") {
		out["carriers"] = list(`SELECT id, name FROM carriers ORDER BY name`)
	} else {
		out["carriers"] = []map[string]any{}
	}
	ok(w, out)
}
