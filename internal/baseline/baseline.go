// Package baseline compares a build against the datastore it is about to
// replace and refuses one that lost a meaningful share of it.
//
// Every builder used to carry its own copy of this, and the eight copies
// were identical down to the comments - which is the one kind of duplication
// that buys nothing. The builders stay standalone in the sense that matters:
// no dependency on go-mtgban, no external module beyond the catalog reader.
// A package inside this module is neither.
//
// The minimum card count this used to be checked against was a number
// invented once and never revisited, far below what a datastore actually
// holds, so a build could lose a third of itself and still publish. The
// previous datastore is the number that keeps itself up to date.
package baseline

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/mtgban/datastore-gen/internal/emit"
)

// Counts is what a datastore holds: the two totals, the card count per set,
// and the set each card entry is filed in by its identity (see Identity). It
// is read off an encoded datastore - this build's own, or the one it is
// about to replace - so both sides are counted the same way by the same
// code. A reader that leaves Where nil gets the per-set checks by count
// alone.
type Counts struct {
	Cards, Sealed int
	BySet         map[string]int
	Where         map[string]string
}

// Identity names a card entry across builds: the TCGplayer product and the
// finish it is priced in, or the entry's own id for a card nothing sells.
// Neither moves when a set is renamed or a card is refiled under another
// set, which is what tells a set whose cards moved from one that lost them.
func Identity(id string, productID int, finish string) string {
	if productID != 0 {
		return fmt.Sprintf("tcg:%d:%s", productID, finish)
	}
	return "id:" + id
}

// SealedEntry is what the count reads of a sealed product.
type SealedEntry struct {
	Identifiers map[string]any `json:"identifiers"`
}

// TCGplayerID is the entry's TCGplayer product, its
// identifiers.tcgplayerProductId, or 0 when it has none.
func TCGplayerID(ids map[string]any) int {
	switch held := ids["tcgplayerProductId"].(type) {
	case string:
		if id, err := strconv.Atoi(held); err == nil && id != 0 {
			return id
		}
	case float64:
		if held != 0 {
			return int(held)
		}
	}
	return 0
}

// CountSealed counts the sealed products but those only the sealed ids
// file lists, no TCGplayer product and store ids instead: the file is
// optional, and a night without it is not a loss.
func CountSealed(sealed []SealedEntry) int {
	var n int
	for _, product := range sealed {
		if TCGplayerID(product.Identifiers) == 0 && len(product.Identifiers) > 0 {
			continue
		}
		n++
	}
	return n
}

// Count reads the counts off a datastore that keeps its cards and sealed
// products at the top level, which is every game but Riftbound. A game
// whose datastore is shaped otherwise reads its own counts and hands them
// to Guard through a Reader of its own.
//
// data is a {"meta":...,"data":...} envelope, as every datastore and
// baseline is published, and anything else is refused.
func Count(data []byte) (Counts, error) {
	data, err := emit.Unwrap(data)
	if err != nil {
		return Counts{}, err
	}

	var doc struct {
		Cards []struct {
			ID          any            `json:"id"`
			SetCode     string         `json:"setCode"`
			Finish      string         `json:"finish"`
			Identifiers map[string]any `json:"identifiers"`
		} `json:"cards"`
		Sealed []SealedEntry `json:"sealed"`
	}
	out := Counts{BySet: map[string]int{}, Where: map[string]string{}}
	if err := json.Unmarshal(data, &doc); err != nil {
		return out, err
	}
	out.Cards = len(doc.Cards)
	out.Sealed = CountSealed(doc.Sealed)
	for _, card := range doc.Cards {
		out.BySet[card.SetCode]++
		product := TCGplayerID(card.Identifiers)
		if id := fmt.Sprint(card.ID); product != 0 || card.ID != nil && id != "" {
			out.Where[Identity(id, product, card.Finish)] = card.SetCode
		}
	}
	return out, nil
}

// Reader reads a datastore's counts off its encoded form.
type Reader func(data []byte) (Counts, error)

// MinLoss is the fewest entries a build may lose before the tolerance is
// read at all. One percent of Palworld's 279 cards is two, and an upstream
// refiling the cards a build mints moved seven on 2026-09-22 and 23 while
// every product the catalog sells was carried.
const MinLoss = 10

// MinSets is the most sets that may empty or halve while they lose MinLoss
// entries or fewer between them. One delisted product empties a set of one
// card, which 51 of Yu-Gi-Oh's 667 sets are; four sets going at once is a
// rule losing sets, however small they are.
const MinSets = 3

// Regression compares this build against the one it is about to replace.
//
// Only shrinkage is suspicious - these datastores grow every week - and
// only three shapes of it are refused: a total that fell by more than the
// tolerance (and by more than MinLoss), a set that holds no card at all any
// more, and a set that lost more than half of what it held. The last two
// are what a whole-file count cannot see: one set folding onto another
// moves the total by a fraction of a percent while emptying a set
// completely. They are judged together: the sets that emptied or halved are
// logged while they lost MinLoss entries or fewer between them and are no
// more than MinSets, and all of them are refused past either. A set's cards still in the build under another set are not
// lost - TCGplayer renames a set, a builder files a card by its catalog
// group - so where both sides say where each card is, a set is judged by
// what it held that the build no longer carries anywhere, and the move is
// logged. Every other per-set drop is logged rather than refused, because a
// product delisted here and there is ordinary and a build that cried wolf
// would be turned off.
func Regression(previous, current Counts, tolerance float64) error {
	if previous.Cards == 0 {
		return nil
	}
	lost := func(was, now int) bool {
		return was-now > MinLoss && float64(was-now)/float64(was) > tolerance
	}
	if lost(previous.Cards, current.Cards) {
		return fmt.Errorf("%d cards, down from %d, more than the %.1f%% a build may lose",
			current.Cards, previous.Cards, tolerance*100)
	}
	if lost(previous.Sealed, current.Sealed) {
		return fmt.Errorf("%d sealed products, down from %d, more than the %.1f%% a build may lose",
			current.Sealed, previous.Sealed, tolerance*100)
	}
	kept := keptBySet(previous, current)
	var vanished, collapsed, shrank, moved []string
	var gone int // entries lost by the vanished and collapsed sets together
	for code, was := range previous.BySet {
		now := current.BySet[code]
		if held, known := kept[code]; known && held > now {
			moved = append(moved, fmt.Sprintf("%s %d->%d, %d of them now under another set", code, was, now, held-now))
			now = held
		}
		switch {
		case now == 0:
			vanished = append(vanished, code)
			gone += was
		case now*2 < was:
			collapsed = append(collapsed, fmt.Sprintf("%s %d->%d", code, was, now))
			gone += was - now
		case now < was:
			shrank = append(shrank, fmt.Sprintf("%s %d->%d", code, was, now))
		}
	}
	sort.Strings(vanished)
	sort.Strings(collapsed)
	sort.Strings(shrank)
	sort.Strings(moved)
	for _, s := range moved {
		log.Printf("against: set %s", s)
	}
	for _, s := range shrank {
		log.Printf("against: set %s", s)
	}
	var lines []string
	if len(vanished) > 0 {
		lines = append(lines, fmt.Sprintf("%d sets hold no card any more: %s",
			len(vanished), strings.Join(vanished, " ")))
	}
	if len(collapsed) > 0 {
		lines = append(lines, fmt.Sprintf("%d sets lost more than half of what they held: %s",
			len(collapsed), strings.Join(collapsed, ", ")))
	}
	if gone > MinLoss || len(vanished)+len(collapsed) > MinSets {
		return errors.New(strings.Join(lines, "; "))
	}
	for _, line := range lines {
		log.Printf("against: %s", line)
	}
	return nil
}

// keptBySet counts, per set of the previous build, the entries it held that
// the current build still carries in any set. Nil when either side does not
// say where its entries are.
func keptBySet(previous, current Counts) map[string]int {
	if previous.Where == nil || current.Where == nil {
		return nil
	}
	kept := map[string]int{}
	for identity, code := range previous.Where {
		if _, carried := current.Where[identity]; carried {
			kept[code]++
		}
	}
	return kept
}

// Options is what the publish hands a build about its baseline.
type Options struct {
	// Against is the baseline datastore to compare against, or "" for none.
	Against string
	// Tolerance is the share of its cards or sealed products a build may
	// lose before it is refused.
	Tolerance float64
	// FitPath, when set, is written when the build is fit to become the
	// baseline the next build compares against, and removed when it is not.
	FitPath string
	// Unit names a card entry in the log - "cards" for most games,
	// "printings" where the datastore calls them that. Empty means cards.
	Unit string
}

// Guard measures the encoded build against the baseline, refuses it when
// Regression says so, and says whether it is fit to become the next one.
//
// The baseline only ever moves forward. A build smaller than it -
// legitimately, within the tolerance - must not become the thing the next
// build is measured against, or a run of tolerated drops ratchets it down
// one step at a time and the whole loss is never large enough for any
// single run to see. Measuring from the high-water mark instead means the
// drift has to stay under the tolerance in total, not per night.
//
// A returned error is the reason the build must not be published, already
// prefixed with the check that refused it.
func Guard(data []byte, read Reader, opts Options) error {
	if opts.Against == "" && opts.FitPath == "" {
		return nil
	}
	unit := opts.Unit
	if unit == "" {
		unit = "cards"
	}
	// Only a fit build leaves the file behind: one an earlier build wrote
	// would promote this one.
	if opts.FitPath != "" {
		if err := os.Remove(opts.FitPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("baseline: %w", err)
		}
	}
	current, err := read(data)
	if err != nil {
		return fmt.Errorf("against: %w", err)
	}
	fit := true
	if opts.Against != "" {
		previousData, err := os.ReadFile(opts.Against)
		if err != nil {
			return fmt.Errorf("against: %w", err)
		}
		previous, err := read(previousData)
		if err != nil {
			return fmt.Errorf("against: %w", err)
		}
		log.Printf("against %s: %d %s (was %d), %d sealed (was %d), %d sets (was %d)",
			opts.Against, current.Cards, unit, previous.Cards, current.Sealed, previous.Sealed,
			len(current.BySet), len(previous.BySet))
		if err := Regression(previous, current, opts.Tolerance); err != nil {
			return fmt.Errorf("against: refusing to publish: %w", err)
		}
		fit = current.Cards >= previous.Cards && current.Sealed >= previous.Sealed
	}
	if opts.FitPath == "" {
		return nil
	}
	if !fit {
		log.Print("baseline: unchanged, this build holds less than it does")
		return nil
	}
	note := fmt.Sprintf("cards=%d sealed=%d\n", current.Cards, current.Sealed)
	if err := os.WriteFile(opts.FitPath, []byte(note), 0o644); err != nil {
		return fmt.Errorf("baseline: %w", err)
	}
	log.Print("baseline: this build becomes the one the next is measured against")
	return nil
}
