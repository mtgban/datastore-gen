// Command fleshandblood builds the Flesh and Blood datastore file consumed
// by go-mtgban's matcher loader, from the TCGplayer catalog dump for
// category 62 and the-fab-cube's community card dataset.
//
// Identity is the catalog's, one entry per product and sku printing: the
// printing names carry both the edition and the treatment axis (Normal,
// Rainbow Foil, Cold Foil and their 1st/Unlimited Edition forms), and
// TCGplayer prices each as its own sku of one product, so each printing is
// its own entry with its own id, priced by construction — the
// finishes-as-flags shape this datastore used to publish folded those
// price points onto one id. The id's finish suffix derives from the
// printing name alone, never from which sibling printings exist, so an id
// cannot churn when TCGplayer later adds a printing to a product.
//
// The name parentheticals follow the One Piece rule, told apart per
// collector number: a parenthetical every product of the number carries is
// part of the card's name (the pitch colors "(Red)"/"(Yellow)"/"(Blue)"),
// a number disambiguator ("(DYN069)") is dropped, and whatever remains is
// the variant label ("Extended Art", "Golden") the matcher narrows on. A
// number with a single product borrows the verdicts the multi-product
// numbers reached, so a lone "(Red)" printing still keeps its pitch in the
// name.
//
// Group abbreviations are unreliable in this category — blank on every
// deck group, reused ("GEM" six times) — and set codes must be unique and
// non-empty, so they are claimed through emit.SetCodes: a blank gets
// G<group id> and a code already claimed gets "-groupId" appended, every
// repair logged.
//
// The-fab-cube dataset knows the game's own printing ids ("MST131") and
// maps 92% of its rows to a TCGplayer product; where exactly one distinct
// id lands on a product the card is annotated with it as fabId. Multiple
// ids landing on one product is expected — treatments share products —
// and annotates nothing. Annotation never changes identity.
//
// The dataset also holds printings whose collector number the catalog has
// no product for at all — the tokens above all, which the game prints and
// TCGplayer does not sell as singles. Those are minted here, so the
// datastore is the sum of both sources rather than the catalog alone: a
// card the game prints is a card that exists, and leaving it out leaves
// every listing of it unresolvable. A minted entry names no product
// because there is none, and the loader groups an entry without a product
// id by its own id with the finish suffix stripped, which is how these are
// built. Its set is the group's where the catalog has one and the
// dataset's own code, name and earliest release date where it does not;
// a set of promos the dataset gives no date takes the date of the
// catalog's running promo series (promoSeriesDate).
// The finishes are the ones the dataset's edition and foiling name; a pair
// TCGplayer has no printing for — the Alpha edition — mints no entry of its
// own, and a card whose every row wears one still gets its plain entry so the
// card exists.
//
// Every product the catalog types as a card becomes an entry, and validate
// refuses a build that left one out: a shape nobody has seen yet stops the
// publish instead of vanishing from the datastore. The products the game
// gives no collector number — the puzzle-art panels, the set and deck art
// cards, the counters, and the handful of playable cards TCGplayer files
// without one — are carried on the id their product alone mints, the same
// shape cmd/pokemon files its basic energies under, and are told apart by
// the set and the variant label the product name spells out.
//
// A product TCGplayer prices only in Japanese skus carries the language it
// is printed in, named from the catalog's own language list. The matcher
// drops a non-English candidate from a query that named no language, so
// the row exists for the listings that name it without English matching
// changing at all.
//
// Sealed products are everything the catalog files outside the singles
// type, by exclusion, so a product type TCGplayer adds later lands on the
// sealed side where it is noticed.
package main

import (
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/mtgban/datastore-gen/internal/build"
	"github.com/mtgban/datastore-gen/internal/emit"
	"github.com/mtgban/datastore-gen/internal/handtable"
	"github.com/mtgban/datastore-gen/internal/validate"
	"github.com/mtgban/go-tcgplayer"
)

const (
	fabCategory = 62

	fabCardsURL = "https://raw.githubusercontent.com/the-fab-cube/flesh-and-blood-cards/develop/json/english/card-flattened.json"
	fabSetsURL  = "https://raw.githubusercontent.com/the-fab-cube/flesh-and-blood-cards/develop/json/english/set.json"
)

// tcgSingles are the product types single cards are filed under, as the
// catalog names them for this game; everything else is sealed by exclusion.
var tcgSingles = tcgplayer.SinglesProductTypes(fabCategory)

// fabRow is the slice of a the-fab-cube printing this build reads: the
// game's own printing id, the TCGplayer product the row maps it to, and
// the card's own particulars, which are what a printing the catalog has no
// product for is minted from.
type fabRow struct {
	// PrintingID is the dataset's own id for the row, unique to it.
	PrintingID string `json:"printing_unique_id"`
	ID         string `json:"id"`
	SetID      string `json:"set_id"`
	ProductID  string `json:"tcgplayer_product_id"`
	Name       string `json:"name"`
	Rarity     string `json:"rarity"`
	Foiling    string `json:"foiling"`
	Edition    string `json:"edition"`
	ImageURL   string `json:"image_url"`
	// Pitch is the value the card pitches for, 1 to 3, which the catalog
	// also carries as "Pitch Value" and gets wrong now and then.
	Pitch string `json:"pitch"`
	// Artists is the credit the catalog never carries at all - not blank,
	// absent - so a number two products share is otherwise nothing a
	// listing can tell apart by (byNumber's own epithet election runs on
	// the name and the finish, neither of which differs between "Aurora
	// (Marvel)" and "Aurora (Marvel)" once the qualifier is folded away).
	Artists []string `json:"artists"`
}

// fabSet is the slice of a the-fab-cube set this build reads, the name and
// date a minted set is filed under.
type fabSet struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Printings []struct {
		InitialReleaseDate string `json:"initial_release_date"`
	} `json:"printings"`
}

// releaseDate is the earliest date any printing of the set was released,
// reduced to the bare day the datastore carries.
func (s fabSet) releaseDate() string {
	var earliest string
	for _, printing := range s.Printings {
		date, _, _ := strings.Cut(printing.InitialReleaseDate, "T")
		if date == "" {
			continue
		}
		if earliest == "" || date < earliest {
			earliest = date
		}
	}
	return earliest
}

// fabRarity spells the dataset's one-letter rarity the way the catalog
// spells the same rarity, so a minted card is filed under the vocabulary
// every other card in the datastore uses.
var fabRarity = map[string]string{
	"C": "Common",
	"R": "Rare",
	"S": "Super Rare",
	"M": "Majestic",
	"L": "Legendary",
	"F": "Fabled",
	"T": "Token",
	"B": "Basic",
	"V": "Marvel",
	"P": "Promo",
}

// fabFinish maps a dataset row's edition and foiling to the printing name
// TCGplayer would sell it under, which is the finish vocabulary this
// datastore's ids are suffixed from. The pairs it does not name are the
// ones TCGplayer has no printing for - the Alpha edition - and a row wearing
// one is not a price point this scheme can spell, so it mints no entry of its
// own. A Gold Cold Foil is a Cold Foil labelled "Golden": all 130 the dataset
// maps to a product are sold as a cold foil, 123 of them under that label.
var fabFinish = map[string]string{
	"N|S": "Normal",
	"N|R": "Rainbow Foil",
	"N|C": "Cold Foil",
	"N|G": "Cold Foil",
	"F|S": "1st Edition Normal",
	"F|R": "1st Edition Rainbow Foil",
	"F|C": "1st Edition Cold Foil",
	"U|S": "Unlimited Edition Normal",
	"U|R": "Unlimited Edition Rainbow Foil",
}

var parenRe = regexp.MustCompile(`\s*\(([^)]+)\)`)

// numParenRe matches a collector number worn as a parenthetical
// ("(DYN069)"), including one that disagrees with the Number field, which
// the catalog's typos produce.
var numParenRe = regexp.MustCompile(`^[A-Z]{2,4}\d{3}(?:-[A-Z]{1,2})?$`)

// numTailRe matches the shape a collector number takes when worn as a dash
// suffix, so a tail that looks like a number but disagrees with the Number
// field can be said out loud instead of dropped on a guess.
var numTailRe = regexp.MustCompile(`^[A-Z]{2,6}\s?\d{2,4}(?:-[A-Z]{1,3})?$`)

// componentEq compares one component of a collector number, blind to the
// spacing the catalog sprinkles inside one ("FAB 163" for FAB163).
func componentEq(a, b string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(a), ""), strings.Join(strings.Fields(b), ""))
}

// foldPadding reduces a collector number to a spelling blind to the zeros a
// digit run is padded with: "HER0156" and "HER156" fold alike, and so do
// both faces of "WTR040 // WTR113" and "WTR40 // WTR113". It compares
// numbers and never names one - the game numbers every set to a fixed
// width, so two cards of one set never differ by padding alone.
func foldPadding(number string) string {
	return paddingRe.ReplaceAllStringFunc(number, func(run string) string {
		if trimmed := strings.TrimLeft(run, "0"); trimmed != "" {
			return trimmed
		}
		return "0"
	})
}

var paddingRe = regexp.MustCompile(`\d+`)

// spelledNumber is the collector number a product carries, spelled the way
// its own name spells it where the Number field differs from that by zero
// padding alone. The catalog pads two of its 167 hero promos to four
// digits - "HER0156" in the field under a name that says "Dash I/O -
// HER156" - where the card, the other 165 and the dataset all say three.
// Read from the field, the number went out padded, the name's tail became
// a variant for disagreeing with it, and the dataset's HER156 was minted a
// second time beside the priced card.
func spelledNumber(name, num string) string {
	_, tail, found := strings.Cut(name, " - ")
	tail = strings.TrimSpace(tail)
	if !found || tail == num || !numTailRe.MatchString(tail) {
		return num
	}
	// The catalog left the field empty and wrote the number into the name
	// instead: 2 promos on 2026-10-01, "Renounce Grandeur - FAB330".
	if num == "" {
		return tail
	}
	if foldPadding(strings.ToUpper(tail)) == foldPadding(strings.ToUpper(num)) {
		return tail
	}
	return num
}

// restatesNumber reports whether a name tail restates the Number field. A
// fused card numbers both faces ("LGS127 // LGS128") while the name wears
// only the face it hangs off, so either side may carry the leading
// component alone.
func restatesNumber(tail, num string) bool {
	if num == "" {
		return false
	}
	tparts := strings.SplitN(tail, "//", 2)
	nparts := strings.SplitN(num, "//", 2)
	if !componentEq(tparts[0], nparts[0]) {
		return false
	}
	if len(tparts) == 2 && len(nparts) == 2 {
		return componentEq(tparts[1], nparts[1])
	}
	return true
}

// pitchIndex is where the dataset prints each pitch of a card: the pitch of
// every number, per card name, and the one number each pitch of a card is
// printed at in a set, empty where the set prints that pitch more than once.
type pitchIndex struct {
	pitchAt  map[string]string
	numberAt map[string]string
	// unsold holds, per number and card name, the pitch the dataset prints
	// there, where no row of the number names a product.
	unsold map[string]string
}

// setPrefix is the set a collector number names, its leading letters.
var setPrefix = regexp.MustCompile(`^[A-Z]+`)

func pitchAtKey(number, name string) string {
	return foldPadding(strings.ToUpper(emit.QueryNumber(number))) + "|" + strings.ToLower(name)
}

func numberAtKey(number, name, color string) string {
	return setPrefix.FindString(strings.ToUpper(number)) + "|" + strings.ToLower(name) + "|" + color
}

func newPitchIndex(rows []fabRow) pitchIndex {
	idx := pitchIndex{pitchAt: map[string]string{}, numberAt: map[string]string{}, unsold: map[string]string{}}
	mapped := map[string]bool{}
	for _, row := range rows {
		mapped[row.ID] = mapped[row.ID] || row.ProductID != ""
	}
	for _, row := range rows {
		color := pitchColors[strings.TrimSpace(row.Pitch)]
		number := strings.ToUpper(emit.QueryNumber(row.ID))
		if number != "" && !mapped[row.ID] {
			idx.unsold[pitchAtKey(number, row.Name)] = color
		}
		if color == "" || number == "" {
			continue
		}
		key := pitchAtKey(number, row.Name)
		if held, seen := idx.pitchAt[key]; seen && held != color {
			color = ""
		}
		idx.pitchAt[key] = color
		if color == "" {
			continue
		}
		at := numberAtKey(number, row.Name, color)
		if held, seen := idx.numberAt[at]; !seen {
			idx.numberAt[at] = number
		} else if foldPadding(held) != foldPadding(number) {
			idx.numberAt[at] = ""
		}
	}
	return idx
}

// ownNumber is the number a pitched product is printed at, where the catalog
// files it at another pitch's number of the same card: TCGplayer gives the
// Yellow and Blue Staunch Response (Marvel) the Red's TNP019, and the Yellow
// Dig In the Red's FAB384, where the dataset prints each pitch at its own.
// The catalog's number stands wherever the dataset agrees or cannot say.
func (idx pitchIndex) ownNumber(p tcgplayer.Product, num string) (string, bool) {
	color := pitchColor(p)
	if match := pitchInName.FindStringSubmatch(p.Name); match != nil {
		color = match[1]
	}
	head, _, _ := strings.Cut(p.Name, " - ")
	name := bareName(head)
	at := idx.pitchAt[pitchAtKey(num, name)]
	if num == "" || color == "" || at == "" || at == color {
		return num, false
	}
	own := idx.numberAt[numberAtKey(num, name, color)]
	return cmp.Or(own, num), own != ""
}

// tailNumber is the number a product's name ends on, where the Number field
// disagrees and the dataset prints that very card there and maps it to no
// product: "Drag Down (Red) - FAB442" is filed at PEN331, the pack card it
// reprints. Any other disagreement leaves the field's number standing.
func (idx pitchIndex) tailNumber(p tcgplayer.Product, num string) (string, bool) {
	head, tail, found := strings.Cut(p.Name, " - ")
	tail = strings.TrimSpace(tail)
	if !found || num == "" || !numTailRe.MatchString(tail) || restatesNumber(tail, num) {
		return num, false
	}
	color, unsold := idx.unsold[pitchAtKey(tail, bareName(head))]
	own := pitchColor(p)
	if match := pitchInName.FindStringSubmatch(p.Name); match != nil {
		own = match[1]
	}
	if !unsold || color != "" && own != "" && color != own {
		return num, false
	}
	return tail, true
}

// bareName is a card's name without its parentheticals: the pitch, the
// treatment and the other labels the two sources write differently.
func bareName(name string) string {
	return strings.TrimSpace(parenRe.ReplaceAllString(name, ""))
}

// numberFaces are the numbers of a fused card's faces, "WTR040//WTR113" or
// "NUU028/NUU029", or none where the number is one card's.
func numberFaces(number string) []string {
	faces := strings.FieldsFunc(number, func(r rune) bool { return r == '/' })
	if len(faces) < 2 {
		return nil
	}
	return faces
}

// treatmentNumber matches a number the catalog writes a treatment on, IAR222-MV
// for the Marvel at IAR222. LGS360-FUN003 is one copy of twenty instead, and
// the dataset's LGS360 is what a listing naming none of them means.
var treatmentNumber = regexp.MustCompile(`^([A-Z]+[0-9]+)-[A-Z]+$`)

// deckNumber matches a number made of its set's letters and digits alone.
var deckNumber = regexp.MustCompile(`^([A-Z]+)([0-9]+)$`)

// single is one card product, its name split into the base name, the
// parenthetical qualifiers, and the collector number.
type single struct {
	product  tcgplayer.Product
	number   string
	baseName string
	quals    []string
	// color is the pitch colour the entry is published with: the one the
	// product's own name says, else the one the dataset gives the printing,
	// else the catalog's Pitch Value, which contradicts the name on
	// twenty-odd products.
	color string
}

// decompose strips the collector number worn as decoration and pulls the
// parenthetical qualifiers out of the name. witnessed says the number is the
// dataset's rather than the catalog's own, which settles a disagreeing tail.
func decompose(p tcgplayer.Product, num string, witnessed bool) single {
	name := p.Name
	if num != "" {
		name = strings.ReplaceAll(name, " - "+num, "")
	}

	var quals []string
	name = parenRe.ReplaceAllStringFunc(name, func(m string) string {
		q := strings.TrimSpace(strings.Trim(strings.TrimSpace(m), "()"))
		if strings.EqualFold(q, num) || numParenRe.MatchString(q) {
			return ""
		}
		// A double-sided name decorates each face ("Ash (Cold Foil) //
		// Aether Ashwing (Cold Foil)"): one qualifier, not two, or the
		// repeat double-votes in the epithet election below.
		if !slices.Contains(quals, q) {
			quals = append(quals, q)
		}
		return ""
	})
	// The exact strip above misses the loose decorations ("Gold -  FAB121",
	// "Banneret of Protection - FAB 163"), so what is left of the tail is
	// weighed against the number once more. A number-shaped tail that
	// disagrees with the Number field is an upstream typo on one side or
	// the other, and which side is wrong is not knowable here unless the
	// dataset witnessed the number (see ownNumber). Dropping it
	// merges two products whose tails were the only thing telling them
	// apart, so the tail is kept - but as a qualifier rather than in the
	// name, because the variant label is part of the identity a query
	// resolves on and so separates the two just as well, while the name
	// stays the one the card is actually sold under.
	idx := strings.LastIndex(name, " - ")
	if idx >= 0 {
		tail := strings.TrimSpace(name[idx+3:])
		if restatesNumber(tail, num) {
			name = strings.TrimSpace(name[:idx])
		} else if witnessed && numTailRe.MatchString(tail) {
			// The dataset printed the card at num, so a tail naming another
			// number is the catalog's slip, not the printing's identity.
			name = strings.TrimSpace(name[:idx])
			log.Printf("dash number: %q names %s where the dataset prints it at %s; dropped", p.Name, tail, num)
		} else if numTailRe.MatchString(tail) {
			name = strings.TrimSpace(name[:idx])
			if !slices.Contains(quals, tail) {
				quals = append(quals, tail)
			}
			log.Printf("dash number: %q disagrees with Number %q; kept as a variant", p.Name, num)
		}
	}
	return single{
		product:  p,
		number:   num,
		baseName: strings.Join(strings.Fields(name), " "),
		quals:    quals,
	}
}

// catalogNumber respells a dataset number with the letters the catalog numbers
// most of its set's cards with, AUA029 as ARA029, or returns it as it is where
// they agree or no letters are most of them.
func catalogNumber(number string, prefixes map[string]int) string {
	parts := deckNumber.FindStringSubmatch(number)
	if parts == nil {
		return number
	}
	var total int
	for _, n := range prefixes {
		total += n
	}
	for prefix, n := range prefixes {
		if prefix != "" && n*2 > total {
			return prefix + parts[2]
		}
	}
	return number
}

// promoGroups reports which catalog groups hand out promotional printings.
// Two things say so and they cover different ground: TCGplayer names the one
// promo group outright, and the welcome decks give their cards away without
// naming themselves promotional, which the products' own rarity records. The
// rarity test asks for every card product in the group, not most: a set that
// merely holds some promos among its pack cards is not a promotional set,
// and reading it as one would make a promo of everything beside them.
func promoGroups(catalog tcgplayer.CatalogDump) map[int]bool {
	cards := map[int]int{}
	promos := map[int]int{}
	for _, product := range catalog.Products {
		if !slices.Contains(tcgSingles, product.ProductType) {
			continue
		}
		cards[product.GroupID]++
		if strings.EqualFold(product.Extended("Rarity"), promoRarity) {
			promos[product.GroupID]++
		}
	}
	out := map[int]bool{}
	for _, group := range catalog.Groups {
		if strings.Contains(strings.ToLower(group.Name), "promo") {
			out[group.GroupID] = true
			continue
		}
		if n := cards[group.GroupID]; n > 0 && promos[group.GroupID] == n {
			out[group.GroupID] = true
		}
	}
	return out
}

// promoSeriesDate is the release date of the catalog's running promo
// series: the promotional group holding the most products.
func promoSeriesDate(catalog tcgplayer.CatalogDump, promoted map[int]bool, productsIn map[int]int) string {
	var series tcgplayer.Group
	for _, group := range catalog.Groups {
		if promoted[group.GroupID] && productsIn[group.GroupID] > productsIn[series.GroupID] {
			series = group
		}
	}
	return series.ReleaseDate()
}

// setAsideUnmintable takes the rows no card can be minted from out of the
// mintable numbers, and a number out with its last row. It returns how many it
// took, and out of how many.
func setAsideUnmintable(mintable map[string][]fabRow) (setAside, rows int) {
	for _, number := range slices.Sorted(maps.Keys(mintable)) {
		var kept []fabRow
		for _, row := range mintable[number] {
			rows++
			if lack := unmintable(row); lack != "" {
				log.Printf("dataset printing %q (%q) has no %s to be minted under; set aside", row.ID, row.Name, lack)
				setAside++
				continue
			}
			kept = append(kept, row)
		}
		if kept == nil {
			delete(mintable, number)
			continue
		}
		mintable[number] = kept
	}
	return setAside, rows
}

// tooMany reports whether the rows set aside are a dataset that changed shape
// rather than a few bad rows: more than five of them, and one in twenty.
func tooMany(bad, rows int) bool {
	return bad > 5 && bad*20 > rows
}

// unmintable names what a dataset row lacks that a card cannot be published
// without, or "" where it lacks nothing.
func unmintable(row fabRow) string {
	switch {
	case emit.IDStem(row.ID) == "":
		return "number"
	case emit.SetCodeOf(row.SetID) == "":
		return "set"
	case strings.TrimSpace(row.Name) == "":
		return "name"
	}
	return ""
}

// mintedSetDate is the date a minted set is filed under: the dataset's, else
// the promo series' for a set of promos, else none, and the set publishes no
// releaseDate.
func mintedSetDate(setID string, set fabSet, promoOnly bool, seriesDate string) string {
	date := set.releaseDate()
	if date == "" && promoOnly && seriesDate != "" {
		date = seriesDate
		log.Printf("dataset set %s has no release date; dated %s as the promo series", setID, date)
	}
	return date
}

// promoOnlySets names the dataset sets whose every mintable row is a promo.
// Only those take the promo series' date when the dataset gives none, so an
// unannounced set, or one holding a rarity fabRarity does not know, stays
// undated.
func promoOnlySets(mintable map[string][]fabRow) map[string]bool {
	promo := map[string]bool{}
	notPromo := map[string]bool{}
	for _, rows := range mintable {
		for _, row := range rows {
			setID := emit.SetCodeOf(row.SetID)
			if fabRarity[row.Rarity] == promoRarity {
				promo[setID] = true
			} else {
				notPromo[setID] = true
			}
		}
	}
	for setID := range notPromo {
		delete(promo, setID)
	}
	return promo
}

// promoRarity is what the catalog calls the rarity of a printing handed out
// rather than sold in a pack.
const promoRarity = "Promo"

// normalizeSetName reduces a set name to what the two sources spell alike:
// the dataset writes "Armory Deck - Azalea" where the catalog writes
// "Armory Deck: Azalea", and only the punctuation between them differs.
func normalizeSetName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func main() {
	fabCards := flag.String("fab-cards", fabCardsURL, "the-fab-cube card-flattened file, path or URL")
	fabSets := flag.String("fab-sets", fabSetsURL, "the-fab-cube set file, path or URL")
	b := build.Start(build.Game{Category: fabCategory, Rules: validationRules()})
	catalog := b.ReadCatalog()

	fabData, err := emit.Upstream{
		Source:    "the-fab-cube cards",
		Check:     emit.Reads(func(rows []fabRow) int { return len(rows) }),
		CacheDir:  b.UpstreamCache,
		CacheName: "fab-cards.json",
	}.Fetch(*fabCards)
	if err != nil {
		log.Fatalln("fab dataset:", err)
	}
	setsData, err := emit.Upstream{
		Source:    "the-fab-cube sets",
		Check:     emit.Reads(func(rows []fabSet) int { return len(rows) }),
		CacheDir:  b.UpstreamCache,
		CacheName: "fab-sets.json",
	}.Fetch(*fabSets)
	if err != nil {
		log.Fatalln("fab sets:", err)
	}
	var fabSetRows []fabSet
	if err := json.Unmarshal(setsData, &fabSetRows); err != nil {
		log.Fatalln("fab sets:", err)
	}
	fabSetRows = emit.DropRepeats("fab sets", fabSetRows, func(s fabSet) string { return s.ID })
	fabSetByID := map[string]fabSet{}
	for _, set := range fabSetRows {
		fabSetByID[strings.ToUpper(set.ID)] = set
	}
	var fabRows []fabRow
	if err := json.Unmarshal(fabData, &fabRows); err != nil {
		log.Fatalln("fab dataset:", err)
	}
	fabRows = emit.DropRepeats("fab dataset", fabRows, func(r fabRow) string { return r.PrintingID })
	for i, row := range fabRows {
		productID, found := datasetFixes.Get(row.ID + " " + row.ProductID)
		if found {
			fabRows[i].ProductID = productID
		}
	}
	build.LogCatalogf(&catalog, "; fab dataset: %d printings", len(fabRows))

	groupByID := build.GroupsByID(catalog.Groups)
	codes := emit.SetCodes(catalog.Groups)
	checkFabFinishNames(&catalog)
	printings := emit.PrintingNames(&catalog)
	displayOrder := emit.PrintingDisplayOrder(&catalog)

	// Split the products: every single becomes printings, the non-single
	// types become sealed.
	split := build.SplitProducts(&catalog, tcgSingles, printings)
	var singles []single
	var unnumbered int
	var renumbered []string
	pitches := newPitchIndex(fabRows)
	for _, product := range split.Cards {
		num := spelledNumber(product.Name, product.Extended("Number"))
		product, num = fixProduct(product, num)
		if num == "" {
			// Art cards, counters, uncut-sheet pieces: the product id is
			// the whole id, as it is for the numberless Pokemon singles.
			unnumbered++
		}
		if tail, taken := pitches.tailNumber(product, num); taken {
			log.Printf("number: %q (%d) is filed at %s; the dataset prints it at the number its name says", product.Name, product.ProductID, num)
			num = tail
		}
		own, witnessed := pitches.ownNumber(product, num)
		if witnessed {
			renumbered = append(renumbered, fmt.Sprintf("%q (%d) %s -> %s", product.Name, product.ProductID, num, own))
		}
		singles = append(singles, decompose(product, own, witnessed))
	}
	if len(renumbered) > 0 {
		log.Printf("number: %d products filed at another pitch's number take the dataset's own: %s",
			len(renumbered), strings.Join(renumbered, ", "))
	}
	split.LogUnpriced("sku")
	log.Printf("singles: %d kept (%d unnumbered)", len(singles), unnumbered)

	// Per collector number: a qualifier every product of the number
	// carries is part of the name (the pitch colors), not a variant. A
	// number with a single product cannot make that call alone, so the
	// epithets learned from the multi-product numbers decide for it.
	byNumber := map[string][]*single{}
	for i := range singles {
		// The unnumbered products are unrelated cards, not one card's
		// printings, so they elect nothing together: they take the
		// verdicts the real numbers reached, as a lone printing does.
		if singles[i].number == "" {
			continue
		}
		byNumber[singles[i].number] = append(byNumber[singles[i].number], &singles[i])
	}
	nameParens := map[string]bool{}
	for _, bucket := range byNumber {
		sort.Slice(bucket, func(i, j int) bool {
			return bucket[i].product.ProductID < bucket[j].product.ProductID
		})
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
			if n == len(bucket) {
				nameParens[q] = true
			}
		}
	}
	var learned []string
	for q := range nameParens {
		learned = append(learned, q)
	}
	sort.Strings(learned)
	log.Printf("name parentheticals learned: %v", learned)
	assemble := func(s *single, isName map[string]bool) {
		var name, variant []string
		name = append(name, s.baseName)
		for _, q := range s.quals {
			if isName[q] {
				name = append(name, "("+q+")")
			} else {
				variant = append(variant, q)
			}
		}
		s.baseName = strings.Join(name, " ")
		s.quals = variant
	}
	for _, bucket := range byNumber {
		// Decide before mutating: the membership test must read every
		// product's original qualifiers, not the ones a fold already moved.
		isName := map[string]bool{}
		if len(bucket) < 2 {
			for _, q := range bucket[0].quals {
				isName[q] = nameParens[q]
			}
		} else {
			common := map[string]int{}
			for _, s := range bucket {
				for _, q := range s.quals {
					common[q]++
				}
			}
			for q, n := range common {
				isName[q] = n == len(bucket)
			}
		}
		for _, s := range bucket {
			assemble(s, isName)
		}
	}
	for i := range singles {
		if singles[i].number != "" {
			continue
		}
		assemble(&singles[i], nameParens)
	}

	// Annotate the game's own printing id where the dataset maps exactly
	// one distinct id to the product. Several ids on one product is the
	// treatments sharing it, and picking one would be a guess; a product
	// the dataset does not know is a coverage gap, expected on promos.
	// Both are counted, neither changes identity.
	catalogProducts := map[int]bool{}
	for _, product := range catalog.Products {
		catalogProducts[product.ProductID] = true
	}
	cardProducts := map[int]bool{}
	groupOfCard := map[int]int{}
	for _, s := range singles {
		cardProducts[s.product.ProductID] = true
		groupOfCard[s.product.ProductID] = s.product.GroupID
	}
	var mappedRows, unreadableIDs int
	fabIDsByProduct := map[int][]string{}
	// The pitch the dataset gives each product's printings, kept where
	// every printing of the product agrees.
	pitchByProduct := map[int]map[string]bool{}
	// The credit the dataset gives each product, the union of every row's
	// own list: a fused product's two rows each carry one face's artist
	// alone - "Ash" and "Aether Ashwing" on the two sides of one token -
	// and dropping either to a single "the first one wins" would credit
	// the printing for only half the art it actually carries.
	artistsByProduct := map[int][]string{}
	// The card product a dataset number is sold as, by the product id the
	// dataset writes on its rows. It is what decides below whether a number
	// is carried: the catalog spells a number its own way often enough -
	// RNR001 for the deck the dataset numbers RHI001, one face of a fused
	// token for both - that the number alone said "no product" for 202
	// numbers TCGplayer sells, and each was minted a second time beside
	// its priced entry.
	productByNumber := map[string]int{}
	// The catalog group a dataset set's rows are sold under, counted per
	// group, so a set the two sources code differently can be joined by
	// where its cards actually are rather than by what it is called.
	groupsByDatasetSet := map[string]map[int]int{}
	// The letters the catalog opens those products' numbers with, counted
	// per set, and the products at each number and name.
	prefixesByDatasetSet := map[string]map[string]int{}
	numberOfCard := map[int]string{}
	cardsAt := map[string][]int{}
	for _, s := range singles {
		number := strings.ToUpper(emit.QueryNumber(s.number))
		numberOfCard[s.product.ProductID] = number
		key := pitchAtKey(number, bareName(s.baseName))
		cardsAt[key] = append(cardsAt[key], s.product.ProductID)
	}
	var unknownIDs int
	for _, row := range fabRows {
		if row.ProductID == "" {
			continue
		}
		mappedRows++
		productID, err := strconv.Atoi(strings.TrimSpace(row.ProductID))
		if err != nil {
			log.Printf("fab ids: printing %s carries product id %q, which is no id; read as mapped to none", row.ID, row.ProductID)
			unreadableIDs++
			continue
		}
		if !catalogProducts[productID] {
			unknownIDs++
			continue
		}
		if !slices.Contains(fabIDsByProduct[productID], row.ID) {
			fabIDsByProduct[productID] = append(fabIDsByProduct[productID], row.ID)
		}
		if color := pitchColors[strings.TrimSpace(row.Pitch)]; color != "" {
			if pitchByProduct[productID] == nil {
				pitchByProduct[productID] = map[string]bool{}
			}
			pitchByProduct[productID][color] = true
		}
		for _, artist := range row.Artists {
			if !slices.Contains(artistsByProduct[productID], artist) {
				artistsByProduct[productID] = append(artistsByProduct[productID], artist)
			}
		}
		if !cardProducts[productID] {
			continue
		}
		if number := strings.ToUpper(emit.QueryNumber(row.ID)); number != "" {
			if _, held := productByNumber[number]; !held {
				productByNumber[foldPadding(number)] = productID
			}
		}
		setID := emit.SetCodeOf(row.SetID)
		if setID != "" {
			if groupsByDatasetSet[setID] == nil {
				groupsByDatasetSet[setID] = map[int]int{}
				prefixesByDatasetSet[setID] = map[string]int{}
			}
			groupsByDatasetSet[setID][groupOfCard[productID]]++
			prefixesByDatasetSet[setID][setPrefix.FindString(numberOfCard[productID])]++
		}
	}
	if tooMany(unreadableIDs, mappedRows) {
		log.Fatalf("fab dataset: %d of %d product ids cannot be read; refusing to publish", unreadableIDs, mappedRows)
	}
	fabIDs := map[int]string{}
	var multiMapped, uncovered int
	uncoveredBySet := map[string]int{}
	for _, s := range singles {
		ids := fabIDsByProduct[s.product.ProductID]
		switch len(ids) {
		case 0:
			uncovered++
			uncoveredBySet[codes[s.product.GroupID]]++
		case 1:
			fabIDs[s.product.ProductID] = ids[0]
		default:
			multiMapped++
		}
	}
	log.Printf("fab ids: %d of %d printings annotated, %d products multi-mapped (none picked), %d uncovered",
		len(fabIDs), len(singles), multiMapped, uncovered)
	if unknownIDs > 0 {
		log.Printf("fab ids: %d dataset rows point at products the catalog does not carry", unknownIDs)
	}
	if uncovered > 0 {
		log.Printf("uncovered printings by set: %v", uncoveredBySet)
	}

	// A product the catalog files with no collector number, whose every
	// dataset row is one printing, is that printing: it takes the number
	// the dataset gives it, which is the fabId it already carried. Left
	// unnumbered it could not be asked for by number at all.
	var numbered int
	for i := range singles {
		s := &singles[i]
		if s.number != "" {
			continue
		}
		if id, found := fabIDs[s.product.ProductID]; found {
			s.number = id
			numbered++
			log.Printf("number: %q (%d) carries no collector number; the dataset files its one printing at %s", s.product.Name, s.product.ProductID, id)
		}
	}
	if numbered > 0 {
		log.Printf("number: %d unnumbered products took their number from the dataset", numbered)
	}

	// The pitch colour, from the three places it is written. The name is
	// first: "(Red)" on the product is the colour the card is sold as, and
	// the catalog's Pitch Value field contradicts it on twenty-odd
	// products - "Life of the Party (Red)" with a Pitch Value of 2. The
	// dataset's pitch is next, for the products the catalog names without
	// a colour, and the field is last, for the printings the dataset does
	// not map. The field's disagreements are counted rather than trusted.
	var fieldDisagrees int
	for i := range singles {
		s := &singles[i]
		field := pitchColor(s.product)
		s.color = field
		if match := pitchInName.FindStringSubmatch(s.baseName); match != nil {
			s.color = match[1]
		} else if pitches := pitchByProduct[s.product.ProductID]; len(pitches) == 1 {
			for color := range pitches {
				s.color = color
			}
		}
		if field != "" && s.color != field {
			fieldDisagrees++
		}
	}
	if fieldDisagrees > 0 {
		log.Printf("color: the catalog's Pitch Value disagrees with the name or the dataset on %d products; the name and the dataset win", fieldDisagrees)
	}

	// The other direction, which nothing counted before: a dataset row
	// whose collector number no card product carries is a card the catalog
	// does not sell. The counts above measure only how much of the catalog
	// the dataset could annotate, so a card the game prints and TCGplayer
	// does not sell as a single - the tokens above all - was invisible,
	// annotating nothing and showing up as no gap. These are what the
	// minting below adds, so the datastore holds both sources rather than
	// the catalog alone.
	//
	// A number is carried when the catalog sells it, and the catalog says
	// so four ways. It spells the number itself on a product. It spells
	// both faces of a fused token on one product, "WTR040 // WTR113",
	// where the dataset numbers each face alone. It writes a treatment on
	// the number, IAR222-MV for the Marvel the dataset has at IAR222. And it
	// sells the card under a number of its own - RNR001 for the deck the
	// dataset numbers RHI001, FAB384 for the product whose name says FAB385
	// - which the product id the dataset writes on the row can tell, or the
	// letters its set's other rows sell under where the row has none.
	catalogNumbers := map[string]bool{}
	faceNumbers := map[string]bool{}
	treatedCards := map[string]bool{}
	for _, s := range singles {
		if s.number == "" {
			continue
		}
		number := foldPadding(strings.ToUpper(emit.QueryNumber(s.number)))
		catalogNumbers[number] = true
		for _, face := range numberFaces(number) {
			faceNumbers[face] = true
		}
		if match := treatmentNumber.FindStringSubmatch(number); match != nil {
			treatedCards[pitchAtKey(match[1], bareName(s.baseName))] = true
		}
	}
	// The catalog group a dataset set sells under: the one most of its
	// mapped rows' products sit in. A majority of the rows, so a set split
	// across groups - which nothing here is today - names none rather than
	// the larger half. It decides which set a minted card is filed under,
	// below, and it is what a numberless product can be read against here.
	groupBySales := map[string]int{}
	for setID, groups := range groupsByDatasetSet {
		var total, best, bestGroup int
		for groupID, n := range groups {
			total += n
			if n > best || (n == best && groupID < bestGroup) {
				best, bestGroup = n, groupID
			}
		}
		if best*2 > total {
			groupBySales[setID] = bestGroup
		}
	}
	// The names of the card products the catalog files with no number,
	// per group. A dataset row the catalog maps to nothing, whose set sells
	// under a group holding a numberless product of the same name, is that
	// product on every fact either source offers - the promo shelf's "Fault
	// Line" beside the dataset's FAB328 - and read as a new card it was
	// minted beside it, and a listing naming the card without a number
	// aliased between the two.
	numberlessNames := map[int]map[string]bool{}
	for _, s := range singles {
		if s.number != "" {
			continue
		}
		if numberlessNames[s.product.GroupID] == nil {
			numberlessNames[s.product.GroupID] = map[string]bool{}
		}
		numberlessNames[s.product.GroupID][strings.ToLower(s.baseName)] = true
	}
	mintable := map[string][]fabRow{}
	var mintableOrder []string
	var coveredByFace, coveredByProduct, coveredByTreatment, coveredByPrefix, coveredByName int
	for _, row := range fabRows {
		number := strings.ToUpper(emit.QueryNumber(row.ID))
		// Compared blind to padding, so a number the catalog spells with
		// a zero more than the dataset is still the number it sells.
		key := foldPadding(number)
		if number == "" || catalogNumbers[key] {
			continue
		}
		if treatedCards[pitchAtKey(number, row.Name)] {
			coveredByTreatment++
			continue
		}
		if faceNumbers[key] {
			coveredByFace++
			continue
		}
		if _, sold := productByNumber[key]; sold {
			coveredByProduct++
			continue
		}
		// The product takes the row's id, which is the number a listing
		// reading the card itself asks for.
		if own := catalogNumber(number, prefixesByDatasetSet[emit.SetCodeOf(row.SetID)]); own != number {
			if products := cardsAt[pitchAtKey(own, row.Name)]; len(products) == 1 {
				log.Printf("dataset printing %s is the %q the catalog sells at %s, with the rest of its set; not minted", row.ID, row.Name, own)
				if fabIDs[products[0]] == "" {
					fabIDs[products[0]] = row.ID
				}
				coveredByPrefix++
				continue
			}
		}
		if _, seen := mintable[number]; !seen {
			mintableOrder = append(mintableOrder, number)
		}
		mintable[number] = append(mintable[number], row)
	}
	if setAside, rows := setAsideUnmintable(mintable); tooMany(setAside, rows) {
		log.Fatalf("fab dataset: %d of the %d rows to mint lack a number, a set or a name; refusing to publish", setAside, rows)
	} else if setAside > 0 {
		mintableOrder = slices.DeleteFunc(mintableOrder, func(number string) bool { return mintable[number] == nil })
	}
	// Only where the name is unambiguous in that group: two unmapped rows
	// of one name cannot both be the one numberless product, and covering
	// both would drop a card the game does print.
	sameName := map[string][]string{}
	for _, number := range mintableOrder {
		row := mintable[number][0]
		group, sold := groupBySales[emit.SetCodeOf(row.SetID)]
		if !sold || !numberlessNames[group][strings.ToLower(row.Name)] {
			continue
		}
		key := fmt.Sprintf("%d|%s", group, strings.ToLower(row.Name))
		sameName[key] = append(sameName[key], number)
	}
	for _, key := range slices.Sorted(maps.Keys(sameName)) {
		numbers := sameName[key]
		if len(numbers) != 1 {
			continue
		}
		number := numbers[0]
		log.Printf("dataset printing %s is the numberless %q the catalog sells in the set its rows are sold under; not minted",
			mintable[number][0].ID, mintable[number][0].Name)
		coveredByName++
		delete(mintable, number)
	}
	mintableOrder = slices.DeleteFunc(mintableOrder, func(number string) bool {
		_, kept := mintable[number]
		return !kept
	})
	sort.Strings(mintableOrder)
	var mintableRows int
	mintableBySet := map[string]int{}
	for _, number := range mintableOrder {
		mintableRows += len(mintable[number])
		mintableBySet[mintable[number][0].SetID]++
	}
	log.Printf("dataset printings the catalog has no product for: %d rows over %d collector numbers in %d sets",
		mintableRows, len(mintableOrder), len(mintableBySet))
	log.Printf("dataset printings the catalog sells under a number of its own: %d rows by the product they map to, %d as one face of a fused product, %d under a number wearing a treatment, %d under the letters its set sells under, %d by name beside a numberless product",
		coveredByProduct, coveredByFace, coveredByTreatment, coveredByPrefix, coveredByName)

	// Emit. Sets are the catalog groups under their repaired codes; ids
	// embed the product id so they survive any upstream renumbering.
	promoted := promoGroups(catalog)
	productsIn := build.ProductsIn(catalog.Products)
	sets, tally := build.Sets(&catalog, codes, func(group tcgplayer.Group) bool { return promoted[group.GroupID] })
	tally.LogEmpty()
	tally.LogPromo(sets)

	// The sets a minted card is filed under. A dataset set the catalog has
	// a group for is that group's set, under the code the group already
	// claimed, so a minted card lands beside the printings TCGplayer does
	// sell. A set the catalog has no group for at all is minted from the
	// dataset's own code, name and earliest release date, deduplicated
	// against the codes the catalog groups already hold so nothing can
	// fold onto them.
	//
	// The catalog group a dataset set belongs to, found three ways. Where
	// the set's rows are sold is the first and the surest: the product ids
	// the dataset writes on its rows land in a catalog group, and where
	// most of them land in one group that group is the set - the dataset's
	// promo set FAB sells 399 of 400 mapped rows under "Flesh and Blood:
	// Promo Cards", and each Silver Age hero's set sells under its chapter.
	// A set nothing prices has no rows to follow, and falls through. Its
	// abbreviation is next and the one that fails most often: the dataset
	// codes a set "AAZ" where TCGplayer abbreviates the same set "ADA", or
	// does not abbreviate it at all and takes a code derived from its name.
	// The name is what the two sources really agree on - "Armory Deck -
	// Azalea" against "Armory Deck: Azalea", differing by the punctuation
	// the normalization drops - so it is tried last, and all three are what
	// keep a minted card in the set holding the printings TCGplayer does
	// sell rather than in a second set of the same name.
	codeBySales := map[string]string{}
	for setID, groupID := range groupBySales {
		if productsIn[groupID] > 0 {
			codeBySales[setID] = codes[groupID]
		}
	}
	codeByAbbreviation := map[string]string{}
	codeByName := map[string]string{}
	for _, group := range catalog.Groups {
		// A minted card must land in a set that exists, and an empty
		// group's set was skipped above: its abbreviation falls through
		// to the minted-set path instead of naming a set nothing emitted.
		if productsIn[group.GroupID] == 0 {
			continue
		}
		if name := normalizeSetName(group.Name); name != "" {
			if _, taken := codeByName[name]; !taken {
				codeByName[name] = codes[group.GroupID]
			}
		}
		abbreviation := emit.SetCodeOf(group.Abbreviation)
		if abbreviation == "" {
			continue
		}
		if _, taken := codeByAbbreviation[abbreviation]; !taken {
			codeByAbbreviation[abbreviation] = codes[group.GroupID]
		}
	}
	takenCodes := map[string]bool{}
	for _, code := range codes {
		takenCodes[code] = true
	}
	promoOnly := promoOnlySets(mintable)
	seriesDate := promoSeriesDate(catalog, promoted, productsIn)
	mintedSetCode := map[string]string{}
	var mintedSets int
	for _, number := range mintableOrder {
		setID := emit.SetCodeOf(mintable[number][0].SetID)
		if _, decided := mintedSetCode[setID]; decided {
			continue
		}
		if code, found := codeBySales[setID]; found {
			mintedSetCode[setID] = code
			if code != codeByAbbreviation[setID] {
				log.Printf("dataset set %s joins catalog set %s, where its rows are sold", setID, code)
			}
			continue
		}
		if code, found := codeByAbbreviation[setID]; found {
			mintedSetCode[setID] = code
			continue
		}
		if code, found := codeByName[normalizeSetName(fabSetByID[setID].Name)]; found {
			mintedSetCode[setID] = code
			log.Printf("dataset set %s joins catalog set %s by name (%q)",
				setID, code, fabSetByID[setID].Name)
			continue
		}
		code := setID
		if takenCodes[code] {
			code = code + "-FAB"
			log.Printf("dataset set %s: code already taken, minted set code %s", setID, code)
		}
		code = emit.FreeSetCode(takenCodes, code)
		takenCodes[code] = true
		mintedSetCode[setID] = code
		upstream := fabSetByID[setID]
		name := upstream.Name
		if name == "" {
			name = setID
		}
		sets[code] = &emit.Set{Name: name, ReleaseDate: mintedSetDate(setID, upstream, promoOnly[setID], seriesDate)}
		mintedSets++
	}
	if mintedSets > 0 {
		log.Printf("sets minted for dataset sets the catalog has no group for: %d", mintedSets)
	}

	sort.Slice(singles, func(i, j int) bool {
		return singles[i].product.ProductID < singles[j].product.ProductID
	})
	catalogFinishes := build.Coverage(&catalog, tcgSingles, printings)

	languageNames := emit.LanguageNames(&catalog)

	cards := slices.Grow([]*emit.Card(nil), len(singles))
	var nonEnglish int
	for _, s := range singles {
		productID := s.product.ProductID
		language := emit.ProductLanguage(languageNames, s.product)
		if language != "" {
			nonEnglish++
		}
		for _, finish := range printings[productID] {
			suffix := emit.FinishSuffix(finish)
			entry := &emit.Card{
				ID:            emit.IDBase(s.number, productID) + suffix,
				Name:          s.baseName,
				SetCode:       codes[s.product.GroupID],
				Number:        emit.QueryNumber(s.number),
				Rarity:        s.product.Extended("Rarity"),
				Finish:        finish,
				Language:      language,
				Pitch:         s.color,
				Artist:        strings.Join(artistsByProduct[productID], " & "),
				Image:         emit.ImageURL(s.product.ImageURL),
				ExternalLinks: emit.Links{TCGPlayerID: productID, FabID: fabIDs[productID]},
			}
			if len(s.quals) > 0 {
				entry.Variant = strings.Join(s.quals, " ")
				// The same labels as a list, because joining them loses
				// where one ends and the next begins: "Cold Foil Extended
				// Art" cannot be read back into its two tags, and the
				// matcher needs them whole to declare and to match on.
				entry.PromoTypes = emit.Lowered(s.quals)
			}
			cards = append(cards, entry)
		}
	}

	// Mint the printings the catalog has no product for. The game prints
	// them and TCGplayer does not sell them as singles - the tokens above
	// all - and a datastore leaving them out leaves every listing of one
	// unresolvable, so the datastore carries the sum of both sources
	// rather than the catalog alone. A minted entry names no product,
	// because there is none: nothing prices it, and the loader groups an
	// entry without a product id by its own id with the finish suffix
	// stripped, which is exactly how these are built. The finishes are the
	// ones the dataset's edition and foiling name, and a card whose every
	// row wears a pair TCGplayer has no printing for still gets its plain
	// entry, so the card exists even where its treatments cannot be spelled.
	//
	// Whether a card's pitch is in its name is the catalog's to say: it sells
	// "Strong Yield (Blue)" and "Mangle", both of which pitch.
	pitchNamed := map[string]bool{}
	for _, s := range singles {
		if match := pitchInName.FindStringSubmatch(s.baseName); match != nil {
			pitchNamed[pitchNameKey(bareName(s.baseName), match[1])] = true
		}
	}
	var mintedCards, unspellable int
	for _, number := range mintableOrder {
		rows := mintable[number]
		entries, unspelled := mintedEntries(rows, mintedSetCode[emit.SetCodeOf(rows[0].SetID)], emit.PlainPrinting(&catalog), displayOrder, pitchNamed)
		cards = append(cards, entries...)
		mintedCards += len(entries)
		unspellable += unspelled
	}
	if mintedCards > 0 {
		log.Printf("minted: %d entries over %d collector numbers the catalog has no product for (%d rows wear a finish this scheme cannot spell)",
			mintedCards, len(mintableOrder), unspellable)
	}

	sealed := build.SealedEntries(split.Sealed, build.GroupShelf(groupByID, codes), strings.ToLower, b.SealedIDs())
	cards = mintCardmarketPrints(cards, sets)
	dropped, tokens := foldPromoTypes(cards)
	log.Printf("promo types: %d labels dropped as the printing's own facts, %d tokens left, each one a slug", dropped, tokens)
	log.Printf("emitting %d sets, %d card entries over %d products (%d not in English), %d sealed",
		len(sets), len(cards), len(singles), nonEnglish, len(sealed))
	build.LogCoverage(len(singles), catalogFinishes)

	var linked int
	for _, entry := range cards {
		if entry.ExternalLinks.FabID != "" {
			linked++
		}
	}
	log.Printf("identifiers: %d cards carry their fabId under identifiers", linked)

	doc := &emit.Datastore{
		Game:       "fleshandblood",
		Properties: properties,
		Sets:       sets,
		Cards:      cards,
		Sealed:     sealed,
	}
	doc.Lists()
	doc.DropRepeatedFinishes()
	if kept, twins := dropMintedTwins(doc.Cards); len(twins) > 0 {
		log.Printf("minted: %d entries are a priced card a second time, dropped: %s", len(twins), strings.Join(twins, "; "))
		doc.Cards = kept
	}
	doc.DropEmptySets()
	created := build.AddCreated(doc, b.SealedIDs(), strings.ToLower, build.ProductIDs(catalog.Products))
	b.Publish(doc, build.Contract{
		Finishes: catalogFinishes, Split: split, Carried: len(singles), Created: created,
	})
}

// twinKey is what makes a minted entry a priced card a second time: its set,
// its number blind to the zeros the catalog pads one with, and its name.
func twinKey(setCode, number, name string) string {
	return setCode + "|" + foldPadding(number) + "|" + strings.ToLower(name)
}

// pitchNameKey is a card's name at one pitch, "strong yield|Blue".
func pitchNameKey(name, color string) string {
	return strings.ToLower(name) + "|" + color
}

// goldenLabel is what the catalog calls a Gold Cold Foil.
const goldenLabel = "Golden"

// mintedEntries are the entries of one collector number the catalog has no
// product for, one per finish its rows name, and how many of the rows name a
// finish the catalog does not have. A number whose every row names one still
// gets its plain entry. pitchNamed holds the cards the catalog names with
// their pitch, by pitchNameKey.
func mintedEntries(rows []fabRow, setCode, plain string, displayOrder map[string]int, pitchNamed map[string]bool) ([]*emit.Card, int) {
	row := rows[0]
	rarity := fabRarity[row.Rarity]
	if rarity == "" && row.Rarity != "" {
		log.Printf("dataset rarity %q on %s is not one this datastore spells", row.Rarity, row.ID)
	}

	name, color := row.Name, pitchColors[strings.TrimSpace(row.Pitch)]
	if pitchNamed[pitchNameKey(name, color)] {
		name += " (" + color + ")"
	}

	var finishes, artists []string
	var unspellable int
	// A finish is golden where every row of it is.
	golden := map[string]bool{}
	for _, r := range rows {
		for _, artist := range r.Artists {
			if !slices.Contains(artists, artist) {
				artists = append(artists, artist)
			}
		}
		finish, known := fabFinish[r.Edition+"|"+r.Foiling]
		if !known {
			unspellable++
			continue
		}
		if !slices.Contains(finishes, finish) {
			finishes = append(finishes, finish)
			golden[finish] = true
		}
		golden[finish] = golden[finish] && r.Foiling == "G"
	}
	if len(finishes) == 0 {
		finishes = []string{plain}
	}
	// The same display order the emitted entries are ranked by.
	sort.SliceStable(finishes, func(i, j int) bool {
		if ri, rj := displayOrder[finishes[i]], displayOrder[finishes[j]]; ri != rj {
			return ri < rj
		}
		return finishes[i] < finishes[j]
	})

	var entries []*emit.Card
	for _, finish := range finishes {
		entry := &emit.Card{
			ID:            emit.IDStem(emit.QueryNumber(row.ID)) + emit.FinishSuffix(finish),
			Name:          name,
			SetCode:       setCode,
			Number:        emit.QueryNumber(row.ID),
			Rarity:        rarity,
			Finish:        finish,
			Pitch:         color,
			Artist:        strings.Join(artists, " & "),
			Image:         row.ImageURL,
			ExternalLinks: emit.Links{FabID: row.ID},
		}
		if golden[finish] {
			entry.Variant = goldenLabel
			entry.PromoTypes = emit.Lowered([]string{goldenLabel})
		}
		entries = append(entries, entry)
	}
	return entries, unspellable
}

// dropMintedTwins drops a minted entry that is a priced card a second time,
// by the fabId it was minted from or by twinKey, rather than publish the
// card twice with every listing of it landing on either. It returns the
// entries kept, in order, and what it dropped.
func dropMintedTwins(cards []*emit.Card) ([]*emit.Card, []string) {
	pricedFabIDs := map[string]bool{}
	pricedCards := map[string]bool{}
	for _, c := range cards {
		if c.ExternalLinks.TCGPlayerID != 0 {
			if c.ExternalLinks.FabID != "" {
				pricedFabIDs[c.ExternalLinks.FabID] = true
			}
			pricedCards[twinKey(c.SetCode, c.Number, c.Name)] = true
		}
	}
	kept := make([]*emit.Card, 0, len(cards))
	var dropped []string
	for _, c := range cards {
		if c.ExternalLinks.TCGPlayerID == 0 &&
			(pricedFabIDs[c.ExternalLinks.FabID] || pricedCards[twinKey(c.SetCode, c.Number, c.Name)]) {
			dropped = append(dropped, fmt.Sprintf("%s (%s %s)", c.ID, c.Name, c.Number))
			continue
		}
		kept = append(kept, c)
	}
	return kept, dropped
}

// properties orders the values of the fields a consumer ranks cards by:
// rarities rarest first, with tokens and the art cards and counters last,
// and pitches by value.
var properties = map[string][]string{
	"rarity": {
		"Promo", "Pirate Booty", "Gold", "Marvel", "Fabled", "Legendary",
		"Majestic", "Super Rare", "Rare", "Common", "Basic", "Token", "None",
	},
	"pitch": {"Red", "Yellow", "Blue"},
}

// validationRules are what this game adds to the shared re-read of the
// output. The language is in the identity because the matcher narrows on
// it, and a minted entry is keyed by its set and number, so a minted card's
// own finishes pass together the way a product's do.
//
// The loader groups a minted entry with its siblings by the fabId it was
// minted from, so a minted entry wearing a fabId a priced entry also wears
// is that card a second time, unpriced, and every listing of it can land on
// either. A minted entry at a priced card's set, number and name is that
// card a second time too, compared blind to the zeros the catalog pads a
// number with: the dataset's HER156 beside the catalog's HER0156 is how this
// was found. The build drops such an entry before encoding, so meeting one
// here is the build's own bug.
func validationRules() validate.Rules {
	pricedFabIDs := map[string]int{}
	pricedCards := map[string]int{}
	cardKey := func(card validate.Card) string {
		return twinKey(card.SetCode, card.Number, card.Name)
	}
	return validate.Rules{
		Game:     "fleshandblood",
		Fields:   map[string]string{"pitch": "pitches"},
		Identity: []string{"name", "number", "setCode", "variant", "language"},
		Minted: func(card validate.Card) string {
			return "minted:" + card.SetCode + "|" + card.Number
		},
		Prepare: func(cards []validate.Card) {
			for _, card := range cards {
				if card.TcgPlayerID == 0 {
					continue
				}
				if fabID := card.Link("fabId"); fabID != "" {
					pricedFabIDs[fabID] = card.TcgPlayerID
				}
				pricedCards[cardKey(card)] = card.TcgPlayerID
			}
		},
		Check: func(card validate.Card) error {
			if card.TcgPlayerID != 0 {
				return nil
			}
			if priced, sold := pricedFabIDs[card.Link("fabId")]; sold {
				return fmt.Errorf("minted %s is %s a second time: product %d already sells it",
					card.ID, card.Link("fabId"), priced)
			}
			if priced, sold := pricedCards[cardKey(card)]; sold {
				return fmt.Errorf("minted %s is %q at %s a second time: product %d already sells it",
					card.ID, card.Name, card.Number, priced)
			}
			return nil
		},
	}
}

// checkFabFinishNames refuses a translation table naming a printing the
// catalog does not. fabFinish crosses upstream's edition and foiling codes
// onto TCGplayer's printing names - nothing but knowledge says "N|S" means
// Normal, so the names cannot be derived - and a name the catalog has since
// renamed would mint entries under a printing nobody sells.
func checkFabFinishNames(c *tcgplayer.CatalogDump) {
	listed := map[string]bool{}
	for _, printing := range c.Printings {
		listed[printing.Name] = true
	}
	for code, name := range fabFinish {
		if !listed[name] {
			log.Fatalf("fabFinish maps %q to printing %q, which the catalog does not list", code, name)
		}
	}
}

// pitchColors are the colours a pitch value names. The card prints the
// value and everyone says the colour, so a query carries "Red" where the
// catalog carries "1".
var pitchColors = map[string]string{"1": "Red", "2": "Yellow", "3": "Blue"}

// pitchInName is the pitch colour a product's name carries, which is the
// game's own way of naming a card: "Snatch (Red)" is a different card from
// "Snatch (Blue)".
var pitchInName = regexp.MustCompile(`\((Red|Yellow|Blue)\)`)

// pitchColor is the colour a product pitches for, empty where it pitches for
// nothing - a hero, an equipment, a token, all of which the catalog writes as
// "0" or "-" - or where the value is not one the game has.
//
// A double-faced card writes the front's value and a bare "//" for the back,
// which pitches for nothing, so the leading value is the card's.
func pitchColor(product tcgplayer.Product) string {
	value, _, _ := strings.Cut(product.Extended("Pitch Value"), "/")
	return pitchColors[strings.TrimSpace(value)]
}

// numberish is a qualifier that is a collector number rather than a promotion:
// the card's own ("Spider's Bite" DYN115 carries "115"), a sibling's
// ("TNP020" beside TNP019), or the bare letter a lettered printing is told
// apart by. A number is what the number field says.
var numberish = regexp.MustCompile(`^[a-z]{0,4}[0-9]{1,4}(-[a-z])?$|^[a-z]$`)

// says reports whether a field's own slug holds a label's, which is how a
// qualifier naming part of what the field already says is recognised: the
// finish "Cold Foil" says the label "Cold".
//
// A label of one or two letters is never read this way. "coldfoil" holds a
// "c" and "fab470" holds an "a", and reading those as the field speaking
// deleted the artwork letter that was the only thing telling three
// printings of Lightning Flow apart - and deleted it from some of them and
// not others, depending on which letters their number happened to contain.
func says(field, label string) bool {
	return field != "" && len(label) > 2 && strings.Contains(field, label)
}

// artworkLetter matches a label that is one letter: which drawing of the
// number this printing carries, where the catalog files several.
var artworkLetter = regexp.MustCompile(`^[A-Za-z]$`)

// productFix is what a catalogFixes row corrects: the product's whole name,
// its collector number, or both.
type productFix struct {
	name   string
	number string
}

// catalogFixes correct the products the catalog names or numbers wrong, keyed
// by product id. Each is the catalog contradicting the card and the other
// sources: Tiara of Suspense is SUP272 on the card, at CardTrader and in
// the-fab-cube, where the catalog files it at Snag's SUP271. A row counts as
// used only while the catalog still disagrees, so the hand table report names
// the ones TCGplayer has fixed.
var catalogFixes = handtable.New("catalogFixes", map[int]productFix{
	242132: {name: "Levia, Shadowborn Abomination - HER040"},
	273924: {name: "Release the Tension (Yellow)"},
	584674: {name: "Brush of Heavenly Rites - JDG030"},
	584747: {name: "Four Finger Gloves - LGS322"},
	614302: {name: "Arakni, 5L!p3d 7hRu 7h3 cR4X (Marvel)"},
	615757: {name: "Arakni, 5L!p3d 7hRu 7h3 cR4X (Extended Art)"},
	617199: {name: "Arakni, 5L!p3d 7hRu 7h3 cR4X - HER131"},
	618317: {number: "LGS391"},
	646832: {number: "BDD005"},
	647331: {number: "MPG008"},
	647334: {number: "MPG012"},
	653828: {number: "APS029"},
	654089: {number: "SUP272"},
	654090: {number: "SUP273"},
	654091: {number: "SUP274"},
	654092: {number: "SUP275"},
	657794: {number: "LGS423"},
	690687: {number: "LGS446"},
	700890: {number: "JDG082"},
	701474: {number: "JDG070"},
	702037: {number: "ZEN029"},
	735277: {name: "Take Aim (Red) (Marvel) - TNP049", number: "TNP049"},
	735278: {name: "Take Aim (Yellow) (Marvel) - TNP050", number: "TNP050"},
	735279: {name: "Take Aim (Blue) (Marvel) - TNP051", number: "TNP051"},
})

// datasetFixes correct the product the-fab-cube links a printing to, keyed by
// the printing's id and that product. Each pair is one card's yellow and blue
// linked the wrong way round, against the pictures TCGplayer sells them under.
var datasetFixes = handtable.New("datasetFixes", map[string]string{
	"SEA142 633284": "633285",
	"SEA143 633285": "633284",
	"OMN173 695227": "695228",
	"OMN174 695228": "695227",
})

// fixProduct applies a product's catalogFixes row, if it still changes
// anything.
func fixProduct(p tcgplayer.Product, num string) (tcgplayer.Product, string) {
	fix, found := catalogFixes.Rows()[p.ProductID]
	if !found {
		return p, num
	}
	name := cmp.Or(fix.name, p.Name)
	number := cmp.Or(fix.number, num)
	if name == p.Name && number == num {
		return p, num
	}
	catalogFixes.Use(p.ProductID)
	p.Name = name
	return p, number
}

// promoTypeNames folds the spellings the catalog writes one promotion under.
// Three ways of saying a Japanese alternate art is one promotion, and a query
// naming it should not have to guess which the product name used.
var promoTypeNames = handtable.New("promoTypeNames", map[string]string{
	"japanese alternate artwork": "japanese alternate art",
	"japanese alternative art":   "japanese alternate art",
	"jpn exclusive":              "japanese exclusive",
	"cc label":                   "cc tag",
})

// subjects are what a printing shows rather than what promoted it: which
// pitch value it is, which hero's deck it came in, which element it depicts,
// and which piece of a puzzle it is. They read like promotions in a product
// name and are none.
//
// A subject is kept where dropping it would leave two printings identical -
// Runechant is ROS162 as Earth and as Lightning, Seismic Surge is MPG112 as
// Crystal, Forest and Lava - because what tells one printing from another is
// exactly what a promo type is for. foldPromoTypes puts those back.
var subjects = handtable.New("subjects", map[string]bool{
	// Which piece of a puzzle this one is; the number already says.
	"top left": true, "top center": true, "top right": true,
	"middle left": true, "middle center": true, "middle right": true,
	"bottom left": true, "bottom center": true, "bottom right": true,
	"left": true, "center": true, "right": true,
	// A pitch colour: the card's own is published as its colour and the
	// tag repeating it is dropped above, and another card's - "Yellow
	// FAB385" on the card numbered FAB384, saying where that version is
	// filed - promoted nothing.
	"red": true, "yellow": true, "blue": true, "purple": true,
	// Whose deck it came in.
	"dorinthea": true, "rhinar": true,
	// What it depicts.
	"earth": true, "forest": true, "lava": true, "lightning": true,
	"crystal": true, "maori": true,
})

// foldPromoTypes reduces every card's promo types to the promotions they
// name, and spells each as its slug. It runs once the cards are built because
// the last of it - putting back a subject that is the only thing telling two
// printings apart - is not something one card can see.
func foldPromoTypes(cards []*emit.Card) (int, int) {
	type held struct {
		item    *emit.Card
		kept    []string
		dropped []string
		marks   []string
	}
	var rows []held
	var dropped int
	for _, item := range cards {
		var row held
		row.item = item
		finish := emit.PromoSlug(item.Finish)
		number := emit.PromoSlug(item.Number)
		color := emit.PromoSlug(item.Pitch)
		rarity := emit.PromoSlug(item.Rarity)
		for _, tag := range item.PromoTypes {
			if name, found := promoTypeNames.Get(tag); found {
				tag = name
			}
			slug := emit.PromoSlug(tag)
			switch {
			case slug == "":
			// A qualifier repeating the number, or naming the finish the
			// card already carries, says nothing the card has not said.
			case slug == number || says(number, slug):
				dropped++
			case slug == finish || says(finish, slug):
				dropped++
			// The pitch is the card's own, published as such, and a
			// product name repeating it names no promotion.
			case color != "" && slug == color:
				dropped++
			// Nor does one repeating the rarity. The catalog writes
			// "Marvel" in the product name of the printings it also files
			// at rarity Marvel, and as a tag that declares a printing
			// promotional for being the rarity it is.
			case rarity != "" && slug == rarity:
				dropped++
			// An artwork letter is which copy of the number this is, and
			// nothing promoted a card for being the second drawing of it.
			// Deleting it outright left three printings of Lightning Flow
			// at OMN203 told apart by nothing at all, so it is published
			// as the mark it is.
			//
			// Only a letter. The rest of what numberish matches carries
			// digits, and a label carrying digits is a number - often
			// another printing's, which the catalog writes beside a pitch
			// value to say where that version is filed. Marking a printing
			// with a number that is not its own says the wrong thing.
			case artworkLetter.MatchString(tag):
				row.marks = append(row.marks, strings.ToLower(tag))
			case numberish.MatchString(tag):
				dropped++
			case subjects.Has(tag):
				row.dropped = append(row.dropped, slug)
			case !slices.Contains(row.kept, slug):
				row.kept = append(row.kept, slug)
			}
		}
		rows = append(rows, row)
	}

	// A subject goes back where the printings it was dropped from are no
	// longer told apart by anything else.
	identity := func(r held) string {
		return fmt.Sprint(r.item.Name, "|", r.item.Number, "|", r.item.SetCode,
			"|", r.item.Rarity, "|", r.item.Finish, "|", r.kept)
	}
	shared := map[string]int{}
	for _, r := range rows {
		shared[identity(r)]++
	}
	tokens := map[string]bool{}
	for _, r := range rows {
		kept := r.kept
		if shared[identity(r)] > 1 {
			kept = append(slices.Clone(kept), r.dropped...)
		} else {
			dropped += len(r.dropped)
		}
		if len(r.marks) > 0 {
			r.item.Watermark = strings.Join(r.marks, " ")
		}
		slices.Sort(kept)
		for _, slug := range kept {
			tokens[slug] = true
		}
		r.item.PromoTypes = kept
	}
	return dropped, len(tokens)
}
