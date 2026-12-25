package main

import (
	"testing"

	"github.com/mtgban/datastore-gen/internal/emit"
)

// TestMintCardmarketPrintsStandsDown pins that a hand row is not minted beside
// an entry of its card at its number, sold or minted from the dataset, however
// that entry spells the name's label and the number's padding, and that the
// rows no entry holds still are.
func TestMintCardmarketPrintsStandsDown(t *testing.T) {
	sets := map[string]*emit.Set{"PR": {}}
	minted := map[int]bool{}
	for _, c := range mintCardmarketPrints([]*emit.Card{
		{ID: "fab407_coldfoil", SetCode: "PR", Number: "FAB407", Name: "Reaping Blade", ExternalLinks: emit.Links{FabID: "FAB407"}},
		{ID: "jdg0079_1_coldfoil", SetCode: "PR", Number: "JDG0079", Name: "Taipanis, Dracai of Judgement", ExternalLinks: emit.Links{TCGPlayerID: 1}},
		{ID: "fab488_coldfoil", SetCode: "PR", Number: "FAB488", Name: "Confidence", ExternalLinks: emit.Links{FabID: "FAB488"}},
		{ID: "fab444_2_coldfoil", SetCode: "PR", Number: "FAB444", Name: "Another Card", ExternalLinks: emit.Links{TCGPlayerID: 2}},
	}, sets) {
		if id := c.ExternalLinks.CardmarketID; id != 0 {
			minted[id] = true
		}
	}
	for id, want := range map[int]bool{898221: false, 890997: false, 894896: false, 901908: true, 890999: true} {
		if minted[id] != want {
			t.Errorf("Cardmarket product %d minted = %v, want %v", id, minted[id], want)
		}
	}
}
