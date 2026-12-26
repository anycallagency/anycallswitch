package api

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"anycall-switch/internal/store"
)

// The Web Dialer's SIP WebSocket is passed on to Asterisk, and Asterisk sees every message on it as
// coming from this machine (127.0.0.1), so fail2ban cannot block a browser that guesses passwords.
// wsGuard reads each SIP request the browser sends and lets it through only when it speaks as one of
// the signed-in person's own browser lines ("web-" + a SIP account they may use). Anything else closes
// the socket. Replies (SIP/2.0 ...) and WebSocket control frames pass untouched.

const (
	wsMaxMessage   = 64 << 10 // one SIP message; real ones are a few KB
	wsMaxPerMinute = 240      // SIP requests per socket per minute (a busy browser sends a few)
)

var (
	reSIPFrom = regexp.MustCompile(`(?im)^(?:from|f)[ \t]*:[^\r\n]*?<?sips?:([^@;>\s]+)@`)
	reSIPAuth = regexp.MustCompile(`(?im)^(?:proxy-)?authorization[ \t]*:[^\r\n]*?\busername[ \t]*=[ \t]*"([^"]*)"`)
)

// wsGuard remembers which browser lines this socket may speak as.
type wsGuard struct {
	a      *API
	s      dscope
	mu     sync.Mutex
	known  map[string]bool
	window time.Time
	count  int
}

// allowed: endpoint is "web-<sip username>" and that SIP account is one this person may use.
func (g *wsGuard) allowed(ctx context.Context, endpoint string) bool {
	if !strings.HasPrefix(endpoint, "web-") || len(endpoint) > 40 {
		return false
	}
	g.mu.Lock()
	ok, seen := g.known[endpoint]
	g.mu.Unlock()
	if seen {
		return ok
	}
	if g.a == nil || g.a.DB == nil {
		return false
	}
	where, args := g.s.filter("customer_id")
	var n int
	err := g.a.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sip_accounts WHERE username=?`+where,
		append([]any{strings.TrimPrefix(endpoint, "web-")}, args...)...).Scan(&n)
	ok = err == nil && n > 0
	g.mu.Lock()
	g.known[endpoint] = ok
	g.mu.Unlock()
	return ok
}

// check returns an error for a SIP message the browser may not send.
func (g *wsGuard) check(ctx context.Context, msg []byte) error {
	text := string(msg)
	if strings.TrimSpace(text) == "" || strings.HasPrefix(text, "SIP/2.0 ") {
		return nil // keep-alive or a reply to Asterisk
	}
	now := time.Now()
	if now.Sub(g.window) > time.Minute {
		g.window, g.count = now, 0
	}
	if g.count++; g.count > wsMaxPerMinute {
		return errors.New("too many SIP requests")
	}
	from := reSIPFrom.FindStringSubmatch(text)
	if from == nil || !g.allowed(ctx, from[1]) {
		who := ""
		if from != nil {
			who = from[1]
		}
		return fmt.Errorf("request as %q, not one of this person's browser lines", who)
	}
	if auth := reSIPAuth.FindStringSubmatch(text); auth != nil && auth[1] != from[1] && !g.allowed(ctx, auth[1]) {
		return fmt.Errorf("sign-in as %q, not one of this person's browser lines", auth[1])
	}
	return nil
}

// dlSocket passes a signed-in browser's SIP WebSocket on to Asterisk's web server
// (webrtc_asterisk_ws, default ws://127.0.0.1:8088/ws). Asterisk still checks the
// line's password on every REGISTER and INVITE; wsGuard keeps each browser to its own lines.
func (a *API) dlSocket(w http.ResponseWriter, r *http.Request, s dscope) {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || r.Header.Get("Sec-WebSocket-Key") == "" {
		fail(w, http.StatusBadRequest, "This address takes a WebSocket.")
		return
	}
	set, _ := store.Settings(r.Context(), a.DB)
	target, err := url.Parse(setOr(set, "webrtc_asterisk_ws", "ws://127.0.0.1:8088/ws"))
	if err != nil || (target.Scheme != "ws" && target.Scheme != "wss") || target.Host == "" {
		fail(w, http.StatusServiceUnavailable, "The Asterisk WebSocket address under AI Setup is not valid.")
		return
	}
	host := target.Host
	if target.Port() == "" {
		if target.Scheme == "wss" {
			host += ":443"
		} else {
			host += ":80"
		}
	}
	d := net.Dialer{Timeout: 5 * time.Second}
	var up net.Conn
	if target.Scheme == "wss" {
		up, err = tls.DialWithDialer(&d, "tcp", host, &tls.Config{ServerName: target.Hostname()})
	} else {
		up, err = d.DialContext(r.Context(), "tcp", host)
	}
	if err != nil {
		fail(w, http.StatusBadGateway, "The phone system's WebSocket is not answering.")
		return
	}
	path := target.EscapedPath()
	if path == "" {
		path = "/"
	}
	// the browser's own key goes on, so Asterisk's Sec-WebSocket-Accept is right for the browser;
	// no Sec-WebSocket-Extensions: frames stay uncompressed and readable
	req := "GET " + path + " HTTP/1.1\r\nHost: " + target.Host + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: " + headerValue(r.Header.Get("Sec-WebSocket-Key")) + "\r\n"
	if p := r.Header.Get("Sec-WebSocket-Protocol"); p != "" {
		req += "Sec-WebSocket-Protocol: " + headerValue(p) + "\r\n"
	}
	up.SetDeadline(time.Now().Add(10 * time.Second))
	upr := bufio.NewReader(up)
	var resp *http.Response
	if _, err = io.WriteString(up, req+"\r\n"); err == nil {
		resp, err = http.ReadResponse(upr, nil)
	}
	if err != nil || resp.StatusCode != http.StatusSwitchingProtocols {
		up.Close()
		fail(w, http.StatusBadGateway, "The phone system's WebSocket is not answering.")
		return
	}
	up.SetDeadline(time.Time{})

	conn, brw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		up.Close()
		serverError(w, err)
		return
	}
	conn.SetDeadline(time.Time{})
	head := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " +
		headerValue(resp.Header.Get("Sec-WebSocket-Accept")) + "\r\n"
	if p := resp.Header.Get("Sec-WebSocket-Protocol"); p != "" {
		head += "Sec-WebSocket-Protocol: " + headerValue(p) + "\r\n"
	}
	if _, err := io.WriteString(conn, head+"\r\n"); err != nil {
		conn.Close()
		up.Close()
		return
	}
	g := &wsGuard{a: a, s: s, known: map[string]bool{}}
	ctx, cancel := context.WithCancel(context.Background())
	var once sync.Once
	stop := func() { once.Do(func() { cancel(); conn.Close(); up.Close() }) }
	go func() { // Asterisk -> browser: as is
		io.Copy(conn, upr)
		stop()
	}()
	if err := g.pipeFrames(ctx, brw.Reader, up); err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) {
		log.Printf("web dialer socket closed (customer %d, reseller %d, from %s): %v", s.cust, s.reseller, clientIP(r), err)
	}
	stop()
}

// headerValue keeps a copied header on one line.
func headerValue(v string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(v)
}

// pipeFrames copies the browser's WebSocket frames to Asterisk, holding each SIP message until it
// has been checked. Browser frames are always masked (RFC 6455 5.3).
func (g *wsGuard) pipeFrames(ctx context.Context, in *bufio.Reader, out io.Writer) error {
	var held []byte // frames of the message being read, as received
	var msg []byte  // its unmasked text
	for {
		var h [2]byte
		if _, err := io.ReadFull(in, h[:]); err != nil {
			return err
		}
		fin, op, masked := h[0]&0x80 != 0, h[0]&0x0f, h[1]&0x80 != 0
		if !masked {
			return errors.New("unmasked frame from the browser")
		}
		raw := append([]byte(nil), h[:]...)
		n := uint64(h[1] & 0x7f)
		switch n {
		case 126:
			var b [2]byte
			if _, err := io.ReadFull(in, b[:]); err != nil {
				return err
			}
			raw, n = append(raw, b[:]...), uint64(binary.BigEndian.Uint16(b[:]))
		case 127:
			var b [8]byte
			if _, err := io.ReadFull(in, b[:]); err != nil {
				return err
			}
			raw, n = append(raw, b[:]...), binary.BigEndian.Uint64(b[:])
		}
		if n > wsMaxMessage || uint64(len(msg))+n > wsMaxMessage {
			return errors.New("message too large")
		}
		var key [4]byte
		if _, err := io.ReadFull(in, key[:]); err != nil {
			return err
		}
		raw = append(raw, key[:]...)
		payload := make([]byte, n)
		if _, err := io.ReadFull(in, payload); err != nil {
			return err
		}
		raw = append(raw, payload...)
		if op >= 0x8 { // close, ping, pong: pass at once
			if _, err := out.Write(raw); err != nil {
				return err
			}
			if op == 0x8 {
				return io.EOF
			}
			continue
		}
		for i := range payload {
			payload[i] ^= key[i%4]
		}
		held, msg = append(held, raw...), append(msg, payload...)
		if !fin {
			continue
		}
		if err := g.check(ctx, msg); err != nil {
			return err
		}
		if _, err := out.Write(held); err != nil {
			return err
		}
		held, msg = held[:0], msg[:0]
	}
}
