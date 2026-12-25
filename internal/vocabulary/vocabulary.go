// Package vocabulary checks that a published datastore's promo types read
// the way every builder here agrees they should.
//
// The rules are the ones the builders follow, stated once so that a game
// cannot drift from them quietly. Two bugs reached master without a check
// like this: a builder published a shelf's whole product name as one token,
// and another put back as tokens the subjects and numbering it had just
// taken out.
package vocabulary

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/mtgban/datastore-gen/internal/emit"
)

// TokenLimit is how long a promo type may read before it stops being a name
// and starts being a sentence. A query carries a token, and a token nobody
// can type is one nobody will.
const TokenLimit = 22

// slugRe is everything a token is: a promo type reaches a query as one
// word, because a search splits its words apart before a filter sees them.
var slugRe = regexp.MustCompile(`^[a-z0-9]+$`)

// Printing is a published card, one entry per priced finish.
//
// Facts is every field the datastore says about it except the ones that
// name it rather than describe it - its id, its images, and the upstream
// identifiers - because those tell any two printings apart and a listing
// names none of them. Listing the describing fields by hand instead is how
// three printings of Staunch Response were reported as alike: they differ
// in the pitch colour, and the hand-written list did not have colour in it.
//
// Bearer is what is sold as the printing: the TCGplayer product it names,
// or its card's id where it names none. Two bearers alike in every fact are
// a card listed twice; one bearer alike with itself is a builder's bug.
type Printing struct {
	ID         string
	Bearer     string
	Rarity     string
	Finish     string
	PromoTypes []string
	Facts      map[string]any
}

// Slug is a label as the token a query can carry.
func Slug(label string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(label) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			out.WriteRune(r)
		}
	}
	return out.String()
}

// Problems are every way a datastore's vocabulary departs from the rules,
// each named with enough of the printing to find it.
type Problems struct {
	// NotSlugs are tokens carrying something a query cannot: a space, a
	// dot, a capital. The builder publishes the token and the loader keeps
	// the words.
	NotSlugs []string

	// TooLong are tokens past TokenLimit that hold a set this datastore
	// publishes, which is a promotion with a fact stuck to it: "Twilight
	// Masquerade Stamped" is the set a promo reprints beside the stamp
	// that promoted it, and the set belongs in the mark.
	//
	// A long token holding no such fact is left alone. Some promotions are
	// named after a championship or a shelf whose name is simply long -
	// "North America International Championship", "Build-A-Bear Workshop
	// Exclusive" - and folding those would leave a worse token than the
	// one it took away.
	TooLong []string

	// RarityEchoes are tokens saying what the rarity field says. A rarity
	// is not a label: as a tag it declares a printing promotional for
	// being the rarity it is.
	RarityEchoes []string

	// FinishEchoes are tokens saying what the finish field says.
	FinishEchoes []string

	// Alike are the printings no published field tells apart, each group
	// listed by id. Every fold has to leave the printings it folded still
	// distinguishable, and a fact that does the telling belongs in a field
	// rather than in prose.
	Alike [][]string

	// Shared are the groups like Alike's that a datastore publishes all the
	// same: different products, in no more pairs than
	// emit.SharedIdentityLimit, which is the bound the builders' own re-read
	// holds a double listing to. They are no problem Any or Lines reports.
	Shared [][]string
}

// Any reports whether anything was found that stops a publish.
func (p Problems) Any() bool {
	return len(p.NotSlugs)+len(p.TooLong)+len(p.RarityEchoes)+len(p.FinishEchoes)+len(p.Alike) > 0
}

// Lines are the problems as one line each, for a log or a test failure.
func (p Problems) Lines() []string {
	var out []string
	say := func(what string, found []string) {
		if len(found) == 0 {
			return
		}
		shown := found
		if len(shown) > 8 {
			shown = shown[:8]
		}
		out = append(out, fmt.Sprintf("%d %s: %s", len(found), what, strings.Join(shown, ", ")))
	}
	say("tokens are not slugs", p.NotSlugs)
	say(fmt.Sprintf("tokens read past %d characters and hold a set this datastore publishes", TokenLimit), p.TooLong)
	say("tokens say what the rarity field says", p.RarityEchoes)
	say("tokens say what the finish field says", p.FinishEchoes)
	if len(p.Alike) > 0 {
		var printings int
		var shown []string
		for _, group := range p.Alike {
			printings += len(group)
			if len(shown) < 3 {
				shown = append(shown, strings.Join(group, " = "))
			}
		}
		out = append(out, fmt.Sprintf("%d printings in %d groups no published field tells apart: %s",
			printings, len(p.Alike), strings.Join(shown, "; ")))
	}
	return out
}

// Check reads a datastore's printings against the rules. sets are the names
// this datastore publishes, which a token past the limit is measured
// against: one holding a set name is a promotion with a fact stuck to it.
func Check(printings []Printing, sets []string) Problems {
	var found Problems
	published := publishedSlugs(sets)
	seen := map[string]bool{}
	alike := map[string][]Printing{}
	var order []string
	for _, printing := range printings {
		for _, token := range printing.PromoTypes {
			switch {
			case !slugRe.MatchString(token):
				if !seen["slug:"+token] {
					seen["slug:"+token] = true
					found.NotSlugs = append(found.NotSlugs, token)
				}
			case len(token) > TokenLimit && holdsASet(token, published):
				if !seen["long:"+token] {
					seen["long:"+token] = true
					found.TooLong = append(found.TooLong, token)
				}
			}
			if rarity := Slug(printing.Rarity); rarity != "" && token == rarity && !seen["rarity:"+token] {
				seen["rarity:"+token] = true
				found.RarityEchoes = append(found.RarityEchoes, token)
			}
			if finish := Slug(printing.Finish); finish != "" && token == finish && !seen["finish:"+token] {
				seen["finish:"+token] = true
				found.FinishEchoes = append(found.FinishEchoes, token)
			}
		}
		identity := printing.identity()
		if _, held := alike[identity]; !held {
			order = append(order, identity)
		}
		alike[identity] = append(alike[identity], printing)
	}
	found.Alike, found.Shared = split(order, alike)
	sort.Strings(found.NotSlugs)
	sort.Strings(found.TooLong)
	sort.Strings(found.RarityEchoes)
	sort.Strings(found.FinishEchoes)
	return found
}

// split sorts the printings under each identity into the groups that stop a
// publish and the ones it can stand: a double listing or two, never one
// bearer twice and never more pairs than emit.SharedIdentityLimit. A pair is
// counted once however many of its finishes collide.
func split(order []string, alike map[string][]Printing) (refused, shared [][]string) {
	pairs := map[[2]string]bool{}
	for _, identity := range order {
		group := alike[identity]
		if len(group) < 2 {
			continue
		}
		ids := make([]string, len(group))
		bearers := map[string]bool{}
		for i, printing := range group {
			ids[i] = printing.ID
			bearers[printing.Bearer] = true
		}
		if len(bearers) < len(group) {
			refused = append(refused, ids)
			continue
		}
		shared = append(shared, ids)
		for _, other := range group[1:] {
			pairs[[2]string{group[0].Bearer, other.Bearer}] = true
		}
	}
	if len(pairs) > emit.SharedIdentityLimit {
		return append(refused, shared...), nil
	}
	return refused, shared
}

// identity is everything a printing says about itself, as one string. Two
// printings sharing it are told apart by nothing a listing can name.
func (p Printing) identity() string {
	keys := make([]string, 0, len(p.Facts))
	for key := range p.Facts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var out strings.Builder
	for _, key := range keys {
		fmt.Fprintf(&out, "%s=%v|", key, p.Facts[key])
	}
	return out.String()
}

// holdsASet reports whether a token carries the name of a set the datastore
// publishes, which is what makes a long token a fold that was not made
// rather than a name that is simply long.
func holdsASet(token string, published []string) bool {
	for _, name := range published {
		if name != token && strings.Contains(token, name) {
			return true
		}
	}
	return false
}
