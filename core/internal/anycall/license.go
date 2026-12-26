package anycall

// Licence: an Any Call Switch takes calls only while a valid Any Call API key is connected.
// Any Call sees each switch's address and check-in log in its portal.
//
// Every 5 minutes the switch checks in at Any Call (POST /switch/checkin) with its key, install id,
// version and counts (calls, minutes, load — never call records, numbers or names). The answer decides:
//   200          active
//   401          the key is wrong or revoked: calls stop at once
//   403          Any Call blocked this switch: calls stop at once
//   no answer    (network, 5xx, 429) calls go on for GraceHours after the last good check, then stop
// The check-in address is fixed in the code: the anycall_api_url setting (used for SMS/eSIM tests)
// does not move it.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	licenseURL   = "https://anycallagency.org/api/customer/v1/switch/checkin"
	CheckEvery   = 5 * time.Minute
	GraceHours   = 6
	licenseSetKV = "anycall_license"
)

// License is how the switch stands with Any Call.
type License struct {
	Active    bool       `json:"active"`
	Reason    string     `json:"reason,omitempty"` // why calls are refused, shown to the admin
	Account   string     `json:"account,omitempty"`
	LastOK    *time.Time `json:"last_ok,omitempty"`
	LastCheck *time.Time `json:"last_check,omitempty"`
	LastError string     `json:"last_error,omitempty"` // the latest failed check, while still in grace
	InstallID string     `json:"install_id,omitempty"`
}

var (
	licMu   sync.RWMutex
	lic     = License{Reason: "Checking the Any Call API key…"}
	licWake = make(chan struct{}, 1)
	events  []string // reported at the next check-in
)

// Allowed says whether the switch may take a call now, and if not, why.
func Allowed() (bool, string) {
	licMu.RLock()
	defer licMu.RUnlock()
	return lic.Active, lic.Reason
}

// CurrentLicense is the state for the panel.
func CurrentLicense() License {
	licMu.RLock()
	defer licMu.RUnlock()
	return lic
}

// RecheckLicense asks for a check now (after the key is saved or removed).
func RecheckLicense() {
	select {
	case licWake <- struct{}{}:
	default:
	}
}

// LogEvent adds a short line to the switch's log at Any Call.
func LogEvent(s string) {
	licMu.Lock()
	if len(events) < 20 {
		events = append(events, s)
	}
	licMu.Unlock()
}

func setLicense(db *sql.DB, l License) {
	licMu.Lock()
	was := lic.Active
	lic = l
	licMu.Unlock()
	b, _ := json.Marshal(l)
	db.Exec(`INSERT INTO settings (k, v) VALUES (?, ?) ON DUPLICATE KEY UPDATE v=VALUES(v)`, licenseSetKV, string(b))
	if was != l.Active {
		if l.Active {
			LogEvent("Calls allowed")
		} else {
			LogEvent("Calls stopped: " + l.Reason)
		}
	}
}

// Stats are the counts sent with a check-in.
type Stats map[string]float64

// RunLicense checks in at start and every CheckEvery until ctx ends. stats is called for the counts.
func RunLicense(ctx context.Context, db *sql.DB, version string, stats func(context.Context) Stats) {
	// a restart inside the grace keeps calls going until the first check answers
	var raw string
	db.QueryRowContext(ctx, `SELECT v FROM settings WHERE k=?`, licenseSetKV).Scan(&raw)
	var saved License
	if json.Unmarshal([]byte(raw), &saved) == nil && saved.LastOK != nil && time.Since(*saved.LastOK) < GraceHours*time.Hour {
		saved.Active, saved.Reason = true, ""
		licMu.Lock()
		lic = saved
		licMu.Unlock()
	}
	LogEvent("Switch started, version " + version)
	t := time.NewTicker(CheckEvery)
	defer t.Stop()
	for {
		checkOnce(ctx, db, version, stats)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-licWake:
		}
	}
}

func checkOnce(ctx context.Context, db *sql.DB, version string, stats func(context.Context) Stats) {
	var key string
	db.QueryRowContext(ctx, `SELECT v FROM settings WHERE k='anycall_api_key'`).Scan(&key)
	key = strings.TrimSpace(key)
	prev := CurrentLicense()
	n := now()
	id := installID(ctx, db)
	if key == "" {
		setLicense(db, License{Reason: "No Any Call API key is connected. Add one in Settings → Default provider.", LastCheck: n, InstallID: id})
		return
	}
	licMu.Lock()
	ev := events
	events = nil
	licMu.Unlock()
	host, _ := os.Hostname()
	body := map[string]any{"install_id": id, "version": version, "hostname": host, "events": ev, "news_read": newsRead(ctx, db)}
	if stats != nil {
		sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		body["stats"] = stats(sctx)
		cancel()
	}
	c := New(licenseURL[:strings.LastIndex(licenseURL, "/switch/")], key)
	c.Gap = 0
	var out struct {
		Status  string      `json:"status"`
		Account string      `json:"account"`
		News    *[]NewsItem `json:"news"`    // nil when Any Call sent no news field at all
		SIPIPs  *[]string   `json:"sip_ips"` // where Any Call's calls to numbers bought here come from
	}
	err := c.Call(ctx, http.MethodPost, "/switch/checkin", body, &out)
	if err == nil {
		setLicense(db, License{Active: true, Account: out.Account, LastOK: n, LastCheck: n, InstallID: id})
		if out.News != nil {
			storeNews(ctx, db, *out.News, true)
		}
		if out.SIPIPs != nil {
			SetProviderIPs(ctx, db, *out.SIPIPs)
		}
		return
	}
	var e *APIError
	// only a JSON refusal from the API itself counts: a proxy or firewall page (HTML 403) is "no answer"
	if errors.As(err, &e) && ((e.Status == 401 && e.Code != "BAD_REPLY") || e.Code == "SWITCH_BLOCKED") {
		why := "Any Call refused the API key: " + e.Error()
		if e.Code == "SWITCH_BLOCKED" {
			why = e.Error()
		}
		setLicense(db, License{Reason: why, LastOK: prev.LastOK, LastCheck: n, InstallID: id})
		return
	}
	// no answer: keep going inside the grace
	if prev.LastOK != nil && time.Since(*prev.LastOK) < GraceHours*time.Hour {
		licMu.Lock()
		events = append(ev, events...) // send them next time
		licMu.Unlock()
		l := prev
		l.Active, l.Reason, l.LastCheck, l.LastError, l.InstallID = true, "", n, "Could not reach Any Call: "+err.Error(), id
		setLicense(db, l)
		return
	}
	setLicense(db, License{Reason: "Could not reach Any Call to check the API key for " + strconv.Itoa(GraceHours) +
		" hours: " + err.Error(), LastOK: prev.LastOK, LastCheck: n, LastError: err.Error(), InstallID: id})
}
