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
