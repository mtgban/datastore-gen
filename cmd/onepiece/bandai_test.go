package main

import (
	"maps"
	"testing"

	tcgplayer "github.com/mtgban/go-tcgplayer"
)

// TestJoinBandai pins which of the list's printings a product is: the ids of
// its own pack only, told apart by kind where the pack holds several and by
// nothing but the rarity where a lone product faces a lone id.
func TestJoinBandai(t *testing.T) {
	const op02, st15, prb01, promos = 1, 2, 3, 4
	groupKeys := map[int]string{op02: "OP02", st15: "ST15", prb01: "PRB01", promos: "OPPR"}
	packSet := map[string]string{"102": "OP02", "15": "ST15", "301": "PRB01"}
	rarityNames := map[string]string{"R": "Rare", "SR": "Super Rare"}

	type product struct {
		id, group int
		name      string
	}
	for _, test := range []struct {
		desc     string
		products []product
		list     map[string]punkCard
		want     map[int]string
	}{
		{
			"a kind each in the number's own set",
			[]product{{10, op02, "Jozu"}, {11, op02, "Jozu (Parallel)"}, {12, op02, "Jozu (Reprint)"}},
			map[string]punkCard{
				"OP02-008": {PackID: "102"}, "OP02-008_p1": {PackID: "102"}, "OP02-008_r1": {PackID: "102"},
			},
			map[int]string{10: "OP02-008", 11: "OP02-008_p1", 12: "OP02-008_r1"},
		},
		{
			"a starter deck's reprint sold under the plain name",
			[]product{{10, op02, "Jozu"}, {20, st15, "Jozu"}},
			map[string]punkCard{
				"OP02-008": {PackID: "102", Rarity: "SuperRare"}, "OP02-008_r1": {PackID: "15", Rarity: "SuperRare"},
			},
			map[int]string{10: "OP02-008", 20: "OP02-008_r1"},
		},
		{
			"a manga art the list calls a reprint",
			[]product{{30, prb01, "Jozu (Manga)"}},
			map[string]punkCard{"OP02-008_r1": {PackID: "301", Rarity: "SuperRare"}},
			map[int]string{30: "OP02-008_r1"},
		},
		{
			"a lone product facing an id of another rarity",
			[]product{{20, st15, "Jozu"}},
			map[string]punkCard{"OP02-008_r1": {PackID: "15", Rarity: "Special"}},
			map[int]string{},
		},
		{
			"two products facing one id",
			[]product{{30, prb01, "Jozu (Manga)"}, {31, prb01, "Jozu (Alternate Art)"}},
			map[string]punkCard{"OP02-008_r1": {PackID: "301", Rarity: "SuperRare"}},
			map[int]string{},
		},
		{
			"one product facing two ids of the other kind",
			[]product{{30, prb01, "Jozu"}},
			map[string]punkCard{
				"OP02-008_r1": {PackID: "301", Rarity: "SuperRare"}, "OP02-008_r2": {PackID: "301", Rarity: "SuperRare"},
			},
			map[int]string{},
		},
		{
			"a variant facing the bare id alone",
			[]product{{20, st15, "Jozu (Reprint)"}},
			map[string]punkCard{"OP02-008": {PackID: "15", Rarity: "SuperRare"}},
			map[int]string{},
		},
		{
			"a promo no pack is labelled for",
			[]product{{40, promos, "Jozu (Judge Pack Vol. 1)"}},
			map[string]punkCard{"OP02-008_p1": {PackID: "901", Rarity: "SuperRare"}},
			map[int]string{},
		},
		{
			"a Japanese printing",
			[]product{{20, st15, "Jozu (Japanese)"}},
			map[string]punkCard{"OP02-008_r1": {PackID: "15", Rarity: "SuperRare"}},
			map[int]string{},
		},
	} {
		t.Run(test.desc, func(t *testing.T) {
			byNumber := map[string][]*single{}
			for _, p := range test.products {
				s := decompose(tcgplayer.Product{
					ProductID: p.id, GroupID: p.group, Name: p.name,
					ExtendedData: []tcgplayer.ExtendedField{{Name: "Rarity", Value: "SR"}},
				}, "OP02-008")
				byNumber["OP02-008"] = append(byNumber["OP02-008"], &s)
			}
			got, _ := joinBandai(byNumber, groupKeys, test.list, packSet, rarityNames)
			if !maps.Equal(got, test.want) {
				t.Errorf("joinBandai = %v, want %v", got, test.want)
			}
		})
	}
}
