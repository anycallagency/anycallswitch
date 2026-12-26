package messaging

import (
	"strings"
	"unicode/utf16"
)

// GSM 03.38 basic character set; the extension set costs two septets each.
const gsmBasic = "@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞ\x1bÆæßÉ !\"#¤%&'()*+,-./0123456789:;<=>?¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà"
const gsmExt = "^{}\\[~]|€\f"

// Parts tells how a text is encoded and how many SMS parts it needs.
// GSM-7: 160 characters in one part, 153 per part when split.
// UCS-2 (any other character, e.g. Arabic or emoji): 70 in one part, 67 per part when split.
func Parts(text string) (encoding string, parts, units int) {
	septets, gsm := 0, true
	for _, r := range text {
		switch {
		case strings.ContainsRune(gsmBasic, r):
			septets++
		case strings.ContainsRune(gsmExt, r):
			septets += 2
		default:
			gsm = false
		}
		if !gsm {
			break
		}
	}
	if gsm {
		return "gsm", split(septets, 160, 153), septets
	}
	n := len(utf16.Encode([]rune(text)))
	return "ucs2", split(n, 70, 67), n
}

func split(n, single, multi int) int {
	if n == 0 {
		return 0
	}
	if n <= single {
		return 1
	}
	return (n + multi - 1) / multi
}

// Normalize keeps the digits of a phone number in international form: "+44 20-7946 0018" and
// "0044207946 0018" both become "442079460018".
func Normalize(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if strings.HasPrefix(strings.TrimSpace(s), "00") {
		out = strings.TrimPrefix(out, "00")
	}
	return out
}

// prefixes lists every leading part of a number, longest first, then "" (matches all).
func prefixes(num string) []any {
	out := make([]any, 0, len(num)+1)
	for i := len(num); i > 0; i-- {
		out = append(out, num[:i])
	}
	return append(out, "")
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}
