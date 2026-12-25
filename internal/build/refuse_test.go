package build

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mtgban/datastore-gen/internal/emit"
	"github.com/mtgban/datastore-gen/internal/validate"
)

// run is a build ready to publish.
type run struct {
	build    *Build
	doc      *emit.Datastore
	contract Contract
}

func (r run) publish() error { return r.build.publish(r.doc, r.contract) }

// TestPublishRefuses pins that each guard of the tail stops the build: a
// document that passes but for one thing is refused by name, and the file
// the last build wrote is left as it was.
func TestPublishRefuses(t *testing.T) {
	const cards = 30
	fresh := func(output string) run {
		r := run{
			build: &Build{
				Game:      Game{Category: 99, Rules: validate.Rules{Game: "test", Identity: []string{"name", "number", "setCode"}}},
				Output:    output,
				Tolerance: 0.01,
			},
			doc:      &emit.Datastore{Game: "test", Sets: map[string]*emit.Set{"AB": {Name: "Alpha"}}},
			contract: Contract{Finishes: map[int][]string{}, Split: Split{Products: cards}, Carried: cards},
		}
		for i := range cards {
			product := 100 + i
			r.doc.Cards = append(r.doc.Cards, &emit.Card{
				ID: fmt.Sprintf("%d_%d", i, product), Name: "Ace", Number: fmt.Sprint(i), SetCode: "AB", Finish: "Normal",
				Image: "https://example.com/a.jpg", ExternalLinks: emit.Links{TCGPlayerID: product},
			})
			r.contract.Finishes[product] = []string{"Normal"}
		}
		return r
	}
	baseline := filepath.Join(t.TempDir(), "baseline.json")
	if err := fresh(baseline).publish(); err != nil {
		t.Fatalf("the clean build: %v", err)
	}

	for _, test := range []struct {
		desc    string
		change  func(*run)
		refused string
	}{
		{"nothing changed", func(*run) {}, ""},
		{"the validation", func(r *run) { r.doc.Cards[0].SetCode = "ZZ" }, `validation: card "Ace" in unknown set ZZ`},
		{"a product no entry carries", func(r *run) { r.contract.Finishes[999] = []string{"Normal"} }, "validation: "},
		{"a pile of collisions", func(r *run) {
			for _, card := range r.doc.Cards[:7] {
				card.Number = "1"
			}
		}, "validation: 6 pairs of products wear one identity"},
		{"a crowded card", func(r *run) { r.doc.Cards[0].ExternalLinks.FormerTCGPlayerIDs = []int{11, 12} }, "identifiers: 1 cards list more than one id"},
		{"a sealed product short", func(r *run) { r.contract.Split.Products++ }, "0 sealed products emitted but the catalog types 1"},
		{"the baseline", func(r *run) {
			r.doc.Cards = r.doc.Cards[:15]
			for i := 15; i < cards; i++ {
				delete(r.contract.Finishes, 100+i)
			}
			r.contract.Carried, r.contract.Split.Products = 15, 15
		}, "against: refusing to publish: 15 cards, down from 30"},
	} {
		output := filepath.Join(t.TempDir(), "test.json")
		if err := os.WriteFile(output, []byte("the last build"), 0o600); err != nil {
			t.Fatal(err)
		}
		r := fresh(output)
		r.build.Against = baseline
		test.change(&r)
		err := r.publish()
		written, readErr := os.ReadFile(output)
		if readErr != nil {
			t.Fatal(readErr)
		}
		kept := string(written) == "the last build"
		switch {
		case test.refused == "" && (err != nil || kept):
			t.Errorf("%s: %v, last build kept %v; want it published", test.desc, err, kept)
		case test.refused != "" && (err == nil || !strings.HasPrefix(err.Error(), test.refused) || !kept):
			t.Errorf("%s: %v, last build kept %v; want a refusal starting %q", test.desc, err, kept, test.refused)
		}
	}
}

// TestRecountCountsTheSets pins that two groups folded onto one code are
// refused: every card still finds a set, and one of the sets is gone.
func TestRecountCountsTheSets(t *testing.T) {
	sets := map[string]*emit.Set{"AB": {Name: "Alpha"}}
	if err := (SetTally{Populated: 1}).recount(sets); err != nil {
		t.Errorf("one set for one group: %v", err)
	}
	if err := (SetTally{Populated: 2}).recount(sets); err == nil {
		t.Error("one set for two groups was published")
	}
}

// TestEncodeSpellsQuotesPlain pins that a published name holds the quotes a
// query types.
func TestEncodeSpellsQuotesPlain(t *testing.T) {
	buf := (&Build{}).Encode(&emit.Datastore{Cards: []*emit.Card{{ID: "1", Name: "Ra\u2019s \u201cSun\u201d"}}})
	var whole struct {
		Data struct {
			Cards []struct {
				Name string `json:"name"`
			} `json:"cards"`
		} `json:"data"`
	}
	if err := json.NewDecoder(bytes.NewReader(buf.Bytes())).Decode(&whole); err != nil {
		t.Fatal(err)
	}
	if got, want := whole.Data.Cards[0].Name, `Ra's "Sun"`; got != want {
		t.Errorf("published %q, want %q", got, want)
	}
}
