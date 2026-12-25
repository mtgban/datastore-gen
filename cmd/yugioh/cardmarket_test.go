package main

import (
	"testing"

	"github.com/mtgban/datastore-gen/internal/emit"
)

// TestMintCardmarketPrintsCarriesThePasscode pins that a hand row takes the
// passcode of its sibling at the number, or of the card YGOPRODeck names
// where there is none, and stands down where a product sells the printing.
func TestMintCardmarketPrintsCarriesThePasscode(t *testing.T) {
	sold := func(id, name, number, rarity string, product, passcode int) *emit.Card {
		return &emit.Card{ID: id, Name: name, SetCode: "25YC", Number: number, Rarity: rarity, Finish: "Limited",
			ExternalLinks: emit.Links{TCGPlayerID: product, KonamiID: passcode}}
	}
	cards := mintCardmarketPrints([]*emit.Card{
		sold("25yc-en002_1_limited", "Effect Veiler", "25YC-EN002", "Ultra Rare", 1, 97268402),
		sold("dod-en001_2_limited", "Mesmeric Control", "DOD-EN001", "Secret Rare", 2, 48642904),
	}, []ygoCard{{ID: 10949074, Name: "Anotherverse Stratios"}})
	passcodes := map[int]int{}
	for _, c := range cards {
		if id := c.ExternalLinks.CardmarketID; id != 0 {
			passcodes[id] = c.ExternalLinks.KonamiID
		}
	}
	for id, want := range map[int]int{829741: 97268402, 829739: 10949074} {
		if got := passcodes[id]; got != want {
			t.Errorf("Cardmarket product %d carries passcode %d, want %d", id, got, want)
		}
	}
	if _, minted := passcodes[104532]; minted {
		t.Error("Cardmarket product 104532 minted beside the product that sells it")
	}
}
