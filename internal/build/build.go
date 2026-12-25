// Package build is what every builder's main does the same way: the flags
// every build takes, the catalog read, the split of the catalog's products
// into singles, sealed and unpriced, the coverage contract, the set and
// sealed entries, and the tail that encodes the document, fits its
// vocabulary, re-reads it, recounts it, guards it against the baseline and
// writes it. What is left in a builder's main is its game's join.
//
// The pieces are called by the builder, in its own order, rather than run as
// one pipeline around it: the builders log between them, and the publish and
// the measure workflow diff those logs.
package build

import (
	"bytes"
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/mtgban/datastore-gen/internal/baseline"
	"github.com/mtgban/datastore-gen/internal/emit"
	"github.com/mtgban/datastore-gen/internal/handtable"
	"github.com/mtgban/datastore-gen/internal/sealedids"
	"github.com/mtgban/datastore-gen/internal/validate"
	"github.com/mtgban/datastore-gen/internal/vocabulary"

	"github.com/mtgban/go-tcgplayer"
)

// Game is what a builder says about its game to the steps every build takes
// alike.
type Game struct {
	// Category is the TCGplayer category the catalog dump must be for.
	Category int
	// Rules are the game's checks for the re-read of the output; Rules.Game
	// is the document's game field.
	Rules validate.Rules
	// Carries says what the catalog dump carries, in the refusal of a build
	// given none. Empty means "the printings and the ids".
	Carries string
	// Count reads a built document for the baseline guard. Nil means
	// baseline.Count, for a document of flat card entries.
	Count baseline.Reader
	// Unit names a card entry in the guard's log; empty means cards.
	Unit string
}

// Build is one run of a builder: its game and the flags every build takes.
type Build struct {
	Game

	// Output is the file written, or "" for stdout.
	Output string
	// CatalogPath is the tcgdumper catalog dump.
	CatalogPath string
	// UpstreamCache is the directory of last good upstream responses.
	UpstreamCache string
	// Against is the baseline datastore to compare against.
	Against string
	// Tolerance is the share of its cards or sealed products a build may lose.
	Tolerance float64
	// BaselineFit is written when the build is fit to become the baseline.
	BaselineFit string
	// SealedIDsPath is mtgban/non-mtg-sealed's list of the game's sealed
	// products, or "" for none.
	SealedIDsPath string

	sealedIDs     *sealedids.IDs
	sealedIDsRead bool
}

// Start adds the flags every build takes to the ones the builder defined,
// parses the command line, and refuses a build given no catalog.
func Start(game Game) *Build {
	b, err := start(game, flag.CommandLine, os.Args[1:])
	if err != nil {
		log.Fatalln(err)
	}
	return b
}

func start(game Game, fs *flag.FlagSet, args []string) (*Build, error) {
	b := &Build{Game: game}
	fs.StringVar(&b.Output, "o", "", "output file (default stdout)")
	fs.StringVar(&b.CatalogPath, "tcg-catalog", "", fmt.Sprintf("tcgdumper catalog dump for category %d (required)", game.Category))
	fs.StringVar(&b.UpstreamCache, "upstream-cache", "", "directory holding the last good upstream responses, refreshed on a live fetch and read back when an upstream is unreachable")
	fs.StringVar(&b.Against, "against", "", "baseline datastore to compare against; refuses a build that lost a large share of it")
	fs.Float64Var(&b.Tolerance, "against-tolerance", 0.01, "the share of its cards or sealed products a build may lose")
	fs.StringVar(&b.BaselineFit, "baseline-fit", "", "write this file when the build is fit to become the baseline the next build compares against")
	fs.StringVar(&b.SealedIDsPath, "sealed-ids", "", "mtgban/non-mtg-sealed's store ids and products for the game's sealed side; a build without it, or with one it cannot read, publishes none")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if b.CatalogPath == "" {
		return nil, fmt.Errorf("-tcg-catalog is required: the dump carries %s", cmp.Or(game.Carries, "the printings and the ids"))
	}
	return b, nil
}

// SealedIDs reads the -sealed-ids file, once. A file it cannot read is
// logged and the build goes on without store ids: the list is annotation,
// and one bad edit to it must not stop the game.
func (b *Build) SealedIDs() *sealedids.IDs {
	if b.sealedIDsRead {
		return b.sealedIDs
	}
	b.sealedIDsRead = true
	ids, err := sealedids.Read(b.SealedIDsPath)
	if err != nil {
		log.Printf("sealed ids: %v; building without store ids", err)
		return nil
	}
	b.sealedIDs = ids
	if ids != nil {
		products, unsold := ids.Listed()
		log.Printf("sealed ids: read %d products, %d of them not sold by TCGplayer", products, unsold)
		if dropped := ids.Dropped(); len(dropped) > 0 {
			log.Printf("sealed ids: %d store ids dropped, the name or the id empty or padded: %s",
				len(dropped), Capped(dropped))
		}
	}
	return ids
}

// Capped joins the first ten items and counts the rest.
func Capped(items []string) string {
	const shown = 10
	if len(items) <= shown {
		return strings.Join(items, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(items[:shown], ", "), len(items)-shown)
}

// ProductIDs are the catalog's product ids, for CreatedSealed.
func ProductIDs(products []tcgplayer.Product) map[int]bool {
	out := make(map[int]bool, len(products))
	for _, product := range products {
		out[product.ProductID] = true
	}
	return out
}

// ReadCatalog reads the catalog dump, refusing one for another category.
func (b *Build) ReadCatalog() tcgplayer.CatalogDump {
	catalog, err := emit.ReadCatalog(b.CatalogPath, b.Category)
	if err != nil {
		log.Fatalln("tcg catalog:", err)
	}
	return catalog
}

// LogCatalogf says how large the catalog is, followed by format spelled
// with args: what the builder read beside it.
func LogCatalogf(catalog *tcgplayer.CatalogDump, format string, args ...any) {
	log.Printf("catalog: %d groups, %d products%s",
		len(catalog.Groups), len(catalog.Products), fmt.Sprintf(format, args...))
}

// GroupsByID indexes the catalog's groups.
func GroupsByID(groups []tcgplayer.Group) map[int]tcgplayer.Group {
	out := map[int]tcgplayer.Group{}
	for _, group := range groups {
		out[group.GroupID] = group
	}
	return out
}

// Split is the catalog's products as a build carries them: every product
// typed as a single and sold in a printing becomes card entries, every
// product typed as anything else is sealed, and a single nothing is sold
// for yet waits until something is.
type Split struct {
	// Products is how many products the catalog holds.
	Products int
	// Cards are the singles sold in at least one printing, in catalog order.
	Cards []tcgplayer.Product
	// Sealed are the products typed as anything but a single.
	Sealed []tcgplayer.Product
	// Unpriced names each single sold in no printing yet, as "name" (id).
	Unpriced []string
}

// SplitProducts splits the catalog's products by the single types and the
// printings each product is sold in.
func SplitProducts(catalog *tcgplayer.CatalogDump, singles []string, printings map[int][]string) Split {
	split := Split{Products: len(catalog.Products)}
	for _, product := range catalog.Products {
		if !slices.Contains(singles, product.ProductType) {
			split.Sealed = append(split.Sealed, product)
			continue
		}
		if len(printings[product.ProductID]) == 0 {
			// Nothing is sold for it yet: no printing to carry until there is.
			split.Unpriced = append(split.Unpriced, fmt.Sprintf("%q (%d)", product.Name, product.ProductID))
			continue
		}
		split.Cards = append(split.Cards, product)
	}
	return split
}

// LogUnpriced names the singles waiting for a printing, when there are any;
// sku is what TCGplayer sells none of for them.
func (s Split) LogUnpriced(sku string) {
	if len(s.Unpriced) > 0 {
		log.Printf("unpriced: %d card products TCGplayer sells no %s for yet, carried once it does: %s",
			len(s.Unpriced), sku, strings.Join(s.Unpriced, ", "))
	}
}

// RequireCards refuses a catalog with no product typed as a single, which is
// a dump from before the product type was recorded: sealed by exclusion
// would file the whole catalog as sealed.
func (s Split) RequireCards() {
	if len(s.Cards) == 0 {
		log.Fatalln("tcg catalog: no products typed as singles; re-dump with a tcgdumper that records the product type")
	}
}

// Coverage is the coverage contract: every product the catalog types as a
// single, with the printings it is sold in. validate reads it back off the
// encoded output, so a product no rule carried fails the build instead of
// quietly leaving the datastore.
func Coverage(catalog *tcgplayer.CatalogDump, singles []string, printings map[int][]string) map[int][]string {
	out := map[int][]string{}
	for _, product := range catalog.Products {
		if !slices.Contains(singles, product.ProductType) {
			continue
		}
		if len(printings[product.ProductID]) == 0 {
			continue
		}
		out[product.ProductID] = printings[product.ProductID]
	}
	return out
}

// LogCoverage says how many of the contract's products the build carried.
func LogCoverage(carried int, finishes map[int][]string) {
	log.Printf("coverage: %d of %d catalog card products carried, %d skipped",
		carried, len(finishes), len(finishes)-carried)
}

// ProductsIn counts the products in each group.
func ProductsIn(products []tcgplayer.Product) map[int]int {
	out := map[int]int{}
	for _, product := range products {
		out[product.GroupID]++
	}
	return out
}

// SetTally is what Sets counted on its way through the groups.
type SetTally struct {
	// Populated is how many groups hold a product, and so emit a set.
	Populated int
	// Promo is how many of them are typed promo.
	Promo int
	// Empty is how many hold no product and were skipped.
	Empty int
}

// Sets are the catalog groups that hold anything, each under its code, typed
// promo where promo says the group is wholly promotional: the type is what
// tells the matcher a printing is. A group with no product is a husk
// TCGplayer keeps around for a set it has not stocked yet, and a set nothing
// references is dead weight in every consumer. Its code stays claimed, so no
// existing set's code moves while it is empty.
func Sets(catalog *tcgplayer.CatalogDump, codes map[int]string, promo func(tcgplayer.Group) bool) (map[string]*emit.Set, SetTally) {
	productsIn := ProductsIn(catalog.Products)
	sets := map[string]*emit.Set{}
	var tally SetTally
	for _, group := range catalog.Groups {
		if productsIn[group.GroupID] == 0 {
			tally.Empty++
			continue
		}
		tally.Populated++
		set := &emit.Set{Name: group.Name, ReleaseDate: group.ReleaseDate()}
		if promo(group) {
			set.Type = "promo"
			tally.Promo++
		}
		sets[codes[group.GroupID]] = set
	}
	return sets, tally
}

// Log says how many sets are promotional and how many groups were skipped,
// and refuses a build whose sets are fewer than its populated groups.
func (t SetTally) Log(sets map[string]*emit.Set) {
	t.LogPromo(sets)
	t.LogEmpty()
	t.Recount(sets)
}

// LogPromo says how many of the sets are promotional.
func (t SetTally) LogPromo(sets map[string]*emit.Set) {
	log.Printf("promotional sets: %d of %d", t.Promo, len(sets))
}

// LogEmpty says how many groups held no product, when any did.
func (t SetTally) LogEmpty() {
	if t.Empty > 0 {
		log.Printf("sets: %d empty groups hold no product and are skipped", t.Empty)
	}
}

// Recount refuses a build with fewer sets than populated groups. A code
// claimed twice would fold two groups onto one entry, and validate cannot
// see it - the code still resolves for every card naming it, it just names
// the wrong set.
func (t SetTally) Recount(sets map[string]*emit.Set) {
	if err := t.recount(sets); err != nil {
		log.Fatalln(err)
	}
}

func (t SetTally) recount(sets map[string]*emit.Set) error {
	if len(sets) != t.Populated {
		return fmt.Errorf("emitted %d sets for %d populated catalog groups; refusing to publish",
			len(sets), t.Populated)
	}
	return nil
}

// Shelf says where a sealed product is filed: its set code and release date.
type Shelf func(tcgplayer.Product) (code, releaseDate string)

// GroupShelf files a sealed product in its catalog group's set, dated by the
// group.
func GroupShelf(groupByID map[int]tcgplayer.Group, codes map[int]string) Shelf {
	return func(product tcgplayer.Product) (string, string) {
		group := groupByID[product.GroupID]
		return codes[group.GroupID], group.ReleaseDate()
	}
}

// SealedEntries are the sealed products' entries in product id order, each
// filed by shelf, identified by stem of its set code and its product id, and
// carrying the identifiers ids holds for it. It sorts products in place.
func SealedEntries(products []tcgplayer.Product, shelf Shelf, stem func(string) string, ids *sealedids.IDs) []*emit.Sealed {
	sort.Slice(products, func(i, j int) bool {
		return products[i].ProductID < products[j].ProductID
	})
	sealed := slices.Grow([]*emit.Sealed(nil), len(products))
	for _, product := range products {
		code, releaseDate := shelf(product)
		sealed = append(sealed, &emit.Sealed{
			ID:            fmt.Sprintf("%s-%d", stem(code), product.ProductID),
			Name:          product.Name,
			SetCode:       code,
			ReleaseDate:   releaseDate,
			Image:         emit.ImageURL(product.ImageURL),
			ExternalLinks: emit.Links{TCGPlayerID: product.ProductID},
			Identifiers:   ids.Identifiers(product.ProductID),
		})
	}
	return sealed
}

// CreatedSealed appends an entry, id minted from set and name, for each
// product only ids lists; one it cannot publish as it stands is set aside
// and named with why. It first names the listed products no sealed entry
// asked for: gone from catalog, or held there as cards.
func CreatedSealed(sealed []*emit.Sealed, ids *sealedids.IDs, sets func(code string) bool, stem func(string) string, taken map[string]bool, catalog map[int]bool) []*emit.Sealed {
	var gone, cards []string
	for _, productID := range ids.Unused() {
		if catalog[productID] {
			cards = append(cards, strconv.Itoa(productID))
		} else {
			gone = append(gone, strconv.Itoa(productID))
		}
	}
	if len(gone) > 0 {
		log.Printf("sealed ids: %d products the catalog no longer has: %s", len(gone), Capped(gone))
	}
	if len(cards) > 0 {
		log.Printf("sealed ids: %d listed products the catalog sells as cards: %s", len(cards), Capped(cards))
	}
	created := ids.Created()
	if len(created) == 0 {
		return sealed
	}
	usedIDs := map[string]bool{}
	// Keyed by slug, so a case or punctuation variant of a name is the name.
	type shelved struct{ code, slug string }
	names := map[shelved]bool{}
	for _, entry := range sealed {
		usedIDs[entry.ID] = true
		names[shelved{entry.SetCode, createdSlug(entry.Name)}] = true
	}
	mintedIDs := make([]string, len(created))
	why := make([]string, len(created))
	minted := map[string]int{}
	for i, product := range created {
		slug := createdSlug(product.Name)
		mintedIDs[i] = stem(product.SetCode) + "-" + slug
		switch {
		case !sets(product.SetCode):
			why[i] = "unknown set"
		case strings.Trim(slug, "0123456789") == "":
			why[i] = "unusable name"
		case names[shelved{product.SetCode, slug}]:
			why[i] = "name taken"
		case usedIDs[mintedIDs[i]] || taken[mintedIDs[i]]:
			why[i] = "id taken"
		default:
			minted[mintedIDs[i]]++
		}
	}
	var setAside []string
	for i, product := range created {
		// Every product minting one id is set aside, so adding a name can
		// never move an id from one product to another.
		if why[i] == "" && minted[mintedIDs[i]] > 1 {
			why[i] = "id taken"
		}
		if why[i] != "" {
			setAside = append(setAside, fmt.Sprintf("%s %q (%s)", product.SetCode, product.Name, why[i]))
			continue
		}
		sealed = append(sealed, &emit.Sealed{
			ID:          mintedIDs[i],
			Name:        product.Name,
			SetCode:     product.SetCode,
			Identifiers: product.Identifiers,
		})
	}
	if len(setAside) > 0 {
		log.Printf("sealed ids: %d listed products not published: %s", len(setAside), Capped(setAside))
	}
	return sealed
}

// createdSlug lowercases a name and folds each run of anything but a-z and
// 0-9 into one dash, trimmed.
func createdSlug(name string) string {
	var out strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if ('a' <= r && r <= 'z') || ('0' <= r && r <= '9') {
			if dash && out.Len() > 0 {
				out.WriteByte('-')
			}
			dash = false
			out.WriteRune(r)
			continue
		}
		dash = true
	}
	return out.String()
}

// AddCreated appends the products ids alone lists to a document whose
// cards and sets are final, and returns how many it published, for the
// sealed contract; catalog is ProductIDs of the catalog.
func AddCreated(doc *emit.Datastore, ids *sealedids.IDs, stem func(string) string, catalog map[int]bool) int {
	before := len(doc.Sealed)
	var cardIDs map[string]bool
	if len(ids.Created()) > 0 {
		cardIDs = make(map[string]bool, len(doc.Cards))
		for _, card := range doc.Cards {
			cardIDs[card.ID] = true
		}
	}
	doc.Sealed = CreatedSealed(doc.Sealed, ids, func(code string) bool {
		_, found := doc.Sets[code]
		return found
	}, stem, cardIDs, catalog)
	return len(doc.Sealed) - before
}

// ItemIDs are the ids a document of upstream items holds, for
// CreatedSealed: each item's id and each of its printings' uuids.
func ItemIDs(items []any) map[string]bool {
	out := map[string]bool{}
	for _, raw := range items {
		item, _ := raw.(map[string]any)
		if id, found := item["id"]; found {
			out[fmt.Sprint(id)] = true
		}
		switch printings := item["printings"].(type) {
		case []emit.Printing:
			for _, printing := range printings {
				out[printing.ID] = true
			}
		case []any:
			for _, raw := range printings {
				printing, _ := raw.(map[string]any)
				if id, found := printing["id"]; found {
					out[fmt.Sprint(id)] = true
				}
			}
		}
	}
	return out
}

// Contract is what Publish checks a document's re-read against.
type Contract struct {
	// Finishes is the coverage contract, from Coverage.
	Finishes map[int][]string
	// Split is the catalog's products as the build split them.
	Split Split
	// Carried is how many card products the entries carry.
	Carried int
	// Created is how many sealed entries the ids file alone gave, from
	// AddCreated.
	Created int
}

// checkSealed is the sealed side's coverage contract: no rule can lose a
// sealed product, but an edit can, and the card side's check is blind to it.
func (c Contract) checkSealed(counted int) error {
	return CheckSealed(counted, c.Split.Products-c.Carried-len(c.Split.Unpriced), c.Created)
}

// CheckSealed refuses a sealed count other than the catalog's sealed
// products and the ones the sealed ids alone added: the recount every
// builder's tail makes.
func CheckSealed(counted, catalog, created int) error {
	if counted != catalog+created {
		return fmt.Errorf("%d sealed products emitted but the catalog types %d as something other than a card and the sealed ids add %d; refusing to publish",
			counted, catalog, created)
	}
	return nil
}

// CheckCrowded refuses cards whose list holds more than one id: only the
// first would be published, and the rest lost.
func CheckCrowded(crowded []string) error {
	if len(crowded) == 0 {
		return nil
	}
	return fmt.Errorf("%d cards list more than one id and only the first would be published: %s; refusing to publish",
		len(crowded), Capped(crowded))
}

// Publish encodes the document, re-reads it against the coverage contract
// and the game's rules, recounts the sealed side, and writes it once the
// baseline guard lets it through.
func (b *Build) Publish(doc *emit.Datastore, c Contract) {
	if err := b.publish(doc, c); err != nil {
		log.Fatalln(err)
	}
}

// publish is Publish returning what refused the build.
func (b *Build) publish(doc *emit.Datastore, c Contract) error {
	if err := CheckCrowded(doc.Identify()); err != nil {
		return fmt.Errorf("identifiers: %w", err)
	}
	buf := b.Encode(doc)

	// Re-read the encoded output and verify it structurally before
	// publishing anything: a format drift or a truncated download must
	// fail here, not in every consumer.
	counted, err := validate.Datastore(buf.Bytes(), c.Finishes, b.Rules)
	if err != nil {
		return fmt.Errorf("validation: %w", err)
	}
	log.Printf("validated: %d sets, %d cards, %d sealed", counted.Sets, counted.Cards, counted.Sealed)
	if counted.Cards != len(doc.Cards) || counted.Sealed != len(doc.Sealed) {
		return fmt.Errorf("emitted %d cards, %d sealed but read back %d, %d; refusing to publish",
			len(doc.Cards), len(doc.Sealed), counted.Cards, counted.Sealed)
	}
	if err := c.checkSealed(counted.Sealed); err != nil {
		return err
	}
	return b.write(buf)
}

// Encode reports the hand tables, wraps the document in the envelope and
// encodes it, spells its quotes the way a query does, and sets aside any
// token the vocabulary refuses, logged, so what it returns is what will be
// published.
func (b *Build) Encode(doc any) *bytes.Buffer {
	handtable.Report()

	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(emit.Envelope(emit.Today(), doc)); err != nil {
		log.Fatalln(err)
	}
	emit.PlainQuotes(&buf)
	// A token the vocabulary refuses comes off its printing here rather than
	// stopping every card of the game at the publish's check.
	setAside, err := vocabulary.FitInto(&buf)
	if err != nil {
		log.Fatalln(err)
	}
	for _, line := range setAside {
		log.Println("vocabulary:", line)
	}
	return &buf
}

// Write compares the encoded build against the baseline, when the publish
// handed one over, says whether it is fit to become the next one, and
// writes it.
func (b *Build) Write(buf *bytes.Buffer) {
	if err := b.write(buf); err != nil {
		log.Fatalln(err)
	}
}

func (b *Build) write(buf *bytes.Buffer) error {
	count := b.Count
	if count == nil {
		count = baseline.Count
	}
	if err := baseline.Guard(buf.Bytes(), count, baseline.Options{
		Against: b.Against, Tolerance: b.Tolerance, FitPath: b.BaselineFit, Unit: b.Unit,
	}); err != nil {
		return err
	}

	if b.Output == "" {
		_, err := os.Stdout.Write(buf.Bytes())
		return err
	}
	return emit.WriteFile(b.Output, buf.Bytes())
}
