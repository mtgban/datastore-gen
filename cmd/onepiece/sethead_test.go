package main

import (
	"testing"

	"github.com/mtgban/go-tcgplayer"
)

// TestCutHead pins reading a set's name off a label by letters and digits:
// the labels kept the wording the starter decks had before TCGplayer put a
// code in front of every one of them on 2026-09-29.
func TestCutHead(t *testing.T) {
	for _, test := range []struct {
		label, head, rest string
		opens             bool
	}{
		{"starter deck 11: uta deck battle", "starter deck 11 uta", "deck battle", true},
		{"starter deck 11: uta deck battle", "starter deck 11: uta", "deck battle", true},
		{"ultra deck: the three captains", "ultra deck the three captains", "", true},
		{"starter deck 11: uta", "starter deck 1 straw hat crew", "", false},
		{"starter deck 11 utah deck battle", "starter deck 11 uta", "", false},
		{"deck battle", "starter deck 11 uta", "", false},
	} {
		rest, opens := cutHead(test.label, test.head)
		if rest != test.rest || opens != test.opens {
			t.Errorf("cutHead(%q, %q) = %q, %v, want %q, %v", test.label, test.head, rest, opens, test.rest, test.opens)
		}
	}
}

// TestIsPromoGroup pins the pre-release groups typed promotional whether
// their name says so or only their abbreviation does, and the release event
// groups beside them left untyped.
func TestIsPromoGroup(t *testing.T) {
	for _, test := range []struct {
		abbreviation, name string
		want               bool
	}{
		{"OP-PR", "One Piece Promotion Cards", true},
		{"ST-01 PRE", "ST-01: Starter Deck 1 Straw Hat Crew (Super Pre-Release Edition)", true},
		{"OP07 PRE", "OP07: 500 Years in the Future Release Event Cards", true},
		{"OP10 RE", "OP10: Royal Blood Release Event Cards", false},
		{"OP05 ANN", "OP05: Awakening of the New Era Release Event Cards (1st Anniversary Tournament)", false},
		{"PRB01", "PRB01: Premium Booster -The Best-", false},
	} {
		got := isPromoGroup(tcgplayer.Group{Abbreviation: test.abbreviation, Name: test.name})
		if got != test.want {
			t.Errorf("isPromoGroup(%q, %q) = %v, want %v", test.abbreviation, test.name, got, test.want)
		}
	}
}
