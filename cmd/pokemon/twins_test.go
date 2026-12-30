package main

import (
	"slices"
	"testing"

	"github.com/mtgban/datastore-gen/internal/emit"
)

// dexCard is a tcgdex card of a set, as the twin tests need one.
func dexCard(set, localID, name string) *tcgdexCard {
	card := &tcgdexCard{ID: set + "-" + localID, LocalID: localID, Name: name}
	card.Set.ID = set
	return card
}

// TestJoinKey pins that a product meets its tcgdex card however either pads
// the number, and by name alone in a set tcgdex numbers its own way.
func TestJoinKey(t *testing.T) {
	for _, test := range []struct {
		set, name, number, dexName, localID string
		want                                bool
	}{
		{"bwp", "Reshiram", "BW004", "Reshiram", "BW04", true},
		{"2011bw", "Snivy", "001", "Snivy", "1", true},
		{"2011bw", "Snivy", "001", "Klink", "10", false},
		{"30th-c", "Charizard", "4", "Charizard", "001", true},
		{"30th-c", "Palkia LV.X", "106", "Uxie", "106", false},
	} {
		got := joinKey(test.set, test.name, test.number) == joinKey(test.set, test.dexName, test.localID)
		if got != test.want {
			t.Errorf("%s: %s %s meets %s %s = %v, want %v",
				test.set, test.name, test.number, test.dexName, test.localID, got, test.want)
		}
	}
}

// TestRefuseTwins pins which uncarried tcgdex cards are the catalog's own
// under another set, number or padding, and that a card nothing sells is
// kept in a set otherwise sold elsewhere.
func TestRefuseTwins(t *testing.T) {
	priced := func(set, name, number, total string) *emit.Card {
		return &emit.Card{SetCode: set, Name: name, Number: number, Total: total}
	}
	cards := []*emit.Card{
		// A giveaway padded and filed apart, one of its names in an earlier set too
		priced("CEL", "Pikachu", "005", "025"),
		priced("KWBP", "Treecko", "001", "005"),
		priced("KWBP", "Pikachu", "005", "005"),
		// Ancient Origins and its alternate art, and a set the number collides with
		priced("AOR", "Hex Maniac", "75", "98"),
		priced("PR-1938", "Hex Maniac", "075a", "098"),
		priced("PAL", "Miraidon", "148", "193"),
		priced("SVP", "Kingambit", "130", ""),
		priced("BA24", "Mareep", "107", ""),
		priced("30C-24837", "Palkia LV.X", "106", "106"),
		priced("G23330", "Basic Fire Energy", "", ""),
		priced("GEN-1729", "Flabebe", "RC17", "RC32"),
		priced("GEN", "Pikachu", "26", "83"),
	}
	setCode := map[string]string{"ex5.5": "EX5-5", "xy7": "AOR", "svp": "SVP",
		"30th-c": "30C-24837", "mfb": "G23330", "g1": "GEN"}
	joined := map[string]bool{"xy7": true, "svp": true, "30th-c": true, "mfb": true, "g1": true}
	mintable := []*tcgdexCard{
		dexCard("ex5.5", "1", "Treecko"),
		dexCard("ex5.5", "5", "Pikachu"),
		dexCard("xy7", "75a", "Hex Maniac"),
		dexCard("svp", "107", "Mareep"),
		dexCard("svp", "148", "Miraidon"), // Paldea Evolved's 148/193 is another card
		dexCard("svp", "500", "Terapagos & Friends"),
		dexCard("30th-c", "022", "Palkia"),
		dexCard("mfb", "16", "Fire Energy"),
		dexCard("g1", "RC17", "Flabébé"),
	}
	var got []string
	for _, card := range refuseTwins(mintable, cards, setCode, joined) {
		got = append(got, card.ID)
	}
	if want := []string{"svp-148", "svp-500"}; !slices.Equal(got, want) {
		t.Errorf("minted %v, want %v", got, want)
	}
}

// TestShadowsOf pins that a set is measured against every set holding each
// of its cards: neither the first set of a shared card nor an accident of
// one card decides.
func TestShadowsOf(t *testing.T) {
	priced := map[string][]string{
		identityKey("Pikachu", "5"): {"CEL", "KWBP"},
		identityKey("Treecko", "1"): {"M15", "KWBP"},
		identityKey("Oddish", "9"):  {"JU"},
	}
	mintable := []*tcgdexCard{
		dexCard("ex5.5", "1", "Treecko"), dexCard("ex5.5", "5", "Pikachu"),
		dexCard("new", "9", "Oddish"), dexCard("new", "1", "Gloom"), dexCard("new", "2", "Vileplume"),
	}
	shadows := shadowsOf(mintable, priced)
	if sh := shadows["ex5.5"]; sh.group != "KWBP" || sh.share != 1 {
		t.Errorf("ex5.5 is %.0f%% %q, want 100%% KWBP", 100*sh.share, sh.group)
	}
	if sh, found := shadows["new"]; found {
		t.Errorf("a set of new cards is read as %q", sh.group)
	}
}
