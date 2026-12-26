package api

import (
	"bufio"
	"bytes"
	"context"
	"strings"
	"testing"
)

// maskedFrames builds browser frames (masked) for one message, split into parts.
func maskedFrames(msg string, parts int) []byte {
	var out bytes.Buffer
	key := [4]byte{1, 2, 3, 4}
	chunk := (len(msg) + parts - 1) / parts
	for i := 0; i < len(msg); i += chunk {
		end := i + chunk
		if end > len(msg) {
			end = len(msg)
		}
		op := byte(0x1)
		if i > 0 {
			op = 0x0
		}
		if end == len(msg) {
			op |= 0x80
		}
		p := []byte(msg[i:end])
		out.WriteByte(op)
		if len(p) < 126 {
			out.WriteByte(0x80 | byte(len(p)))
		} else {
			out.WriteByte(0x80 | 126)
			out.WriteByte(byte(len(p) >> 8))
			out.WriteByte(byte(len(p)))
		}
		out.Write(key[:])
		for j := range p {
			out.WriteByte(p[j] ^ key[j%4])
		}
	}
	return out.Bytes()
}

func guardFor(lines ...string) *wsGuard {
	g := &wsGuard{known: map[string]bool{}}
	for _, l := range lines {
		g.known[l] = true
	}
	return g
}

const regOwn = "REGISTER sip:switch SIP/2.0\r\nFrom: <sip:web-alice@switch>;tag=1\r\nTo: <sip:web-alice@switch>\r\n" +
	"Authorization: Digest username=\"web-alice\", realm=\"asterisk\", response=\"x\"\r\n\r\n"

func TestWSGuardOwnLinePasses(t *testing.T) {
	var out bytes.Buffer
	in := append(maskedFrames(regOwn, 3), maskedFrames("SIP/2.0 200 OK\r\nFrom: <sip:x@y>\r\n\r\n", 1)...)
	err := guardFor("web-alice").pipeFrames(context.Background(), bufio.NewReader(bytes.NewReader(in)), &out)
	if err == nil || !strings.Contains(err.Error(), "EOF") {
		t.Fatalf("want EOF at the end, got %v", err)
	}
	if !bytes.Equal(out.Bytes(), in) {
		t.Fatalf("frames were changed on the way: %d bytes in, %d out", len(in), out.Len())
	}
}

func TestWSGuardOtherLineCloses(t *testing.T) {
	cases := []string{
		strings.Replace(regOwn, "From: <sip:web-alice@", "From: <sip:web-bob@", 1),
		strings.Replace(regOwn, "From: <sip:web-alice@", "f: <sip:carrier-1@", 1),
		strings.Replace(regOwn, `username="web-alice"`, `username="bob"`, 1),
		"INVITE sip:1@switch SIP/2.0\r\nTo: <sip:1@switch>\r\n\r\n",
	}
	for i, c := range cases {
		var out bytes.Buffer
		err := guardFor("web-alice").pipeFrames(context.Background(), bufio.NewReader(bytes.NewReader(maskedFrames(c, 2))), &out)
		if err == nil || strings.Contains(err.Error(), "EOF") {
			t.Errorf("case %d: want a refusal, got %v", i, err)
		}
		if out.Len() != 0 {
			t.Errorf("case %d: %d bytes reached Asterisk", i, out.Len())
		}
	}
}

func TestWSGuardRateLimit(t *testing.T) {
	g := guardFor("web-alice")
	for i := 0; i < wsMaxPerMinute; i++ {
		if err := g.check(context.Background(), []byte(regOwn)); err != nil {
			t.Fatalf("request %d refused: %v", i, err)
		}
	}
	if g.check(context.Background(), []byte(regOwn)) == nil {
		t.Fatal("no limit on requests per minute")
	}
}
