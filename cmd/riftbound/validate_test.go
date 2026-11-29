package main

import (
	"maps"
	"strings"
	"testing"

	"github.com/mtgban/datastore-gen/internal/baseline"
	"github.com/mtgban/datastore-gen/internal/validate"
)

// TestSharedChecksReadRiftbound pins that the gallery, read one printing at a
// time, is held to the shared checks: each case breaks one thing in a file
// that otherwise passes.
func TestSharedChecksReadRiftbound(t *testing.T) {
	const (
		jinx = `{"id":"ogn-001-298","name":"Jinx","publicCode":"OGN-001/298","number":"1","setCode":"OGN","image":"https://example.test/jinx.png","identifiers":{"tcgplayerProductId":"100"},` +
			`"printings":[{"finish":"Normal","id":"ogn-001-298"},{"finish":"Foil","id":"ogn-001-298_foil"}]}`
		box = `{"id":"ogn-box","name":"Booster Box","setCode":"OGN","identifiers":{"tcgplayerProductId":"900"}}`
	)
	want := map[int][]string{100: {"Foil", "Normal"}}
	file := func(blade, cards, sealed string) []byte {
		return []byte(`{"meta":{"date":"2026-10-01","version":"1"},"data":{"pageProps":{"page":{"blades":[{"type":"` + blade +
			`","sets":{"items":[{"id":"OGN","name":"Origins"}]},"cards":{"items":[` + cards + `]},"sealed":{"items":[` + sealed + `]}}]}}}}`)
	}
	for _, test := range []struct {
		desc, data, refused string
	}{
		{"a clean gallery", string(file("riftboundCardGallery", jinx, box)), ""},
		{"a printing filed with no number", string(file("riftboundCardGallery", strings.Replace(jinx, `"publicCode":"OGN-001/298","number":"1",`, ``, 1), box)), ""},
		{"no card gallery", string(file("somethingElse", jinx, box)), "no card gallery blade"},
		{"a card in a set the file lacks", string(file("riftboundCardGallery", strings.Replace(jinx, `"setCode":"OGN"`, `"setCode":"SFD"`, 1), box)), "unknown set SFD"},
		{"a finish the skus do not sell", string(file("riftboundCardGallery", strings.Replace(jinx, `,{"finish":"Foil","id":"ogn-001-298_foil"}`, ``, 1), box)), "skus carry [Foil Normal]"},
		{"a card still carrying its links", string(file("riftboundCardGallery", strings.Replace(jinx, `"identifiers"`, `"externalLinks":{"tcgPlayerId":100},"identifiers"`, 1), box)), "externalLinks is no longer published"},
		{"a sealed product still carrying its links", string(file("riftboundCardGallery", jinx, strings.Replace(box, `"identifiers"`, `"externalLinks":{"tcgPlayerId":900},"identifiers"`, 1))), "externalLinks is no longer published"},
		{"a number with a space", string(file("riftboundCardGallery", strings.Replace(jinx, `"number":"1"`, `"number":"1 a"`, 1), box)), "collector number a query cannot carry"},
		{"a sealed id a printing wears", string(file("riftboundCardGallery", jinx, strings.Replace(box, "ogn-box", "ogn-001-298", 1))), "duplicate id ogn-001-298"},
	} {
		document, _, _, _, _, err := readDocument([]byte(test.data))
		if err == nil {
			_, err = validate.Check(document, want, validationRules())
		}
		switch {
		case test.refused == "" && err != nil:
			t.Errorf("%s: refused: %v", test.desc, err)
		case test.refused != "" && (err == nil || !strings.Contains(err.Error(), test.refused)):
			t.Errorf("%s: %v, want a refusal naming %q", test.desc, err, test.refused)
		}
	}
}

// TestCountLeavesOutWhatOnlyTheSealedIDsList pins the baseline count of the
// gallery: a sealed product only the sealed ids list is not counted, so a
// build without the file does not read as one that lost it.
func TestCountLeavesOutWhatOnlyTheSealedIDsList(t *testing.T) {
	data := []byte(`{"meta":{"date":"2026-11-27","version":"1"},"data":{"pageProps":{"page":{"blades":[{"type":"riftboundCardGallery",` +
		`"cards":{"items":[{"id":"unl-001-219","set":{"value":{"id":"UNL"}},"identifiers":{"tcgplayerProductId":"100"}}]},` +
		`"sealed":{"items":[{"id":"unl-900","identifiers":{"tcgplayerProductId":"900","mcmId":"1"}},` +
		`{"id":"unl-booster-box-chinese","identifiers":{"mcmId":"2"}}]}}]}}}}`)
	got, err := countDatastore(data)
	if err != nil {
		t.Fatal(err)
	}
	if got.Cards != 1 || got.Sealed != 1 {
		t.Errorf("countDatastore = %d cards, %d sealed, want 1 and 1", got.Cards, got.Sealed)
	}
}

// TestCountReadsEveryShape pins that the baseline count, which reads the
// file published last night, counts it the same in the older shape, in both
// and in the new one.
func TestCountReadsEveryShape(t *testing.T) {
	const links = `"externalLinks":{"tcgPlayerId":100}`
	const ids = `"identifiers":{"tcgplayerProductId":"100"}`
	var want baseline.Counts
	for i, held := range []string{links, links + "," + ids, ids} {
		data := []byte(`{"meta":{"date":"2026-11-27","version":"1"},"data":{"pageProps":{"page":{"blades":[{"type":"riftboundCardGallery",` +
			`"cards":{"items":[{"id":"unl-001-219","set":{"value":{"id":"UNL"}},` + held + `}]},` +
			`"sealed":{"items":[{"id":"unl-900",` + strings.Replace(held, "100", "900", 1) + `}]}}]}}}}`)
		got, err := countDatastore(data)
		if err != nil {
			t.Fatal(err)
		}
		if got.Cards != 1 || got.Sealed != 1 || got.BySet["UNL"] != 1 || len(got.Where) != 1 {
			t.Errorf("shape %d: counts %+v", i, got)
		}
		if i == 0 {
			want = got
		} else if !maps.Equal(got.Where, want.Where) || !maps.Equal(got.BySet, want.BySet) {
			t.Errorf("shape %d: counts %+v, want %+v", i, got, want)
		}
	}
	if _, found := want.Where["tcg:100:"]; !found {
		t.Errorf("identity %v, want the card's product", want.Where)
	}
}
