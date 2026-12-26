package agi

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

var reRecName = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// DefaultRecordingDir is used until the API has written the real one into the settings.
const DefaultRecordingDir = "/var/lib/anycall-switch/recordings"

// recordCall starts MixMonitor before the call is dialled when recording is on,
// globally or for this customer (a per-customer override wins), and notes the file.
// Only the bridged audio is kept (option b), so unanswered attempts leave no sound.
func (e *Engine) recordCall(ctx context.Context, s *session, acc account, uniqueid string) {
	if e.DB == nil || uniqueid == "" {
		return
	}
	enabled, dir := "0", ""
	rows, err := e.DB.QueryContext(ctx, `SELECT k, v FROM settings WHERE k IN ('recording_enabled','recording_dir')`)
	if err != nil {
		return
	}
	for rows.Next() {
		var k, v string
		rows.Scan(&k, &v)
		if k == "recording_enabled" {
			enabled = v
		} else {
			dir = v
		}
	}
	rows.Close()
	on := enabled == "1"
	var mode string
	if acc.custID > 0 && e.DB.QueryRowContext(ctx, `SELECT mode FROM recording_overrides WHERE customer_id=?`, acc.custID).Scan(&mode) == nil {
		on = mode == "on"
	}
	if !on {
		return
	}
	if dir == "" {
		dir = DefaultRecordingDir
	}
	name := reRecName.ReplaceAllString(uniqueid, "_")
	if len(name) > 60 {
		name = name[:60]
	}
	rel := time.Now().UTC().Format("2006/01/02") + "/" + name + ".wav"
	full := filepath.Join(dir, rel)
	os.MkdirAll(filepath.Dir(full), 0o770) // MixMonitor also creates it when Asterisk runs elsewhere
	if r, err := s.exec(10*time.Second, "MixMonitor", full+",b"); err != nil || r.Code != 200 {
		return
	}
	trim := func(v string, n int) string {
		if len(v) > n {
			return v[:n]
		}
		return v
	}
	var cust, sip any
	if acc.custID > 0 {
		cust = acc.custID
	}
	if acc.sipID > 0 {
		sip = acc.sipID
	}
	e.DB.ExecContext(ctx, `INSERT IGNORE INTO recordings (uniqueid, customer_id, sip_account_id, src, dst, file) VALUES (?,?,?,?,?,?)`,
		trim(uniqueid, 64), cust, sip, trim(s.env["agi_callerid"], 40), trim(s.env["agi_extension"], 40), rel)
}
