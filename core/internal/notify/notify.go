// Package notify sends email (SMTP) and Telegram messages and fills in the
// email templates. Every message is logged, sent or failed.
package notify

import (
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/store"
)

type Sender struct {
	DB *sql.DB
	// TelegramAPI can be pointed at a test server.
	TelegramAPI string
	HTTP        *http.Client
	// Mailer, when set, sends email instead of the single server in Settings (the system module's SMTP
	// server list with failover). It reports handled=false when it has no server, so the settings path runs;
	// a handled message is logged by the mailer itself.
	Mailer func(ctx context.Context, to, subject, body string) (handled bool, err error)
}

func New(db *sql.DB) *Sender {
	return &Sender{DB: db, TelegramAPI: "https://api.telegram.org", HTTP: &http.Client{Timeout: 15 * time.Second}}
}

func (s *Sender) log(ctx context.Context, channel, to, subject string, err error) {
	status, msg := "sent", ""
	if err != nil {
		status, msg = "failed", err.Error()
		if len(msg) > 255 {
			msg = msg[:255]
		}
	}
	if len(subject) > 200 {
		subject = subject[:200]
	}
	s.DB.ExecContext(context.Background(), `INSERT INTO notifications (channel, recipient, subject, status, error) VALUES (?,?,?,?,?)`,
		channel, to, subject, status, msg)
}

// Render fills {name} style fields.
func Render(text string, vars map[string]string) string {
	for k, v := range vars {
		text = strings.ReplaceAll(text, "{"+k+"}", v)
	}
	return text
}

// Template sends a stored email template. Disabled templates send nothing.
func (s *Sender) Template(ctx context.Context, key, to string, vars map[string]string) error {
	var subject, body string
	var enabled bool
	if err := s.DB.QueryRowContext(ctx, `SELECT subject, body, enabled FROM email_templates WHERE k=?`, key).Scan(&subject, &body, &enabled); err != nil {
		return err
	}
	if !enabled {
		return nil
	}
	set, _ := store.Settings(ctx, s.DB)
	if vars["company"] == "" {
		vars["company"] = set["company_name"]
	}
	if vars["portal_url"] == "" {
		vars["portal_url"] = set["portal_url"]
	}
	return s.Email(ctx, to, Render(subject, vars), Render(body, vars))
}

// Email sends a plain-text message with the SMTP settings.
func (s *Sender) Email(ctx context.Context, to, subject, body string) error {
	if s.Mailer != nil {
		if handled, err := s.Mailer(ctx, to, subject, body); handled {
			return err
		}
	}
	err := s.email(ctx, to, subject, body)
	s.log(ctx, "email", to, subject, err)
	return err
}

func (s *Sender) email(ctx context.Context, to, subject, body string) error {
	set, err := store.Settings(ctx, s.DB)
	if err != nil {
		return err
	}
	host, from := strings.TrimSpace(set["smtp_host"]), strings.TrimSpace(set["smtp_from"])
	if host == "" || from == "" {
		return errors.New("email is not set up: fill in the SMTP server and sender in Settings")
	}
	rcpt, err := mail.ParseAddress(to)
	if err != nil {
		return fmt.Errorf("bad address %q", to)
	}
	sender, err := mail.ParseAddress(from)
	if err != nil {
		return fmt.Errorf("bad sender address %q", from)
	}
	port, _ := strconv.Atoi(set["smtp_port"])
	if port == 0 {
		port = 587
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	security := set["smtp_security"]
	d := net.Dialer{Timeout: 10 * time.Second}
	var conn net.Conn
	if security == "tls" {
		conn, err = tls.DialWithDialer(&d, "tcp", addr, &tls.Config{ServerName: host})
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	conn.SetDeadline(time.Now().Add(30 * time.Second))
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if security == "starttls" {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("the mail server does not offer STARTTLS")
		}
		if err := c.StartTLS(&tls.Config{ServerName: host}); err != nil {
			return err
		}
	}
	if user := set["smtp_user"]; user != "" {
		if err := c.Auth(smtp.PlainAuth("", user, set["smtp_password"], host)); err != nil {
			return err
		}
	}
	if err := c.Mail(sender.Address); err != nil {
		return err
	}
	if err := c.Rcpt(rcpt.Address); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	msg := "From: " + sender.String() + "\r\n" +
		"To: " + rcpt.String() + "\r\n" +
		"Subject: " + mime.QEncoding.Encode("utf-8", strings.NewReplacer("\r", "", "\n", " ").Replace(subject)) + "\r\n" +
		"Date: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n" +
		strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\n", "\r\n") + "\r\n"
	if _, err := io.WriteString(w, msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// Telegram sends a message with the bot token from Settings.
func (s *Sender) Telegram(ctx context.Context, chatID, text string) error {
	err := s.telegram(ctx, chatID, text)
	subject := text
	if i := strings.IndexByte(subject, '\n'); i > 0 {
		subject = subject[:i]
	}
	s.log(ctx, "telegram", chatID, subject, err)
	return err
}

func (s *Sender) telegram(ctx context.Context, chatID, text string) error {
	set, err := store.Settings(ctx, s.DB)
	if err != nil {
		return err
	}
	token := strings.TrimSpace(set["telegram_bot_token"])
	if token == "" {
		return errors.New("Telegram is not set up: add the bot token in Settings")
	}
	form := url.Values{"chat_id": {chatID}, "text": {text}}
	req, _ := http.NewRequestWithContext(ctx, "POST", s.TelegramAPI+"/bot"+token+"/sendMessage", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := s.HTTP.Do(req)
	if err != nil {
		return errors.New("could not reach Telegram") // the error text would contain the token
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		return fmt.Errorf("Telegram refused the message (%d): %s", res.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}
