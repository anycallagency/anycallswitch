package migrations

import (
	"io/fs"
	"regexp"
	"testing"
)

// The database keeps each statement of a migration that stops in the middle, and the next update runs the file
// again from the start. So whatever it makes must be allowed to be there.
func TestMigrationsCanRunAgain(t *testing.T) {
	makes := regexp.MustCompile(`(?im)^[^-\n]*?\b(CREATE\s+TABLE|ADD\s+(?:COLUMN|(?:UNIQUE\s+)?(?:KEY|INDEX)))\s+(\S+\s+\S+)`)
	names, _ := fs.Glob(FS, "*.sql")
	n := 0
	for _, name := range names {
		if name < "159" { // older ones ran long ago
			continue
		}
		body, _ := fs.ReadFile(FS, name)
		for _, m := range makes.FindAllStringSubmatch(string(body), -1) {
			if n++; m[2] != "IF NOT" {
				t.Errorf("%s: %s %s has no IF NOT EXISTS", name, m[1], m[2])
			}
		}
	}
	if n < 15 {
		t.Errorf("only %d statements found", n)
	}
}
