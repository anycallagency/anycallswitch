package jobs

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
)

// A mail server that hangs up after it took the message must not get it again.
func TestSMTPSendWithoutGoodbye(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		say := func(s string) { c.Write([]byte(s + "\r\n")) }
		say("220 test")
		data := false
		for in := bufio.NewScanner(c); in.Scan(); {
			switch line := in.Text(); {
			case data && line == ".":
				say("250 taken")
				return
			case data:
			case strings.HasPrefix(line, "DATA"):
				data = true
				say("354 go on")
			default:
				say("250 ok")
			}
		}
	}()
	s := SMTPServer{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port}
	if err := SMTPSend(context.Background(), s, "switch@example.com", "", "desk@example.com", "Hi", "Text"); err != nil {
		t.Errorf("a delivered message counts as failed: %v", err)
	}
}
