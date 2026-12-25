package main

import (
	"maps"
	"testing"

	"github.com/mtgban/go-cardmarket"
)

// TestPreErrataShelves pins that a renamed shelf mints nothing instead of
// stopping the game, and that another game's catalog still does.
func TestPreErrataShelves(t *testing.T) {
	romanceDawn := cardmarket.CatalogExpansion{Name: "Romance Dawn", Code: "OP01"}
	for _, test := range []struct {
		desc       string
		expansions map[int]cardmarket.CatalogExpansion
		want       map[int]bool
		refused    bool
	}{
		{"the shelf beside its set", map[int]cardmarket.CatalogExpansion{
			5229: romanceDawn, 5624: {Name: "Romance Dawn (Pre-Errata)", Code: "OP01E"},
		}, map[int]bool{5624: true}, false},
		{"the shelf renamed", map[int]cardmarket.CatalogExpansion{
			5229: romanceDawn, 5624: {Name: "Romance Dawn: First Print", Code: "OP01E"},
		}, map[int]bool{}, false},
		{"another game's catalog", map[int]cardmarket.CatalogExpansion{
			1523: {Name: "Base Set", Code: "BS"},
		}, nil, true},
	} {
		got, err := preErrataShelves(test.expansions)
		if (err != nil) != test.refused || !maps.Equal(got, test.want) {
			t.Errorf("%s: shelves = %v, %v, want %v, refused %v", test.desc, got, err, test.want, test.refused)
		}
	}
}
