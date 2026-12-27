package stir

import (
	"context"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/json"
	"log"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// Checking the signature of an incoming call (RFC 8224, ATIS-1000074).

// Results of a check.
const (
	None      = "none"      // the call has no signature
	Pass      = "pass"      // signed by somebody a trusted authority vouches for
	Unchecked = "unchecked" // the signature could not be judged
	Fail      = "fail"      // something about it is wrong
)

const (
	checkOrig   = "Signed number is the calling number"
	checkNotCA  = "Certificate is not a CA certificate"
	checkFormat = "Token can be read"
	maxSkew     = 60 * time.Second
)

// shortly is what a failed check means, for the call's record.
var shortly = map[string]string{
	checkFormat: "malformed token",
	checkAlg:    "wrong algorithm",
	checkType:   "wrong token type",
	checkAttest: "malformed token",
	checkClaims: "malformed token",
	checkInfo:   "two different certificate addresses",
	checkIat:    "not signed within the last 60 seconds",
	checkOrig:   "signed for another caller number",
	checkSig:    "the signature is wrong",
	checkDates:  "the certificate has expired or is not valid yet",
	checkNotCA:  "signed with a CA certificate",
	checkChain:  "the signer is not trusted",
}

// Report is the outcome for one call.
type Report struct {
	Result string
	Attest string // what the token claims: A, B, C or ""
	X5U    string
	Reason string // of a failure, short
	Detail string // failed checks and remarks, separated by "; "
}

// Verifier checks incoming calls. The trusted authorities (stir_cas) are kept for a short time.
type Verifier struct {
	DB    *sql.DB
	Fetch func(ctx context.Context, url string) ([]*x509.Certificate, error) // nil: download it (fetch.go)

	net fetcher

	mu    sync.Mutex
	roots *x509.CertPool // nil: no authorities
	at    time.Time
}

// Invalidate makes the next check read the trusted authorities again.
func (v *Verifier) Invalidate() {
	v.mu.Lock()
	v.at = time.Time{}
	v.mu.Unlock()
}

// trusted returns the authorities that have not expired, nil when there is none.
func (v *Verifier) trusted(ctx context.Context) (*x509.CertPool, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.at.IsZero() && time.Since(v.at) < 30*time.Second {
		return v.roots, nil
	}
	pool, err := loadCAs(ctx, v.DB, `SELECT pem FROM stir_cas`)
	if err != nil {
		return nil, err
	}
	v.roots, v.at = pool, time.Now()
	return pool, nil
}

// HandRoots are the authorities for a check by hand: the trusted ones and the switch's own, so that a
// signature made here with a test certificate can be checked too.
func HandRoots(ctx context.Context, db *sql.DB) (*x509.CertPool, error) {
	return loadCAs(ctx, db, `SELECT pem FROM stir_cas`, `SELECT pem FROM stir_certs WHERE role='ca'`)
}

// loadCAs reads certificates that have not expired, nil when there is none.
func loadCAs(ctx context.Context, db *sql.DB, queries ...string) (*x509.CertPool, error) {
	var pool *x509.CertPool
	for _, q := range queries {
		rows, err := db.QueryContext(ctx, q)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var p string
			if err := rows.Scan(&p); err != nil {
				return nil, err
			}
			certs, err := ParseCerts([]byte(p))
			if err != nil {
				log.Printf("stir: a trusted authority is left out: %v", err)
				continue
			}
			for _, c := range certs {
				if time.Now().After(c.NotAfter) {
					continue
				}
				if pool == nil {
					pool = x509.NewCertPool()
				}
				pool.AddCert(c.Cert)
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return pool, nil
}

// Call is what is known about an incoming call.
type Call struct {
	From     string    // the caller's number as it is shown
	Asserted string    // the P-Asserted-Identity number, "" when there is none
	To       string    // the called number
	At       time.Time // when it arrived
}

// Check judges the Identity headers of a call.
func (v *Verifier) Check(ctx context.Context, headers []string, call Call) Report {
	id := shaken(headers)
	if id == "" {
		return Report{Result: None}
	}
	p, err := Parse(id)
	if err != nil {
		return Report{}.failed([]Check{{checkFormat, false, err.Error()}}, nil)
	}
	r := Report{X5U: p.Header.X5u}
	if a := p.Claims.Attest; a == "A" || a == "B" || a == "C" {
		r.Attest = a
	}
	var notes []string
	checks := append(tokenChecks(p, call.At, maxSkew), Check{checkFormat, p.Header.X5u != "", "there is no certificate address"})
	// the standard compares the P-Asserted-Identity number when the call has one. A signature for the number
	// that is shown is as good: some networks put a number of their own in P-Asserted-Identity.
	from, asserted, signed := NormalizeTN(call.From), NormalizeTN(call.Asserted), NormalizeTN(p.Claims.Orig.TN)
	known := from != "" || asserted != ""
	if known {
		checks = append(checks, Check{checkOrig, signed != "" && (signed == from || signed == asserted), "signed for " + p.Claims.Orig.TN})
	}
	if asserted != "" && asserted != from {
		notes = append(notes, "P-Asserted-Identity has "+asserted+", From has "+orNone(from))
	}
	if d := p.Claims.Dest.TN; len(d) > 0 && !hasTN(d, NormalizeTN(call.To)) { // toll-free and forwarded calls change it
		notes = append(notes, "Signed for a call to "+d[0])
	}
	if !allOK(checks) { // wrong whatever the certificate says
		return r.failed(checks, notes)
	}

	certs, old, err := v.fetch(ctx, p.Header.X5u, false)
	if err == nil {
		out := v.judge(ctx, r, p, certs, known, call.At, notes)
		if out.Result != Fail || !old {
			return out
		}
		certs, _, err = v.fetch(ctx, p.Header.X5u, true) // the signer may have a new certificate at the same address
	}
	if err != nil {
		return r.unchecked("The certificate could not be downloaded: "+strings.TrimSuffix(err.Error(), "."), notes)
	}
	return v.judge(ctx, r, p, certs, known, call.At, notes)
}

func (v *Verifier) fetch(ctx context.Context, url string, again bool) ([]*x509.Certificate, bool, error) {
	if v.Fetch != nil {
		certs, err := v.Fetch(ctx, url)
		return certs, false, err
	}
	return v.net.get(ctx, url, again)
}

// judge looks at everything that depends on the certificate. known: the call has a number to compare.
func (v *Verifier) judge(ctx context.Context, r Report, p *Parsed, certs []*x509.Certificate, known bool, now time.Time, notes []string) Report {
	cert := certs[0]
	if !slices.ContainsFunc(cert.Extensions, func(e pkix.Extension) bool { return e.Id.Equal(oidTNAuthList) }) {
		notes = append(slices.Clone(notes), "The certificate has no TNAuthList")
	}
	checks := append(certChecks(p, cert, now), Check{checkNotCA, !cert.IsCA, cert.Subject.CommonName})
	if !allOK(checks) {
		return r.failed(checks, notes)
	}
	roots, err := v.trusted(ctx)
	if err != nil {
		log.Printf("stir: trusted authorities: %v", err)
		return r.unchecked("The trusted authorities could not be read from the database", notes)
	}
	if roots != nil {
		if c := chainCheck(cert, roots, between(certs), now); !c.OK {
			return r.failed([]Check{c}, notes)
		}
		v.net.trust(p.Header.X5u)
	}
	switch {
	case !known:
		return r.unchecked("The call has no caller number to compare with the signed one", notes)
	case roots == nil:
		return r.unchecked("The signature is right, but no trusted authorities are set, so the signer is unknown", notes)
	}
	r.Result, r.Detail = Pass, strings.Join(notes, "; ")
	return r
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

// AssertedTN is the number in a P-Asserted-Identity header: <sip:+12125550123@host;user=phone>, tel:+12125550123.
// It is "" when there is none, for example with a name or only a server in it.
func AssertedTN(header string) string {
	for _, v := range splitHeader(header, ',') {
		if _, in, ok := strings.Cut(v, "<"); ok {
			v, _, _ = strings.Cut(in, ">")
		}
		scheme, user, _ := strings.Cut(strings.TrimSpace(v), ":")
		switch strings.ToLower(scheme) {
		case "sip", "sips":
			i := strings.LastIndex(user, "@")
			if i < 0 {
				continue
			}
			user = user[:i]
		case "tel":
		default:
			continue
		}
		user, _, _ = strings.Cut(user, ";") // number portability and other parameters
		if u, err := url.PathUnescape(user); err == nil {
			user = u
		}
		if strings.Trim(user, "+0123456789-.()") == "" && strings.ContainsAny(user, "0123456789") {
			return NormalizeTN(user)
		}
	}
	return ""
}

func (r Report) failed(checks []Check, notes []string) Report {
	r.Result = Fail
	var lines []string
	for _, c := range checks {
		if c.OK {
			continue
		}
		if r.Reason == "" {
			r.Reason = shortly[c.Name]
		}
		if c.Note != "" {
			c.Name += ": " + strings.TrimSuffix(c.Note, ".")
		}
		lines = append(lines, c.Name)
	}
	r.Detail = strings.Join(append(lines, notes...), "; ")
	return r
}

func (r Report) unchecked(why string, notes []string) Report {
	r.Result, r.Detail = Unchecked, strings.Join(append([]string{why}, notes...), "; ")
	return r
}

func allOK(checks []Check) bool {
	for _, c := range checks {
		if !c.OK {
			return false
		}
	}
	return true
}

func hasTN(list []string, tn string) bool {
	for _, d := range list {
		if NormalizeTN(d) == tn {
			return true
		}
	}
	return false
}

// shaken is the first SHAKEN token among the Identity headers, "" when there is none. Tokens of another kind
// (div, rph) are not about the caller. One header may hold several, separated by commas.
func shaken(headers []string) string {
	for _, h := range headers {
		for _, id := range splitHeader(h, ',') {
			if id = strings.TrimSpace(id); id != "" && kind(id) == "shaken" {
				return id
			}
		}
	}
	return ""
}

// kind is a token's ppt: from the header's parameter, else from the token itself.
func kind(id string) string {
	parts := splitHeader(id, ';')
	for _, kv := range parts[1:] {
		if k, v, _ := strings.Cut(kv, "="); strings.EqualFold(strings.TrimSpace(k), "ppt") {
			return strings.ToLower(strings.Trim(strings.TrimSpace(v), `"`))
		}
	}
	first, _, _ := strings.Cut(strings.TrimSpace(parts[0]), ".")
	var h Header
	if b, err := b64.DecodeString(strings.TrimRight(first, "=")); err == nil {
		json.Unmarshal(b, &h)
	}
	return strings.ToLower(h.Ppt)
}
