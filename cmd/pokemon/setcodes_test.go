package main

import (
	"testing"

	"github.com/mtgban/go-tcgplayer"
)

// TestDexSetCode pins that every tcgdex set gets a code no other set holds,
// one whose id spells none included.
func TestDexSetCode(t *testing.T) {
	used := map[string]bool{"SVP": true}
	for _, test := range []struct{ id, want string }{
		{"tk-bw-e", "TK-BW-E"}, {"svp", "SVP-DEX"}, {"!", "DEX"}, {"?", "DEX-2"},
	} {
		if got := dexSetCode(test.id, used); got != test.want {
			t.Errorf("dexSetCode(%q) = %q, want %q", test.id, got, test.want)
		}
	}
}

// TestCodeByDexSet pins that the older of two groups joining one set lends
// it the code, whatever order a map is read in.
func TestCodeByDexSet(t *testing.T) {
	dex := &tcgdexSet{ID: "sv1"}
	groups := []tcgplayer.Group{{GroupID: 1}, {GroupID: 2}, {GroupID: 3}}
	joined := map[int]*tcgdexSet{3: dex, 2: dex}
	for range 20 {
		got := codeByDexSet(groups, joined, map[int]string{1: "A", 2: "B", 3: "C"})
		if len(got) != 1 || got["sv1"] != "B" {
			t.Fatalf("codes are %v, want sv1 under B", got)
		}
	}
}
