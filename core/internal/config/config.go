// Package config reads /etc/anycall-switch/anycall.env (KEY=VALUE lines),
// then lets real environment variables override it.
package config

import (
	"bufio"
	"os"
	"strings"
)

type Config struct {
	DBDSN     string // user:pass@unix(/run/mysqld/mysqld.sock)/anycall
	Listen    string // panel + API, default :8080
	AGIListen string // FastAGI for Asterisk, default 127.0.0.1:4573
	// TrustProxy: the panel sits behind nginx on this machine for HTTPS (ANYCALL_TRUST_PROXY=1).
	TrustProxy bool
	// PublicIP is the address SIP clients reach this switch on (ANYCALL_PUBLIC_IP, written by the installer).
	PublicIP  string
	PanelDir  string // optional: serve the panel from disk (development)
	DataDir   string // backups and payment receipts
	AMIAddr   string // Asterisk manager, default 127.0.0.1:5038
	AMIUser   string
	AMISecret string
	Fail2ban  string // command used to list and lift bans
	// Provider addresses; change only to point at test servers.
	StripeAPI, PayPalAPI, TelegramAPI string
	// VoicemailDir is where Asterisk records messages; it and the switch must both be able to write there.
	VoicemailDir string
}

const DefaultFile = "/etc/anycall-switch/anycall.env"

func Load(path string) Config {
	vals := map[string]string{}
	if f, err := os.Open(path); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if k, v, ok := strings.Cut(line, "="); ok {
				vals[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
			}
		}
		f.Close()
	}
	get := func(k, def string) string {
		if v := os.Getenv(k); v != "" {
			return v
		}
		if v := vals[k]; v != "" {
			return v
		}
		return def
	}
	return Config{
		DBDSN:       get("ANYCALL_DB_DSN", "anycall@unix(/run/mysqld/mysqld.sock)/anycall"),
		Listen:      get("ANYCALL_LISTEN", ":8080"),
		AGIListen:   get("ANYCALL_AGI_LISTEN", "127.0.0.1:4573"),
		PanelDir:    get("ANYCALL_PANEL_DIR", ""),
		DataDir:     get("ANYCALL_DATA_DIR", "/var/lib/anycall-switch"),
		AMIAddr:     get("ANYCALL_AMI", "127.0.0.1:5038"),
		AMIUser:     get("ANYCALL_AMI_USER", ""),
		AMISecret:   get("ANYCALL_AMI_SECRET", ""),
		Fail2ban:    get("ANYCALL_FAIL2BAN", "sudo -n /usr/bin/fail2ban-client"),
		StripeAPI:   get("ANYCALL_STRIPE_API", "https://api.stripe.com"),
		PayPalAPI:   get("ANYCALL_PAYPAL_API", ""),
		TelegramAPI: get("ANYCALL_TELEGRAM_API", "https://api.telegram.org"),
		TrustProxy:  get("ANYCALL_TRUST_PROXY", "") == "1",
		PublicIP:    get("ANYCALL_PUBLIC_IP", ""),

		VoicemailDir: get("ANYCALL_VOICEMAIL_DIR", "/var/spool/anycall-switch/voicemail"),
	}
}
