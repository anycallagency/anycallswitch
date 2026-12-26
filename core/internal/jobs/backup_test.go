package jobs

import "testing"

func TestValidName(t *testing.T) {
	for _, n := range []string{"anycall-20270101-030000.sql.gz"} {
		if !ValidName(n) {
			t.Fatal(n)
		}
	}
	for _, n := range []string{"../etc/passwd", "anycall-20270101-030000.sql.gz/../x", "x.sql.gz", ""} {
		if ValidName(n) {
			t.Fatal("accepted", n)
		}
	}
}
