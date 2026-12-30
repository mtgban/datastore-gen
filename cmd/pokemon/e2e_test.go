package main

import (
	"testing"

	"github.com/mtgban/datastore-gen/internal/buildtest"
)

// TestBuild builds the fixture: Jungle, 151 with a numberless code card, the
// Professor Program shelf, a McDonald's card tcgdex files under another set
// name and number, a group with no abbreviation, a card only tcgdex
// lists, a stamp only Cardmarket lists and a card only Card Trader pictures.
func TestBuild(t *testing.T) {
	buildtest.Run(t, "pokemon",
		"-tcgdex-sets", "testdata/tcgdex-sets.json",
		"-tcgdex-cards", "testdata/tcgdex-cards.json",
		"-pokemontcg-sets", "testdata/pokemontcg-sets.json",
		"-cardmarket-catalog", "testdata/cardmarket-catalog.json",
		"-cardtrader-images", "testdata/cardtrader-images.json")
}
