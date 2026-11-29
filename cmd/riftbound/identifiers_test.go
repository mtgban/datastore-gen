package main

import (
	"maps"
	"strings"
	"testing"
)

func TestStampLinksPublishesTheProductUnderIdentifiers(t *testing.T) {
	item := map[string]any{"tcgplayerProductId": float64(100), "identifiers": map[string]string{"mcmId": "1"}}
	stampLinks(item)
	if _, found := item["externalLinks"]; found {
		t.Errorf("an item with a product published its links %v", item["externalLinks"])
	}
	if got, _ := item["identifiers"].(map[string]string); !maps.Equal(got, map[string]string{"tcgplayerProductId": "100"}) {
		t.Errorf("identifiers %v", item["identifiers"])
	}

	bare := map[string]any{"identifiers": map[string]string{"mcmId": "1"}}
	stampLinks(bare)
	for _, key := range []string{"externalLinks", "identifiers"} {
		if _, found := bare[key]; found {
			t.Errorf("an item with no product published %s", key)
		}
	}
}

func TestReadDocumentRefusesBadIdentifiers(t *testing.T) {
	const card = `{"id":"ogn-001-298","name":"Jinx","number":"1","setCode":"OGN",%s` +
		`"identifiers":%s,"printings":[{"finish":"Normal","id":"ogn-001-298"}]}`
	for _, test := range []struct {
		desc, links, identifiers, refused string
	}{
		{"fine", "", `{"tcgplayerProductId":"100"}`, ""},
		{"links still published", `"externalLinks":{"tcgPlayerId":100},`, `{"tcgplayerProductId":"100"}`, "externalLinks is no longer published"},
		{"a number for an id", "", `{"tcgplayerProductId":100}`, "identifier tcgplayerProductId is not a string"},
		{"a null map", "", `null`, "identifiers must be a non-empty object"},
	} {
		body := strings.Replace(strings.Replace(card, "%s", test.links, 1), "%s", test.identifiers, 1)
		data := `{"meta":{"date":"2026-10-01","version":"1"},"data":{"pageProps":{"page":{"blades":[{"type":"riftboundCardGallery",` +
			`"sets":{"items":[{"id":"OGN","name":"Origins"}]},"cards":{"items":[` + body + `]}}]}}}}`
		_, _, _, _, _, err := readDocument([]byte(data))
		switch {
		case test.refused == "" && err != nil:
			t.Errorf("%s: refused: %v", test.desc, err)
		case test.refused != "" && (err == nil || !strings.Contains(err.Error(), test.refused)):
			t.Errorf("%s: %v, want a refusal naming %q", test.desc, err, test.refused)
		}
	}
}
