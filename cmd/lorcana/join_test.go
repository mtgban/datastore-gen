package main

import (
	"testing"

	"github.com/mtgban/go-tcgplayer"
)

// TestSoleListing pins which one candidate may stand in for a product id
// upstream did not publish: a shelf's label is the card's, and a listing of
// another object is not.
func TestSoleListing(t *testing.T) {
	for _, test := range []struct {
		names []string
		want  int
	}{
		{[]string{"Woody - Helping a Friend"}, 1},
		{[]string{"Beast - Snowfield Troublemaker (Gift Box Promo)"}, 1},
		{[]string{"Bucky - Squirrel Squeak Tutor (Errata Version)"}, 0},
		{[]string{"Stitch - Covert Agent (Oversized)"}, 0},
		{[]string{"Hades - Dark Usurper (Serial Numbered) (Disney Lorcana Challenge Winner)"}, 0},
		{[]string{"Snow White - Unexpected Houseguest (JP Exclusive)"}, 0},
		{[]string{"Ink Drop", "Ink Drop (Blue)"}, 0},
		{nil, 0},
	} {
		var candidates []tcgplayer.Product
		for i, name := range test.names {
			candidates = append(candidates, tcgplayer.Product{ProductID: i + 1, Name: name})
		}
		if got := soleListing(candidates); got != test.want {
			t.Errorf("%q: product %d, want %d", test.names, got, test.want)
		}
	}
}

// TestJoinKey pins that a card with no number is matched within its own set,
// and never as a number 0.
func TestJoinKey(t *testing.T) {
	tendril, ok := decodeCard(map[string]any{"id": 3551.0, "fullName": "Vine Tendril", "setCode": "Q3", "number": nil})
	if !ok || tendril.number != "" {
		t.Fatalf("a null number decodes as %q", tendril.number)
	}
	key := joinKey(tendril.fullName, tendril.number, tendril.setCode)
	if got := joinKey("Vine Tendril", number(""), "Q3"); got != key {
		t.Errorf("the unnumbered product keys %q, want %q", got, key)
	}
	for _, other := range []string{joinKey("Vine Tendril", "", "13"), joinKey("Vine Tendril", "0", "Q3")} {
		if other == key {
			t.Errorf("%q also keys another card", other)
		}
	}
	if joinKey("Te Kā", "7", "1") != joinKey("Te Ka", "7", "DLPC") {
		t.Error("a numbered card is matched across sets")
	}
}
