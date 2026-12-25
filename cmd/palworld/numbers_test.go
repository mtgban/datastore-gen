package main

import "testing"

// TestNumbers pins that the two sources' spellings of one number meet at one
// key, and that a minted number is spelled as the catalog spells its own.
func TestNumbers(t *testing.T) {
	for _, c := range []struct{ upstream, catalog string }{
		{"BP01-001", "EBP01-001"},
		{"BP03-047-OSR", "EBP03-047OSR"},
		{"SOUL-002", "ESOUL-002"},
		{"EBP01-001", "EBP01-001"},
	} {
		if numberKey(c.upstream) != numberKey(c.catalog) {
			t.Errorf("%s and %s are keyed %s and %s", c.upstream, c.catalog, numberKey(c.upstream), numberKey(c.catalog))
		}
		if got := englishNumber(c.upstream); got != c.catalog {
			t.Errorf("englishNumber(%s) = %s, want %s", c.upstream, got, c.catalog)
		}
	}
	if numberKey("BP03-047") == numberKey("BP03-047-OSR") {
		t.Error("a parallel is keyed as its base card")
	}
}
