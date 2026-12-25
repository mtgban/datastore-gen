package main

import (
	"testing"

	"github.com/mtgban/go-tcgplayer"
)

// TestCollectorNumberIsOneAQueryCanCarry pins that a space in the catalog's
// Number comes off and that "N/A" is no number.
func TestCollectorNumberIsOneAQueryCanCarry(t *testing.T) {
	for _, test := range []struct{ in, want string }{
		{"PSV-088", "PSV-088"},
		{"PSV-088 ", "PSV-088"},
		{"PSV- 088", "PSV-088"},
		{" n/a", ""},
		{"", ""},
	} {
		product := tcgplayer.Product{ExtendedData: []tcgplayer.ExtendedField{{Name: "Number", Value: test.in}}}
		if got := collectorNumber(product); got != test.want {
			t.Errorf("collectorNumber(%q) = %q, want %q", test.in, got, test.want)
		}
	}
}

// TestNumberPrefixIsASetCode pins that a prefix no set code can be names no
// set, so its product stays on the shelf it is filed on.
func TestNumberPrefixIsASetCode(t *testing.T) {
	for _, test := range []struct{ in, want string }{
		{"LOB-EN001", "LOB"},
		{"yf01-EN001", "YF01"},
		{"YF01/YF02-EN001", ""},
		{"YF01_A-EN001", ""},
		{"-EN001", ""},
		{"001", ""},
		{"", ""},
	} {
		if got := numberPrefix(test.in); got != test.want {
			t.Errorf("numberPrefix(%q) = %q, want %q", test.in, got, test.want)
		}
	}
}
