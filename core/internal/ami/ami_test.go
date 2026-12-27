package ami

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

// A manager that knows only the old filter form gets that one, and the event reaches OnEvent.
func TestSubscribe(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	filters := make(chan string, 4)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		c.Write([]byte("Asterisk Call Manager/11.0.0\r\n"))
		r := bufio.NewReader(c)
		p := map[string]string{}
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if line = strings.TrimSpace(line); line != "" {
				k, v, _ := strings.Cut(line, ":")
				p[k] = strings.TrimSpace(v)
				continue
			}
			reply := "Success"
			if p["Action"] == "Filter" {
				filters <- p["MatchCriteria"] + "|" + p["Filter"]
				if p["MatchCriteria"] != "" {
					reply = "Error"
				}
			}
			c.Write([]byte("Response: " + reply + "\r\nActionID: " + p["ActionID"] + "\r\n\r\n"))
			if p["Action"] == "Events" {
				c.Write([]byte("Event: DialEnd\r\nUniqueid: 1.1\r\nDialStatus: ANSWER\r\n\r\nEvent: Other\r\n\r\n"))
			}
			p = map[string]string{}
		}
	}()
	got := make(chan map[string]string, 4)
	c := New(ln.Addr().String(), "u", "s")
	c.OnEvent, c.Event = func(ev map[string]string) { got <- ev }, "DialEnd"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Run(ctx)
	select {
	case ev := <-got:
		if ev["Uniqueid"] != "1.1" || ev["DialStatus"] != "ANSWER" {
			t.Fatalf("event: %v", ev)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no event")
	}
	if a, b := <-filters, <-filters; a != "action(include),name(DialEnd)|" || b != "|Event: DialEnd" {
		t.Fatalf("filters: %q %q", a, b)
	}
	if len(got) != 0 {
		t.Fatal("an event nobody asked for was passed on")
	}
}

// Asterisk that goes down, or hangs, between the login and its answer: the client tries again.
func TestLoginWithoutAnswer(t *testing.T) {
	old := loginWait
	loginWait = 200 * time.Millisecond
	defer func() { loginWait = old }()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for n := 1; ; n++ {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
			c.Write([]byte("Asterisk Call Manager/11.0.0\r\n"))
			r, id := bufio.NewReader(c), ""
			for {
				line, err := r.ReadString('\n')
				if line = strings.TrimSpace(line); err != nil || line == "" {
					break
				}
				if v, ok := strings.CutPrefix(line, "ActionID: "); ok {
					id = v
				}
			}
			switch n {
			case 1:
				c.Close()
			case 3: // the second one says nothing
				c.Write([]byte("Response: Success\r\nActionID: " + id + "\r\n\r\n"))
			}
		}
	}()
	c := New(ln.Addr().String(), "u", "s")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Run(ctx)
	for end := time.Now().Add(10 * time.Second); !c.Connected(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("still not connected")
		}
	}
}
