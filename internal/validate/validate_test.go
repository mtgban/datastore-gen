package validate

import (
	"encoding/json"
	"strings"
	"testing"
)

func envelope(payload string) []byte {
	return []byte(`{"meta":{"date":"2026-10-01","version":"1"},"data":` + payload + `}`)
}

const (
	sets   = `"sets":{"AB":{"name":"Alpha"}}`
	priced = `{"id":"ab1_100","name":"Ace","number":"1","setCode":"AB","rarity":"R","finish":"Normal","image":"https://tcgplayer-cdn.tcgplayer.com/product/100_400w.jpg","identifiers":{"tcgplayerProductId":"100"}}`
	foil   = `{"id":"ab1_100_foil","name":"Ace","number":"1","setCode":"AB","rarity":"R","finish":"Foil","image":"https://tcgplayer-cdn.tcgplayer.com/product/100_400w.jpg","identifiers":{"tcgplayerProductId":"100"}}`
	sealed = `"sealed":[{"id":"ab-900","name":"Box","setCode":"AB","identifiers":{"tcgplayerProductId":"900"}}]`
)

var rules = Rules{Game: "test", Identity: []string{"name", "number", "setCode", "rarity"}}

// TestDatastoreRefusesWhatAConsumerWouldMisread pins each shared check on a
// document that passes but for the one thing named.
func TestDatastoreRefusesWhatAConsumerWouldMisread(t *testing.T) {
	want := map[int][]string{100: {"Normal", "Foil"}}
	doc := func(cards, extra string) []byte {
		return envelope(`{"game":"test",` + sets + `,"cards":[` + cards + `],` + sealed + extra + `}`)
	}
	for _, test := range []struct {
		desc, data, refused string
	}{
		{"a clean file", string(doc(priced+","+foil, "")), ""},
		{"another game's", strings.Replace(string(doc(priced+","+foil, "")), `"game":"test"`, `"game":"other"`, 1), `game is "other"`},
		{"an id used twice", string(doc(priced+","+foil+","+priced, "")), "duplicate card id ab1_100"},
		{"an id a query cannot carry", string(doc(strings.Replace(priced, "ab1_100", "ab1 100", 1)+","+foil, "")), "a uuid nothing can carry"},
		{"a number with a space", string(doc(strings.Replace(priced, `"number":"1"`, `"number":"1 a"`, 1)+","+foil, "")), "collector number a query cannot carry"},
		{"a card in a set the file lacks", string(doc(strings.Replace(priced, `"setCode":"AB"`, `"setCode":"ZZ"`, 1)+","+foil, "")), "unknown set ZZ"},
		{"a finish emitted twice", string(doc(priced+","+strings.Replace(priced, "ab1_100", "ab1_100_x", 1)+","+foil, "")), `carries finish "Normal" twice`},
		{"a finish the skus do not sell", string(doc(priced, "")), "emits finishes [Normal], skus carry [Foil Normal]"},
		{"no finish", string(doc(strings.Replace(priced, `"finish":"Normal",`, "", 1)+","+foil, "")), "missing identity"},
		{"no priced card with an image", strings.ReplaceAll(string(doc(priced+","+foil, "")), `"image":`, `"picture":`), "no priced card carries an image"},
		{"one priced card without an image", string(doc(strings.Replace(priced, `"image":`, `"picture":`, 1)+","+foil, "")), ""},
		{"every value ordered", string(doc(priced+","+foil, `,"properties":{"rarity":["M","R","C"]}`)), ""},
		{"a value no order lists", string(doc(priced+","+foil, `,"properties":{"rarity":["M","C"]}`)), ""},
		{"a set holding nothing", strings.Replace(string(doc(priced+","+foil, "")), sets, `"sets":{"AB":{"name":"Alpha"},"ZZ":{"name":"Zeta"}}`, 1), "set ZZ holds no card and no sealed product"},
	} {
		_, err := Datastore([]byte(test.data), want, rules)
		switch {
		case test.refused == "" && err != nil:
			t.Errorf("%s: refused: %v", test.desc, err)
		case test.refused != "" && (err == nil || !strings.Contains(err.Error(), test.refused)):
			t.Errorf("%s: %v, want a refusal naming %q", test.desc, err, test.refused)
		}
	}
}

// TestDatastoreRunsTheGamesRules pins that a game's own check, its minted
// key and its final check are run, and that Counts is what the file holds.
func TestDatastoreRunsTheGamesRules(t *testing.T) {
	data := envelope(`{"game":"test",` + sets + `,"cards":[` + priced + `,` + foil + `],` + sealed + `}`)
	want := map[int][]string{100: {"Normal", "Foil"}}
	counts, err := Datastore(data, want, rules)
	if err != nil || counts != (Counts{Sets: 1, Cards: 2, Sealed: 1}) {
		t.Fatalf("Datastore = %+v, %v", counts, err)
	}
	refusing := rules
	refusing.Check = func(card Card) error {
		if card.Field("rarity") == "R" {
			return errText("rarity R refused")
		}
		return nil
	}
	if _, err := Datastore(data, want, refusing); err == nil || err.Error() != "rarity R refused" {
		t.Errorf("Check not run: %v", err)
	}
	final := rules
	final.Finally = func(cards []Card, sealed []Sealed, sets map[string]string) error {
		if len(cards) != 2 || len(sealed) != 1 || sets["AB"] != "Alpha" {
			return errText("Finally saw the wrong file")
		}
		return errText("final check ran")
	}
	if _, err := Datastore(data, want, final); err == nil || err.Error() != "final check ran" {
		t.Errorf("Finally: %v", err)
	}
}

type errText string

func (e errText) Error() string { return string(e) }

// TestOneFinishAgainstAnother pins the refusal of a product that sells one
// finish and is emitted in one other, which is compared without a sort.
func TestOneFinishAgainstAnother(t *testing.T) {
	data := envelope(`{"game":"test",` + sets + `,"cards":[` + foil + `],` + sealed + `}`)
	_, err := Datastore(data, map[int][]string{100: {"Normal"}}, rules)
	if want := "product 100 emits finishes [Foil], skus carry [Normal]"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want %q", err, want)
	}
}

// TestSealedTheListAloneSells pins that a sealed entry with no TCGplayer
// product passes on a store id the ids file gave it, and on nothing else.
func TestSealedTheListAloneSells(t *testing.T) {
	want := map[int][]string{100: {"Normal", "Foil"}}
	created := func(extra string) []byte {
		entry := `{"id":"ab-alpha-case","name":"Alpha Case","setCode":"AB"` + extra + `}`
		return envelope(`{"game":"test",` + sets + `,"cards":[` + priced + `,` + foil + `],"sealed":[` +
			`{"id":"ab-900","name":"Box","setCode":"AB","identifiers":{"tcgplayerProductId":"900"}},` +
			entry + `]}`)
	}
	for _, test := range []struct {
		desc, extra, refused string
	}{
		{"a store id", `,"identifiers":{"mcmId":"731234"}`, ""},
		{"no identifiers", ``, "missing identity"},
		{"empty identifiers", `,"identifiers":{}`, "missing identity"},
		{"only a tcgplayer id", `,"identifiers":{"tcgplayerProductId":"900"}`, ""},
		{"a tcgplayer id beside a store id", `,"identifiers":{"tcgplayerProductId":"900","mcmId":"1"}`, ""},
		{"an id that is no string", `,"identifiers":{"mcmId":731234}`, "cannot unmarshal"},
		{"an unknown name alone", `,"identifiers":{"bogus":"x"}`, "missing identity"},
		{"an empty store id alone", `,"identifiers":{"mcmId":""}`, "missing identity"},
		{"an unknown name beside a store id", `,"identifiers":{"bogus":"x","csiId":"3"}`, ""},
	} {
		counts, err := Datastore(created(test.extra), want, rules)
		switch {
		case test.refused == "" && (err != nil || counts.Sealed != 2):
			t.Errorf("%s: %+v, %v", test.desc, counts, err)
		case test.refused != "" && (err == nil || !strings.Contains(err.Error(), test.refused)):
			t.Errorf("%s: %v, want a refusal naming %q", test.desc, err, test.refused)
		}
	}
}

// TestSealedRefusesExternalLinks pins that a sealed entry carrying the
// externalLinks key is refused, whatever it holds.
func TestSealedRefusesExternalLinks(t *testing.T) {
	want := map[int][]string{100: {"Normal", "Foil"}}
	for _, links := range []string{`{"tcgPlayerId":900}`, `{}`} {
		data := envelope(`{"game":"test",` + sets + `,"cards":[` + priced + `,` + foil + `],"sealed":[` +
			`{"id":"ab-900","name":"Box","setCode":"AB","externalLinks":` + links + `,"identifiers":{"tcgplayerProductId":"900"}}]}`)
		if _, err := Datastore(data, want, rules); err == nil || !strings.Contains(err.Error(), "sealed ab-900: externalLinks") {
			t.Errorf("links %s: %v", links, err)
		}
	}
}

// TestLinkReadsIdentifiers pins that Link takes a link's name and reads the
// identifier it is published under.
func TestLinkReadsIdentifiers(t *testing.T) {
	c := Card{Entry: map[string]any{"identifiers": map[string]any{
		"fabId": "F1", "konamiId": "123", "tcgplayerProductId": "100", "mcmId": "7", "cardtraderId": "9"}}}
	for link, want := range map[string]string{"fabId": "F1", "konamiId": "123", "tcgPlayerId": "100",
		"cardmarketId": "7", "cardTraderId": "9", "bandaiId": ""} {
		if got := c.Link(link); got != want {
			t.Errorf("Link(%q) = %q, want %q", link, got, want)
		}
	}
	data := envelope(`{"game":"test",` + sets + `,"cards":[` + priced + `]}`)
	doc, err := Flat(data)
	if err != nil || doc.Cards[0].TcgPlayerID != 100 {
		t.Errorf("Flat read product %d, %v", doc.Cards[0].TcgPlayerID, err)
	}
}

// TestCardIdentifiers pins that a card carrying externalLinks is refused
// and identifiers keep their shape.
func TestCardIdentifiers(t *testing.T) {
	for _, test := range []struct {
		desc, entry, refused string
	}{
		{"identifiers", `{"id":"a","identifiers":{"tcgplayerProductId":"100","mcmId":"7"}}`, ""},
		{"neither", `{"id":"a"}`, ""},
		{"links beside identifiers", `{"id":"a","externalLinks":{"tcgPlayerId":100},"identifiers":{"tcgplayerProductId":"100"}}`, "card a: externalLinks"},
		{"links alone", `{"id":"a","externalLinks":{"tcgPlayerId":100}}`, "card a: externalLinks"},
		{"empty links", `{"id":"a","externalLinks":{}}`, "card a: externalLinks"},
		{"a number value", `{"id":"a","identifiers":{"tcgplayerProductId":100}}`, "card a: identifier tcgplayerProductId is not a string"},
		{"a string, not an object", `{"id":"a","identifiers":"junk"}`, "card a: identifiers must be a non-empty object"},
		{"an array, not an object", `{"id":"a","identifiers":[]}`, "card a: identifiers must be a non-empty object"},
		{"an empty object", `{"id":"a","identifiers":{}}`, "card a: identifiers must be a non-empty object"},
	} {
		var entry map[string]any
		if err := json.Unmarshal([]byte(test.entry), &entry); err != nil {
			t.Fatal(err)
		}
		err := CardIdentifiers(entry)
		switch {
		case test.refused == "" && err != nil:
			t.Errorf("%s: refused: %v", test.desc, err)
		case test.refused != "" && (err == nil || !strings.Contains(err.Error(), test.refused)):
			t.Errorf("%s: %v, want a refusal naming %q", test.desc, err, test.refused)
		}
	}
}

// TestDatastoreRefusesACardWithExternalLinks pins the check on the whole
// document.
func TestDatastoreRefusesACardWithExternalLinks(t *testing.T) {
	want := map[int][]string{100: {"Normal", "Foil"}}
	bad := strings.Replace(foil, `"identifiers"`, `"externalLinks":{"tcgPlayerId":100},"identifiers"`, 1)
	data := envelope(`{"game":"test",` + sets + `,"cards":[` + priced + `,` + bad + `],` + sealed + `}`)
	if _, err := Datastore(data, want, rules); err == nil || !strings.Contains(err.Error(), "card ab1_100_foil: externalLinks") {
		t.Errorf("err = %v, want a refusal naming the card", err)
	}
}
