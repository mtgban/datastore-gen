package main

import (
	"slices"
	"testing"

	"github.com/mtgban/datastore-gen/internal/emit"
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
	held := setNameHeads
	defer func() { setNameHeads = held }()
	setNameHeads = []string{emit.PromoSlug("Ultra Deck The Three Captains"), emit.PromoSlug("Starter Deck 11 Uta")}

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

		// The set's name in front of the promotion, and on its own.
		{"Backlight (Starter Deck 11: Uta Deck Battle)", []string{"deckbattle"}, "starter deck 11: uta"},
		{"Nami (Ultra Deck: The Three Captains)", nil, "ultra deck: the three captains"},
		// The issue behind the collection, in front of it, and around a count.
		{"Killer (One Piece Card Game Illustration Box Vol. 8)", []string{"illustrationbox"}, "vol. 8"},
		{"Monkey.D.Luffy (Sound Loader - Luffy Edition 2025)", []string{"soundloader"}, "luffy edition"},
		{"Nami (Seven Warlords of the Sea Binder Set)", []string{"binderset"}, "seven warlords of the sea"},
		{"Nami (Premium Card Collection -Leader Collection-)", []string{"premiumcardcollection"}, "leader collection"},
		{"Nami (Premium Card Collection -Live Action Edition Vol. 2 Baroque Works-)",
			[]string{"premiumcardcollection"}, "live action edition vol. 2 baroque works"},
		{"Jozu (Store Championship 2023 Participation Pack Vol. 1)", []string{"storechampionship", "participationpack"}, "vol. 1"},

		// One promotion, one token.
		{"DON!! Card (Tin Pack Set Vol. 1 -Gol.D.Roger-)", []string{"tinpackset"}, "vol. 1 gol.d.roger"},
		{"Sabo (Tin Pack Set Vol. 2)", []string{"tinpackset"}, "vol. 2"},
		{"Nami (Heroines Battle Pack)", []string{"heroinesbattle"}, ""},
		{"Nami (Heroines Battle Winner Pack)", []string{"heroinesbattle", "winnerpack"}, ""},
		// The loader reads a token as a run of the listing's words, so a label
		// the catalog writes apart stays apart.
		{"Portgas.D.Ace (Treasure Cup 2026) (Store)", []string{"treasurecup", "store"}, ""},

		// A character's deck is a mark, and the demo deck nobody's.
		{"Koala (Luffy Deck)", nil, "luffy deck"},
		{"Usopp (Demo Deck 2023)", []string{"demodeck"}, ""},
		{"Monkey.D.Luffy (Pre-Errata Demo Deck)", []string{"preerrata", "demodeck"}, ""},
	} {
		card := decompose(tcgplayer.Product{Name: test.product}, "")
		quals, _, _ := splitQuals(card.quals)
		got, _, _, instalment, mark := promoTypesOf(card.baseName, quals, nil)
		if !slices.Equal(got, test.want) || mark+instalment != test.wantMark {
			t.Errorf("%q = %q marked %q, want %q marked %q", test.product, got, mark+instalment, test.want, test.wantMark)
		}
	}
}

// TestNameLanguage pins that a product names a language only where it is not
// the game's own.
func TestNameLanguage(t *testing.T) {
	for product, want := range map[string]string{
		"Brook (Japanese Version 3rd Anniversary Set)": "Japanese",
		"Brook (English Version 1st Anniversary Set)":  "",
		"Brook (Parallel)": "",
	} {
		if got := decompose(tcgplayer.Product{Name: product}, "").language; got != want {
			t.Errorf("%q is in %q, want %q", product, got, want)
		}
	}
}
