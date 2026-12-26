package api

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// GET /api/carriers-live: each trunk's registration and far-end state, read
// from Asterisk on every call (nothing stored), like the Any Call trunk page.

type trunkLive struct {
	Registration string  `json:"registration"`        // Registered, Rejected, Unregistered, ... ; "" = does not register
	RegDetail    string  `json:"registration_detail"` // e.g. "exp. 3542s"
	FarEnd       string  `json:"far_end"`             // Avail, Unavail, NonQual, Unknown; "" = no contact
	RTTms        float64 `json:"rtt_ms"`              // 0 when not measured
}

func (a *API) carriersLive(w http.ResponseWriter, r *http.Request) {
	if !a.AMI.Connected() {
		ok(w, map[string]any{"available": false, "trunks": map[string]trunkLive{}})
		return
	}
	c, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	regs, err1 := a.AMI.Command(c, "pjsip show registrations")
	cons, err2 := a.AMI.Command(c, "pjsip show contacts")
	if err1 != nil && err2 != nil {
		ok(w, map[string]any{"available": false, "trunks": map[string]trunkLive{}})
		return
	}
	ok(w, map[string]any{"available": true, "trunks": parseTrunkLive(regs, cons)})
}

var (
	reCarrierReg     = regexp.MustCompile(`^\s*(carrier-\d+)/\S+\s+\S+\s+(\S+)(?:\s+\(([^)]*)\))?`)
	reCarrierContact = regexp.MustCompile(`^\s*Contact:\s+(carrier-\d+)/\S+\s+\S+\s+(\S+)\s+(\S+)`)
)

// parseTrunkLive reads "pjsip show registrations" and "pjsip show contacts"
// output into carrier id ("12") -> state.
func parseTrunkLive(regs, contacts string) map[string]trunkLive {
	out := map[string]trunkLive{}
	id := func(s string) string { return strings.TrimPrefix(s, "carrier-") }
	for _, ln := range strings.Split(regs, "\n") {
		if m := reCarrierReg.FindStringSubmatch(ln); m != nil {
			t := out[id(m[1])]
			t.Registration, t.RegDetail = m[2], m[3]
			out[id(m[1])] = t
		}
	}
	for _, ln := range strings.Split(contacts, "\n") {
		if m := reCarrierContact.FindStringSubmatch(ln); m != nil {
			t := out[id(m[1])]
			// A trunk with several contacts shows its best one.
			if t.FarEnd == "" || (t.FarEnd != "Avail" && m[2] == "Avail") {
				t.FarEnd = m[2]
				if v, err := strconv.ParseFloat(m[3], 64); err == nil && v == v {
					t.RTTms = v
				} else {
					t.RTTms = 0
				}
			}
			out[id(m[1])] = t
		}
	}
	return out
}
