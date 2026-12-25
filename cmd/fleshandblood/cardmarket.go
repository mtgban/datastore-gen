package main

import (
	"fmt"
	"log"
	"maps"
	"slices"

	"github.com/mtgban/datastore-gen/internal/emit"
	"github.com/mtgban/datastore-gen/internal/handtable"
)

// cardmarketPrint is a printing Cardmarket sells as a product of its own and
// neither TCGplayer nor the-fab-cube carries, spelled the way the catalog's
// rows of its kind are.
type cardmarketPrint struct {
	name, setCode, number string
	finish, rarity        string
	variant, pitch        string
}

// golden, extended and plain spell the kinds of promo the table holds the way
// TCGplayer's rows of that kind are spelled.
func golden(name, number string) cardmarketPrint {
	return cardmarketPrint{name: name, setCode: "PR", number: number, finish: "Cold Foil", rarity: "Promo", variant: goldenLabel}
}

func extended(name, number, finish, pitch string) cardmarketPrint {
	return cardmarketPrint{name: name, setCode: "PR", number: number, finish: finish, rarity: "Promo", variant: "Extended Art", pitch: pitch}
}

func plain(name, number string) cardmarketPrint {
	return cardmarketPrint{name: name, setCode: "PR", number: number, finish: "Normal", rarity: "Promo"}
}

// cardmarketPrints names those printings by their Cardmarket product. Each is
// told by the number the card prints, read off its picture on CardTrader,
// Star City Games or Cardmarket, or named alike by two of Star City Games,
// Cardmarket and the publisher's own list of promos.
var cardmarketPrints = handtable.New("cardmarketPrints", map[int]cardmarketPrint{
	821689: {name: "Intellect Penalty", setCode: "PR", number: "JDG037", finish: "Cold Foil", rarity: "Promo"},
	890997: plain("Taipanis, Dracai of Judgement", "JDG079"),
	890999: plain("Theryon, Magister of Justice", "JDG081"),
	891001: plain("Brush of Heavenly Rites", "JDG083"),

	921286: {name: "Minerva Themis", setCode: "GEM-24774", number: "GEM219", finish: "Cold Foil", rarity: "Rare"},

	898221: golden("Reaping Blade", "FAB407"),
	901908: golden("Paragon Plate", "FAB444"),
	901911: golden("Third Eye of the Sphinx", "FAB446"),
	901907: golden("Plutonic Starplate", "FAB447"),
	897551: golden("Gauntlet of Sword and Sorcery", "FAB448"),
	900359: golden("Obsidian Fire Vein", "FAB452"),
	917186: golden("Hammerhead, Harpoon Cannon", "FAB453"),
	917187: golden("Aphrodias", "FAB454"),
	917188: golden("Scorpio, Comet Tail", "FAB455"),
	917189: golden("Volzar, Meteor Storm", "FAB456"),
	917191: golden("Calming Gesture", "FAB458"),
	917192: golden("Hooves of the Shadowbeast", "FAB459"),
	917195: golden("Carrion Crown", "FAB462"),
	917196: golden("Embraforged Gauntlet", "FAB463"),

	899323: extended("Glyph Power Spell (Red)", "FAB441", "Rainbow Foil", "Red"),
	906893: extended("Starworld Warning (Yellow)", "FAB468", "Cold Foil", "Yellow"),
	906896: extended("Unbound by Shadow", "FAB508", "Cold Foil", "Red"),
	920998: extended("Blood Harvest", "LGS464", "Cold Foil", ""),

	894896: {name: "Confidence (Marvel)", setCode: "PR", number: "FAB488", finish: "Cold Foil", rarity: "Marvel"},
	722686: {name: "Placeholder Equipment", setCode: "PR", number: "XXX010", finish: "Rainbow Foil", rarity: "Promo"},

	766950: plain("Prism // Soul Shackle", "XXX012/XXX022"),
	766951: plain("Boltyn // Spectral Shield", "XXX013/XXX021"),
	766952: plain("Levia // Hatchet of Mind", "XXX014/XXX020"),
	766953: plain("Chane // Hatchet of Body", "XXX015/XXX019"),
	764332: plain("Iris of Reality // Galaxxi Black", "XXX016/XXX017"),
	766954: plain("Ravenous Meataxe // Spectral Shield", "XXX018/XXX021"),
})

// mintCardmarketPrints mints each of cardmarketPrints with its product's id as
// its only price. A row stands down, unused, once either source prints its card
// at its number, whatever finish it gives: a promo's number is one printing.
func mintCardmarketPrints(cards []*emit.Card, sets map[string]*emit.Set) []*emit.Card {
	at := func(setCode, number, name string) string {
		return twinKey(setCode, number, bareName(name))
	}
	held := map[string]string{}
	for _, entry := range cards {
		held[at(entry.SetCode, entry.Number, entry.Name)] = entry.ID
	}
	var minted int
	for _, id := range slices.Sorted(maps.Keys(cardmarketPrints.Rows())) {
		row := cardmarketPrints.Rows()[id]
		if sets[row.setCode] == nil {
			log.Printf("cardmarket: %d is %s in set %s, which this build has not; not minted", id, row.number, row.setCode)
			continue
		}
		if other, found := held[at(row.setCode, row.number, row.name)]; found {
			log.Printf("cardmarket: %d is %s %q, which %s already carries; the hand row stands down", id, row.number, row.name, other)
			continue
		}
		cardmarketPrints.Use(id)
		entry := &emit.Card{
			ID:            fmt.Sprintf("%s_mkm%d%s", emit.IDStem(row.number), id, emit.FinishSuffix(row.finish)),
			Name:          row.name,
			SetCode:       row.setCode,
			Number:        row.number,
			Rarity:        row.rarity,
			Finish:        row.finish,
			Pitch:         row.pitch,
			ExternalLinks: emit.Links{CardmarketID: id},
		}
		if row.variant != "" {
			entry.Variant = row.variant
			entry.PromoTypes = emit.Lowered([]string{row.variant})
		}
		cards = append(cards, entry)
		minted++
	}
	log.Printf("cardmarket: %d printings only Cardmarket sells minted by hand", minted)
	return cards
}
