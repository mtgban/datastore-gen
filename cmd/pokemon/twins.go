package main

import (
	"log"
	"maps"
	"slices"
	"strings"

	"github.com/mtgban/datastore-gen/internal/emit"
	"github.com/mtgban/datastore-gen/internal/handtable"
)

// identityKey is a name and number reduced to what makes two spellings of
// one card the same card: the catalog's marks, no case, no punctuation, no
// padding, and a basic energy named with the word or without. It is what the
// mint asks before adding a card, and the answer has to be insensitive to
// every way the two sources differ in writing it down.
func identityKey(name, number string) string {
	folded := latinAccents.Replace(strings.ToLower(catalogSpelling(name)))
	var out strings.Builder
	for _, r := range folded {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			out.WriteRune(r)
		}
	}
	key := out.String()
	if strings.HasSuffix(key, "energy") {
		key = strings.TrimPrefix(key, "basic")
	}
	return key + "|" + unpad(number)
}

// renumberedSets are the tcgdex sets that hold the catalog's own cards
// under a numbering of their own, so the number cannot be asked and the
// name has to answer alone, both when a product looks for its card and when
// a card looks for the product selling it. Named rather than detected: a
// set-wide numbering disagreement looks exactly like a set of genuinely new
// cards until someone reads both.
//
// Both are reprints numbered in a run of their own where the catalog numbers
// each by the card it reprints: Celebrations' Blastoise is CC001 upstream
// and 2 here, the 30th Celebration's Charizard 001 and 4/102.
var renumberedSets = handtable.New("renumberedSets", map[string]bool{
	"cel25cc": true, // Celebrations: Classic Collection
	"30th-c":  true, // 30th Celebration: Classic Collection
})

// joinKey is what a product and its tcgdex card share within a set: the
// number with its padding off, or the name where the set is renumbered.
func joinKey(setID, name, number string) string {
	if renumberedSets.Has(setID) {
		return setID + "|" + identityKey(name, "")
	}
	return setID + "|" + unpad(number)
}

// shadowShare is how much of a tcgdex set has to be the catalog's already
// for the set to be the catalog's under another name. The sets it refuses sit
// at 96% and above (docs/pokemon-tcgdex-twins.md).
const shadowShare = 0.5

// shadow is the catalog set holding most of a tcgdex set's uncarried cards.
type shadow struct {
	group string
	share float64
	cards int
}

// shadowsOf finds the tcgdex sets whose uncarried cards the catalog already
// sells under another set. A join fails wherever the two sources cut a set
// differently: tcgdex files a trainer kit as one set per mascot where
// TCGplayer files the pair as one group, and files a Radiant Collection
// inside its parent set where TCGplayer gives it a group of its own.
//
// The test is at the set level on purpose. A card-level one refuses real
// cards: a McDonald's Pikachu and a Forbidden Light Pikachu can share a name
// and a number and be different cards. A whole tcgdex set whose cards are
// the cards of one catalog group is not a coincidence. Every set holding an
// identity counts, since "Pikachu 5" alone is in four of them.
func shadowsOf(mintable []*tcgdexCard, priced map[string][]string) map[string]shadow {
	printingsIn := map[string]map[string]bool{}
	twinsIn := map[string]map[string]int{}
	for _, card := range mintable {
		set := card.Set.ID
		if printingsIn[set] == nil {
			printingsIn[set] = map[string]bool{}
			twinsIn[set] = map[string]int{}
		}
		key := identityKey(card.Name, emit.QueryNumber(card.LocalID))
		if printingsIn[set][key] {
			continue
		}
		printingsIn[set][key] = true
		for _, code := range priced[key] {
			twinsIn[set][code]++
		}
	}
	shadows := map[string]shadow{}
	for set, counts := range twinsIn {
		var best string
		var n int
		for code, c := range counts {
			if c > n || (c == n && code < best) {
				best, n = code, c
			}
		}
		total := len(printingsIn[set])
		if best == "" {
			continue
		}
		if share := float64(n) / float64(total); share >= shadowShare {
			shadows[set] = shadow{group: best, share: share, cards: total}
		}
	}
	return shadows
}

// refuseTwins leaves out of the cards to mint every one the catalog already
// sells, whichever set it files it in: an unpriced twin splits one printing's
// identity, so a listing could land on either and only one carries a price.
//
// setCode is the set each tcgdex set's cards are filed under, and joined the
// tcgdex sets a group joined. A set no group joined is refused whole when it
// is shadowed, since what does not match is the same kit spelled another way.
// What is left of a joined set is the few cards its own group does not sell,
// so there each card answers for itself.
func refuseTwins(mintable []*tcgdexCard, cards []*emit.Card, setCode map[string]string, joined map[string]bool) []*tcgdexCard {
	// The sets selling each identity, and the numbers each name wears in a
	// set, for the two cases the identity cannot see: a set the catalog
	// numbers its own way, and a name it sells without a number at all.
	priced := map[string][]string{}
	pricedTotals := map[string]map[string]bool{}
	printedTotals := map[string]map[string]bool{}
	numbersOf := map[string]map[string]map[string]bool{}
	for _, e := range cards {
		key, name, total := identityKey(e.Name, e.Number), identityKey(e.Name, ""), unpad(e.Total)
		if !slices.Contains(priced[key], e.SetCode) {
			priced[key] = append(priced[key], e.SetCode)
		}
		if pricedTotals[key] == nil {
			pricedTotals[key] = map[string]bool{}
		}
		pricedTotals[key][total] = true
		if printedTotals[e.SetCode] == nil {
			printedTotals[e.SetCode] = map[string]bool{}
			numbersOf[e.SetCode] = map[string]map[string]bool{}
		}
		printedTotals[e.SetCode][total] = true
		if numbersOf[e.SetCode][name] == nil {
			numbersOf[e.SetCode][name] = map[string]bool{}
		}
		numbersOf[e.SetCode][name][e.Number] = true
	}
	// soldElsewhere reports whether another set sells a joined set's card.
	// A number led by a digit is the same card only beside a total the set
	// prints: Hex Maniac 075a/098 is Ancient Origins' 75a, and a promo set
	// printing no total has no 105/190. A lettered one names its own run.
	soldElsewhere := func(card *tcgdexCard) bool {
		number := emit.QueryNumber(card.LocalID)
		key := identityKey(card.Name, number)
		if number == "" || number[0] < '0' || number[0] > '9' {
			return len(priced[key]) > 0
		}
		for total := range pricedTotals[key] {
			if printedTotals[setCode[card.Set.ID]][total] {
				return true
			}
		}
		return false
	}

	shadows := shadowsOf(mintable, priced)
	var kept []*tcgdexCard
	var elsewhere []string
	var renumbered, unnumbered, twins int
	for _, card := range mintable {
		set := card.Set.ID
		if _, shadowing := shadows[set]; shadowing && !joined[set] {
			twins++
			continue
		}
		if joined[set] && soldElsewhere(card) {
			elsewhere = append(elsewhere, card.ID)
			continue
		}
		name := identityKey(card.Name, "")
		sold := numbersOf[setCode[set]]
		switch {
		// A set the catalog numbers its own way: the name is all there is
		// to go on, and either side may write more of it, "Palkia" for
		// "Palkia LV.X".
		case renumberedSets.Has(set) && soldAs(sold, card.Name):
			renumbered++
			continue
		// A name the catalog sells with no collector number at all. Nothing
		// can be told apart by number, so a name it already sells is the
		// same card. Only where no printing of that name carries one: a
		// name sold both ways - "Pikachu" in the promo drawers, at six
		// numbers and at none - says nothing either way.
		case len(sold[name]) == 1 && sold[name][""]:
			unnumbered++
			continue
		}
		kept = append(kept, card)
	}
	for _, set := range slices.Sorted(maps.Keys(shadows)) {
		if sh := shadows[set]; !joined[set] {
			log.Printf("minted: tcgdex set %q is %.0f%% the catalog's %q; its %d printings are not minted",
				set, 100*sh.share, sh.group, sh.cards)
		}
	}
	if twins > 0 {
		log.Printf("minted: %d tcgdex cards refused as twins of a product the catalog already sells", twins)
	}
	if len(elsewhere) > 0 {
		log.Printf("minted: %d refused as cards of a joined set the catalog sells in another: %s",
			len(elsewhere), strings.Join(elsewhere, ", "))
	}
	if renumbered > 0 {
		log.Printf("minted: %d refused as the catalog's own cards under a numbering of their own", renumbered)
	}
	if unnumbered > 0 {
		log.Printf("minted: %d refused as names the catalog sells with no collector number to tell them apart", unnumbered)
	}
	return kept
}

// soldAs reports whether a set sells a name, whole or as the start of a
// longer one.
func soldAs(sold map[string]map[string]bool, name string) bool {
	stem := strings.TrimSuffix(identityKey(name, ""), "|")
	for key := range sold {
		if strings.HasPrefix(key, stem) {
			return true
		}
	}
	return false
}
