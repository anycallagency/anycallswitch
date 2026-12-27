package stir

import (
	"context"
	"crypto/ecdsa"
	"database/sql"
	"errors"
	"sync"
	"time"
)

// Profile is the live signing material: the live key and the active signing certificate.
type Profile struct {
	Key     *ecdsa.PrivateKey
	KeyID   int64
	CertID  int64
	X5U     string
	SPKI    string
	NotAft  time.Time
	Unknown string // attestation for numbers not registered to the caller: B or C
	Enabled bool
	USOnly  bool
}

// Signer caches the profile for a short time so the call path does not hit the database every call.
type Signer struct {
	DB  *sql.DB
	TTL time.Duration

	mu     sync.Mutex
	cached *Profile
	err    error
	at     time.Time
}

// Invalidate drops the cache after a key, certificate or setting changes.
func (s *Signer) Invalidate() {
	s.mu.Lock()
	s.at = time.Time{}
	s.mu.Unlock()
}

// Load reads the profile from the database (no cache).
func Load(ctx context.Context, db *sql.DB) (*Profile, error) {
	p := &Profile{Unknown: "B", USOnly: true}
	rows, err := db.QueryContext(ctx, `SELECT k, v FROM settings WHERE k IN ('stir_enabled','stir_unknown_attest','stir_us_only')`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k, v string
		rows.Scan(&k, &v)
		switch k {
		case "stir_enabled":
			p.Enabled = v == "1"
		case "stir_unknown_attest":
			if v == "C" {
				p.Unknown = "C"
			}
		case "stir_us_only":
			p.USOnly = v != "0"
		}
	}
	rows.Close()
	var sealed []byte
	err = db.QueryRowContext(ctx, `SELECT id, enc_key, spki_fp FROM stir_keys WHERE status='live' ORDER BY id DESC LIMIT 1`).Scan(&p.KeyID, &sealed, &p.SPKI)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNoKey
	}
	if err != nil {
		return nil, err
	}
	plain, err := Open(sealed)
	if err != nil {
		return p, errors.New("the live key cannot be decrypted (master key changed?)")
	}
	if p.Key, err = ParseKey(plain); err != nil {
		return p, err
	}
	var na sql.NullTime
	err = db.QueryRowContext(ctx, `SELECT id, x5u_url, not_after FROM stir_certs WHERE role='signing' AND status='active' ORDER BY id DESC LIMIT 1`).Scan(&p.CertID, &p.X5U, &na)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNoCert
	}
	if err != nil {
		return nil, err
	}
	p.NotAft = na.Time
	return p, nil
}

var (
	ErrNoKey  = errors.New("no live signing key")
	ErrNoCert = errors.New("no active signing certificate")
)

// Profile returns the cached profile.
func (s *Signer) Profile(ctx context.Context) (*Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ttl := s.TTL
	if ttl == 0 {
		ttl = 30 * time.Second
	}
	if !s.at.IsZero() && time.Since(s.at) < ttl {
		return s.cached, s.err
	}
	s.cached, s.err = Load(ctx, s.DB)
	s.at = time.Now()
	return s.cached, s.err
}

// Notes for attempts that are not signed and not worth a log line.
const (
	NoteOff   = "signing is switched off"
	NoteTrunk = "trunk does not sign"
)

// Decision is the outcome for one outbound attempt.
type Decision struct {
	Sign     bool
	Identity string
	Attest   string
	CertID   int64
	Orig     string
	Dest     string
	Note     string
}

// NotePlan: the call's rate plan has signing switched off.
const NotePlan = "the rate plan does not sign"

// PlanRule is a rate plan's STIR/SHAKEN setting: Off stops signing for the plan's calls;
// Max ("A", "B" or "C") is the best attestation the plan's calls may carry; Min ("A" or "B") is the
// lowest level that is signed, anything else signs every level.
type PlanRule struct {
	Off bool
	Max string
	Min string
}

// ForCall decides whether and how to sign one outbound attempt.
func (s *Signer) ForCall(ctx context.Context, carrierID, custID int64, cli, dst string, now time.Time) Decision {
	return s.ForCallPlan(ctx, carrierID, custID, PlanRule{}, cli, dst, now)
}

// ForCallPlan is ForCall with the call's rate plan setting applied.
func (s *Signer) ForCallPlan(ctx context.Context, carrierID, custID int64, plan PlanRule, cli, dst string, now time.Time) Decision {
	d := Decision{Orig: NormalizeTN(cli), Dest: NormalizeTN(dst)}
	p, err := s.Profile(ctx)
	if p == nil || !p.Enabled {
		d.Note = NoteOff
		return d
	}
	var on int
	if err := s.DB.QueryRowContext(ctx, `SELECT sign FROM stir_trunks WHERE carrier_id=?`, carrierID).Scan(&on); err != nil || on != 1 {
		d.Note = NoteTrunk
		return d
	}
	if err != nil {
		d.Note = err.Error()
		return d
	}
	if plan.Off {
		d.Note = NotePlan
		return d
	}
	if !p.NotAft.IsZero() && now.After(p.NotAft) {
		d.Note = "certificate expired"
		return d
	}
	if p.USOnly && (len(d.Orig) != 11 || d.Orig[0] != '1' || len(d.Dest) != 11 || d.Dest[0] != '1') {
		d.Note = "not a North American call"
		return d
	}
	if d.Orig == "" || d.Dest == "" {
		d.Note = "no caller number"
		return d
	}
	var owner sql.NullInt64
	var level string
	var certOverride sql.NullInt64
	x5u, certID := p.X5U, p.CertID
	err = s.DB.QueryRowContext(ctx, `SELECT t.customer_id, t.attest, t.cert_id FROM stir_tns t WHERE t.tn=?`, d.Orig).Scan(&owner, &level, &certOverride)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		d.Note = err.Error()
		return d
	}
	if errors.Is(err, sql.ErrNoRows) {
		level = ""
	}
	d.Attest = Attest(custID != 0, owner.Int64, level, custID, p.Unknown)
	if (plan.Max == "B" || plan.Max == "C") && d.Attest < plan.Max { // "A" < "B" < "C": the plan caps it
		d.Attest = plan.Max
	}
	if (plan.Min == "A" || plan.Min == "B") && d.Attest > plan.Min {
		d.Note = "level " + d.Attest + " is below the plan's level " + plan.Min
		return d
	}
	if d.Attest == "A" && certOverride.Valid { // a number may announce its own certificate
		var u string
		var spki string
		if s.DB.QueryRowContext(ctx, `SELECT x5u_url, spki_fp FROM stir_certs WHERE id=? AND status<>'retired'`, certOverride.Int64).Scan(&u, &spki) == nil && u != "" && spki == p.SPKI {
			x5u, certID = u, certOverride.Int64
		}
	}
	_, ident, _, err := Sign(p.Key, x5u, d.Attest, d.Orig, d.Dest, now)
	if err != nil {
		d.Note = err.Error()
		return d
	}
	d.Sign, d.Identity, d.CertID = true, ident, certID
	return d
}
