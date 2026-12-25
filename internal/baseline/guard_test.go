package baseline

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// TestGuardLeavesNoFitFileBehind pins that a fit file an earlier build
// wrote is gone after a build that is not fit, published or refused: the
// file alone says which build becomes the baseline.
func TestGuardLeavesNoFitFileBehind(t *testing.T) {
	dir := t.TempDir()
	previous, fit := filepath.Join(dir, "previous.json"), filepath.Join(dir, "fit")
	if err := os.WriteFile(previous, envelope(`{"cards":[{"setCode":"A"},{"setCode":"A"}],"sealed":[{}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		desc, data string
		refused    bool
	}{
		{"one sealed fewer", `{"cards":[{"setCode":"A"},{"setCode":"A"}],"sealed":[]}`, false},
		{"not a datastore", ``, true},
	} {
		if err := os.WriteFile(fit, []byte("cards=2 sealed=1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		err := Guard(envelope(test.data), Count, Options{Against: previous, Tolerance: 1, FitPath: fit})
		if (err != nil) != test.refused {
			t.Errorf("%s: Guard = %v", test.desc, err)
		}
		if _, err := os.Stat(fit); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: the earlier fit file is still there: %v", test.desc, err)
		}
	}
}

// TestRegressionReadsTheTolerance pins the share itself: a loss past MinLoss
// is refused only past the tolerance too, for cards and sealed alike.
func TestRegressionReadsTheTolerance(t *testing.T) {
	previous := counts(10000, 5000, map[string]int{"A": 10000})
	for _, test := range []struct {
		desc          string
		cards, sealed int
		refused       bool
	}{
		{"cards lost to the tolerance", 9900, 5000, false},
		{"one card more", 9899, 5000, true},
		{"sealed lost to the tolerance", 10000, 4950, false},
		{"one sealed product more", 10000, 4949, true},
	} {
		err := Regression(previous, counts(test.cards, test.sealed, map[string]int{"A": test.cards}), 0.01)
		if (err != nil) != test.refused {
			t.Errorf("%s: Regression = %v", test.desc, err)
		}
	}
}
