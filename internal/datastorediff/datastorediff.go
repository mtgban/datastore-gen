// Package datastorediff says what one build of a datastore did to the last
// one, in the terms a reader of the history would ask about.
//
// It exists so that the repository can be tagged by what a commit actually
// published rather than by what its message says it did. Roughly half the
// commits here leave the built datastore byte-identical - a comment, a log
// line, a refactor that lands on the same output - and a tag on every one
// of those says nothing.
//
// The comparison is only meaningful when both sides were built from one
// catalog. Two builds a day apart differ by every card TCGplayer added in
// between, which is not what any of this is trying to measure; the caller
// holds the inputs still and this reports what is left, which is the code's
// doing.
//
// What it distinguishes matters as much as what it counts. A commit that
// starts publishing a field is a different event from one that reworded
// values in a field already published, and both read as "entries changed"
// to anything comparing whole records. Fields are diffed by name, so
// "language on 9 entries" and "promoTypes off 8" is what a commit
// publishing a language reads as - including, as there, the field moving
// from one name to another.
package datastorediff

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/mtgban/datastore-gen/internal/emit"
)

// Change is what one build did to the one before it. The zero value is no
// change at all, which is what most commits produce.
type Change struct {
	// IDsAdded and IDsRemoved count entries by their id: cards this
	// build publishes that the last did not, and the other way round.
	IDsAdded, IDsRemoved int

	// FieldsAdded and FieldsRemoved count, per field name, the entries
	// that gained or lost it. A field the datastore never published
	// before shows up here on every entry that carries it.
	FieldsAdded, FieldsRemoved map[string]int

	// ValuesChanged counts, per field name, the entries whose value for a
	// field both builds publish is not the same value.
	ValuesChanged map[string]int

	// Sets and Sealed are counted whole, since a set folding into another
	// or a product leaving the catalog is a fact about the shelf rather
	// than about any one entry.
	SetsBefore, SetsAfter, SetsReworded int
	SealedBefore, SealedAfter           int
	SealedReworded                      bool

	// Properties names each property whose order one build publishes
	// and the other does not, or publishes otherwise.
	Properties []string

	// Elsewhere names each other key of the document whose value moved,
	// Lorcana's metadata for one, and Riftbound's page outside its cards,
	// sets and sealed products.
	Elsewhere []string

	// Reordered is a document holding the same entries in another order.
	Reordered bool
}

// Empty reports whether the two builds published the same datastore.
func (c Change) Empty() bool {
	return c.IDsAdded == 0 && c.IDsRemoved == 0 &&
		len(c.FieldsAdded) == 0 && len(c.FieldsRemoved) == 0 && len(c.ValuesChanged) == 0 &&
		c.SetsBefore == c.SetsAfter && c.SetsReworded == 0 &&
		c.SealedBefore == c.SealedAfter && !c.SealedReworded &&
		len(c.Properties) == 0 && len(c.Elsewhere) == 0 && !c.Reordered
}

// String is the one line a tag carries: what changed, most structural
// first, so a reader sees "ids +212" before "3 entries reworded".
func (c Change) String() string {
	if c.Empty() {
		return "no change"
	}
	var parts []string
	if c.IDsAdded != 0 || c.IDsRemoved != 0 {
		parts = append(parts, fmt.Sprintf("ids +%d/-%d", c.IDsAdded, c.IDsRemoved))
	}
	parts = append(parts, byField("published", c.FieldsAdded)...)
	parts = append(parts, byField("dropped", c.FieldsRemoved)...)
	parts = append(parts, byField("reworded", c.ValuesChanged)...)
	if c.SetsBefore != c.SetsAfter {
		parts = append(parts, fmt.Sprintf("sets %d->%d", c.SetsBefore, c.SetsAfter))
	} else if c.SetsReworded != 0 {
		parts = append(parts, fmt.Sprintf("%d sets reworded", c.SetsReworded))
	}
	if c.SealedBefore != c.SealedAfter {
		parts = append(parts, fmt.Sprintf("sealed %d->%d", c.SealedBefore, c.SealedAfter))
	} else if c.SealedReworded {
		parts = append(parts, "sealed reworded")
	}
	if len(c.Properties) > 0 {
		parts = append(parts, "properties reworded: "+strings.Join(c.Properties, ", "))
	}
	if len(c.Elsewhere) > 0 {
		parts = append(parts, "changed elsewhere: "+strings.Join(c.Elsewhere, ", "))
	}
	if c.Reordered {
		parts = append(parts, "entries reordered")
	}
	return strings.Join(parts, "; ")
}

// byField renders a per-field count as "published language on 9", naming
// the fields in a fixed order so one build's summary can be compared with
// another's.
func byField(verb string, counts map[string]int) []string {
	if len(counts) == 0 {
		return nil
	}
	names := make([]string, 0, len(counts))
	for name := range counts {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		if counts[names[i]] != counts[names[j]] {
			return counts[names[i]] > counts[names[j]]
		}
		return names[i] < names[j]
	})
	out := make([]string, 0, len(names))
	for _, name := range names {
		out = append(out, fmt.Sprintf("%s %s on %d", verb, name, counts[name]))
	}
	return out
}

// Compare says what the second datastore did to the first. Both are the
// encoded documents a builder writes, and both must have been built from
// one catalog for the answer to be about the code.
func Compare(before, after []byte) (Change, error) {
	var a, b map[string]any
	if err := json.Unmarshal(before, &a); err != nil {
		return Change{}, fmt.Errorf("before: %w", err)
	}
	if err := json.Unmarshal(after, &b); err != nil {
		return Change{}, fmt.Errorf("after: %w", err)
	}
	// Both sides are envelopes, and the payloads under data are what differ.
	a, err := emit.UnwrapDocument(a)
	if err != nil {
		return Change{}, fmt.Errorf("before: %w", err)
	}
	b, err = emit.UnwrapDocument(b)
	if err != nil {
		return Change{}, fmt.Errorf("after: %w", err)
	}

	moved := !sameJSON(a, b)
	da, db := take(a), take(b)
	ca, cb := keyed(da.cards), keyed(db.cards)

	change := Change{
		FieldsAdded:   map[string]int{},
		FieldsRemoved: map[string]int{},
		ValuesChanged: map[string]int{},
	}
	for id := range cb {
		if _, held := ca[id]; !held {
			change.IDsAdded++
		}
	}
	for id := range ca {
		if _, held := cb[id]; !held {
			change.IDsRemoved++
		}
	}
	// Only entries both builds publish can say anything about a field:
	// one that arrived with its entry is the entry's news, not the
	// field's, and counting it here would report every new card as every
	// field being published again.
	for id, entryA := range ca {
		entryB, held := cb[id]
		if !held {
			continue
		}
		fa, aOK := entryA.(map[string]any)
		fb, bOK := entryB.(map[string]any)
		if !aOK || !bOK {
			continue
		}
		for name := range fb {
			if _, had := fa[name]; !had {
				change.FieldsAdded[name]++
			}
		}
		for name, was := range fa {
			now, still := fb[name]
			if !still {
				change.FieldsRemoved[name]++
				continue
			}
			if !sameJSON(was, now) {
				change.ValuesChanged[name]++
			}
		}
	}

	change.SetsBefore, change.SetsAfter = len(da.sets), len(db.sets)
	if change.SetsBefore == change.SetsAfter {
		for code, was := range da.sets {
			if now, held := db.sets[code]; !held || !sameJSON(was, now) {
				change.SetsReworded++
			}
		}
	}

	change.SealedBefore, change.SealedAfter = len(da.sealed), len(db.sealed)
	if change.SealedBefore == change.SealedAfter {
		change.SealedReworded = !sameJSON(da.sealed, db.sealed)
	}

	change.Properties = differing(da.properties, db.properties)
	change.Elsewhere = differing(a, b)
	// The parts above are compared by id and code, which no order shows in.
	change.Reordered = moved && change.Empty()
	return change, nil
}

// document is what a datastore holds, wherever its game keeps it.
type document struct {
	cards, sealed    []any
	sets, properties map[string]any
}

// take reads the parts of a document this compares and takes them out of
// it, so that what is left is everything else. The cards, the sets and the
// sealed products are at the top, or, in Riftbound's card gallery, lists
// under the items of the one blade that holds the cards.
func take(doc map[string]any) document {
	var out document
	out.properties, _ = doc["properties"].(map[string]any)
	delete(doc, "properties")
	if blade := emit.GalleryBlade(doc); blade != nil {
		out.cards = takeItems(blade, "cards")
		out.sealed = takeItems(blade, "sealed")
		out.sets = keyed(takeItems(blade, "sets"))
		return out
	}
	out.cards, _ = doc["cards"].([]any)
	out.sealed, _ = doc["sealed"].([]any)
	out.sets, _ = doc["sets"].(map[string]any)
	delete(doc, "cards")
	delete(doc, "sealed")
	delete(doc, "sets")
	return out
}

// takeItems takes the items out of one of a blade's lists, leaving what the
// list says beside them, and the list itself out where it says nothing else.
func takeItems(blade map[string]any, name string) []any {
	list, _ := blade[name].(map[string]any)
	items, _ := list["items"].([]any)
	delete(list, "items")
	if len(list) == 0 {
		delete(blade, name)
	}
	return items
}

// keyed indexes a list's entries by their id: a string, or Lorcana's
// integers, a minted card's the negated product id. One with no id is keyed
// on its position, so the count still moves when one arrives or leaves.
func keyed(entries []any) map[string]any {
	out := make(map[string]any, len(entries))
	for i, entry := range entries {
		id := ""
		fields, _ := entry.(map[string]any)
		switch v := fields["id"].(type) {
		case string:
			id = v
		case float64:
			id = strconv.FormatFloat(v, 'f', -1, 64)
		}
		if id == "" {
			id = fmt.Sprintf("#%d", i)
		}
		out[id] = entry
	}
	return out
}

// differing names, sorted, the keys whose values are not the same in both.
func differing(a, b map[string]any) []string {
	var out []string
	for name, now := range b {
		if was, held := a[name]; !held || !sameJSON(was, now) {
			out = append(out, name)
		}
	}
	for name := range a {
		if _, held := b[name]; !held {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// sameJSON reports whether two decoded values are the same value. Decoded
// JSON holds maps and slices, which are not comparable with ==, and
// re-encoding both is the shortest thing that is correct for every shape a
// datastore carries.
func sameJSON(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	ea, err := json.Marshal(a)
	if err != nil {
		return false
	}
	eb, err := json.Marshal(b)
	if err != nil {
		return false
	}
	return string(ea) == string(eb)
}
