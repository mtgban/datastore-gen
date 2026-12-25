// Command onepiece builds the One Piece datastore file consumed by
// go-mtgban's matcher/onepiece loader, from the TCGplayer catalog dump
// for category 68 and the punk-records mirror of Bandai's official card
// list.
//
// The Bandai printing id is annotated where Bandai's own pack says which
// printing a product is. Every printing in the list carries the pack it
// was handed out in, and packs.json labels that pack with the set code the
// catalog files the product under, so a product and an id are the same
// printing only where the product's group and the id's pack are one set:
// the plain product of the number's own set is the bare id, a Reprint
// product is an _rN id and any other variant a _pN, and one product
// against one id of a kind in one pack is that id. A number sold as one
// product in a group whose pack holds one id for it is that id whatever
// its kind: the starter decks sell a reprint under the card's plain name.
//
// Counting the two sources' printings and handing ids out by position
// instead would name products with an id from another pack, and the clean
// image each carries, keyed by that id, would be of the wrong card.
//
// What pack agreement cannot settle is left unnamed rather than ordered.
// Two products against two ids of a kind in one pack - a set's Alternate
// Art beside its Manga art - are told apart by nothing either source
// writes down. And the promotional printings stay unnamed as they always
// were: the list files every promo of every card in one of two unlabelled
// packs, while the catalog names the event each was handed out at - Judge
// Pack Vol. 3, Online Regional 2023, eighty of them - and no field on
// either side joins the two. They, the DON!! cards the game never numbers,
// and the printings sold in no English sku carry no Bandai id, and this
// source cannot supply one.
//
// Identity is the catalog's, one entry per English product and sku
// printing: TCGplayer prices Normal and Foil as separate sku printings of
// one product, so each printing is its own entry with its own id, priced
// by construction — the single-entry-per-product shape this datastore used
// to publish folded both price points onto one id where a product carries
// both. The id's finish suffix derives from the printing name alone, never
// from which sibling printings exist, so an id cannot churn when TCGplayer
// later adds a printing to a product. The recon census measured only 82%
// of collector numbers aligning between the two sources by count alone —
// Bandai's _pN ordinals are annotation here, attached where the alignment
// is unambiguous, never identity.
//
// The name parentheticals TCGplayer decorates products with fall into three
// kinds: one the official list writes in the card's own name is part of the
// name (the "(Bentham)" epithets); a number disambiguator ("(003)",
// "(OP01-003)") is dropped; whatever remains is the variant label
// ("Alternate Art", "Manga", "SP", event names) the matcher narrows on.
//
// Every product the catalog types as a card becomes an entry, and validate
// refuses a build that left one out: a shape nobody has seen yet stops the
// publish instead of vanishing from the datastore. The Japanese-version
// promos TCGplayer sells are products like any other, so they are carried
// with the language their name calls them out as — the category prices
// them through English skus, so the name is the only source there is — and
// the matcher drops a non-English candidate from a query that named no
// language, leaving English matching exactly as it was.
//
// A card the game gives no collector number publishes none, and its id is
// the bare product id: the DON!! cards, which neither the catalog nor
// Bandai's own card list numbers, and the promo Leaders handed out in
// sealed-battle packs. Identity falls to the set and the variant label,
// which the catalog spells out per product and no two of them share.
//
// The official card list also holds printings whose collector number the
// catalog has no product for. Nothing is minted for them: the list says which
// set such a card belongs to only through the pack it was handed out in, and
// the promotional packs name none. The build logs how many there are and the
// first of them; one promo, P-162, was the whole of it on 2026-12-25.
//
// Sets are the catalog groups. Abbreviations repeat across groups, so codes
// are claimed in group-id order: the first group to claim an abbreviation
// keeps it bare, a later one carries its own group id as a suffix, and a
// blank abbreviation is minted from the group id. A set code so decided
// depends on the groups that came before it and never on the ones that come
// after, so an existing set keeps its code the day TCGplayer files a new
// group under an abbreviation it already uses, and the build refuses to
// publish unless it emitted one set per group.
//
// Sealed products are everything the catalog files outside the singles
// type, same as the other games: by exclusion, so a product type TCGplayer
// adds later lands on the sealed side where it is noticed.
package main

import (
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
	"strings"

	"github.com/mtgban/datastore-gen/internal/build"
	"github.com/mtgban/datastore-gen/internal/emit"
	"github.com/mtgban/datastore-gen/internal/handtable"
	"github.com/mtgban/datastore-gen/internal/validate"
	"github.com/mtgban/go-cardmarket"
	"github.com/mtgban/go-tcgplayer"
)

const (
	onepieceCategory = 68

	punkCardsURL = "https://raw.githubusercontent.com/buhbbl/punk-records/main/english/index/cards_by_id.json"
	punkPacksURL = "https://raw.githubusercontent.com/buhbbl/punk-records/main/english/packs.json"
)

// tcgSingles are the product types single cards are filed under, as the
// catalog names them for this game; everything else is sealed by exclusion.
var tcgSingles = tcgplayer.SinglesProductTypes(onepieceCategory)

// punkCard is the slice of a punk-records printing this build reads: the
// _pN-suffixed card id is Bandai's own printing identity, mirrored from
// the official card list.
type punkCard struct {
	CardID string `json:"card_id"`
	Name   string `json:"name"`
	ImgURL string `json:"img_url"`
	Rarity string `json:"rarity"`

	// PackID is the Bandai product the printing was handed out in, which
	// is what pins a variant to a set without guessing at its ordinal.
	PackID string `json:"pack_id"`
}

// punkPack is the slice of a punk-records pack this build reads: the set
// code Bandai labels the product with, where it labels one at all. The two
// promo packs carry none, which is exactly why the promotional printings
// cannot be told apart from this source.
type punkPack struct {
	TitleParts struct {
		Label string `json:"label"`
	} `json:"title_parts"`
}

// cardImage picks the card's image. Every official image of the game -
// Bandai's own card list and TCGplayer's copy of it alike - wears a giant
// SAMPLE watermark, and the community onepiece.gg mirror keys its cleaned
// renditions by the same Bandai printing id the datastore aligns, so the
// clean image is derivable exactly where the printing identity is known:
// the aligned printings by their id, the base printings by their bare
// number. An unaligned variant keeps the watermarked catalog image, whose
// art is at least the right one, and so does every card with no number.
func cardImage(s single, bandaiID string) string {
	if bandaiID != "" {
		return "https://static.dotgg.gg/onepiece/card/" + bandaiID + ".webp"
	}
	if len(s.quals) == 0 && s.number != "" {
		return "https://static.dotgg.gg/onepiece/card/" + s.number + ".webp"
	}
	return emit.ImageURL(s.product.ImageURL)
}

var parenRe = regexp.MustCompile(`\s*\(([^)]+)\)`)

// bracketRe matches the bracketed tail this category writes a prize card's
// placement in.
var bracketRe = regexp.MustCompile(`\s*\[([^\]]+)\]`)
var bareNumRe = regexp.MustCompile(`^\d{3}$`)

// languageWords maps the word a product name calls a printing out with to
// the language the entry carries. The category prices every product through
// English skus, this one included, so the name is the only thing that says
// which printing of the game a product actually is. English is the game's
// own language, which an entry leaves out (SPECIFICATIONS §2).
var languageWords = map[string]string{
	"japanese": "Japanese",
}

// languageSaid matches the language a label names, on its own or in front
// of the word it qualifies: "Japanese Version 3rd Anniversary Set",
// "Japanese 1st Anniversary Set". nameLanguage publishes it, and a label
// that names it too says twice what one field says once.
var languageSaid = regexp.MustCompile(`(?i)\b(?:japanese|english)(?:\s+version)?\b`)

// seasonPrefixRe matches the season or championship a label opens with,
// which the catalog repeats in front of every pack that season handed out:
// "CS 2023 Celebration Pack", "CS 25-26 Event Pack", "Championship 2024 Top
// Player Pack". The season is one label and what it handed out is another,
// and saying them apart is what lets a celebration pack of one season read
// as the same kind of thing as another's.
var seasonPrefixRe = regexp.MustCompile(`(?i)^((?:(?:january|february|march|april|may|june|july|august|september|october|november|december)\s+)?(?:CS ?\d{4}|CS ?\d{2}-\d{2}|Championship ?\d{4}|Championship ?\d{2}-\d{2}|(?:19|20)\d{2}))\s+(\S.*)$`)

// wrappedRe matches a label the catalog wraps in dashes, which are how it
// sets an edition off rather than anything the label says: "Official
// Playmat -Limited Edition Vol. 3-" beside an unwrapped Vol.4 and Vol.5.
var wrappedRe = regexp.MustCompile(`^(.*?)\s*-(.+)-$`)

// spelledVolume writes the word the catalog abbreviates almost everywhere:
// one "Double Pack Set Volume 2" against ten "Vol." siblings.
var spelledVolume = strings.NewReplacer("Volume ", "Vol. ")

// spacedRe puts the space back where the catalog drops it. It writes the
// season both "CS 25-26" and "CS26-27", and the volume both "Vol. 3" and
// "Vol.4", so one family reads two ways for no reason either spelling
// gives.
var (
	spacedSeasonRe = regexp.MustCompile(`(?i)\bCS(\d)`)
	spacedVolumeRe = regexp.MustCompile(`(?i)\b(Vol\.)(\d)`)
)

// verSuffixRe matches a label saying it is a version of itself. "Event Pack
// Finalist Ver." is the pack "Event Pack" handed to a finalist, and the
// four letters on the end are all that kept the placing from being read as
// one. It is taken off the token and left on the variant, which is the
// wording a listing arrives in.
var verSuffixRe = regexp.MustCompile(`(?i)\s+ver\.?$`)

// foldQualKey is what two spellings of one label have in common: no case,
// no punctuation, and no plural on the end. One "s" is dropped rather than
// every trailing one, and only from a word long enough to still be a word
// without it. A label that is punctuation and nothing else keeps itself,
// so two of those are not read as one.
func foldQualKey(qual string) string {
	var key strings.Builder
	for _, r := range strings.ToLower(qual) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			key.WriteRune(r)
		}
	}
	out := key.String()
	if out == "" {
		return strings.ToLower(strings.TrimSpace(qual))
	}
	if len(out) > 3 && strings.HasSuffix(out, "s") {
		out = out[:len(out)-1]
	}
	return out
}

// donSubjects are what a DON!! card pictures. Every DON!! card is named
// "DON!! Card", so the label on one either says what is drawn on it or how
// it was made and handed out, and only the second kind is a promotion:
// "Gold" and "Silhouette" and "Double Pack Set Vol. 5" stay, and the
// character, the crew and the scene leave for the variant they already are.
//
// Named rather than read off the data, because nothing in the data tells a
// subject from a treatment. A label appearing only on DON!! cards is one or
// the other - that test takes "Double Pack Set Vol. 5" along with Luffy -
// and a label shared with a normal card is a treatment only by luck: "Gold"
// escapes it on the strength of one Buggy carrying it.
var donSubjects = handtable.New("donSubjects", map[string]bool{
	"2y":                        true,
	"ace":                       true,
	"ace, luffy, sabo":          true,
	"big mom":                   true,
	"blackbeard":                true,
	"blue":                      true,
	"bonney":                    true,
	"chopper":                   true,
	"dragon":                    true,
	"elbaph luffy":              true,
	"enel lightning":            true,
	"flame-flame fruit":         true,
	"gear 4 luffy":              true,
	"gear 5":                    true,
	"gear5 luffy":               true,
	"green":                     true,
	"green compass":             true,
	"gum-gum fruit":             true,
	"iceberg":                   true,
	"ivankov":                   true,
	"ivankov & sanji":           true,
	"katakuri":                  true,
	"luffy":                     true,
	"luffy and ace":             true,
	"luffy and loki":            true,
	"luffy vs. crocodile":       true,
	"mihawk & zoro":             true,
	"netflix tony tony.chopper": true,
	"oden":                      true,
	"op-op fruit":               true,
	"ope-ope fruit":             true,
	"orange":                    true,
	"pink":                      true,
	"pudding":                   true,
	"purple":                    true,
	"red":                       true,
	"reiju":                     true,
	"robin":                     true,
	"rocks":                     true,
	"rosinante":                 true,
	"sky island map":            true,
	"teach":                     true,
	"teal":                      true,
	"the four emperors":         true,
	"trafalgar law, eustass kid and monkey.d.luffy": true,
	"vivi":         true,
	"whitebeard":   true,
	"world united": true,
	"yellow":       true,
	"young luffy":  true,
	"zoro":         true,
})

// donCardName is what every DON!! card is called, which is why the label
// on one has to say which it is.
const donCardName = "DON!! Card"

// placings are how a prize card says where its holder finished. They are
// named rather than read off the labels already written, because any label
// can end in a word some other label is: "One Piece Film Red" ends in a
// "Red" this build writes elsewhere, and cutting there would make a movie
// into a colour.
var placings = map[string]bool{
	"winner": true, "finalist": true, "participant": true,
	"1st place": true, "2nd place": true, "3rd place": true,
	"4th place": true, "champion": true, "runner-up": true,
	// How far a regional's holder got, which the catalog writes on the end
	// like any other placing: "Regionals Season 2 Top 16".
	"top 4": true, "top 8": true, "top 16": true, "top 32": true,
	"top 64": true, "top 128": true,
}

// qualSpellings name a label the catalog spells two ways that fold to two
// keys, so nothing else here can pair them.
var qualSpellings = handtable.New("qualSpellings", map[string]string{
	"finals":        "World Final",
	"serial number": "Serial Numbered",
	// A treatment named with and without the surface it is on, and a pack
	// named with and without its plural.
	"textured":           "Textured Foil",
	"top players pack":   "Top Player Pack",
	"psa magazine promo": "PSA Magazine",
	// "Promo Reprint" on a promo reprinted into a starter deck. The
	// reprinting is the label; that it was a promo is what the set it came
	// from says.
	"promo reprint": "Reprint",
})

// qualSplits name a label the catalog wrote as one and every other card
// writes as two. A dash is not enough on its own to say so: this category
// hangs deck ranges off one - "Beginners Deck Party [ST-23] - [ST-28]",
// "ST15 - ST20 Release Event Pack" - and cutting there would halve a range.
var qualSplits = handtable.New("qualSplits", map[string][]string{
	"leader pack - live action":                  {"Leader Pack", "Live Action"},
	"pre-errata demo deck":                       {"Pre-Errata", "Demo Deck"},
	"3rd anniversary tournament 3 brothers pack": {"3rd Anniversary Tournament", "3 Brothers Pack"},
})

// cutPlacing splits a label that ends in one, longest tail first so "2nd
// Place" is taken whole rather than "Place" alone.
func cutPlacing(qual string) (string, string, bool) {
	fields := strings.Fields(qual)
	for i := 1; i < len(fields); i++ {
		head := strings.Join(fields[:i], " ")
		tail := strings.Join(fields[i:], " ")
		if placings[strings.ToLower(tail)] {
			return head, tail, true
		}
	}
	return qual, "", false
}

// leadPlacing matches a label opening with a numbered placing: "3rd Place
// Trophy Card". A placing in words is left alone there, being the pack's own
// name: "Winner Pack", "Finalist Card Set".
var leadPlacing = regexp.MustCompile(`(?i)^([0-9](?:st|nd|rd|th) place|top [0-9]+)\s+(\S.*)$`)

// splitQuals cuts a product's labels where the catalog wrote two as one,
// keeping their words in its order.
//
// A season in front of what it handed out is two: the catalog repeats the
// season on every pack of it, and apart, a celebration pack of one season
// reads as the same kind of thing as another's. A placing on either end is
// two as well: "Online Regional 2023 Winner" is what the catalog brackets
// elsewhere as "Online Regional 2023" and "Winner".
func splitQuals(quals []string) (out []string, seasons, placed int) {
	var parts []string
	for _, q := range quals {
		if hand, found := qualSplits.Get(strings.ToLower(q)); found {
			parts = append(parts, hand...)
			continue
		}
		if m := seasonPrefixRe.FindStringSubmatch(q); m != nil {
			parts = append(parts, strings.TrimSpace(m[1]), strings.TrimSpace(m[2]))
			seasons++
			continue
		}
		parts = append(parts, q)
	}
	for _, q := range parts {
		if m := leadPlacing.FindStringSubmatch(q); m != nil {
			out = append(out, m[1], m[2])
			placed++
			continue
		}
		if head, tail, split := cutPlacing(q); split {
			out = append(out, head, tail)
			placed++
			continue
		}
		out = append(out, q)
	}
	return out, seasons, placed
}

// respellQual writes a label the one way this datastore spells it, where
// the catalog spells it several.
func respellQual(qual string) string {
	qual = spelledVolume.Replace(strings.TrimSpace(qual))
	qual = spacedSeasonRe.ReplaceAllString(qual, "CS $1")
	qual = spacedVolumeRe.ReplaceAllString(qual, "$1 $2")
	if m := wrappedRe.FindStringSubmatch(qual); m != nil {
		qual = strings.TrimSpace(m[1] + " " + m[2])
	}
	return strings.Join(strings.Fields(qual), " ")
}

var (
	// When a promotion ran, in the four ways this catalog writes it: a
	// year, a season across two of them, a month beside a year, and a
	// quarter.
	runYear    = regexp.MustCompile(`\b(?:19|20)[0-9]{2}\b`)
	runSeason  = regexp.MustCompile(`\b[0-9]{2}\s*-\s*[0-9]{2}\b`)
	runMonth   = regexp.MustCompile(`(?i)\b(january|february|march|april|may|june|july|august|september|october|november|december)\b`)
	runQuarter = regexp.MustCompile(`(?i)\b[a-z]{3}\.?\s*-\s*[a-z]{3}\.?\b`)
	// Which instalment of a promotion this is, in the four ways this
	// catalog writes it: a volume, a numbered season, an ordinal in front
	// of what it counts, and a bare number on the end. "Championship 2024
	// Finalist Card Set Vol. 2" and "CS 25-26 Finalist Card Set 1" are the
	// same card set counted two ways.
	runVolume   = regexp.MustCompile(`(?i)\s*\bvol\.?\s*([0-9]{1,2})\b`)
	runSeasonNo = regexp.MustCompile(`(?i)\bseason\s*([0-9]{1,2})\b`)
	runOrdinal  = regexp.MustCompile(`(?i)\b([0-9]{1,2}(?:st|nd|rd|th))\b`)
	runTrailNo  = regexp.MustCompile(`\s+([0-9]{1,2})$`)
	// The set a release event released, which the entry's own set code
	// already says: "OP10 Release Event", "OP-03 Pre-Release Tournament",
	// "ST15 - ST20 Release Event Pack".
	runSetCode = regexp.MustCompile(`(?i)\b(?:op|st|eb|prb)-?[0-9]{1,2}\b(?:\s*-\s*(?:op|st|eb|prb)-?[0-9]{1,2}\b)?`)
)

// promoWhen takes a label apart into the two things below it: what is left
// once the date and the count of which running this is are gone, which is
// the promotion's own name, and the label with only the date gone, which is
// what the mark is measured against.
//
// "Tournament Pack 2025 Vol. 3" and "Tournament Pack Vol. 7" are one
// promotion run eleven times and written eleven ways.
func promoWhen(label string) (rest, dated, year, month string) {
	dated = label
	if m := runMonth.FindString(dated); m != "" && runYear.MatchString(dated) {
		month, dated = strings.ToLower(m), strings.Replace(dated, m, " ", 1)
	}
	if m := runQuarter.FindString(dated); m != "" && runYear.MatchString(dated) {
		dated = strings.Replace(dated, m, " ", 1)
	}
	if m := runYear.FindString(dated); m != "" {
		year, dated = m, strings.Replace(dated, m, " ", 1)
	}
	dated = strings.Join(strings.Fields(dated), " ")
	rest = dated
	for _, counted := range []*regexp.Regexp{runSeason, runVolume, runSeasonNo, runOrdinal} {
		rest = counted.ReplaceAllString(rest, " ")
	}
	rest = strings.Join(strings.Fields(rest), " ")
	rest = strings.TrimSpace(runTrailNo.ReplaceAllString(rest, ""))
	return strings.Join(strings.Fields(rest), " "), dated, year, month
}

// markLeft is what a label said that its promo types did not take, in the
// label's own words and order: the counts promoWhen cut out of it to leave
// rest, and the issue standing before or after the types in rest.
//
// "Premium Card Collection -Best Selection Vol. 1-" is a token naming the
// collection and a mark saying which issue, and a listing naming the issue
// is naming that printing and no other.
func markLeft(dated, rest, before, after string) string {
	words := strings.Fields(rest)
	first := len(strings.Fields(before))
	last := len(words) - len(strings.Fields(after))
	var kept []string
	var at int
	for _, word := range strings.Fields(dated) {
		if at < len(words) && word == words[at] {
			at++
			if at > first && at <= last {
				continue
			}
		}
		kept = append(kept, word)
	}
	// The dash that joined the issue to its collection goes with it.
	return strings.Trim(strings.Join(kept, " "), " -")
}

// promoReleaseDate is the date a year states, published only where the set
// does not already state it. "One Piece Promotion Cards" is one set holding
// everything handed out since 2022 and the shelf is dated 2022-09-30, so the
// year a label states is the only date most of these printings have.
func promoReleaseDate(year, month, setDate string) string {
	if year == "" {
		return ""
	}
	if len(setDate) >= 4 && setDate[:4] == year && month == "" {
		return ""
	}
	at := emit.Month(month)
	if at == 0 {
		at = 1
	}
	return fmt.Sprintf("%s-%02d-01", year, at)
}

// stated is the year and month a printing's label stated, kept by noteWhen
// until the sets are known.
type stated struct{ year, month string }

// datePrintings turns the year a label stated into the date it is, where the
// set does not already state it. See promoReleaseDate.
func datePrintings(cards []*emit.Card, sets map[string]*emit.Set, statedOn map[*emit.Card]stated) int {
	var dated int
	for _, item := range cards {
		when := statedOn[item]
		setDate := ""
		if held, ok := sets[item.SetCode]; ok {
			setDate = held.ReleaseDate
		}
		if date := promoReleaseDate(when.year, when.month, setDate); date != "" {
			item.OriginalReleaseDate = date
			dated++
		}
	}
	return dated
}

// tidyLabel drops what a strip leaves behind: the brackets that held a set
// code, and the dash between two of them. "Beginners Deck Party [ST-23] -
// [ST-28] Participation Pack" comes out of the set-code strip as "Beginners
// Deck Party [] - [] Participation Pack", and a name is not punctuation.
func tidyLabel(label string) string {
	var kept []string
	for _, field := range strings.Fields(label) {
		if emit.PromoSlug(field) == "" {
			continue
		}
		kept = append(kept, field)
	}
	return strings.Join(kept, " ")
}

// epithetKey is a name or a qualifier reduced to what the catalog and the
// list can be compared by: the list writes "Mr.2.Bon.Kurei(Bentham)" with
// no space before the bracket and dots for the spaces.
func epithetKey(s string) string {
	return epithetSpacing.Replace(strings.ToLower(s))
}

var epithetSpacing = strings.NewReplacer(" ", "", ".", "")

// packSeam is a label naming an occasion and the pack or set it handed out:
// "Store Championship Participation Pack" is a store championship and a
// participation pack, "Offline Regional Finalist Card Set" an offline
// regional and a finalist card set, and a query naming either should reach
// the printing. Cut at the seam, the two are two tokens.
var packSeam = regexp.MustCompile(`^(.+?)\s+((?:participation|participant|winner|campaign|celebration|event|finalist|champion|top players?) (?:pack|card set|card)|trophy card|textured chase promo|chase promo|textured foil)$`)

// releaseEvent is the one occasion whose name ends in a word the seam
// reads as a pack's: "Release Event Pack" is the release event's event
// pack, not a release's event pack.
const releaseEvent = "release event"

// shelfHeads are the collections issued several times, whose label names
// the collection and then the issue: "Premium Card Collection Best Selection
// Vol. 1" and "Premium Card Collection Live Action Edition" are one
// collection, and which issue it was is the mark's to say, like any other
// instalment.
var shelfHeads = handtable.NewList("shelfHeads",
	"premium card collection", "official playmat", "sound loader",
	"special goods set", "illustration box", "tin pack set",
)

// shelfTails are the products a label names after what it collects: "Seven
// Warlords of the Sea Binder Set" is the binder set, and the crew is the
// issue.
var shelfTails = handtable.NewList("shelfTails", "binder set")

// gameName is the game's own name in front of a shelf, which every card of
// the game could wear.
const gameName = "one piece card game "

// setNameHeads are the sets' names, lower-cased and longest first, for the
// same stripping the codes get: "Starter Deck 11: Uta Deck Battle" is a deck
// battle, and the deck is the card's own set. Filled in main once the sets
// are known, each name held as the slug cutSlug reads.
var setNameHeads []string

// cutSlug reads a set's name, already slugged, off the front of a label by
// its letters and digits alone, ending on a word: a label keeps the wording
// the set had when it was printed ("Starter Deck 11: Uta Deck Battle") after
// TCGplayer renames the set ("ST-11: Starter Deck 11 Uta", 40 groups on
// 2026-09-29).
func cutSlug(label, want string) (rest string, opens bool) {
	if want == "" {
		return "", false
	}
	matched := 0
	for i, r := range label {
		if matched == len(want) {
			if r != ' ' {
				return "", false
			}
			return strings.TrimSpace(label[i:]), true
		}
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			continue
		}
		if byte(r) != want[matched] {
			return "", false
		}
		matched++
	}
	return "", matched == len(want)
}

// splitLabel cuts a label at its seam: the promotions it names, and the
// words before and after them that say which issue it names them for. A long
// name that names one thing stays one token.
func splitLabel(label string) (stems []string, before, after string) {
	for _, name := range setNameHeads {
		// A label that is a set's name and nothing else says which
		// product reprinted the card - "Ultra Deck: The Three Captains" on
		// a Romance Dawn card - which is which copy of the number this is,
		// a mark, and promoted nothing.
		rest, opens := cutSlug(label, name)
		if !opens {
			continue
		}
		if rest == "" {
			return nil, label, ""
		}
		before, label = strings.TrimSuffix(label, rest), rest
		break
	}
	if rest := strings.TrimPrefix(label, releaseEvent+" "); rest != label && rest != "" {
		if rest == "pack" {
			rest = "event pack"
		}
		return []string{releaseEvent, rest}, before, ""
	}
	for _, shelf := range shelfHeads.Items() {
		if rest, ok := strings.CutPrefix(label, shelf); ok && strings.HasPrefix(rest, " ") {
			shelfHeads.Use(shelf)
			return []string{shelf}, before, rest[1:]
		}
	}
	for _, shelf := range shelfTails.Items() {
		if strings.HasSuffix(label, " "+shelf) {
			shelfTails.Use(shelf)
			return []string{shelf}, before + strings.TrimSuffix(label, shelf), ""
		}
	}
	if m := packSeam.FindStringSubmatch(label); m != nil {
		return []string{m[1], m[2]}, before, ""
	}
	return []string{label}, before, ""
}

// noteWhen keeps what promoTypesOf took off the labels, for datePrintings
// to turn into a date once the sets are known, and writes the mark straight
// out. An instalment and a deck are both marks - which running of a
// promotion, which deck of a set - and no printing carries two, so one
// field holds whichever it has.
func noteWhen(entry *emit.Card, statedOn map[*emit.Card]stated, year, month, instalment, mark string) {
	if year != "" || month != "" {
		statedOn[entry] = stated{year, month}
	}
	var marks []string
	for _, held := range []string{mark, instalment} {
		if held != "" {
			marks = append(marks, held)
		}
	}
	if len(marks) > 0 {
		entry.Watermark = strings.Join(marks, " ")
	}
}

// promoSpellings write a promotion's name where the label the catalog hands
// over is not one: a plural of a name spelled singular everywhere else, a
// placing named as the act rather than the holder, the game's own name in
// front of its own product, and a "Promo" or a "Pack" the same promotion's
// other labels leave off. An abbreviation is not one of them - "CS" is
// what a listing says, and folding it left such a listing with one word of
// two to answer on. Only the
// token folds - the variant keeps the catalog's wording, because that is
// the wording a listing arrives in, and a printing whose variant no longer
// holds it comes back as the wrong printing or as none.
var promoSpellings = handtable.New("promoSpellings", map[string]string{
	"heroines battle pack":      "heroines battle",
	"offline regionals":         "offline regional",
	"one piece anniversary set": "anniversary set",
	"one piece film red promo":  "one piece film red",
	"participation":             "participant",
	"regionals":                 "regional",
})

// deckMark matches a label that is a deck and whose deck it is, which says
// which of a set's decks a copy came in rather than what promoted it.
var deckMark = regexp.MustCompile(`(?i)^([a-z][a-z.\-]*)\s+deck$`)

// demoDeck is the one label of that shape that names no character: the deck
// a store lends out, which is what its cards were handed out in.
const demoDeck = "demo deck"

// promoTypesOf folds a printing's labels to the spelling the matcher
// declares tags in. Every label this build keeps is one: the treatments
// ("Alternate Art", "Parallel", "Jolly Roger Foil"), the shelves a printing
// was handed out on ("Judge Pack Vol. 2", "Premium Card Collection -Best
// Selection Vol. 1-") and the placings ("Online Regional 2023 Winner").
// What is not one is already in the name, where the epithet election puts
// it - "Miss Doublefinger (Zala)" is the character, not a promotion.
//
// Beside the tags it returns what they do not say: the date the labels
// state, the instalment (the subject of a DON!! card, the running and the
// issue of a promotion) and the deck the copy came in.
func promoTypesOf(name string, quals []string, cardNames map[string]bool) (kept []string, year, month, instalment, mark string) {
	// The catalog labels are split before they reach here; the
	// hand-carried printings are not, and a label is a label either way.
	expanded := make([]string, 0, len(quals))
	for _, qual := range quals {
		if parts, hand := qualSplits.Get(strings.ToLower(qual)); hand {
			expanded = append(expanded, parts...)
			continue
		}
		expanded = append(expanded, qual)
	}
	out := make([]string, 0, len(expanded))
	var subjects, instalments []string
	for _, qual := range expanded {
		// Every DON!! card is named "DON!! Card", so the character on one
		// is what tells it from the others - Chopper, Crocodile, Yamato,
		// forty-five of them over 150 printings, every one also the name of
		// a card this datastore carries. Nothing promoted a DON!! card for
		// having Nami on it, so the character stays the variant it is.
		if name == donCardName && (cardNames[epithetKey(qual)] || donSubjects.Has(strings.ToLower(qual))) {
			// Published as the mark it is, and not held back for the
			// collision guard: every DON!! card is named "DON!! Card" with
			// no number, so the character is the only thing a listing can
			// name to tell one from another, and the ones that happened
			// not to collide said it nowhere at all.
			subjects = append(subjects, strings.ToLower(qual))
			continue
		}
		label := strings.ToLower(qual)
		// A placing is how far its holder got, and the numbers in "1st
		// Place" and "Top 16" are not the instalment numbers everything
		// below reads them as.
		if placings[label] {
			out = append(out, emit.PromoSlug(label))
			continue
		}
		// A deck is which copy this is, not what promoted it.
		if label != demoDeck && deckMark.MatchString(label) {
			if mark == "" {
				mark = label
			}
			continue
		}
		// A label saying it is a version of itself, and the placing that
		// hid behind it: "Event Pack Finalist Ver." is the pack "Event
		// Pack" handed to the finalist, and cutPlacing could not see the
		// finalist through the four letters after it.
		var placing string
		if stripped := verSuffixRe.ReplaceAllString(label, ""); stripped != label {
			label = stripped
			if head, tail, split := cutPlacing(label); split {
				label, placing = head, tail
			}
		}
		// The language, which nameLanguage publishes in a field of its own.
		if stripped := strings.Join(strings.Fields(languageSaid.ReplaceAllString(label, " ")), " "); stripped != label && stripped != "" {
			label = stripped
		}
		// The set a release event released, which the entry's own set code
		// already says, and the brackets that held it.
		if stripped := runSetCode.ReplaceAllString(label, " "); stripped != label {
			if tidied := tidyLabel(stripped); tidied != "" {
				label = tidied
			}
		}
		rest, dated, when, at := promoWhen(label)
		if when != "" && year == "" {
			year, month = when, at
		}
		if rest == "" {
			continue
		}
		rest, dated = strings.TrimPrefix(rest, gameName), strings.TrimPrefix(dated, gameName)
		stems, before, after := splitLabel(rest)
		// Everything the tokens did not take is the mark: the count of
		// which running this is, and the issue of a collection issued more
		// than once. Setting the second aside for the collision guard alone
		// published nothing for the printings that did not collide, so a
		// listing naming the issue had no issue to name.
		if of := markLeft(dated, rest, before, after); of != "" {
			instalments = append(instalments, of)
		}
		for _, stem := range stems {
			if spelled, named := promoSpellings.Get(stem); named {
				stem = spelled
			}
			if slug := emit.PromoSlug(stem); slug != "" && !slices.Contains(out, slug) {
				out = append(out, slug)
			}
		}
		if placing != "" {
			out = append(out, emit.PromoSlug(placing))
		}
	}
	return out, year, month, strings.Join(append(subjects, instalments...), " "), mark
}

// nameLanguage names the language a product's qualifiers call it out as,
// empty when they name none or the game's own.
func nameLanguage(quals []string) string {
	for _, qual := range quals {
		for _, word := range strings.Fields(strings.ToLower(qual)) {
			language, found := languageWords[word]
			if found {
				return language
			}
		}
	}
	return ""
}

// numberFor is the collector number a product is filed under: the catalog's
// own Number, and none where it files none (SPECIFICATIONS §2.2), as on the
// DON!! cards and the sealed-battle Leaders, which are carried on their
// product id alone (docs/onepiece-numberless-ids.md); or its numberFixes row
// while the catalog still disagrees with it.
func numberFor(product tcgplayer.Product) string {
	number := product.Extended("Number")
	fixed, found := numberFixes.Rows()[product.ProductID]
	if !found || fixed == number {
		return number
	}
	numberFixes.Use(product.ProductID)
	return fixed
}

// numberFixes correct a product the catalog files under another card's
// number, keyed by product id. A row counts as used only while the catalog
// still disagrees, so the hand table report names the ones TCGplayer fixed.
var numberFixes = handtable.New("numberFixes", map[int]string{
	// The CS 26-27 Sanji prize cards are EB02-054, cost 5 with Blocker, on
	// their own image and description and at Cardmarket and CardTrader;
	// the catalog files them at EB04-052, a cost 4 Sanji.
	710248: "EB02-054",
	710268: "EB02-054",
	710269: "EB02-054",
})

// single is one card product, its name split into the base name, the
// parenthetical qualifiers, and the collector number.
type single struct {
	product  tcgplayer.Product
	number   string
	baseName string
	quals    []string

	// language is what the product's own name calls the printing out as,
	// read before the election below moves a qualifier into the name.
	language string
}

// rawNames repair a product name the catalog wrote in a shape nothing can
// read, keyed by the product id it never reuses.
var rawNames = handtable.New("rawNames", map[int]string{
	// "Tony Tony.Chopper (0070) (Parallel)" is OP08-007: 788 products write
	// the number as three digits and this one writes four.
	558030: "Tony Tony.Chopper (007) (Parallel)",
	// "Monkey.D.Luffy - OP14-34" writes OP14-034 one digit short, so the
	// tail-strip below can't match it by text.
	671375: "Monkey.D.Luffy",
	// The Heroines Campaign Dash Pack's Vivi drops the "(Dash Pack)" both of
	// its packmates carry.
	675745: "Nefeltari Vivi - EB02-026 (Dash Pack)",
})

// stripNumberTail removes a decorative number tail from name: a run of
// spaces, a dash, an optional run of spaces, then num, wherever it sits.
// The catalog writes that tail as "-PRB02-004" and " -  P-088 (Reprint)"
// - no space, or a wider one, on either side of the dash - so the match
// tolerates any amount of either. At least one space must precede the
// dash, or a name's own hyphen ("Neo-Marine") would strip. The products
// behind it are in docs/onepiece-name-tail-strip.md.
func stripNumberTail(name, num string) string {
	idx := strings.LastIndex(name, num)
	if idx < 0 {
		return name
	}
	dash := idx
	for dash > 0 && name[dash-1] == ' ' {
		dash--
	}
	dash--
	if dash < 0 || name[dash] != '-' {
		return name
	}
	start := dash
	for start > 0 && name[start-1] == ' ' {
		start--
	}
	if start == dash {
		return name
	}
	return name[:start] + name[idx+len(num):]
}

func decompose(p tcgplayer.Product, num string) single {
	name := p.Name
	if repaired, hand := rawNames.Get(p.ProductID); hand {
		name = repaired
	}
	if num != "" {
		name = stripNumberTail(name, num)
	}
	// Two DON!! products join their label with " // " rather than the
	// parentheses every other label wears ("DON!! Card // Green Compass").
	name, joined, _ := strings.Cut(name, " // ")

	var quals []string
	name = parenRe.ReplaceAllStringFunc(name, func(m string) string {
		q := strings.TrimSpace(strings.Trim(strings.TrimSpace(m), "()"))
		if bareNumRe.MatchString(q) || (num != "" && strings.EqualFold(q, num)) {
			return ""
		}
		quals = append(quals, respellQual(q))
		return ""
	})
	// The bracketed tail is the placement a prize card was handed out for
	// - "[Winner]", "[Finalist]", "[Participant]" - and a placement is not
	// part of a card's name: the card is Trafalgar Law however the player
	// holding it finished. It is peeled after the parentheses so the label
	// reads the way the event's own does, the event and then the placing
	// ("Online Regional 2023 Finalist"), which is the shape the copies
	// already carrying their placement as a variant wear.
	name = bracketRe.ReplaceAllStringFunc(name, func(m string) string {
		q := strings.TrimSpace(strings.Trim(strings.TrimSpace(m), "[]"))
		if q == "" {
			return ""
		}
		quals = append(quals, respellQual(q))
		return ""
	})
	if joined != "" {
		quals = append(quals, respellQual(joined))
	}
	// A name never ends in the character that joined it to what has just
	// been peeled off. The catalog writes one that does - "Dracule Mihawk
	// - (CS 26-27 Regionals Season 1)" - and the dash outlived the
	// parenthesis it was holding on to.
	base := strings.Join(strings.Fields(name), " ")
	base = strings.TrimSpace(strings.TrimRight(base, " -,/&"))

	return single{
		product:  p,
		number:   num,
		baseName: base,
		quals:    quals,
		language: nameLanguage(quals),
	}
}

// handCarried is a printing CardTrader models and neither of this build's
// own sources does, which collectors and marketplaces treat as its own
// object. The catalog does not sell it, so it has no product id and no
// price on TCGplayer, and Bandai's list does not distinguish it either.
//
// Most are errata: an early print run whose rules text was corrected later.
// An errata is a correction to a card and not a new printing, so
// punk-records files OP01-049 once. The rest are the other ways a One Piece
// card is reprinted without becoming a new card - a Revision Pack reissue,
// which prints a foil card without its foil, and a reprint whose text boxes
// sit apart from the original's.
//
// It is therefore hand-carried, the way the release dates neither source
// can answer for are. The entry is the base printing's in every respect but
// three: the errata generation as its variant label, the Cardmarket product
// where there is one, and an id minted from CardTrader's blueprint, which
// is what names the printing. The collector number stays the card's own -
// CardTrader spells the generation into the number ("OP01-049α") and this
// datastore spells it into the variant, which is where a printing's
// distinctions live here.
//
// The list is read off CardTrader's own blueprints - every one whose
// version names an errata - and not off a hand-picked sample, because a
// sample of a shelf this irregular is how printings go missing: an earlier
// 25-row list of these held 21 of the 62 the corpus carries.
//
// Two kinds are left out. A blueprint with a TCGplayer id is a card the
// catalog already sells, so the entry built from that product names it and
// a second one here would be the same card twice - this is what the "1st
// Print Errata" printings are, and all 13 of them are the catalog's. A
// blueprint with no collector number is a sealed product, not a printing.
// The Revision Pack Usopp (266511) is carried all the same: its TCGplayer
// id is CardTrader's mistake, the Demo Deck card's product (602792). So is
// the pre-errata Crocodile (245295): its id, 288266, is the corrected card.
//
// ST01-001 is the other way round: TCGplayer pictures the first run, so the
// row carried here is the corrected one.
//
// The PRB01 "Reprint" rows with no blueprint are the regular prints of The
// Best that the catalog sells only the special arts of: 52 of the 104
// Cardmarket sells, each on Bandai's PRB-01 list, none with a blueprint of
// its own.
//
// The parent is the printing the blueprint's image shows, which the
// Cardmarket product it names agrees with. CardTrader's version wording
// does not: it says "Alternate Art" over OP01-070e's plain art, and nothing
// over the alternate arts of OP01-070ae, OP01-003 and OP01-025a. Nor does
// its number, which letters most alternate arts "a" but not OP01-003's.
type handCarried struct {
	// number is the card's collector number.
	number string
	// parent is the variant label of the printing this is an errata of,
	// empty for the plain one, and is what the entry reads its finish,
	// artwork and rarity from. CardTrader calls the alternate art
	// "Alternate Art" where this category's catalog calls it "Parallel",
	// and the printing wears its own artwork and finish, so an errata
	// filed against the base printing would carry the wrong picture.
	parent string
	// set is the set the printing is sold on, empty where that is the
	// parent printing's own. A reissue is the parent's card printed onto
	// another shelf: a Revision Pack card is an OP01 card sold in the
	// revision pack, and the catalog gives that pack a set of its own.
	// The parent is still read from the number's set, because that is
	// where the printing being reissued lives.
	set string
	// label names what this printing is, and joins the parent label to
	// make the variant a query carries: the pre-errata of a parallel
	// printing is a "Parallel Alpha Pre-Errata".
	label string
	// finish overrides the parent printing's, empty where it is the
	// parent's own. A Revision Pack reissue is the one thing here that is
	// not the parent in every physical respect: it prints a foil card
	// without the foil, which is the whole of what distinguishes it.
	finish string
	// cardmarket is the product Cardmarket sells it as, 0 where it sells
	// none: with no TCGplayer id, this is the only id it can be priced by.
	// It is matched off Cardmarket's pre-errata shelf by number and art, as
	// CardTrader's own link misses ten and names the regular Sanji (690809)
	// for OP01-013's. Where the shelf sells one of two runs, its picture
	// says which: Bepo, Officer Agents and OP01-002's plain Law are Alpha.
	cardmarket int
	// blueprint is CardTrader's own id for the printing, which the entry's
	// uuid is minted from so it cannot collide with a product id. It is 0
	// where CardTrader has no blueprint of its own for it, and the uuid is
	// then minted from the Cardmarket product, as mintFromCardmarket's are.
	// Such a row stays at 0 if CardTrader models the printing later: the
	// blueprint would move its uuid.
	blueprint int
}

var handCarriedPrintings = []handCarried{
	{"OP01-002", "", "", "Alpha Pre-Errata", "", 768136, 277476},
	{"OP01-002", "", "", "Beta Pre-Errata", "", 0, 277470},
	{"OP01-002", "Parallel", "", "Alpha Pre-Errata", "", 755413, 277478},
	{"OP01-002", "Parallel", "", "Beta Pre-Errata", "", 0, 277477},
	{"OP01-003", "", "", "Pre-Errata", "", 768137, 319049},
	{"OP01-003", "", "", "Pre-Errata Demo Deck", "", 873904, 374952},
	{"OP01-003", "Parallel", "", "Pre-Errata", "", 755414, 277276},
	{"OP01-004", "", "OP-RP", "", "Normal", 743063, 266511},
	{"OP01-005", "", "", "Pre-Errata", "", 768138, 409172},
	{"OP01-005", "", "OP-RP", "", "Normal", 719315, 260377},
	{"OP01-006", "", "", "Pre-Errata", "", 755415, 277513},
	{"OP01-013", "", "", "Pre-Errata", "", 0, 409174},
	{"OP01-013", "Parallel", "", "Pre-Errata", "", 858760, 409175},
	{"OP01-013", "", "OP-RP", "", "Normal", 719316, 260772},
	{"OP01-015", "", "", "Pre-Errata", "", 768141, 409171},
	{"OP01-016", "", "", "Alpha Pre-Errata", "", 768142, 277561},
	{"OP01-016", "Parallel", "", "Alpha Pre-Errata", "", 755416, 277442},
	{"OP01-016", "Parallel", "", "Beta Pre-Errata", "", 0, 277443},
	{"OP01-016", "", "OP-RP", "", "Normal", 719314, 260791},
	{"OP01-017", "", "", "Pre-Errata", "", 768143, 409173},
	{"OP01-020", "", "", "Pre-Errata", "", 768144, 409170},
	{"OP01-024", "", "PRB01", "Reprint", "", 818010, 0},
	{"OP01-025", "Parallel", "", "Pre-Errata", "", 865609, 366332},
	{"OP01-026", "", "", "Pre-Errata", "", 768145, 319050},
	{"OP01-028", "", "", "Pre-Errata", "", 768147, 409168},
	{"OP01-029", "", "PRB01", "Reprint", "", 818011, 0},
	{"OP01-030", "", "", "Pre-Errata", "", 768149, 409169},
	{"OP01-033", "", "PRB01", "Reprint", "", 818012, 0},
	{"OP01-040", "Parallel", "", "Pre-Errata", "", 768200, 319051},
	{"OP01-041", "", "PRB01", "Reprint", "", 799198, 310610},
	{"OP01-047", "", "", "Alpha Pre-Errata", "", 755417, 277454},
	{"OP01-047", "", "", "Beta Pre-Errata", "", 0, 277455},
	{"OP01-047", "Parallel", "", "Alpha Pre-Errata", "", 755418, 277403},
	{"OP01-047", "Parallel", "", "Beta Pre-Errata", "", 0, 277451},
	{"OP01-047", "", "PRB01", "Reprint", "", 799202, 0},
	{"OP01-049", "", "", "Alpha Pre-Errata", "", 768161, 277562},
	{"OP01-049", "", "", "Beta Pre-Errata", "", 0, 277563},
	{"OP01-051", "", "", "Pre-Errata", "", 768163, 244690},
	{"OP01-051", "Parallel", "", "Pre-Errata", "", 768164, 244691},
	{"OP01-051", "", "PRB01", "Reprint", "", 818013, 0},
	{"OP01-061", "", "", "Pre-Errata", "", 768170, 277515},
	{"OP01-061", "Parallel", "", "Pre-Errata", "", 755419, 277514},
	{"OP01-064", "", "", "Pre-Errata", "", 768172, 244443},
	{"OP01-064", "Box Topper", "", "Pre-Errata", "", 755420, 244685},
	{"OP01-069", "", "", "Pre-Errata", "", 768173, 244686},
	{"OP01-070", "", "", "Pre-Errata", "", 755421, 244687},
	{"OP01-070", "Parallel", "", "Pre-Errata", "", 755422, 244688},
	{"OP01-071", "", "", "Pre-Errata", "", 768174, 244689},
	{"OP01-087", "", "", "Alpha Pre-Errata", "", 768180, 277564},
	{"OP01-087", "", "", "Beta Pre-Errata", "", 0, 277565},
	{"OP01-093", "", "", "Pre-Errata", "", 768185, 277566},
	{"OP01-093", "Parallel", "", "Pre-Errata", "", 755423, 277545},
	{"OP01-096", "", "", "Pre-Errata", "", 768186, 277558},
	{"OP01-096", "Parallel", "", "Pre-Errata", "", 755424, 277557},
	{"OP01-097", "", "", "Pre-Errata", "", 768187, 277560},
	{"OP01-097", "Parallel", "", "Pre-Errata", "", 755425, 277559},
	{"OP01-112", "", "", "Pre-Errata", "", 768192, 255423},
	{"OP01-119", "", "", "Pre-Errata", "", 768197, 323775},
	{"OP02-002", "Alternate Art", "", "Pre-Errata", "", 867238, 0},
	{"OP02-015", "", "PRB01", "Reprint", "", 818014, 0},
	{"OP02-089", "", "PRB01", "Reprint", "", 818016, 0},
	{"OP02-117", "", "PRB01", "Reprint", "", 818018, 0},
	{"OP03-047", "", "", "Pre-Errata", "", 898777, 272148},
	{"OP03-054", "", "", "Pre-Errata", "", 0, 272147},
	{"OP03-055", "", "PRB01", "Reprint", "", 818020, 0},
	{"OP03-056", "", "PRB01", "Reprint", "", 818021, 0},
	{"OP03-057", "", "PRB01", "Reprint", "", 818022, 0},
	{"OP03-094", "", "PRB01", "Reprint", "", 818026, 0},
	{"OP03-121", "", "PRB01", "Reprint", "", 818029, 0},
	{"OP04-036", "", "PRB01", "Reprint", "", 818032, 0},
	{"OP04-056", "", "PRB01", "Reprint", "", 818033, 0},
	{"OP04-095", "", "PRB01", "Reprint", "", 818035, 0},
	{"OP05-032", "", "", "Pre-Errata", "", 0, 272131},
	{"OP05-057", "", "PRB01", "Reprint", "", 818038, 0},
	{"OP05-114", "", "PRB01", "Reprint", "", 818041, 0},
	{"OP05-115", "", "PRB01", "Reprint", "", 818042, 0},
	{"OP05-117", "", "PRB01", "Reprint", "", 818043, 0},
	{"OP06-003", "", "PRB01", "Reprint", "", 818044, 0},
	{"OP06-023", "", "PRB01", "Reprint", "", 799353, 310301},
	{"OP06-035", "", "PRB01", "Reprint", "", 818045, 0},
	{"OP06-036", "", "PRB01", "Reprint", "", 818046, 0},
	{"OP06-038", "", "PRB01", "Reprint", "", 818047, 0},
	{"OP06-056", "", "PRB01", "Reprint", "", 818048, 0},
	{"OP06-060", "", "PRB01", "Reprint", "", 818049, 0},
	{"OP06-064", "", "PRB01", "Reprint", "", 818051, 0},
	{"OP06-065", "", "PRB01", "Reprint", "", 818050, 0},
	{"OP06-066", "", "PRB01", "Reprint", "", 818052, 0},
	{"OP06-067", "", "PRB01", "Reprint", "", 818053, 0},
	{"OP06-068", "", "PRB01", "Reprint", "", 818054, 0},
	{"OP06-069", "", "PRB01", "Reprint", "", 818055, 0},
	{"OP06-079", "", "PRB01", "Reprint", "", 818056, 0},
	{"OP06-086", "", "PRB01", "Reprint", "", 818057, 0},
	{"OP06-091", "", "PRB01", "Reprint", "", 818058, 0},
	{"OP06-100", "", "PRB01", "Reprint", "", 818059, 0},
	{"OP06-106", "", "PRB01", "Reprint", "", 818060, 0},
	{"OP06-110", "", "PRB01", "Reprint", "", 818061, 0},
	{"OP06-114", "", "PRB01", "Reprint", "", 818062, 0},
	{"OP07-109", "", "", "Misprint", "", 867298, 389844},
	{"OP11-012", "", "LT01", "Luffy Deck", "", 852813, 354026},
	{"OP13-077", "", "", "Pre-Errata", "", 0, 354998},
	{"OP13-119", "Wanted Poster", "", "Pre-Errata", "", 857345, 354999},
	{"ST01-001", "", "", "Corrected Text", "", 690965, 318404},
	{"ST01-006", "", "PRB01", "Reprint", "", 818065, 0},
	{"ST01-014", "", "PRB01", "Reprint", "", 818066, 0},
	{"ST02-004", "", "PRB01", "Reprint", "", 818067, 0},
	{"ST03-001", "", "", "Pre-Errata", "", 894479, 245295},
	{"ST03-005", "", "PRB01", "Reprint", "", 818068, 0},
	{"ST03-008", "", "PRB01", "Reprint", "", 818069, 0},
	{"ST03-009", "", "", "Alpha Pre-Errata", "", 0, 320712},
	{"ST03-013", "", "PRB01", "Reprint", "", 818070, 0},
	{"ST04-003", "", "PRB01", "Reprint", "Foil", 818071, 0},
	{"ST04-005", "", "PRB01", "Reprint", "", 818072, 0},
	{"ST04-016", "", "PRB01", "Reprint", "", 829732, 0},
	{"ST06-014", "", "PRB01", "Reprint", "", 818073, 0},
	{"ST07-007", "", "PRB01", "Reprint", "", 818074, 0},
	{"ST09-014", "", "PRB01", "Reprint", "", 818075, 0},
	{"ST12-014", "", "PRB01", "Reprint", "", 818076, 0},
}

// promoPrint is a promo Cardmarket sells and TCGplayer does not: a prize,
// a pack or a collaboration printing a card again under its own stamp or
// art. It takes the card's facts from any printing of its number, or from
// promoOnly where there is none, and is sold on the promo shelf, with a
// picture of its own.
type promoPrint struct {
	// number is the card's collector number, empty for a DON!! card.
	number string
	// label names the event, spelled as the catalog spells its siblings,
	// with " | " between two labels the build would not cut apart itself.
	label string
	// finish is the one it is sold in.
	finish string
	// image is the file of CardTrader's picture, under its blueprint's
	// uploads; Cardmarket's host serves its own pages alone. Empty where
	// the picture is the card's own.
	image string
	// cardmarket and blueprint are its products there; the id is minted
	// from the blueprint, as handCarried's are.
	cardmarket int
	blueprint  int
}

// promoShelf is the set code of the catalog's promotion cards.
const promoShelf = "OP-PR"

// cardtraderUploads is where CardTrader keeps a blueprint's picture.
const cardtraderUploads = "https://www.cardtrader.com/uploads/blueprints/image/"

// promoPrints were each read off Cardmarket's picture, which shows the
// stamp, frame or text the label names.
var promoPrints = []promoPrint{
	{"EB01-006", "Treasure Cup 2024 | Silver", "Foil", "show_tony-tony-chopper-treasure-cup-2024-silver-championships-promo.png", 818269, 326660},
	// The first card set is in colour, Vol. 2 in black and white.
	{"OP01-077", "Championship 2024 Winner Card Set", "Foil", "show_perona-championship-2024-winner-championships-promo.png", 805330, 339261},
	{"OP01-077", "Championship 2024 Winner Card Set Vol. 2", "Foil", "show_perona-championship-2024-winner-pack-dec-jan-championships-promo.png", 805331, 339260},
	{"OP05-102", "Championship 2024 Winner Card Set", "Foil", "show_gedatsu-championship-2024-winner-championships-promo.png", 805334, 339259},
	{"OP05-102", "Championship 2024 Winner Card Set Vol. 2", "Foil", "show_gedatsu-championship-2024-winner-pack-dec-jan-championships-promo.png", 805335, 339189},
	{"OP06-025", "Championship 2024 Winner Card Set", "Foil", "show_camie-championship-2024-winner-pack-dec-jan-championships-promo.png", 805338, 339217},
	{"OP06-025", "Championship 2024 Winner Card Set Vol. 2", "Foil", "show_camie-championship-2024-winner-pack-dec-jan-championships-promo-339225.png", 805339, 339225},
	{"OP06-092", "Championship 2024 Winner Card Set", "Foil", "show_brook-championship-2024-winner-championships-promo.png", 805342, 339258},
	{"OP06-092", "Championship 2024 Winner Card Set Vol. 2", "Foil", "show_brook-championship-2024-winner-pack-dec-jan-championships-promo.png", 805343, 339179},
	{"OP07-064", "Championship 2024 Winner Card Set", "Foil", "show_sanji-championship-2024-winner-championships-promo.png", 805346, 339242},
	{"OP07-064", "Championship 2024 Winner Card Set Vol. 2", "Foil", "show_sanji-championship-2024-winner-pack-dec-jan-championships-promo.png", 805347, 339249},
	{"OP08-020", "Championship 2024 Winner Card Set", "Foil", "show_drum-kingdom-championship-2024-winner-championships-promo.png", 805350, 339254},
	{"OP08-020", "Championship 2024 Winner Card Set Vol. 2", "Foil", "show_drum-kingdom-championship-2024-winner-pack-dec-jan-championships-promo.png", 805351, 339257},
	{"OP10-107", "CS 25-26 Winner Card Set 2", "Foil", "show_jewelry-bonney-cs-25-26-winner-card-set-2-championships-promo.png", 864297, 364825},
	{"OP13-007", "Premium Card Collection Ace & Sabo & Luffy", "Foil", "show_405593-ace-sabo-luffy-premium-card-collection-ace-sabo-luffy-premium-card-collection.jpg", 901286, 405593},
	{"OP14-069", "CS 26-27 | Champion | Trophy Card", "Foil", "show_408719-donquixote-doflamingo-championship-26-27-champion-championships-promo.webp", 904373, 408719},
	{"OP15-108", "CS 26-27 | Regionals Season 2 | Silver", "Foil", "show_403150-nami-championship-26-27-regionals-season-2-silver-championships-promo.webp", 901285, 403150},
	// The reprint with the full stop after [Rush]; the catalog's is without.
	{"P-001", "Promotion Pack 2022 | Corrected Text", "Normal", "", 690375, 374656},
	{"P-099", "OPTCG x Nike Promo", "Foil", "show_409643-monkey-d-luffy-optcg-x-nike-promo-one-piece-promos.webp", 923864, 409643},
	{"P-122", "Premium Card Collection Ace & Sabo & Luffy", "Foil", "show_405594-ace-sabo-luffy-premium-card-collection-ace-sabo-luffy-premium-card-collection.jpg", 901287, 405594},
	{"P-123", "Premium Card Collection Ace & Sabo & Luffy", "Foil", "show_405595-edward-newgate-premium-card-collection-ace-sabo-luffy-premium-card-collection.jpg", 901288, 405595},
	{"P-124", "Premium Card Collection Ace & Sabo & Luffy", "Foil", "show_405592-curly-dadan-premium-card-collection-ace-sabo-luffy-premium-card-collection.jpg", 901289, 405592},
	{"P-125", "Premium Card Collection Ace & Sabo & Luffy", "Foil", "show_405596-koby-premium-card-collection-ace-sabo-luffy-premium-card-collection.jpg", 901290, 405596},
	{"P-126", "Premium Card Collection Ace & Sabo & Luffy", "Foil", "show_405597-sabo-premium-card-collection-ace-sabo-luffy-premium-card-collection.jpg", 901291, 405597},
	{"P-127", "Premium Card Collection Ace & Sabo & Luffy", "Foil", "show_405598-shanks-premium-card-collection-ace-sabo-luffy-premium-card-collection.jpg", 901292, 405598},
	{"P-128", "Premium Card Collection Ace & Sabo & Luffy", "Foil", "show_405599-portgas-d-ace-premium-card-collection-ace-sabo-luffy-premium-card-collection.jpg", 901293, 405599},
	{"P-129", "Premium Card Collection Ace & Sabo & Luffy", "Foil", "show_405600-makino-premium-card-collection-ace-sabo-luffy-premium-card-collection.jpg", 901294, 405600},
	{"P-130", "Premium Card Collection Ace & Sabo & Luffy", "Foil", "show_405601-monkey-d-garp-premium-card-collection-ace-sabo-luffy-premium-card-collection.jpg", 901295, 405601},
	{"P-131", "Premium Card Collection Ace & Sabo & Luffy", "Foil", "show_405602-monkey-d-dragon-premium-card-collection-ace-sabo-luffy-premium-card-collection.jpg", 901296, 405602},
	{"P-132", "Premium Card Collection Ace & Sabo & Luffy", "Foil", "show_405603-monkey-d-luffy-premium-card-collection-ace-sabo-luffy-premium-card-collection.jpg", 901297, 405603},
	{"P-133", "Premium Card Collection Ace & Sabo & Luffy", "Foil", "show_405604-yamato-premium-card-collection-ace-sabo-luffy-premium-card-collection.jpg", 901298, 405604},
	{"P-134", "Premium Card Collection Ace & Sabo & Luffy", "Foil", "show_405605-serial-dine-and-dashers-premium-card-collection-ace-sabo-luffy-premium-card-collection.jpg", 901299, 405605},
	// The holo version is lettered in gold.
	{"P-159", "29th Anniversary Edition", "Normal", "show_399320-monkey-d-luffy-non-holo-29th-anniversary-edition-promos.png", 896414, 399320},
	{"P-159", "29th Anniversary Edition | Premium Holo", "Foil", "show_399321-monkey-d-luffy-premium-holo-29th-anniversary-edition-promos(2).png", 896415, 399321},
	{"", "Championship 25-26 | World Final", "Normal", "show_don-championship-25-26-championships-promo.png", 882462, 375667},
	{"", "Flame-Flame Fruit | OPTCG x Nike Promo", "Foil", "show_409645-don-optcg-x-nike-promo-flame-flame-fruit-one-piece-promos.webp", 923863, 409645},
	{"", "Gum-Gum Fruit | OPTCG x Nike Promo", "Foil", "show_409644-don-optcg-x-nike-promo-gum-gum-fruit-one-piece-promos.webp", 923862, 409644},
	{"", "Ope-Ope Fruit | OPTCG x Nike Promo", "Foil", "show_409646-don-optcg-x-nike-promo-ope-ope-fruit-one-piece-promos.png", 916757, 409646},
}

// promoOnly is what the cards nothing else prints say of themselves, read
// off their pictures, by collector number; the DON!! cards have none.
var promoOnly = map[string]emit.Card{
	"":      {Name: donCardName, Rarity: "DON!!", Type: "DON!!"},
	"P-122": {Name: "Ace & Sabo & Luffy", Rarity: "PR", Type: "Leader", Color: "Red"},
	"P-123": {Name: "Edward.Newgate", Rarity: "PR", Type: "Character", Color: "Red"},
	"P-124": {Name: "Curly.Dadan", Rarity: "PR", Type: "Character", Color: "Red"},
	"P-125": {Name: "Koby", Rarity: "PR", Type: "Character", Color: "Red"},
	"P-126": {Name: "Sabo", Rarity: "PR", Type: "Character", Color: "Red"},
	"P-127": {Name: "Shanks", Rarity: "PR", Type: "Character", Color: "Red"},
	"P-128": {Name: "Portgas.D.Ace", Rarity: "PR", Type: "Character", Color: "Red"},
	"P-129": {Name: "Makino", Rarity: "PR", Type: "Character", Color: "Red"},
	"P-130": {Name: "Monkey.D.Garp", Rarity: "PR", Type: "Character", Color: "Red"},
	"P-131": {Name: "Monkey.D.Dragon", Rarity: "PR", Type: "Character", Color: "Red"},
	"P-132": {Name: "Monkey.D.Luffy", Rarity: "PR", Type: "Character", Color: "Red"},
	"P-133": {Name: "Yamato", Rarity: "PR", Type: "Character", Color: "Red"},
	"P-134": {Name: "Serial Dine-and-Dashers", Rarity: "PR", Type: "Event", Color: "Red"},
	"P-159": {Name: "Monkey.D.Luffy", Rarity: "PR", Type: "Character", Color: "Red"},
}

// finishByRarity is the finish each set sells a rarity in, read off the
// plain printings TCGplayer sells in one finish only, and left out where
// they disagree: OP01's rares are foil in all 23 such products.
func finishByRarity(cards []*emit.Card) map[string]string {
	finishes := map[int]map[string]bool{}
	rarityOf := map[int]string{}
	for _, e := range cards {
		product := e.ExternalLinks.TCGPlayerID
		if product == 0 || e.Variant != "" || e.Language != "" {
			continue
		}
		if finishes[product] == nil {
			finishes[product] = map[string]bool{}
		}
		finishes[product][e.Finish] = true
		rarityOf[product] = e.SetCode + "|" + e.Rarity
	}
	seen := map[string]map[string]bool{}
	for product, sold := range finishes {
		if len(sold) != 1 {
			continue
		}
		if seen[rarityOf[product]] == nil {
			seen[rarityOf[product]] = map[string]bool{}
		}
		for finish := range sold {
			seen[rarityOf[product]][finish] = true
		}
	}
	byRarity := map[string]string{}
	for key, sold := range seen {
		if len(sold) != 1 {
			continue
		}
		for finish := range sold {
			byRarity[key] = finish
		}
	}
	return byRarity
}

// parentFinish is the finish a printing takes from its parent's candidates,
// sorted by id: the parent's own, or where TCGplayer sells the parent in
// both finishes, the one its set sells that rarity in. Three of OP01's
// rares are sold both ways, and a corrected run of one is the booster's
// foil card.
func parentFinish(candidates []*emit.Card, byRarity map[string]string) string {
	src := candidates[0]
	for _, c := range candidates[1:] {
		if c.Finish == src.Finish {
			continue
		}
		if finish, known := byRarity[src.SetCode+"|"+src.Rarity]; known {
			return finish
		}
		break
	}
	return src.Finish
}

// singleEntry is one finish of a catalog single, its facts as the catalog
// gives them. A fact the product lacks is left out of the entry: a DON!!
// card has no colour.
func singleEntry(s single, setCode, finish, bandaiID string) *emit.Card {
	productID := s.product.ProductID
	return &emit.Card{
		ID:            emit.IDBase(s.number, productID) + emit.FinishSuffix(finish),
		Name:          s.baseName,
		SetCode:       setCode,
		Number:        s.number,
		Rarity:        s.product.Extended("Rarity"),
		Finish:        finish,
		Language:      s.language,
		Type:          s.product.Extended("CardType"),
		Color:         s.product.Extended("Color"),
		Image:         cardImage(s, bandaiID),
		ExternalLinks: emit.Links{TCGPlayerID: productID, BandaiID: bandaiID},
	}
}

// correctedEntry spells a printing the catalog does not sell - a corrected
// run, a reissue - as its parent's card in every respect but the id, the
// set it is sold on, the finish, the label and the links.
func correctedEntry(src *emit.Card, id, number, setCode, finish string, tags []string, links emit.Links, cardNames map[string]bool, statedOn map[*emit.Card]stated) *emit.Card {
	entry := &emit.Card{
		ID:            id,
		Name:          src.Name,
		SetCode:       setCode,
		Number:        number,
		Rarity:        src.Rarity,
		Finish:        finish,
		Type:          src.Type,
		Color:         src.Color,
		Image:         src.Image,
		ExternalLinks: links,
	}
	// A reissue sold on a shelf that names it needs no label saying
	// so: every card in the revision pack set is a revision pack card.
	tags = slices.DeleteFunc(tags, func(tag string) bool { return tag == "" })
	if len(tags) == 0 {
		return entry
	}
	// The labels the variant is joined from, not the words it is
	// joined into: "Alternate Art" is one label and splitting the
	// string would make it two.
	entry.Variant = strings.Join(tags, " ")
	labels, year, month, instalment, mark := promoTypesOf(src.Name, tags, cardNames)
	entry.PromoTypes = labels
	noteWhen(entry, statedOn, year, month, instalment, mark)
	return entry
}

// carryHandPrinted adds the hand-carried printings the build does not
// already name, each read off the base printing its number names, and
// returns the cards with them.
func carryHandPrinted(rows []handCarried, cards []*emit.Card, sets map[string]*emit.Set, printed map[string][]*emit.Card, carried, carriedArt map[string]bool, byRarity map[string]string, cardNames map[string]bool, statedOn map[*emit.Card]stated) []*emit.Card {
	var minted, stoodDown, setAside int
	missing := map[string]bool{}
	for _, printing := range rows {
		// A number is carried by its own set and by every later one
		// reissuing it - a promo group, a starter deck, an anniversary
		// box. An errata corrects the text the printing carried first,
		// so the parent is the one in the set the number is named for;
		// the reissues came after the correction and were never
		// pre-errata.
		// The number's prefix and the set code it names are spelled
		// differently either side of the dash - "ST03-009" is carried by
		// the set the catalog abbreviates "ST-03" - so the two are
		// compared the way a pack label and an abbreviation already are.
		own := packKey(strings.SplitN(printing.number, "-", 2)[0])
		variant := strings.TrimSpace(printing.parent + " " + printing.label)
		var candidates []*emit.Card
		for _, c := range printed[printing.number+"|"+printing.parent] {
			if packKey(c.SetCode) == own {
				candidates = append(candidates, c)
			}
		}
		if len(candidates) == 0 {
			log.Printf("hand-carried: %s carries no %q printing in %s; %q not carried",
				printing.number, printing.parent, own, variant)
			stoodDown++
			continue
		}
		// One printing, but possibly both its finishes: take the lowest
		// id so the choice does not move between runs.
		sort.Slice(candidates, func(i, j int) bool {
			return candidates[i].ID < candidates[j].ID
		})
		src := candidates[0]
		// The parent says where the printing being reissued lives; a row
		// naming its own set says where this one is sold.
		setCode := src.SetCode
		if printing.set != "" {
			setCode = printing.set
		}
		// A reissue's set is spelled only by the catalog's own group, so
		// where the catalog holds no OP-RP or PRB01 the rows sold there
		// wait for it: one shelf missing never stops the game.
		if sets[setCode] == nil {
			log.Printf("hand-carried: %s %q is sold in %s, which the catalog does not hold; set aside",
				printing.number, variant, setCode)
			setAside++
			missing[setCode] = true
			continue
		}
		key := fmt.Sprintf("%s|%s|%s|%s", src.Name, printing.number, setCode, variant)
		if carried[key] {
			log.Printf("hand-carried: %s %q is sold as a product now; the hand-carried one stands down",
				printing.number, variant)
			stoodDown++
			continue
		}
		carried[key] = true
		// A reissue is sold on a shelf of its own and was never a
		// corrected run, so it leaves the number's art to Cardmarket.
		if printing.set == "" {
			carriedArt[printing.number+"|"+printing.parent] = true
		}

		finish := parentFinish(candidates, byRarity)
		if printing.finish != "" {
			finish = printing.finish
		}
		// No TCGplayer product sells it, so the Cardmarket one is the only
		// id it can be priced by; a printing Cardmarket does not sell
		// either carries none, and is carried for resolution alone.
		links := emit.Links{CardTraderID: printing.blueprint, CardmarketID: printing.cardmarket}
		// A catalog id carries "_<product id>" before its finish suffix,
		// so "_ct<blueprint id>" cannot meet one however the numbers
		// fall, and the suffix stays last the way every other id here
		// spells it.
		id := fmt.Sprintf("%s_ct%d%s", emit.IDStem(printing.number), printing.blueprint, emit.FinishSuffix(finish))
		if printing.blueprint == 0 {
			id = fmt.Sprintf("%s_mkm%d%s", emit.IDStem(printing.number), printing.cardmarket, emit.FinishSuffix(finish))
		}
		cards = append(cards, correctedEntry(src, id, printing.number, setCode, finish,
			[]string{printing.parent, printing.label}, links, cardNames, statedOn))
		minted++
	}
	// The sets are named here as well, so a code the table spells wrong
	// shows in a log diff and not only as a count.
	log.Printf("hand-carried printings: %d carried, %d stood down, %d set aside %v",
		minted, stoodDown, setAside, slices.Sorted(maps.Keys(missing)))
	return cards
}

// carryPromoPrints adds the promos the build does not already name, and
// returns the cards with them. A row whose number nothing prints waits.
func carryPromoPrints(rows []promoPrint, cards []*emit.Card, sets map[string]*emit.Set, carried, cardNames map[string]bool, statedOn map[*emit.Card]stated) []*emit.Card {
	if sets[promoShelf] == nil {
		log.Printf("promo prints: the catalog holds no %s; %d set aside", promoShelf, len(rows))
		return cards
	}
	// The lowest id, so the choice does not move between runs.
	facts := map[string]*emit.Card{}
	for _, c := range cards {
		held := facts[c.Number]
		if c.Number != "" && c.Language == "" && (held == nil || c.ID < held.ID) {
			facts[c.Number] = c
		}
	}
	var minted int
	for _, row := range rows {
		src := facts[row.number]
		if stated, known := promoOnly[row.number]; src == nil && known {
			src = &stated
		}
		if src == nil {
			log.Printf("promo prints: nothing prints %s; %q not carried", row.number, row.label)
			continue
		}
		// Cut as the catalog's own labels are, so the tags match a sibling's.
		tags, _, _ := splitQuals(strings.Split(row.label, " | "))
		variant := strings.Join(tags, " ")
		key := fmt.Sprintf("%s|%s|%s|%s", src.Name, row.number, promoShelf, variant)
		if carried[key] {
			log.Printf("promo prints: %s %q is sold as a product now; the hand-carried one stands down", row.number, variant)
			continue
		}
		carried[key] = true
		id := fmt.Sprintf("ct%d%s", row.blueprint, emit.FinishSuffix(row.finish))
		if row.number != "" {
			id = emit.IDStem(row.number) + "_" + id
		}
		entry := correctedEntry(src, id, row.number, promoShelf, row.finish, tags,
			emit.Links{CardTraderID: row.blueprint, CardmarketID: row.cardmarket}, cardNames, statedOn)
		if row.image != "" {
			entry.Image = fmt.Sprintf("%s%d/%s", cardtraderUploads, row.blueprint, row.image)
		}
		cards = append(cards, entry)
		minted++
	}
	log.Printf("promo prints: %d of %d carried", minted, len(rows))
	return cards
}

// preErrataShelf ends the name of a Cardmarket shelf selling a set's first,
// corrected print run card by card. "Romance Dawn (Pre-Errata)" is the only
// one in 2026-09.
const preErrataShelf = " (Pre-Errata)"

// preErrataLabel is what that shelf's cards are, as a variant says it.
const preErrataLabel = "Pre-Errata"

// preErrataShelves are the expansions selling a pre-errata run, by id. None
// is a shelf renamed or gone, which costs the runs only Cardmarket sells and
// not the game; none in a catalog no expansion of which wears one of this
// game's set codes is another game's file, and an error.
func preErrataShelves(expansions map[int]cardmarket.CatalogExpansion) (map[int]bool, error) {
	shelves := map[int]bool{}
	var ours bool
	for id, expansion := range expansions {
		if set, found := strings.CutSuffix(expansion.Name, preErrataShelf); found && set != "" {
			shelves[id] = true
		}
		ours = ours || runSetCode.MatchString(expansion.Code)
	}
	if len(shelves) == 0 && !ours {
		return nil, errors.New("no expansion wears a One Piece set code; the file is another game's")
	}
	return shelves, nil
}

// shelfNumberRe reads the collector number out of a Cardmarket product's
// name ("Alvida (OP01-064)"): its number field holds the digits alone.
var shelfNumberRe = regexp.MustCompile(`\(([A-Z]+[0-9]*-[0-9]+)\)`)

// mintFromCardmarket adds a row for every product of Cardmarket's
// pre-errata shelves that no hand-carried row carries: the corrected runs
// CardTrader has no blueprint for, which no other source lists - 39 of the
// 78 on the shelf in 2026-09. Each is its parent's card the way a
// hand-carried row is, with its id minted from the Cardmarket product,
// which is the only id it can be priced by.
//
// The parent is the number's plain printing, or its alternate art where
// Cardmarket's rarity says "Alternate Art" and the number's own set holds
// exactly one. A product whose number and art a hand-carried run already
// covers is passed over: Cardmarket sells one Bepo where CardTrader tells
// the alpha run from the beta, and it is one of those two, not a third.
func mintFromCardmarket(path string, cards []*emit.Card, printed map[string][]*emit.Card, carried, carriedArt map[string]bool, byRarity map[string]string, cardNames map[string]bool, statedOn map[*emit.Card]stated) ([]*emit.Card, int) {
	file, err := os.Open(path)
	if err != nil {
		log.Fatalln("cardmarket catalog:", err)
	}
	defer file.Close()
	catalog, err := cardmarket.LoadCatalog(file)
	if err != nil {
		log.Fatalln("cardmarket catalog:", err)
	}

	shelves, err := preErrataShelves(catalog.Data.Expansions)
	if err != nil {
		log.Fatalln("cardmarket catalog:", err)
	}
	if len(shelves) == 0 {
		log.Printf("cardmarket: the catalog holds no shelf named %q; the pre-errata printings only it sells are not minted", preErrataShelf)
	}

	// The products a row already prices through, and the variants each
	// number is printed in, for the alternate art.
	claimed := map[int]bool{}
	for _, e := range cards {
		if id := e.ExternalLinks.CardmarketID; id != 0 {
			claimed[id] = true
		}
	}
	variants := map[string][]string{}
	for key := range printed {
		if number, variant, _ := strings.Cut(key, "|"); variant != "" {
			variants[number] = append(variants[number], variant)
		}
	}

	ids := make([]int, 0, len(catalog.Data.Products))
	for id, product := range catalog.Data.Products {
		if shelves[product.ExpansionID] {
			ids = append(ids, id)
		}
	}
	sort.Ints(ids)

	var minted, byHand, sameRun, passed int
	for _, id := range ids {
		product := catalog.Data.Products[id]
		if claimed[id] {
			byHand++
			continue
		}
		fields := shelfNumberRe.FindStringSubmatch(product.Name)
		if fields == nil {
			log.Printf("cardmarket: %d %q names no collector number; not minted", id, product.Name)
			passed++
			continue
		}
		number := fields[1]
		own := packKey(strings.SplitN(number, "-", 2)[0])
		inOwnSet := func(variant string) []*emit.Card {
			var in []*emit.Card
			for _, c := range printed[number+"|"+variant] {
				if packKey(c.SetCode) == own {
					in = append(in, c)
				}
			}
			return in
		}
		parent := ""
		if product.Rarity == "Alternate Art" {
			var arts []string
			for _, variant := range variants[number] {
				if len(inOwnSet(variant)) > 0 && !slices.Contains(arts, variant) {
					arts = append(arts, variant)
				}
			}
			if len(arts) != 1 {
				log.Printf("cardmarket: %d %q is an alternate art and %s prints %d in %s; not minted",
					id, product.Name, number, len(arts), own)
				passed++
				continue
			}
			parent = arts[0]
		}
		if carriedArt[number+"|"+parent] {
			sameRun++
			continue
		}
		candidates := inOwnSet(parent)
		if len(candidates) == 0 {
			log.Printf("cardmarket: %d %q has no %q printing of %s to read from; not minted",
				id, product.Name, parent, number)
			passed++
			continue
		}
		sort.Slice(candidates, func(i, j int) bool {
			return candidates[i].ID < candidates[j].ID
		})
		src := candidates[0]
		setCode := src.SetCode
		variant := strings.TrimSpace(parent + " " + preErrataLabel)
		key := fmt.Sprintf("%s|%s|%s|%s", src.Name, number, setCode, variant)
		if carried[key] {
			log.Printf("cardmarket: %s %q is sold as a product now; %d stands down", number, variant, id)
			passed++
			continue
		}
		carried[key] = true
		finish := parentFinish(candidates, byRarity)
		// "_mkm<product id>" cannot meet a catalog id's "_<product id>" or
		// a hand-carried "_ct<blueprint id>", however the numbers fall.
		entryID := fmt.Sprintf("%s_mkm%d%s", emit.IDStem(number), id, emit.FinishSuffix(finish))
		cards = append(cards, correctedEntry(src, entryID, number, setCode, finish, []string{parent, preErrataLabel},
			emit.Links{CardmarketID: id}, cardNames, statedOn))
		minted++
	}
	log.Printf("cardmarket: of the pre-errata shelf, %d carried by hand, %d a run a hand-carried printing covers, %d passed over",
		byHand, sameRun, passed)
	return cards, minted
}

// productCardmarketIDs names the Cardmarket product a TCGplayer product is
// sold as, keyed by the TCGplayer product, where nothing else links the two:
// CardTrader's blueprint carries no TCGplayer id or the wrong one, and the
// product's wording lands on another event printing of the same number.
// docs/onepiece-cardmarket-ids.md has the evidence for each row.
var productCardmarketIDs = map[int]int{
	// O-Nami OP05-062. CardTrader's "Dash Pack 2025" blueprint (326797)
	// carries the Illustration Box's product id, so the Illustration Box
	// was priced with the Dash Pack's trend (€20 against its own €130).
	712033: 874419, // Dash Pack 2025
	623070: 821356, // Illustration Box Vol. 1 Textured Foil
	// Crocodile ST03-001, the corrected text its TCGplayer picture shows.
	288266: 691052,
	// Nami OP15-108, the gold Regionals Season 2 prize beside the silver one.
	710740: 901284,
	// Monkey.D.Luffy P-135: both products landed on the plain row by wording.
	697483: 888110, // OP16 Release Event
	697484: 888111, // OP16 Release Event Winner
	// Event prints CardTrader links to Cardmarket with no TCGplayer id, whose
	// wording Cardmarket refuses or aliases. Each row's label is the one at
	// its number holding every word of CardTrader's event name.
	// CS 26-27 Celebration Pack
	710223: 904364, // Because the Side of Justice Will Be Whichever Side Wins!! OP05-037
	710232: 904365, // Tsuru OP06-051
	710233: 904366, // Bartholomew Kuma OP09-108
	710234: 904367, // Kouzuki Hiyori OP12-028
	710235: 904368, // Vinsmoke Sora OP12-062
	710236: 904369, // Morley OP12-093
	710239: 904392, // Tony Tony.Chopper P-101
	710240: 904393, // Nami P-102
	710241: 904394, // Portgas.D.Ace P-103
	710242: 904395, // Shanks P-104
	710243: 904396, // Sabo P-105
	710244: 904397, // Monkey.D.Luffy P-106
	// Round 1 Promo
	707242: 901261, // Nami ST29-008
	707246: 901266, // Sanji OP15-047
	707248: 901265, // Monkey.D.Luffy OP16-095
	707249: 901270, // Nico Robin EB03-054
	707251: 901267, // Brook OP11-056
	707252: 901264, // Roronoa Zoro PRB02-006
	707254: 901269, // Tony Tony.Chopper OP09-068
	707256: 901268, // Usopp OP11-003
	707257: 901262, // Jinbe ST29-005
	707258: 901263, // Franky ST21-011
	// CS 26-27 Event Pack Finalist Ver.
	710255: 904379, // Charlotte Smoothie P-090
	710257: 904383, // Koby P-092
	710258: 904391, // Marshall.D.Teach P-100
	710259: 904389, // Monkey.D.Luffy P-099
	710260: 904385, // Shanks P-097
	710261: 904381, // Shirahoshi P-091
	710262: 904377, // Trafalgar Law P-088
	// English Version 3rd Anniversary Set
	710694: 902563, // Portgas.D.Ace OP13-002
	710696: 902565, // Monkey.D.Luffy OP13-001
	710697: 902561, // Sabo OP13-004
	710698: 902555, // Portgas.D.Ace OP13-119
	710700: 902556, // Monkey.D.Luffy OP13-118
	710701: 902554, // Sabo OP13-120
	710702: 902558, // Ace & Sabo & Luffy OP13-007
	// Flame-Flame Fruit Coliseum
	719662: 906845, // Trafalgar Law OP10-022
	719663: 906846, // Usopp OP10-042
	719664: 906847, // Sabo OP13-004
	719665: 906848, // Donquixote Doflamingo OP14-060
	719666: 906849, // Rebecca OP15-039
	719667: 906850, // Lucy OP15-002
	// 4th Anniversary Treasure Campaign Pack
	714349: 902495, // Kaido EB04-030
	714350: 902494, // Buggy OP12-049
	714351: 902493, // Shanks OP14-027
	714353: 902491, // Marshall.D.Teach P-100
	714354: 902489, // Edward.Newgate ST15-002
	// Regionals Champion Card Set 26-27 Vol. 2
	710736: 904423, // Kouzuki Oden OP14-026
	710737: 904426, // Shakuyaku OP14-107
	710738: 904417, // Monkey.D.Dragon OP07-015
	710739: 904420, // Jozu OP08-047
	// Regionals Finalist Card Set 26-27 Vol. 2
	710732: 904425, // Shakuyaku OP14-107
	710733: 904416, // Monkey.D.Dragon OP07-015
	710734: 904419, // Jozu OP08-047
	710735: 904422, // Kouzuki Oden OP14-026
	// Dash Pack 2025
	712035: 874423, // Boa Hancock ST17-004
	712036: 874424, // Yamato ST13-016
	712037: 874422, // Black Maria OP08-074
	// Illustration Box Vol. 2 Textured Foil
	623068: 821358, // Black Maria OP08-074
	623071: 821360, // Yamato ST13-016
	// 2026 PSA Magazine
	710762: 896419, // Dracule Mihawk OP14-020
	// Event Pack Vol. 9
	709539: 904375, // Kaido P-040
	// Illustration Box Vol. 1 Textured Foil
	623069: 821361, // Boa Hancock ST17-004
	// Official Playmat - Flame-Flame Fruit Coliseum Edition
	717035: 906852, // Portgas.D.Ace OP16-001
	// One Piece Card Game Illustration Box Vol. 8
	709093: 900586, // Eustass"Captain"Kid OP14-014
	// Sound Loader Vol. 1
	594591: 814902, // Monkey.D.Luffy OP05-060
}

// linkCardmarketProducts writes productCardmarketIDs onto the entries built
// from those products, and reports every row that does nothing: a product
// no entry carries, one carried in several finishes (the Cardmarket product
// would name none of them alone), or an id another entry already carries.
func linkCardmarketProducts(cards []*emit.Card) (int, []string) {
	byProduct := map[int][]*emit.Card{}
	carriedBy := map[int]string{}
	for _, e := range cards {
		if id := e.ExternalLinks.TCGPlayerID; id != 0 {
			byProduct[id] = append(byProduct[id], e)
		}
		if id := e.ExternalLinks.CardmarketID; id != 0 {
			carriedBy[id] = e.ID
		}
	}
	// Stable order, so unchanged data keeps producing byte-identical output.
	products := make([]int, 0, len(productCardmarketIDs))
	for product := range productCardmarketIDs {
		products = append(products, product)
	}
	sort.Ints(products)

	var linked int
	var reports []string
	for _, product := range products {
		cardmarketID := productCardmarketIDs[product]
		entries := byProduct[product]
		owner, owned := carriedBy[cardmarketID]
		switch {
		case len(entries) == 0:
			reports = append(reports, fmt.Sprintf("%d carries no entry; the row giving it Cardmarket %d does nothing", product, cardmarketID))
		case len(entries) > 1:
			reports = append(reports, fmt.Sprintf("%d is carried in %d finishes; Cardmarket %d names none of them alone", product, len(entries), cardmarketID))
		case owned:
			reports = append(reports, fmt.Sprintf("%d stands down: %s already carries Cardmarket %d", product, owner, cardmarketID))
		default:
			entries[0].ExternalLinks.CardmarketID = cardmarketID
			carriedBy[cardmarketID] = entries[0].ID
			linked++
		}
	}
	return linked, reports
}

// packKey reduces a Bandai pack label and a TCGplayer group abbreviation to
// what the two spell alike: Bandai writes "OP-01" where the catalog writes
// "OP01". A group the catalog qualifies further - "OP02 PRE" for the
// pre-release of a set - keeps the qualifier and so matches no pack, which
// is right: it is a different product handing the cards out.
func packKey(s string) string {
	return strings.ReplaceAll(emit.SetCodeOf(s), "-", "")
}

// isReprint reports whether a product is the reprint printing of its
// number, which Bandai suffixes _rN where every other variant is _pN.
func isReprint(s *single) bool {
	for _, q := range s.quals {
		if strings.EqualFold(q, "Reprint") {
			return true
		}
	}
	return false
}

// groupKey is a catalog group's set code the way a pack label spells it.
func groupKey(group tcgplayer.Group) string {
	return packKey(group.Abbreviation)
}

// isPromoGroup reports whether a catalog group hands its cards out rather
// than selling them in packs of its own.
//
// The matcher has been reading this off the set name because the datastore
// typed no set - "promotion cards" or "pre-release", in a function whose
// comment says so - and this is that same test, moved to the side that can
// see the catalog. Two families answer to it: the promo set, which names
// itself, and the pre-release sets, which hand out stamped copies ahead of
// a release. Matching the name rather than the code keeps the Premium
// Booster sets out, whose codes begin "PRB" but which are an ordinary
// product. A pre-release group the catalog names "Release Event Cards",
// like the event groups below, is told by the PRE its abbreviation ends in.
//
// The event distributions this leaves untyped - the Release Event and
// Anniversary Tournament cards, 21 groups over 1,600 printings - hand their
// cards out too, and typing them is a change to what the matcher believes
// rather than a change to where the belief is written. That is a decision,
// not a port, and it is not made here.
func isPromoGroup(group tcgplayer.Group) bool {
	lower := strings.ToLower(group.Name)
	if strings.Contains(lower, "promotion cards") || strings.Contains(lower, "pre-release") {
		return true
	}
	fields := strings.Fields(group.Abbreviation)
	return len(fields) > 1 && fields[len(fields)-1] == "PRE"
}

// printingsByNumber groups the list's printing ids by collector number,
// sorted. Bandai hangs two kinds of suffix off a number, "_pN" for the
// parallel arts and "_rN" for the reprints, and the number holds no
// underscore of its own, so the first one starts the suffix.
func printingsByNumber(list map[string]punkCard) map[string][]string {
	byNumber := map[string][]string{}
	for _, id := range slices.Sorted(maps.Keys(list)) {
		number, _, _ := strings.Cut(id, "_")
		byNumber[number] = append(byNumber[number], id)
	}
	return byNumber
}

// joinCounts says how joinBandai settled the products it read: named by the
// bare id, by the one id of their kind or by the one id of their number,
// facing as many ids as there are products, or facing none.
type joinCounts struct{ bare, kind, alone, ambiguous, unmatched int }

// joinBandai names the Bandai printing each product is, keyed by product id,
// where Bandai's own pack says so: the product's group and the id's pack must
// be one set. groupKeys and packSet spell the set of a group and of a pack.
//
// The plain product of the number's own set is the bare id; a Reprint product
// is an _rN id and any other a _pN, which is what the two suffixes mean; and
// one product against one id of a kind in one pack is that id. A plain product
// in another set - the starter deck's reprint of a booster card - takes an id
// from that deck's pack, never the bare one.
//
// The two sources part on the kind of 63 printings each sells once in the
// pack: ST-15's plain Jozu is OP02-008_r1, ST-28's Reprint of Blaze Slice
// OP07-116_p1. One product and one id leave nothing to tell apart, so there
// the kind is not asked, only that the rarities agree.
//
// Two products against two ids of a kind are left unnamed rather than ordered
// by a product id that says nothing about which is which. A product in another
// language is passed over, because the list is the English one.
func joinBandai(byNumber map[string][]*single, groupKeys map[int]string, list map[string]punkCard, packSet, rarityNames map[string]string) (map[int]string, joinCounts) {
	idsOf := printingsByNumber(list)
	// The list spells "SuperRare" what the catalog's table spells "Super Rare".
	sameRarity := func(s *single, id string) bool {
		rarity := s.product.Extended("Rarity")
		if name, coded := rarityNames[rarity]; coded {
			rarity = name
		}
		return strings.ReplaceAll(rarity, " ", "") == strings.ReplaceAll(list[id].Rarity, " ", "")
	}

	var counts joinCounts
	named := map[int]string{}
	for num, bucket := range byNumber {
		ids := idsOf[num]
		if len(ids) == 0 {
			continue
		}
		used := map[string]bool{}
		byGroup := map[int][]*single{}
		for _, s := range bucket {
			if s.language == "" {
				byGroup[s.product.GroupID] = append(byGroup[s.product.GroupID], s)
			}
		}
		for _, groupID := range slices.Sorted(maps.Keys(byGroup)) {
			products := byGroup[groupID]
			key := groupKeys[groupID]
			if key == "" {
				counts.unmatched += len(products)
				continue
			}
			var pool []string
			for _, id := range ids {
				if !used[id] && packSet[list[id].PackID] == key {
					pool = append(pool, id)
				}
			}
			var plain, rest []*single
			for _, s := range products {
				if len(s.quals) == 0 {
					plain = append(plain, s)
				} else {
					rest = append(rest, s)
				}
			}
			if len(plain) == 1 && slices.Contains(pool, num) {
				named[plain[0].product.ProductID] = num
				used[num] = true
				counts.bare++
			} else {
				rest = append(rest, plain...)
			}
			for _, reprint := range []bool{true, false} {
				var kp []*single
				for _, s := range rest {
					if isReprint(s) == reprint {
						kp = append(kp, s)
					}
				}
				if len(kp) == 0 {
					continue
				}
				var ki []string
				for _, id := range pool {
					if !used[id] && id != num && strings.Contains(id, "_r") == reprint {
						ki = append(ki, id)
					}
				}
				switch {
				case len(kp) == 1 && len(ki) == 1:
					named[kp[0].product.ProductID] = ki[0]
					used[ki[0]] = true
					counts.kind++
				case len(kp) == len(ki):
					counts.ambiguous += len(kp)
				case len(products) == 1 && len(pool) == 1 && pool[0] != num && sameRarity(kp[0], pool[0]):
					named[kp[0].product.ProductID] = pool[0]
					used[pool[0]] = true
					counts.alone++
				default:
					counts.unmatched += len(kp)
				}
			}
		}
	}
	return named, counts
}

// cutCodeHead drops the set code the catalog opens a group's name with
// ("OP01: Romance Dawn"), where it is the code of a set this build holds.
func cutCodeHead(name string, sets map[string]*emit.Set) string {
	head, rest, coded := strings.Cut(name, ": ")
	if !coded || rest == "" {
		return name
	}
	for code := range sets {
		if packKey(code) == packKey(head) {
			return rest
		}
	}
	return name
}

// electNames moves the parentheticals that are part of a card's name into
// its name, and counts them: those the list's own name for the number
// writes, and those it writes for another number only.
//
// Bandai names the card "Miss Doublefinger(Zala)" and "Mr.2.Bon.Kurei
// (Bentham)", and the catalog decorates the same products with the same
// epithet, so a qualifier the list writes in parentheses for the number is
// the card's name and any other is the printing's variant. The same epithet
// decorates the character's every printing, so a number the list does not
// know - P-148 is "Mr.3 (Galdino)" - takes the verdict another number
// reached. What every product of a number shares proves nothing: P-161 is
// sold plain and as a winner's, both wearing the event.
func electNames(singles []single, listNames map[string][]string) (witnessed, learned int) {
	written := func(number, qual string) bool {
		key := "(" + epithetKey(qual) + ")"
		return slices.ContainsFunc(listNames[number], func(name string) bool {
			return strings.Contains(epithetKey(name), key)
		})
	}
	epithets := map[string]bool{}
	for _, s := range singles {
		for _, q := range s.quals {
			if written(s.number, q) {
				epithets[q] = true
			}
		}
	}
	for i := range singles {
		s := &singles[i]
		if s.number == "" {
			continue
		}
		listed := len(listNames[s.number]) > 0
		var variant []string
		for _, q := range s.quals {
			switch {
			case written(s.number, q):
				witnessed++
			case !listed && epithets[q]:
				learned++
			default:
				variant = append(variant, q)
				continue
			}
			s.baseName += " (" + q + ")"
		}
		s.quals = variant
	}
	return witnessed, learned
}

func main() {
	punkCards := flag.String("punk-cards", punkCardsURL, "punk-records cards_by_id file, path or URL")
	punkPacks := flag.String("punk-packs", punkPacksURL, "punk-records packs file, path or URL")
	cardmarketCatalogPath := flag.String("cardmarket-catalog", "", "published Cardmarket catalog, read for the pre-errata printings no other source lists (required)")
	b := build.Start(build.Game{Category: onepieceCategory, Rules: validationRules()})
	if *cardmarketCatalogPath == "" {
		log.Fatalln("-cardmarket-catalog is required: nothing else lists the pre-errata printings, and their loss is too small for the baseline guard to catch")
	}
	catalog := b.ReadCatalog()

	punkData, err := emit.Upstream{
		Source:    "punk-records cards",
		Check:     emit.Reads(func(rows map[string]punkCard) int { return len(rows) }),
		CacheDir:  b.UpstreamCache,
		CacheName: "punk-cards.json",
	}.Fetch(*punkCards)
	if err != nil {
		log.Fatalln("punk-records:", err)
	}
	var punk map[string]punkCard
	if err := json.Unmarshal(punkData, &punk); err != nil {
		log.Fatalln("punk-records:", err)
	}
	packsData, err := emit.Upstream{
		Source:    "punk-records packs",
		Check:     emit.Reads(func(rows map[string]punkPack) int { return len(rows) }),
		CacheDir:  b.UpstreamCache,
		CacheName: "punk-packs.json",
	}.Fetch(*punkPacks)
	if err != nil {
		log.Fatalln("punk-records packs:", err)
	}
	var packs map[string]punkPack
	if err := json.Unmarshal(packsData, &packs); err != nil {
		log.Fatalln("punk-records packs:", err)
	}
	// The set code each pack hands its cards out under, as a catalog group
	// abbreviation would spell it. A pack Bandai gives no label - the two
	// promotional ones - maps to nothing and pins nothing.
	packSet := map[string]string{}
	for id, pack := range packs {
		if key := packKey(pack.TitleParts.Label); key != "" {
			packSet[id] = key
		}
	}

	punkByNumber := printingsByNumber(punk)
	// What the list calls the card at each number, the witness for which
	// parenthetical is the card's name.
	punkNames := map[string][]string{}
	for id, card := range punk {
		base, _, _ := strings.Cut(id, "_")
		if card.Name != "" && !slices.Contains(punkNames[base], card.Name) {
			punkNames[base] = append(punkNames[base], card.Name)
		}
	}
	for _, names := range punkNames {
		sort.Strings(names)
	}
	build.LogCatalogf(&catalog, "; punk-records: %d printings over %d numbers", len(punk), len(punkByNumber))

	groupByID := build.GroupsByID(catalog.Groups)
	codes := emit.SetCodes(catalog.Groups)

	// In the order the catalog displays its printings, which nothing reads:
	// the loader tells a product's finishes apart by the "_foil" on the id.
	printings := emit.PrintingNames(&catalog)

	// Split the products: every single becomes printings, the non-single
	// types become sealed.
	split := build.SplitProducts(&catalog, tcgSingles, printings)
	var singles []single
	var numberless []string
	var unnumberedDON int
	for _, product := range split.Cards {
		single := decompose(product, numberFor(product))
		switch {
		case single.number != "":
		case single.baseName == donCardName:
			unnumberedDON++
		default:
			numberless = append(numberless, fmt.Sprintf("%q (%d)", product.Name, product.ProductID))
		}
		singles = append(singles, single)
	}
	split.LogUnpriced("sku")
	byProductID := fmt.Sprintf("%d DON!! cards", unnumberedDON)
	if len(numberless) > 0 {
		byProductID += " and " + strings.Join(numberless, ", ")
	}
	log.Printf("singles: %d kept (%d with no number, carried on the product id: %s)",
		len(singles), unnumberedDON+len(numberless), byProductID)

	byNumber := map[string][]*single{}
	for i := range singles {
		// Unnumbered products are unrelated cards, not one card's printings.
		if singles[i].number == "" {
			continue
		}
		byNumber[singles[i].number] = append(byNumber[singles[i].number], &singles[i])
	}
	for _, bucket := range byNumber {
		sort.Slice(bucket, func(i, j int) bool {
			return bucket[i].product.ProductID < bucket[j].product.ProductID
		})
	}
	witnessedNames, learnedNames := electNames(singles, punkNames)
	log.Printf("names: %d parentheticals kept in a name on the list's word, %d where it names no card but witnesses the epithet on another",
		witnessedNames, learnedNames)

	var seasonSplit, placingSplit int
	for i := range singles {
		quals, seasons, placed := splitQuals(singles[i].quals)
		singles[i].quals = quals
		seasonSplit += seasons
		placingSplit += placed
	}
	if seasonSplit > 0 || placingSplit > 0 {
		log.Printf("promo types: %d labels split from the season they open with, %d from a placing",
			seasonSplit, placingSplit)
	}

	// One label, one spelling. The catalog writes the same qualifier more
	// than one way - "CS26-27 Regionals Season 1" beside "CS 26-27
	// Regionals Season 1" - and a query naming one misses every printing
	// filed under the other. Spellings fold to the one the catalog uses
	// most, so the winner is the wording a listing is likeliest to arrive
	// in; a tie folds nothing, because there is no preference to read and
	// picking on sort order is not one.
	spellings := map[string]map[string]int{}
	for i := range singles {
		for _, q := range singles[i].quals {
			key := foldQualKey(q)
			if spellings[key] == nil {
				spellings[key] = map[string]int{}
			}
			spellings[key][q]++
		}
	}
	folded := map[string]string{}
	for _, seen := range spellings {
		if len(seen) < 2 {
			continue
		}
		winner, tied := "", false
		for text := range seen {
			switch {
			case winner == "" || seen[text] > seen[winner]:
				winner, tied = text, false
			case seen[text] == seen[winner]:
				tied = true
				if text < winner {
					winner = text
				}
			}
		}
		if tied {
			var texts []string
			for text := range seen {
				texts = append(texts, text)
			}
			sort.Strings(texts)
			log.Printf("promo types: %q are used alike and are left apart", texts)
			continue
		}
		for text := range seen {
			if text != winner {
				folded[text] = winner
				log.Printf("promo types: %q folds into %q (%d against %d)",
					text, winner, seen[text], seen[winner])
			}
		}
	}
	if len(folded) > 0 {
		var refolded int
		for i := range singles {
			for j, q := range singles[i].quals {
				if winner, fold := folded[q]; fold {
					singles[i].quals[j] = winner
					refolded++
				}
			}
		}
		log.Printf("promo types: %d spellings folded away over %d labels", len(folded), refolded)
	}

	// Two labels naming one thing, which the election cannot reach: it
	// compares spellings folding to one key, and these fold to two. The
	// catalog calls the 2024 championship's last round both "World Final"
	// and "Finals", and writes a serialised card both "Serial Number" and
	// "Serial Numbered" three times each - a tie the election leaves alone
	// on purpose.
	var handFixed int
	for i := range singles {
		for j, q := range singles[i].quals {
			if fixed, hand := qualSpellings.Get(strings.ToLower(q)); hand {
				singles[i].quals[j] = fixed
				handFixed++
			}
		}
	}
	if handFixed > 0 {
		log.Printf("promo types: %d labels named by hand, where frequency had nothing to say", handFixed)
	}

	// The set each group's cards are listed under, as packSet spells it.
	groupKeys := map[int]string{}
	for _, group := range catalog.Groups {
		groupKeys[group.GroupID] = groupKey(group)
	}
	bandaiIDs, joined := joinBandai(byNumber, groupKeys, punk, packSet, emit.RarityNames(catalog.Rarities))
	log.Printf("bandai ids: %d of %d printings annotated (%d the bare id of their own set, %d the one id of their kind in their pack, %d the one id of their number there); %d products face as many ids of their kind in their pack and are left unnamed, %d have none there",
		len(bandaiIDs), len(singles), joined.bare, joined.kind, joined.alone, joined.ambiguous, joined.unmatched)

	// The other direction, which nothing counted before: a Bandai printing
	// whose collector number no card product carries is a card this
	// datastore does not hold at all. The annotation rate above measures
	// only how much of the catalog the official list could name, so a card
	// the game prints and TCGplayer does not sell was invisible - it
	// annotated nothing and showed up as no gap.
	uncarried := map[string]int{}
	var uncarriedPrintings int
	for num, ids := range punkByNumber {
		if len(byNumber[num]) > 0 {
			continue
		}
		uncarried[num] = len(ids)
		uncarriedPrintings += len(ids)
	}
	if len(uncarried) > 0 {
		var numbers []string
		for num := range uncarried {
			numbers = append(numbers, num)
		}
		sort.Strings(numbers)
		log.Printf("punk-records printings this datastore does not carry: %d over %d collector numbers, first is %s",
			uncarriedPrintings, len(numbers), numbers[0])
	} else {
		log.Print("punk-records printings this datastore does not carry: none")
	}

	// Emit. Sets are the catalog groups that hold anything; ids embed the
	// product id so they survive any upstream renumbering.
	sets, tally := build.Sets(&catalog, codes, isPromoGroup)
	for _, set := range sets {
		set.Name = cutCodeHead(set.Name, sets)
	}
	for _, set := range sets {
		if name := set.Name; name != "" {
			setNameHeads = append(setNameHeads, strings.ToLower(name))
			// The name behind the code, the one a label says.
			if _, behind, coded := strings.Cut(name, ": "); coded && behind != "" {
				setNameHeads = append(setNameHeads, strings.ToLower(behind))
			}
		}
	}
	sort.Slice(setNameHeads, func(i, j int) bool {
		if len(setNameHeads[i]) != len(setNameHeads[j]) {
			return len(setNameHeads[i]) > len(setNameHeads[j])
		}
		return setNameHeads[i] < setNameHeads[j]
	})
	for i, name := range setNameHeads {
		setNameHeads[i] = emit.PromoSlug(name)
	}
	tally.Log(sets)

	sort.Slice(singles, func(i, j int) bool {
		return singles[i].product.ProductID < singles[j].product.ProductID
	})
	catalogFinishes := build.Coverage(&catalog, tcgSingles, printings)

	// The names this datastore carries, which is how a label naming a
	// character is told from one naming a treatment: every character label
	// sits on a DON!! card, and every one of them is a card of its own.
	// Keyed the way the epithets are compared, since the catalog spells one
	// character two ways: "Rocks.D.Xebec" on his cards and "Rocks D. Xebec"
	// on the DON!! card that pictures him, which read as a promotion until
	// the dots and spaces came off both.
	cardNames := map[string]bool{}
	for i := range singles {
		cardNames[epithetKey(singles[i].baseName)] = true
	}

	cards := slices.Grow([]*emit.Card(nil), len(singles))
	statedOn := map[*emit.Card]stated{}
	var nonEnglish int
	for _, s := range singles {
		group := groupByID[s.product.GroupID]
		productID := s.product.ProductID
		if s.language != "" {
			nonEnglish++
		}
		for _, finish := range printings[productID] {
			entry := singleEntry(s, codes[group.GroupID], finish, bandaiIDs[productID])
			if len(s.quals) > 0 {
				entry.Variant = strings.Join(s.quals, " ")
				// The same labels as a list. Joined, "Alternate Art Manga"
				// cannot be read back into the two it holds, and the
				// matcher declares and narrows on them one at a time.
				tags, year, month, instalment, mark := promoTypesOf(s.baseName, s.quals, cardNames)
				entry.PromoTypes = tags
				noteWhen(entry, statedOn, year, month, instalment, mark)
			}
			cards = append(cards, entry)
		}
	}

	// The hand-carried pre-errata printings, each read off the base
	// printing its number names.
	//
	// A printing is minted only where nothing already carries its
	// identity. The day a source sells one - TCGplayer has begun
	// modelling these elsewhere - the entry built from that product names
	// the printing, prices through it, and this one would be a second
	// card wearing the same name, number, set and label. So the test is
	// the identity itself and not the number: what the build already
	// names, it leaves alone, and the hand-carried row stands down.
	//
	// The set is read off the base printing rather than the number's
	// prefix, because a set code is claimed in group-id order and the
	// group holding a number need not wear its abbreviation bare.
	carried := map[string]bool{}
	// A printing is looked up by the number and the variant that name it,
	// and the set is settled below.
	printed := map[string][]*emit.Card{}
	for _, e := range cards {
		carried[fmt.Sprintf("%s|%s|%s|%s", e.Name, e.Number, e.SetCode, e.Variant)] = true
		if e.Language == "" {
			printed[e.Number+"|"+e.Variant] = append(printed[e.Number+"|"+e.Variant], e)
		}
	}
	byRarity := finishByRarity(cards)
	// The number and art of every corrected run carried by hand, which a
	// Cardmarket product of the same printing must not mint a second time.
	carriedArt := map[string]bool{}
	cards = carryHandPrinted(handCarriedPrintings, cards, sets, printed, carried, carriedArt, byRarity, cardNames, statedOn)
	cards = carryPromoPrints(promoPrints, cards, sets, carried, cardNames, statedOn)

	var mkmMinted int
	cards, mkmMinted = mintFromCardmarket(*cardmarketCatalogPath, cards, printed, carried, carriedArt, byRarity, cardNames, statedOn)
	log.Printf("cardmarket: minted %d pre-errata printings only Cardmarket sells", mkmMinted)
	linkedCardmarket, reports := linkCardmarketProducts(cards)
	log.Printf("cardmarket: %d catalog printings given the Cardmarket product nothing else links them to", linkedCardmarket)
	if len(reports) > 0 {
		log.Printf("cardmarket: product rows that do nothing (%d): %s", len(reports), strings.Join(reports, "; "))
	}

	sealed := build.SealedEntries(split.Sealed, build.GroupShelf(groupByID, codes), strings.ToLower, b.SealedIDs())
	log.Printf("emitting %d sets, %d card entries over %d products (%d not in English), %d sealed",
		len(sets), len(cards), len(singles), nonEnglish, len(sealed))
	build.LogCoverage(len(singles), catalogFinishes)

	var linked int
	for _, entry := range cards {
		if entry.ExternalLinks.BandaiID != "" {
			linked++
		}
	}
	log.Printf("identifiers: %d cards carry their bandaiId under identifiers", linked)

	log.Printf("release dates: %d printings dated by a year their label stated, where the set states another",
		datePrintings(cards, sets, statedOn))

	doc := &emit.Datastore{
		Game:       "onepiece",
		Properties: properties,
		Sets:       sets,
		Cards:      cards,
		Sealed:     sealed,
	}
	// The catalog files every rarity under its code ("SR"), as the cards
	// print it; published by the name it gives, as the other games are.
	doc.SpellRarities(emit.RarityNames(catalog.Rarities))
	doc.Lists()
	doc.DropRepeatedFinishes()
	doc.DropEmptySets()
	created := build.AddCreated(doc, b.SealedIDs(), strings.ToLower, build.ProductIDs(catalog.Products))
	b.Publish(doc, build.Contract{
		Finishes: catalogFinishes, Split: split, Carried: len(singles), Created: created,
	})
}

// properties orders the values of the fields a consumer ranks cards by:
// rarities rarest first, with DON!! and the one trophy card last, and colours
// in the card list's order.
var properties = map[string][]string{
	"rarity": {
		"Promo", "Treasure Rare", "Secret Rare", "Leader", "Super Rare", "Rare",
		"Uncommon", "Common", "DON!!", "None",
	},
	"color": {"Red", "Green", "Blue", "Purple", "Black", "Yellow"},
}

// validationRules are what this game adds to the shared re-read of the
// output: the language is in the identity because the matcher narrows on
// it, and a hand-carried printing, which names no product, has to carry the
// number it is known by.
func validationRules() validate.Rules {
	return validate.Rules{
		Game:     "onepiece",
		Fields:   map[string]string{"color": "colors"},
		Identity: []string{"name", "number", "setCode", "variant", "language"},
		Check: func(card validate.Card) error {
			if card.Number == "" && card.TcgPlayerID == 0 && card.Link("cardtraderId") == "" {
				return fmt.Errorf("card %q (%s) has no number and no product to know it by", card.Name, card.ID)
			}
			return nil
		},
	}
}
