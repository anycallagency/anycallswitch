package messaging

import (
	"strings"
	"testing"
)

func TestParts(t *testing.T) {
	cases := []struct {
		text  string
		enc   string
		parts int
	}{
		{"", "gsm", 0},
		{strings.Repeat("a", 160), "gsm", 1},
		{strings.Repeat("a", 161), "gsm", 2},
		{strings.Repeat("a", 306), "gsm", 2},
		{strings.Repeat("a", 307), "gsm", 3},
		{strings.Repeat("€", 80), "gsm", 1}, // extension characters count twice
		{strings.Repeat("€", 81), "gsm", 2},
		{strings.Repeat("я", 70), "ucs2", 1},
		{strings.Repeat("я", 71), "ucs2", 2},
		{strings.Repeat("я", 134), "ucs2", 2},
		{strings.Repeat("я", 135), "ucs2", 3},
		{strings.Repeat("😀", 35), "ucs2", 1}, // two UTF-16 units each
	}
	for _, c := range cases {
		enc, parts, _ := Parts(c.text)
		if enc != c.enc || parts != c.parts {
			t.Errorf("Parts(%d x %q) = %s/%d, want %s/%d", len([]rune(c.text)), firstRune(c.text), enc, parts, c.enc, c.parts)
		}
	}
}

func firstRune(s string) string {
	for _, r := range s {
		return string(r)
	}
	return ""
}

func TestNormalizeAndPath(t *testing.T) {
	if got := Normalize("+44 (7700) 900-123"); got != "447700900123" {
		t.Errorf("Normalize = %q", got)
	}
	if got := Normalize("0044 7700"); got != "447700" {
		t.Errorf("Normalize 00 = %q", got)
	}
	doc := map[string]any{"data": []any{map[string]any{"id": "X1", "n": 5.0}}}
	if got := Path(doc, "data.0.id"); got != "X1" {
		t.Errorf("Path = %q", got)
	}
	if got := Path(doc, "data.0.n"); got != "5" {
		t.Errorf("Path number = %q", got)
	}
}

func TestQRSVG(t *testing.T) {
	svg, err := QRSVG("LPA:1$smdp.example.test$ABC123")
	if err != nil || !strings.HasPrefix(string(svg), "<svg") || !strings.Contains(string(svg), "h1v1h-1z") {
		t.Fatalf("QRSVG: %v %.80s", err, svg)
	}
}

func TestExpandEscapes(t *testing.T) {
	got := Expand(`{"t":"{text}"}`, map[string]string{"text": "say \"hi\"\n"}, jsonEscape)
	if got != `{"t":"say \"hi\"\n"}` {
		t.Errorf("Expand json = %s", got)
	}
}
