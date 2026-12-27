package text

import "testing"

func TestCut(t *testing.T) {
	cases := []struct {
		in   string
		n    int
		want string
	}{
		{"", 3, ""}, {"abc", 3, "abc"}, {"abcd", 3, "abc"}, {"abc", 0, ""},
		{"ééé", 2, "éé"},        // characters, not bytes
		{"ééé", 3, "ééé"},       // fits, although it has six bytes
		{"a\xe9b", 3, "ab"},     // Latin-1 from an old phone
		{"\xff\xfe", 5, ""},     // nothing usable
		{"ab\xe2\x82", 9, "ab"}, // a character some other program cut in half
		{"🙂🙂", 1, "🙂"},
	}
	for _, c := range cases {
		if got := Cut(c.in, c.n); got != c.want {
			t.Errorf("Cut(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}
