package main

import (
	"cmp"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"

	"github.com/mtgban/datastore-gen/internal/emit"
	"github.com/mtgban/datastore-gen/internal/handtable"
)

// cardmarketPrint is a printing Cardmarket sells as a product of its own and
// TCGplayer does not: the collector number and rarity it prints, and what
// tells it apart from a row at that number. A card with no row at the number
// names itself.
type cardmarketPrint struct {
	number, rarity string
	variant        string
	promoTypes     []string
	name           string
}

// qualifier is the stamp of a World Championship Qualifier prize copy, as
// TCGplayer labels the one it sells, Blue-Eyes White Dragon 25YC-ENP01.
func qualifier(number string) cardmarketPrint {
	return cardmarketPrint{number: number, variant: "World Championship Qualifier", promoTypes: []string{"worldchampionship"}}
}

// cardmarketPrints names those printings by their Cardmarket product. The 2025
// Championship V.1 products are the Qualifier copies of the YCS ones TCGplayer
// sells; CardTrader's blueprints give the rest their rarity.
var cardmarketPrints = handtable.New("cardmarketPrints", map[int]cardmarketPrint{
	829741: qualifier("25YC-EN002"), // Effect Veiler
	829742: qualifier("25YC-EN003"), // Card Trooper
	829744: qualifier("25YC-ENP02"), // Cyber Dragon
	829745: qualifier("25YC-ENP03"), // Blackwing - Gale the Whirlwind
	829746: qualifier("25YC-ENP04"), // Gagaga Magician
	829747: qualifier("25YC-ENP05"), // Dante, Traveler of the Burning Abyss
	829748: qualifier("25YC-ENP06"), // D/D/D Wave High King Caesar
	829750: qualifier("25YC-ENP07"), // The Arrival Cyberse @Ignister
	829751: qualifier("25YC-ENP08"), // Charge of the Light Brigade
	829752: qualifier("25YC-ENP09"), // Shaddoll Fusion
	829753: qualifier("25YC-ENP10"), // Pot of Desires

	829739: {number: "25YC-EN001", rarity: "Super Rare", name: "Anotherverse Stratios"},
	829740: {number: "25YC-EN001", rarity: "Ultra Rare", name: "Anotherverse Stratios"},
	104532: {number: "DOD-EN001", rarity: "Secret Rare"}, // Mesmeric Control
})

// mintCardmarketPrints mints each of cardmarketPrints with its product's id as
// its only price, taking the name, set, finish, kind of card and passcode from the
// card's row at the number, or from YGOPRODeck where there is none. A row
// stands down where a product already sells the printing.
func mintCardmarketPrints(cards []*emit.Card, ygoCards []ygoCard) []*emit.Card {
	byNumber := map[string][]*emit.Card{}
	bySet := map[string]*emit.Card{}
	for _, entry := range cards {
		byNumber[entry.Number] = append(byNumber[entry.Number], entry)
		if _, seen := bySet[entry.SetCode]; !seen {
			bySet[entry.SetCode] = entry
		}
	}
	byName := map[string]ygoCard{}
	for _, c := range ygoCards {
		byName[c.Name] = c
	}

	var minted []*emit.Card
	for _, id := range slices.Sorted(maps.Keys(cardmarketPrints.Rows())) {
		row := cardmarketPrints.Rows()[id]
		siblings := byNumber[row.number]
		var from *emit.Card
		sold := false
		for _, entry := range siblings {
			if row.name != "" && entry.Name != row.name {
				continue
			}
			if entry.Rarity == cmp.Or(row.rarity, entry.Rarity) && entry.Variant == row.variant {
				sold = true
			}
			if from == nil || entry.Variant == "" {
				from = entry
			}
		}
		if sold {
			log.Printf("cardmarket: %d is %s %s, which a product sells; the hand row stands down", id, row.number, row.variant)
			continue
		}
		entry := &emit.Card{
			Number:        row.number,
			Rarity:        row.rarity,
			Variant:       row.variant,
			PromoTypes:    row.promoTypes,
			ExternalLinks: emit.Links{CardmarketID: id},
		}
		if from != nil {
			entry.Name, entry.SetCode, entry.Finish = from.Name, from.SetCode, from.Finish
			entry.Rarity = cmp.Or(row.rarity, from.Rarity)
			entry.Type, entry.Attribute = from.Type, from.Attribute
			entry.ExternalLinks.KonamiID = from.ExternalLinks.KonamiID
		} else {
			setCode, _, _ := strings.Cut(row.number, "-")
			set, held := bySet[setCode]
			card, known := byName[row.name]
			if !held || !known {
				log.Printf("cardmarket: %d is %s %q, with no row of its set or no card of its name; not minted", id, row.number, row.name)
				continue
			}
			entry.Name, entry.SetCode, entry.Finish = row.name, setCode, set.Finish
			entry.Type, entry.Attribute = card.Type, card.Attribute
			entry.ExternalLinks.KonamiID = card.ID
		}
		cardmarketPrints.Use(id)
		entry.ID = fmt.Sprintf("%s_mkm%d%s", emit.IDStem(row.number), id, emit.FinishSuffix(entry.Finish))
		minted = append(minted, entry)
	}
	log.Printf("cardmarket: %d printings only Cardmarket sells minted by hand", len(minted))
	return append(cards, minted...)
}
