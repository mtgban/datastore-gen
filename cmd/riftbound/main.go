// Command riftbound-datastore builds the Riftbound datastore file consumed
// by go-mtgban's matcher/riftbound loader: it downloads the official
// card-gallery payload (resolving the current site build id), stamps every
// printing with the TCGplayer product id resolving to it, and appends the
// printings TCGplayer carries but the gallery does not, the promotional
// ones as separate promo-typed sets, so promo listings resolve to their own
// uuids instead of polluting the main printings.
//
// The gallery says which printings are published, never which products
// exist: every product the catalog types as a card becomes a printing, and
// validate refuses a build that left one out. A group the gallery has no
// set for is a set of its own rather than a group to skip — the sealed
// products of such a group were being published while its singles were
// dropped, which is not a position the gallery has any say in. A dual-faced
// token product is adopted like any other printing the gallery does not
// carry: the gallery files one row per face and the catalog sells the card
// once under both names, so the composite number is the printing's own and
// the single-face rows keep theirs. A product the catalog gives no number
// publishes none, and its id is spelled from the product as every adopted
// printing's is.
//
// The output is the gallery payload itself with the extra data merged into
// the gallery blade, so matcher/riftbound loads it unchanged — and it is
// re-read and structurally verified before being written, so a broken
// upstream payload can never be published.
//
// This repository is deliberately standalone: it produces JSON and depends
// on nothing, so a datastore change never waits on a go-mtgban tag. The
// few helpers the loader also has are duplicated here instead of imported.
package main

import (
	"cmp"
	"encoding/json"
	"errors"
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
	"time"
	"unicode"

	"github.com/mtgban/datastore-gen/internal/baseline"
	"github.com/mtgban/datastore-gen/internal/build"
	"github.com/mtgban/datastore-gen/internal/emit"
	"github.com/mtgban/datastore-gen/internal/handtable"
	"github.com/mtgban/datastore-gen/internal/sealedids"
	"github.com/mtgban/datastore-gen/internal/validate"
	"github.com/mtgban/go-tcgplayer"
)

const (
	galleryPageURL = "https://playriftbound.com/en-us/card-gallery/"
	galleryDataURL = "https://playriftbound.com/_next/data/%s/en-us/card-gallery.json"

	// riftboundCategory is Riftbound's TCGplayer category, the one the
	// catalog dump is expected to carry.
	riftboundCategory = 89

	// A render of the gallery is cached for ten seconds, so a fetch that
	// waits half a minute reads a new one. 14 of 20 read so on 2026-10-02
	// repeated a row, which twenty attempts leave at a 0.1% refusal.
	galleryAttempts = 20
	galleryPause    = 30 * time.Second
)

// tcgSingles are the product types single cards are filed under, as the
// catalog names them for this game. Everything else the catalog carries is
// a sealed product: the comparison is against the singles types rather
// than a list of sealed ones, so a type TCGplayer adds later lands on the
// sealed side where it is noticed instead of silently passing as a single.
var tcgSingles = tcgplayer.SinglesProductTypes(riftboundCategory)

var buildIDRe = regexp.MustCompile(`"buildId":"([^"]+)"`)

// galleryPayload reads the card-gallery payload: a local file when one is
// named, the live site otherwise, resolving the build id the data URL is
// keyed by, with the last clean render standing in when the site will not
// answer. A payload listing a card row twice is refused either way.
func galleryPayload(location, cacheDir string) ([]byte, error) {
	if location != "" {
		payload, err := os.ReadFile(location)
		if err != nil {
			return nil, err
		}
		repeated := repeatedRows(payload)
		if len(repeated) > 0 {
			return nil, fmt.Errorf("%s lists %s twice", location, strings.Join(repeated, ", "))
		}
		return payload, nil
	}
	return emit.Upstream{
		Source:    "gallery",
		Check:     readsAsGallery,
		CacheDir:  cacheDir,
		CacheName: "gallery.json",
	}.Cached(func() ([]byte, error) {
		page, err := emit.Fetch(galleryPageURL)
		if err != nil {
			return nil, err
		}
		m := buildIDRe.FindSubmatch(page)
		if m == nil {
			return nil, fmt.Errorf("%s: no buildId in the page", galleryPageURL)
		}
		return cleanGallery(fmt.Sprintf(galleryDataURL, m[1]), galleryAttempts, galleryPause)
	})
}

// readsAsGallery says whether a payload is a gallery render worth keeping:
// it lists at least one card row, and none twice.
func readsAsGallery(payload []byte) error {
	var doc galleryDocument
	if err := json.Unmarshal(payload, &doc); err != nil {
		return err
	}
	var rows int
	for _, blade := range doc.PageProps.Page.Blades {
		rows += len(blade.Cards.Items)
	}
	if rows == 0 {
		return errors.New("the payload lists no card row")
	}
	if repeated := repeatedRows(payload); len(repeated) > 0 {
		return fmt.Errorf("the payload lists %s twice", strings.Join(repeated, ", "))
	}
	return nil
}

// cleanGallery fetches the gallery data until a render lists every card row
// once. Each render pages Riot's card list afresh, and a bad one serves a row
// twice in place of another card, which the build then adopted from the
// catalog under a new uuid: 4 of 6 fetches on 2026-10-02.
func cleanGallery(url string, attempts int, pause time.Duration) ([]byte, error) {
	for attempt := 1; ; attempt++ {
		payload, err := emit.Fetch(url)
		if err != nil {
			return nil, err
		}
		repeated := repeatedRows(payload)
		if len(repeated) == 0 {
			return payload, nil
		}
		if attempt >= attempts {
			return nil, fmt.Errorf("%d renders all listed a card row twice, the last %s",
				attempts, strings.Join(repeated, ", "))
		}
		log.Printf("gallery: render %d of %d lists %s twice; fetching again in %s",
			attempt, attempts, strings.Join(repeated, ", "), pause)
		time.Sleep(pause)
	}
}

// galleryDocument is the slice of the gallery payload the row checks read.
type galleryDocument struct {
	PageProps struct {
		Page struct {
			Blades []struct {
				Type  string `json:"type"`
				Cards struct {
					Items []any `json:"items"`
				} `json:"cards"`
			} `json:"blades"`
		} `json:"page"`
	} `json:"pageProps"`
}

// repeatedRows lists the ids of the card rows a gallery payload serves more
// than once, identical in every field. A different row under an id already
// taken is a printing of its own, which respellSharedIDs carries.
func repeatedRows(payload []byte) []string {
	var doc galleryDocument
	// A payload of another shape is main's to refuse, saying what is missing
	err := json.Unmarshal(payload, &doc)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	// Two rows alike share an id, so a row is encoded only once a second
	// row has come under its id, and the first is encoded then.
	ids := map[string]bool{}
	pending := map[string]any{}
	var repeated []string
	for _, blade := range doc.PageProps.Page.Blades {
		if blade.Type != "riftboundCardGallery" {
			continue
		}
		for _, row := range blade.Cards.Items {
			item, _ := row.(map[string]any)
			id, _ := item["id"].(string)
			if !ids[id] {
				ids[id] = true
				pending[id] = row
				continue
			}
			if first, waiting := pending[id]; waiting {
				delete(pending, id)
				if encoded, err := json.Marshal(first); err == nil {
					seen[string(encoded)] = true
				}
			}
			// Map keys encode sorted, so two rows encode alike only when
			// every field is the same.
			encoded, err := json.Marshal(row)
			if err != nil {
				continue
			}
			if seen[string(encoded)] {
				repeated = append(repeated, fmt.Sprint(item["id"]))
			}
			seen[string(encoded)] = true
		}
	}
	return repeated
}

// catalogFinishes is the category's plain and foil printings, as the dump
// names them. The pair is what a product the catalog prices nothing for
// falls back to, and the names are the catalog's to choose: written here
// they would be a second opinion about somebody else's data, and the wrong
// one the day TCGplayer renames a printing.
func catalogFinishes(c *tcgplayer.CatalogDump) []string {
	seen := map[string]string{}
	for _, printing := range c.Printings {
		switch finish := canonicalFinish(printing.Name); finish {
		case "nonfoil", "foil":
			if _, found := seen[finish]; !found {
				seen[finish] = printing.Name
			}
		}
	}
	var out []string
	for _, finish := range []string{"nonfoil", "foil"} {
		if name := seen[finish]; name != "" {
			out = append(out, name)
		}
	}
	return out
}

// canonicalFinish spells a finish the way a uuid carries it. The datastore
// names a finish the way TCGplayer prices it; the uuids were spelled this way
// before it did, and a uuid that moves resolves to nothing rather than
// erroring, so the two vocabularies are kept apart here rather than merged.
func canonicalFinish(name string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			out.WriteRune(r)
		}
	}
	folded := out.String()
	// "Normal" is what TCGplayer calls a plain printing in every category
	if folded == "normal" {
		return "nonfoil"
	}
	return folded
}

// pricedSingles splits the products the catalog types as a card into the
// ones it prices a sku for, which the entries must carry exactly, and the
// names of the ones it prices nothing for yet, which have no printing to
// carry until it does.
func pricedSingles(products []tcgplayer.Product, finishes map[int][]string) (map[int]bool, []string) {
	priced := map[int]bool{}
	var unpriced []string
	for _, product := range products {
		if !slices.Contains(tcgSingles, product.ProductType) {
			continue
		}
		if len(finishes[product.ProductID]) == 0 {
			unpriced = append(unpriced, fmt.Sprintf("%q (%d)", product.Name, product.ProductID))
			continue
		}
		priced[product.ProductID] = true
	}
	return priced, unpriced
}

// isPromoGroup reports whether a TCGplayer group holds promotional printings
// rather than a main set the gallery already covers (or will cover once
// published, like preview-season sets). The name says so for most; a group
// named for its collection says it through what it sells, "Riftbound x K/DA:
// Couture Collection (Sealed Promotional Bundle)". Every sealed product has to
// be such a bundle, since a main set selling one beside its boosters is still
// a main set.
func isPromoGroup(g tcgplayer.Group, products []tcgplayer.Product) bool {
	if strings.Contains(g.Name, "Promotional") || strings.Contains(g.Name, "Bundle") {
		return true
	}
	bundles := 0
	for _, product := range products {
		if slices.Contains(tcgSingles, product.ProductType) {
			continue
		}
		if !strings.Contains(product.Name, "Promotional Bundle") {
			return false
		}
		bundles++
	}
	return bundles > 0
}

// numberFor is the collector number a printing is keyed under while it is
// matched to the gallery and its siblings: the catalog's own Number, or the
// product id where the catalog gives none. Six digits is no shape a
// Riftbound collector number takes, so such a key matches nothing; it is
// never published (withPublicCode).
func numberFor(product tcgplayer.Product) string {
	number := catalogNumber(product)
	if number != "" {
		return number
	}
	return strconv.Itoa(product.ProductID)
}

// publicCode spells the code the gallery gives a printing, "<set>-<number>",
// without the spacing a dual-faced number wears around its slash: the loader
// reads a printing's number back off this code by cutting at the slash, and
// "T06 // T04" would leave it a number ending in a space to compare a
// storefront's own against.
func publicCode(setCode, number string) string {
	return setCode + "-" + strings.Join(strings.Fields(number), "")
}

// numberFixes are the numbers the catalog gets wrong, by product id: the
// Jarvan IV signature is filed at 179*/167, Aphelios's number, where its
// unsigned twin 722306 is 176/167 and Cardmarket and Star City Games say 176*.
var numberFixes = handtable.New("numberFixes", map[int]string{
	724641: "176*/167",
})

// catalogNumber is the catalog's own Number, or "" where it gives none or
// only blanks, read by numberFor and withPublicCode alike so the two cannot
// disagree on which products are numbered.
func catalogNumber(product tcgplayer.Product) string {
	number := strings.TrimSpace(product.Extended("Number"))
	fix, found := numberFixes.Rows()[product.ProductID]
	if found && fix != number {
		numberFixes.Use(product.ProductID)
		return fix
	}
	return number
}

// foldedProducts are the products the catalog moved into Riftbound Bundles
// (24977) when it stopped listing their groups, keyed by product id to the
// group they were filed under. A set code is part of every id the build
// writes, so leaving them folded would re-key their printings and drop
// the four sets.
var foldedProducts = handtable.New("foldedProducts", map[int]int{
	658333: 24502, 670598: 24502, 672073: 24502, 672083: 24502, 672088: 24502,
	722659: 24502, 722660: 24502, 722662: 24502,
	710238: 24797, 710873: 24797, 710874: 24797, 710875: 24797,
	716007: 24861, 716008: 24861, 716010: 24861, 716012: 24861,
	716013: 24861, 716015: 24861, 716016: 24861, 716018: 24861,
	716020: 24861, 716021: 24861, 716022: 24861, 716024: 24861,
	716026: 24861, 716028: 24861, 716034: 24861, 716035: 24861,
	716036: 24861,
	732649: 24943, 732651: 24943, 732652: 24943, 732653: 24943,
	732654: 24943, 732655: 24943,
})

// foldedGroups are the groups behind foldedProducts, as the catalog listed
// them before dropping them.
var foldedGroups = handtable.New("foldedGroups", map[int]tcgplayer.Group{
	24502: {GroupID: 24502, Name: "Riftbound Worlds Bundle 2025", Abbreviation: "RWB", PublishedOn: "2025-10-28T00:00:00", CategoryID: riftboundCategory},
	24797: {GroupID: 24797, Name: "Secret Garden", Abbreviation: "SGN", PublishedOn: "2025-07-30T00:00:00", CategoryID: riftboundCategory},
	24861: {GroupID: 24861, Name: "T1 2025 Worlds Champion Bundles", Abbreviation: "T12025", PublishedOn: "2026-08-01T00:00:00", CategoryID: riftboundCategory},
	24943: {GroupID: 24943, Name: "Riftbound x K/DA: Couture Collection", Abbreviation: "RXK/DA", PublishedOn: "2026-11-11T00:00:00", CategoryID: riftboundCategory},
})

// unfoldGroups files foldedProducts back under their groups, and restores
// a group the catalog no longer lists. A row counts as used only while the
// catalog still disagrees, so the hand table report names the ones TCGplayer
// has since put back.
func unfoldGroups(catalog *tcgplayer.CatalogDump) {
	listed := map[int]bool{}
	for _, group := range catalog.Groups {
		listed[group.GroupID] = true
	}
	for _, id := range slices.Sorted(maps.Keys(foldedGroups.Rows())) {
		if !listed[id] {
			foldedGroups.Use(id)
			catalog.Groups = append(catalog.Groups, foldedGroups.Rows()[id])
		}
	}
	for i, product := range catalog.Products {
		group, found := foldedProducts.Rows()[product.ProductID]
		if found && product.GroupID != group {
			foldedProducts.Use(product.ProductID)
			catalog.Products[i].GroupID = group
		}
	}
}

// withPublicCode gives a printing the gallery's code, which its number is
// published from, where the catalog files the product under one. One filed
// with none publishes neither (SPECIFICATIONS §2.2): 2 products on 2026-11-03.
func withPublicCode(item map[string]any, setCode string, product tcgplayer.Product) {
	if number := catalogNumber(product); number != "" {
		item["publicCode"] = publicCode(setCode, number)
	}
}

// stampNumber publishes the number a printing's code carries, as written.
func stampNumber(item map[string]any) {
	if code, ok := item["publicCode"].(string); ok {
		if number := numberWritten(code); number != "" {
			item["number"] = number
		}
	}
}

// numberWritten is the collector number as a storefront writes it: what
// follows the set prefix, without the "/total" tail, in the case the
// gallery printed it. numberOf beside it folds the same string for
// comparison, lowercasing and stripping leading zeros; this one is the
// value the datastore publishes, because every other game here publishes
// the number as written.
func numberWritten(code string) string {
	if idx := strings.IndexByte(code, '-'); idx >= 0 {
		code = code[idx+1:]
	}
	return printedTotal.ReplaceAllString(strings.Join(strings.Fields(code), ""), "")
}

// printedTotal is the set size a public code prints after the number,
// "227/298", which is not part of the number. A fused token's second face,
// "T02//T04", is: the number is written as both faces and a card named
// "Bird // Buff" is not the T02 the gallery lists alone.
var printedTotal = regexp.MustCompile(`/\d+$`)

// numberOf reduces a collector number or public code to the loader's
// canonical form: what follows any set prefix, without the "/total" tail.
func numberOf(code string) string {
	return strings.ToLower(canonicalNumber(numberWritten(code)))
}

// canonicalNumber strips leading zeros from the digit run of a collector
// number, preserving any letter prefix ("T01" -> "T1") and any suffix
// ("066a" -> "66a"), duplicating the loader's CanonicalNumber so this
// repository depends on nothing.
func canonicalNumber(number string) string {
	i := 0
	for i < len(number) && (number[i] < '0' || number[i] > '9') {
		i++
	}
	prefix, rest := number[:i], number[i:]
	trimmed := strings.TrimLeft(rest, "0")
	if trimmed == "" && rest != "" {
		trimmed = "0"
	}
	return prefix + trimmed
}

// setAsideLimit is how many gallery rows a build goes on without. A product
// whose row is set aside is adopted under an id of its own, so its uuids
// move: a cost of one card, and past a handful it is the page that changed.
const setAsideLimit = 10

// listedRows is the gallery's sets and the card rows that name an id, a name
// and a set, beside what each of the others is. A row's set is one the
// gallery lists or, where only the catalog has its group, one added under the
// group's name; a row of neither, like one missing its identity, prints
// nothing a consumer could file.
func listedRows(sets, rows []any, groupNames map[string]string) (setItems, cardItems []any, aside []string) {
	listed := map[string]bool{}
	for _, raw := range sets {
		set, _ := raw.(map[string]any)
		id, _ := set["id"].(string)
		if id == "" || listed[id] {
			aside = append(aside, fmt.Sprintf("set %v (%v)", set["name"], set["id"]))
			continue
		}
		if name, _ := set["name"].(string); name == "" {
			set["name"] = cmp.Or(groupNames[id], id)
		}
		listed[id] = true
		setItems = append(setItems, set)
	}
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		id, _ := row["id"].(string)
		name, _ := row["name"].(string)
		code := setOf(row)
		if id == "" || name == "" || code == "" || !listed[code] && groupNames[code] == "" {
			aside = append(aside, fmt.Sprintf("card %v (%v) in set %q", row["name"], row["id"], code))
			continue
		}
		if !listed[code] {
			listed[code] = true
			setItems = append(setItems, map[string]any{"id": code, "name": groupNames[code]})
		}
		cardItems = append(cardItems, row)
	}
	return setItems, cardItems, aside
}

// splitQualifiers splits the trailing parenthetical qualifiers off a
// product name: "Sett - The Boss (Metal) (Best Of)" yields the base name
// and the qualifiers in order. A name that is nothing but a parenthetical
// stays whole.
// adoptedCard builds a gallery card entry for a printing only the catalog
// knows about, so a set carries every printing sold under its name rather
// than only those the gallery published. It goes by the name, the subtitle
// and the tags of named, the gallery's own row of the card where there is
// one, and otherwise by the catalog's name.
func adoptedCard(group tcgplayer.Group, setCode string, product tcgplayer.Product, number string, printings []string, named map[string]any) map[string]any {
	name, qualifiers := splitQualifiers(product.Name)
	if given, _ := named["name"].(string); given != "" {
		name = given
	}
	qualifiers = unnamedQualifiers(qualifiers, name)
	kept := keptQualifiers(qualifiers, number)
	promoTypes := promoTypesOf(qualifiers, number)

	item := map[string]any{
		"id":                 fmt.Sprintf("%s-%d", strings.ToLower(setCode), product.ProductID),
		"name":               name,
		"orientation":        "portrait",
		"tcgplayerProductId": product.ProductID,
		"finishes":           printings,
		"set": map[string]any{
			"value": map[string]any{
				"id":    setCode,
				"label": group.Name,
			},
		},
		"rarity": map[string]any{
			"value": map[string]any{
				"id": strings.ToLower(product.Extended("Rarity")),
			},
		},
		"cardImage": map[string]any{
			"url": emit.ImageURL(product.ImageURL),
		},
	}
	for _, field := range []string{"subtitle", "tags"} {
		if value, found := named[field]; found {
			item[field] = value
		}
	}
	withPublicCode(item, setCode, product)
	if len(promoTypes) > 0 {
		item["promoTypes"] = promoTypes
		item["variant"] = strings.Join(kept, " ")
	}
	return item
}

// keptQualifiers is the qualifiers that say something about a printing, in
// the spelling the catalog wrote them. Both kinds of printing read it - the
// ones adopted into a gallery set and the ones minted into a set of their
// own - because a qualifier means the same thing either way, and a rule
// written on one path alone reaches half the cards: the six runes the
// promotional set carries were labelled "r01c" through "r06c" while their
// siblings on the other path were not.
//
// A qualifier that only repeats the collector number ("Fury Rune (R01c)"
// filed at R01c) says nothing the number field does not, and would cost the
// name every storefront actually writes. A qualifier naming another set
// ("Body Rune (Vendetta)", filed at R04b in the promotional set) is not
// that: it says which release the rune was printed for, and stays. Nor
// is a bare letter ("Body Rune (B)" at 126b): the number cannot be read from
// it, and it is all that tells a listing with no number from the plain rune.
//
// "Promo" on the end of a label says what the set the printing is filed
// under already says.
func keptQualifiers(qualifiers []string, number string) []string {
	out := make([]string, 0, len(qualifiers))
	for _, qualifier := range qualifiers {
		if strings.EqualFold(numberOf(qualifier), numberOf(number)) {
			continue
		}
		qualifier = strings.Join(strings.Fields(qualifier), " ")
		if trimmed := strings.TrimSuffix(qualifier, " Promo"); trimmed != "" {
			qualifier = trimmed
		}
		if qualifier == "" || slices.ContainsFunc(out, func(s string) bool {
			return strings.EqualFold(s, qualifier)
		}) {
			continue
		}
		out = append(out, qualifier)
	}
	return out
}

// unnamedQualifiers drops the qualifiers the gallery's own name already
// carries. Riot names the starter-deck printings "Lady of Luminosity -
// Starter" and the catalog writes "Lux, Lady of Luminosity (Starter)" beside
// them, so the word is the card's name rather than a promotion of it -
// stamping it would put "Starter" in a variant as well, and a storefront
// that named it once would have to name it twice to be found. The name has to
// carry it as words of its own: "Metal" is not in "Metallic".
func unnamedQualifiers(qualifiers []string, name string) []string {
	out := make([]string, 0, len(qualifiers))
	for _, qualifier := range qualifiers {
		if slug := emit.PromoSlug(qualifier); slug != "" && namesWords(name, slug) {
			continue
		}
		out = append(out, qualifier)
	}
	return out
}

// namesWords is whether a run of whole words of the name slugs to slug.
func namesWords(name, slug string) bool {
	words := strings.FieldsFunc(name, func(c rune) bool {
		return !unicode.IsLetter(c) && !unicode.IsDigit(c) && c != '\''
	})
	for i := range words {
		for j := i + 1; j <= len(words); j++ {
			if emit.PromoSlug(strings.Join(words[i:j], " ")) == slug {
				return true
			}
		}
	}
	return false
}

// promoParts is the qualifiers the catalog writes as one phrase and this
// datastore says as the facts they are.
//
// TCGplayer files the five T1 Worlds Champion cards under the bundle each
// copy shipped in - "T1 Worlds Champion Player Bundle" on the T1A run,
// "T1 Worlds Champion Signature Edition Bundle" on the T1S one - which
// spells one commemorative run two ways and buries its name in a token
// 38 characters long that no query can be expected to carry. They are the
// same promotion; which bundle a copy came in is the second fact about it,
// the way "Metal" and "Best Of" are two facts on the printings beside them.
//
// Only the promo types split. The variant keeps the catalog's phrase whole,
// so the words a storefront writes are still the words this datastore shows.
var promoParts = handtable.New("promoParts", map[string][]string{
	"T1 Worlds Champion Player Bundle":            {"T1 Worlds Champion", "Player Bundle"},
	"T1 Worlds Champion Signature Edition Bundle": {"T1 Worlds Champion", "Signature Edition Bundle"},
})

// promoTypesOf is those labels lowercased, the way every datastore here
// spells a promo type.
func promoTypesOf(qualifiers []string, number string) []string {
	kept := keptQualifiers(qualifiers, number)
	out := make([]string, 0, len(kept))
	for _, qualifier := range kept {
		for _, part := range promoPartsOf(qualifier) {
			if slug := emit.PromoSlug(part); slug != "" && !slices.Contains(out, slug) {
				out = append(out, slug)
			}
		}
	}
	return out
}

// promoPartsOf is what a qualifier says, which is the qualifier itself
// wherever it says one thing.
func promoPartsOf(qualifier string) []string {
	for phrase, parts := range promoParts.Rows() {
		if strings.EqualFold(phrase, qualifier) {
			promoParts.Use(phrase)
			return parts
		}
	}
	return []string{qualifier}
}

// domains gives a printing the gallery did not publish the domain its card
// has: the one every gallery printing of its name carries, and otherwise the
// catalog's own, whose "None" is the gallery's colorless. The two agreed on
// all 151 printings both answered for on 2026-10-02; without either, a
// printing reads as colorless downstream.
type domains struct {
	byName      map[string]any
	values      map[string]any
	fromGallery int
	fromCatalog int
	missing     []string
}

// domainsOf reads the gallery's own domains: by card name, where every
// printing of the name carries the same one, and each value as Riot spells
// it.
func domainsOf(items []any) *domains {
	d := &domains{byName: map[string]any{}, values: map[string]any{}}
	keys := map[string]string{}
	for _, raw := range items {
		item, _ := raw.(map[string]any)
		domain, _ := item["domain"].(map[string]any)
		values, _ := domain["values"].([]any)
		var ids []string
		for _, v := range values {
			value, _ := v.(map[string]any)
			id, _ := value["id"].(string)
			if id == "" {
				continue
			}
			ids = append(ids, id)
			if _, found := d.values[id]; !found {
				d.values[id] = value
			}
		}
		if len(ids) == 0 {
			continue
		}
		slices.Sort(ids)
		key := strings.Join(ids, ";")
		name, _ := item["name"].(string)
		prior, seen := keys[name]
		if !seen {
			keys[name] = key
			d.byName[name] = domain
			continue
		}
		// Two cards under one name, like the two Ahris, name no domain
		if prior != key {
			delete(d.byName, name)
		}
	}
	return d
}

// stamp gives a printing built from the catalog its card's domain.
func (d *domains) stamp(item map[string]any, product tcgplayer.Product) {
	name, _ := item["name"].(string)
	if domain, found := d.byName[name]; found {
		item["domain"] = domain
		d.fromGallery++
		return
	}
	var values []any
	for _, word := range strings.Split(product.Extended("Domain"), ";") {
		id := strings.ToLower(strings.TrimSpace(word))
		if id == "none" {
			id = "colorless"
		}
		if id == "" {
			continue
		}
		// A domain the gallery has never shown is not one to invent
		value, found := d.values[id]
		if !found {
			values = nil
			break
		}
		values = append(values, value)
	}
	if len(values) == 0 {
		d.missing = append(d.missing, fmt.Sprintf("%q (%d)", product.Name, product.ProductID))
		return
	}
	item["domain"] = map[string]any{"label": "Domain", "values": values}
	d.fromCatalog++
}

// sameCard keys a product by the card it prints: the catalog's name for it
// and the ordinal its number counts, so 246, 246a and the signed 246* are
// one card and 246 and 247 are two.
func sameCard(product tcgplayer.Product) string {
	name, _ := splitQualifiers(product.Name)
	return name + "|" + strings.TrimRight(numberOf(numberFor(product)), "abcdefghijklmnopqrstuvwxyz*")
}

// printingUUID is the uuid a printing is quoted by: the card's id with the
// finish spelled onto it, and the bare id for the plain printing.
//
// Every other datastore here leaves the plain printing unsuffixed - pokemon's
// "100-102_42348", lorcana's "1" against its "1_foil" - and this one alone
// wrote "_nonfoil" out. A reader holding eight games should not have to know
// which one it is looking at to know what a plain printing is called.
func printingUUID(id, finish string) string {
	canonical := canonicalFinish(finish)
	if canonical == "" || canonical == "nonfoil" {
		return id
	}
	return id + "_" + canonical
}

// respellSharedIDs gives every card row an id of its own. The gallery has
// published two printings under one: from 2026-09-20 to 09-22 Vendetta's
// Signature #192 wore the Overnumbered row's id and number, and three nightly
// builds stopped on it. An id is what each printing's price uuid is spelled
// from, so two rows cannot share one, and neither may be dropped: both are
// real printings.
//
// The id stays with the row a product priced, so that product keeps the uuid
// it has always had; with none priced, the first row keeps it. Every other
// row is spelled from its own product, the way an adopted printing is, or
// numbered after the id where it names none. It returns what it respelled.
func respellSharedIDs(items []any) []string {
	rowsByID := map[string][]map[string]any{}
	taken := map[string]bool{}
	var order []string
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		id := fmt.Sprint(item["id"])
		if _, seen := rowsByID[id]; !seen {
			order = append(order, id)
		}
		rowsByID[id] = append(rowsByID[id], item)
		taken[id] = true
	}
	var respelled []string
	for _, id := range order {
		rows := rowsByID[id]
		if len(rows) < 2 {
			continue
		}
		keeper := 0
		for i, row := range rows {
			if productOf(row) != 0 {
				keeper = i
				break
			}
		}
		next := 2
		for i, row := range rows {
			if i == keeper {
				continue
			}
			var fresh string
			if product, set := productOf(row), setOf(row); product != 0 && set != "" {
				fresh = fmt.Sprintf("%s-%d", strings.ToLower(set), product)
			}
			for fresh == "" || taken[fresh] {
				fresh = fmt.Sprintf("%s-%d", id, next)
				next++
			}
			taken[fresh] = true
			row["id"] = fresh
			respelled = append(respelled, id+" as "+fresh)
		}
	}
	return respelled
}

// productOf is the TCGplayer product a card row is priced by, 0 for none.
func productOf(row map[string]any) int {
	switch id := row["tcgplayerProductId"].(type) {
	case int:
		return id
	case float64:
		return int(id)
	}
	return 0
}

// setOf is the gallery's code for the set a card row is filed in.
func setOf(row map[string]any) string {
	set, _ := row["set"].(map[string]any)
	value, _ := set["value"].(map[string]any)
	id, _ := value["id"].(string)
	return id
}

func splitQualifiers(name string) (string, []string) {
	base := strings.TrimSpace(name)
	var qualifiers []string
	for strings.HasSuffix(base, ")") {
		idx := strings.LastIndexByte(base, '(')
		if idx <= 0 {
			break
		}
		qualifiers = append([]string{strings.TrimSpace(base[idx+1 : len(base)-1])}, qualifiers...)
		base = strings.TrimSpace(base[:idx])
	}
	if base == "" {
		return strings.TrimSpace(name), nil
	}
	return base, qualifiers
}

// stampLinks gives an item its identifiers from the bare product id it
// carries, and none when it has none.
func stampLinks(item map[string]any) {
	delete(item, "identifiers")
	var links emit.Links
	if id, ok := item["tcgplayerProductId"].(float64); ok && id != 0 {
		links.TCGPlayerID = int(id)
	} else if id, ok := item["tcgplayerProductId"].(int); ok && id != 0 {
		links.TCGPlayerID = id
	} else {
		return
	}
	if ids, _ := links.Identifiers(); len(ids) > 0 {
		item["identifiers"] = ids
	}
}

// validate decodes an encoded datastore and checks its shape: the gallery
// blade present, every set and printing carrying its identity, every id
// unique across cards and sealed products alike, and every product the
// catalog types as a card carried by a printing — the zero-skip invariant,
// checked on the encoded output so a product no rule above knew what to do
// with stops the publish instead of quietly leaving the datastore. It
// returns the set, printing, sealed and identified-printing counts.
// readDocument reads the encoded output as the shared checks read a
// datastore: one Card per printing, each priced by its card's product. What
// only the gallery can be asked is checked here: that its card blade is
// there, that each set names an id and a name and no id twice, and that each
// card carries its id, name and public code. It returns the counts of the
// gallery's own sets, cards and sealed beside the document.
func readDocument(data []byte) (out validate.Document, sets, cards, sealed, identified int, err error) {
	data, err = emit.Unwrap(data)
	if err != nil {
		return out, 0, 0, 0, 0, err
	}
	var doc struct {
		Properties map[string][]string `json:"properties"`
		PageProps  struct {
			Page struct {
				Blades []struct {
					Type string `json:"type"`
					Sets struct {
						Items []struct {
							ID   string `json:"id"`
							Name string `json:"name"`
						} `json:"items"`
					} `json:"sets"`
					Cards struct {
						Items []map[string]any `json:"items"`
					} `json:"cards"`
					Sealed struct {
						Items []struct {
							ID          string            `json:"id"`
							Name        string            `json:"name"`
							SetCode     string            `json:"setCode"`
							Links       json.RawMessage   `json:"externalLinks"`
							Identifiers map[string]string `json:"identifiers"`
						} `json:"items"`
					} `json:"sealed"`
				} `json:"blades"`
			} `json:"page"`
		} `json:"pageProps"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return out, 0, 0, 0, 0, err
	}
	for _, blade := range doc.PageProps.Page.Blades {
		if blade.Type != "riftboundCardGallery" {
			continue
		}
		out.Game = "riftbound"
		out.Properties = doc.Properties
		out.Sets = map[string]string{}
		// A set id is the gallery's own code and every printing names its
		// set by it, so two sets wearing one id are one set to the loader:
		// whichever it indexes last answers for both, and the other's name
		// and release date are gone. The gallery cannot be asked to rename
		// a set, so a collision - two catalog groups sharing an
		// abbreviation - stops the publish rather than being repaired here.
		for _, set := range blade.Sets.Items {
			// The date is not demanded: a gallery set the catalog has no
			// group for yet - Riot lists a set the morning before
			// TCGplayer opens it - has none to give, and refusing the
			// build over it would lose the nightly for every other set.
			if set.ID == "" || set.Name == "" {
				return out, 0, 0, 0, 0, fmt.Errorf("set %q (%s) missing identity", set.Name, set.ID)
			}
			if _, taken := out.Sets[set.ID]; taken {
				return out, 0, 0, 0, 0, fmt.Errorf("duplicate set id %s", set.ID)
			}
			out.Sets[set.ID] = set.Name
		}
		for _, item := range blade.Cards.Items {
			id, _ := item["id"].(string)
			name, _ := item["name"].(string)
			// No code is demanded: a printing the catalog files with no
			// number has none.
			if id == "" || name == "" {
				return out, 0, 0, 0, 0, fmt.Errorf("printing %q (%s) missing identity", name, id)
			}
			if err := validate.CardIdentifiers(item); err != nil {
				return out, 0, 0, 0, 0, err
			}
			held, _ := item["identifiers"].(map[string]any)
			text, _ := held["tcgplayerProductId"].(string)
			product, _ := strconv.Atoi(text)
			if product != 0 {
				identified++
			}
			number, _ := item["number"].(string)
			setCode, _ := item["setCode"].(string)
			printings, _ := item["printings"].([]any)
			for _, raw := range printings {
				printing, _ := raw.(map[string]any)
				finish, _ := printing["finish"].(string)
				printed := maps.Clone(item)
				printed["id"] = printing["id"]
				printed["finish"] = finish
				out.Cards = append(out.Cards, validate.Card{
					ID: fmt.Sprint(printing["id"]), Name: name, Number: number, SetCode: setCode,
					Finish: finish, TcgPlayerID: product, Entry: printed,
				})
			}
		}
		for _, product := range blade.Sealed.Items {
			if product.Links != nil {
				return out, 0, 0, 0, 0, fmt.Errorf("sealed %s: externalLinks is no longer published, its ids belong under identifiers", product.ID)
			}
			tcgID, _ := strconv.Atoi(product.Identifiers[sealedids.TCGplayer])
			out.Sealed = append(out.Sealed, validate.Sealed{
				ID: product.ID, Name: product.Name, SetCode: product.SetCode, TcgPlayerID: tcgID,
				Identifiers: product.Identifiers,
			})
		}
		return out, len(blade.Sets.Items), len(blade.Cards.Items), len(blade.Sealed.Items), identified, nil
	}
	return out, 0, 0, 0, 0, errors.New("no card gallery blade in the output")
}

// properties orders the values of the fields a consumer ranks cards by: the
// gallery's rarities rarest first, with the two only the catalog names,
// "promo" first and "none", the tokens, last; and the domains as Riot pairs
// them, Fury and Calm, Mind and Body, Chaos and Order.
var properties = map[string][]string{
	"rarity": {"promo", "showcase", "epic", "rare", "uncommon", "common", "none"},
	"domain": {"fury", "calm", "mind", "body", "chaos", "order", "colorless"},
}

// validationRules is what Riftbound adds to the shared checks. A printing is
// resolved by its card's name, number, variant and set; one no product sells
// is told apart by its card. A sealed product and a printing share the
// gallery's one id space, so neither may wear the other's id.
func validationRules() validate.Rules {
	return validate.Rules{
		Game:     "riftbound",
		Identity: []string{"name", "number", "variant", "setCode"},
		Minted: func(card validate.Card) string {
			return "card " + strings.SplitN(card.ID, "_", 2)[0]
		},
		Finally: func(cards []validate.Card, sealed []validate.Sealed, _ map[string]string) error {
			printings := map[string]bool{}
			for _, card := range cards {
				printings[card.ID] = true
			}
			for _, product := range sealed {
				if printings[product.ID] {
					return fmt.Errorf("duplicate id %s", product.ID)
				}
			}
			return nil
		},
		Values: galleryValues,
	}
}

// galleryValues reads a property off a printing as the gallery holds it: the
// id of its one value ("rarity") or of each of its values ("domain").
func galleryValues(card validate.Card, property string) []string {
	field, _ := card.Entry[property].(map[string]any)
	held, _ := field["values"].([]any)
	if value, found := field["value"]; found {
		held = []any{value}
	}
	var ids []string
	for _, raw := range held {
		value, _ := raw.(map[string]any)
		id, _ := value["id"].(string)
		if id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func countDatastore(data []byte) (baseline.Counts, error) {
	data, err := emit.Unwrap(data)
	if err != nil {
		return baseline.Counts{}, err
	}

	var doc struct {
		PageProps struct {
			Page struct {
				Blades []struct {
					Type  string `json:"type"`
					Cards struct {
						Items []struct {
							ID  string `json:"id"`
							Set struct {
								Value struct {
									ID string `json:"id"`
								} `json:"value"`
							} `json:"set"`
							Identifiers map[string]any `json:"identifiers"`
						} `json:"items"`
					} `json:"cards"`
					Sealed struct {
						Items []baseline.SealedEntry `json:"items"`
					} `json:"sealed"`
				} `json:"blades"`
			} `json:"page"`
		} `json:"pageProps"`
	}
	out := baseline.Counts{BySet: map[string]int{}, Where: map[string]string{}}
	if err := json.Unmarshal(data, &doc); err != nil {
		return out, err
	}
	for _, blade := range doc.PageProps.Page.Blades {
		if blade.Type != "riftboundCardGallery" {
			continue
		}
		out.Cards = len(blade.Cards.Items)
		out.Sealed = baseline.CountSealed(blade.Sealed.Items)
		for _, card := range blade.Cards.Items {
			out.BySet[card.Set.Value.ID]++
			product := baseline.TCGplayerID(card.Identifiers)
			if card.ID != "" || product != 0 {
				out.Where[baseline.Identity(card.ID, product, "")] = card.Set.Value.ID
			}
		}
		return out, nil
	}
	return out, errors.New("no card gallery blade")
}

func main() {
	galleryPath := flag.String("gallery", "", "card-gallery payload file (default: fetch the live gallery)")
	b := build.Start(build.Game{
		Category: riftboundCategory, Rules: validationRules(),
		Carries: "the product ids and the finishes",
		Count:   countDatastore, Unit: "printings",
	})
	catalog := b.ReadCatalog()
	unfoldGroups(&catalog)
	// The finishes as TCGplayer names them, which is how every other game
	// names its own; a printing TCGplayer does not list does not exist.
	finishes := emit.PrintingNames(&catalog)
	var known int
	for _, f := range finishes {
		if len(f) > 0 {
			known++
		}
	}
	bothFinishes := catalogFinishes(&catalog)
	productsByGroup := map[int][]tcgplayer.Product{}
	for _, product := range catalog.Products {
		productsByGroup[product.GroupID] = append(productsByGroup[product.GroupID], product)
	}
	// The coverage contract. validate reads it back off the encoded output,
	// so a product no rule here carried fails the build instead of leaving
	// the datastore.
	cardProducts, unpriced := pricedSingles(catalog.Products, finishes)
	if len(unpriced) > 0 {
		log.Printf("unpriced: %d card products TCGplayer sells no sku for yet, carried once it does: %s",
			len(unpriced), strings.Join(unpriced, ", "))
	}
	singles := len(cardProducts) + len(unpriced)
	// A dump from before the product type was recorded types nothing, and
	// the sealed-by-exclusion rule would then file the whole catalog as
	// sealed; a dump whose singles all vanished is equally implausible.
	if singles == 0 {
		log.Fatalln("tcg catalog: no products typed as singles; re-dump with a tcgdumper that records the product type")
	}
	for _, products := range productsByGroup {
		sort.Slice(products, func(i, j int) bool {
			return products[i].ProductID < products[j].ProductID
		})
	}
	build.LogCatalogf(&catalog, " (%d singles), %d with a known finish", singles, known)

	payload, err := galleryPayload(*galleryPath, b.UpstreamCache)
	if err != nil {
		log.Fatalln("gallery payload:", err)
	}

	// Decode the payload generically so everything the loader does not care
	// about survives the round trip untouched.
	var doc map[string]any
	if err := json.Unmarshal(payload, &doc); err != nil {
		log.Fatalln("gallery payload:", err)
	}
	// Each level is checked on its own: a payload reshaped at the top -
	// the empty document a bad fetch can hand over - would otherwise stop
	// the build with a nil-interface panic rather than a sentence.
	pageProps, _ := doc["pageProps"].(map[string]any)
	page, _ := pageProps["page"].(map[string]any)
	blades, _ := page["blades"].([]any)
	if blades == nil {
		log.Fatalln("gallery payload: no pageProps.page.blades to read; the page's shape has changed")
	}
	var gallery map[string]any
	for _, b := range blades {
		blade, ok := b.(map[string]any)
		if ok && blade["type"] == "riftboundCardGallery" {
			gallery = blade
			break
		}
	}
	if gallery == nil {
		log.Fatalln("no card gallery blade in the payload")
	}
	// The gallery's two tables are the shape the whole build reads; a
	// payload without them is not one we can go on from, so say which is
	// missing rather than panicking several lines later.
	sets, ok := gallery["sets"].(map[string]any)
	if !ok {
		log.Fatalln("the card gallery blade carries no sets table")
	}
	cards, ok := gallery["cards"].(map[string]any)
	if !ok {
		log.Fatalln("the card gallery blade carries no cards table")
	}
	listedSets, ok := sets["items"].([]any)
	if !ok || len(listedSets) == 0 {
		log.Fatalln("the gallery's sets table carries no items")
	}
	listedCards, ok := cards["items"].([]any)
	if !ok {
		log.Fatalln("the gallery's cards table carries no items")
	}
	codes := emit.SetCodes(catalog.Groups)
	groupNames := map[string]string{}
	for _, group := range catalog.Groups {
		groupNames[codes[group.GroupID]] = group.Name
	}
	setItems, cardItems, aside := listedRows(listedSets, listedCards, groupNames)
	if len(aside) > setAsideLimit {
		log.Fatalf("gallery: %d rows missing their identity or in a set nothing lists, more than %d; the page's shape has changed; first: %s",
			len(aside), setAsideLimit, aside[0])
	}
	if len(aside) > 0 {
		log.Printf("gallery: set aside %d rows missing their identity or in a set nothing lists: %s",
			len(aside), strings.Join(aside, "; "))
	}
	cardDomains := domainsOf(cardItems)

	// Index the gallery sets so the groups can stamp their release dates
	setByID := map[string]map[string]any{}
	for _, s := range setItems {
		item, ok := s.(map[string]any)
		if !ok {
			continue
		}
		id, _ := item["id"].(string)
		setByID[id] = item
	}

	// Index the gallery printings by set and canonical collector number, the
	// identity TCGplayer products are mapped back onto.
	galleryByNumber := map[string]map[string]map[string]any{}
	var galleryUnnamed int
	for _, c := range cardItems {
		item, _ := c.(map[string]any)
		setID := setOf(item)
		code, _ := item["publicCode"].(string)
		if code == "" {
			galleryUnnamed++
			continue
		}
		if galleryByNumber[setID] == nil {
			galleryByNumber[setID] = map[string]map[string]any{}
		}
		galleryByNumber[setID][numberOf(code)] = item
	}
	if galleryUnnamed > 0 {
		log.Printf("gallery: %d printings name no number, and index nothing", galleryUnnamed)
	}

	// Process in a stable order so unchanged data produces byte-identical
	// output (consumers cache the file by etag).
	groups := catalog.Groups
	sort.Slice(groups, func(i, j int) bool {
		return codes[groups[i].GroupID] < codes[groups[j].GroupID]
	})

	for _, group := range groups {
		code := codes[group.GroupID]
		byNumber := galleryByNumber[code]
		products := productsByGroup[group.GroupID]
		if abbreviation := emit.SetCodeOf(group.Abbreviation); code != abbreviation && galleryByNumber[abbreviation] != nil {
			log.Printf("%s: abbreviation %s is a gallery set another group claimed; its printings are minted under %s, not stamped",
				group.Name, group.Abbreviation, code)
		}

		// A set the gallery published: stamp its printings with the
		// TCGplayer product id resolving to them, keyed by collector
		// number, and adopt the products it does not carry.
		if byNumber != nil {
			if item := setByID[code]; item != nil {
				item["releaseDate"] = group.ReleaseDate()
			}
			// One gallery row holds one product id, so a second product
			// landing on a number already stamped is adopted rather than
			// overwriting the first and losing itself.
			stampedBy := map[string]int{}
			// What the gallery calls each card it published a printing of,
			// for the printings of it only the catalog sells: Riot calls the
			// card "Aphelios" where the catalog's Heartsteel Signature says
			// "Aphelios, Exalted", and prints "Exalted" as its subtitle.
			galleryCards := map[string]map[string]any{}
			var pending []tcgplayer.Product
			var stamped, adopted int
			for _, product := range products {
				if !cardProducts[product.ProductID] {
					// A gallery row of a product priced in nothing yet is
					// the gallery's alone until it is.
					continue
				}
				number := numberFor(product)
				key := numberOf(number)
				item, found := byNumber[key]
				if !found || stampedBy[key] != 0 {
					// A printing TCGplayer carries and the gallery does
					// not - the rune variants above all, which storefronts
					// sell by the hundred, and the dual-faced tokens the
					// gallery files one row per face of while the catalog
					// sells the card once under both names. Adopt it into
					// the set on the catalog's word, the same terms the
					// promo groups are carried on, once every stamp has
					// named its card.
					pending = append(pending, product)
					continue
				}
				stampedBy[key] = product.ProductID
				item["tcgplayerProductId"] = product.ProductID
				card := sameCard(product)
				if prior, seen := galleryCards[card]; !seen {
					galleryCards[card] = item
				} else if prior["name"] != item["name"] {
					// Two names for one card: the catalog's stands
					galleryCards[card] = nil
				}
				// The qualifiers the catalog writes on the product, which
				// the gallery row has none of: Riot publishes a card under
				// its plain name, and what tells one printing of it from
				// another is written by whoever sells them. Adopted
				// printings have carried these all along; a printing the
				// gallery happened to publish was losing them for no reason
				// but the branch it arrived on - 91 overnumbered printings
				// and 102 alternate arts among them.
				if _, qualifiers := splitQualifiers(product.Name); len(qualifiers) > 0 {
					number := numberFor(product)
					named, _ := item["name"].(string)
					qualifiers = unnamedQualifiers(qualifiers, named)
					if promoTypes := promoTypesOf(qualifiers, number); len(promoTypes) > 0 {
						item["promoTypes"] = promoTypes
						item["variant"] = strings.Join(keptQualifiers(qualifiers, number), " ")
					}
				}
				// The catalog decides which finishes exist: a printing it
				// prices a sku for is one that exists, and the gallery says
				// nothing about finish at all.
				item["finishes"] = finishes[product.ProductID]
				stamped++
			}
			for _, product := range pending {
				number := numberFor(product)
				card := adoptedCard(group, code, product, number, finishes[product.ProductID], galleryCards[sameCard(product)])
				cardDomains.stamp(card, product)
				cardItems = append(cardItems, card)
				adopted++
			}
			log.Printf("%s (%s): %d printings stamped, %d adopted",
				group.Name, code, stamped, adopted)
			continue
		}

		// A group the gallery has no set for: the promotional ones, and a
		// set sold before the gallery published it. Its printings are the
		// catalog's alone, so they are minted here and the set with them.
		var added int
		for _, product := range products {
			if !cardProducts[product.ProductID] {
				continue
			}
			number := numberFor(product)
			collector := 0
			// A number that is not a bare ordinal leaves collector at
			// zero.
			_, _ = fmt.Sscanf(strings.TrimLeft(product.Extended("Number"), "0"), "%d", &collector)

			// The parenthetical qualifiers become promo types, so sibling
			// promos share one clean name and are told apart by number or
			// by the storefront's own wording matching the types. A
			// qualifier the name already carries is the name, on this path
			// as on the stamped one.
			name, qualifiers := splitQualifiers(product.Name)
			qualifiers = unnamedQualifiers(qualifiers, name)
			kept := keptQualifiers(qualifiers, number)
			promoTypes := promoTypesOf(qualifiers, number)

			item := map[string]any{
				// The TCGplayer product id is the stable identity of a
				// promo printing; group-prefixed for readability.
				"id":                 fmt.Sprintf("%s-%d", strings.ToLower(code), product.ProductID),
				"collectorNumber":    collector,
				"name":               name,
				"orientation":        "portrait",
				"tcgplayerProductId": product.ProductID,
				"finishes":           finishes[product.ProductID],
				"set": map[string]any{
					"value": map[string]any{
						"id":    code,
						"label": group.Name,
					},
				},
				"rarity": map[string]any{
					"value": map[string]any{
						"id": strings.ToLower(product.Extended("Rarity")),
					},
				},
				"cardImage": map[string]any{
					"url": emit.ImageURL(product.ImageURL),
				},
			}
			withPublicCode(item, code, product)
			if len(promoTypes) > 0 {
				item["promoTypes"] = promoTypes
				item["variant"] = strings.Join(kept, " ")
			}
			cardDomains.stamp(item, product)
			cardItems = append(cardItems, item)
			added++
		}
		if added == 0 {
			continue
		}

		// No collectorNumberMax: a minted set's cards keep the numbers of
		// the sets they were reprinted from - PR-293a is Origins' 293 - and
		// the highest of those is another set's size, not this one's. The
		// gallery states a size for the sets it publishes and this build
		// invents none for the rest.
		set := map[string]any{
			"id":          code,
			"name":        group.Name,
			"releaseDate": group.ReleaseDate(),
		}
		// The promo type gates how a printing matches, so only the groups
		// that hold promotional printings carry it: a set the gallery has
		// merely not published yet is a main set, whatever it is missing.
		if isPromoGroup(group, products) {
			set["type"] = "promo"
		}
		setItems = append(setItems, set)
		log.Printf("%s (%s): %d printings minted with a set of their own",
			group.Name, code, added)
	}

	log.Printf("domains: %d from a gallery printing of the same name, %d from the catalog, %d from neither: %s",
		cardDomains.fromGallery, cardDomains.fromCatalog, len(cardDomains.missing), strings.Join(cardDomains.missing, ", "))

	// Sealed products: everything the catalog files outside the singles
	// type, from every group whether the gallery knows it or not - the
	// gallery carries no product entity of any kind, so it has no say.
	var sealedItems []*emit.Sealed
	sealedIDs := b.SealedIDs()
	knownSets := map[string]bool{}
	for _, raw := range setItems {
		if set, ok := raw.(map[string]any); ok {
			id, _ := set["id"].(string)
			knownSets[id] = true
		}
	}
	var sealedOnly int
	for _, group := range groups {
		code := codes[group.GroupID]
		for _, product := range productsByGroup[group.GroupID] {
			if slices.Contains(tcgSingles, product.ProductType) {
				continue
			}
			// Named as every other game names a sealed product; the gallery
			// has none, so there is no vocabulary of its own to keep.
			entry := &emit.Sealed{
				ID:            fmt.Sprintf("%s-%d", strings.ToLower(code), product.ProductID),
				Name:          product.Name,
				SetCode:       code,
				ReleaseDate:   group.ReleaseDate(),
				Image:         emit.ImageURL(product.ImageURL),
				ExternalLinks: emit.Links{TCGPlayerID: product.ProductID},
				Identifiers:   sealedIDs.Identifiers(product.ProductID),
			}
			emit.SealedIdentifiers(entry)
			sealedItems = append(sealedItems, entry)
			// A group sold only sealed - accessories, a set before its
			// cards - gets a set of its own, as the other builders mint.
			if !knownSets[code] {
				setItems = append(setItems, map[string]any{
					"id":          code,
					"name":        group.Name,
					"releaseDate": group.ReleaseDate(),
				})
				knownSets[code] = true
				sealedOnly++
			}
		}
	}
	log.Printf("sealed: %d products, %d sets minted for groups sold only sealed", len(sealedItems), sealedOnly)

	// The names every other datastore here uses, beside the gallery's own,
	// which stay as upstream wrote them; the loader reads only these.
	// Before the printings are named: each one's uuid is spelled from its id.
	if respelled := respellSharedIDs(cardItems); len(respelled) > 0 {
		log.Printf("ids: the gallery publishes %d printings under an id another already has; each is carried under one of its own: %s",
			len(respelled), strings.Join(respelled, ", "))
	}

	var stamped, variants, printings int
	for _, raw := range cardItems {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if set, ok := item["set"].(map[string]any); ok {
			if value, ok := set["value"].(map[string]any); ok {
				if id, ok := value["id"].(string); ok && id != "" {
					item["setCode"] = id
				}
			}
		}
		stampNumber(item)
		if image, ok := item["cardImage"].(map[string]any); ok {
			if url, ok := image["url"].(string); ok && url != "" {
				item["image"] = url
			}
		}
		stampLinks(item)
		// The build keys a row on the bare id until here; the file carries
		// only the wrapped one, as every other game's does.
		delete(item, "tcgplayerProductId")
		if _, found := item["variant"]; found {
			variants++
		}
		// The uuid each finish prices, named here rather than left to the
		// loader to spell by joining a finish to the id. A uuid is what a
		// price is keyed on, and one spelled in the matcher moves whenever
		// the matcher changes how it spells a finish - silently, since a
		// uuid nobody stored resolves to nothing rather than erroring.
		// Named here, it moves only when this build says so.
		sold := emit.StringsOf(item["finishes"])
		if len(sold) == 0 {
			// A printing the catalog sells nothing for names no finish,
			// and the loader reads it as sold in both. Saying so is what
			// keeps the uuids it reaches for from being invented - in the
			// catalog's own words, since it is the catalog that names its
			// printings.
			sold = bothFinishes
		}
		// One entry per printing, carrying the finish as TCGplayer prices
		// it - that being the name the datastore uses for it everywhere
		// else - beside the uuid it is quoted by. The uuid keeps the
		// matcher's spelling, which is the one already in circulation.
		//
		// It replaces the printingIds map and the finishes list both, which
		// were the same set of printings said twice: one naming them, the
		// other naming what each is called.
		sequence := make([]emit.Printing, 0, len(sold))
		for _, finish := range sold {
			sequence = append(sequence, emit.Printing{Finish: finish, ID: printingUUID(fmt.Sprint(item["id"]), finish)})
		}
		item["printings"] = sequence
		delete(item, "finishes")
		printings += len(sequence)
		stamped++
	}
	log.Printf("common fields: %d cards given a setCode, number, image and product link; %d given a variant",
		stamped, variants)
	log.Printf("printings: %d named over %d cards, so the loader spells no uuid and reads no finish list beside them", printings, stamped)

	// The base run's size, under the name Pokemon and mtgjson give it. The
	// gallery calls it collectorNumberMax and Lorcana's upstream calls it
	// cardCounts.base; the fact is the same one.
	var sized int
	for _, raw := range setItems {
		set, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		switch maxNumber := set["collectorNumberMax"].(type) {
		case float64:
			if maxNumber > 0 {
				set["baseSetSize"] = int(maxNumber)
				sized++
			}
		case int:
			if maxNumber > 0 {
				set["baseSetSize"] = maxNumber
				sized++
			}
		}
	}
	log.Printf("sets: %d given a baseSetSize beside the gallery's collectorNumberMax", sized)
	var undated []string
	for _, entry := range setItems {
		set, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if date, _ := set["releaseDate"].(string); date == "" {
			undated = append(undated, fmt.Sprint(set["id"]))
		}
	}
	if len(undated) > 0 {
		sort.Strings(undated)
		log.Printf("sets: %d published by the gallery with no catalog group to date them yet: %s", len(undated), strings.Join(undated, " "))
	}

	// A set holding no printing and no sealed product is one nothing can be
	// found in; it is carried from the first build that has something in it.
	inUse := emit.SetsInUse(cardItems, sealedItems)
	var empty []string
	setItems = slices.DeleteFunc(setItems, func(raw any) bool {
		set, _ := raw.(map[string]any)
		id, _ := set["id"].(string)
		if !inUse[id] {
			empty = append(empty, id)
		}
		return !inUse[id]
	})
	if len(empty) > 0 {
		log.Printf("sets: %d hold no printing and no sealed product, dropped: %s", len(empty), strings.Join(empty, " "))
	}
	// The products only the sealed ids list, once the printings' uuids are
	// named: the re-read refuses a sealed id a printing wears.
	published := map[string]bool{}
	for _, raw := range setItems {
		set, _ := raw.(map[string]any)
		id, _ := set["id"].(string)
		published[id] = true
	}
	before := len(sealedItems)
	sealedItems = build.CreatedSealed(sealedItems, sealedIDs, func(code string) bool { return published[code] },
		strings.ToLower, build.ItemIDs(cardItems), build.ProductIDs(catalog.Products))
	created := len(sealedItems) - before
	if len(sealedItems) > 0 {
		gallery["sealed"] = map[string]any{"items": sealedItems}
	}
	sets["items"] = setItems
	cards["items"] = cardItems
	doc["properties"] = properties
	buf := b.Encode(doc)

	// Re-read the encoded output and verify it structurally before
	// publishing anything: an upstream page redesign or a truncated
	// download must fail here, not in every consumer. The types mirror
	// what go-mtgban's matcher/riftbound reads, duplicated so this
	// repository depends on nothing.
	wantFinishes := map[int][]string{}
	for id := range cardProducts {
		wantFinishes[id] = finishes[id]
	}
	document, sets2, cards2, sealed2, identified, err := readDocument(buf.Bytes())
	if err != nil {
		log.Fatalln("validation:", err)
	}
	if _, err := validate.Check(document, wantFinishes, validationRules()); err != nil {
		log.Fatalln("validation:", err)
	}
	log.Printf("validated: %d sets, %d printings, %d tcgplayer ids, %d sealed",
		sets2, cards2, identified, sealed2)
	log.Printf("coverage: %d of %d catalog card products carried, %d skipped",
		identified, len(cardProducts), len(cardProducts)-identified)
	if sets2 != len(setItems) || cards2 != len(cardItems) || sealed2 != len(sealedItems) {
		log.Fatalf("emitted %d sets, %d printings, %d sealed but read back %d, %d, %d; refusing to publish",
			len(setItems), len(cardItems), len(sealedItems), sets2, cards2, sealed2)
	}
	// The coverage contract for the sealed side. Sealed is everything the
	// catalog does not type as a card, so it is exhaustive by construction
	// and cannot lose a product to a rule that did not know what to do with
	// it - the printing side's whole failure mode. What it can lose a
	// product to is an edit: one `continue` on the sealed path and the
	// products would leave the datastore with nothing to say so, the
	// printing side's invariant being blind to them. Counting the emitted
	// products back against the catalog total is what says so.
	wantSealed := len(catalog.Products) - singles
	if err := build.CheckSealed(sealed2, wantSealed, created); err != nil {
		log.Fatalln(err)
	}

	b.Write(buf)
}
