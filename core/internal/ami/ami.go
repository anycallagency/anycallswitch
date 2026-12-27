// Package ami is a small Asterisk Manager Interface client: hang up a call,
// listen in on one, reload a module. It keeps one connection open and
// reconnects by itself.
package ami

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Client struct {
	Addr, User, Secret string
	// OnEvent, when set before Run, gets every manager event named Event. It must return quickly.
	OnEvent func(ev map[string]string)
	Event   string

	mu      sync.Mutex
	conn    net.Conn
	waiting map[string]chan map[string]string
	seq     int64
	up      bool
}

// loginWait is how long Asterisk may take to answer the login.
var loginWait = 10 * time.Second

func New(addr, user, secret string) *Client {
	return &Client{Addr: addr, User: user, Secret: secret, waiting: map[string]chan map[string]string{}}
}

// Configured is false when no AMI login was set.
func (c *Client) Configured() bool { return c != nil && c.Addr != "" && c.User != "" }

// Connected reports whether the manager connection is logged in.
func (c *Client) Connected() bool {
	if !c.Configured() {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.up
}

// Run keeps the connection alive until ctx ends.
func (c *Client) Run(ctx context.Context) {
	if !c.Configured() {
		return
	}
	wait := time.Second
	for ctx.Err() == nil {
		began := time.Now()
		err := c.session(ctx)
		if ctx.Err() != nil {
			return
		}
		if time.Since(began) > 30*time.Second {
			wait = time.Second // it did work: Asterisk was restarted, be back soon
		}
		log.Printf("ami: %v (retrying in %s)", err, wait)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if wait < 30*time.Second {
			wait *= 2
		}
	}
}

func (c *Client) session(ctx context.Context) error {
	d := net.Dialer{Timeout: 5 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", c.Addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	r := bufio.NewReader(conn)
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := r.ReadString('\n'); err != nil { // "Asterisk Call Manager/x.y"
		return err
	}
	conn.SetReadDeadline(time.Time{})
	c.mu.Lock()
	c.conn = conn
	c.mu.Unlock()
	defer c.drop(conn)
	go func() { <-ctx.Done(); conn.Close() }()

	errc := make(chan error, 1)
	go func() {
		err := c.readLoop(r)
		c.drop(conn) // no answer comes any more: Asterisk can go down between our login and its reply
		errc <- err
	}()
	lctx, cancel := context.WithTimeout(ctx, loginWait)
	defer cancel()
	res, err := c.Action(lctx, map[string]string{"Action": "Login", "Username": c.User, "Secret": c.Secret, "Events": "off"})
	if err != nil {
		return err
	}
	if res["Response"] != "Success" {
		return errors.New("login refused: " + res["Message"])
	}
	c.mu.Lock()
	c.up = true
	c.mu.Unlock()
	log.Printf("ami: connected to %s", c.Addr)
	if c.OnEvent != nil {
		if err := c.subscribe(ctx); err != nil {
			log.Printf("ami: no %s events: %v", c.Event, err)
		}
	}
	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()
	for {
		select {
		case err := <-errc:
			return err
		case <-ping.C:
			pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_, err := c.Action(pctx, map[string]string{"Action": "Ping"})
			cancel()
			if err != nil {
				return err
			}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// drop marks the connection as gone and wakes everybody who waits for an answer on it.
func (c *Client) drop(conn net.Conn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != conn {
		return
	}
	c.conn, c.up = nil, false
	for id, ch := range c.waiting {
		close(ch)
		delete(c.waiting, id)
	}
}

// subscribe asks for the one event OnEvent wants. Asterisk 20.11 and newer match it by name; older
// versions need a regular expression.
func (c *Client) subscribe(ctx context.Context) error {
	sctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := c.do(sctx, map[string]string{"Action": "Filter", "Operation": "Add", "MatchCriteria": "action(include),name(" + c.Event + ")"})
	if err != nil {
		err = c.do(sctx, map[string]string{"Action": "Filter", "Operation": "Add", "Filter": "Event: " + c.Event})
	}
	if err != nil {
		return err
	}
	return c.do(sctx, map[string]string{"Action": "Events", "EventMask": "call"})
}

func (c *Client) readLoop(r *bufio.Reader) error {
	pkt := map[string]string{}
	var lastKey string
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if id := pkt["ActionID"]; id != "" && pkt["Event"] == "" {
				c.mu.Lock()
				ch := c.waiting[id]
				delete(c.waiting, id)
				c.mu.Unlock()
				if ch != nil {
					ch <- pkt
				}
			}
			if c.OnEvent != nil && pkt["Event"] == c.Event {
				c.OnEvent(pkt)
			}
			pkt = map[string]string{}
			continue
		}
		k, v, ok := strings.Cut(line, ": ")
		if !ok {
			continue
		}
		if k == "Output" && lastKey == "Output" { // multi-line command output
			pkt[k] += "\n" + v
			continue
		}
		if _, dup := pkt[k]; dup && k == "Output" {
			pkt[k] += "\n" + v
		} else {
			pkt[k] = v
		}
		lastKey = k
	}
}

// Action sends one action and waits for its response.
func (c *Client) Action(ctx context.Context, fields map[string]string) (map[string]string, error) {
	c.mu.Lock()
	conn := c.conn
	if conn == nil {
		c.mu.Unlock()
		return nil, errors.New("not connected to Asterisk")
	}
	c.seq++
	id := "acs-" + strconv.FormatInt(c.seq, 10)
	ch := make(chan map[string]string, 1)
	c.waiting[id] = ch
	var b strings.Builder
	for k, v := range fields {
		fmt.Fprintf(&b, "%s: %s\r\n", k, clean(v))
	}
	fmt.Fprintf(&b, "ActionID: %s\r\n\r\n", id)
	conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err := conn.Write([]byte(b.String()))
	c.mu.Unlock()
	if err != nil {
		return nil, err
	}
	select {
	case res, ok := <-ch:
		if !ok {
			return nil, errors.New("connection to Asterisk closed")
		}
		return res, nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.waiting, id)
		c.mu.Unlock()
		return nil, ctx.Err()
	}
}

// clean stops a value from adding extra AMI lines.
func clean(v string) string { return strings.NewReplacer("\r", "", "\n", "").Replace(v) }

func (c *Client) do(ctx context.Context, fields map[string]string) error {
	res, err := c.Action(ctx, fields)
	if err != nil {
		return err
	}
	if res["Response"] != "Success" {
		return errors.New(res["Message"])
	}
	return nil
}

// Hangup ends a call by channel name.
func (c *Client) Hangup(ctx context.Context, channel string) error {
	return c.do(ctx, map[string]string{"Action": "Hangup", "Channel": channel, "Cause": "16"})
}

// Spy rings a SIP account and, when answered, lets it listen to channel (q = no beep).
func (c *Client) Spy(ctx context.Context, listener, channel string) error {
	return c.do(ctx, map[string]string{"Action": "Originate", "Channel": "PJSIP/" + listener, "Application": "ChanSpy",
		"Data": channel + ",qs", "CallerID": "\"Listen\" <0>", "Timeout": "30000", "Async": "true"})
}

// Command runs a CLI command and returns its output.
func (c *Client) Command(ctx context.Context, cmd string) (string, error) {
	res, err := c.Action(ctx, map[string]string{"Action": "Command", "Command": cmd})
	if err != nil {
		return "", err
	}
	if res["Response"] == "Error" {
		return "", errors.New(res["Message"])
	}
	return res["Output"], nil
}
