package anycall

import (
	"crypto/ed25519"
	"encoding/base64"
	"strconv"
	"testing"
)

func TestLicenseVerify(t *testing.T) {
	pub, err := base64.StdEncoding.DecodeString(licensePubKeyB64)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		t.Fatalf("built-in public key is not valid: %v", err)
	}
	// a reply the real server would send verifies; tampered or missing parts do not
	install, nonce := "aaaa1111bbbb", "0123456789abcdef"
	var issued int64 = 1700000000
	// sign with a DIFFERENT key: must be rejected (we only hold the public half here)
	_, sk, _ := ed25519.GenerateKey(nil)
	msg := install + "\n" + nonce + "\n" + "active" + "\n" + strconv.FormatInt(issued, 10)
	wrong := base64.StdEncoding.EncodeToString(ed25519.Sign(sk, []byte(msg)))
	if licenseVerify(install, nonce, issued, wrong) {
		t.Fatal("a reply signed by the wrong key must be rejected")
	}
	if licenseVerify(install, nonce, issued, "") {
		t.Fatal("an unsigned reply must be rejected")
	}
	if licenseVerify(install, "", issued, wrong) {
		t.Fatal("a reply with no nonce must be rejected")
	}
}
