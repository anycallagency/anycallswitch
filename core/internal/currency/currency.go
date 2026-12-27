// Package currency is the switch's own currency (Settings > General > Currency). Amounts are never converted,
// with one exception: Any Call's prices are in US dollars, so they pass FromUSD on their way in.
package currency

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"anycall-switch/internal/money"
)

// Default is the currency of a switch whose admin has not chosen one.
const Default = "USD"

// Codes are the currencies an admin can choose.
var Codes = strings.Fields(`AED AFN ALL AMD ANG AOA ARS AUD AWG AZN BAM BBD BDT BGN BHD BIF BMD BND BOB BRL BSD BTN BWP BYN BZD CAD CDF CHF CLP CNY
	COP CRC CUP CVE CZK DJF DKK DOP DZD EGP ERN ETB EUR FJD FKP GBP GEL GHS GIP GMD GNF GTQ GYD HKD HNL HTG HUF IDR ILS INR IQD IRR ISK JMD JOD JPY
	KES KGS KHR KMF KPW KRW KWD KYD KZT LAK LBP LKR LRD LSL LYD MAD MDL MGA MKD MMK MNT MOP MRU MUR MVR MWK MXN MYR MZN NAD NGN NIO NOK NPR NZD OMR
	PAB PEN PGK PHP PKR PLN PYG QAR RON RSD RUB RWF SAR SBD SCR SDG SEK SGD SHP SLE SOS SRD SSP STN SVC SYP SZL THB TJS TMT TND TOP TRY TTD TWD TZS
	UAH UGX USD UYU UZS VES VND VUV WST XAF XCD XCG XOF XPF YER ZAR ZMW ZWG`)

var known = func() map[string]bool {
	m := map[string]bool{}
	for _, c := range Codes {
		m[c] = true
	}
	return m
}()

// Known says whether code is one an admin can choose.
func Known(code string) bool { return known[code] }

type setting struct {
	code string
	rate float64 // how much one US dollar is in code
}

var current atomic.Pointer[setting]

func now() setting {
	if s := current.Load(); s != nil {
		return *s
	}
	return setting{Default, 1}
}

// Load reads the two settings. Anything unusable leaves US dollars at 1.
func Load(set map[string]string) {
	code := strings.ToUpper(strings.TrimSpace(set["currency"]))
	rate, err := ParseRate(set["usd_rate"])
	if !Known(code) || code == Default || err != nil {
		code, rate = Default, 1
	}
	if n := now(); current.Load() == nil || n.code != code || n.rate != rate {
		current.Store(&setting{code, rate})
	}
}

// ParseRate reads "how much is one US dollar", for example 0.92 or 84.5.
func ParseRate(v string) (float64, error) {
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil || !(f >= 0.01 && f <= 1_000_000) {
		return 0, fmt.Errorf("the rate must be a number from 0.01 to 1000000")
	}
	return f, nil
}

// Limit is a sanity limit written in US dollars, as an amount of the switch's currency: 1000 dollars are 26 million
// VND. It is never below the plain number, and never more than an amount column holds.
func Limit(usd int64) money.Micro {
	return money.Micro(math.Min(math.Ceil(float64(usd)*math.Max(1, Rate())), 9_999_999_999)) * 1_000_000
}

// Changing is held while the two settings and the copy here change, so a reader of the table cannot put the old
// currency back.
var Changing sync.Mutex

// Code is the switch's currency.
func Code() string { return now().code }

// Rate is how much one US dollar is in that currency: 1 for US dollars.
func Rate() float64 { return now().rate }

// FromUSD turns a US dollar price of Any Call into the switch's currency.
func FromUSD(m money.Micro) money.Micro {
	r := now().rate
	if r == 1 {
		return m
	}
	return money.Micro(math.Round(float64(m) * r))
}

// Text writes an amount for a message: "$12.50", "12.50 EUR".
func Text(m money.Micro, code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	s := m.String()
	if i := strings.IndexByte(s, '.'); i < 0 {
		s += ".00"
	} else if len(s) > i+3 {
		s = s[:i+3]
	} else {
		s += strings.Repeat("0", i+3-len(s))
	}
	if code == "" || code == Default {
		return "$" + s
	}
	return s + " " + code
}

// Exact is Text with every decimal the switch keeps.
func Exact(m money.Micro, code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" || code == Default {
		return "$" + m.String()
	}
	return m.String() + " " + code
}

// zero and three list the currencies whose smallest unit is not a hundredth, as Stripe counts them.
var (
	zero  = " BIF CLP DJF GNF JPY KMF KRW MGA PYG RWF VND VUV XAF XOF XPF "
	three = " BHD JOD KWD OMR TND "
	whole = " ISK UGX " // written with hundredths that must be 00
)

// StripeUnits is an amount in the units Stripe wants, rounded to what the currency can hold.
func StripeUnits(m money.Micro, code string) int64 {
	in := func(l string) bool { return len(code) == 3 && strings.Contains(l, " "+code+" ") }
	round := func(step int64) int64 { return (int64(m) + step/2) / step }
	switch {
	case in(zero):
		return round(1_000_000)
	case in(whole):
		return round(1_000_000) * 100
	case in(three):
		return round(10_000) * 10
	}
	return round(10_000)
}

// PayPalAmount is an amount as PayPal wants it: whole numbers for the currencies it takes without decimals.
func PayPalAmount(m money.Micro, code string) string {
	if strings.Contains(" HUF JPY TWD ", " "+code+" ") {
		return strconv.FormatInt((int64(m)+500_000)/1_000_000, 10)
	}
	c := (int64(m) + 5_000) / 10_000
	return fmt.Sprintf("%d.%02d", c/100, c%100)
}
