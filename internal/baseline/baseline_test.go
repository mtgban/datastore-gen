package baseline

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mtgban/datastore-gen/internal/emit"
)

func counts(cards, sealed int, bySet map[string]int) Counts {
	return Counts{Cards: cards, Sealed: sealed, BySet: bySet}
}

// TestRegressionRefusesTheThreeShapes pins what is refused and what is
// merely logged: a total past the tolerance, a set emptied, a set halved.
func TestRegressionRefusesTheThreeShapes(t *testing.T) {
	previous := counts(1000, 100, map[string]int{"A": 500, "B": 300, "C": 200})
	for _, test := range []struct {
		desc    string
		current Counts
		refused string
	}{
		{"the same build", previous, ""},
		{"growth", counts(1100, 120, map[string]int{"A": 550, "B": 330, "C": 220}), ""},
		{"a drop inside the tolerance", counts(995, 100, map[string]int{"A": 495, "B": 300, "C": 200}), ""},
		{"a total past the tolerance", counts(980, 100, map[string]int{"A": 480, "B": 300, "C": 200}), "980 cards, down from 1000"},
		{"sealed past the tolerance", counts(1000, 85, map[string]int{"A": 500, "B": 300, "C": 200}), "85 sealed products"},
		{"a set emptied under the tolerance", counts(995, 100, map[string]int{"A": 500, "B": 300, "D": 195}), "hold no card any more: C"},
		{"a set halved", counts(995, 100, map[string]int{"A": 500, "B": 300, "C": 99, "D": 96}), "lost more than half"},
		{"a set at exactly half is logged, not refused", counts(1000, 100, map[string]int{"A": 500, "B": 300, "C": 100, "D": 100}), ""},
	} {
		err := Regression(previous, test.current, 0.01)
		switch {
		case test.refused == "" && err != nil:
			t.Errorf("%s: refused: %v", test.desc, err)
		case test.refused != "" && err == nil:
			t.Errorf("%s: accepted, want a refusal naming %q", test.desc, test.refused)
		case test.refused != "" && !strings.Contains(err.Error(), test.refused):
			t.Errorf("%s: refused for %q, want %q", test.desc, err, test.refused)
		}
	}
}

// TestRegressionReadsAFloorBesideTheTolerance pins that a loss of MinLoss
// entries or fewer is never refused, however small the game: Palworld's
// 279 cards lost 7 minted ones to an upstream refiling on 2026-09-22.
func TestRegressionReadsAFloorBesideTheTolerance(t *testing.T) {
	previous := counts(279, 12, map[string]int{"PW": 279})
	if err := Regression(previous, counts(272, 12, map[string]int{"PW": 272}), 0.01); err != nil {
		t.Errorf("7 of 279 lost: refused: %v", err)
	}
	if err := Regression(previous, counts(268, 12, map[string]int{"PW": 268}), 0.01); err == nil {
		t.Error("11 of 279 lost: accepted, want a refusal")
	}
}

// TestRegressionReadsAFloorForSetsTogether pins that one delisted product
// emptying a set of one card is logged, not refused - Yu-Gi-Oh's DL4 holds
// Machine King alone - and that the floor is read across every set that
// emptied or halved, so small losses adding up are refused.
func TestRegressionReadsAFloorForSetsTogether(t *testing.T) {
	for _, test := range []struct {
		desc     string
		was, now map[string]int
		refused  string
	}{
		{"one set of one card emptied", map[string]int{"DL4": 1}, nil, ""},
		{"one set of ten emptied", map[string]int{"A": 10}, nil, ""},
		{"one set of eleven emptied", map[string]int{"A": 11}, nil, "1 sets hold no card any more: A"},
		{"one set halved by ten", map[string]int{"A": 16}, map[string]int{"A": 6}, ""},
		{"one set halved by eleven", map[string]int{"A": 16}, map[string]int{"A": 5}, "1 sets lost more than half of what they held: A 16->5"},
		{"three small sets emptied", map[string]int{"A": 1, "B": 1, "C": 1}, nil, ""},
		{"four small sets emptied", map[string]int{"A": 1, "B": 1, "C": 1, "D": 1}, nil, "4 sets hold no card any more: A B C D"},
		{"two sets losing eleven between them", map[string]int{"A": 6, "B": 9}, map[string]int{"B": 4},
			"1 sets hold no card any more: A; 1 sets lost more than half of what they held: B 9->4"},
	} {
		previous, current := counts(60000, 0, map[string]int{"BIG": 50000}), counts(60000, 0, map[string]int{"BIG": 50000})
		for code, held := range test.was {
			previous.BySet[code] = held
		}
		for code, held := range test.now {
			current.BySet[code] = held
		}
		got := ""
		if err := Regression(previous, current, 0.01); err != nil {
			got = err.Error()
		}
		if got != test.refused {
			t.Errorf("%s: %q, want %q", test.desc, got, test.refused)
		}
	}
}

// TestRegressionTellsAMoveFromALoss pins that a set whose cards the build
// still carries under another set is logged, not refused - TCGplayer
// renaming a set, a builder filing a promo by its catalog group (Lorcana's
// D23 on 2026-09-25) - while a set whose cards are gone is refused as ever.
func TestRegressionTellsAMoveFromALoss(t *testing.T) {
	// 5000 cards stay where they are, and the first held of another 24 are
	// filed under code.
	where := func(code string, held int) map[string]string {
		out := map[string]string{}
		for product := range 5000 {
			out[Identity("", 1000+product, "")] = "11"
		}
		for product := range held {
			out[Identity("", 1+product, "")] = code
		}
		return out
	}
	filed := func(where map[string]string) Counts {
		out := Counts{Cards: len(where), BySet: map[string]int{}, Where: where}
		for _, code := range where {
			out.BySet[code]++
		}
		return out
	}
	previous := filed(where("D23", 24))
	if err := Regression(previous, filed(where("11", 24)), 0.01); err != nil {
		t.Errorf("a set moved whole: refused: %v", err)
	}
	if err := Regression(previous, filed(where("11", 12)), 0.01); err != nil {
		t.Errorf("half a set moved, half lost: refused: %v", err)
	}
	if err := Regression(previous, filed(where("11", 0)), 0.01); err == nil || !strings.Contains(err.Error(), "hold no card any more: D23") {
		t.Errorf("a set lost whole: %v, want a refusal naming D23", err)
	}
}

// TestRegressionWithoutABaseline pins that a first build, measured against
// nothing, is not refused for anything.
func TestRegressionWithoutABaseline(t *testing.T) {
	if err := Regression(Counts{}, counts(1, 1, map[string]int{"A": 1}), 0.01); err != nil {
		t.Errorf("Regression against an empty baseline = %v, want nil", err)
	}
}

// TestCountRefusesABareDocument pins that a baseline is read only in the
// envelope: every one on the bucket has been enveloped since 2026-09-24, and
// a bare one read as the document would be measured against as if nothing
// had changed about what a datastore is.
func TestCountRefusesABareDocument(t *testing.T) {
	_, err := Count([]byte(`{"cards":[{"setCode":"A"}],"sealed":[]}`))
	if !errors.Is(err, emit.ErrNotEnvelope) {
		t.Errorf("Count(bare) error = %v, want ErrNotEnvelope", err)
	}
}

// TestCountReadsTheEnvelopeShape pins the reader every game but Riftbound
// uses: cards by set code and sealed by count, off the payload of the
// envelope a baseline and a build's own output both come in.
func TestCountReadsTheEnvelopeShape(t *testing.T) {
	got, err := Count(envelope(`{"cards":[{"setCode":"A"},{"setCode":"A"},{"setCode":"B"}],"sealed":[{},{}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.Cards != 3 || got.Sealed != 2 || got.BySet["A"] != 2 || got.BySet["B"] != 1 {
		t.Errorf("Count = %+v", got)
	}
}

// TestGuardOnlyMovesTheBaselineForward pins the high-water mark: a build
// inside the tolerance still publishes but is not fit to become the next
// baseline, and a build at least as large is.
func TestGuardOnlyMovesTheBaselineForward(t *testing.T) {
	dir := t.TempDir()
	baseline := filepath.Join(dir, "previous.json")
	if err := os.WriteFile(baseline, envelope(`{"cards":[{"setCode":"A"},{"setCode":"A"}],"sealed":[{}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		desc string
		data string
		fit  bool
	}{
		{"the same size", `{"cards":[{"setCode":"A"},{"setCode":"A"}],"sealed":[{}]}`, true},
		{"larger", `{"cards":[{"setCode":"A"},{"setCode":"A"},{"setCode":"A"}],"sealed":[{}]}`, true},
		{"one sealed fewer", `{"cards":[{"setCode":"A"},{"setCode":"A"}],"sealed":[]}`, false},
	} {
		fitPath := filepath.Join(dir, "fit")
		if err := os.Remove(fitPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		// A tolerance wide enough that nothing here is refused: fitness
		// is what is being read, not the refusal.
		err := Guard(envelope(test.data), Count, Options{Against: baseline, Tolerance: 1, FitPath: fitPath})
		if err != nil {
			t.Fatalf("%s: %v", test.desc, err)
		}
		if _, err := os.Stat(fitPath); (err == nil) != test.fit {
			t.Errorf("%s: fit file written = %v, want %v", test.desc, err == nil, test.fit)
		}
	}
}

// TestGuardRefusesWithTheCheckNamed pins that the reason a build is not
// published says which check refused it, the way the log used to.
func TestGuardRefusesWithTheCheckNamed(t *testing.T) {
	dir := t.TempDir()
	baseline := filepath.Join(dir, "previous.json")
	if err := os.WriteFile(baseline, envelope(`{"cards":[{"setCode":"A"},{"setCode":"B"},{"setCode":"C"},{"setCode":"D"},{"setCode":"E"}],"sealed":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	err := Guard(envelope(`{"cards":[{"setCode":"A"},{"setCode":"A"},{"setCode":"A"},{"setCode":"A"},{"setCode":"A"}],"sealed":[]}`), Count, Options{Against: baseline, Tolerance: 0.01})
	if err == nil || !strings.HasPrefix(err.Error(), "against: refusing to publish:") {
		t.Errorf("Guard = %v, want a refusal prefixed with the check", err)
	}
	if err := Guard([]byte(`{}`), Count, Options{}); err != nil {
		t.Errorf("Guard with nothing asked = %v, want nil", err)
	}
}

// envelope wraps a test datastore the way every builder publishes one.
func envelope(payload string) []byte {
	return []byte(`{"meta":{"date":"2026-09-24","version":"1"},"data":` + payload + `}`)
}

// TestCountLeavesOutWhatOnlyTheSealedIDsList pins that a sealed product
// TCGplayer does not sell is not counted: the ids file is optional, and a
// build without it must not read as one that lost those products.
func TestCountLeavesOutWhatOnlyTheSealedIDsList(t *testing.T) {
	got, err := Count(envelope(`{"cards":[{"setCode":"A"}],"sealed":[{},` +
		`{"identifiers":{"tcgplayerProductId":"9","mcmId":"1"}},` +
		`{"identifiers":{"mcmId":"2"}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.Sealed != 2 {
		t.Errorf("Count sealed = %d, want 2", got.Sealed)
	}
}

// TestCountReadsIdentifiers pins that a card is placed by the TCGplayer
// product its identifiers name, or by its own id where it names none.
func TestCountReadsIdentifiers(t *testing.T) {
	got, err := Count(envelope(`{"cards":[{"id":"a","setCode":"A","finish":"Normal","identifiers":{"tcgplayerProductId":"9"}},` +
		`{"id":"b","setCode":"A","finish":"Foil"}],"sealed":[{"identifiers":{"tcgplayerProductId":"5"}},{"identifiers":{"mcmId":"2"}},{}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.Cards != 2 || got.Sealed != 2 || got.Where["tcg:9:Normal"] != "A" || got.Where["id:b"] != "A" {
		t.Errorf("%+v", got)
	}
}
