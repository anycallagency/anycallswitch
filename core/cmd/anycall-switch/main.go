// Any Call Switch: VoIP switching and billing in one small program.
//
//	anycall-switch                 run the panel, API and call engine
//	anycall-switch migrate         apply database changes and exit
//	anycall-switch reset-password  set root back to the default password (forced change at next sign-in)
//	anycall-switch connect         check the Any Call API key given on standard input and save it (used by the installer)
package main

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"anycall-switch/internal/agi"
	"anycall-switch/internal/ami"
	"anycall-switch/internal/anycall"
	"anycall-switch/internal/api"
	"anycall-switch/internal/clock"
	"anycall-switch/internal/config"
	"anycall-switch/internal/currency"
	"anycall-switch/internal/dialer"
	"anycall-switch/internal/jobs"
	"anycall-switch/internal/messaging"
	"anycall-switch/internal/notify"
	"anycall-switch/internal/pjsip"
	"anycall-switch/internal/store"
	"anycall-switch/internal/voicemail"
	"anycall-switch/internal/web"
	"anycall-switch/migrations"
	"path/filepath"
)

var version = "0.4.0-dev"

func main() {
	cfgPath := flag.String("config", config.DefaultFile, "config file")
	flag.Parse()
	cfg := config.Load(*cfgPath)
	log.SetFlags(log.LstdFlags | log.LUTC)

	db, err := store.Open(cfg.DBDSN)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	applied, err := store.Migrate(ctx, db, migrations.FS)
	if err != nil {
		log.Fatal(err)
	}
	for _, m := range applied {
		log.Printf("database: applied %s", m)
	}
	if err := store.KeepCustomerIDs(ctx, db); err != nil {
		log.Fatal(err)
	}

	switch flag.Arg(0) {
	case "migrate":
		return
	case "connect":
		// The key comes on standard input: never the command line (other users can read that in ps), and
		// not the environment either when run through sudo, which writes those values to the system log.
		// ANYCALL_API_KEY is still read when set, for scripts that run this without sudo.
		key := os.Getenv("ANYCALL_API_KEY")
		if strings.TrimSpace(key) == "" {
			key, _ = bufio.NewReader(io.LimitReader(os.Stdin, 4096)).ReadString('\n')
		}
		if err := connectAnyCall(ctx, db, key, os.Getenv("ANYCALL_API_URL")); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	case "reset-password":
		if err := store.SetAdminPassword(ctx, db, store.DefaultAdminUser, store.DefaultAdminPassword, true); err != nil {
			log.Fatal(err)
		}
		fmt.Printf("root password reset to the default. It must be changed at the next sign-in.\n")
		return
	case "":
	default:
		log.Fatalf("unknown command %q", flag.Arg(0))
	}

	if created, err := store.EnsureAdmin(ctx, db); err != nil {
		log.Fatal(err)
	} else if created {
		log.Printf("first admin created: %s / %s (you must change it at first sign-in)", store.DefaultAdminUser, store.DefaultAdminPassword)
	}

	// the switch's own time zone and currency, before anything counts a day or shows an amount
	if set, err := store.Settings(ctx, db); err != nil {
		log.Fatalf("settings: %v", err)
	} else {
		currency.Load(set)
		if err := clock.Set(set["timezone"]); err != nil {
			log.Printf("settings: %v; using UTC", err)
		}
	}

	// the Web Dialer reaches Asterisk from 127.0.0.1: no line may be matched by that address
	if n, err := pjsip.CleanIdentify(ctx, db); err != nil {
		log.Printf("pjsip: checking IP sign-in rows: %v", err)
	} else if n > 0 {
		log.Printf("pjsip: removed this server's own address from %d IP sign-in rows", n)
	}

	voicemail.Dir = cfg.VoicemailDir
	eng := agi.New(db)
	dialer.SetWallet(eng)
	// calls that were up when the program stopped: their money and limits count before any new call
	if err := eng.Load(ctx); err != nil {
		log.Fatalf("calls in progress: %v", err)
	}
	go func() {
		if err := eng.Serve(ctx, cfg.AGIListen); err != nil {
			log.Fatalf("call engine: %v", err)
		}
	}()

	go eng.RunStats(ctx)
	// Licence: calls only while a valid Any Call API key is connected (internal/anycall/license.go)
	jobs.UnbanSIP = (&api.API{Fail2ban: cfg.Fail2ban}).UnbanSIP // before the first check-in uses it
	go anycall.RunLicense(ctx, db, version, func(c context.Context) anycall.Stats {
		return switchStats(c, db, eng)
	})

	manager := ami.New(cfg.AMIAddr, cfg.AMIUser, cfg.AMISecret)
	manager.OnEvent, manager.Event = eng.OnEvent, "DialEnd" // when a call was answered
	go manager.Run(ctx)
	go eng.RunOpen(ctx, manager)
	sender := notify.New(db)
	sender.TelegramAPI = cfg.TelegramAPI
	// receipts, low-balance and every other core email go through the SMTP server list (failover, health, mail log)
	sender.Mailer = func(ctx context.Context, to, subject, body string) (bool, error) {
		if list, err := jobs.SMTPServers(ctx, db, true); err != nil || len(list) == 0 {
			return false, nil
		}
		_, err := jobs.SendMail(ctx, db, to, subject, body, jobs.MailOpts{})
		return true, err
	}
	backups := &jobs.Backups{Dir: filepath.Join(cfg.DataDir, "backups"), DSN: cfg.DBDSN}
	runner := &jobs.Runner{DB: db, Notify: sender, Backups: backups}
	go runner.Run(ctx)
	go messaging.Run(ctx, db) // sends queued SMS as they arrive
	go dialer.Run(ctx, db)    // outbound campaigns (P1, AI agents)

	a := api.New(db, eng, version)
	a.AMI, a.Notify, a.Backups, a.Jobs = manager, sender, backups, runner
	a.DataDir, a.Fail2ban = cfg.DataDir, cfg.Fail2ban
	anycall.SetPublicIP(cfg.PublicIP)
	api.SetTrustProxy(cfg.TrustProxy)
	a.StripeAPI, a.PayPalAPI = cfg.StripeAPI, cfg.PayPalAPI

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           a.Handler(web.FS(cfg.PanelDir)),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      15 * time.Minute, // backup downloads
		IdleTimeout:       2 * time.Minute,
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	log.Printf("Any Call Switch %s: panel on %s, call engine on %s", version, cfg.Listen, cfg.AGIListen)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

// switchStats are the counts sent with each Any Call check-in: totals only, never call records.
func switchStats(ctx context.Context, db *sql.DB, eng *agi.Engine) anycall.Stats {
	st := anycall.Stats{"active_calls": float64(len(eng.Live()))}
	day := time.Now().Truncate(24 * time.Hour)
	peak := 0
	for _, s := range eng.Stats(day) {
		if s.Live > peak {
			peak = s.Live
		}
	}
	st["max_active_today"] = float64(peak)
	var calls, answered, secs, cust, sip, carr float64
	db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(disposition='ANSWERED'),0), COALESCE(SUM(billsec),0)
		FROM cdrs WHERE started_at >= CURDATE()`).Scan(&calls, &answered, &secs)
	db.QueryRowContext(ctx, `SELECT COUNT(*) FROM customers`).Scan(&cust)
	db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sip_accounts`).Scan(&sip)
	db.QueryRowContext(ctx, `SELECT COUNT(*) FROM carriers`).Scan(&carr)
	st["calls_today"], st["answered_today"], st["minutes_today"] = calls, answered, float64(int(secs/6))/10
	st["customers"], st["sip_accounts"], st["carriers"] = cust, sip, carr
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 {
			if v, err := strconv.ParseFloat(f[0], 64); err == nil {
				st["cpu_load"] = v
			}
		}
	}
	if b, err := os.ReadFile("/proc/meminfo"); err == nil {
		var total, avail float64
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Fields(l)
			if len(f) >= 2 {
				v, _ := strconv.ParseFloat(f[1], 64)
				switch f[0] {
				case "MemTotal:":
					total = v
				case "MemAvailable:":
					avail = v
				}
			}
		}
		if total > 0 {
			st["mem_used_pct"] = float64(int((total-avail)/total*1000)) / 10
		}
	}
	var fs syscall.Statfs_t
	if syscall.Statfs("/", &fs) == nil && fs.Blocks > 0 {
		st["disk_used_pct"] = float64(int(float64(fs.Blocks-fs.Bavail)/float64(fs.Blocks)*1000)) / 10
	}
	if b, err := os.ReadFile("/proc/uptime"); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 {
			v, _ := strconv.ParseFloat(f[0], 64)
			st["uptime_seconds"] = float64(int(v))
		}
	}
	return st
}

// connectAnyCall checks an Any Call API key and saves it, as Settings > Default provider does.
// A Switch takes calls only while a valid key is connected, so the installer stops without one.
func connectAnyCall(ctx context.Context, db *sql.DB, key, base string) error {
	key = strings.TrimSpace(key)
	if key == "" || len(key) > 200 || strings.ContainsAny(key, " \r\n\t") {
		return errors.New("Give your Any Call API key (it starts with ack_) on standard input, for example: read -rs KEY; printf '%s\\n' \"$KEY\" | sudo -u anycall anycall-switch connect")
	}
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = anycall.DefaultURL
	}
	if !strings.HasPrefix(base, "https://") {
		return errors.New("The Any Call API address must start with https://.")
	}
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	acct, err := anycall.New(base, key).Account(c)
	if err != nil {
		if anycall.IsAuth(err) {
			return errors.New("Any Call did not accept this API key. Make a key with write access in your Any Call portal (API keys) and try again.")
		}
		return fmt.Errorf("Any Call could not check the key: %v", err)
	}
	for k, v := range map[string]string{"anycall_api_url": base, "anycall_api_key": key} {
		if _, err := db.ExecContext(ctx, `INSERT INTO settings (k, v) VALUES (?, ?) ON DUPLICATE KEY UPDATE v=VALUES(v)`, k, v); err != nil {
			return err
		}
	}
	anycall.UpdateState(ctx, db, func(s *anycall.State) { s.Account, s.KeyError = &acct, "" })
	fmt.Printf("Connected to Any Call account %s.\n", acct.Name)
	return nil
}
