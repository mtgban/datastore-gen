package main

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/mtgban/go-tcgplayer"

	"github.com/mtgban/datastore-gen/internal/emit"
)

// TestDropMintedTwinsKeepsTheSoldCard pins that a minted entry is dropped
// when a priced entry wears its fabId, or its set, padding-blind number and
// name, and kept otherwise.
func TestDropMintedTwinsKeepsTheSoldCard(t *testing.T) {
	entry := func(id, setCode, number, name, fabID string, product int) *emit.Card {
		return &emit.Card{ID: id, SetCode: setCode, Number: number, Name: name,
			ExternalLinks: emit.Links{TCGPlayerID: product, FabID: fabID}}
	}
	kept, dropped := dropMintedTwins([]*emit.Card{
		entry("her0156", "HER", "HER0156", "Ser Boltyn", "HER156", 500),
		entry("m-her156", "HER", "HER156", "ser boltyn", "OTHER", 0),
		entry("m-hnt134", "HNT", "HNT134", "Knife Through Butter", "HER156", 0),
		entry("m-token", "HNT", "HNT200", "Gold", "HNT200", 0),
	})
	var ids []string
	for _, c := range kept {
		ids = append(ids, c.ID)
	}
	if !slices.Equal(ids, []string{"her0156", "m-token"}) || len(dropped) != 2 {
		t.Errorf("kept %v, dropped %q; want the two twins dropped", ids, dropped)
	}
}

// TestPromoSeriesDate pins that the promo series is the promotional group
// holding the most products, not the earliest one or a larger plain set.
func TestPromoSeriesDate(t *testing.T) {
	catalog := tcgplayer.CatalogDump{Groups: []tcgplayer.Group{
		{GroupID: 1, Name: "Welcome Deck", PublishedOn: "2019-08-31T00:00:00"},
		{GroupID: 2, Name: "Promo Cards", PublishedOn: "2019-10-11T00:00:00"},
		{GroupID: 3, Name: "Expansion", PublishedOn: "2020-01-01T00:00:00"},
	}}
	promoted := map[int]bool{1: true, 2: true}
	productsIn := map[int]int{1: 12, 2: 1235, 3: 5000}
	if got := promoSeriesDate(catalog, promoted, productsIn); got != "2019-10-11" {
		t.Errorf("promoSeriesDate = %q, want 2019-10-11", got)
	}
	if got := promoSeriesDate(catalog, map[int]bool{}, productsIn); got != "" {
		t.Errorf("promoSeriesDate with no promotional group = %q, want none", got)
	}
}

// TestMintedSetDateLeavesAnUndatedSetUndated pins that a minted set of promos
// the dataset gives no date, in a catalog with no promotional group, publishes
// no releaseDate, that the dataset's date and the series' still apply, and
// that the series' applies only to a set of promos.
func TestMintedSetDateLeavesAnUndatedSetUndated(t *testing.T) {
	catalog := tcgplayer.CatalogDump{Groups: []tcgplayer.Group{
		{GroupID: 3, Name: "Expansion", PublishedOn: "2020-01-01T00:00:00"},
	}}
	seriesDate := promoSeriesDate(catalog, map[int]bool{}, map[int]int{3: 5000})
	undated := fabSet{ID: "WIN", Name: "Win Pack"}
	encoded, err := json.Marshal(&emit.Set{Name: undated.Name,
		ReleaseDate: mintedSetDate("WIN", undated, true, seriesDate)})
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != `{"name":"Win Pack"}` {
		t.Errorf("undated minted set encodes as %s, want no releaseDate", encoded)
	}

	if got := mintedSetDate("WIN", undated, true, "2019-10-11"); got != "2019-10-11" {
		t.Errorf("mintedSetDate with a promo series = %q, want 2019-10-11", got)
	}
	if got := mintedSetDate("XXX", undated, false, "2019-10-11"); got != "" {
		t.Errorf("mintedSetDate for a set not wholly promos = %q, want none", got)
	}
	dated := fabSet{ID: "WIN", Printings: []struct {
		InitialReleaseDate string `json:"initial_release_date"`
	}{{InitialReleaseDate: "2021-03-05T00:00:00.000Z"}}}
	if got := mintedSetDate("WIN", dated, true, "2019-10-11"); got != "2021-03-05" {
		t.Errorf("mintedSetDate with a dataset date = %q, want 2021-03-05", got)
	}
}

func TestPromoOnlySets(t *testing.T) {
	mintable := map[string][]fabRow{
		"WIN001": {{SetID: "WIN", Rarity: "P"}},
		"WIN002": {{SetID: "WIN", Rarity: "P"}},
		"MIX001": {{SetID: "MIX", Rarity: "P"}},
		"MIX002": {{SetID: "MIX", Rarity: "R"}},
		"UNK001": {{SetID: "UNK", Rarity: "X"}},
	}
	got := promoOnlySets(mintable)
	want := map[string]bool{"WIN": true}
	if !maps.Equal(got, want) {
		t.Errorf("promoOnlySets = %v, want %v", got, want)
	}
}

// TestMintedEntriesSpellAGoldFoil pins that a Gold Cold Foil is minted as the
// catalog sells one, a Cold Foil labelled Golden, and that a cold foil beside
// it at the number keeps the finish plain.
func TestMintedEntriesSpellAGoldFoil(t *testing.T) {
	order := map[string]int{"Normal": 1, "Rainbow Foil": 2, "Cold Foil": 3}
	row := func(foiling string) fabRow {
		return fabRow{ID: "FAB298", SetID: "FAB", Name: "Tide Flippers", Rarity: "P", Edition: "N", Foiling: foiling}
	}
	for _, test := range []struct {
		foilings []string
		want     []string
	}{
		{[]string{"G"}, []string{"fab298_coldfoil Golden"}},
		{[]string{"G", "R"}, []string{"fab298_rainbowfoil ", "fab298_coldfoil Golden"}},
		{[]string{"C", "G"}, []string{"fab298_coldfoil "}},
		{[]string{"?"}, []string{"fab298 "}},
	} {
		var rows []fabRow
		for _, foiling := range test.foilings {
			rows = append(rows, row(foiling))
		}
		entries, _ := mintedEntries(rows, "PR", "Normal", order, nil)
		var got []string
		for _, e := range entries {
			got = append(got, e.ID+" "+e.Variant)
			if golden := slices.Contains(e.PromoTypes, "golden"); golden != (e.Variant != "") {
				t.Errorf("%s: promo types %q beside variant %q", e.ID, e.PromoTypes, e.Variant)
			}
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("foilings %q mint %q, want %q", test.foilings, got, test.want)
		}
	}
}

// TestMintedEntriesCarryThePitch pins that a minted card publishes its pitch
// and its artists, and wears the pitch in its name only where the catalog
// names the card that way.
func TestMintedEntriesCarryThePitch(t *testing.T) {
	pitchNamed := map[string]bool{pitchNameKey("Strong Yield", "Blue"): true, pitchNameKey("Mangle", "Blue"): true}
	for _, test := range []struct {
		name, pitch     string
		want, wantPitch string
	}{
		{"Strong Yield", "3", "Strong Yield (Blue)", "Blue"},
		{"Mangle", "1", "Mangle", "Red"},
		{"Gold", "", "Gold", ""},
	} {
		entries, _ := mintedEntries([]fabRow{
			{ID: "AJV024", Name: test.name, Pitch: test.pitch, Edition: "N", Foiling: "S", Artists: []string{"A"}},
			{ID: "AJV024", Name: test.name, Pitch: test.pitch, Edition: "N", Foiling: "S", Artists: []string{"A", "B"}},
		}, "AJV", "Normal", nil, pitchNamed)
		if len(entries) != 1 {
			t.Fatalf("%s mints %d entries, want 1", test.name, len(entries))
		}
		if e := entries[0]; e.Name != test.want || e.Pitch != test.wantPitch || e.Artist != "A & B" {
			t.Errorf("%s at pitch %q mints %q, pitch %q, artist %q; want %q, %q, \"A & B\"",
				test.name, test.pitch, e.Name, e.Pitch, e.Artist, test.want, test.wantPitch)
		}
	}
}
