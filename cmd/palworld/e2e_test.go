package main

import (
	"testing"

	"github.com/mtgban/datastore-gen/internal/buildtest"
)

// TestBuild builds the fixture: BP01 with the Soul the catalog leaves
// unnumbered and a card printed twice, the promo shelf with a name that
// miscounts its number, the sleeve set with no abbreviation, a prototype no
// source numbers, a name upstream witnesses, a parallel upstream writes with
// a dash, sold and not, and a booster card only upstream lists.
func TestBuild(t *testing.T) {
	buildtest.Run(t, "palworld",
		"-palworld-cards", "testdata/palworld-cards.json")
}
