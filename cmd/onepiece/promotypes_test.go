package main

import (
	"slices"
	"testing"

	tcgplayer "github.com/mtgban/go-tcgplayer"
)

// TestElectNames pins that the list alone says which parenthetical is a
// card's name: an event both products of an unlisted number wear is their
// variant, and an epithet the list writes for another number is a name.
func TestElectNames(t *testing.T) {
	listNames := map[string][]string{
		"OP01-077": {"Mr.3(Galdino)"},
		"OP01-078": {"Boa Hancock"},
	}
	tests := []struct {
		number, product, wantName string
		wantQuals                 []string
	}{
		{"OP01-077", "Mr.3 (Galdino) (Parallel)", "Mr.3 (Galdino)", []string{"Parallel"}},
		{"OP01-078", "Boa Hancock (Galdino)", "Boa Hancock", []string{"Galdino"}},
		{"P-148", "Mr.3 (Galdino)", "Mr.3 (Galdino)", nil},
		{"P-161", "Monkey.D.Luffy (OP18 4th Anniversary)", "Monkey.D.Luffy", []string{"OP18 4th Anniversary"}},
		{"P-161", "Monkey.D.Luffy (OP18 4th Anniversary) [Winner]", "Monkey.D.Luffy", []string{"OP18 4th Anniversary", "Winner"}},
		{"", "DON!! Card (Galdino)", "DON!! Card", []string{"Galdino"}},
	}
	// All of them at once, so the two products of P-161 meet.
	singles := make([]single, len(tests))
	for i, test := range tests {
		singles[i] = decompose(tcgplayer.Product{Name: test.product}, test.number)
	}
	electNames(singles, listNames)
	for i, test := range tests {
		got := singles[i]
		if got.baseName != test.wantName || !slices.Equal(got.quals, test.wantQuals) {
			t.Errorf("%s %q = %q %q, want %q %q", test.number, test.product,
				got.baseName, got.quals, test.wantName, test.wantQuals)
		}
	}
}

// TestPromoTypesOf pins what a product's labels publish: the tokens naming
// the promotion, and the mark holding the running, the issue and the deck.
func TestPromoTypesOf(t *testing.T) {
	for _, test := range []struct {
		product  string
		want     []string
		wantMark string
	}{
		// A placing in front of the prize, and in words, the prize's name.
		{"Donquixote Doflamingo (CS 26-27 3rd Place Trophy Card)", []string{"cs", "3rdplace", "trophycard"}, "26-27"},
		{"Kaido (CS 2023 Trophy Card) [3rd Place]", []string{"cs", "trophycard", "3rdplace"}, ""},
		{"Nico Robin (CS26-27 Regionals Season 2 Top 16)", []string{"cs", "regional", "top16"}, "26-27 season 2"},
		{"Tashigi (Winner Pack Vol. 3)", []string{"winnerpack"}, "vol. 3"},
	} {
		card := decompose(tcgplayer.Product{Name: test.product}, "")
		quals, _, _ := splitQuals(card.quals)
		got, _, _, instalment, mark := promoTypesOf(card.baseName, quals, nil)
		if !slices.Equal(got, test.want) || mark+instalment != test.wantMark {
			t.Errorf("%q = %q marked %q, want %q marked %q", test.product, got, mark+instalment, test.want, test.wantMark)
		}
	}
}
