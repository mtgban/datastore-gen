// Command lorcana-datastore builds the Lorcana datastore file consumed by
// go-mtgban's matcher/lorcana loader: it takes the LorcanaJSON allCards
// payload and merges in what our TCGplayer catalog dump for category 71
// knows and it does not.
//
// Unlike Riftbound, where the official gallery says nothing at all about
// commerce, LorcanaJSON already carries a TCGplayer product id for 99.6% of
// its cards, so the card-side merge is deliberately narrow:
//
//   - it takes a product id upstream put on two cards away from the card
//     the product does not identify, since one printing belongs to one
//     card and a shared id merges two cards' price histories;
//   - it fills the product id on cards that have none, when exactly one
//     unclaimed catalog product matches by name and collector number, or by
//     name and set where neither prints a number;
//   - it records the extra product ids TCGplayer uses for a card's foil,
//     which it sells as a separate product, so a feed keyed on those ids
//     resolves to the card instead of being dropped, and the Cardmarket
//     product selling the same foil, read off the Cardmarket catalog;
//   - it exports the TCGplayer printing names each card is sold under
//     (Normal, Holofoil, Cold Foil), beside LorcanaJSON's own richer foil
//     sub-types, and lets the catalog settle which of them exist.
//
// The catalog decides which finishes a card has; upstream decides what the
// foils are called. A printing TCGplayer prices a sku for is one that
// exists - it is selling it - and upstream saying otherwise cost the card
// its uuid, the loader building them from foilTypes: a card upstream calls
// foil-only got no nonfoil uuid, so every nonfoil listing of it resolved to
// nothing while the shop sold it. Upstream keeps naming the foils, because
// its sub-types ("Silver", "Tempest", "RainbowPillars") are what
// matcher/lorcana's selectFinish resolves storefront wording against and
// TCGplayer, knowing only Normal, Holofoil and Cold Foil, can reproduce
// none of them.
//
// The promotional printings TCGplayer files in their own groups (DLPC, D23,
// D100) are matched onto upstream's own cards wherever the id fill above
// can do it by name and number, because upstream files them under the set
// they belong to and its card is the better one. What no card claims or
// matches is minted here rather than dropped: a product TCGplayer sells is
// a printing that exists, and a datastore leaving it out leaves every
// listing of it unresolvable.
//
// A minted card is filed under the negated product id. LorcanaJSON's ids
// are positive counting numbers, so the negative half of the integer space
// is unmistakably ours and cannot collide with an id upstream publishes
// later however far its numbering runs — which is what kept these products
// out before — and the product a card was minted from reads straight off
// its id. Everything else a minted card carries is the catalog's own word:
// the product name, the group's set code — its abbreviation, or the
// abbreviation with the group id suffixed where an earlier group already
// claimed it, so two groups can never fold onto one set — the collector
// number where there is one and none where there is none, the rarity, the
// printings as foil types, and the language for a printing sold in no
// English sku. The day upstream publishes the real card, its own entry
// claims the product id and the minted one stops being minted.
//
// Sealed products are appended in full: everything the catalog files
// outside the singles type, in a top-level "sealed" array a stock
// LorcanaJSON reader ignores, with a set entry minted for the groups
// LorcanaJSON has no set for.
//
// Card identity is left entirely to LorcanaJSON. Its integer card ids are
// the matcher's uuids and are quoted directly in chart URLs.
//
// The output is the LorcanaJSON payload itself with the extra data merged
// in, so the loader reads it unchanged and a stock LorcanaJSON reader still
// parses it — and it is re-read and structurally verified before being
// written, so a broken upstream payload can never be published.
//
// This repository is deliberately standalone: it produces JSON and depends
// on nothing but the catalog and Cardmarket readers, so a datastore change
// never waits on a go-mtgban release.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"maps"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/mtgban/datastore-gen/internal/build"
	"github.com/mtgban/datastore-gen/internal/emit"
	"github.com/mtgban/datastore-gen/internal/handtable"
	"github.com/mtgban/datastore-gen/internal/sealedids"
	"github.com/mtgban/datastore-gen/internal/validate"
	"github.com/mtgban/go-cardmarket"
	"github.com/mtgban/go-tcgplayer"
)

const (
	// lorcanaCategory is Lorcana's TCGplayer category, the one the catalog
	// dump is expected to carry.
	lorcanaCategory = 71
)

// tcgSingles are the product types single cards are filed under, as the
// catalog names them for this game. Everything else the catalog carries is
// a sealed product: the comparison is against the singles types rather
// than a list of sealed ones, so a type TCGplayer adds later lands on the
// sealed side where it is noticed instead of silently passing as a single.
var tcgSingles = tcgplayer.SinglesProductTypes(lorcanaCategory)

// pricedSingles splits the products the catalog types as a card into the
// ones it prices a sku for, which the entries must carry exactly, and the
// ones it prices nothing for yet, which have no printing to carry until it
// does. The names of the second are for the log.
func pricedSingles(products []tcgplayer.Product, printings map[int][]string) (priced, unpriced map[int]bool, names []string) {
	priced, unpriced = map[int]bool{}, map[int]bool{}
	for _, product := range products {
		if !slices.Contains(tcgSingles, product.ProductType) {
			continue
		}
		if len(printings[product.ProductID]) == 0 {
			unpriced[product.ProductID] = true
			names = append(names, fmt.Sprintf("%q (%d)", product.Name, product.ProductID))
			continue
		}
		priced[product.ProductID] = true
	}
	return priced, unpriced, names
}

// unlinkUnpriced takes the product off an upstream card that names one
// priced in nothing yet, so the card is carried as one TCGplayer sells none
// of until it is, and returns that product; it returns 0 for any other card.
func unlinkUnpriced(c *card, unpriced map[int]bool) int {
	product := c.tcgID
	if product == 0 || !unpriced[product] {
		return 0
	}
	c.tcgID = 0
	delete(c.links, "tcgPlayerId")
	delete(c.links, "tcgPlayerUrl")
	return product
}

// apartRe is the decoration of a listing that shares a card's name and number
// and is another object: its prices must not land on the card.
var apartRe = regexp.MustCompile(`\((?:Errata|Oversized|Serial Numbered)\b|\bExclusive\)`)

// soleListing is the product of a card upstream names none for: the one
// candidate of its name and number, 0 where there are several or the one is
// another object.
func soleListing(candidates []tcgplayer.Product) int {
	if len(candidates) != 1 || apartRe.MatchString(candidates[0].Name) {
		return 0
	}
	return candidates[0].ProductID
}

// foilOnly reports whether every printing a product is sold in is a foil
// one.
func foilOnly(printings []string) bool {
	if len(printings) == 0 {
		return false
	}
	for _, name := range printings {
		if canonicalFinish(name) == finishNonfoil {
			return false
		}
	}
	return true
}

// number reduces a collector number to the loader's canonical form: what
// precedes any "/total" tail, without leading zeros. An all-zero number stays
// "0", because a genuine 0-numbered promo exists.
func number(code string) string {
	code = strings.Split(code, "/")[0]
	trimmed := strings.TrimLeft(code, "0")
	if trimmed == "" && code != "" {
		return "0"
	}
	return trimmed
}

// mintedID is the card id given to a printing upstream does not carry: the
// negated product id. LorcanaJSON's ids are positive counting numbers, so
// the negative half of the space is unmistakably ours and cannot collide
// with an id upstream publishes later, however far its own numbering runs -
// and the product the card was minted from reads straight off it.
func mintedID(productID int) int {
	return -productID
}

// mintedNumber splits a catalog collector number into the integer upstream
// files a card under and the letter tail it calls the card's variant
// ("25a"), reading through the "/total" tail the catalog writes.
//
// A product the catalog files with no number at all parses to 0 here, the
// way an empty string does. That 0 is the parse and not the card, so the
// caller asks whether the catalog wrote a number before spelling one.
func mintedNumber(code string) (int, string) {
	digits := number(code)
	i := 0
	for i < len(digits) && digits[i] >= '0' && digits[i] <= '9' {
		i++
	}
	num, _ := strconv.Atoi(digits[:i])
	return num, digits[i:]
}

// A promo type says what promoted a printing, or what treatment it wears
// beyond what its rarity and its set already say. Three things in this
// category say one, and each is read where it is written:
//
//   - promoSourceCategory, upstream's own word for where a promo came
//     from, on 252 cards;
//   - varnishType, the finish printed over the card, on 302;
//   - the parenthetical a minted product's name carries, which is all
//     there is to read on a printing upstream does not publish at all.
//
// promoGrouping is not one of them. It reads like a label - "P3", "CC1" -
// but the identifier says what it is: a promo is numbered "1/P3" the way a
// normal card is numbered "1/204", and the grouping is the denominator.
// Where a card is numbered is not what promoted it. It is read as the
// denominator instead, by printedTotal.

// printedTotal is the denominator the card's face prints after its number:
// the set's size for a card of the set ("1/204"), and the run's own label
// for a promo ("1/P1"). Upstream writes it in two places and they never
// disagree - promoGrouping on the 185 promos, the leading "N/D" of
// fullIdentifier on all 3242 cards - so either would do for all but seven,
// whose identifier spells the promo number last ("1 TFC • EN • 1/P1") and
// leaves the head with no denominator at all. promoGrouping is read first
// for those seven.
//
// The number alone does not name a card: a set's promos are numbered from
// 1 alongside the set's own cards, and 155 of Lorcana's (set, number) pairs
// named two cards because of it. The total is what tells them apart, which
// is the same thing it does for Pokemon.
func printedTotal(raw map[string]any) string {
	grouping, _ := raw["promoGrouping"].(string)
	if grouping != "" {
		return grouping
	}
	identifier, _ := raw["fullIdentifier"].(string)
	head, _, _ := strings.Cut(identifier, "•")
	_, total, _ := strings.Cut(strings.TrimSpace(head), "/")
	return strings.TrimSpace(total)
}

// nameQualRe finds the parentheticals a minted product's name carries. No
// upstream name has one, so this reads the minted printings alone.
var nameQualRe = regexp.MustCompile(`\(([^)]*)\)`)

// Which piece of a puzzle a card is, which of a numbered run, and how many
// the run holds. Every one of these is the printing's identity rather than
// a promotion: the puzzle inserts are sold as nine cards that make one
// picture, and "Top Left" is which card, not what promoted it.
var (
	piecePlaceRe = regexp.MustCompile(`^(?:Top|Middle|Bottom) (?:Left|Right|Middle|Center)$`)
	pieceCountRe = regexp.MustCompile(`^(?:Version )?\d+ of \d+$`)
	pieceSetRe   = regexp.MustCompile(`^Set of \d+$`)
)

// colorQualRe is a parenthetical naming a color, which is what the card looks
// like ("Ink Drop (Blue)") and promotes nothing.
var colorQualRe = regexp.MustCompile(`^(?:Blue|Amber|Amethyst|Emerald|Ruby|Sapphire|Steel)$`)

// qualTrims are the words a parenthetical ends in that say nothing the rest
// of it does not: the errata version is the errata, and a promo says it is
// one by being filed as one.
var qualTrims = []string{" Promo", " Version"}

// universalVarnishes are the (set, rarity, varnish) triples where every card
// of that rarity in that set wears that varnish. Upstream records the finish
// per card, but it is chosen per rarity: the high gloss is on all 12 of set
// 9's Legendaries and all 18 of its Epics, and the snow hot foil on all 18
// of set 11's Enchanted. A label every card of a rarity carries tells two of
// them apart no better than the rarity does, and only the two that are not
// universal - one Special of set 4, one of set 8 - say anything.
func universalVarnishes(items []any) map[string]bool {
	held := map[string]int{}
	total := map[string]int{}
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		// Over upstream's cards alone. A minted product carries the
		// catalog's rarity and no varnish, and one filed at a varnished
		// rarity - a foreign listing of a set's Legendary - would break
		// the rarity's unanimity and hand every card of it a label.
		if id, known := cardID(item["id"]); known && id < 0 {
			continue
		}
		set, _ := item["setCode"].(string)
		rarity, _ := item["rarity"].(string)
		total[set+"|"+rarity]++
		if varnish, _ := item["varnishType"].(string); varnish != "" {
			held[set+"|"+rarity+"|"+varnish]++
		}
	}
	out := map[string]bool{}
	for key, n := range held {
		if n == total[key[:strings.LastIndex(key, "|")]] {
			out[key] = true
		}
	}
	return out
}

// keptQuals are the labels one parenthetical carries: keptQual's, less a
// number the card already prints ("1/C1"), with the game's own name off the
// front and a prize's placement a label of its own ("Store Championship
// Participant" is the event and which of its prizes).
func keptQuals(qual string) []string {
	qual = strings.TrimPrefix(keptQual(qual), "Disney Lorcana ")
	if qual == "" || numberQualRe.MatchString(qual) {
		return nil
	}
	labels := []string{qual}
	if m := placementRe.FindStringSubmatch(qual); m != nil {
		labels = []string{m[1], m[2]}
	}
	for i, label := range labels {
		if respelled, found := qualSpellings.Get(label); found {
			labels[i] = respelled
		}
	}
	return labels
}

// numberQualRe is a parenthetical that is the card's number, with or
// without the run it is numbered in.
var numberQualRe = regexp.MustCompile(`^\d+[a-z]?(?:/[A-Za-z0-9]+)?$`)

// placementRe splits a prize's placement off the event that handed it out.
var placementRe = regexp.MustCompile(`^(.+?) (Participant|Top \d+)$`)

// qualSpellings fold TCGplayer's odd spelling of a label into the one its
// other products use: 1 of 8 Store Championship prizes on 2026-09-25.
var qualSpellings = handtable.New("qualSpellings", map[string]string{"Store Champion": "Store Championship"})

// keptQual is the label a parenthetical holds, empty where it holds none.
func keptQual(qual string) string {
	qual = strings.TrimSpace(qual)
	if qual == "" || piecePlaceRe.MatchString(qual) ||
		pieceCountRe.MatchString(qual) || pieceSetRe.MatchString(qual) || colorQualRe.MatchString(qual) {
		return ""
	}
	// foilTypes names the finish already, on this very card - whichever of
	// the catalog's foils the qualifier spells.
	if canonicalFinish(qual) == finishFoil {
		return ""
	}
	for _, trim := range qualTrims {
		if len(qual) > len(trim) && strings.EqualFold(qual[len(qual)-len(trim):], trim) {
			qual = qual[:len(qual)-len(trim)]
		}
	}
	return strings.TrimSpace(qual)
}

// promoTypesOf reads a card's labels off the three fields that carry one,
// lowercased the way every other datastore here spells a promo type, and
// with no label written twice.
func promoTypesOf(item map[string]any, universal map[string]bool, shelfName string) []string {
	var tags []string
	set, _ := item["setCode"].(string)
	rarity, _ := item["rarity"].(string)
	if varnish, _ := item["varnishType"].(string); varnish != "" &&
		!universal[set+"|"+rarity+"|"+varnish] {
		tags = append(tags, varnish)
	}
	// "Promo" is every promo's category and no promo's promotion: the
	// rarity and the set it is filed under say that much already.
	if source, _ := item["promoSourceCategory"].(string); source != "" &&
		!strings.EqualFold(source, "Promo") {
		tags = append(tags, source)
	}
	name, _ := item["fullName"].(string)
	for _, source := range []string{name, shelfName} {
		for _, m := range nameQualRe.FindAllStringSubmatch(source, -1) {
			tags = append(tags, keptQuals(m[1])...)
		}
	}
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = emit.PromoSlug(tag)
		if tag == "" || tag == emit.PromoSlug(rarity) || slices.Contains(out, tag) {
			continue
		}
		out = append(out, tag)
	}
	return out
}

// finishesSold is the finish each of a card's printings is sold under, in
// the vocabulary TCGplayer prices them in: what the catalog says where it
// said anything, and the rule below where it did not.
//
// The rule is only for the printings TCGplayer sells none of - the minted
// promos and the handful upstream carries alone. Silver is the standard
// foil and everything else is the treatment past it; a card with two
// treatments and no standard has its first stand in for one, which is what
// TCGplayer does with the three that exist.
func finishesSold(item map[string]any, finishNames map[string]string) []string {
	var out []string
	seen := map[string]bool{}
	if links, ok := item["externalLinks"].(map[string]any); ok {
		for _, name := range emit.StringsOf(links["tcgPrintings"]) {
			// Kept in TCGplayer's own spelling, deduplicated by the finish
			// it names: two printings the matcher folds together are one
			// printing, and listing both would give the card two uuids
			// for one sku.
			finish := canonicalFinish(name)
			if finish == "" || seen[finish] {
				continue
			}
			seen[finish] = true
			out = append(out, name)
		}
	}
	if len(out) > 0 {
		return out
	}
	// The printings TCGplayer sells none of are named in its vocabulary
	// too, so one spelling reaches a finish whether the catalog placed it
	// or the rule below did - and the names come from the same dump either
	// way rather than from a list written here.
	var holo int
	for _, foilType := range emit.StringsOf(item["foilTypes"]) {
		want := finishNonfoil
		switch {
		case canonicalFinish(foilType) == finishNonfoil:
		case isStandardFoil(foilType):
			want = finishFoil
		default:
			want = finishHolofoil
			holo++
		}
		// A finish the category does not sell names nothing: this rule is
		// for the printings the catalog lists no sku for, not a licence to
		// invent a printing it has no name for.
		name := finishNames[want]
		if name == "" || slices.Contains(out, name) {
			continue
		}
		out = append(out, name)
	}
	if standard := finishNames[finishFoil]; holo > 1 && standard != "" && !slices.Contains(out, standard) {
		for i, name := range out {
			if name == finishNames[finishHolofoil] {
				out[i] = standard
				break
			}
		}
	}
	return out
}

// catalogFinishes is the category's finish vocabulary, read from the dump:
// the name TCGplayer prices each finish under, keyed by the finish that name
// places to. Today that is Normal, Cold Foil and Holofoil, and this build is
// not the place that decides so - the category names its own printings, the
// dump carries them, and cmd/riftbound reads the same list the same way. A
// name neither vocabulary places is skipped rather than filed under itself:
// this map answers "what does the catalog call the plain one", and a
// treatment is not an answer to that.
func catalogFinishes(c *tcgplayer.CatalogDump) map[string]string {
	out := map[string]string{}
	for _, printing := range c.Printings {
		switch finish := canonicalFinish(printing.Name); finish {
		case finishNonfoil, finishFoil, finishHolofoil:
			// First seen wins, so a category that grows a second name for
			// one finish keeps answering with the one already published.
			if _, found := out[finish]; !found {
				out[finish] = printing.Name
			}
		}
	}
	return out
}

// finishOf is the finish a foil type is sold under: the standard foil where
// it is the standard one, and the treatment slot otherwise - unless the card
// has no treatment slot, in which case the treatment is what the standard
// one holds. Read against the finishes the card is actually sold in rather
// than assumed, so a card TCGplayer sells one way is not given two.
//
// The card's whole list of foil types decides, not the one name: three cards
// are foiled two ways and in neither of the standard ones (Simba, Megara and
// Robin Hood, all Whispers in the Well), so both names would claim the
// treatment slot and merge onto one uuid while the standard foil TCGplayer
// does sell went unreachable by any name upstream gives it. The first of
// them stands in for the standard foil instead, which is the same rule
// finishesSold applies where the catalog names nothing.
func finishOf(foilType string, foilTypes, sold []string) string {
	want := finishHolofoil
	switch {
	case canonicalFinish(foilType) == finishNonfoil:
		want = finishNonfoil
	case isStandardFoil(foilType) || standsInForStandard(foilType, foilTypes):
		want = finishFoil
	}
	// Answered with a name the card is sold under, spelled the way the
	// datastore spells it, rather than with one of ours.
	for _, name := range sold {
		if canonicalFinish(name) == want {
			return name
		}
	}
	if want == finishNonfoil {
		return ""
	}
	// One finish and two names for it: whichever foil the card is sold in
	// answers, because there is nothing else for the name to reach.
	for _, name := range sold {
		if canonicalFinish(name) != finishNonfoil {
			return name
		}
	}
	return ""
}

// standsInForStandard reports whether a treatment is the one holding the
// standard foil's place: the card names no standard foil of its own, names
// more than one treatment, and this is the first of them. Upstream lists a
// card's foil types in the order the catalog prices them, so the first is
// the one TCGplayer sells as the plain foil - Whispers in the Well's own
// "FreeForm1" beside the "RainbowPillars" past it.
func standsInForStandard(foilType string, foilTypes []string) bool {
	var treatments []string
	for _, name := range foilTypes {
		if canonicalFinish(name) == finishNonfoil {
			continue
		}
		if isStandardFoil(name) {
			// The card has a standard foil of its own to hold the slot.
			return false
		}
		treatments = append(treatments, name)
	}
	return len(treatments) > 1 && treatments[0] == foilType
}

// isStandardFoil reports whether a foil type is the cold foil almost every
// Lorcana card is foiled in, which TCGplayer sells as "Cold Foil".
func isStandardFoil(foilType string) bool {
	switch canonicalFinish(foilType) {
	case finishFoil, upstreamStandardFoil:
		return true
	}
	return false
}

// treatmentLabel is the promo type a foil type is worth carrying: the
// treatment past the plain foil, spelled the way a label is spelled here.
// The plain printing and the standard foil are not treatments, and neither
// is the one upstream calls "Holofoil" - that is the name the finish
// already wears, and a label saying what the finish says is no label.
func treatmentLabel(foilType string) string {
	if canonicalFinish(foilType) == finishNonfoil || isStandardFoil(foilType) ||
		canonicalFinish(foilType) == finishHolofoil {
		return ""
	}
	// No word seam is looked for: a slug drops the spaces a split would put
	// in, so "VerticalWave" reaches "verticalwave" either way.
	return emit.PromoSlug(runNumberRe.ReplaceAllString(foilType, ""))
}

// runNumberRe finds the run number a treatment's name ends in. The same
// pattern printed again is numbered rather than renamed - "FreeForm1" and
// "FreeForm2" are one treatment over two runs, one in set 10 and one across
// the D23 promos - and which run a card came from is not what its treatment
// is. The number comes off, so both file under "free form" and a third run
// joins them without anything here being told about it.
var runNumberRe = regexp.MustCompile(`[0-9]+$`)

// cardID reads a card's id back off a decoded document: a number comes back
// as a float64, and a minted card's is negative.
func cardID(value any) (int, bool) {
	switch id := value.(type) {
	case int:
		return id, true
	case float64:
		return int(id), true
	}
	return 0, false
}

// printingUUID is the uuid a printing prices: the card's own, with the name
// TCGplayer prices the printing under on the end, as every builder spells it.
func printingUUID(id int, finish string) string {
	return cardUUID(id) + emit.FinishSuffix(finish)
}

// The three kinds of printing the build tells apart: plain, the standard foil
// every card is foiled in ("Cold Foil" in the catalog), and the Holofoil a
// treatment is sold under. They classify; a uuid carries the printing's name.
const (
	finishNonfoil  = "nonfoil"
	finishFoil     = "foil"
	finishHolofoil = "holofoil"
)

// upstreamStandardFoil is LorcanaJSON's name for that same printing. Three
// vocabularies name it and only this one is a foil type: "Silver" upstream,
// "Cold Foil" in the catalog, the plain foil slot in the matcher.
const upstreamStandardFoil = "silver"

// cardUUID is a card's uuid: its upstream id, and a minted card's negative
// id written as the "m-" the loader reads it back from.
func cardUUID(id int) string {
	if id < 0 {
		return fmt.Sprintf("m-%d", -id)
	}
	return strconv.Itoa(id)
}

// canonicalFinish folds a finish or foil type name to the kind of printing it
// is: no case and no separators, upstream's "None" placeholder as the plain
// printing, and the cold foil almost every card is foiled in as the standard
// foil.
func canonicalFinish(name string) string {
	var normalized strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			normalized.WriteRune(r)
		}
	}
	// The spellings below are the normalized forms of the names above -
	// "none" is LorcanaJSON's placeholder for a plain printing, "normal"
	// and "coldfoil" are the catalog's own names folded. A foil type
	// neither vocabulary places is handed back as itself, because the
	// vocabulary is data.
	switch folded := normalized.String(); folded {
	case "none", "normal":
		return finishNonfoil
	case "coldfoil", "foil":
		return finishFoil
	default:
		return folded
	}
}

// latinAccents spell the accented letters upstream writes the way the
// catalog writes them: LorcanaJSON names "Te Kā" and "Félix Madrigal" and
// TCGplayer "Te Ka" and "Felix Madrigal". Without the fold the two never
// meet, and every one of those cards is found today only because it already
// arrives with a product id; the day upstream drops one, or TCGplayer lists
// a "(Foil)" of one, the product would be minted as a second card.
var latinAccents = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ä", "a", "ā", "a", "ã", "a",
	"é", "e", "è", "e", "ê", "e", "ë", "e", "ē", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "ī", "i",
	"ó", "o", "ò", "o", "ô", "o", "ö", "o", "ō", "o", "õ", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "ū", "u",
	"ñ", "n", "ç", "c",
)

// joinKey is what a card and a product are matched by: the name and the
// collector number. A name alone says too little to cross sets by, so one with
// no number is matched within its own.
func joinKey(name, number, setCode string) string {
	if number == "" {
		return normalizeName(name) + "|in " + setCode
	}
	return normalizeName(name) + "|" + number
}

// normalizeName reduces a card name to what the two sources share: the
// part before any parenthetical, lower-cased, accents folded, letters and
// digits only.
func normalizeName(name string) string {
	if idx := strings.IndexByte(name, '('); idx >= 0 {
		name = name[:idx]
	}
	var b strings.Builder
	for _, r := range latinAccents.Replace(strings.ToLower(name)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// card is the handful of fields the merge reads out of a generically decoded
// LorcanaJSON card, so everything else survives the round trip untouched.
type card struct {
	raw      map[string]any
	links    map[string]any
	fullName string
	setCode  string
	number   string
	tcgID    int
}

// setAsideLimit is how many upstream cards a build goes on without. The
// product of one set aside is minted under an id of its own, so its uuids
// move: a cost of one card, and past a handful it is upstream's format that
// changed.
const setAsideLimit = 10

// namedCards leaves out the rows with no id, name or set, which nothing can
// be filed under, and says which they are.
func namedCards(items []any) (kept []any, aside []string) {
	for _, item := range items {
		raw, _ := item.(map[string]any)
		id, _ := cardID(raw["id"])
		name, _ := raw["fullName"].(string)
		setCode, _ := raw["setCode"].(string)
		if id == 0 || name == "" || setCode == "" {
			aside = append(aside, fmt.Sprintf("%v (%v) in set %v", raw["fullName"], raw["id"], raw["setCode"]))
			continue
		}
		kept = append(kept, item)
	}
	return kept, aside
}

// filedCards leaves out the cards in a set the datastore has none of, and
// says which they are. A card TCGplayer sells is in its group's set, so one
// left out names no product.
func filedCards(items []any, sets map[string]any) (kept []any, aside []string) {
	for _, item := range items {
		raw, _ := item.(map[string]any)
		setCode, _ := raw["setCode"].(string)
		if _, found := sets[setCode]; !found {
			aside = append(aside, fmt.Sprintf("%v (%v) in set %v", raw["fullName"], raw["id"], setCode))
			continue
		}
		kept = append(kept, item)
	}
	return kept, aside
}

// reportAside logs the cards set aside for reason, and refuses the build
// where they are more than a handful.
func reportAside(aside []string, reason string) {
	if len(aside) > setAsideLimit {
		log.Fatalf("lorcana: %d cards %s, more than %d; upstream's format has changed; first: %s",
			len(aside), reason, setAsideLimit, aside[0])
	}
	if len(aside) > 0 {
		log.Printf("lorcana: %d cards %s, set aside: %s", len(aside), reason, strings.Join(aside, "; "))
	}
}

// oneCardPerPrinting leaves one card per printing, which upstream's
// fullIdentifier names ("26/P2 • EN • 7"). Two cards under one are the same
// printing under two names, as Vaiana is Moana's in Europe, and the card with
// the lower of upstream's ids is kept. It returns the cards kept, in their order, and the
// ones skipped.
func oneCardPerPrinting(items []any) ([]any, []string) {
	first := map[string]int{}
	for _, item := range items {
		raw, _ := item.(map[string]any)
		printing, _ := raw["fullIdentifier"].(string)
		id, ok := cardID(raw["id"])
		if printing == "" || !ok {
			continue
		}
		// A negative id is one oneCardPerID spelled for a repeat, and gives
		// way to upstream's own
		if kept, seen := first[printing]; !seen || kept < 0 && id > 0 || (id > 0) == (kept > 0) && id < kept {
			first[printing] = id
		}
	}
	var kept []any
	var skipped []string
	for _, item := range items {
		raw, _ := item.(map[string]any)
		printing, _ := raw["fullIdentifier"].(string)
		id, ok := cardID(raw["id"])
		if printing != "" && ok && first[printing] != id {
			skipped = append(skipped, fmt.Sprintf("%v (%d), the printing of %d", raw["fullName"], id, first[printing]))
			continue
		}
		kept = append(kept, item)
	}
	return kept, skipped
}

// oneCardPerID leaves one card per upstream id. The id is what every
// printing's uuid is spelled from, so two cards under one would share the
// first card's uuids and its prices, and validate refuses the build.
//
// A card repeated exactly is dropped, and so is one naming the first's own
// product: it is the same card twice, whatever text of it changed. A different card under an id already taken is kept,
// on the id spelled from its own product, the way a minted product's is;
// one naming no product is dropped, since nothing prices it, and so is one
// whose product an earlier repeat was already carried on. It returns the
// cards kept, in their order, and what it did to each repeat.
func oneCardPerID(items []any) ([]any, []string) {
	first := map[int]map[string]any{}
	carried := map[int]bool{}
	var kept []any
	var repeats []string
	for _, item := range items {
		raw, ok := item.(map[string]any)
		if !ok {
			kept = append(kept, item)
			continue
		}
		id, ok := cardID(raw["id"])
		if !ok {
			kept = append(kept, item)
			continue
		}
		seen, taken := first[id]
		if !taken {
			first[id] = raw
			kept = append(kept, item)
			continue
		}
		// Only a card under an id already taken is encoded, and the first
		// card under it with it, which nothing here has changed since.
		seenEncoded, _ := json.Marshal(seen)
		encoded, _ := json.Marshal(raw)
		if bytes.Equal(seenEncoded, encoded) {
			repeats = append(repeats, fmt.Sprintf("%d repeated, dropped", id))
			continue
		}
		links, _ := raw["externalLinks"].(map[string]any)
		product, _ := links["tcgPlayerId"].(float64)
		if product == 0 {
			repeats = append(repeats, fmt.Sprintf("%d named by a second card with no product, dropped", id))
			continue
		}
		firstLinks, _ := seen["externalLinks"].(map[string]any)
		if held, _ := firstLinks["tcgPlayerId"].(float64); held == product {
			repeats = append(repeats, fmt.Sprintf("%d repeated with other text, the first kept", id))
			continue
		}
		minted := mintedID(int(product))
		if carried[minted] {
			repeats = append(repeats, fmt.Sprintf("%d named by a second card already carried as %d, dropped", id, minted))
			continue
		}
		carried[minted] = true
		raw["id"] = minted
		repeats = append(repeats, fmt.Sprintf("%d named by a second card, carried as %d", id, minted))
		kept = append(kept, item)
	}
	return kept, repeats
}

// spellAsBase gives a reprint its base card's spelling where upstream wrote
// the two apart by case alone ("Let it Go", reprinting "Let It Go"), so one
// card has one name. Four reprints did on 2026-11-03. It returns what it
// respelled.
func spellAsBase(items []any) []string {
	byID := map[int]map[string]any{}
	for _, item := range items {
		raw, _ := item.(map[string]any)
		if id, ok := cardID(raw["id"]); ok {
			if _, taken := byID[id]; !taken {
				byID[id] = raw
			}
		}
	}
	var respelled []string
	for _, item := range items {
		raw, _ := item.(map[string]any)
		baseID, ok := cardID(raw["baseId"])
		if !ok {
			continue
		}
		base := byID[baseID]
		name, _ := raw["fullName"].(string)
		baseName, _ := base["fullName"].(string)
		if base == nil || name == baseName || !strings.EqualFold(name, baseName) {
			continue
		}
		for _, field := range []string{"name", "version", "fullName"} {
			if v, ok := base[field]; ok {
				raw[field] = v
			} else {
				delete(raw, field)
			}
		}
		id, _ := cardID(raw["id"])
		respelled = append(respelled, fmt.Sprintf("%q (%d) as %q (%d)", name, id, baseName, baseID))
	}
	return respelled
}

func decodeCard(item any) (card, bool) {
	raw, ok := item.(map[string]any)
	if !ok {
		return card{}, false
	}
	name, _ := raw["fullName"].(string)
	setCode, _ := raw["setCode"].(string)
	// A card printing no number has none, which is not a 0
	var num string
	if n, numbered := raw["number"].(float64); numbered {
		num = strconv.Itoa(int(n))
	}
	if name == "" || setCode == "" {
		return card{}, false
	}

	// externalLinks is present on every card in practice; create it rather
	// than skip the card, so a card missing it can still be given an id.
	links, ok := raw["externalLinks"].(map[string]any)
	if !ok {
		links = map[string]any{}
		raw["externalLinks"] = links
	}
	id, _ := links["tcgPlayerId"].(float64)

	return card{
		raw:      raw,
		links:    links,
		fullName: name,
		setCode:  setCode,
		number:   num,
		tcgID:    int(id),
	}, true
}

// mintedCardmarketIDs gives a minted card the Cardmarket product it is sold
// as, keyed by the TCGplayer product it is minted from, since no upstream card
// carries one for it. Bucky's errata (597095) is Cardmarket's V.2 of Rise of
// the Floodborn #73 (800381), and CardTrader's Errata Cards blueprint 311912
// links the two. TCGplayer sells one other errata, Elsa - Gloves Off (618771),
// and neither Cardmarket nor CardTrader sells it apart from the card. The
// Japan-exclusive Ink Drops are Cardmarket's V.3 and V.4, by their pictures.
var mintedCardmarketIDs = map[int]int{
	597095: 800381, // Bucky - Squirrel Squeak Tutor (Errata Version)
	730030: 919290, // Ink Drop (JP Exclusive)
	730031: 919291, // Ink Drop (Blue) (JP Exclusive)
}

// mintedCardmarket answers the Cardmarket id each minted product carries
// from mintedCardmarketIDs, and reports every row: applied, or standing down
// because its product is not minted or an upstream card already carries its
// id, which that card then keeps alone.
func mintedCardmarket(mintable []tcgplayer.Product, cards []card) (map[int]int, []string) {
	minted := map[int]bool{}
	for _, product := range mintable {
		minted[product.ProductID] = true
	}
	upstream := map[int]string{}
	for _, c := range cards {
		if id, _ := c.links["cardmarketId"].(float64); id != 0 {
			upstream[int(id)] = c.fullName
		}
	}
	// Stable order, so unchanged data keeps producing byte-identical output.
	products := make([]int, 0, len(mintedCardmarketIDs))
	for product := range mintedCardmarketIDs {
		products = append(products, product)
	}
	sort.Ints(products)

	linked := map[int]int{}
	var reports []string
	for _, product := range products {
		cardmarketID := mintedCardmarketIDs[product]
		switch owner, owned := upstream[cardmarketID]; {
		case !minted[product]:
			reports = append(reports, fmt.Sprintf("%d is not minted; the row giving it cardmarketId %d does nothing", product, cardmarketID))
		case owned:
			reports = append(reports, fmt.Sprintf("%d stands down: upstream gives cardmarketId %d to %s", product, cardmarketID, owner))
		default:
			linked[product] = cardmarketID
			reports = append(reports, fmt.Sprintf("%d given cardmarketId %d", product, cardmarketID))
		}
	}
	return linked, reports
}

// cardmarketVersionRe is the index Cardmarket writes into a product's name
// ("Snow White - Merry as the Morning (V.2)"), which the card's name is not.
var cardmarketVersionRe = regexp.MustCompile(` \(V\.\d+[^)]*\)$`)

// foilCardmarketIDs names the Cardmarket product selling a card's foil where
// TCGplayer sells that foil as a product of its own, the one tcgPlayerExtraIds
// records: the Panorama foils, from The Reign of Jafar on. Cardmarket files the
// card's two printings as versions of one product at one expansion and number,
// and upstream's cardmarketId is the first, so the foil is the one later
// version under the same name there. That agreed with CardTrader's Panorama
// blueprints on all 30 such cards in 2026-09. The answer is keyed by the
// card's index in cards, and every card it cannot answer is reported.
func foilCardmarketIDs(catalog *cardmarket.Catalog, cards []card) (map[int]int, []string) {
	type shelf struct {
		expansion    int
		number, name string
	}
	shelfOf := func(product cardmarket.CatalogProduct) shelf {
		return shelf{product.ExpansionID, product.Number, cardmarketVersionRe.ReplaceAllString(product.Name, "")}
	}
	byShelf := map[shelf][]int{}
	for id, product := range catalog.Data.Products {
		byShelf[shelfOf(product)] = append(byShelf[shelfOf(product)], id)
	}
	claimed := map[int]bool{}
	for _, c := range cards {
		if id, _ := c.links["cardmarketId"].(float64); id != 0 {
			claimed[int(id)] = true
		}
	}

	found := map[int]int{}
	var reports []string
	for i, c := range cards {
		if extras, _ := c.links["tcgPlayerExtraIds"].([]int); len(extras) != 1 {
			continue
		}
		id, _ := c.links["cardmarketId"].(float64)
		product, listed := catalog.Data.Products[int(id)]
		if !listed {
			reports = append(reports, fmt.Sprintf("%s (%s %s): cardmarketId %d is not in the catalog", c.fullName, c.setCode, c.number, int(id)))
			continue
		}
		var later []int
		for _, other := range byShelf[shelfOf(product)] {
			if catalog.Data.Products[other].Version > product.Version {
				later = append(later, other)
			}
		}
		sort.Ints(later)
		switch {
		case len(later) != 1:
			reports = append(reports, fmt.Sprintf("%s (%s %s): %d later versions of Cardmarket %d, want one: %v", c.fullName, c.setCode, c.number, len(later), int(id), later))
		case claimed[later[0]]:
			reports = append(reports, fmt.Sprintf("%s (%s %s): Cardmarket %d is another card's cardmarketId", c.fullName, c.setCode, c.number, later[0]))
		default:
			found[i] = later[0]
		}
	}
	return found, reports
}

// foilExtras is which of candidates, the unclaimed products of a card's name
// and number, sell the card's foil apart from its own product, which sells
// own. The name must match exactly once the decoration is stripped and the
// product must be foil-only, which excludes the oversized, errata and
// region-exclusive listings that share a name and number but are a different
// object. A foil the card's own product sells is that product's to price, so
// a second listing of it is a card of its own.
func foilExtras(own []string, candidates []tcgplayer.Product, printings map[int][]string) []int {
	var extras []int
	for _, product := range candidates {
		sold := printings[product.ProductID]
		if foilOnly(sold) && strings.HasSuffix(product.Name, "(Foil)") &&
			!slices.ContainsFunc(sold, func(name string) bool { return slices.Contains(own, name) }) {
			extras = append(extras, product.ProductID)
		}
	}
	return extras
}

// claimExtra gives c the first of ids as its one extra TCGplayer product and
// marks it matched. A further candidate stays unmatched, so it is minted as a
// card of its own. It returns how many were recorded.
func claimExtra(c *card, ids []int, matched map[int]bool) int {
	if len(ids) == 0 {
		return 0
	}
	c.links["tcgPlayerExtraIds"] = ids[:1]
	matched[ids[0]] = true
	return 1
}

// lorcanaDocument is the slice of LorcanaJSON's allCards the fetch check
// reads: whether it lists a card at all.
type lorcanaDocument struct {
	Cards []json.RawMessage `json:"cards"`
}

func main() {
	source := flag.String("lorcana", "", "LorcanaJSON allCards file, path or URL (required)")
	cardmarketCatalogPath := flag.String("cardmarket-catalog", "", "published Cardmarket catalog, read for the product selling each foil TCGplayer sells apart (required)")
	b := build.Start(build.Game{
		Category: lorcanaCategory, Rules: validationRules(),
		Carries: "the product ids",
	})
	if *source == "" {
		log.Fatalln("-lorcana is required: the LorcanaJSON allCards file this enriches")
	}
	if *cardmarketCatalogPath == "" {
		log.Fatalln("-cardmarket-catalog is required: nothing else names the Cardmarket product of a foil TCGplayer sells apart, and their loss is too small for the baseline guard to catch")
	}
	cardmarketFile, err := os.Open(*cardmarketCatalogPath)
	if err != nil {
		log.Fatalln("cardmarket catalog:", err)
	}
	cardmarketCatalog, err := cardmarket.LoadCatalog(cardmarketFile)
	cardmarketFile.Close()
	if err != nil {
		log.Fatalln("cardmarket catalog:", err)
	}

	catalog := b.ReadCatalog()
	printings := emit.PrintingNames(&catalog)
	displayOrder := emit.PrintingDisplayOrder(&catalog)
	productByID := map[int]tcgplayer.Product{}
	for _, product := range catalog.Products {
		productByID[product.ProductID] = product
	}
	// The coverage contract. validate reads it back off the encoded output,
	// so a product no rule here carried fails the build instead of leaving
	// the datastore.
	cardProducts, unpriced, unpricedNames := pricedSingles(catalog.Products, printings)
	if len(unpricedNames) > 0 {
		log.Printf("unpriced: %d card products TCGplayer sells no sku for yet, carried once it does: %s",
			len(unpricedNames), strings.Join(unpricedNames, ", "))
	}
	singles := len(cardProducts) + len(unpriced)
	// A dump from before the product type was recorded types nothing, and
	// the sealed-by-exclusion rule would then file the whole catalog as
	// sealed; a dump whose singles all vanished is equally implausible.
	if singles == 0 {
		log.Fatalln("tcg catalog: no products typed as singles; re-dump with a tcgdumper that records the product type")
	}
	finishNames := catalogFinishes(&catalog)
	build.LogCatalogf(&catalog, " (%d singles)", singles)

	payload, err := emit.Upstream{
		Source:    "lorcana source",
		Check:     emit.Reads(func(doc lorcanaDocument) int { return len(doc.Cards) }),
		CacheDir:  b.UpstreamCache,
		CacheName: "lorcana-allcards.json",
	}.Fetch(*source)
	if err != nil {
		log.Fatalln("lorcana source:", err)
	}
	// Decode generically so everything the loader does not care about
	// survives the round trip untouched.
	var doc map[string]any
	if err := json.Unmarshal(payload, &doc); err != nil {
		log.Fatalln("lorcana source:", err)
	}
	items, _ := doc["cards"].([]any)
	if len(items) == 0 {
		log.Fatalln("lorcana source: no cards")
	}
	items, aside := namedCards(items)
	reportAside(aside, "missing their id, name or set")
	items, repeats := oneCardPerID(items)
	if len(repeats) > 0 {
		log.Printf("lorcana: %d cards repeat an id another card already has: %s",
			len(repeats), strings.Join(repeats, ", "))
	}
	items, renamed := oneCardPerPrinting(items)
	if len(renamed) > 0 {
		log.Printf("lorcana: %d cards are a printing another card already is, skipped: %s",
			len(renamed), strings.Join(renamed, ", "))
	}
	if respelled := spellAsBase(items); len(respelled) > 0 {
		log.Printf("lorcana: %d reprints spelled their base card's way: %s",
			len(respelled), strings.Join(respelled, ", "))
	}

	var cards []card
	claimed := map[int]bool{}
	claimants := map[int][]int{}
	for _, item := range items {
		c, ok := decodeCard(item)
		if !ok {
			continue
		}
		if product := unlinkUnpriced(&c, unpriced); product != 0 {
			log.Printf("unpriced: %s (%s %s) names product %d, which prices nothing yet; carried unlinked",
				c.fullName, c.setCode, c.number, product)
		}
		cards = append(cards, c)
		if c.tcgID != 0 {
			claimed[c.tcgID] = true
			claimants[c.tcgID] = append(claimants[c.tcgID], len(cards)-1)
		}
	}
	log.Printf("lorcana: %d cards, %d already carrying a product id", len(cards), len(claimed))

	// Upstream sometimes puts one product id on two cards, and one printing
	// belongs to one card: a shared id merges their price histories into
	// whichever of them a consumer loads last. Upstream's word is no good
	// for either, so the id is dropped from both and left to the fill below,
	// which gives it to the card the product's own name and number identify.
	var contested []int
	for id, indexes := range claimants {
		if len(indexes) > 1 {
			contested = append(contested, id)
		}
	}
	sort.Ints(contested)
	for _, id := range contested {
		var names []string
		for _, i := range claimants[id] {
			cards[i].tcgID = 0
			delete(cards[i].links, "tcgPlayerId")
			delete(cards[i].links, "tcgPlayerUrl")
			names = append(names, fmt.Sprintf("%s (%s %s)", cards[i].fullName, cards[i].setCode, cards[i].number))
		}
		delete(claimed, id)
		log.Printf("contested product %d: upstream gives it to %s; dropped from all, left to the fill",
			id, strings.Join(names, ", "))
	}

	// Index the single products no card claims, by normalized name and
	// collector number. Both lookups below key on that pair rather than on
	// the group, because TCGplayer files promotional printings in their own
	// groups (DLPC, D23, D100) while LorcanaJSON files them under the set
	// they belong to, so the group never lines up for exactly the cards
	// that need the most help. A product with no number is the exception, and
	// keys on its group's code.
	//
	// TCGplayer abbreviates a Lorcana set by LorcanaJSON's own id ("1", "Q1"),
	// so a card or sealed product lands in the set upstream calls it.
	codes := emit.SetCodes(catalog.Groups)
	unclaimed := map[string][]tcgplayer.Product{}
	for _, product := range catalog.Products {
		if !cardProducts[product.ProductID] || claimed[product.ProductID] {
			continue
		}
		key := joinKey(product.Name, number(product.Extended("Number")), codes[product.GroupID])
		unclaimed[key] = append(unclaimed[key], product)
	}
	// Stable order, so unchanged data keeps producing byte-identical output.
	for key := range unclaimed {
		products := unclaimed[key]
		sort.Slice(products, func(i, j int) bool {
			return products[i].ProductID < products[j].ProductID
		})
	}

	// Each card first says which products it would take, and a product goes
	// to a card only when no other card asks for it too: two cards of one
	// name and number in different sets ask for the same products, and
	// nothing here tells which is which.
	asks := make([][]int, len(cards))
	askedBy := map[int]int{}
	for i, c := range cards {
		candidates := unclaimed[joinKey(c.fullName, c.number, c.setCode)]
		if c.tcgID == 0 {
			// Only an unambiguous match may stand in for an id upstream did
			// not publish: several candidates means we cannot tell which
			// printing is the card's, and a wrong id silently reroutes a
			// card's whole price history.
			if id := soleListing(candidates); id != 0 {
				asks[i] = []int{id}
			}
		} else {
			asks[i] = foilExtras(printings[c.tcgID], candidates, printings)
		}
		for _, id := range asks[i] {
			askedBy[id]++
		}
	}

	var filled, extras int
	var shared []int
	matched := map[int]bool{}
	// By index: the id filled below has to land on the card itself rather
	// than on a copy of it, or the printing export and the finish audit
	// that follow skip every card this just identified.
	for i := range cards {
		c := &cards[i]
		var ids []int
		for _, id := range asks[i] {
			if askedBy[id] > 1 {
				if !slices.Contains(shared, id) {
					shared = append(shared, id)
				}
				continue
			}
			ids = append(ids, id)
		}
		switch {
		case len(ids) == 0:
		case c.tcgID == 0:
			c.tcgID = ids[0]
			c.links["tcgPlayerId"] = c.tcgID
			matched[c.tcgID] = true
			filled++
		default:
			extras += claimExtra(c, ids, matched)
		}
	}
	if len(shared) > 0 {
		log.Printf("merged: %d products several cards would take, given to none: %v", len(shared), shared)
	}
	log.Printf("merged: %d product ids filled in, %d extra product ids recorded", filled, extras)

	// The same foils on Cardmarket's side, beside the card's own product.
	// A file naming none of upstream's Cardmarket ids is another game's.
	var listed int
	for _, c := range cards {
		if id, _ := c.links["cardmarketId"].(float64); id != 0 {
			if _, found := cardmarketCatalog.Data.Products[int(id)]; found {
				listed++
			}
		}
	}
	if listed == 0 {
		log.Fatalln("cardmarket catalog: it lists none of upstream's cardmarketIds, so it is not the Lorcana one")
	}
	foils, reports := foilCardmarketIDs(cardmarketCatalog, cards)
	for i, id := range foils {
		cards[i].links["cardmarketExtraIds"] = []int{id}
	}
	log.Printf("cardmarket: %d foils sold apart given the product selling them", len(foils))
	if len(reports) > 0 {
		log.Printf("cardmarket: foils sold apart with no product found (%d): %s", len(reports), strings.Join(reports, "; "))
	}

	// Export the TCGplayer printing names each card is sold under, the
	// union over its claimed and extra products. This is what says which
	// finishes a card has: a printing the catalog prices a sku for is one
	// that exists, and it is read straight rather than reconciled against
	// upstream's foil types, which describe how a foil looks rather than
	// what is sold.
	var printed int
	for _, c := range cards {
		if c.tcgID == 0 {
			continue
		}
		names := append([]string(nil), printings[c.tcgID]...)
		if extraIDs, ok := c.links["tcgPlayerExtraIds"].([]int); ok {
			for _, id := range extraIDs {
				for _, n := range printings[id] {
					if !slices.Contains(names, n) {
						names = append(names, n)
					}
				}
			}
		}
		if len(names) == 0 {
			continue
		}
		c.links["tcgPrintings"] = emit.OrderedFinishes(names, displayOrder)
		printed++
	}
	log.Printf("printings: %d cards told which finishes the catalog sells them in", printed)

	// Mint a card for every single the catalog prices that no card
	// claimed or matched: the printings upstream has not published, the
	// unnumbered inserts and oversized components it has no concept for,
	// and the listings a card's own product join refused. A product
	// TCGplayer sells is a printing that exists, and a datastore leaving
	// it out leaves every listing of it unresolvable.
	groupByID := map[int]tcgplayer.Group{}
	for _, group := range catalog.Groups {
		groupByID[group.GroupID] = group
	}
	languageNames := emit.LanguageNames(&catalog)
	var mintable []tcgplayer.Product
	for _, product := range catalog.Products {
		if !cardProducts[product.ProductID] {
			continue
		}
		if claimed[product.ProductID] || matched[product.ProductID] {
			continue
		}
		mintable = append(mintable, product)
	}
	sort.Slice(mintable, func(i, j int) bool {
		return mintable[i].ProductID < mintable[j].ProductID
	})
	cardmarketIDs, reports := mintedCardmarket(mintable, cards)
	log.Printf("hand-carried Cardmarket ids for minted cards: %s", strings.Join(reports, "; "))
	mintedByGroup := map[string]int{}
	for _, product := range mintable {
		group := groupByID[product.GroupID]
		catalogNumber := product.Extended("Number")
		num, variant := mintedNumber(catalogNumber)
		links := map[string]any{"tcgPlayerId": product.ProductID}
		if id, found := cardmarketIDs[product.ProductID]; found {
			links["cardmarketId"] = id
		}
		if names := printings[product.ProductID]; len(names) > 0 {
			links["tcgPrintings"] = names
		}
		item := map[string]any{
			"id":       mintedID(product.ProductID),
			"fullName": product.Name,
			"name":     product.Name,
			"setCode":  codes[group.GroupID],
			"rarity":   product.Extended("Rarity"),
			"images": map[string]any{
				"full":      emit.ImageURL(product.ImageURL),
				"thumbnail": product.ImageURL,
			},
			"externalLinks": links,
		}
		// The puzzle inserts, the lore cards and the oversized components
		// are sold as products and print no collector number, and the
		// catalog files them with none. Numbering them 0 is not reading
		// the card, it is what an empty string parses to: it put 173 of
		// them on one number per set, where the only thing telling them
		// apart was the name the number was supposed to confirm. A card
		// the catalog files with no number carries none.
		if catalogNumber != "" {
			item["number"] = strconv.Itoa(num)
		}
		_, total, printsTotal := strings.Cut(catalogNumber, "/")
		if printsTotal && total != "" {
			item["total"] = total
		}
		if variant != "" {
			item["variant"] = variant
		}
		if cardType := product.Extended("CardType"); cardType != "" {
			item["type"] = cardType
		}
		// A printing TCGplayer prices in no English sku is sold in another
		// language; the catalog's own language list says which. The
		// matcher drops a non-English candidate from a query that named no
		// language, so the row exists without English matching changing.
		if language := emit.ProductLanguage(languageNames, product); language != "" {
			item["language"] = language
		}
		items = append(items, item)
		mintedByGroup[codes[group.GroupID]]++
	}
	log.Printf("minted: %d cards for products upstream does not carry, by group %v",
		len(mintable), mintedByGroup)

	// The printed total, on the cards upstream publishes; a minted one took
	// its own from the catalog's Number above, and carries neither of the
	// fields read here. The field is the one Pokemon already fills, so a
	// consumer reading a number and a total does not have to know which
	// game it is holding to find the denominator - the same argument that
	// gives every game one "image".
	//
	// The number is spelled here too: upstream publishes an integer, and
	// the other seven datastores write the string §2.2 describes, which is
	// the only spelling an absence survives. JSON has one zero, so a
	// consumer decoding an integer of its own reads the same 0 for a card
	// that prints none and for "Bruno Madrigal", which is 0/204. A minted
	// card took both of these from the catalog above and is already
	// written this way.
	var totalled int
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		number, published := item["number"].(float64)
		if published {
			item["number"] = strconv.Itoa(int(number))
		} else if item["number"] == nil {
			// Upstream writes a null for a card printing none
			delete(item, "number")
		}
		total := printedTotal(item)
		if total == "" {
			continue
		}
		item["total"] = total
		totalled++
	}
	log.Printf("totals: %d cards carry the denominator their face prints", totalled)

	// The labels, over both kinds of card at once: what upstream publishes
	// and what only a product name says are the same kind of fact, and a
	// rule written where the two meet cannot reach one and miss the other.
	// Upstream names a promo without the qualifier TCGplayer's shelf gives
	// it ("(Puzzle Promo)"), and the qualifier is the promotion: read it
	// off the shelf for every card sold on one, as for a minted card.
	shelfNames := map[int]string{}
	for _, c := range cards {
		product, sold := productByID[c.tcgID]
		if !sold || !strings.Contains(strings.ToLower(groupByID[product.GroupID].Name), "promo") {
			continue
		}
		if id, known := cardID(c.raw["id"]); known {
			shelfNames[id] = product.Name
		}
	}
	universal := universalVarnishes(items)
	tokenCounts := map[string]int{}
	var labelled, imaged int
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		// The card's picture, under the name the other seven datastores
		// give it. Upstream publishes an images object with a full, a
		// thumbnail and the masks; every other game here publishes one
		// string called "image", and a consumer should not have to know
		// which game it is holding to find the picture.
		if _, found := item["image"]; !found {
			if images, ok := item["images"].(map[string]any); ok {
				if full, ok := images["full"].(string); ok && full != "" {
					item["image"] = full
					imaged++
				}
			}
		}
		id, _ := cardID(item["id"])
		types := promoTypesOf(item, universal, shelfNames[id])
		if len(types) == 0 {
			continue
		}
		item["promoTypes"] = types
		labelled++
		for _, t := range types {
			tokenCounts[t]++
		}
	}
	log.Printf("image: %d cards given the common field beside upstream's images object", imaged)

	// The finish each printing is sold under, in TCGplayer's own words,
	// and the uuid each of those prices.
	//
	// Upstream names sixteen foil types where TCGplayer names three -
	// Normal, Cold Foil and Holofoil - and prices arrive in TCGplayer's
	// vocabulary, so that is the one a finish is keyed by. Derived instead,
	// the best rule available ("Silver is the standard foil, everything
	// else is the treatment past it") disagrees with TCGplayer on 28 of
	// 3,452 cards: seven SeaWave printings it sells as Cold Foil, and
	// fifteen foiled in plain silver it sells as Holofoil. Read rather than
	// derived, they agree by construction.
	//
	// What upstream calls the foil becomes a promo type, which is where the
	// other games already keep a treatment - One Piece's pirate foil, jolly
	// roger foil and textured foil are promo types beside a two-value
	// finish, and these are the same kind of fact.
	var named, withIDs, treatments int
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		id, ok := cardID(item["id"])
		if !ok {
			continue
		}
		sold := finishesSold(item, finishNames)
		if len(sold) == 0 {
			continue
		}
		// One entry per printing, carrying what is true of that printing
		// alone: the finish TCGplayer prices it under, the uuid it is
		// quoted by, and the treatments it is the printing of. The three parallel
		// structures this replaces - printingIds, finishAliases and
		// upstream's foilTypes - said the same things about a card and left
		// a reader to join them by finish name.
		printings := make([]emit.Printing, 0, len(sold))
		for _, finish := range sold {
			printing := emit.Printing{Finish: finish, ID: printingUUID(id, finish)}
			// The treatment past the plain foil, which is a fact about this
			// printing rather than about the card: a card sold plain and in
			// Rainbow Pillars is not a Rainbow Pillars card. The plain
			// printing is not a treatment and carries none.
			for _, foilType := range emit.StringsOf(item["foilTypes"]) {
				if finishOf(foilType, emit.StringsOf(item["foilTypes"]), sold) != finish {
					continue
				}
				label := treatmentLabel(foilType)
				if label == "" || slices.Contains(printing.PromoTypes, label) {
					continue
				}
				printing.PromoTypes = append(printing.PromoTypes, label)
				treatments++
			}
			printings = append(printings, printing)
		}
		item["printings"] = printings
		named += len(printings)
		withIDs++

		// Upstream's own list of finishes, which this has just said better:
		// it names them in TCGplayer's words, beside the uuid each is quoted
		// by. Leaving it would be the same card twice in two vocabularies,
		// and the catalog's own list, tcgPrintings, the same one twice.
		delete(item, "foilTypes")
		if links, ok := item["externalLinks"].(map[string]any); ok {
			delete(links, "tcgPrintings")
		}
	}
	log.Printf("printings: %d named over %d cards, so the loader spells no uuid and joins no finish by name", named, withIDs)
	log.Printf("finishes: named in TCGplayer's words, %d foil treatments carried by the printing that has them", treatments)
	log.Printf("promo types: %d labels over %d cards, and %d varnishes left off as their rarity's own",
		len(tokenCounts), labelled, len(universal))

	// A card is filed where TCGplayer sells it, not where upstream does:
	// upstream files a promo under the set it is legal in ("10/D23 • EN •
	// 11"), and 205 of them sit on TCGplayer's promo shelves instead.
	groupOf := map[int]int{}
	for _, product := range catalog.Products {
		groupOf[product.ProductID] = product.GroupID
	}
	filedByGroup := map[string]int{}
	var refiled int
	for i := range cards {
		c := &cards[i]
		group, found := groupOf[c.tcgID]
		if c.tcgID == 0 || !found {
			continue
		}
		if code := codes[group]; code != c.setCode {
			c.raw["setCode"] = code
			c.setCode = code
			refiled++
		}
		filedByGroup[c.setCode]++
	}
	log.Printf("sets: %d cards filed under the group TCGplayer sells them in rather than upstream's set", refiled)

	if err := build.CheckCrowded(identify(items)); err != nil {
		log.Fatalln("identifiers:", err)
	}

	// Sealed products: everything the catalog files outside the singles
	// type, from every group, in a top-level array a stock LorcanaJSON
	// reader ignores. Groups LorcanaJSON has no set for (the promotional
	// ones) get a set entry minted so every product's set exists, card
	// and sealed alike.
	groups := append([]tcgplayer.Group(nil), catalog.Groups...)
	sort.Slice(groups, func(i, j int) bool {
		return groups[i].Abbreviation < groups[j].Abbreviation
	})
	productsByGroup := map[int][]tcgplayer.Product{}
	for _, product := range catalog.Products {
		productsByGroup[product.GroupID] = append(productsByGroup[product.GroupID], product)
	}
	for _, products := range productsByGroup {
		sort.Slice(products, func(i, j int) bool {
			return products[i].ProductID < products[j].ProductID
		})
	}

	sets, _ := doc["sets"].(map[string]any)
	if sets == nil {
		log.Fatalln("lorcana source: no sets")
	}
	// The base run's size, under the name Pokemon and mtgjson give it.
	// Upstream calls it cardCounts.base and Riftbound's gallery calls it
	// collectorNumberMax; the fact is the same one, and a reader of this
	// file should not have to learn three names for it.
	var sized int
	for _, raw := range sets {
		set, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if _, found := set["baseSetSize"]; found {
			continue
		}
		counts, ok := set["cardCounts"].(map[string]any)
		if !ok {
			continue
		}
		if base, ok := counts["base"].(float64); ok && base > 0 {
			set["baseSetSize"] = int(base)
			sized++
		}
	}
	log.Printf("sets: %d given a baseSetSize beside upstream's cardCounts", sized)
	var sealedItems []*emit.Sealed
	sealedIDs := b.SealedIDs()
	for _, group := range groups {
		var count int
		for _, product := range productsByGroup[group.GroupID] {
			if slices.Contains(tcgSingles, product.ProductType) {
				continue
			}
			entry := &emit.Sealed{
				ID:            fmt.Sprintf("%s-%d", strings.ToLower(codes[group.GroupID]), product.ProductID),
				Name:          product.Name,
				SetCode:       codes[group.GroupID],
				ReleaseDate:   group.ReleaseDate(),
				Image:         emit.ImageURL(product.ImageURL),
				ExternalLinks: emit.Links{TCGPlayerID: product.ProductID},
				Identifiers:   sealedIDs.Identifiers(product.ProductID),
			}
			emit.SealedIdentifiers(entry)
			sealedItems = append(sealedItems, entry)
			count++
		}
		code := codes[group.GroupID]
		count += mintedByGroup[code] + filedByGroup[code]
		if count == 0 {
			continue
		}
		if _, found := sets[code]; !found {
			set := map[string]any{
				"name":        group.Name,
				"releaseDate": group.ReleaseDate(),
			}
			// The type is what makes every card of the set promotional
			// to the matcher, so only a group that says it is one carries
			// it. The two minted today, D23 and the promo cards, do; a
			// main set TCGplayer opens before LorcanaJSON lists it would
			// have been typed promo just for arriving first.
			if strings.Contains(strings.ToLower(group.Name), "promo") {
				set["type"] = "promo"
			} else {
				log.Printf("%s (%s): minted set is not a promo shelf, and carries no type", group.Name, code)
			}
			sets[code] = set
			log.Printf("%s (%s): set minted for %d products", group.Name, code, count)
		}
	}
	log.Printf("sealed: %d products", len(sealedItems))
	published, aside := filedCards(items, sets)
	reportAside(aside, "in a set nothing lists")
	doc["cards"] = published
	emit.AsList(published, "color", "colors")
	emit.DropEmptySets(sets, emit.SetsInUse(published, sealedItems))
	sealedItems, created := createdSealed(sealedItems, sealedIDs, sets, published, build.ProductIDs(catalog.Products))
	if len(sealedItems) > 0 {
		doc["sealed"] = sealedItems
	}
	doc["properties"] = properties
	buf := b.Encode(doc)

	// Re-read the encoded output and verify it structurally before
	// publishing anything: an upstream format change or a truncated
	// download must fail here, not in every consumer. The types mirror
	// what go-mtgban's matcher/lorcana reads, duplicated so this
	// repository depends on nothing.
	wantFinishes := map[int][]string{}
	for id := range cardProducts {
		wantFinishes[id] = printings[id]
	}
	document, counted, err := readDocument(buf.Bytes(), wantFinishes)
	if err != nil {
		log.Fatalln("validation:", err)
	}
	if _, err := validate.Check(document, wantFinishes, validationRules()); err != nil {
		log.Fatalln("validation:", err)
	}
	log.Printf("validated: %d sets, %d cards, %d tcgplayer ids, %d sealed",
		counted.sets, counted.cards, counted.identified, counted.sealed)
	log.Printf("coverage: %d of %d catalog card products carried, %d skipped (%d minted, %d upstream)",
		counted.carried, len(cardProducts), len(cardProducts)-counted.carried,
		len(mintable), counted.carried-len(mintable))
	emitted := len(published)
	if counted.cards != emitted || counted.sealed != len(sealedItems) {
		log.Fatalf("emitted %d cards, %d sealed but read back %d, %d; refusing to publish",
			emitted, len(sealedItems), counted.cards, counted.sealed)
	}
	// The coverage contract for the sealed side. Sealed is everything the
	// catalog does not type as a card, so it is exhaustive by construction
	// and cannot lose a product to a rule that did not know what to do with
	// it - the card side's whole failure mode. What it can lose a product
	// to is an edit: one `continue` on the sealed path and the products
	// would leave the datastore with nothing to say so, the card side's
	// invariant being blind to them. Counting the emitted products back
	// against the catalog total is what says so.
	wantSealed := len(catalog.Products) - singles
	if err := build.CheckSealed(counted.sealed, wantSealed, created); err != nil {
		log.Fatalln(err)
	}

	b.Write(buf)
}

// createdSealed appends the products only ids lists, kept off every id the
// cards and their printings hold, and says how many it added.
func createdSealed(sealed []*emit.Sealed, ids *sealedids.IDs, sets map[string]any, cards []any, catalog map[int]bool) ([]*emit.Sealed, int) {
	before := len(sealed)
	sealed = build.CreatedSealed(sealed, ids, func(code string) bool {
		_, found := sets[code]
		return found
	}, strings.ToLower, build.ItemIDs(cards), catalog)
	return sealed, len(sealed) - before
}

// identify sets each card's identifiers from the links it ends with, drops
// any upstream sent, and drops the links, which are not published. It
// returns the cards whose links list more than one id of a kind.
func identify(items []any) (crowded []string) {
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		links, _ := item["externalLinks"].(map[string]any)
		ids, many := emit.IdentifiersOf(links)
		if many {
			crowded = append(crowded, fmt.Sprint(item["id"]))
		}
		delete(item, "identifiers")
		if len(ids) > 0 {
			item["identifiers"] = ids
		}
		delete(item, "externalLinks")
	}
	return crowded
}

type counts struct {
	sets, cards, sealed, identified, carried int
}

// readDocument reads the encoded output as the shared checks read a
// datastore: one Card per printing, each priced by whichever of its card's
// products sells its finish, the card's own before its foil extras. What
// only a card can be asked is checked here: its id, name and set, and an id
// no other card has. It returns the counts of the cards themselves beside
// the document.
func readDocument(data []byte, wantFinishes map[int][]string) (validate.Document, counts, error) {
	var out validate.Document
	var counted counts
	data, err := emit.Unwrap(data)
	if err != nil {
		return out, counted, err
	}
	var doc struct {
		Properties map[string][]string `json:"properties"`
		Sets       map[string]struct {
			Name string `json:"name"`
		} `json:"sets"`
		Cards  []map[string]any `json:"cards"`
		Sealed []struct {
			ID          string            `json:"id"`
			Name        string            `json:"name"`
			SetCode     string            `json:"setCode"`
			Links       json.RawMessage   `json:"externalLinks"`
			Identifiers map[string]string `json:"identifiers"`
		} `json:"sealed"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return out, counted, err
	}
	out.Game = "lorcana"
	out.Properties = doc.Properties
	out.Sets = map[string]string{}
	for code, set := range doc.Sets {
		out.Sets[code] = set.Name
	}
	cardIDs := map[int]bool{}
	claimed := map[int]bool{}
	var foreign []int
	for _, entry := range doc.Cards {
		id, _ := cardID(entry["id"])
		name, _ := entry["fullName"].(string)
		setCode, _ := entry["setCode"].(string)
		// A string, as §2.2 spells it and the other seven games write it:
		// a build that went back to publishing an integer is refused here.
		number, isString := entry["number"].(string)
		if id == 0 || name == "" || setCode == "" || (entry["number"] != nil && !isString) {
			return out, counted, fmt.Errorf("card %q (%d) missing identity", name, id)
		}
		if cardIDs[id] {
			return out, counted, fmt.Errorf("duplicate card id %d", id)
		}
		cardIDs[id] = true
		if err := validate.CardIdentifiers(entry); err != nil {
			return out, counted, err
		}
		held, _ := entry["identifiers"].(map[string]any)
		products := []int{idOf(held["tcgplayerProductId"])}
		if extra := idOf(held["tcgplayerAlternativeProductId"]); extra != 0 {
			products = append(products, extra)
		}
		if products[0] != 0 {
			counted.identified++
		}
		for _, product := range products {
			if product == 0 {
				continue
			}
			// A claim naming no card product is upstream's to make, not
			// this build's: the dump can lag a day behind a product
			// upstream already links, so it is said out loud rather than
			// refused, and read as pricing nothing.
			if _, card := wantFinishes[product]; !card {
				foreign = append(foreign, product)
				continue
			}
			claimed[product] = true
		}
		printings, _ := entry["printings"].([]any)
		for _, raw := range printings {
			printing, _ := raw.(map[string]any)
			finish, _ := printing["finish"].(string)
			product := 0
			for _, candidate := range products {
				if slices.Contains(wantFinishes[candidate], finish) {
					product = candidate
					break
				}
			}
			if product == 0 && claimed[products[0]] {
				product = products[0]
			}
			printed := maps.Clone(entry)
			printed["id"] = printing["id"]
			printed["finish"] = finish
			out.Cards = append(out.Cards, validate.Card{
				ID: fmt.Sprint(printing["id"]), Name: name, Number: number, SetCode: setCode,
				Finish: finish, TcgPlayerID: product, Entry: printed,
			})
		}
	}
	sort.Ints(foreign)
	if len(foreign) > 0 {
		log.Printf("%d claimed product ids the catalog types as no card, first is %d",
			len(foreign), foreign[0])
	}
	for _, product := range doc.Sealed {
		if product.Links != nil {
			return out, counted, fmt.Errorf("sealed %s: externalLinks is no longer published, its ids belong under identifiers", product.ID)
		}
		tcgID, _ := strconv.Atoi(product.Identifiers[sealedids.TCGplayer])
		out.Sealed = append(out.Sealed, validate.Sealed{
			ID: product.ID, Name: product.Name, SetCode: product.SetCode, TcgPlayerID: tcgID,
			Identifiers: product.Identifiers,
		})
	}
	counted.sets = len(doc.Sets)
	counted.cards = len(doc.Cards)
	counted.sealed = len(doc.Sealed)
	counted.carried = len(claimed)
	return out, counted, nil
}

// idOf reads an identifier, a decimal string, as an int, 0 where it is none.
func idOf(value any) int {
	text, _ := value.(string)
	id, _ := strconv.Atoi(text)
	return id
}

// properties orders the values of the fields a consumer ranks cards by.
// Rarities run rarest first: from Fabled on, a set's collector numbers run
// epic, then enchanted, then the two iconic cards that close it out.
// "Special", LorcanaJSON's word for promos and quest cards, leads with the
// catalog's own "Promo" and "Quest", and "None", the catalog's puzzle
// inserts, is last. Inks are in the game's order.
var properties = map[string][]string{
	"rarity": {
		"Special", "Promo", "Quest", "Iconic", "Enchanted", "Epic", "Legendary",
		"Super Rare", "Rare", "Uncommon", "Common", "None",
	},
	"color": {"Amber", "Amethyst", "Emerald", "Ruby", "Sapphire", "Steel"},
}

// validationRules is what Lorcana adds to the shared checks. A printing is
// resolved by its card's full name, number, variant ("4a" to "4e" are five
// Dalmatian Puppies) and set, and by its finish, since a card's foil can be
// a product of its own; a printing no product sells is told apart by its
// card.
func validationRules() validate.Rules {
	return validate.Rules{
		Game:     "lorcana",
		Fields:   map[string]string{"color": "colors"},
		Identity: []string{"fullName", "number", "variant", "setCode", "finish"},
		Minted: func(card validate.Card) string {
			return "card " + strings.SplitN(card.ID, "_", 2)[0]
		},
	}
}
