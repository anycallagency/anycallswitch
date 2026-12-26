// Package agi is the call engine: a FastAGI server that Asterisk asks about
// every call. One goroutine per call, no process per call.
package agi

import (
	"bufio"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// session is one FastAGI connection (one call).
type session struct {
	c      net.Conn
	r      *bufio.Reader
	env    map[string]string
	hungUp bool
	getErr error // the last get() that got no answer (Asterisk overloaded or the line dropped)
}

func newSession(c net.Conn) (*session, error) {
	s := &session{c: c, r: bufio.NewReader(c), env: map[string]string{}}
	c.SetDeadline(time.Now().Add(10 * time.Second))
	for {
		line, err := s.r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if k, v, ok := strings.Cut(line, ": "); ok {
			s.env[k] = v
		}
	}
	return s, nil
}

// reply is one parsed "200 result=1 (data)" answer.
type reply struct {
	Code   int
	Result string
	Data   string
}

// cmd sends one AGI command and waits for its answer. timeout bounds the wait.
func (s *session) cmd(timeout time.Duration, format string, args ...any) (reply, error) {
	s.c.SetDeadline(time.Now().Add(timeout))
	if _, err := fmt.Fprintf(s.c, format+"\n", args...); err != nil {
		return reply{}, err
	}
	for {
		line, err := s.r.ReadString('\n')
		if err != nil {
			return reply{}, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "HANGUP" { // caller hung up; Asterisk still answers our command
			s.hungUp = true
			continue
		}
		if strings.HasPrefix(line, "520-") { // multi-line usage text
			for {
				l, err := s.r.ReadString('\n')
				if err != nil {
					return reply{}, err
				}
				if strings.HasPrefix(l, "520 ") {
					break
				}
			}
			return reply{Code: 520}, fmt.Errorf("asterisk rejected command")
		}
		return parseReply(line), nil
	}
}

func parseReply(line string) reply {
	var r reply
	code, rest, _ := strings.Cut(line, " ")
	r.Code, _ = strconv.Atoi(code)
	if v, ok := strings.CutPrefix(rest, "result="); ok {
		res, data, _ := strings.Cut(v, " ")
		r.Result = res
		if strings.HasPrefix(data, "(") && strings.HasSuffix(data, ")") {
			r.Data = data[1 : len(data)-1]
		}
	}
	return r
}

// quote makes an AGI argument safe: no quotes or line breaks can leak through.
func quote(s string) string {
	s = strings.NewReplacer("\"", "", "\n", "", "\r", "", "\\", "").Replace(s)
	return "\"" + s + "\""
}

// get reads a dialplan expression such as ${CHANNEL(endpoint)}. Works after hangup too.
func (s *session) get(expr string) string {
	r, err := s.cmd(5*time.Second, "GET FULL VARIABLE %s", quote(expr))
	s.getErr = err
	if err != nil || r.Code != 200 || r.Result != "1" {
		return ""
	}
	return r.Data
}

func (s *session) set(name, value string) {
	s.cmd(5*time.Second, "SET VARIABLE %s %s", quote(name), quote(value))
}

// exec runs a dialplan application. Dial blocks for the whole call.
func (s *session) exec(timeout time.Duration, app, args string) (reply, error) {
	return s.cmd(timeout, "EXEC %s %s", app, quote(args))
}

func (s *session) hangup(cause int) {
	s.exec(5*time.Second, "Hangup", strconv.Itoa(cause))
}
