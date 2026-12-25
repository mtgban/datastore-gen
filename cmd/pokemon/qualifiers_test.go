package main

import "testing"

// TestFoldQualKey pins which spellings are one label: case, punctuation and
// a plural fold away, and the two mechanics written "ex" and "EX" do not.
func TestFoldQualKey(t *testing.T) {
	for _, test := range []struct {
		a, b string
		same bool
	}{
		{"Regional Championships", "regional championship", true},
		{"#30 - Holo", "#30 Holo", true},
		{"Toys R' Us", "Toys R Us", true},
		{"Xerneas ex", "Xerneas EX", false},
		{"Xerneas ex", "xerneas ex", true},
		{"!", "?", false},
	} {
		if got := foldQualKey(test.a) == foldQualKey(test.b); got != test.same {
			t.Errorf("%q and %q are one label = %v, want %v", test.a, test.b, got, test.same)
		}
	}
}
