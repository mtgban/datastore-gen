package main

import (
	"testing"

	"github.com/mtgban/datastore-gen/internal/buildtest"
)

// TestBuild builds the fixture: The First Chapter, the promo and D23
// shelves, a Panorama foil sold apart, the numberless puzzle insert, Hades
// minted from its product, a card priced in nothing, and the booster pack's
// store ids, a product only the sealed ids list, and one in a set the build
// lacks, which is set aside.
func TestBuild(t *testing.T) {
	buildtest.Run(t, "lorcana",
		"-sealed-ids", "testdata/sealed-ids.json",
		"-lorcana", "testdata/lorcana.json",
		"-cardmarket-catalog", "testdata/cardmarket-catalog.json")
}
