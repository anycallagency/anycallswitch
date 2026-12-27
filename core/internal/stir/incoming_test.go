package stir

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"database/sql/driver"
	"encoding/asn1"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ---------------------------------------------------------------- a database

// testDB answers queries by a part of their text.
type testDB struct {
	rows  map[string][][]driver.Value
	fail  string // queries with this part fail
	mu    sync.Mutex
	asked map[string]int
}

func (d *testDB) open(t *testing.T) *sql.DB {
	db := sql.OpenDB(d)
	t.Cleanup(func() { db.Close() })
	return db
}
func (d *testDB) Connect(context.Context) (driver.Conn, error) { return testConn{d}, nil }
func (d *testDB) Driver() driver.Driver                        { return nil }

type testConn struct{ d *testDB }

func (testConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not used") }
func (testConn) Begin() (driver.Tx, error)           { return nil, errors.New("not used") }
func (testConn) Close() error                        { return nil }
func (c testConn) QueryContext(_ context.Context, q string, _ []driver.NamedValue) (driver.Rows, error) {
	if c.d.fail != "" && strings.Contains(q, c.d.fail) {
		return nil, errors.New("connection refused")
	}
	for part, rows := range c.d.rows {
		if strings.Contains(q, part) {
			c.d.mu.Lock()
			if c.d.asked == nil {
				c.d.asked = map[string]int{}
			}
			c.d.asked[part]++
			c.d.mu.Unlock()
			return &testRows{rows}, nil
		}
	}
	return &testRows{}, nil
}

type testRows struct{ rows [][]driver.Value }

func (r *testRows) Columns() []string {
	if len(r.rows) == 0 {
		return []string{""}
	}
	return make([]string, len(r.rows[0]))
}
func (r *testRows) Close() error { return nil }
func (r *testRows) Next(d []driver.Value) error {
	if len(r.rows) == 0 {
		return io.EOF
	}
	copy(d, r.rows[0])
	r.rows = r.rows[1:]
	return nil
}

// ---------------------------------------------------------------- certificates and tokens

type issuer struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

func newKey() *ecdsa.PrivateKey {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	return k
}

// issue makes a certificate; nil as issuer: it signs itself.
func issue(by *issuer, name string, ca bool, from, to time.Time, more ...pkix.Extension) *issuer {
	n, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	c := &x509.Certificate{SerialNumber: n, Subject: pkix.Name{CommonName: name}, NotBefore: from, NotAfter: to, BasicConstraintsValid: true,
		IsCA: ca, KeyUsage: x509.KeyUsageDigitalSignature, ExtraExtensions: more}
	if ca {
		c.KeyUsage = x509.KeyUsageCertSign
	}
	me := &issuer{key: newKey()}
	parent, key := c, me.key
	if by != nil {
		parent, key = by.cert, by.key
	}
	der, err := x509.CreateCertificate(rand.Reader, c, parent, &me.key.PublicKey, key)
	if err != nil {
		panic(err)
	}
	if me.cert, err = x509.ParseCertificate(der); err != nil {
		panic(err)
	}
	return me
}

func pemOf(list ...*issuer) string {
	var b strings.Builder
	for _, c := range list {
		pem.Encode(&b, &pem.Block{Type: "CERTIFICATE", Bytes: c.cert.Raw})
	}
	return b.String()
}

var tnList = pkix.Extension{Id: oidTNAuthList, Value: []byte{0x30, 0x08, 0xa0, 0x06, 0x16, 0x04, 'T', 'E', 'S', 'T'}}

// token signs any header and payload.
func token(k *ecdsa.PrivateKey, header, claims any) string {
	hj, _ := json.Marshal(header)
	cj, _ := json.Marshal(claims)
	in := b64.EncodeToString(hj) + "." + b64.EncodeToString(cj)
	sum := sha256.Sum256([]byte(in))
	r, s, err := ecdsa.Sign(rand.Reader, k, sum[:])
	if err != nil {
		panic(err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return in + "." + b64.EncodeToString(sig)
}

const (
	callerTN = "12125550123"
	calledTN = "12075550100"
	host     = "https://example.com"
)

// lab is a certificate server of the caller's provider and a switch that checks calls.
type lab struct {
	t    *testing.T
	v    *Verifier
	db   *testDB
	hits atomic.Int32
	mu   sync.Mutex
	page map[string]http.HandlerFunc
	now  time.Time
	ca   *issuer
	mid  *issuer
	leaf *issuer
}

func newLab(t *testing.T) *lab {
	l := &lab{t: t, now: time.Now(), page: map[string]http.HandlerFunc{}}
	from, to := l.now.Add(-24*time.Hour), l.now.Add(30*24*time.Hour)
	l.ca = issue(nil, "Test authority", true, from, to)
	l.mid = issue(l.ca, "Test authority 2", true, from, to)
	l.leaf = issue(l.mid, "SHAKEN TEST", false, from, to, tnList)
	l.serve("/ok.pem", pemOf(l.leaf, l.mid))
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l.hits.Add(1)
		l.mu.Lock()
		h := l.page[r.URL.Path]
		l.mu.Unlock()
		if h == nil {
			http.NotFound(w, r)
			return
		}
		h(w, r)
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	l.db = &testDB{rows: map[string][][]driver.Value{"FROM stir_cas": {{pemOf(l.ca)}}}}
	l.v = &Verifier{DB: l.db.open(t)}
	l.v.net.local = srv.Listener.Addr().String()
	l.v.net.roots = x509.NewCertPool()
	l.v.net.roots.AddCert(srv.Certificate())
	return l
}

func (l *lab) serve(path, body string) {
	l.handle(path, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, body) })
}

func (l *lab) handle(path string, h http.HandlerFunc) {
	l.mu.Lock()
	l.page[path] = h
	l.mu.Unlock()
}

func (l *lab) sign(k *ecdsa.PrivateKey, path string, at time.Time) string {
	l.t.Helper()
	_, id, _, err := Sign(k, host+path, "A", callerTN, calledTN, at)
	if err != nil {
		l.t.Fatal(err)
	}
	return id
}

func (l *lab) check(headers ...string) Report {
	return l.from(callerTN, "", calledTN, headers...)
}

func (l *lab) from(from, asserted, to string, headers ...string) Report {
	return l.v.Check(context.Background(), headers, Call{From: from, Asserted: asserted, To: to, At: l.now})
}

func (l *lab) want(r Report, result, reason, detail string) {
	l.t.Helper()
	if r.Result != result || r.Reason != reason || !strings.Contains(r.Detail, detail) {
		l.t.Errorf("got %+v, want %s, reason %q, detail %q", r, result, reason, detail)
	}
}

// ---------------------------------------------------------------- results

func TestIncomingNone(t *testing.T) {
	l := newLab(t)
	div := token(l.leaf.key, Header{"ES256", "div", "passport", host + "/ok.pem"}, map[string]any{})
	for _, h := range [][]string{nil, {""}, {"hello"}, {div + ";info=<" + host + "/ok.pem>;alg=ES256;ppt=div"}, {div}, {div + `;ppt="rph"`}} {
		l.want(l.check(h...), None, "", "")
	}
	if l.hits.Load() != 0 {
		t.Error("something was downloaded")
	}
}

func TestIncomingPass(t *testing.T) {
	l := newLab(t)
	good := l.sign(l.leaf.key, "/ok.pem", l.now)
	div := token(l.leaf.key, Header{"ES256", "div", "passport", host + "/ok.pem"}, map[string]any{}) + ";ppt=div"
	bare, _, _ := strings.Cut(good, ";")
	for name, h := range map[string][]string{
		"plain": {good}, "after a div": {div, good}, "in one header": {div + ", " + good}, "quoted": {strings.Replace(good, "ppt=shaken", `ppt="shaken"`, 1)},
		"only the token": {bare}, "59 s old": {l.sign(l.leaf.key, "/ok.pem", l.now.Add(-59*time.Second))},
		"address with ; and ,": {l.sign(l.leaf.key, "/ok.pem?a=1;ppt=div,x", l.now)},
	} {
		r := l.check(h...)
		if r.Result != Pass || r.Attest != "A" || r.Detail != "" || !strings.HasPrefix(r.X5U, host+"/ok.pem") {
			t.Errorf("%s: %+v", name, r)
		}
	}
	// the same number written another way
	if r := l.from("+1 (212) 555-0123", "", "2075550100", good); r.Result != Pass || r.Detail != "" {
		t.Error(r)
	}
	if r := l.from("2125550123", "", "18005550100", good); r.Result != Pass || r.Detail != "Signed for a call to "+calledTN {
		t.Error("another destination is only a remark:", r)
	}
	plain := issue(l.ca, "no list", false, l.now.Add(-time.Hour), l.now.Add(time.Hour))
	l.serve("/plain.pem", pemOf(plain))
	l.want(l.check(l.sign(plain.key, "/plain.pem", l.now)), Pass, "", "The certificate has no TNAuthList")
	critical := tnList
	critical.Critical = true
	strict := issue(l.ca, "critical", false, l.now.Add(-time.Hour), l.now.Add(time.Hour), critical)
	l.serve("/strict.pem", pemOf(strict))
	l.want(l.check(l.sign(strict.key, "/strict.pem", l.now)), Pass, "", "")
}

// The number in P-Asserted-Identity is the one that is signed; From is what the phone shows.
func TestIncomingAsserted(t *testing.T) {
	l := newLab(t)
	good := l.sign(l.leaf.key, "/ok.pem", l.now)
	l.want(l.from("8005551234", callerTN, calledTN, good), Pass, "", "P-Asserted-Identity has "+callerTN+", From has 18005551234")
	l.want(l.from("", callerTN, calledTN, good), Pass, "", "From has none")
	l.want(l.from(callerTN, callerTN, calledTN, good), Pass, "", "")
	l.want(l.from(callerTN, "18005551234", calledTN, good), Pass, "", "P-Asserted-Identity has 18005551234") // the number that is shown is signed
	l.want(l.from("8005551234", "12125550199", calledTN, good), Fail, "signed for another caller number", "signed for "+callerTN)
	l.want(l.from("", "12125550199", calledTN, good), Fail, "signed for another caller number", "")
	c := Claims{Attest: "A", Dest: DestTN{[]string{calledTN}}, Iat: l.now.Unix(), Orig: TN{"nobody"}, OrigID: "x"}
	l.want(l.from("", callerTN, calledTN, token(l.leaf.key, Header{"ES256", "shaken", "passport", host + "/ok.pem"}, c)), Fail, "signed for another caller number", "")

	for header, want := range map[string]string{
		`"Acme, Inc." <sip:+12125550123@10.0.0.1:5060;user=phone>`: callerTN, "<tel:+1-212-555-0123>": callerTN, "sip:2125550123@example.com": callerTN,
		"<sip:+12125550123;npdi;rn=12125550000@example.com>": callerTN, "<SIPS:%2B12125550123@example.com>;x=1": callerTN,
		"<sip:acme@example.com>, <tel:+12125550123>": callerTN, "<sip:10.0.0.1>": "", "<sip:user12@example.com>": "", "": "", "<": "", "12125550123": "", "<tel:>": "",
		"<sip:anonymous@anonymous.invalid>": "",
	} {
		if got := AssertedTN(header); got != want {
			t.Errorf("%s: %q, want %q", header, got, want)
		}
	}
}

func TestVerifyByHand(t *testing.T) {
	l := newLab(t)
	good, _ := Parse(l.sign(l.leaf.key, "/ok.pem", l.now))
	bad, _ := Parse(l.sign(newKey(), "/ok.pem", l.now))
	other := issue(nil, "Stranger", true, l.now.Add(-time.Hour), l.now.Add(time.Hour))
	pool := func(c *issuer) *x509.CertPool { p := x509.NewCertPool(); p.AddCert(c.cert); return p }
	chain := []*x509.Certificate{l.leaf.cert, l.mid.cert}
	for _, c := range []struct {
		name  string
		p     *Parsed
		certs []*x509.Certificate
		roots *x509.CertPool
		want  string
	}{
		{"trusted", good, chain, pool(l.ca), Pass}, {"no authorities", good, chain, nil, Unchecked}, {"no certificate", good, nil, pool(l.ca), Unchecked},
		{"another authority", good, chain, pool(other), Fail}, {"the middle one is missing", good, chain[:1], pool(l.ca), Fail},
		{"other key", bad, chain, nil, Fail}, {"signed by a CA", good, []*x509.Certificate{l.ca.cert}, nil, Fail},
	} {
		if got, checks := Verify(c.p, c.certs, l.now, time.Minute, c.roots); got != c.want || (got == Fail) == allOK(checks) {
			t.Errorf("%s: %s %v", c.name, got, checks)
		}
	}
	db := &testDB{rows: map[string][][]driver.Value{"FROM stir_cas": nil, "FROM stir_certs": nil}}
	if p, err := HandRoots(context.Background(), db.open(t)); p != nil || err != nil {
		t.Error(p, err)
	}
	db.rows["FROM stir_cas"], db.rows["FROM stir_certs"] = [][]driver.Value{{pemOf(l.ca)}}, [][]driver.Value{{pemOf(other)}}
	if p, err := HandRoots(context.Background(), db.open(t)); err != nil || !p.Equal(func() *x509.CertPool { p := pool(l.ca); p.AddCert(other.cert); return p }()) {
		t.Error("the trusted ones and the switch's own:", err)
	}
	db.fail = "FROM stir_certs"
	if _, err := HandRoots(context.Background(), db.open(t)); err == nil {
		t.Error("a database error is hidden")
	}
}

func TestIncomingFail(t *testing.T) {
	l := newLab(t)
	h := Header{"ES256", "shaken", "passport", host + "/ok.pem"}
	c := Claims{Attest: "A", Dest: DestTN{[]string{calledTN}}, Iat: l.now.Unix(), Orig: TN{callerTN}, OrigID: "x"}
	with := func(f func(h *Header, c *Claims)) string {
		h, c := h, c
		f(&h, &c)
		return token(l.leaf.key, h, c) + ";ppt=shaken"
	}
	day := 24 * time.Hour
	cert := func(path string, by *issuer, ca bool, from, to time.Duration) string {
		x := issue(by, path, ca, l.now.Add(from), l.now.Add(to), tnList)
		l.serve(path, pemOf(x, l.mid))
		return l.sign(x.key, path, l.now)
	}
	noDownload := []struct{ name, id, reason string }{
		{"malformed", "abc.def;ppt=shaken", "malformed token"},
		{"not base64", "a!.b!.c!;info=<https://example.com/x>;ppt=shaken", "malformed token"},
		{"short form", "..c2ln;info=<https://example.com/x>;ppt=shaken", "malformed token"},
		{"wrong alg", with(func(h *Header, _ *Claims) { h.Alg = "none" }), "wrong algorithm"},
		{"wrong typ", with(func(h *Header, _ *Claims) { h.Typ = "jwt" }), "wrong token type"},
		{"ppt inside differs", with(func(h *Header, _ *Claims) { h.Ppt = "div" }), "wrong token type"},
		{"no attest", with(func(_ *Header, c *Claims) { c.Attest = "Z" }), "malformed token"},
		{"no address", with(func(h *Header, _ *Claims) { h.X5u = "" }), "malformed token"},
		{"other info", with(func(*Header, *Claims) {}) + ";info=<https://example.net/x>", "two different certificate addresses"},
		{"old", l.sign(l.leaf.key, "/ok.pem", l.now.Add(-62*time.Second)), "not signed within the last 60 seconds"},
		{"from the future", l.sign(l.leaf.key, "/ok.pem", l.now.Add(62*time.Second)), "not signed within the last 60 seconds"},
		{"other caller", with(func(_ *Header, c *Claims) { c.Orig.TN = "12125550199" }), "signed for another caller number"},
	}
	for _, x := range noDownload {
		if r := l.check(x.id); r.Result != Fail || r.Reason != x.reason || r.Detail == "" {
			t.Errorf("%s: %+v", x.name, r)
		}
	}
	if l.hits.Load() != 0 {
		t.Error("a token that is wrong anyway made the switch download something")
	}
	stranger := issue(nil, "Stranger", true, l.now.Add(-day), l.now.Add(day))
	good := l.sign(l.leaf.key, "/ok.pem", l.now)
	part := strings.SplitN(good, ".", 3)
	changed := with(func(_ *Header, c *Claims) { c.OrigID = "changed" })
	for _, x := range []struct{ name, id, reason string }{
		{"other key", l.sign(newKey(), "/ok.pem", l.now), "the signature is wrong"},
		{"changed payload", part[0] + "." + strings.SplitN(changed, ".", 3)[1] + "." + part[2], "the signature is wrong"},
		{"cut signature", strings.Replace(good, part[2], "AAAA;ppt=shaken", 1), "the signature is wrong"},
		{"expired", cert("/old.pem", l.mid, false, -2*day, -day), "the certificate has expired or is not valid yet"},
		{"not yet valid", cert("/new.pem", l.mid, false, day, 2*day), "the certificate has expired or is not valid yet"},
		{"CA", cert("/ca.pem", l.ca, true, -day, day), "signed with a CA certificate"},
		{"unknown authority", cert("/stranger.pem", stranger, false, -day, day), "the signer is not trusted"},
	} {
		if r := l.check(x.id); r.Result != Fail || r.Reason != x.reason || r.Detail == "" {
			t.Errorf("%s: %+v", x.name, r)
		}
	}
	// without the certificate in between the chain does not close
	l.serve("/alone.pem", pemOf(l.leaf))
	l.want(l.check(l.sign(l.leaf.key, "/alone.pem", l.now)), Fail, "the signer is not trusted", checkChain)
	// a wrong signature stays wrong when the call hides its number
	if r := l.from("", "", calledTN, l.sign(newKey(), "/ok.pem", l.now)); r.Result != Fail {
		t.Error(r)
	}
}

func TestIncomingUnchecked(t *testing.T) {
	l := newLab(t)
	good := l.sign(l.leaf.key, "/ok.pem", l.now)
	l.want(l.from("anonymous", "", calledTN, good), Unchecked, "", "no caller number")

	l.db.rows["FROM stir_cas"] = nil
	l.want(l.check(good), Pass, "", "") // still known
	l.v.Invalidate()
	l.want(l.check(good), Unchecked, "", "The signature is right, but no trusted authorities are set, so the signer is unknown")
	expired := issue(nil, "gone", true, l.now.Add(-48*time.Hour), l.now.Add(-24*time.Hour))
	l.db.rows["FROM stir_cas"] = [][]driver.Value{{pemOf(expired)}, {"no certificate"}}
	l.v.Invalidate()
	l.want(l.check(good), Unchecked, "", "no trusted authorities are set")
	l.db.fail = "FROM stir_cas"
	l.v.Invalidate()
	l.want(l.check(good), Unchecked, "", "could not be read from the database")
	l.db.fail, l.db.rows["FROM stir_cas"] = "", [][]driver.Value{{pemOf(l.ca)}}
	l.want(l.check(good), Pass, "", "")
	l.db.mu.Lock()
	asked := l.db.asked["FROM stir_cas"]
	l.db.mu.Unlock()
	if l.check(good); l.db.asked["FROM stir_cas"] != asked {
		t.Error("the authorities are read for every call")
	}

	for path, why := range map[string]string{
		"/missing.pem": "HTTP 404", "/text.pem": "not a certificate", "/key.pem": "not a certificate", "/big.pem": "larger than 32 KB",
		"/moved.pem": "HTTP 302", "/drop.pem": "EOF",
	} {
		l.serve("/text.pem", "<html>")
		l.serve("/key.pem", "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n")
		l.serve("/big.pem", pemOf(l.leaf)+strings.Repeat("\n", fetchBodyMax))
		l.handle("/moved.pem", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/ok.pem", http.StatusFound) })
		l.handle("/drop.pem", func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
		before := l.hits.Load()
		l.want(l.check(l.sign(l.leaf.key, path, l.now)), Unchecked, "", why)
		if n := l.hits.Load() - before; n != 1 {
			t.Errorf("%s: %d requests", path, n)
		}
	}
	l.v.net.roots = x509.NewCertPool() // the web server's own certificate is not trusted
	l.want(l.check(l.sign(l.leaf.key, "/tls.pem", l.now)), Unchecked, "", "certificate signed by unknown authority")
}

func TestIncomingSlowServer(t *testing.T) {
	t.Parallel()
	l := newLab(t)
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	wait := func(r *http.Request) {
		select {
		case <-stop:
		case <-r.Context().Done():
		}
	}
	l.handle("/slow.pem", func(_ http.ResponseWriter, r *http.Request) { wait(r) })
	l.handle("/drip.pem", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "-----BEGIN")
		w.(http.Flusher).Flush()
		wait(r)
	})
	for _, path := range []string{"/slow.pem", "/drip.pem"} {
		start := time.Now()
		l.want(l.check(l.sign(l.leaf.key, path, l.now)), Unchecked, "", "it took too long")
		if d := time.Since(start); d < fetchTime || d > fetchTime+400*time.Millisecond {
			t.Errorf("%s took %v", path, d)
		}
		start = time.Now()
		l.want(l.check(l.sign(l.leaf.key, path, l.now)), Unchecked, "", "it took too long")
		if d := time.Since(start); d > time.Second {
			t.Errorf("%s: the next call waited %v", path, d)
		}
	}
}

// ---------------------------------------------------------------- downloads

func TestFetchCache(t *testing.T) {
	l := newLab(t)
	f, now := &l.v.net, l.now
	f.now = func() time.Time { return now }
	get := func(path string, after time.Duration, wantHits int32) {
		t.Helper()
		now = now.Add(after)
		before := l.hits.Load()
		f.get(context.Background(), host+path, false)
		if n := l.hits.Load() - before; n != wantHits {
			t.Errorf("%s: %d downloads, want %d", path, n, wantHits)
		}
	}
	get("/ok.pem", 0, 1)
	get("/ok.pem", 59*time.Minute, 0)
	get("/ok.pem", 2*time.Minute, 1)
	get("/none.pem", 0, 1)
	get("/none.pem", 59*time.Second, 0)
	get("/none.pem", 2*time.Second, 1)
	short := issue(l.ca, "short", false, l.now, now.Add(10*time.Minute))
	l.serve("/short.pem", pemOf(short))
	get("/short.pem", 0, 1)
	get("/short.pem", 9*time.Minute, 0)
	get("/short.pem", 2*time.Minute, 1) // it has ended: asked again, and then once a minute
	get("/short.pem", 50*time.Second, 0)
	get("/short.pem", 11*time.Second, 1)

	// the dates count again on each call, also when the certificate comes from memory
	soon := issue(l.ca, "soon", false, l.now.Add(-time.Hour), l.now.Add(30*time.Second), tnList)
	l.serve("/soon.pem", pemOf(soon))
	l.want(l.check(l.sign(soon.key, "/soon.pem", l.now)), Pass, "", "")
	l.now = l.now.Add(40 * time.Second)
	l.want(l.check(l.sign(soon.key, "/soon.pem", l.now)), Fail, "the certificate has expired or is not valid yet", "")

	f.get(context.Background(), host+"/ok.pem", false)
	for i := 0; i < cacheMax+20; i++ {
		f.store(fmt.Sprint("bad", i), &flight{answer: answer{err: errors.New("x")}})
	}
	if len(f.cache) != cacheMax {
		t.Errorf("%d addresses kept", len(f.cache))
	}
	get("/ok.pem", 0, 0) // failures make room first
}

// Files made to be large in memory must not fill it: the service may use 200 MB in all.
func TestFetchCacheMemory(t *testing.T) {
	l := newLab(t)
	pad := func(name string, n int) *issuer {
		var ids []asn1.ObjectIdentifier
		for i := 0; i < n; i++ {
			ids = append(ids, asn1.ObjectIdentifier{1, 2, i % 100})
		}
		v, _ := asn1.Marshal(ids)
		return issue(nil, name, true, l.now.Add(-time.Hour), l.now.Add(time.Hour), pkix.Extension{Id: asn1.ObjectIdentifier{2, 5, 29, 37}, Value: v})
	}
	l.serve("/huge", pemOf(pad("huge", 4000)))
	if _, _, err := l.v.net.get(context.Background(), host+"/huge", false); err == nil || !strings.Contains(err.Error(), "larger than 8 KB") {
		t.Error("a huge certificate:", err)
	}
	l.want(l.check(l.sign(l.leaf.key, "/ok.pem", l.now)), Pass, "", "")
	big := pad("big", 1200)
	list := []*issuer{big, l.leaf, big, big, big}
	body := pemOf(list...)
	if len(body) > fetchBodyMax || len(body) < fetchBodyMax*3/4 {
		t.Fatalf("a file of %d bytes tests nothing", len(body))
	}
	l.serve("/big", body)
	heap := func() int64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}
	f, before := &l.v.net, heap()
	for i := 0; i < 300; i++ {
		c, _, err := f.get(context.Background(), fmt.Sprintf("%s/big?%d", host, i), false)
		if err != nil || len(c) != 4 { // the signer and three authorities
			t.Fatal(len(c), err)
		}
	}
	if grown := heap() - before; grown > 2*cacheBytes {
		t.Errorf("%d MB more in use", grown>>20)
	}
	sum := 0
	for k, a := range f.cache {
		sum += a.size(k)
	}
	if sum != f.bytes || sum > cacheBytes || sum < cacheBytes*3/4 {
		t.Errorf("%d bytes kept, %d counted", sum, f.bytes)
	}
	// a signer that is known stays
	hits := l.hits.Load()
	l.want(l.check(l.sign(l.leaf.key, "/ok.pem", l.now)), Pass, "", "")
	if l.hits.Load() != hits {
		t.Error("strangers pushed a known signer out")
	}
}

// A signer gets a new certificate at the same address while the old one is still kept here.
func TestFetchRenewed(t *testing.T) {
	l := newLab(t)
	f, now := &l.v.net, l.now
	f.now = func() time.Time { return now }
	old := l.sign(l.leaf.key, "/ok.pem", l.now)
	l.want(l.check(old), Pass, "", "")
	next := issue(l.mid, "SHAKEN TEST", false, l.now.Add(-time.Hour), l.now.Add(24*time.Hour), tnList)
	l.serve("/ok.pem", pemOf(next, l.mid))
	now = now.Add(10 * time.Minute)
	hits := l.hits.Load()
	l.want(l.check(l.sign(next.key, "/ok.pem", l.now)), Pass, "", "")
	l.want(l.check(l.sign(next.key, "/ok.pem", l.now)), Pass, "", "")
	for i := 0; i < 3; i++ { // wrong with the newest one too: asked once a minute
		l.want(l.check(old), Fail, "the signature is wrong", "")
	}
	if n := l.hits.Load() - hits; n != 1 {
		t.Errorf("%d downloads", n)
	}

	// the server is down: the copy may be out of date, so nobody can say that the signature is wrong
	l.handle("/ok.pem", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) })
	now = now.Add(2 * time.Minute)
	hits = l.hits.Load()
	l.want(l.check(old), Unchecked, "", "HTTP 500")
	l.want(l.check(old), Unchecked, "", "HTTP 500")
	l.want(l.check(l.sign(next.key, "/ok.pem", l.now)), Pass, "", "") // the copy still proves what is right
	if n := l.hits.Load() - hits; n != 1 {
		t.Errorf("%d downloads from a server that is down", n)
	}
	now = now.Add(cacheGood)
	l.want(l.check(l.sign(next.key, "/ok.pem", l.now)), Unchecked, "", "HTTP 500")
}

func TestKeepFor(t *testing.T) {
	for control, want := range map[string]time.Duration{"": time.Hour, "public, max-age=300": 5 * time.Minute, "MAX-AGE=86400": time.Hour, "max-age=0": 0,
		"no-cache": 0, "private, no-store": 0, "max-age=x": time.Hour, "max-age=-5": time.Hour, `max-age="60"`: time.Minute} {
		if got := keepFor(control); got != want {
			t.Errorf("%q: %v, want %v", control, got, want)
		}
	}
	l := newLab(t)
	f, now := &l.v.net, l.now
	f.now = func() time.Time { return now }
	l.handle("/short.pem", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "max-age=300")
		io.WriteString(w, pemOf(l.leaf))
	})
	for _, after := range []time.Duration{0, 4 * time.Minute, 2 * time.Minute} {
		now = now.Add(after)
		f.get(context.Background(), host+"/short.pem", false)
	}
	if l.hits.Load() != 2 {
		t.Errorf("%d downloads", l.hits.Load())
	}
}

// A web server that sends without end is cut off, also before the page starts.
func TestFetchReadsLittle(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	go func() {
		for {
			if _, err := b.Write(make([]byte, 1000)); err != nil {
				return
			}
		}
	}()
	n, err := io.Copy(io.Discard, &shortConn{a, 5500})
	if n != 5500 || err == nil {
		t.Errorf("%d bytes, %v", n, err)
	}
}

func TestFetchAtOnce(t *testing.T) {
	l := newLab(t)
	open := make(chan struct{})
	l.handle("/wait.pem", func(w http.ResponseWriter, _ *http.Request) { <-open; io.WriteString(w, pemOf(l.leaf, l.mid)) })
	var wg sync.WaitGroup
	var good atomic.Int32
	ask := func(url string) {
		wg.Go(func() {
			if c, _, err := l.v.net.get(context.Background(), url, false); err == nil && len(c) == 2 {
				good.Add(1)
			}
		})
	}
	flying := func(n int) {
		t.Helper()
		for i := 0; i < 200; i++ {
			l.v.net.mu.Lock()
			have := len(l.v.net.flying)
			l.v.net.mu.Unlock()
			if have == n {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("never %d downloads at once", n)
	}
	for i := 0; i < 30; i++ {
		ask(host + "/wait.pem") // thirty calls, one download
	}
	flying(1)
	for i := 1; i < fetchAtOnce; i++ {
		ask(fmt.Sprintf("%s/wait.pem?%d", host, i))
	}
	flying(fetchAtOnce)
	if _, _, err := l.v.net.get(context.Background(), host+"/wait.pem?more", false); err == nil || !strings.Contains(err.Error(), "too many") {
		t.Error("one more download was started:", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := l.v.net.get(ctx, host+"/wait.pem", false); err == nil {
		t.Error("a caller that gave up got an answer")
	}
	close(open)
	wg.Wait()
	if good.Load() != 30+fetchAtOnce-1 || l.hits.Load() != fetchAtOnce {
		t.Errorf("%d answers from %d downloads", good.Load(), l.hits.Load())
	}
	if _, _, err := l.v.net.get(context.Background(), host+"/wait.pem?more", false); err != nil {
		t.Error("the refusal was kept:", err)
	}
}

func TestCheckURL(t *testing.T) {
	for _, u := range []string{"https://cr.example.com/a.pem", "https://CR.example.com:443/a", "https://a-b.example.xn--p1ai:8443/x?y=1#z"} {
		if _, err := checkURL(u); err != nil {
			t.Errorf("%s: %v", u, err)
		}
	}
	for _, u := range []string{"", "http://example.com/a", "ftp://example.com/a", "file:///etc/passwd", "https:example.com", "//example.com/a", "https:///a",
		"https://example.com:80/a", "https://example.com:22/a", "https://example.com:/a", "https://user@example.com/a", "https://user:pw@example.com/a",
		"https://127.0.0.1/a", "https://8.8.8.8/a", "https://[::1]/a", "https://[2606:4700::1111]:443/a", "https://2130706433/a", "https://0x7f.1/a", "https://127.1/a",
		"https://10.0.0x1/a", "https://localhost/a", "https://example.com./a", "https://exam ple.com/a", "https://example.com\\@10.0.0.1/a", "https://例.example/a",
		"https://example.com/" + strings.Repeat("a", 500)} {
		if _, err := checkURL(u); err == nil {
			t.Errorf("%s is allowed", u)
		}
	}
}

func TestPublicOnly(t *testing.T) {
	for _, a := range []string{"127.0.0.1", "127.255.0.9", "0.0.0.0", "0.1.2.3", "10.1.2.3", "172.16.0.1", "172.31.255.255", "192.168.1.1", "169.254.169.254",
		"100.64.0.1", "100.127.255.255", "224.0.0.1", "239.1.1.1", "255.255.255.255", "240.0.0.1", "198.18.0.1", "198.19.255.255", "192.0.2.1", "198.51.100.7", "203.0.113.9",
		"192.0.0.8", "192.88.99.1", "::", "::1", "::ffff:127.0.0.1", "::ffff:8.8.8.8", "::8.8.8.8", "fe80::1", "fc00::1", "fd12:3456::1", "ff02::1", "2001:db8::1",
		"3fff::1", "64:ff9b::7f00:1", "64:ff9b:1::1", "2002:7f00:1::1", "2001::1", "2001:0:53aa:64c::1", "100::1"} {
		ap := netip.AddrPortFrom(netip.MustParseAddr(a), 443)
		if publicOnly("tcp4", ap.String(), nil) == nil || publicOnly("tcp6", ap.String(), nil) == nil {
			t.Errorf("%s is allowed", a)
		}
	}
	for _, a := range []string{"8.8.8.8:443", "1.1.1.1:8443", "172.32.0.1:443", "100.128.0.1:443", "[2606:4700::1111]:443", "[2a01:4f8::1]:443"} {
		if err := publicOnly("tcp4", a, nil); err != nil {
			t.Errorf("%s: %v", a, err)
		}
	}
	if publicOnly("tcp6", "[2606:4700::1%eth0]:443", nil) == nil || publicOnly("unix", "/run/x", nil) == nil || publicOnly("tcp4", "example.com:443", nil) == nil {
		t.Error("something that is not an address is allowed")
	}
}

// A name that points inside is refused where the connection is made, whatever the name server says.
func TestFetchNameThatPointsInside(t *testing.T) {
	dns, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer dns.Close()
	var asked atomic.Int32
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := dns.ReadFrom(buf)
			if err != nil {
				return
			}
			asked.Add(1)
			q := buf[12:n] // the question: name, type, class
			end := 0
			for q[end] != 0 {
				end += int(q[end]) + 1
			}
			q = q[:end+5]
			out := binary.BigEndian.AppendUint16(nil, binary.BigEndian.Uint16(buf))
			out = append(out, 0x81, 0x80, 0, 1, 0, 1, 0, 0, 0, 0)
			out = append(append(out, q...), 0xc0, 12)
			out = append(out, q[end+1:]...)
			ip := netip.MustParseAddr("127.0.0.1").AsSlice()
			if q[end+2] == 28 {
				ip = netip.MustParseAddr("::1").AsSlice()
			}
			out = append(append(out, 0, 0, 0, 0, 0, byte(len(ip))), ip...)
			dns.WriteTo(out, from)
		}
	}()
	f := &fetcher{resolver: &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp4", dns.LocalAddr().String())
	}}}
	_, _, err = f.get(context.Background(), "https://inside.example.com:8443/x.pem", false)
	if err == nil || !strings.Contains(err.Error(), "not a public one") || asked.Load() == 0 {
		t.Fatalf("%v after %d questions", err, asked.Load())
	}
}

// ---------------------------------------------------------------- signing levels of a plan

func TestSignerPlanLevels(t *testing.T) {
	KeyDir, masterKey = t.TempDir(), nil
	kp, _ := GenerateKey()
	sealed, err := Seal(kp)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	db := &testDB{rows: map[string][][]driver.Value{
		"FROM settings":    {{"stir_enabled", "1"}},
		"FROM stir_keys":   {{int64(1), sealed, "fp"}},
		"FROM stir_certs":  {{int64(2), host + "/ok.pem", now.Add(time.Hour)}},
		"FROM stir_trunks": {{int64(1)}},
	}}
	s := &Signer{DB: db.open(t)}
	for _, c := range []struct{ level, max, min, want string }{ // want: the level signed, or -the level left out
		{"A", "none", "C", "A"}, {"B", "none", "C", "B"}, {"C", "none", "C", "C"},
		{"A", "none", "B", "A"}, {"B", "none", "B", "B"}, {"C", "none", "B", "-C"},
		{"A", "none", "A", "A"}, {"B", "none", "A", "-B"}, {"C", "none", "A", "-C"},
		{"A", "B", "B", "B"}, {"A", "B", "A", "-B"}, {"A", "C", "B", "-C"}, {"A", "C", "C", "C"},
		{"C", "", "", "C"},
	} {
		db.rows["FROM stir_tns"] = [][]driver.Value{{int64(7), c.level, nil}}
		d := s.ForCallPlan(context.Background(), 1, 7, PlanRule{Max: c.max, Min: c.min}, callerTN, calledTN, now)
		got, note := d.Attest, ""
		if !d.Sign {
			got, note = "-"+d.Attest, "level "+d.Attest+" is below the plan's level "+c.min
		}
		if got != c.want || d.Note != note || (d.Identity != "") != d.Sign {
			t.Errorf("%+v: %s %q", c, got, d.Note)
		}
	}
}
