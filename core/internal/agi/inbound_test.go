package agi

import (
	"reflect"
	"testing"
)

func TestDIDCandidates(t *testing.T) {
	cases := map[string][]string{
		"+14155550100":     {"14155550100", "4155550100"},
		"4155550100":       {"4155550100", "14155550100"},
		"0014155550100":    {"14155550100", "4155550100"},
		"+44 20 7946 0000": {"442079460000"},
		"":                 nil,
	}
	for in, want := range cases {
		if got := DIDCandidates(in); !reflect.DeepEqual(got, want) {
			t.Errorf("DIDCandidates(%q) = %v, want %v", in, got, want)
		}
	}
}
