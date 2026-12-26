package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"testing"
	"time"

	"anycall-switch/internal/money"
)

func sign(secret, ts string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ts + "."))
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

func TestVerifyStripe(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	body := []byte(`{"type":"checkout.session.completed"}`)
	ts := strconv.FormatInt(now.Unix(), 10)
	good := "t=" + ts + ",v1=" + sign("whsec_test", ts, body)
	if !verifyStripe(good, body, "whsec_test", now) {
		t.Fatal("good signature refused")
	}
	if verifyStripe(good, body, "whsec_other", now) {
		t.Fatal("wrong secret accepted")
	}
	if verifyStripe(good, []byte(`{"type":"x"}`), "whsec_test", now) {
		t.Fatal("changed body accepted")
	}
	if verifyStripe(good, body, "whsec_test", now.Add(10*time.Minute)) {
		t.Fatal("old timestamp accepted")
	}
	if verifyStripe("t="+ts+",v1=00,v1="+sign("whsec_test", ts, body), body, "whsec_test", now) != true {
		t.Fatal("second v1 signature not tried")
	}
	if verifyStripe(good, body, "", now) {
		t.Fatal("empty secret accepted")
	}
}

func TestVoucherCodes(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 2000; i++ {
		c := voucherCode()
		if len(c) != 14 || c[4] != '-' || c[9] != '-' || strings.ContainsAny(c, "01OI") {
			t.Fatalf("bad code %q", c)
		}
		if seen[c] {
			t.Fatalf("repeat %q", c)
		}
		seen[c] = true
	}
	if normVoucher(" abcd efgh-jkmn ") != "ABCD-EFGH-JKMN" {
		t.Fatal(normVoucher(" abcd efgh-jkmn "))
	}
}

func TestIPAllowed(t *testing.T) {
	if !ipAllowed("10.1.2.3", "1.1.1.1, 10.0.0.0/8") || ipAllowed("11.0.0.1", "10.0.0.0/8") || !ipAllowed("1.1.1.1", "1.1.1.1") {
		t.Fatal("ipAllowed wrong")
	}
}

func TestCents(t *testing.T) {
	m, _ := money.Parse("10.305")
	if cents(m) != 1031 || centsString(1031) != "10.31" || centsString(5) != "0.05" {
		t.Fatal(cents(m), centsString(1031))
	}
}

func TestFieldParse(t *testing.T) {
	f := field{Name: "rate", Kind: kMoney}
	if v, err := f.parse("0.0125"); err != nil || v != "0.012500" {
		t.Fatal(v, err)
	}
	if _, err := f.parse("-1"); err == nil {
		t.Fatal("negative money accepted")
	}
	b := field{Name: "register", Kind: kBool}
	if v, _ := b.parse("yes"); v != int64(1) {
		t.Fatal(v)
	}
	d := field{Name: "expires_on", Kind: kDate}
	if _, err := d.parse("2027-02-30"); err == nil {
		t.Fatal("bad date accepted")
	}
	e := field{Name: "mode", Kind: kEnum, Enum: []string{"a", "b"}}
	if _, err := e.parse("c"); err == nil {
		t.Fatal("bad enum accepted")
	}
}
