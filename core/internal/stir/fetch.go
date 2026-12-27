package stir

import (
	"bytes"
	"context"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// The certificate of an incoming call is at an address the caller chose. This downloads it without letting a
// stranger reach anything that is not public, or keep this program busy.

const (
	fetchTime    = 2 * time.Second
	fetchURLMax  = 500
	fetchBodyMax = 32 << 10
	fetchReadMax = 96 << 10 // of one connection, with the web server's own certificates
	fetchCertMax = 8 << 10  // of one certificate; a real one takes about 1 KB
	fetchCAs     = 4        // kept besides the signer's
	fetchAtOnce  = 20
	cacheMax     = 500
	cacheBytes   = 5 << 20
	cacheGood    = time.Hour
	cacheBad     = time.Minute
)

// fetcher downloads certificates and remembers the answers. The zero value is ready.
type fetcher struct {
	mu     sync.Mutex
	cache  map[string]answer
	bytes  int // held by cache
	flying map[string]*flight

	// for tests only
	local    string // dialled instead of the address in the URL
	roots    *x509.CertPool
	resolver *net.Resolver
	now      func() time.Time
}

// answer holds certificates as they came: read into Go's form, one can take ten times the memory.
type answer struct {
	certs  [][]byte // the signer's first
	err    error
	until  time.Time
	asked  time.Time // the last download
	missed error     // why the last download failed, when certs are older than it
	proven bool      // a trusted authority vouches for the signer
}

func (a answer) size(key string) int {
	n := 500 + len(key) // the entry itself and a short error
	for _, c := range a.certs {
		n += len(c)
	}
	return n
}

// flight is a download that others may wait for.
type flight struct {
	answer
	keep time.Duration // how long the server allows, at most cacheGood
	end  time.Time     // of the signer's certificate
	done chan struct{}
}

func (f *fetcher) clock() time.Time {
	if f.now != nil {
		return f.now()
	}
	return time.Now()
}

// get returns the certificates at an address, from memory or from there. old: they come from memory, so what
// is wrong with them may be our copy; again asks for a newer one, at most once a minute for each address.
func (f *fetcher) get(ctx context.Context, raw string, again bool) (certs []*x509.Certificate, old bool, err error) {
	u, err := checkURL(raw)
	if err != nil {
		return nil, false, err
	}
	key := u.String()
	f.mu.Lock()
	if a, ok := f.cache[key]; ok && f.clock().Before(a.until) && (!again || f.clock().Sub(a.asked) < cacheBad) {
		f.mu.Unlock()
		if again && a.missed != nil {
			return nil, false, a.missed
		}
		return a.read(!again)
	}
	fl := f.flying[key]
	if fl == nil {
		if len(f.flying) >= fetchAtOnce {
			f.mu.Unlock()
			return nil, false, errors.New("too many downloads at once")
		}
		if f.flying == nil {
			f.flying, f.cache = map[string]*flight{}, map[string]answer{}
		}
		fl = &flight{done: make(chan struct{})}
		f.flying[key] = fl
		go f.run(key, fl) // on its own time: others may wait for it when this call is gone
	}
	f.mu.Unlock()
	select {
	case <-fl.done:
		return fl.read(false)
	case <-ctx.Done():
		return nil, false, errors.New("it took too long")
	}
}

func (a answer) read(old bool) ([]*x509.Certificate, bool, error) {
	if a.err != nil {
		return nil, old, a.err
	}
	out := make([]*x509.Certificate, len(a.certs))
	for i, der := range a.certs {
		c, err := parseCert(der)
		if err != nil {
			return nil, old, err
		}
		out[i] = c
	}
	return out, old, nil
}

// trust marks an address whose signer is known: it is the last to leave a full cache.
func (f *fetcher) trust(raw string) {
	u, err := checkURL(raw)
	if err != nil {
		return
	}
	f.mu.Lock()
	if a, ok := f.cache[u.String()]; ok && a.err == nil {
		a.proven = true
		f.cache[u.String()] = a
	}
	f.mu.Unlock()
}

func (f *fetcher) run(key string, fl *flight) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("stir: certificate download: panic: %v", r)
			fl.certs, fl.err = nil, errors.New("internal error")
		}
		f.mu.Lock()
		f.store(key, fl)
		delete(f.flying, key)
		f.mu.Unlock()
		close(fl.done)
	}()
	f.download(key, fl)
}

// store remembers an answer. Caller holds f.mu.
func (f *fetcher) store(key string, fl *flight) {
	now := f.clock()
	a, had := f.cache[key]
	switch {
	case fl.err != nil && had && a.err == nil && now.Before(a.until): // the older copy may still be right
		a.asked, a.missed = now, fl.err
	default:
		good := now.Add(fl.keep)
		if fl.end.Before(good) {
			good = fl.end
		}
		proven := a.proven && fl.err == nil && a.err == nil && bytes.Equal(a.certs[0], fl.certs[0])
		a = fl.answer
		a.proven = proven
		a.asked, a.until = now, now.Add(cacheBad)
		if a.err == nil && good.After(a.until) { // an expired one is asked for again after a minute, like a failure
			a.until = good
		}
	}
	f.drop(key)
	for len(f.cache) >= cacheMax || len(f.cache) > 0 && f.bytes+a.size(key) > cacheBytes {
		first := ""
		for k, x := range f.cache { // signers nobody vouches for go first, then the one that ends first
			if y := f.cache[first]; first == "" || !x.proven && y.proven || x.proven == y.proven && x.until.Before(y.until) {
				first = k
			}
		}
		f.drop(first)
	}
	f.cache[key] = a
	f.bytes += a.size(key)
}

func (f *fetcher) drop(key string) {
	if a, ok := f.cache[key]; ok {
		f.bytes -= a.size(key)
		delete(f.cache, key)
	}
}

// shortConn ends a connection that sends more than a certificate needs.
type shortConn struct {
	net.Conn
	left int
}

func (c *shortConn) Read(b []byte) (int, error) {
	if c.left <= 0 {
		return 0, errors.New("the answer is too large")
	}
	n, err := c.Conn.Read(b[:min(len(b), c.left)])
	c.left -= n
	return n, err
}

func (f *fetcher) download(addr string, fl *flight) {
	body, keep, err := f.load(addr)
	if err == nil {
		fl.certs, fl.end, err = pick(body)
	}
	fl.keep, fl.err = keep, err
}

// load gets the file, and how long the server lets us keep it.
func (f *fetcher) load(addr string) (body []byte, keep time.Duration, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), fetchTime)
	defer cancel()
	names := f.resolver
	if names == nil {
		names = &net.Resolver{PreferGo: true} // the system's own keeps a thread busy long after the time is over
	}
	dial := (&net.Dialer{Control: publicOnly, Resolver: names}).DialContext
	if f.local != "" {
		dial = func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, f.local)
		}
	}
	short := func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := dial(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return &shortConn{c, fetchReadMax}, nil
	}
	client := http.Client{
		Transport: &http.Transport{ // no proxy, not even one from the environment
			DialContext: short, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: f.roots},
			DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 16 << 10,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/pem-certificate-chain, */*;q=0.5")
	req.Header.Set("User-Agent", "shaken-verifier")
	res, err := client.Do(req)
	if err != nil {
		return nil, 0, whyNot(ctx, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("the server answered HTTP %d", res.StatusCode)
	}
	body, err = io.ReadAll(io.LimitReader(res.Body, fetchBodyMax+1))
	if err != nil {
		return nil, 0, whyNot(ctx, err)
	}
	if len(body) > fetchBodyMax {
		return nil, 0, errors.New("the file is larger than 32 KB")
	}
	return body, keepFor(res.Header.Get("Cache-Control")), nil
}

// keepFor is how long a copy may be used: an hour, or less when the server says so.
func keepFor(control string) time.Duration {
	for _, d := range strings.Split(strings.ToLower(control), ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(d), "=")
		switch k {
		case "no-store", "no-cache":
			return 0
		case "max-age":
			if n, err := strconv.Atoi(strings.Trim(v, `"`)); err == nil && n >= 0 && n < int(cacheGood/time.Second) {
				return time.Duration(n) * time.Second
			}
		}
	}
	return cacheGood
}

// pick takes the signer's certificate and the authorities after it out of a file. The rest is not needed.
func pick(body []byte) (certs [][]byte, end time.Time, err error) {
	for {
		var b *pem.Block
		b, body = pem.Decode(body)
		if b == nil {
			break
		}
		if b.Type != "CERTIFICATE" {
			continue
		}
		if len(b.Bytes) > fetchCertMax {
			return nil, end, errors.New("the certificate is larger than 8 KB")
		}
		c, err := parseCert(b.Bytes)
		if err != nil {
			return nil, end, errors.New("the file is not a certificate")
		}
		switch {
		case len(certs) == 0:
			end = c.NotAfter
		case !c.IsCA || len(certs) > fetchCAs:
			continue
		}
		certs = append(certs, bytes.Clone(b.Bytes))
	}
	if len(certs) == 0 {
		return nil, end, errors.New("the file is not a certificate")
	}
	return certs, end, nil
}

// whyNot shortens a network error: without the address, which is kept next to it. Only the text stays, as an
// error about the web server's certificate holds that certificate.
func whyNot(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return errors.New("it took too long")
	}
	var u *url.Error
	if errors.As(err, &u) {
		err = u.Err
	}
	text := []rune(err.Error())
	return errors.New(string(text[:min(len(text), 200)]))
}

// between are the certificates of a download that may link the signer to an authority. Keys of a size that
// only costs time to check are left out.
func between(certs []*x509.Certificate) *x509.CertPool {
	pool := x509.NewCertPool()
	n := 0
	for _, c := range certs[1:] {
		if k, ok := c.PublicKey.(*rsa.PublicKey); ok && k.N.BitLen() > 4096 {
			continue
		}
		if n++; c.IsCA && n <= 10 {
			pool.AddCert(c)
		}
	}
	return pool
}

// a name with at least two parts; the last one cannot be read as a number, so 127.1 and 10.0x1 are no names
var reHost = regexp.MustCompile(`^([a-z0-9_]([a-z0-9_-]*[a-z0-9_])?\.)+[a-z]([a-z0-9-]*[a-z0-9])?$`)

// checkURL says whether an address in a token may be asked at all.
func checkURL(raw string) (*url.URL, error) {
	if len(raw) > fetchURLMax {
		return nil, errors.New("the address is too long")
	}
	u, err := url.Parse(raw)
	switch {
	case err != nil || u.Opaque != "":
		return nil, errors.New("the address is not valid")
	case u.Scheme != "https":
		return nil, errors.New("the address does not start with https://")
	case u.User != nil:
		return nil, errors.New("the address holds a user name")
	case u.Port() != "443" && u.Port() != "8443" && u.Host != u.Hostname():
		return nil, errors.New("only the ports 443 and 8443 are allowed")
	case len(u.Host) > 253 || !reHost.MatchString(strings.ToLower(u.Hostname())):
		return nil, errors.New("the address has no server name")
	}
	u.Fragment, u.RawFragment = "", ""
	return u, nil
}

// publicOnly runs right before each connection, on the address the name turned out to have.
func publicOnly(network, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || (network != "tcp4" && network != "tcp6") || !isPublic(ap.Addr()) {
		return errors.New("the address is not a public one")
	}
	return nil
}

var notPublic = prefixes(
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
	"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24",
	"203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
	// inside 2000::/3: special uses with Teredo, documentation, 6to4
	"2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20",
)

var publicV6 = netip.MustParsePrefix("2000::/3")

func prefixes(list ...string) (out []netip.Prefix) {
	for _, p := range list {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}

// isPublic: in IPv6 everything outside 2000::/3 is loopback, private, link-local, multicast, NAT64, an
// IPv4 address in disguise or not given out.
func isPublic(a netip.Addr) bool {
	if !a.IsValid() || a.Zone() != "" || a.Is6() && !publicV6.Contains(a) {
		return false
	}
	return !slices.ContainsFunc(notPublic, func(p netip.Prefix) bool { return p.Contains(a) })
}
