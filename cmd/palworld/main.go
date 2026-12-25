// Command palworld builds the Palworld OFFICIAL CARD GAME datastore file,
// from the TCGplayer catalog dump for category 91.
//
// The datastore is the sum of both sources, the way every builder here is:
// every product the catalog types as a card, and every card palworldtcg.gg
// publishes from its mirror of Bushiroad's list. The catalog carries the
// identity for everything it sells - it is what the prices are keyed to -
// and the upstream half is what the game prints and TCGplayer does not
// list as a single.
//
// The two number the same card differently. TCGplayer writes "EBP01-001"
// and the upstream writes "BP01-001", and the E is not TCGplayer's
// invention: Bushiroad's English site serves this card as EBP01-001 and
// its Japanese site as BP01-001, so the prefixed form is the number
// printed on the card TCGplayer sells and the bare one is the Japanese
// printing's. The join reads the two alike by setting the prefix aside,
// and every number this datastore publishes wears it, minted rows
// included.
//
// One entry per product and sku printing. This game files each rarity of a
// card at a collector number of its own - the base card at "EBP01-001" and
// its parallel at "EBP01-001SSP" - so the number carries the same
// distinction the rarity field records, and two products share one only
// where the set was printed twice ("2nd Edition").
//
// The name parentheticals TCGplayer decorates products with are told apart
// by the upstream list, the way cmd/gundam does it: one in upstream's name
// for the number is part of the card's name, and any other is the variant
// label the matcher narrows on. A number upstream does not have falls back
// on an election: what every product of it carries is name. A qualifier
// that restates the product's own rarity or repeats what the collector
// number already spells - "(TSR)" beside "ETD01-001TSR" - is dropped as an
// echo of the field that carries it.
//
// Sets are the catalog groups, coded from their abbreviations. A group
// holding no product at all is skipped rather than carried: an empty set
// is dead weight in every consumer, and its code stays claimed so no
// existing set's code moves while it waits for its first product.
//
// Every product the catalog types as a card becomes an entry, and validate
// refuses a build that left one out: a shape nobody has seen yet stops the
// publish instead of vanishing from the datastore. Sealed products are
// everything filed outside the singles type, by exclusion, so a product
// type TCGplayer adds later lands on the sealed side where it is noticed.
package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/mtgban/datastore-gen/internal/build"
	"github.com/mtgban/datastore-gen/internal/emit"
	"github.com/mtgban/datastore-gen/internal/handtable"
	"github.com/mtgban/datastore-gen/internal/naming"
	"github.com/mtgban/datastore-gen/internal/validate"

	"github.com/mtgban/go-tcgplayer"
)

const (
	palworldCategory = 91

	// palworldCardsURL is palworldtcg.gg's public card API, which needs no
	// key and pages its answers.
	palworldCardsURL = "https://palworldtcg.gg/api/v1/cards?limit=100"
)

// palworldCard is the slice of an upstream card this build reads: what a
// card is and where it is filed, and nothing that would republish the
// upstream's own work.
type palworldCard struct {
	// Slug is the API's own id for the card, unique to it.
	Slug     string   `json:"slug"`
	Number   string   `json:"card_number"`
	Name     string   `json:"name"`
	SetCode  string   `json:"set_code"`
	Rarity   string   `json:"rarity"`
	CardType string   `json:"card_type"`
	Color    []string `json:"color"`
}

// palworldPage is one page of that API: the cards, and where the next page
// is when there is one.
type palworldPage struct {
	Data []palworldCard `json:"data"`
	Meta struct {
		Next string `json:"next"`
	} `json:"meta"`
}

// upstreamSet maps the set code the upstream writes onto the catalog
// group's abbreviation where the two differ.
var upstreamSet = handtable.New("upstreamSet", map[string]string{
	"PROMO": "PR",
})

// upstreamSetCode is the set code of ours an upstream card's set answers
// to: the code the catalog abbreviates the same set with, through the alias
// table where the two differ.
func upstreamSetCode(u palworldCard) string {
	abbreviation := u.SetCode
	if aliased, found := upstreamSet.Get(abbreviation); found {
		abbreviation = aliased
	}
	return emit.SetCodeOf(abbreviation)
}

// englishNumber is the collector number as the English printing carries it.
// Bushiroad numbers the English cards with an E the Japanese ones do not
// have, the upstream publishes the Japanese form, and the catalog publishes
// the English one; the datastore follows the card TCGplayer sells.
// A parallel's rarity follows with no dash, which upstream writes:
// "BP03-047-OSR" is EBP03-047OSR.
func englishNumber(number string) string {
	number = dashedRarityRe.ReplaceAllString(number, "$1$2")
	if number == "" || strings.HasPrefix(number, "E") {
		return number
	}
	return "E" + number
}

// dashedRarityRe is a collector number with its rarity set off by a dash.
var dashedRarityRe = regexp.MustCompile(`(\d)-([A-Za-z]+)$`)

// numberKey is a collector number reduced to what the two sources can be
// read alike by: the English prefix and the separators set aside.
func numberKey(number string) string {
	return strings.TrimLeft(strings.ToUpper(strings.ReplaceAll(number, "-", "")), "E")
}

// fetchCards reads the whole card list, following the API's paging. A local
// path is read instead when one is given, so a build can be pinned to a
// file; such a file may hold either one page's object or a bare array.
func fetchCards(location, cacheDir string) ([]palworldCard, error) {
	var data []byte
	var err error
	if emit.IsURL(location) {
		data, err = emit.Upstream{
			Source:    "palworldtcg.gg",
			Check:     func(data []byte) error { _, err := parseCards(data); return err },
			CacheDir:  cacheDir,
			CacheName: "palworld-cards.json",
		}.Cached(func() ([]byte, error) { return pagedCards(location) })
	} else {
		data, err = os.ReadFile(location)
	}
	if err != nil {
		return nil, err
	}
	return parseCards(data)
}

// maxPages is a page count nothing sane reaches, so a server answering with
// a cycle of next links fails the fetch rather than running forever.
const maxPages = 200

// pagedCards walks the API's pages from the first and splices the rows into
// one bare array, as the tagging workflow's fetch script writes them, so the
// cache reads back like a pinned file.
func pagedCards(location string) ([]byte, error) {
	var all []json.RawMessage
	for i := 0; location != ""; i++ {
		if i == maxPages {
			return nil, fmt.Errorf("the list runs past %d pages", maxPages)
		}
		data, err := emit.Fetch(location)
		if err != nil {
			return nil, err
		}
		var page struct {
			Data []json.RawMessage `json:"data"`
			Meta struct {
				Next string `json:"next"`
			} `json:"meta"`
		}
		if err := json.Unmarshal(data, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Data...)
		location = page.Meta.Next
	}
	return json.Marshal(all)
}

// parseCards reads a card list as one page's object or a bare array, and
// refuses one that lists nothing.
func parseCards(data []byte) ([]palworldCard, error) {
	var page palworldPage
	if err := json.Unmarshal(data, &page); err == nil && len(page.Data) > 0 {
		return page.Data, nil
	}
	var bare []palworldCard
	if err := json.Unmarshal(data, &bare); err != nil {
		return nil, err
	}
	if len(bare) == 0 {
		return nil, errors.New("the list names no card")
	}
	return bare, nil
}

// tcgSingles are the product types single cards are filed under, as the
// catalog names them for this game; everything else is sealed by exclusion.
var tcgSingles = tcgplayer.SinglesProductTypes(palworldCategory)

// soulCardName is what every Soul card is called, which is why the label on
// one has to be read rather than joined to it. Ten of them carry the name
// and nothing else, so a qualifier on one either says which Pal is drawn on
// it or how it was handed out, and only the second kind is a promotion.
const soulCardName = "Soul"

// palNames are the Pals this datastore carries, read off the head of every
// card name: "Chillet - Dragon Whisperer" is Chillet, and a Soul card
// labelled "(Chillet)" is the Soul with Chillet on it. Read off the data
// rather than named, because the game's own card list is the list of Pals
// and it grows with every set.
func palNames(singles []single) map[string]bool {
	out := map[string]bool{}
	for _, s := range singles {
		head, _, _ := strings.Cut(s.baseName, " - ")
		if head = strings.TrimSpace(head); head != "" {
			out[strings.ToLower(head)] = true
		}
	}
	return out
}

// promoTypesOf is the labels a printing carries, one at a time and
// lowercased the way every datastore here spells a promo type. The Pal a
// Soul card pictures is not one: nothing promoted a Soul for having Nox on
// it, so the Pal stays the variant it already is.
func promoTypesOf(name string, quals []string, pals map[string]bool) []string {
	out := make([]string, 0, len(quals))
	for _, qual := range quals {
		tag := strings.ToLower(strings.Join(strings.Fields(qual), " "))
		if tag == "" {
			continue
		}
		if name == soulCardName && pals[tag] {
			continue
		}
		// The token is the slug: a promo type is what a query carries and a
		// consumer keys on, and the words a reader is shown are the variant
		// beside it, which this build already writes. The Pal check above
		// reads the words, so the slugging happens after it.
		if slug := emit.PromoSlug(tag); slug != "" && !slices.Contains(out, slug) {
			out = append(out, slug)
		}
	}
	return out
}

// single is a card product with its name taken apart: the base name, the
// collector number, and the parentheticals the election below decides the
// meaning of.
type single struct {
	product  tcgplayer.Product
	number   string
	baseName string
	quals    []string
}

// decompose splits a product name into the base name and its
// parentheticals, dropping the collector number worn as decoration.
func decompose(p tcgplayer.Product, num string) single {
	base, quals := naming.Split(p.Name, num)
	return single{product: p, number: num, baseName: base, quals: quals}
}

// namesOf is what upstream calls the card at a collector number: its own
// names for the number, or for a parallel it lists none of, the base card's.
func namesOf(upstreamNames map[string][]string, number string) []string {
	key := numberKey(number)
	if names := upstreamNames[key]; len(names) > 0 {
		return names
	}
	return upstreamNames[strings.TrimRight(key, "ABCDEFGHIJKLMNOPQRSTUVWXYZ")]
}

// witnessed reports whether one of upstream's names carries a qualifier in
// parentheses, which makes it part of the card's name.
func witnessed(names []string, qual string) bool {
	return slices.ContainsFunc(names, func(name string) bool {
		_, quals := naming.Split(name, "")
		return slices.ContainsFunc(quals, func(q string) bool { return strings.EqualFold(q, qual) })
	})
}

// isPromoGroup reports whether a catalog group hands its cards out rather
// than selling them in packs of its own. The group name is the only thing
// that says so in this category, the way it is the only thing in Yu-Gi-Oh's:
// the rarity names the treatment a card wears and never the promotion that
// handed it out, so a rarity test finds no wholly promotional group here at
// all.
//
// The matcher has been reading the set name for this because the datastore
// never said it - "strings.Contains(strings.ToLower(set.Name), "promo")" - which is the same fact
// asserted twice, in the place that cannot see the catalog.
func isPromoGroup(group tcgplayer.Group) bool {
	return strings.Contains(strings.ToLower(group.Name), "promo")
}

func main() {
	palworldCards := flag.String("palworld-cards", palworldCardsURL, "palworldtcg.gg cards API or a file holding its answer")
	b := build.Start(build.Game{Category: palworldCategory, Rules: validationRules()})
	catalog := b.ReadCatalog()
	build.LogCatalogf(&catalog, "")

	groupByID := build.GroupsByID(catalog.Groups)
	codes := emit.SetCodes(catalog.Groups)
	// The catalog files the booster cards under a rarity's name ("Super
	// Rare") and the trial-deck ones under its code ("TSR"), and upstream
	// writes codes throughout, so every rarity is read in one vocabulary.
	spelled := emit.RarityNames(catalog.Rarities)
	rarityOf := func(code string) string { return cmp.Or(spelled[code], code) }
	printings := emit.PrintingNames(&catalog)
	displayOrder := emit.PrintingDisplayOrder(&catalog)

	// Split the products: every single becomes printings, the non-single
	// types become sealed.
	split := build.SplitProducts(&catalog, tcgSingles, printings)
	var singles []single
	var unnumbered int
	for _, product := range split.Cards {
		num := product.Extended("Number")
		if strings.EqualFold(num, "N/A") {
			num = ""
		}
		if num == "" {
			unnumbered++
		}
		singles = append(singles, decompose(product, num))
	}
	split.LogUnpriced("sku")
	split.RequireCards()
	log.Printf("singles: %d kept (%d without a collector number), %d sealed",
		len(singles), unnumbered, len(split.Sealed))

	// Drop the qualifiers that only echo a field the entry already
	// carries, before the election reads them: a rarity shorthand is never
	// part of a card's name however many printings of the number wear it.
	var echoes int
	for i := range singles {
		s := &singles[i]
		rarity := s.product.Extended("Rarity")
		var kept []string
		for _, q := range s.quals {
			if naming.Redundant(q, rarity, s.number) {
				echoes++
				continue
			}
			kept = append(kept, q)
		}
		s.quals = kept
	}
	log.Printf("qualifiers: %d dropped as an echo of the rarity or the collector number", echoes)

	upstream, err := fetchCards(*palworldCards, b.UpstreamCache)
	if err != nil {
		log.Fatalln("palworldtcg:", err)
	}
	upstream = emit.DropRepeats("palworldtcg", upstream, func(c palworldCard) string { return c.Slug })
	// Stable order, so unchanged data keeps producing byte-identical output.
	slices.SortFunc(upstream, func(a, b palworldCard) int {
		return cmp.Or(cmp.Compare(a.Number, b.Number), cmp.Compare(a.Slug, b.Slug))
	})
	upstreamNames := map[string][]string{}
	for _, u := range upstream {
		if key := numberKey(u.Number); key != "" {
			upstreamNames[key] = append(upstreamNames[key], u.Name)
		}
	}

	// Which parentheticals are part of a card's name is the list's to say,
	// where it has the number: it calls EBP02-089 "Bear Trap (Small)". For
	// a number it does not have, a qualifier every product of the number
	// within its group carries is part of the name, not a variant.
	byNumber := map[string][]*single{}
	for i := range singles {
		if singles[i].number == "" || len(namesOf(upstreamNames, singles[i].number)) > 0 {
			continue
		}
		key := fmt.Sprintf("%d|%s", singles[i].product.GroupID, singles[i].number)
		byNumber[key] = append(byNumber[key], &singles[i])
	}
	nameParens := map[string]bool{}
	for _, bucket := range byNumber {
		if len(bucket) < 2 {
			continue
		}
		common := map[string]int{}
		for _, s := range bucket {
			for _, q := range s.quals {
				common[q]++
			}
		}
		for q, n := range common {
			if n == len(bucket) && !naming.Provenance(q) {
				nameParens[q] = true
			}
		}
	}
	var elected int
	for i := range singles {
		s := &singles[i]
		var name, variant []string
		name = append(name, s.baseName)
		known := namesOf(upstreamNames, s.number)
		for _, q := range s.quals {
			isName := nameParens[q]
			if len(known) > 0 {
				isName = witnessed(known, q)
			}
			if isName {
				name = append(name, "("+q+")")
				elected++
			} else {
				variant = append(variant, q)
			}
		}
		s.baseName = strings.Join(name, " ")
		s.quals = variant
	}
	log.Printf("qualifiers: %d taken into a name, %d distinct spellings elected on the %d numbers upstream does not name",
		elected, len(nameParens), len(byNumber))

	// Emit. Sets are the catalog groups that hold anything.
	sets, tally := build.Sets(&catalog, codes, isPromoGroup)
	tally.Log(sets)

	sort.Slice(singles, func(i, j int) bool {
		return singles[i].product.ProductID < singles[j].product.ProductID
	})
	catalogFinishes := build.Coverage(&catalog, tcgSingles, printings)

	pals := palNames(singles)

	// A product the catalog files with no collector number is a card the
	// game does number, and the list upstream publishes says which: the
	// one Super Special Soul of the booster set is SOUL-002, and the
	// catalog's "Soul (SSS)" of that set at that rarity is it. Left
	// unnumbered, the product cannot cover its own number, and the mint
	// below adds the card a second time beside it, unpriced, with a
	// finish nothing sells it in. Only where upstream names exactly one
	// card of that set, name and rarity: two would be a guess.
	var numbered int
	// Upstream by set and rarity, built at the first unnumbered product.
	// The name stays an EqualFold match within it, which a lower-cased key
	// would not be.
	type setRarity struct{ code, rarity string }
	var bySetRarity map[setRarity][]palworldCard
	for i := range singles {
		s := &singles[i]
		if s.number != "" {
			continue
		}
		if bySetRarity == nil {
			bySetRarity = map[setRarity][]palworldCard{}
			for _, u := range upstream {
				key := setRarity{upstreamSetCode(u), rarityOf(u.Rarity)}
				bySetRarity[key] = append(bySetRarity[key], u)
			}
		}
		code := codes[s.product.GroupID]
		rarity := rarityOf(s.product.Extended("Rarity"))
		var matches []palworldCard
		for _, u := range bySetRarity[setRarity{code, rarity}] {
			if !strings.EqualFold(u.Name, s.baseName) {
				continue
			}
			matches = append(matches, u)
		}
		if len(matches) != 1 {
			log.Printf("number: %q (%d) carries no collector number and upstream names %d cards of that name and rarity in %s; kept unnumbered",
				s.product.Name, s.product.ProductID, len(matches), code)
			continue
		}
		s.number = englishNumber(matches[0].Number)
		numbered++
		log.Printf("number: %q (%d) carries no collector number; upstream files the %s %q of %s at %s",
			s.product.Name, s.product.ProductID, rarity, s.baseName, code, s.number)
	}
	if numbered > 0 {
		log.Printf("number: %d unnumbered products took their number from upstream", numbered)
	}

	cards := slices.Grow([]*emit.Card(nil), len(singles))
	for _, s := range singles {
		productID := s.product.ProductID
		for _, finish := range emit.OrderedFinishes(printings[productID], displayOrder) {
			entry := &emit.Card{
				ID:            emit.IDBase(s.number, productID) + emit.FinishSuffix(finish),
				Name:          s.baseName,
				SetCode:       codes[s.product.GroupID],
				Number:        s.number,
				Rarity:        rarityOf(s.product.Extended("Rarity")),
				Finish:        finish,
				Type:          s.product.Extended("CardType"),
				Color:         s.product.Extended("Color"),
				Image:         emit.ImageURL(s.product.ImageURL),
				ExternalLinks: emit.Links{TCGPlayerID: productID},
			}
			if len(s.quals) > 0 {
				entry.Variant = strings.Join(s.quals, " ")
				entry.PromoTypes = promoTypesOf(s.baseName, s.quals, pals)
			}
			cards = append(cards, entry)
		}
	}

	// The other half of the datastore: the cards the game prints that
	// TCGplayer sells no single of. A minted entry names no product
	// because there is none - nothing prices it - and it is carried so a
	// listing of one resolves rather than falling through to whatever
	// shares its number. Its id holds no product id at all, which is what
	// keeps the two namespaces apart: a catalog id always carries
	// "_<product id>" before its finish suffix and a minted one never can.
	// The catalog files each rarity at a number of its own; upstream folds
	// most into the base card and lists some parallels of BP03 apart.
	carriedNumbers := map[string]bool{}
	for _, s := range singles {
		if s.number != "" {
			carriedNumbers[numberKey(s.number)] = true
		}
	}
	var minted, unplaced, unrated int
	mintedIDs := map[string]bool{}
	for _, u := range upstream {
		if u.Number == "" || carriedNumbers[numberKey(u.Number)] {
			continue
		}
		code := upstreamSetCode(u)
		if _, known := sets[code]; !known {
			// A card whose set this datastore does not carry has nowhere
			// to be filed, and a set invented for it would be a set no
			// product references. Logged rather than dropped silently.
			unplaced++
			log.Printf("palworldtcg: %s (%s) names set %q, which holds no product here; not minted",
				u.Number, u.Name, u.SetCode)
			continue
		}
		number := englishNumber(u.Number)
		id := emit.IDStem(number)
		if id == "" || mintedIDs[id] {
			unplaced++
			log.Printf("palworldtcg: %s (%s) mints no usable id; not minted", u.Number, u.Name)
			continue
		}
		mintedIDs[id] = true
		rarity := u.Rarity
		if name, known := spelled[rarity]; known {
			rarity = name
		} else if rarity != "" {
			unrated++
		}
		cards = append(cards, &emit.Card{
			ID:      id,
			Name:    u.Name,
			SetCode: code,
			Number:  number,
			Rarity:  rarity,
			Finish:  emit.PlainPrinting(&catalog),
			Type:    u.CardType,
			Color:   strings.Join(u.Color, " "),
			Colors:  u.Color,
		})
		minted++
	}
	// The direction nothing else counts: an upstream card this datastore
	// does not hold would be invisible, since the coverage invariant only
	// looks at the catalog side.
	log.Printf("palworldtcg: %d cards upstream, %d minted for printings TCGplayer sells no single of (%d unplaced, %d carrying a rarity code this build does not spell)",
		len(upstream), minted, unplaced, unrated)

	sealed := build.SealedEntries(split.Sealed, build.GroupShelf(groupByID, codes), strings.ToLower, b.SealedIDs())
	log.Printf("emitting %d sets, %d card entries over %d products, %d sealed",
		len(sets), len(cards), len(singles), len(sealed))
	build.LogCoverage(len(singles), catalogFinishes)

	doc := &emit.Datastore{
		Game:       "palworld",
		Properties: properties,
		Sets:       sets,
		Cards:      cards,
		Sealed:     sealed,
	}
	doc.Lists()
	doc.DropRepeatedFinishes()
	doc.DropEmptySets()
	created := build.AddCreated(doc, b.SealedIDs(), strings.ToLower, build.ProductIDs(catalog.Products))
	b.Publish(doc, build.Contract{
		Finishes: catalogFinishes, Split: split, Carried: len(singles), Created: created,
	})
}

// properties orders the values of the fields a consumer ranks cards by:
// rarities rarest first, the trial-deck ones beside the booster ones rather
// than under them, since a deck's cards are its own run, and the prototype
// cards last; and colours in the card list's order.
var properties = map[string][]string{
	"rarity": {
		"Promo", "Super Special Soul", "Super Special Parallel",
		"Trial Deck Super Parallel", "Super Parallel", "Over Super Rare",
		"Trial Deck Super Rare", "Super Rare", "Double Rare", "Rare",
		"Trial Deck Rare", "Uncommon", "Common", "Trial Deck", "None",
	},
	"color": {"Red", "Blue", "Green", "Purple", "Colorless"},
}

// validationRules are what this game adds to the shared re-read of the
// output: rarity is in the identity, as it is for Gundam, because one
// number is sold at more than one rarity.
func validationRules() validate.Rules {
	return validate.Rules{
		Game:     "palworld",
		Fields:   map[string]string{"color": "colors"},
		Identity: []string{"name", "number", "setCode", "rarity", "variant"},
	}
}
