package stir

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

var b64 = base64.RawURLEncoding

// Header is the PASSporT JOSE header (RFC 8225, RFC 8588).
type Header struct {
	Alg string `json:"alg"`
	Ppt string `json:"ppt"`
	Typ string `json:"typ"`
	X5u string `json:"x5u"`
}

// TN is a telephone-number claim.
type TN struct {
	TN string `json:"tn"`
}

// DestTN holds the destination numbers.
type DestTN struct {
	TN []string `json:"tn"`
}

// Claims is the SHAKEN payload.
type Claims struct {
	Attest string `json:"attest"`
	Dest   DestTN `json:"dest"`
	Iat    int64  `json:"iat"`
	Orig   TN     `json:"orig"`
	OrigID string `json:"origid"`
}

// NormalizeTN keeps digits only and drops a leading "+" (SHAKEN numbers are E.164 digits).
// A ten-digit North American number gets its country code 1.
func NormalizeTN(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	if len(d) == 10 && d[0] >= '2' {
		d = "1" + d
	}
	return d
}

// UUID4 makes a random origid.
func UUID4() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// Sign builds a compact PASSporT signed with ES256 and returns it with the full Identity header value.
func Sign(k *ecdsa.PrivateKey, x5u, attest, orig, dest string, now time.Time) (token, identity string, c Claims, err error) {
	if attest != "A" && attest != "B" && attest != "C" {
		return "", "", c, errors.New("attestation must be A, B or C")
	}
	if !strings.HasPrefix(x5u, "https://") && !strings.HasPrefix(x5u, "http://") {
		return "", "", c, errors.New("the certificate URL (x5u) must start with https://")
	}
	o, d := NormalizeTN(orig), NormalizeTN(dest)
	if o == "" || d == "" {
		return "", "", c, errors.New("origination and destination numbers are needed")
	}
	h := Header{Alg: "ES256", Ppt: "shaken", Typ: "passport", X5u: x5u}
	c = Claims{Attest: attest, Dest: DestTN{TN: []string{d}}, Iat: now.Unix(), Orig: TN{TN: o}, OrigID: UUID4()}
	hj, _ := json.Marshal(h)
	cj, _ := json.Marshal(c)
	input := b64.EncodeToString(hj) + "." + b64.EncodeToString(cj)
	sum := sha256.Sum256([]byte(input))
	r, s, err := ecdsa.Sign(rand.Reader, k, sum[:])
	if err != nil {
		return "", "", c, err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	token = input + "." + b64.EncodeToString(sig)
	identity = token + ";info=<" + x5u + ">;alg=ES256;ppt=shaken"
	return token, identity, c, nil
}

// Parsed is a decoded Identity header.
type Parsed struct {
	Token  string            `json:"-"`
	Header Header            `json:"header"`
	Claims Claims            `json:"claims"`
	Params map[string]string `json:"params"`
	input  string
	sig    []byte
}

// Parse decodes an Identity header (or a bare compact PASSporT) without checking the signature.
func Parse(identity string) (*Parsed, error) {
	identity = strings.TrimSpace(identity)
	if i := strings.Index(strings.ToLower(identity), "identity:"); i == 0 {
		identity = strings.TrimSpace(identity[len("identity:"):])
	}
	parts := strings.Split(identity, ";")
	p := &Parsed{Token: strings.TrimSpace(parts[0]), Params: map[string]string{}}
	for _, kv := range parts[1:] {
		k, v, _ := strings.Cut(strings.TrimSpace(kv), "=")
		p.Params[strings.ToLower(strings.TrimSpace(k))] = strings.Trim(strings.TrimSpace(v), "<>\"")
	}
	seg := strings.Split(p.Token, ".")
	if len(seg) != 3 {
		return nil, errors.New("The token must have three parts separated by dots (header.payload.signature).")
	}
	hj, err1 := b64.DecodeString(strings.TrimRight(seg[0], "="))
	cj, err2 := b64.DecodeString(strings.TrimRight(seg[1], "="))
	sig, err3 := b64.DecodeString(strings.TrimRight(seg[2], "="))
	if err1 != nil || err2 != nil || err3 != nil {
		return nil, errors.New("The token is not valid base64url.")
	}
	if err := json.Unmarshal(hj, &p.Header); err != nil {
		return nil, errors.New("The token header is not valid JSON.")
	}
	if err := json.Unmarshal(cj, &p.Claims); err != nil {
		return nil, errors.New("The token payload is not valid JSON.")
	}
	p.input, p.sig = seg[0]+"."+seg[1], sig
	return p, nil
}

// Check is one line of a verification report.
type Check struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Note string `json:"note"`
}

// Verify checks a parsed PASSporT against a certificate. maxAge is the allowed iat skew (RFC 8224 says 60s).
// It returns every check so the screen can show what failed.
func Verify(p *Parsed, cert *x509.Certificate, now time.Time, maxAge time.Duration, roots *x509.CertPool) (bool, []Check) {
	var out []Check
	add := func(name string, ok bool, note string) { out = append(out, Check{name, ok, note}) }
	add("Algorithm is ES256", p.Header.Alg == "ES256", p.Header.Alg)
	add("Type is shaken PASSporT", p.Header.Ppt == "shaken" && (p.Header.Typ == "" || p.Header.Typ == "passport"), "ppt="+p.Header.Ppt+" typ="+p.Header.Typ)
	at := p.Claims.Attest
	add("Attestation is A, B or C", at == "A" || at == "B" || at == "C", at)
	add("Has origin, destination and origid", p.Claims.Orig.TN != "" && len(p.Claims.Dest.TN) > 0 && p.Claims.OrigID != "", "")
	if info := p.Params["info"]; info != "" {
		add("info matches x5u", info == p.Header.X5u, info)
	}
	age := now.Sub(time.Unix(p.Claims.Iat, 0))
	fresh := age <= maxAge && age >= -maxAge
	add("Signed recently (iat)", fresh, fmt.Sprintf("%s ago, limit %s", age.Round(time.Second), maxAge))
	if cert == nil {
		add("Signature", false, "No certificate to check against.")
		return false, out
	}
	pub, ok := cert.PublicKey.(*ecdsa.PublicKey)
	sigOK := false
	if ok && len(p.sig) == 64 {
		sum := sha256.Sum256([]byte(p.input))
		sigOK = ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(p.sig[:32]), new(big.Int).SetBytes(p.sig[32:]))
	}
	add("Signature matches the certificate", sigOK, cert.Subject.CommonName)
	inWindow := now.After(cert.NotBefore) && now.Before(cert.NotAfter)
	add("Certificate within its validity dates", inWindow, cert.NotAfter.UTC().Format("2006-01-02"))
	if roots != nil {
		_, err := cert.Verify(x509.VerifyOptions{Roots: roots, CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}})
		add("Certificate chains to a trusted CA", err == nil, errText(err))
	}
	all := true
	for _, c := range out {
		all = all && c.OK
	}
	return all, out
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// CertInfo describes a parsed certificate.
type CertInfo struct {
	CommonName  string    `json:"common_name"`
	Issuer      string    `json:"issuer"`
	Serial      string    `json:"serial"`
	NotBefore   time.Time `json:"not_before"`
	NotAfter    time.Time `json:"not_after"`
	Fingerprint string    `json:"fingerprint"`
	SPKI        string    `json:"spki_fp"`
	Algorithm   string    `json:"algorithm"`
	IsCA        bool      `json:"is_ca"`
	TNAuthList  bool      `json:"tn_auth_list"`
	SPC         string    `json:"spc"`
	Subject     string    `json:"subject"`
	KeyUsage    string    `json:"key_usage"`
	CRL         []string  `json:"crl"`
	PEM         string    `json:"-"`
	Cert        *x509.Certificate
}

var oidTNAuthList = []int{1, 3, 6, 1, 5, 5, 7, 1, 26}

// ParseCerts reads every certificate in a PEM bundle, leaf first.
func ParseCerts(p []byte) ([]CertInfo, error) {
	var out []CertInfo
	for {
		var b *pem.Block
		b, p = pem.Decode(p)
		if b == nil {
			break
		}
		if b.Type != "CERTIFICATE" {
			if strings.Contains(b.Type, "PRIVATE KEY") {
				return nil, errors.New("This is a private key. Upload keys on the Private Keys page, not here.")
			}
			continue
		}
		c, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			return nil, fmt.Errorf("A certificate could not be read: %v", err)
		}
		out = append(out, Describe(c))
	}
	if len(out) == 0 {
		return nil, errors.New("No certificate found. Paste a PEM block that starts with -----BEGIN CERTIFICATE-----.")
	}
	return out, nil
}

// Describe summarises a certificate.
func Describe(c *x509.Certificate) CertInfo {
	sum := sha256.Sum256(c.Raw)
	ci := CertInfo{CommonName: c.Subject.CommonName, Issuer: c.Issuer.CommonName, Serial: c.SerialNumber.Text(16),
		NotBefore: c.NotBefore.UTC(), NotAfter: c.NotAfter.UTC(), Fingerprint: hex.EncodeToString(sum[:]),
		SPKI: SPKIOf(c.PublicKey), Algorithm: c.PublicKeyAlgorithm.String(), IsCA: c.IsCA, CRL: c.CRLDistributionPoints,
		PEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})), Cert: c}
	if ci.Issuer == "" {
		ci.Issuer = c.Issuer.String()
	}
	ci.Subject = c.Subject.String()
	ci.KeyUsage = keyUsageText(c.KeyUsage)
	for _, e := range c.Extensions {
		if e.Id.Equal(oidTNAuthList) {
			ci.TNAuthList = true
			ci.SPC = spcOf(e.Value)
		}
	}
	return ci
}

// spcOf reads the service provider code from a TNAuthList (RFC 8226: SEQUENCE OF TNEntry, spc = [0] IA5String).
func spcOf(v []byte) string {
	var entries []asn1.RawValue
	if _, err := asn1.Unmarshal(v, &entries); err != nil {
		return ""
	}
	for _, e := range entries {
		if e.Class == asn1.ClassContextSpecific && e.Tag == 0 {
			var s string
			if _, err := asn1.UnmarshalWithParams(e.Bytes, &s, "ia5"); err == nil {
				return s
			}
			return string(e.Bytes)
		}
	}
	return ""
}

func keyUsageText(k x509.KeyUsage) string {
	names := []struct {
		b x509.KeyUsage
		n string
	}{{x509.KeyUsageDigitalSignature, "digital signature"}, {x509.KeyUsageContentCommitment, "non-repudiation"}, {x509.KeyUsageKeyEncipherment, "key encipherment"},
		{x509.KeyUsageKeyAgreement, "key agreement"}, {x509.KeyUsageCertSign, "certificate sign"}, {x509.KeyUsageCRLSign, "CRL sign"}}
	var out []string
	for _, x := range names {
		if k&x.b != 0 {
			out = append(out, x.n)
		}
	}
	return strings.Join(out, ", ")
}

// TestCert makes a self-signed CA and a leaf certificate for k, valid for days. For labs only:
// real carriers verify against the STI-PA trust list.
func TestCert(k *ecdsa.PrivateKey, cn string, days int, now time.Time) (leafPEM, caPEM string, err error) {
	caKey, err := ecdsa.GenerateKey(k.Curve, rand.Reader)
	if err != nil {
		return "", "", err
	}
	serial := func() *big.Int { n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62)); return n }
	ca := &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: "Test STI-CA (not trusted)", Organization: []string{"Lab"}},
		NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(0, 0, days+30), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		return "", "", err
	}
	caCert, _ := x509.ParseCertificate(caDER)
	leaf := &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: cn, Organization: []string{"Lab"}},
		NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(0, 0, days), KeyUsage: x509.KeyUsageDigitalSignature,
		ExtraExtensions: []pkix.Extension{{Id: oidTNAuthList, Value: []byte{0x30, 0x08, 0xa0, 0x06, 0x16, 0x04, 'T', 'E', 'S', 'T'}}}}
	der, err := x509.CreateCertificate(rand.Reader, leaf, caCert, &k.PublicKey, caKey)
	if err != nil {
		return "", "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})), nil
}

// Attest decides the level for one call (ATIS-1000074):
// A — the number is registered to this customer; B — the customer is known but the number is not theirs;
// C — the switch cannot vouch for the caller (no customer, e.g. a gateway call).
func Attest(customerKnown bool, tnOwner int64, tnLevel string, custID int64, unknownLevel string) string {
	if !customerKnown {
		return "C"
	}
	if tnOwner != 0 && tnOwner == custID && tnLevel != "" {
		return tnLevel
	}
	if tnOwner == 0 && tnLevel != "" { // number registered to the switch itself (no customer)
		return tnLevel
	}
	if unknownLevel == "C" {
		return "C"
	}
	return "B"
}
