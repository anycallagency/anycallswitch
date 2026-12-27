package lerg

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/currency"
	"anycall-switch/internal/money"
)

// Kinds of import.
const (
	KindRates         = "rates"
	KindNPANXX        = "npanxx"
	KindProviderRates = "provider_rates"
	KindSurcharges    = "surcharges"
	KindLERG          = "lerg"
)

// Col is a field an import file can fill.
type Col struct {
	Name     string   `json:"name"`
	Label    string   `json:"label"`
	Required bool     `json:"required"`
	Aliases  []string `json:"-"`
}

// Columns lists, per kind, what a file can carry, in the order used when a file has no header.
var Columns = map[string][]Col{
	KindRates: {
		{Name: "prefix", Label: "Prefix", Required: true, Aliases: []string{"prefix", "code", "dialcode", "dialcodes", "destinationcode", "matchprefix", "areaprefix"}},
		{Name: "description", Label: "Destination", Aliases: []string{"description", "destination", "desc", "country", "name", "destinationname"}},
		{Name: "rate", Label: "Sell rate", Required: true, Aliases: []string{"rate", "price", "sell", "sellrate", "rateperminute", "perminute", "ratemin", "permin"}},
		{Name: "rate_inter", Label: "Interstate rate", Aliases: []string{"inter", "interstate", "interrate", "interstaterate"}},
		{Name: "rate_intra", Label: "Intrastate rate", Aliases: []string{"intra", "intrastate", "intrarate", "intrastaterate"}},
		{Name: "rate_indet", Label: "Indeterminate rate", Aliases: []string{"indeterminate", "indet", "ij", "indeterminaterate", "unknownrate"}},
		{Name: "connect_fee", Label: "Connection fee", Aliases: []string{"connectfee", "connectionfee", "connect", "setupfee", "connfee"}},
		{Name: "increment", Label: "Increment (seconds)", Aliases: []string{"increment", "billingincrement", "step", "interval", "billingstep", "nextinterval"}},
		{Name: "min_seconds", Label: "Initial block (seconds)", Aliases: []string{"minseconds", "initialblock", "minimum", "initial", "firstinterval", "min", "initialincrement"}},
	},
	KindNPANXX: {
		{Name: "npa", Label: "NPA", Aliases: []string{"npa", "areacode"}},
		{Name: "nxx", Label: "NXX", Aliases: []string{"nxx", "exchange", "cocode"}},
		{Name: "npanxx", Label: "NPA-NXX (6 digits)", Aliases: []string{"npanxx", "npanxxcode", "code", "prefix", "dialcode"}},
		{Name: "description", Label: "Destination", Aliases: []string{"description", "destination", "desc", "ratecenter", "name"}},
		{Name: "rate_inter", Label: "Interstate rate", Required: true, Aliases: []string{"inter", "interstate", "interrate", "interstaterate", "rate", "price"}},
		{Name: "rate_intra", Label: "Intrastate rate", Aliases: []string{"intra", "intrastate", "intrarate", "intrastaterate"}},
		{Name: "rate_indet", Label: "Indeterminate rate", Aliases: []string{"indeterminate", "indet", "ij", "indeterminaterate"}},
		{Name: "connect_fee", Label: "Connection fee", Aliases: []string{"connectfee", "connectionfee", "connect", "setupfee"}},
		{Name: "increment", Label: "Increment (seconds)", Aliases: []string{"increment", "billingincrement", "step", "interval"}},
		{Name: "min_seconds", Label: "Initial block (seconds)", Aliases: []string{"minseconds", "initialblock", "minimum", "initial", "min"}},
	},
	KindProviderRates: {
		{Name: "prefix", Label: "Prefix", Required: true, Aliases: []string{"prefix", "code", "dialcode", "dialcodes", "destinationcode"}},
		{Name: "description", Label: "Destination", Aliases: []string{"description", "destination", "desc", "country", "name"}},
		{Name: "rate", Label: "Buy rate", Required: true, Aliases: []string{"rate", "price", "buy", "buyrate", "cost", "rateperminute", "perminute"}},
		{Name: "increment", Label: "Increment (seconds)", Aliases: []string{"increment", "billingincrement", "step", "interval"}},
		{Name: "min_seconds", Label: "Initial block (seconds)", Aliases: []string{"minseconds", "initialblock", "minimum", "initial", "min"}},
	},
	KindSurcharges: {
		{Name: "name", Label: "Rule name", Required: true, Aliases: []string{"name", "rule", "rulename", "description"}},
		{Name: "amount", Label: "Amount", Required: true, Aliases: []string{"amount", "surcharge", "value", "rate", "price"}},
		{Name: "kind", Label: "Type", Aliases: []string{"type", "kind", "surchargetype"}},
		{Name: "mode", Label: "Mode", Aliases: []string{"mode"}},
		{Name: "priority", Label: "Priority", Aliases: []string{"priority"}},
		{Name: "origin_cc", Label: "Origin country code", Aliases: []string{"origincode", "origin", "origincountrycode", "origincc", "origincountry"}},
		{Name: "dest_cc", Label: "Destination country code", Aliases: []string{"destinationcountrycode", "destcc", "destcode", "destinationcc"}},
		{Name: "dest_prefix", Label: "Destination prefix", Aliases: []string{"destinationprefix", "destprefix", "prefix"}},
		{Name: "npa", Label: "NPA", Aliases: []string{"npa"}},
		{Name: "nxx", Label: "NXX", Aliases: []string{"nxx"}},
		{Name: "jurisdiction", Label: "Jurisdiction", Aliases: []string{"jurisdiction", "jur"}},
		{Name: "billing_type", Label: "Billing type", Aliases: []string{"billingtype", "method", "billingmethod"}},
		{Name: "effective_from", Label: "Effective from", Aliases: []string{"effectivefrom", "from", "start", "effective", "effectivedate"}},
		{Name: "effective_to", Label: "Effective to", Aliases: []string{"effectiveto", "to", "until", "end", "enddate"}},
	},
	KindLERG: {
		{Name: "npa", Label: "NPA", Aliases: []string{"npa", "areacode"}},
		{Name: "nxx", Label: "NXX", Aliases: []string{"nxx", "exchange", "cocode"}},
		{Name: "npanxx", Label: "NPA-NXX (6 digits)", Aliases: []string{"npanxx", "npanxxcode"}},
		{Name: "state", Label: "State", Required: true, Aliases: []string{"state", "st", "province", "region"}},
		{Name: "country", Label: "Country", Aliases: []string{"country", "countrycode", "iso", "iso2"}},
		{Name: "ocn", Label: "OCN", Aliases: []string{"ocn", "operatingcompanynumber"}},
		{Name: "company", Label: "Company", Aliases: []string{"company", "ocnname", "carrier", "operator", "companyname"}},
		{Name: "rate_center", Label: "Rate centre", Aliases: []string{"ratecenter", "ratecentre", "rc", "rcname", "ratecentername"}},
		{Name: "lata", Label: "LATA", Aliases: []string{"lata"}},
		{Name: "kind", Label: "Type", Aliases: []string{"type", "kind", "exchangetype", "switchtype", "ocntype"}},
		{Name: "eff_from", Label: "From", Aliases: []string{"from", "effectivefrom", "effective", "effectivedate", "startdate"}},
		{Name: "eff_to", Label: "To", Aliases: []string{"to", "effectiveto", "until", "enddate", "expires"}},
	},
}

// Options are the choices the operator made on the import screen.
type Options struct {
	Map        map[string]int `json:"map"`        // field -> column index
	Header     []string       `json:"header"`     // the file's header, if it had one
	HasHeader  bool           `json:"has_header"` //
	StripCC    string         `json:"strip_cc"`   // removed from a combined NPA-NXX code, e.g. "1"
	Increment  int            `json:"increment"`  // used when the file has no increment column
	MinSeconds int            `json:"min_seconds"`
	ConnectFee string         `json:"connect_fee"`
	Country    string         `json:"country"` // LERG: used when the file has no country column
	Currency   string         `json:"currency"`
	// OnReject is the rejection policy: "skip" (import the valid rows, keep the rest under Rejected Rows) or
	// "abort" (nothing is written while any row is rejected).
	OnReject string `json:"on_reject,omitempty"`
	// EffectiveFrom / EffectiveTo date the prefix and NPA-NXX rates an import writes ("" = now / no end).
	EffectiveFrom string `json:"effective_from,omitempty"`
	EffectiveTo   string `json:"effective_to,omitempty"`
	// VersionID is the surcharge version a surcharge import writes into (made when the import is staged).
	VersionID int64 `json:"version_id,omitempty"`
	// CheckAll validates every row in a preview instead of the first 5000 (used by the abort policy).
	CheckAll bool `json:"-"`
}

func norm(h string) string {
	var b strings.Builder
	for _, c := range strings.ToLower(h) {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// Detect maps a header row to fields. ok is false when the row does not look like a header.
func Detect(kind string, header []string) (map[string]int, bool) {
	cols := Columns[kind]
	m := map[string]int{}
	used := map[int]bool{}
	// exact alias matches in field order, so "prefix" goes to the first field that claims it
	for _, c := range cols {
		for i, h := range header {
			if used[i] {
				continue
			}
			n := norm(h)
			for _, a := range c.Aliases {
				if n == a {
					m[c.Name] = i
					used[i] = true
					break
				}
			}
			if _, ok := m[c.Name]; ok {
				break
			}
		}
	}
	return m, len(m) > 0
}

// Positional is the mapping used for a file without a header.
func Positional(kind string, width int) map[string]int {
	m := map[string]int{}
	i := 0
	for _, c := range Columns[kind] {
		if c.Name == "npanxx" || (kind == KindNPANXX && (c.Name == "npa" || c.Name == "nxx")) {
			continue
		}
		if i >= width {
			break
		}
		m[c.Name] = i
		i++
	}
	if kind == KindNPANXX && width > 0 {
		m = map[string]int{"npanxx": 0}
		rest := []string{"description", "rate_inter", "rate_intra", "rate_indet", "connect_fee", "increment", "min_seconds"}
		for j, n := range rest {
			if j+1 < width {
				m[n] = j + 1
			}
		}
	}
	return m
}

// Reject is why a row was not written.
type Reject struct {
	Code   string `json:"code"`
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

func rej(code, field, reason string, a ...any) *Reject {
	return &Reject{Code: code, Field: field, Reason: fmt.Sprintf(reason, a...)}
}

var (
	reDigits = regexp.MustCompile(`^[0-9]+$`)
	reState  = regexp.MustCompile(`^[A-Z]{2}$`)
)

// Row is one validated row: column -> value as written to the database.
type Row map[string]string

// Validate turns a file record into a row for the kind's table.
func Validate(kind string, o Options, rec []string) (Row, *Reject) {
	get := func(name string) string {
		i, ok := o.Map[name]
		if !ok || i < 0 || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}
	has := func(name string) bool { i, ok := o.Map[name]; return ok && i >= 0 && i < len(rec) }
	out := Row{}
	moneyField := func(name, label string, required bool) *Reject {
		v := get(name)
		v = bare(v)
		if v == "" {
			if required {
				return rej("MISSING_RATE", name, "%s is empty.", label)
			}
			out[name] = "0.000000"
			return nil
		}
		if dollars(v) {
			return rej("BAD_RATE", name, "%s %q is in dollars, but this switch bills in %s.", label, v, currency.Code())
		}
		m, err := money.Parse(v)
		if err != nil {
			return rej("BAD_RATE", name, "%s %q is not a number.", label, v)
		}
		if m < 0 {
			return rej("NEGATIVE_RATE", name, "%s %q is negative.", label, v)
		}
		if top := currency.Limit(1000); m > top {
			return rej("RATE_TOO_HIGH", name, "%s %q is above %d per minute.", label, v, top/1_000_000)
		}
		out[name] = m.String()
		return nil
	}
	intField := func(name, label string, def, lo, hi int) *Reject {
		v := get(name)
		if v == "" {
			out[name] = strconv.Itoa(def)
			return nil
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < lo || n > hi {
			return rej("BAD_"+strings.ToUpper(name), name, "%s %q must be a whole number from %d to %d.", label, v, lo, hi)
		}
		out[name] = strconv.Itoa(n)
		return nil
	}
	billing := func() *Reject {
		if r := intField("increment", "Increment", max(o.Increment, 1), 1, 3600); r != nil {
			r.Code = "BAD_INCREMENT"
			return r
		}
		if r := intField("min_seconds", "Initial block", o.MinSeconds, 0, 3600); r != nil {
			r.Code = "BAD_INITIAL_BLOCK"
			return r
		}
		return nil
	}
	npaNxx := func() *Reject {
		npa, nxx := get("npa"), get("nxx")
		if has("npanxx") && (npa == "" || nxx == "") {
			c := strings.TrimLeft(digits(get("npanxx")), "")
			if o.StripCC != "" && len(c) > 6 {
				c = strings.TrimPrefix(c, o.StripCC)
			}
			if len(c) != 6 {
				return rej("BAD_NPANXX", "npanxx", "NPA-NXX %q is not 6 digits.", get("npanxx"))
			}
			npa, nxx = c[:3], c[3:]
		}
		if !reDigits.MatchString(npa) || len(npa) != 3 || npa[0] < '2' {
			return rej("BAD_NPA", "npa", "NPA %q must be 3 digits starting 2-9.", npa)
		}
		if !reDigits.MatchString(nxx) || len(nxx) != 3 || nxx[0] < '2' {
			return rej("BAD_NXX", "nxx", "NXX %q must be 3 digits starting 2-9.", nxx)
		}
		out["npa"], out["nxx"] = npa, nxx
		return nil
	}
	desc := func() *Reject {
		d := get("description")
		if len(d) > 80 {
			return rej("TOO_LONG", "description", "Destination is longer than 80 characters.")
		}
		out["description"] = d
		return nil
	}
	prefix := func() *Reject {
		p := strings.TrimPrefix(strings.TrimPrefix(get("prefix"), "+"), "00")
		if p == "" {
			return rej("MISSING_PREFIX", "prefix", "A destination prefix is required.")
		}
		if !reDigits.MatchString(p) {
			return rej("BAD_PREFIX", "prefix", "Prefix %q must be digits only.", get("prefix"))
		}
		if len(p) > 20 {
			return rej("BAD_PREFIX", "prefix", "Prefix %q is longer than 20 digits.", p)
		}
		out["prefix"] = p
		return nil
	}
	steps := map[string][]func() *Reject{
		KindRates: {prefix, desc, func() *Reject { return moneyField("rate", "Sell rate", true) },
			func() *Reject { return moneyField("rate_inter", "Interstate rate", false) },
			func() *Reject { return moneyField("rate_intra", "Intrastate rate", false) },
			func() *Reject { return moneyField("rate_indet", "Indeterminate rate", false) },
			func() *Reject {
				if !has("connect_fee") && o.ConnectFee != "" {
					m, _ := money.Parse(o.ConnectFee)
					out["connect_fee"] = m.String()
					return nil
				}
				return moneyField("connect_fee", "Connection fee", false)
			}, billing},
		KindNPANXX: {npaNxx, desc, func() *Reject { return moneyField("rate_inter", "Interstate rate", true) },
			func() *Reject { return moneyField("rate_intra", "Intrastate rate", false) },
			func() *Reject { return moneyField("rate_indet", "Indeterminate rate", false) },
			func() *Reject {
				if !has("connect_fee") && o.ConnectFee != "" {
					m, _ := money.Parse(o.ConnectFee)
					out["connect_fee"] = m.String()
					return nil
				}
				return moneyField("connect_fee", "Connection fee", false)
			}, billing},
		KindProviderRates: {prefix, desc, func() *Reject { return moneyField("rate", "Buy rate", true) }, billing},
		KindSurcharges: {func() *Reject {
			n := get("name")
			if n == "" {
				return rej("MISSING_NAME", "name", "A rule name is required.")
			}
			if len(n) > 80 {
				return rej("TOO_LONG", "name", "Rule name is longer than 80 characters.")
			}
			out["name"] = n
			return nil
		}, func() *Reject {
			v := strings.TrimSuffix(bare(get("amount")), "%")
			if dollars(v) {
				return rej("BAD_AMOUNT", "amount", "Amount %q is in dollars, but this switch bills in %s.", get("amount"), currency.Code())
			}
			m, err := money.Parse(v)
			if err != nil {
				return rej("BAD_AMOUNT", "amount", "Amount %q is not a number.", get("amount"))
			}
			if m < 0 {
				return rej("BAD_AMOUNT", "amount", "Amount %q is negative.", get("amount"))
			}
			out["amount"] = m.String()
			return nil
		}, func() *Reject {
			k := strings.ToLower(norm(get("kind")))
			switch k {
			case "", "perminute", "minute", "fixed", "fixedperminute", "permin":
				out["kind"] = "per_minute"
			case "percent", "percentage", "pct":
				out["kind"] = "percent"
			case "percall", "call", "flat", "connect":
				out["kind"] = "per_call"
			default:
				return rej("BAD_TYPE", "kind", "Type %q must be per minute, percentage or per call.", get("kind"))
			}
			if strings.HasSuffix(get("amount"), "%") {
				out["kind"] = "percent"
			}
			return nil
		}, func() *Reject {
			switch norm(get("mode")) {
			case "", "additive", "add", "sum":
				out["mode"] = "additive"
			case "override", "replace", "alone":
				out["mode"] = "override"
			default:
				return rej("BAD_MODE", "mode", "Mode %q must be additive or override.", get("mode"))
			}
			return nil
		}, func() *Reject { return intField("priority", "Priority", 0, -1000, 1000) },
			func() *Reject {
				for _, f := range []struct {
					n string
					l int
				}{{"origin_cc", 6}, {"dest_cc", 6}, {"dest_prefix", 20}, {"npa", 3}, {"nxx", 3}} {
					v := strings.TrimPrefix(get(f.n), "+")
					if v != "" && (!reDigits.MatchString(v) || len(v) > f.l) {
						return rej("BAD_"+strings.ToUpper(f.n), f.n, "%q must be up to %d digits.", v, f.l)
					}
					out[f.n] = v
				}
				return nil
			}, func() *Reject {
				switch norm(get("jurisdiction")) {
				case "", "any", "all":
					out["jurisdiction"] = "any"
				case "inter", "interstate":
					out["jurisdiction"] = Inter
				case "intra", "intrastate":
					out["jurisdiction"] = Intra
				case "indeterminate", "indet", "ij", "unknown":
					out["jurisdiction"] = Indet
				default:
					return rej("BAD_JURISDICTION", "jurisdiction", "Jurisdiction %q must be INTER, INTRA or indeterminate.", get("jurisdiction"))
				}
				switch norm(get("billing_type")) {
				case "", "any", "all":
					out["billing_type"] = "any"
				case "prefix":
					out["billing_type"] = "prefix"
				case "npanxx":
					out["billing_type"] = "npanxx"
				default:
					return rej("BAD_BILLING_TYPE", "billing_type", "Billing type %q must be PREFIX or NPA-NXX.", get("billing_type"))
				}
				return nil
			}, func() *Reject {
				for _, n := range []string{"effective_from", "effective_to"} {
					v := get(n)
					if v == "" {
						out[n] = ""
						continue
					}
					t, err := time.Parse("2006-01-02", v[:min(len(v), 10)])
					if err != nil {
						return rej("BAD_DATE", n, "Date %q must look like 2027-01-31.", v)
					}
					out[n] = t.Format("2006-01-02")
				}
				if out["effective_from"] != "" && out["effective_to"] != "" && out["effective_to"] <= out["effective_from"] {
					return rej("BAD_DATE", "effective_to", "The end date must be after the start date.")
				}
				return nil
			}},
		KindLERG: {npaNxx, func() *Reject {
			s := strings.ToUpper(get("state"))
			if s == "" {
				return rej("MISSING_STATE", "state", "State is empty.")
			}
			if s == "XX" {
				return rej("SENTINEL_STATE", "state", "State XX means no location; two such rows would wrongly compare as intrastate.")
			}
			if !reState.MatchString(s) {
				return rej("BAD_STATE", "state", "State %q must be a 2-letter code.", get("state"))
			}
			out["state"] = s
			c := strings.ToUpper(get("country"))
			if c == "" {
				c = strings.ToUpper(o.Country)
			}
			switch c {
			case "USA":
				c = "US"
			case "CAN":
				c = "CA"
			}
			if c == "" {
				return rej("MISSING_COUNTRY", "country", "Country is empty and no default country was chosen; the row could never resolve a jurisdiction.")
			}
			if !reState.MatchString(c) {
				return rej("BAD_COUNTRY", "country", "Country %q must be a 2-letter code like US.", c)
			}
			out["country"] = c
			for _, f := range []struct {
				n string
				l int
			}{{"ocn", 8}, {"company", 80}, {"rate_center", 40}, {"lata", 5}, {"kind", 12}} {
				v := get(f.n)
				if len(v) > f.l {
					v = v[:f.l]
				}
				out[f.n] = v
			}
			for _, n := range []string{"eff_from", "eff_to"} {
				v := get(n)
				out[n] = ""
				if v == "" {
					continue
				}
				t, err := parseDay(v)
				if err != nil {
					return rej("BAD_DATE", n, "Date %q must look like 2027-01-31.", v)
				}
				out[n] = t
			}
			if out["eff_from"] != "" && out["eff_to"] != "" && out["eff_to"] < out["eff_from"] {
				return rej("BAD_DATE", "eff_to", "The end date is before the start date.")
			}
			return nil
		}},
	}
	for _, st := range steps[kind] {
		if r := st(); r != nil {
			return nil, r
		}
	}
	return out, nil
}

// parseDay reads 2027-01-31, 20270131 or 01/31/2027 and returns 2027-01-31.
func parseDay(v string) (string, error) {
	for _, f := range []string{"2006-01-02", "20060102", "01/02/2006", "1/2/2006"} {
		if t, err := time.Parse(f, v[:min(len(v), len(f))]); err == nil {
			return t.Format("2006-01-02"), nil
		}
	}
	return "", errors.New("bad date")
}

// Missing lists required fields the mapping does not cover.
func Missing(kind string, m map[string]int) []string {
	out := []string{} // never null in JSON
	for _, c := range Columns[kind] {
		if _, ok := m[c.Name]; c.Required && !ok {
			out = append(out, c.Label)
		}
	}
	if kind == KindNPANXX || kind == KindLERG {
		_, a := m["npa"]
		_, b := m["nxx"]
		_, c := m["npanxx"]
		if !(a && b) && !c {
			out = append(out, "NPA and NXX (or one NPA-NXX column)")
		}
	}
	return out
}

// bare takes the switch's own currency mark off a price: "USD 0.012" and "$0.012", or "INR 1.05".
func bare(v string) string {
	v = strings.TrimSpace(v)
	if currency.Code() == currency.Default {
		v = strings.TrimPrefix(v, "$")
	}
	return strings.TrimSpace(strings.TrimPrefix(v, currency.Code()+" "))
}

// dollars says whether a price still carries a dollar mark after bare: it must not become another currency unnoticed.
func dollars(v string) bool {
	return currency.Code() != currency.Default && (strings.HasPrefix(v, "$") || strings.HasPrefix(v, "USD"))
}
