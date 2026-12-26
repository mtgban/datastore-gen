package main

import (
	"testing"

	"github.com/mtgban/go-tcgplayer"
)

// TestTailQual pins which dash tails name the copy of a card, and the mark
// each leaves, and which are part of a name.
func TestTailQual(t *testing.T) {
	pokemon := map[string]bool{"pikachu": true, "darkrai": true}
	codes := map[string]bool{"MEE": true, "": true}
	for _, test := range []struct{ name, base, tail, mark string }{
		{"Ampharos - Pikachu 28", "Ampharos", "Pikachu 28", "pikachu 28"},
		{"Boss's Orders - Darkrai Deck", "Boss's Orders", "Darkrai Deck", "darkrai"},
		{"Basic Darkness Energy - MEE 007", "Basic Darkness Energy", "MEE 007", "mee 007"},
		{"Basic Darkness Energy - ABC 007", "Basic Darkness Energy - ABC 007", "", ""},
		{"Victory Medal - 2008-2009", "Victory Medal - 2008-2009", "", ""},
		{"Oversized Card - Pikachu", "Oversized Card - Pikachu", "", ""},
		{"Pikachu", "Pikachu", "", ""},
	} {
		base, tail := tailQual(test.name, pokemon, codes)
		if base != test.base || tail != test.tail {
			t.Errorf("tailQual(%q) = %q, %q, want %q, %q", test.name, base, tail, test.base, test.tail)
		}
		if mark := tailMark(tail, pokemon, codes); mark != test.mark {
			t.Errorf("tailMark(%q) = %q, want %q", tail, mark, test.mark)
		}
	}
}

// TestDecomposeTakesTheNumberOffTheName pins that a collector number the
// catalog hangs on a name comes off it however the dash is spaced, and that
// a tail which does not restate the Number field stays.
func TestDecomposeTakesTheNumberOffTheName(t *testing.T) {
	for _, test := range []struct {
		name, num, want string
	}{
		{"Exploud - 3/106", "3", "Exploud"},
		{"Gyarados 21/98", "21", "Gyarados"},
		{"Ninetales -199/197", "199", "Ninetales"},
		{"Mimikyu -160/091", "160", "Mimikyu"},
		{"Bouffalant -119/142", "119", "Bouffalant"},
		{"Porygon -Z", "1", "Porygon -Z"},
		{"Ninetales -199/197", "200", "Ninetales -199/197"},
	} {
		got, _ := decompose(tcgplayer.Product{Name: test.name}, test.num, "")
		if got.baseName != test.want {
			t.Errorf("decompose(%q, number %q) = %q, want %q", test.name, test.num, got.baseName, test.want)
		}
	}
}

// TestDecomposeDropsAnEmptiedLabel pins that a label saying only that the
// card is unnumbered leaves nothing behind.
func TestDecomposeDropsAnEmptiedLabel(t *testing.T) {
	got, _ := decompose(tcgplayer.Product{Name: "Water Energy (Unnumbered) (2005 Unnumbered)"}, "", "")
	if len(got.quals) != 1 || got.quals[0].text != "2005" {
		t.Errorf("labels are %q, want one, 2005", got.quals)
	}
}
