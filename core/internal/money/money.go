// Package money keeps amounts as whole millionths of a currency unit,
// so billing never suffers float rounding.
package money

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Micro is an amount in millionths (1.000000 = 1_000_000).
type Micro int64

// Parse reads a decimal string such as "12.5", "-0.000125" or "3".
func Parse(s string) (Micro, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty amount")
	}
	neg := false
	if s[0] == '-' || s[0] == '+' {
		neg = s[0] == '-'
		s = s[1:]
	}
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if len(frac) > 6 {
		// round half up on the 7th digit, drop the rest
		up := frac[6] >= '5'
		frac = frac[:6]
		if !isDigits(frac) {
			return 0, fmt.Errorf("bad amount %q", s)
		}
		f, _ := strconv.ParseInt(frac, 10, 64)
		if up {
			f++
		}
		frac = fmt.Sprintf("%06d", f)
		if len(frac) > 6 { // 999999 + 1
			w, err := strconv.ParseInt(whole, 10, 64)
			if err != nil {
				return 0, fmt.Errorf("bad amount %q", s)
			}
			whole = strconv.FormatInt(w+1, 10)
			frac = "000000"
		}
	}
	frac += strings.Repeat("0", 6-len(frac))
	if !isDigits(whole) || !isDigits(frac) {
		return 0, fmt.Errorf("bad amount %q", s)
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w > math.MaxInt64/1_000_000-1 {
		return 0, fmt.Errorf("amount out of range")
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	v := Micro(w*1_000_000 + f)
	if neg {
		v = -v
	}
	return v, nil
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// FromFloat converts a JSON number. Only for input from people, never for sums.
func FromFloat(f float64) Micro { return Micro(math.Round(f * 1e6)) }

// String prints six decimals: "-1.250000".
func (m Micro) String() string {
	sign := ""
	v := int64(m)
	if v < 0 {
		sign = "-"
		v = -v
	}
	return fmt.Sprintf("%s%d.%06d", sign, v/1_000_000, v%1_000_000)
}
