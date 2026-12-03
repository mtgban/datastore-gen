package main

import (
	"maps"
	"slices"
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
	if crowded := identify([]any{full, bare, none, minted}); len(crowded) != 0 {
		t.Errorf("crowded %v, want none", crowded)
	}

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
	for _, item := range []map[string]any{full, bare, none, minted} {
		if links, found := item["externalLinks"]; found {
			t.Errorf("card %v kept its links %v", item["id"], links)
		}
	}
}

func TestClaimExtraTakesOneAndLeavesTheRestToMint(t *testing.T) {
	c := &card{links: map[string]any{}}
	matched := map[int]bool{}
	if n := claimExtra(c, []int{11, 12}, matched); n != 1 {
		t.Errorf("claimExtra recorded %d, want 1", n)
	}
	if got, _ := c.links["tcgPlayerExtraIds"].([]int); !slices.Equal(got, []int{11}) {
		t.Errorf("extra ids %v, want [11]", c.links["tcgPlayerExtraIds"])
	}
	if !matched[11] || matched[12] {
		t.Errorf("matched %v, want 11 only, so 12 is minted", matched)
	}
	item := map[string]any{"id": float64(7), "externalLinks": c.links}
	c.links["tcgPlayerId"] = 1
	identify([]any{item})
	if got, _ := item["identifiers"].(map[string]string); got["tcgplayerAlternativeProductId"] != "11" {
		t.Errorf("identifiers %v, want the one extra", item["identifiers"])
	}
}

func TestIdentifyReportsACardListingTwoIds(t *testing.T) {
	one := map[string]any{"id": float64(1), "externalLinks": map[string]any{"tcgPlayerExtraIds": []int{11}}}
	two := map[string]any{"id": float64(2), "externalLinks": map[string]any{"tcgPlayerExtraIds": []int{21, 22}}}
	if crowded := identify([]any{one, two}); !slices.Equal(crowded, []string{"2"}) {
		t.Errorf("crowded %v, want [2]", crowded)
	}
	if got, _ := two["identifiers"].(map[string]string); got["tcgplayerAlternativeProductId"] != "21" {
		t.Errorf("identifiers %v, want the first extra", two["identifiers"])
	}
}

func TestReadDocumentRefusesBadIdentifiers(t *testing.T) {
	const card = `{"id":1,"fullName":"Ariel","setCode":"1","number":"1",%s` +
		`"identifiers":%s,"printings":[{"finish":"Normal","id":"1"}]}`
	want := map[int][]string{100: {"Normal"}}
	for _, test := range []struct {
		desc, links, identifiers, refused string
	}{
		{"fine", "", `{"tcgplayerProductId":"100"}`, ""},
		{"links still published", `"externalLinks":{"tcgPlayerId":100},`, `{"tcgplayerProductId":"100"}`, "externalLinks is no longer published"},
		{"a number for an id", "", `{"tcgplayerProductId":100}`, "identifier tcgplayerProductId is not a string"},
		{"a null map", "", `null`, "identifiers must be a non-empty object"},
	} {
		body := strings.Replace(strings.Replace(card, "%s", test.links, 1), "%s", test.identifiers, 1)
		data := `{"meta":{"date":"2026-10-01","version":"1"},"data":{"sets":{"1":{"name":"X"}},"cards":[` + body + `]}}`
		_, _, err := readDocument([]byte(data), want)
		switch {
		case test.refused == "" && err != nil:
			t.Errorf("%s: refused: %v", test.desc, err)
		case test.refused != "" && (err == nil || !strings.Contains(err.Error(), test.refused)):
			t.Errorf("%s: %v, want a refusal naming %q", test.desc, err, test.refused)
		}
	}
}
