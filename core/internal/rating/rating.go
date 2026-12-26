// Package rating holds the call maths: number clean-up, prefix matching,
// billable seconds, charges and how long a balance can pay for.
package rating

import (
	"strings"

	"anycall-switch/internal/money"
)

// Rate is one priced prefix. RatePerMin and ConnectFee are per call money.
type Rate struct {
	Prefix      string
	Description string
	RatePerMin  money.Micro
	ConnectFee  money.Micro
	Increment   int // billing step in seconds, e.g. 1, 6, 60
	MinSeconds  int // first billed block, e.g. 0, 30, 60
	FreeSeconds int // calls this short or shorter are not charged
}

// MaxPrefixLen bounds prefix lookups.
const MaxPrefixLen = 20

// Normalize keeps digits only and drops an international "00" or "+".
func Normalize(dst string) string {
	var b strings.Builder
	for _, c := range dst {
		if c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	s := b.String()
	if strings.HasPrefix(s, "00") {
		s = s[2:]
	}
	return s
}

// Prefixes lists every prefix of num, longest first, for an IN (...) lookup.
func Prefixes(num string) []string {
	n := len(num)
	if n > MaxPrefixLen {
		n = MaxPrefixLen
	}
	out := make([]string, 0, n)
	for i := n; i >= 1; i-- {
		out = append(out, num[:i])
	}
	return out
}

// Billable turns real talk time into billed seconds.
func Billable(billsec, minSeconds, increment int) int {
	if billsec <= 0 {
		return 0
	}
	b := billsec
	if b < minSeconds {
		b = minSeconds
	}
	if increment > 1 {
		b = (b + increment - 1) / increment * increment
	}
	return b
}

// Charge is what a call of billsec seconds costs. Unanswered calls cost nothing.
func Charge(r Rate, billsec int) money.Micro {
	if billsec <= 0 || (r.FreeSeconds > 0 && billsec <= r.FreeSeconds) {
		return 0
	}
	b := Billable(billsec, r.MinSeconds, r.Increment)
	if b == 0 {
		return 0
	}
	perMin := int64(r.RatePerMin)
	talk := (int64(b)*perMin + 59) / 60 // round up to the next millionth
	return r.ConnectFee + money.Micro(talk)
}

// MaxSeconds is the longest call that available money can pay for,
// never more than capSeconds. 0 means the caller cannot afford the first block.
func MaxSeconds(r Rate, available money.Micro, capSeconds int) int {
	if available <= 0 {
		return 0
	}
	if r.RatePerMin <= 0 {
		if available < r.ConnectFee {
			return 0
		}
		return capSeconds
	}
	left := int64(available - r.ConnectFee)
	if left <= 0 {
		return 0
	}
	secs := left * 60 / int64(r.RatePerMin)
	if r.Increment > 1 {
		secs = secs / int64(r.Increment) * int64(r.Increment)
	}
	if secs < int64(r.MinSeconds) || secs <= 0 {
		return 0
	}
	if secs > int64(capSeconds) {
		return capSeconds
	}
	return int(secs)
}
