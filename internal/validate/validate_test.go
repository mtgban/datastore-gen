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
	priced = `{"id":"ab1_100","name":"Ace","number":"1","setCode":"AB","rarity":"R","finish":"Normal","image":"https://tcgplayer-cdn.tcgplayer.com/product/100_400w.jpg","externalLinks":{"tcgPlayerId":100},"identifiers":{"tcgplayerProductId":"100"}}`
	foil   = `{"id":"ab1_100_foil","name":"Ace","number":"1","setCode":"AB","rarity":"R","finish":"Foil","image":"https://tcgplayer-cdn.tcgplayer.com/product/100_400w.jpg","externalLinks":{"tcgPlayerId":100},"identifiers":{"tcgplayerProductId":"100"}}`
	sealed = `"sealed":[{"id":"ab-900","name":"Box","setCode":"AB","externalLinks":{"tcgPlayerId":900}}]`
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
		entry := `{"id":"ab-alpha-case","name":"Alpha Case","setCode":"AB","externalLinks":{}` + extra + `}`
		return envelope(`{"game":"test",` + sets + `,"cards":[` + priced + `,` + foil + `],"sealed":[` +
			`{"id":"ab-900","name":"Box","setCode":"AB","externalLinks":{"tcgPlayerId":900},"identifiers":{"tcgplayerProductId":"900"}},` +
			entry + `]}`)
	}
	for _, test := range []struct {
		desc, extra, refused string
	}{
		{"a store id", `,"identifiers":{"mcmId":"731234"}`, ""},
		{"no identifiers", ``, "missing identity"},
		{"empty identifiers", `,"identifiers":{}`, "missing identity"},
		{"only a tcgplayer id", `,"identifiers":{"tcgplayerProductId":"900"}`, "missing identity"},
		{"a tcgplayer id beside a store id", `,"identifiers":{"tcgplayerProductId":"900","mcmId":"1"}`, "missing identity"},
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

// TestSealedLinkAgreesWithItsIdentifiers pins the refusal of a sealed entry
// whose link and identifiers name two products: both are spelled from one
// product id, so only a build's own bug can part them.
func TestSealedLinkAgreesWithItsIdentifiers(t *testing.T) {
	want := map[int][]string{100: {"Normal", "Foil"}}
	doc := func(identifiers string) []byte {
		return envelope(`{"game":"test",` + sets + `,"cards":[` + priced + `,` + foil + `],"sealed":[` +
			`{"id":"ab-900","name":"Box","setCode":"AB","externalLinks":{"tcgPlayerId":900},"identifiers":` + identifiers + `}]}`)
	}
	if _, err := Datastore(doc(`{"tcgplayerProductId":"900","mcmId":"1"}`), want, rules); err != nil {
		t.Errorf("agreeing: %v", err)
	}
	if _, err := Datastore(doc(`{"mcmId":"1"}`), want, rules); err != nil {
		t.Errorf("no tcgplayer identifier: %v", err)
	}
	_, err := Datastore(doc(`{"tcgplayerProductId":"901","mcmId":"1"}`), want, rules)
	if err == nil || !strings.Contains(err.Error(), "links product 900 but its identifiers name 901") {
		t.Errorf("disagreeing: %v", err)
	}
}

// TestCardIdentifiers pins that a card's identifiers hold what its links
// hold, name for name and value for value.
func TestCardIdentifiers(t *testing.T) {
	for _, test := range []struct {
		desc, entry, refused string
	}{
		{"agreeing", `{"id":"a","externalLinks":{"tcgPlayerId":100,"cardmarketId":7},"identifiers":{"tcgplayerProductId":"100","mcmId":"7"}}`, ""},
		{"both absent", `{"id":"a"}`, ""},
		{"a link no identifier names", `{"id":"a","externalLinks":{"tcgPlayerId":100,"cardmarketId":7},"identifiers":{"tcgplayerProductId":"100"}}`, "card a: identifier mcmId is"},
		{"another value", `{"id":"a","externalLinks":{"tcgPlayerId":100},"identifiers":{"tcgplayerProductId":"101"}}`, `card a: identifier tcgplayerProductId is "101", its links say "100"`},
		{"identifiers with no links", `{"id":"a","identifiers":{"mcmId":"7"}}`, "card a: identifier mcmId"},
		{"links with no identifiers", `{"id":"a","externalLinks":{"tcgPlayerId":100}}`, "card a: identifier tcgplayerProductId"},
		{"a number value", `{"id":"a","externalLinks":{"tcgPlayerId":100},"identifiers":{"tcgplayerProductId":100}}`, "card a: identifier tcgplayerProductId is not a string"},
		{"a string, not an object", `{"id":"a","identifiers":"junk"}`, "card a: identifiers must be a non-empty object"},
		{"an array, not an object", `{"id":"a","identifiers":[]}`, "card a: identifiers must be a non-empty object"},
		{"an empty object", `{"id":"a","identifiers":{}}`, "card a: identifiers must be a non-empty object"},
		{"an empty object beside url links", `{"id":"a","externalLinks":{"tcgPlayerUrl":"u"},"identifiers":{}}`, "card a: identifiers must be a non-empty object"},
		{"url links only", `{"id":"a","externalLinks":{"tcgPlayerUrl":"u"}}`, ""},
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

// TestDatastoreRefusesACardWhoseIdentifiersDisagree pins the check on the
// whole document.
func TestDatastoreRefusesACardWhoseIdentifiersDisagree(t *testing.T) {
	want := map[int][]string{100: {"Normal", "Foil"}}
	bad := strings.Replace(foil, `"tcgplayerProductId":"100"`, `"tcgplayerProductId":"999"`, 1)
	data := envelope(`{"game":"test",` + sets + `,"cards":[` + priced + `,` + bad + `],` + sealed + `}`)
	if _, err := Datastore(data, want, rules); err == nil || !strings.Contains(err.Error(), "card ab1_100_foil") {
		t.Errorf("err = %v, want a refusal naming the card", err)
	}
}
