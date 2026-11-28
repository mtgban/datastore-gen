package main

import (
	"testing"

	"github.com/mtgban/datastore-gen/internal/buildtest"
)

// TestBuild builds the fixture: Unleashed with an Alternate Art the gallery
// lacks and a gallery card nothing prices, and the promo shelf and Secret
// Garden, with no abbreviation, carrying a numberless Buff and a token, and
// the booster pack's store ids, a product only the sealed ids list, and one
// whose minted id is a gallery uuid, which is set aside.
func TestBuild(t *testing.T) {
	buildtest.Run(t, "riftbound",
		"-sealed-ids", "testdata/sealed-ids.json",
		"-gallery", "testdata/gallery.json")
}
