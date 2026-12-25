package main

import (
	"testing"

	"github.com/mtgban/datastore-gen/internal/emit"
)

// TestCarryByHand pins when a hand-carried row stands down: on its own
// label, or once the promotional set sells the number at its rarity and the
// catalog sells as many printings as gcg-api lists, and not before.
func TestCarryByHand(t *testing.T) {
	rows := []handCarried{{number: "ST04-012", label: "1st Anniversary Event Pack", finish: "Holofoil"}}
	sold := func(set, rarity, variant string, product int) *emit.Card {
		return &emit.Card{Name: "Striker Pack", Number: "ST04-012", SetCode: set, Rarity: rarity, Variant: variant,
			ExternalLinks: emit.Links{TCGPlayerID: product}}
	}
	listed := []gcgCard{
		{ID: "ST04-012", Number: "ST04-012", Rarity: "C", Source: "SEED Strike [ST04]"},
		{ID: "ST04-012_p1", Number: "ST04-012", Rarity: "C +", Source: "Bonus Pack"},
		{ID: "ST04-012_p2", Number: "ST04-012", Rarity: "C", Source: "1st Anniversary Event Pack"},
	}
	another := append(listed[:3:3], gcgCard{ID: "ST04-012_p3", Number: "ST04-012", Rarity: "C", Source: "Another Pack"})
	base, plus := sold("ST04", "Common", "", 1), sold("ST04", "C+", "", 2)
	event := sold(promoSetCode, "Common", "1st Anniversary Event", 3)

	sets := map[string]*emit.Set{promoSetCode: {}}
	if carried, _ := carryByHand(rows, map[string]*emit.Set{"ST04": {}}, []*emit.Card{base, plus}, listed); len(carried) != 0 {
		t.Errorf("%d carried into a set the build does not hold", len(carried))
	}
	for _, c := range []struct {
		name               string
		cards              []*emit.Card
		upstream           []gcgCard
		carried, stoodDown int
	}{
		{"the catalog sells no promo", []*emit.Card{base, plus}, listed, 1, 0},
		{"the catalog sells it under another label", []*emit.Card{base, plus, event}, listed, 0, 1},
		{"gcg-api lists one more than the catalog sells", []*emit.Card{base, event}, another, 1, 0},
		{"the promo sold is of another rarity", []*emit.Card{base, sold(promoSetCode, "C+", "Event", 3)}, listed, 1, 0},
		{"a second set sells it, the promo set does not", []*emit.Card{base, sold("SC01", "Common", "", 3)}, listed, 1, 0},
		{"the catalog sells its label", []*emit.Card{base, sold(promoSetCode, "Common", rows[0].label, 3)}, another, 0, 1},
		{"gcg-api no longer lists it", []*emit.Card{base}, listed[:2], 0, 0},
	} {
		carried, stoodDown := carryByHand(rows, sets, c.cards, c.upstream)
		if len(carried) != c.carried || stoodDown != c.stoodDown {
			t.Errorf("%s: %d carried, %d stood down; want %d, %d", c.name, len(carried), stoodDown, c.carried, c.stoodDown)
		}
	}
}
