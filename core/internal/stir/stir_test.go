package stir

import (
	"bytes"
	"crypto/x509"
	"strings"
	"testing"
	"time"
)

func TestSealOpen(t *testing.T) {
	KeyDir = t.TempDir()
	masterKey = nil
	s, err := Seal([]byte("secret key"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(s, []byte("secret")) {
		t.Fatal("not encrypted")
	}
	p, err := Open(s)
	if err != nil || string(p) != "secret key" {
		t.Fatal(p, err)
	}
	s[len(s)-1] ^= 1
	if _, err := Open(s); err == nil {
		t.Fatal("tampering not detected")
	}
}

func TestSignVerifyRoundTrip(t *testing.T) {
	now := time.Now()
	kp, _ := GenerateKey()
	k, err := ParseKey(kp)
	if err != nil {
		t.Fatal(err)
	}
	leaf, ca, err := TestCert(k, "SHAKEN 1234", 30, now)
	if err != nil {
		t.Fatal(err)
	}
	certs, err := ParseCerts([]byte(leaf))
	if err != nil || !certs[0].TNAuthList {
		t.Fatal(err, certs)
	}
	if certs[0].SPC != "TEST" || certs[0].KeyUsage != "digital signature" || !strings.Contains(certs[0].Subject, "SHAKEN 1234") {
		t.Fatalf("spc %q usage %q subject %q", certs[0].SPC, certs[0].KeyUsage, certs[0].Subject)
	}
	_, spki := PublicPEM(k)
	if certs[0].SPKI != spki {
		t.Fatal("cert and key fingerprints differ")
	}
	_, ident, c, err := Sign(k, "https://cert.example.test/sp.pem", "A", "+1 (202) 555-0100", "3105550123", now)
	if err != nil {
		t.Fatal(err)
	}
	if c.Orig.TN != "12025550100" || c.Dest.TN[0] != "13105550123" {
		t.Fatal(c)
	}
	if !strings.Contains(ident, ";info=<https://cert.example.test/sp.pem>;alg=ES256;ppt=shaken") {
		t.Fatal(ident)
	}
	p, err := Parse("Identity: " + ident)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM([]byte(ca))
	got, checks := Verify(p, []*x509.Certificate{certs[0].Cert}, now.Add(5*time.Second), 60*time.Second, roots)
	if got != Pass {
		t.Fatalf("%+v", checks)
	}
	// stale
	if got, _ := Verify(p, []*x509.Certificate{certs[0].Cert}, now.Add(2*time.Minute), 60*time.Second, nil); got != Fail {
		t.Fatal("stale token accepted")
	}
	// tampered payload
	seg := strings.Split(p.Token, ".")
	bad, _ := Parse(seg[0] + "." + b64.EncodeToString([]byte(`{"attest":"A","dest":{"tn":["19999999999"]},"iat":1,"orig":{"tn":"1"},"origid":"x"}`)) + "." + seg[2])
	if got, _ := Verify(bad, []*x509.Certificate{certs[0].Cert}, now, 60*time.Second, nil); got != Fail {
		t.Fatal("tampered token accepted")
	}
	// wrong certificate
	k2p, _ := GenerateKey()
	k2, _ := ParseKey(k2p)
	leaf2, _, _ := TestCert(k2, "other", 30, now)
	c2, _ := ParseCerts([]byte(leaf2))
	if got, _ := Verify(p, []*x509.Certificate{c2[0].Cert}, now, 60*time.Second, nil); got != Fail {
		t.Fatal("wrong certificate accepted")
	}
}

func TestParseKeyRejects(t *testing.T) {
	if _, err := ParseKey([]byte("nope")); err == nil {
		t.Fatal("garbage accepted")
	}
	if _, err := ParseKey([]byte("-----BEGIN ENCRYPTED PRIVATE KEY-----\nAAAA\n-----END ENCRYPTED PRIVATE KEY-----\n")); err == nil || !strings.Contains(err.Error(), "passphrase") {
		t.Fatal(err)
	}
	if _, err := ParseCerts([]byte("-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n")); err == nil {
		t.Fatal("key accepted as certificate")
	}
}

func TestAttest(t *testing.T) {
	cases := []struct {
		known         bool
		owner         int64
		level         string
		cust          int64
		unknown, want string
	}{
		{true, 7, "A", 7, "B", "A"},  // own number
		{true, 8, "A", 7, "B", "B"},  // someone else's number
		{true, 0, "", 7, "B", "B"},   // unregistered number
		{true, 0, "", 7, "C", "C"},   // switch set to gateway level for unknown numbers
		{false, 7, "A", 0, "B", "C"}, // no customer
		{true, 0, "A", 7, "B", "A"},  // number registered to the switch itself
		{true, 7, "B", 7, "B", "B"},  // own number pinned at B
	}
	for i, c := range cases {
		if got := Attest(c.known, c.owner, c.level, c.cust, c.unknown); got != c.want {
			t.Errorf("case %d: got %s want %s", i, got, c.want)
		}
	}
}

func TestNormalizeTN(t *testing.T) {
	for in, want := range map[string]string{"+12025550100": "12025550100", "(202) 555-0100": "12025550100", "4420": "4420", "": ""} {
		if got := NormalizeTN(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
