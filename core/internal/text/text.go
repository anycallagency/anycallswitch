// Package text shortens text for the database.
package text

import "strings"

// Cut returns at most n characters of s. Columns count characters, and the database refuses text that
// is not valid UTF-8, so bytes that are no character are left out and none is cut in half.
func Cut(s string, n int) string {
	s = strings.ToValidUTF8(s, "")
	if len(s) <= n {
		return s
	}
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}
