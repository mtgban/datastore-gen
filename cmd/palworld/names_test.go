package main

import "testing"

// TestWitnessed pins that upstream's name for a number, or for its base card
// where it lists no parallel, is what makes a qualifier part of the name.
func TestWitnessed(t *testing.T) {
	names := map[string][]string{numberKey("BP02-089"): {"Bear Trap (Small)"}}
	for _, c := range []struct {
		number, qual string
		want         bool
	}{
		{"EBP02-089", "Small", true},
		{"EBP02-089SR", "Small", true},
		{"EBP02-089", "2nd Edition", false},
		{"EBP02-090", "Small", false},
	} {
		if got := witnessed(namesOf(names, c.number), c.qual); got != c.want {
			t.Errorf("%s %q witnessed %v, want %v", c.number, c.qual, got, c.want)
		}
	}
}
