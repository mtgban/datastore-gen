package main

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/mtgban/go-tcgplayer"
)

// TestSpelledNumberTakesTheNameOverThePadding pins when the name's number
// is taken over the Number field: the same number, padded with a zero the
// card does not print, or a field left empty. A tail that disagrees in any
// other way stays the field's.
func TestSpelledNumberTakesTheNameOverThePadding(t *testing.T) {
	for _, test := range []struct{ name, num, want string }{
		{"Dash I/O - HER156", "HER0156", "HER156"},
		{"Boltyn - HER160", "HER0160", "HER160"},
		{"Brutus, Summa Rudis - JDG077", "JDG0077", "JDG077"},
		// The field and the name agree: nothing to take.
		{"Snatch - WTR100", "WTR100", "WTR100"},
		// A different number is a different number, whichever is right.
		{"Dig In (Yellow) - FAB385", "FAB384", "FAB384"},
		// No tail: the field's.
		{"Snatch", "WTR100", "WTR100"},
		// No field: the number the name spells, and none where it spells
		// something else.
		{"Renounce Grandeur - FAB330", "", "FAB330"},
		{"Bravo - Hero Deck", "", ""},
	} {
		if got := spelledNumber(test.name, test.num); got != test.want {
			t.Errorf("spelledNumber(%q, %q) = %q, want %q", test.name, test.num, got, test.want)
		}
	}
}

// TestFoldPaddingIsBlindToZeros pins that the fold compares and never names:
// it equates the paddings of one number and keeps a zero that is the digit.
func TestFoldPaddingIsBlindToZeros(t *testing.T) {
	for _, test := range []struct{ in, want string }{
		{"HER0156", "HER156"},
		{"HER156", "HER156"},
		{"WTR040 // WTR113", "WTR40 // WTR113"},
		{"FAB000", "FAB0"},
	} {
		if got := foldPadding(test.in); got != test.want {
			t.Errorf("foldPadding(%q) = %q, want %q", test.in, got, test.want)
		}
	}
}

// catalogProduct is a card product as the dump carries it: a name and the
// catalog's own Number and Pitch Value.
func catalogProduct(t *testing.T, name, number, pitch string) tcgplayer.Product {
	t.Helper()
	var p tcgplayer.Product
	raw := `{"name": ` + jsonString(name) + `, "extendedData": [{"name": "Number", "value": ` + jsonString(number) +
		`}, {"name": "Pitch Value", "value": ` + jsonString(pitch) + `}]}`
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// TestOwnNumberTakesTheDatasetsPitch pins the two products the catalog files
// at the Red's number and the cases the catalog's number stands.
func TestOwnNumberTakesTheDatasetsPitch(t *testing.T) {
	idx := newPitchIndex([]fabRow{
		{ID: "TNP019", Name: "Staunch Response", Pitch: "1"},
		{ID: "TNP020", Name: "Staunch Response", Pitch: "2"},
		{ID: "TNP021", Name: "Staunch Response", Pitch: "3"},
		{ID: "FAB384", Name: "Dig In", Pitch: "1"},
		{ID: "FAB385", Name: "Dig In", Pitch: "2"},
		// A pitch printed twice in one set names neither number.
		{ID: "WTR100", Name: "Snatch", Pitch: "1"},
		{ID: "WTR101", Name: "Snatch", Pitch: "2"},
		{ID: "WTR199", Name: "Snatch", Pitch: "2"},
	})
	for _, test := range []struct {
		name, number, pitch, want string
		moved                     bool
	}{
		{"Staunch Response (Yellow) (Marvel) - TNP020", "TNP019", "2", "TNP020", true},
		{"Staunch Response (Blue) (Marvel) - TNP020", "TNP019", "3", "TNP021", true},
		// The name's pitch outranks the field, as it does for the colour.
		{"Dig In (Yellow) - FAB385", "FAB384", "1", "FAB385", true},
		// The dataset agrees: the catalog's number stands.
		{"Staunch Response (Red) (Marvel) - TNP019", "TNP019", "1", "TNP019", false},
		// The dataset cannot say which of two numbers the pitch is.
		{"Snatch (Yellow)", "WTR100", "2", "WTR100", false},
		// No pitch, no number, or a card the dataset does not print there.
		{"Dig In", "FAB384", "", "FAB384", false},
		{"Dig In (Yellow)", "", "2", "", false},
		{"Show No Mercy", "ARR013", "3", "ARR013", false},
	} {
		got, moved := idx.ownNumber(catalogProduct(t, test.name, test.number, test.pitch), test.number)
		if got != test.want || moved != test.moved {
			t.Errorf("ownNumber(%q, %q) = %q, %v; want %q, %v", test.name, test.number, got, moved, test.want, test.moved)
		}
	}
}

// TestTailNumberNeedsTheDatasetsWord pins when the number a name ends on is
// taken over a Number field that disagrees: the dataset prints that card there
// and maps it to no product.
func TestTailNumberNeedsTheDatasetsWord(t *testing.T) {
	idx := newPitchIndex([]fabRow{
		{ID: "PEN331", Name: "Drag Down", Pitch: "1", ProductID: "676497"},
		{ID: "FAB442", Name: "Drag Down", Pitch: "1"},
		{ID: "LSS003", Name: "Taylor"},
		{ID: "LGS247", Name: "Goblet of Bloodrun Wine", Pitch: "3", ProductID: "542292"},
		{ID: "HER052", Name: "Iyslander", ProductID: "262960"},
	})
	for _, test := range []struct {
		name, number, pitch, want string
		moved                     bool
	}{
		{"Drag Down (Red) - FAB442", "PEN331", "1", "FAB442", true},
		{"Taylor - LSS003", "LSS003-CF", "", "LSS003", true},
		// Another pitch of the card, another card, a printing another
		// product sells, and a tail the field already says.
		{"Drag Down (Blue) - FAB442", "PEN333", "3", "PEN333", false},
		{"Swing Big - LGS247 (Extended Art)", "LGS427", "1", "LGS427", false},
		{"Iyslander - HER052", "SIY001", "", "SIY001", false},
		{"Drag Down (Red) - FAB442", "FAB442", "1", "FAB442", false},
		{"Taylor", "LSS003-CF", "", "LSS003-CF", false},
	} {
		got, moved := idx.tailNumber(catalogProduct(t, test.name, test.number, test.pitch), test.number)
		if got != test.want || moved != test.moved {
			t.Errorf("tailNumber(%q, %q) = %q, %v; want %q, %v", test.name, test.number, got, moved, test.want, test.moved)
		}
	}
}

// TestNumberFaces pins that a fused number is split on either slash the
// catalog writes, and that one card's number has no faces.
func TestNumberFaces(t *testing.T) {
	for _, test := range []struct {
		number string
		want   []string
	}{
		{"WTR040//WTR113", []string{"WTR040", "WTR113"}},
		{"NUU028/NUU029", []string{"NUU028", "NUU029"}},
		{"WTR040", nil},
		{"", nil},
	} {
		if got := numberFaces(test.number); !slices.Equal(got, test.want) {
			t.Errorf("numberFaces(%q) = %q, want %q", test.number, got, test.want)
		}
	}
}

// TestCatalogNumberTakesTheLettersMostOfTheSetSellsUnder pins the respelling
// and the numbers it leaves alone.
func TestCatalogNumberTakesTheLettersMostOfTheSetSellsUnder(t *testing.T) {
	for _, test := range []struct {
		number   string
		prefixes map[string]int
		want     string
	}{
		{"AUA029", map[string]int{"ARA": 28}, "ARA029"},
		{"HER156", map[string]int{"HER": 160, "FAB": 2}, "HER156"},
		{"AUA029", map[string]int{"ARA": 14, "ROS": 14}, "AUA029"},
		{"AUA029", nil, "AUA029"},
		{"AUA029-A", map[string]int{"ARA": 28}, "AUA029-A"},
	} {
		if got := catalogNumber(test.number, test.prefixes); got != test.want {
			t.Errorf("catalogNumber(%q, %v) = %q, want %q", test.number, test.prefixes, got, test.want)
		}
	}
}

// TestTreatmentNumber pins that a suffix of letters is a treatment of the
// number and one holding digits is not.
func TestTreatmentNumber(t *testing.T) {
	for _, test := range []struct{ number, want string }{
		{"IAR222-MV", "IAR222"},
		{"LSS003-CF", "LSS003"},
		{"LGS360-FUN003", ""},
		{"IAR222", ""},
	} {
		var got string
		if match := treatmentNumber.FindStringSubmatch(test.number); match != nil {
			got = match[1]
		}
		if got != test.want {
			t.Errorf("%s is a treatment of %q, want %q", test.number, got, test.want)
		}
	}
}
