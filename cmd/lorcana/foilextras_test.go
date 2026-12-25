package main

import (
	"slices"
	"testing"

	"github.com/mtgban/go-tcgplayer"
)

// TestFoilExtras pins which "(Foil)" listing is a card's own foil: one
// selling a finish the card's product does not. A second listing of a foil
// the card already sells is left to be minted.
func TestFoilExtras(t *testing.T) {
	candidates := []tcgplayer.Product{
		{ProductID: 1, Name: "Louie - One Cool Duck (Foil)"},
		{ProductID: 2, Name: "Louie - One Cool Duck (Errata Version)"},
		{ProductID: 3, Name: "Louie - One Cool Duck (Foil)"},
	}
	printings := map[int][]string{1: {"Cold Foil"}, 2: {"Cold Foil"}, 3: {"Normal", "Cold Foil"}}
	for _, test := range []struct {
		own  []string
		want []int
	}{
		{[]string{"Normal"}, []int{1}},
		{[]string{"Normal", "Cold Foil"}, nil},
		{[]string{"Normal", "Holofoil"}, []int{1}},
	} {
		if got := foilExtras(test.own, candidates, printings); !slices.Equal(got, test.want) {
			t.Errorf("own product sold in %v: extras %v, want %v", test.own, got, test.want)
		}
	}
}
