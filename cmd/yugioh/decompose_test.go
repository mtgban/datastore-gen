package main

import (
	"slices"
	"testing"

	"github.com/mtgban/go-tcgplayer"
)

// TestDecomposeReadsAQualifierOpenOrClosed pins that a parenthesised
// qualifier comes off the name whether or not the catalog closed it, and
// that one which is not the product's rarity is kept.
func TestDecomposeReadsAQualifierOpenOrClosed(t *testing.T) {
	rarities := map[string]string{
		"starlight rare": "Starlight Rare",
		"ultra rare":     "Ultra Rare",
		"secret rare":    "Secret Rare",
	}
	for _, test := range []struct {
		name, number, rarity string
		want                 string
		quals                []string
	}{
		{"Aussa the Earth Charmer (Starlight Rare", "CH02-EN004", "Starlight Rare", "Aussa the Earth Charmer", nil},
		{"Aussa the Earth Charmer (Ultra Rare)", "CH02-EN004", "Ultra Rare", "Aussa the Earth Charmer", nil},
		{"War-Lion Ritual (ScR)", "PP02-EN002", "Secret Rare", "War-Lion Ritual", []string{"ScR"}},
		{"Cyber Dragon (Alternate Art)", "LCGX-EN176", "Secret Rare", "Cyber Dragon", []string{"Alternate Art"}},
	} {
		product := tcgplayer.Product{
			Name: test.name,
			ExtendedData: []tcgplayer.ExtendedField{
				{Name: "Number", Value: test.number},
				{Name: "Rarity", Value: test.rarity},
			},
		}
		got := decompose(product, test.number, rarities)
		if got.baseName != test.want || !slices.Equal(got.quals, test.quals) {
			t.Errorf("decompose(%q) = %q %q, want %q %q", test.name, got.baseName, got.quals, test.want, test.quals)
		}
	}
}

// TestNamesARarity pins which qualifiers name a rarity, in the catalog's case
// and in the lower case the promo-type fold reads them in, and that the words
// a Duel Terminal rarity opens with name none.
func TestNamesARarity(t *testing.T) {
	rarities := map[string]string{}
	for _, r := range []string{"Secret Rare", "Ultra Rare", "Emblazoned Secret Rare", "Emblazoned Ultra Rare",
		"Duel Terminal Technology Common", "Promo"} {
		rarities[normRarity(r)] = r
	}
	for _, test := range []struct{ qual, rarity, want string }{
		{"Emblazoned", "Ultra Rare", "emblazoned ultra rare"},
		{"emblazoned", "Emblazoned Ultra Rare", "emblazoned ultra rare"},
		{"ScR", "Secret Rare", "secret rare"},
		{"scr", "Secret Rare", "secret rare"},
		{"eur", "Emblazoned Ultra Rare", "emblazoned ultra rare"},
		{"Duel Terminal", "Duel Terminal Technology Common", ""},
		{"Promo", "Ultra Rare", ""},
		{"Alternate Art", "Emblazoned Ultra Rare", ""},
	} {
		if got := namesARarity(test.qual, test.rarity, rarities); got != test.want {
			t.Errorf("namesARarity(%q, %q) = %q, want %q", test.qual, test.rarity, got, test.want)
		}
	}
}
