// Package stir signs outbound calls with STIR/SHAKEN (RFC 8224/8225/8588) and verifies Identity headers.
package stir

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// KeyDir is where the master key that encrypts private signing keys lives. Tests may change it.
var KeyDir = func() string {
	if d := os.Getenv("ANYCALL_DATA_DIR"); d != "" {
		return filepath.Join(d, "stir")
	}
	return "/var/lib/anycall-switch/stir"
}()

var (
	masterMu  sync.Mutex
	masterKey []byte
)

// master returns the 32-byte master key, creating it (mode 0600) on first use.
func master() ([]byte, error) {
	masterMu.Lock()
	defer masterMu.Unlock()
	if masterKey != nil {
		return masterKey, nil
	}
	path := filepath.Join(KeyDir, "master.key")
	if b, err := os.ReadFile(path); err == nil {
		if len(b) != 32 {
			return nil, errors.New("stir: master key file has the wrong size")
		}
		masterKey = b
		return b, nil
	}
	if err := os.MkdirAll(KeyDir, 0o700); err != nil {
		return nil, fmt.Errorf("stir: cannot create key directory: %w", err)
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if os.IsExist(err) { // another process wrote it first
			if b, rerr := os.ReadFile(path); rerr == nil && len(b) == 32 {
				masterKey = b
				return b, nil
			}
		}
		return nil, fmt.Errorf("stir: cannot write master key: %w", err)
	}
	defer f.Close()
	if _, err := f.Write(b); err != nil {
		return nil, err
	}
	masterKey = b
	return b, nil
}

// Seal encrypts plain with the master key (nonce || ciphertext).
func Seal(plain []byte) ([]byte, error) {
	k, err := master()
	if err != nil {
		return nil, err
	}
	blk, _ := aes.NewCipher(k)
	g, _ := cipher.NewGCM(blk)
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return g.Seal(nonce, nonce, plain, []byte("anycall-stir-key")), nil
}

// Open decrypts what Seal produced.
func Open(sealed []byte) ([]byte, error) {
	k, err := master()
	if err != nil {
		return nil, err
	}
	blk, _ := aes.NewCipher(k)
	g, _ := cipher.NewGCM(blk)
	if len(sealed) < g.NonceSize() {
		return nil, errors.New("stir: sealed key is too short")
	}
	return g.Open(nil, sealed[:g.NonceSize()], sealed[g.NonceSize():], []byte("anycall-stir-key"))
}

// GenerateKey makes a new P-256 key (ES256) and returns it as PKCS#8 PEM.
func GenerateKey() ([]byte, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
}

// ParseKey reads a P-256 private key in PKCS#8 or SEC1 ("EC PRIVATE KEY") PEM.
func ParseKey(p []byte) (*ecdsa.PrivateKey, error) {
	for {
		var b *pem.Block
		b, p = pem.Decode(p)
		if b == nil {
			return nil, errors.New("No private key found. Paste a PEM block that starts with -----BEGIN PRIVATE KEY----- or -----BEGIN EC PRIVATE KEY-----.")
		}
		if strings.Contains(b.Type, "ENCRYPTED") {
			return nil, errors.New("The key is protected with a passphrase. Remove the passphrase first (openssl ec -in key.pem -out plain.pem).")
		}
		var k any
		var err error
		switch b.Type {
		case "PRIVATE KEY":
			k, err = x509.ParsePKCS8PrivateKey(b.Bytes)
		case "EC PRIVATE KEY":
			k, err = x509.ParseECPrivateKey(b.Bytes)
		default:
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("The private key could not be read: %v", err)
		}
		ek, ok := k.(*ecdsa.PrivateKey)
		if !ok || ek.Curve != elliptic.P256() {
			return nil, errors.New("STIR/SHAKEN needs an ES256 key (elliptic curve P-256). This key is a different type.")
		}
		return ek, nil
	}
}

// PublicPEM and SPKIFingerprint describe a key's public half.
func PublicPEM(k *ecdsa.PrivateKey) (string, string) {
	der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	sum := sha256.Sum256(der)
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})), hex.EncodeToString(sum[:])
}

// SPKIOf is the fingerprint of any public key, used to pair certificates and keys.
func SPKIOf(pub any) string {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}
