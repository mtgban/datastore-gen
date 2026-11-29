package main

import (
	"maps"
	"strings"
	"testing"
)

func TestIdentifyPublishesWhatTheLinksHold(t *testing.T) {
	full := map[string]any{
		"id": float64(1),
		"externalLinks": map[string]any{
			"tcgPlayerId": 100, "tcgPlayerUrl": "https://example.test/t",
			"cardmarketId": float64(200), "cardmarketUrl": "https://example.test/m",
			"cardTraderId": float64(300), "cardTraderUrl": "https://example.test/c",
			"tcgPlayerExtraIds": []int{101}, "cardmarketExtraIds": []int{201},
		},
	}
	bare := map[string]any{"id": float64(2), "externalLinks": map[string]any{"tcgPlayerUrl": "https://example.test/t"},
		"identifiers": map[string]any{"tcgplayerProductId": "9"}}
	none := map[string]any{"id": float64(3)}
	minted := map[string]any{"id": "tcg-5", "externalLinks": map[string]any{"tcgPlayerId": 5, "cardmarketId": 6}}
	crowded := identify([]any{full, bare, none, minted})

	want := map[string]string{
		"tcgplayerProductId": "100", "mcmId": "200", "cardtraderId": "300",
		"tcgplayerAlternativeProductId": "101", "mcmAlternativeId": "201",
	}
	if got, _ := full["identifiers"].(map[string]string); !maps.Equal(got, want) {
		t.Errorf("full card: identifiers %v, want %v", full["identifiers"], want)
	}
	if _, found := bare["identifiers"]; found {
		t.Errorf("a card with no id kept identifiers %v", bare["identifiers"])
	}
	if _, found := none["identifiers"]; found {
		t.Errorf("a card with no links got identifiers %v", none["identifiers"])
	}
	if got, _ := minted["identifiers"].(map[string]string); got["tcgplayerProductId"] != "5" || got["mcmId"] != "6" {
		t.Errorf("minted card: identifiers %v", minted["identifiers"])
	}
	if len(crowded) != 0 {
		t.Errorf("crowded %v, want none", crowded)
	}
}

func TestIdentifyNamesACrowdedCard(t *testing.T) {
	item := map[string]any{"id": float64(7), "externalLinks": map[string]any{"tcgPlayerId": 1, "tcgPlayerExtraIds": []int{2, 3}}}
	crowded := identify([]any{item})
	if len(crowded) != 1 || crowded[0] != "7" {
		t.Errorf("crowded %v, want [7]", crowded)
	}
	if got, _ := item["identifiers"].(map[string]string); got["tcgplayerAlternativeProductId"] != "2" {
		t.Errorf("identifiers %v, want the first extra", item["identifiers"])
	}
}

func TestReadDocumentRefusesDisagreeingIdentifiers(t *testing.T) {
	const card = `{"id":1,"fullName":"Ariel","setCode":"1","number":"1","externalLinks":{"tcgPlayerId":100},` +
		`"identifiers":%s,"printings":[{"finish":"Normal","id":"1"}]}`
	want := map[int][]string{100: {"Normal"}}
	for _, test := range []struct {
		desc, identifiers, refused string
	}{
		{"agreeing", `{"tcgplayerProductId":"100"}`, ""},
		{"a wrong id", `{"tcgplayerProductId":"101"}`, "identifier tcgplayerProductId"},
		{"a null map", `null`, "identifiers must be a non-empty object"},
	} {
		data := `{"meta":{"date":"2026-10-01","version":"1"},"data":{"sets":{"1":{"name":"X"}},"cards":[` +
			strings.Replace(card, "%s", test.identifiers, 1) + `]}}`
		_, _, err := readDocument([]byte(data), want)
		switch {
		case test.refused == "" && err != nil:
			t.Errorf("%s: refused: %v", test.desc, err)
		case test.refused != "" && (err == nil || !strings.Contains(err.Error(), test.refused)):
			t.Errorf("%s: %v, want a refusal naming %q", test.desc, err, test.refused)
		}
	}
}
