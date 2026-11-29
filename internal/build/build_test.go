package build

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/mtgban/datastore-gen/internal/emit"
	"github.com/mtgban/datastore-gen/internal/sealedids"
	"github.com/mtgban/datastore-gen/internal/validate"

	"github.com/mtgban/go-tcgplayer"
)

// singleTypes is what the tiny catalog files its cards under.
var singleTypes = []string{"Cards"}

// tinyCatalog holds one set with a priced card, an unpriced card and a box,
// a promo group with one card, and a group holding nothing.
func tinyCatalog() tcgplayer.CatalogDump {
	return tcgplayer.CatalogDump{
		Category: tcgplayer.Category{CategoryID: 99},
		Groups: []tcgplayer.Group{
			{GroupID: 1, Name: "Alpha", Abbreviation: "AB", PublishedOn: "2026-01-02T00:00:00"},
			{GroupID: 2, Name: "Alpha Promos", Abbreviation: "ABP", PublishedOn: "2026-02-03T00:00:00"},
			{GroupID: 3, Name: "Not Yet", Abbreviation: "NY"},
		},
		Products: []tcgplayer.Product{
			{ProductID: 900, Name: "Alpha Booster Box", GroupID: 1, ProductType: "Sealed Products", ImageURL: "https://tcgplayer-cdn.tcgplayer.com/product/900_200w.jpg"},
			{ProductID: 100, Name: "Ace", GroupID: 1, ProductType: "Cards"},
			{ProductID: 101, Name: "Deuce", GroupID: 1, ProductType: "Cards"},
			{ProductID: 200, Name: "Ace (Promo)", GroupID: 2, ProductType: "Cards"},
			{ProductID: 800, Name: "Alpha Tin", GroupID: 1, ProductType: "Sealed Products"},
		},
	}
}

// tinyPrintings sells the first card in two printings, the promo in one and
// the second card in none.
var tinyPrintings = map[int][]string{
	100: {"Normal", "Foil"},
	200: {"Foil"},
}

// logged runs f and returns what it logged, without the timestamps.
func logged(t *testing.T, f func()) string {
	t.Helper()
	var buf bytes.Buffer
	flags, out := log.Flags(), log.Writer()
	log.SetFlags(0)
	log.SetOutput(&buf)
	defer func() {
		log.SetFlags(flags)
		log.SetOutput(out)
	}()
	f()
	return buf.String()
}

func TestStartParsesTheCommonFlags(t *testing.T) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	own := fs.String("own", "", "a builder's own upstream")
	b, err := start(Game{Category: 99}, fs, []string{
		"-own", "x", "-tcg-catalog", "c.json", "-o", "out.json", "-upstream-cache", "cache",
		"-against", "base.json", "-against-tolerance", "0.5", "-baseline-fit", "fit.json",
		"-sealed-ids", "ids.json",
	})
	if err != nil {
		t.Fatal(err)
	}
	if *own != "x" || b.CatalogPath != "c.json" || b.Output != "out.json" || b.UpstreamCache != "cache" ||
		b.Against != "base.json" || b.Tolerance != 0.5 || b.BaselineFit != "fit.json" || b.SealedIDsPath != "ids.json" {
		t.Errorf("parsed %+v, own %q", b, *own)
	}
	if usage := fs.Lookup("tcg-catalog").Usage; !strings.Contains(usage, "category 99") {
		t.Errorf("-tcg-catalog usage %q names no category", usage)
	}
	if def := fs.Lookup("against-tolerance").DefValue; def != "0.01" {
		t.Errorf("-against-tolerance defaults to %s", def)
	}
}

func TestStartRefusesABuildWithNoCatalog(t *testing.T) {
	for _, test := range []struct {
		carries, want string
	}{
		{"", "the dump carries the printings and the ids"},
		{"the product ids", "the dump carries the product ids"},
	} {
		fs := flag.NewFlagSet("test", flag.ContinueOnError)
		_, err := start(Game{Category: 99, Carries: test.carries}, fs, nil)
		if err == nil || !strings.HasSuffix(err.Error(), test.want) {
			t.Errorf("Carries %q: %v, want a refusal ending %q", test.carries, err, test.want)
		}
	}
}

func TestReadCatalog(t *testing.T) {
	data, err := json.Marshal(tinyCatalog())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "catalog.json")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	b := &Build{Game: Game{Category: 99}, CatalogPath: path}
	catalog := b.ReadCatalog()
	if len(catalog.Groups) != 3 || len(catalog.Products) != 5 {
		t.Errorf("read %d groups, %d products", len(catalog.Groups), len(catalog.Products))
	}
	got := logged(t, func() { LogCatalogf(&catalog, "; upstream: %d cards", 7) })
	if want := "catalog: 3 groups, 5 products; upstream: 7 cards\n"; got != want {
		t.Errorf("logged %q, want %q", got, want)
	}
}

func TestSplitProducts(t *testing.T) {
	catalog := tinyCatalog()
	split := SplitProducts(&catalog, singleTypes, tinyPrintings)
	ids := func(products []tcgplayer.Product) []int {
		var out []int
		for _, p := range products {
			out = append(out, p.ProductID)
		}
		return out
	}
	if split.Products != 5 {
		t.Errorf("Products = %d", split.Products)
	}
	if got := ids(split.Cards); !slices.Equal(got, []int{100, 200}) {
		t.Errorf("Cards = %v, want the priced singles in catalog order", got)
	}
	if got := ids(split.Sealed); !slices.Equal(got, []int{900, 800}) {
		t.Errorf("Sealed = %v, want everything not a single, in catalog order", got)
	}
	if want := []string{`"Deuce" (101)`}; !slices.Equal(split.Unpriced, want) {
		t.Errorf("Unpriced = %q, want %q", split.Unpriced, want)
	}
	got := logged(t, func() { split.LogUnpriced("English sku") })
	if want := "unpriced: 1 card products TCGplayer sells no English sku for yet, carried once it does: \"Deuce\" (101)\n"; got != want {
		t.Errorf("logged %q, want %q", got, want)
	}
	if got := logged(t, func() { Split{}.LogUnpriced("sku") }); got != "" {
		t.Errorf("nothing unpriced logged %q", got)
	}
}

func TestCoverage(t *testing.T) {
	catalog := tinyCatalog()
	finishes := Coverage(&catalog, singleTypes, tinyPrintings)
	if !maps.EqualFunc(finishes, tinyPrintings, slices.Equal) {
		t.Errorf("Coverage = %v, want every priced single's printings", finishes)
	}
	got := logged(t, func() { LogCoverage(1, finishes) })
	if want := "coverage: 1 of 2 catalog card products carried, 1 skipped\n"; got != want {
		t.Errorf("logged %q, want %q", got, want)
	}
}

func TestSets(t *testing.T) {
	catalog := tinyCatalog()
	codes := emit.SetCodes(catalog.Groups)
	sets, tally := Sets(&catalog, codes, func(g tcgplayer.Group) bool { return strings.Contains(g.Name, "Promos") })
	want := map[string]emit.Set{
		"AB":  {Name: "Alpha", ReleaseDate: "2026-01-02"},
		"ABP": {Name: "Alpha Promos", ReleaseDate: "2026-02-03", Type: "promo"},
	}
	if !maps.EqualFunc(sets, want, func(got *emit.Set, want emit.Set) bool { return *got == want }) {
		t.Errorf("Sets = %v, want %v", sets, want)
	}
	if tally != (SetTally{Populated: 2, Promo: 1, Empty: 1}) {
		t.Errorf("tally = %+v", tally)
	}
	logs := logged(t, func() { tally.Log(sets) })
	if want := "promotional sets: 1 of 2\nsets: 1 empty groups hold no product and are skipped\n"; logs != want {
		t.Errorf("logged %q, want %q", logs, want)
	}
}

func TestSealedEntries(t *testing.T) {
	catalog := tinyCatalog()
	split := SplitProducts(&catalog, singleTypes, tinyPrintings)
	codes := emit.SetCodes(catalog.Groups)
	sealed := SealedEntries(split.Sealed, GroupShelf(GroupsByID(catalog.Groups), codes), strings.ToLower, nil)
	want := []emit.Sealed{
		{ID: "ab-800", Name: "Alpha Tin", SetCode: "AB", ReleaseDate: "2026-01-02", ExternalLinks: emit.Links{TCGPlayerID: 800}},
		{ID: "ab-900", Name: "Alpha Booster Box", SetCode: "AB", ReleaseDate: "2026-01-02",
			Image: emit.ImageURL("https://tcgplayer-cdn.tcgplayer.com/product/900_200w.jpg"), ExternalLinks: emit.Links{TCGPlayerID: 900}},
	}
	gotJSON, err := json.Marshal(sealed)
	if err != nil {
		t.Fatal(err)
	}
	wantJSON, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotJSON, wantJSON) {
		t.Errorf("SealedEntries = %v, want them in product id order: %v", sealed, want)
	}

	ids := readIDs(t, `{"AB": {
	  "Ace": {"tcgplayerProductId": "100", "mcmId": "731230"},
	  "Alpha Booster Box": {"tcgplayerProductId": "900", "mcmId": "731234"},
	  "Alpha Case": {"tcgplayerProductId": "12345", "mcmId": "731235"}
	}}`)
	sealed = SealedEntries(split.Sealed, GroupShelf(GroupsByID(catalog.Groups), codes), strings.ToLower, ids)
	want[0].Identifiers = map[string]string{"tcgplayerProductId": "800"}
	want[1].Identifiers = map[string]string{"tcgplayerProductId": "900", "mcmId": "731234"}
	wantJSON, err = json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if gotJSON, _ = json.Marshal(sealed); !bytes.Equal(gotJSON, wantJSON) {
		t.Errorf("SealedEntries with ids = %s, want %s", gotJSON, wantJSON)
	}
	got := logged(t, func() {
		sealed = CreatedSealed(sealed, ids, func(string) bool { return true }, strings.ToLower, nil, ProductIDs(catalog.Products))
	})
	if want := "sealed ids: 1 products the catalog no longer has: 12345\n" +
		"sealed ids: 1 listed products the catalog sells as cards: 100\n"; got != want {
		t.Errorf("logged %q, want %q", got, want)
	}
}

// readIDs writes body to a file and reads it as the ids file.
func readIDs(t *testing.T, body string) *sealedids.IDs {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sealed-ids.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	ids, err := sealedids.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func TestCreatedSealed(t *testing.T) {
	catalog := tinyCatalog()
	split := SplitProducts(&catalog, singleTypes, tinyPrintings)
	codes := emit.SetCodes(catalog.Groups)
	ids := readIDs(t, `{
	  "AB": {
	    "2024": {"csiId": "1"},
	    "Ace!": {"scgId": "2"},
	    "Alpha Bundle": {"cardtraderId": "3"},
	    "Alpha Tin": {"mcmId": "4"},
	    "alpha tin": {"mcmId": "41"},
	    "Alpha-Tin!": {"mcmId": "42"},
	    "Beta Case": {"mcmId": "5", "csiId": "6"},
	    "Beta-Case": {"mcmId": "7"},
	    "!!!": {"mcmId": "8"},
	    "Gamma Pack": {"csiId": "10"},
	    "P Sneaky": {"mcmId": "11"}
	  },
	  "AB-P": {"Sneaky": {"mcmId": "12"}},
	  "ZZ": {"Zeta Box": {"mcmId": "9"}}
	}`)
	sealed := SealedEntries(split.Sealed, GroupShelf(GroupsByID(catalog.Groups), codes), strings.ToLower, ids)
	known := func(code string) bool { return code == "AB" || code == "ABP" || code == "AB-P" }
	cardIDs := map[string]bool{"ab-ace": true}
	var got []*emit.Sealed
	logs := logged(t, func() {
		got = CreatedSealed(sealed, ids, known, strings.ToLower, cardIDs, ProductIDs(catalog.Products))
	})
	want := `sealed ids: 11 listed products not published: AB "!!!" (unusable name), AB "2024" (unusable name), ` +
		`AB "Ace!" (id taken), AB "Alpha Tin" (name taken), AB "Alpha-Tin!" (name taken), AB "Beta Case" (id taken), ` +
		`AB "Beta-Case" (id taken), AB "P Sneaky" (id taken), AB "alpha tin" (name taken), AB-P "Sneaky" (id taken) ` +
		"and 1 more\n"
	if logs != want {
		t.Errorf("logged %q, want %q", logs, want)
	}
	var order []string
	for _, entry := range got {
		order = append(order, entry.ID)
	}
	if want := []string{"ab-800", "ab-900", "ab-alpha-bundle", "ab-gamma-pack"}; !slices.Equal(order, want) {
		t.Fatalf("CreatedSealed ids = %v, want %v", order, want)
	}
	gotJSON, err := json.Marshal(got[2:])
	if err != nil {
		t.Fatal(err)
	}
	wantJSON := `[{"id":"ab-alpha-bundle","name":"Alpha Bundle","setCode":"AB","releaseDate":"","image":"","externalLinks":{},"identifiers":{"cardtraderId":"3"}},` +
		`{"id":"ab-gamma-pack","name":"Gamma Pack","setCode":"AB","releaseDate":"","image":"","externalLinks":{},"identifiers":{"csiId":"10"}}]`
	if string(gotJSON) != wantJSON {
		t.Errorf("created entries = %s, want %s", gotJSON, wantJSON)
	}

	if got := logged(t, func() { CreatedSealed(nil, nil, known, strings.ToLower, nil, nil) }); got != "" {
		t.Errorf("no ids logged %q", got)
	}
}

// TestCreatedSealedSetsAsideEveryCollider pins that list-only products
// minting one id are all set aside, whichever sorts first, so adding a
// name never moves an id from one product to another.
func TestCreatedSealedSetsAsideEveryCollider(t *testing.T) {
	known := func(string) bool { return true }
	published := func(body string) []string {
		var out []string
		logged(t, func() {
			for _, entry := range CreatedSealed(nil, readIDs(t, body), known, strings.ToLower, nil, nil) {
				out = append(out, entry.ID+" "+entry.Name)
			}
		})
		return out
	}
	if got := published(`{"AB": {"Alpha Bundle": {"mcmId": "1"}}}`); !slices.Equal(got, []string{"ab-alpha-bundle Alpha Bundle"}) {
		t.Fatalf("alone: %v", got)
	}
	// One collider sorts before "Alpha Bundle", the other after it.
	for _, collider := range []string{"ALPHA BUNDLE", "Alpha-Bundle"} {
		body := `{"AB": {"Alpha Bundle": {"mcmId": "1"}, "` + collider + `": {"mcmId": "2"}}}`
		if got := published(body); len(got) != 0 {
			t.Errorf("with %q: published %v, want both set aside", collider, got)
		}
	}
}

// TestCreatedSealedSlugsTheCatalogName pins the name guard on a catalog
// name that differs from the listed one only in punctuation a slug drops,
// a curly apostrophe among it.
func TestCreatedSealedSlugsTheCatalogName(t *testing.T) {
	sealed := []*emit.Sealed{{ID: "ab-900", Name: "Ace's Box", SetCode: "AB", ExternalLinks: emit.Links{TCGPlayerID: 900}}}
	ids := readIDs(t, `{"AB": {"Ace’s Box": {"mcmId": "1"}, "ACE'S BOX!": {"mcmId": "2"}}, "ABP": {"Ace's Box": {"mcmId": "3"}}}`)
	var got []*emit.Sealed
	logs := logged(t, func() { got = CreatedSealed(sealed, ids, func(string) bool { return true }, strings.ToLower, nil, nil) })
	if len(got) != 2 || got[1].ID != "abp-ace-s-box" {
		t.Errorf("published %v, want the ABP product alone beside the catalog's", got)
	}
	if want := `sealed ids: 2 listed products not published: AB "ACE'S BOX!" (name taken), AB "Ace’s Box" (name taken)` + "\n"; logs != want {
		t.Errorf("logged %q, want %q", logs, want)
	}
}

func TestCapped(t *testing.T) {
	var items []string
	for i := range 12 {
		items = append(items, strconv.Itoa(i))
	}
	if got, want := Capped(items[:10]), "0, 1, 2, 3, 4, 5, 6, 7, 8, 9"; got != want {
		t.Errorf("Capped(10) = %q, want %q", got, want)
	}
	if got, want := Capped(items), "0, 1, 2, 3, 4, 5, 6, 7, 8, 9 and 2 more"; got != want {
		t.Errorf("Capped(12) = %q, want %q", got, want)
	}
}

func TestSealedIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sealed-ids.json")
	if err := os.WriteFile(path, []byte(`{"AB": {"Box": {"mcmId": "7"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var ids *sealedids.IDs
	got := logged(t, func() { ids = (&Build{SealedIDsPath: path}).SealedIDs() })
	if len(ids.Created()) != 1 {
		t.Errorf("SealedIDs().Created() = %v, want the one product", ids.Created())
	}
	if want := "sealed ids: read 1 products, 1 of them not sold by TCGplayer\n"; got != want {
		t.Errorf("logged %q, want %q", got, want)
	}
	got = logged(t, func() { ids = (&Build{}).SealedIDs() })
	if ids != nil || got != "" {
		t.Errorf("no flag: SealedIDs() = %v and logged %q, want nil and nothing", ids, got)
	}

	body := `{"AB": {"Box": {"tcgplayerProductId": "5", "mcmId": " 7", "ebayId": "8"}}}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	got = logged(t, func() { ids = (&Build{SealedIDsPath: path}).SealedIDs() })
	want := "sealed ids: read 1 products, 0 of them not sold by TCGplayer\n" +
		`sealed ids: 2 identifiers dropped, an unknown name or a store id empty or padded: AB "Box" ebayId, AB "Box" mcmId` + "\n"
	if ids == nil || got != want {
		t.Errorf("logged %q, want %q", got, want)
	}
}

func TestSealedIDsBadFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sealed-ids.json")
	if err := os.WriteFile(path, []byte(`{"AB": {"Box": {"mcmId": 7}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	b := &Build{SealedIDsPath: path}
	var ids *sealedids.IDs
	got := logged(t, func() { ids = b.SealedIDs() })
	if ids != nil {
		t.Errorf("SealedIDs() = %v, want nil", ids)
	}
	if !strings.HasPrefix(got, "sealed ids: ") || !strings.HasSuffix(got, "; building without store ids\n") ||
		strings.Count(got, "\n") != 1 {
		t.Errorf("logged %q, want one line saying the build goes on without store ids", got)
	}
	if again := logged(t, func() { ids = b.SealedIDs() }); again != "" || ids != nil {
		t.Errorf("second call logged %q and returned %v, want the file read once", again, ids)
	}
}

// TestSealedContract pins the sealed recount with one created product
// published: the catalog's two sealed and that one, no fewer and no more.
func TestSealedContract(t *testing.T) {
	catalog := tinyCatalog()
	split := SplitProducts(&catalog, singleTypes, tinyPrintings)
	c := Contract{Split: split, Carried: len(split.Cards), Created: 1}
	for _, test := range []struct {
		counted int
		ok      bool
	}{{2, false}, {3, true}, {4, false}} {
		if err := c.checkSealed(test.counted); (err == nil) != test.ok {
			t.Errorf("%d sealed with 2 in the catalog and 1 created: %v", test.counted, err)
		}
	}
}

// TestPublish builds the tiny catalog's datastore end to end and reads back
// what was written.
func TestPublish(t *testing.T) {
	catalog := tinyCatalog()
	codes := emit.SetCodes(catalog.Groups)
	split := SplitProducts(&catalog, singleTypes, tinyPrintings)
	finishes := Coverage(&catalog, singleTypes, tinyPrintings)
	sets, _ := Sets(&catalog, codes, func(tcgplayer.Group) bool { return false })
	sealed := SealedEntries(split.Sealed, GroupShelf(GroupsByID(catalog.Groups), codes), strings.ToLower, nil)
	var cards []*emit.Card
	for _, product := range split.Cards {
		for _, finish := range tinyPrintings[product.ProductID] {
			cards = append(cards, &emit.Card{
				ID:            emit.IDBase("1", product.ProductID) + emit.FinishSuffix(finish),
				Name:          product.Name,
				Number:        "1",
				SetCode:       codes[product.GroupID],
				Rarity:        "Rare",
				Finish:        finish,
				Image:         "https://tcgplayer-cdn.tcgplayer.com/product/100_400w.jpg",
				ExternalLinks: emit.Links{TCGPlayerID: product.ProductID},
			})
		}
	}
	properties := map[string][]string{"rarity": {"Rare"}}

	output := filepath.Join(t.TempDir(), "test.json")
	b := &Build{
		Game: Game{
			Category: 99,
			Rules:    validate.Rules{Game: "test", Identity: []string{"name", "number", "setCode", "rarity", "finish"}},
		},
		Output: output,
	}
	got := logged(t, func() {
		b.Publish(&emit.Datastore{Game: "test", Properties: properties, Sets: sets, Cards: cards, Sealed: sealed},
			Contract{Finishes: finishes, Split: split, Carried: len(split.Cards)})
	})
	if want := "validated: 2 sets, 3 cards, 2 sealed\n"; !strings.HasSuffix(got, want) {
		t.Errorf("logged %q, want it to end %q", got, want)
	}

	f, err := os.Open(output)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := emit.Unwrap(data)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Game       string              `json:"game"`
		Sets       map[string]any      `json:"sets"`
		Cards      []map[string]any    `json:"cards"`
		Sealed     []map[string]any    `json:"sealed"`
		Properties map[string][]string `json:"properties"`
	}
	if err := json.Unmarshal(payload, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Game != "test" || len(doc.Sets) != 2 || len(doc.Cards) != 3 || len(doc.Sealed) != 2 ||
		!maps.EqualFunc(doc.Properties, properties, slices.Equal) {
		t.Errorf("wrote game %q, %d sets, %d cards, %d sealed, properties %v",
			doc.Game, len(doc.Sets), len(doc.Cards), len(doc.Sealed), doc.Properties)
	}

	// Every card carries the ids its links hold, and a quiet build says nothing of them.
	if strings.Contains(got, "identifiers:") {
		t.Errorf("logged %q, want no identifiers line", got)
	}
	for _, card := range doc.Cards {
		links, _ := card["externalLinks"].(map[string]any)
		ids, _ := card["identifiers"].(map[string]any)
		if want := fmt.Sprint(links["tcgPlayerId"]); ids["tcgplayerProductId"] != want || len(ids) != 1 {
			t.Errorf("card %v identifiers %v, links %v", card["id"], ids, links)
		}
	}

	// A card whose list holds two ids is named in one line, and publishes the first.
	crowded := *cards[0]
	crowded.ExternalLinks.FormerTCGPlayerIDs = []int{11, 12}
	withCrowded := slices.Clone(cards)
	withCrowded[0] = &crowded
	got = logged(t, func() {
		b.Publish(&emit.Datastore{Game: "test", Properties: properties, Sets: sets, Cards: withCrowded, Sealed: sealed},
			Contract{Finishes: finishes, Split: split, Carried: len(split.Cards)})
	})
	if want := "identifiers: 1 cards list more than one id, the first is published: " + crowded.ID + "\n"; strings.Count(got, "identifiers:") != 1 || !strings.Contains(got, want) {
		t.Errorf("logged %q, want one line %q", got, want)
	}
	if data, err = os.ReadFile(output); err != nil || !strings.Contains(string(data), `"formerTcgPlayerId":"11"`) {
		t.Errorf("crowded card did not publish its first id: %v", err)
	}

	// One created product published is counted beside the catalog's sealed.
	ids := readIDs(t, `{"AB": {"Alpha Case": {"mcmId": "7"}}}`)
	withCreated := &emit.Datastore{Game: "test", Properties: properties, Sets: sets, Cards: cards, Sealed: sealed}
	created := AddCreated(withCreated, ids, strings.ToLower, ProductIDs(catalog.Products))
	if created != 1 {
		t.Fatalf("AddCreated = %d, want 1", created)
	}
	got = logged(t, func() {
		b.Publish(withCreated, Contract{Finishes: finishes, Split: split, Carried: len(split.Cards), Created: created})
	})
	if want := "validated: 2 sets, 3 cards, 3 sealed\n"; !strings.HasSuffix(got, want) {
		t.Errorf("logged %q, want it to end %q", got, want)
	}
}

// TestCheckSealed pins the recount Lorcana's and Riftbound's tails call:
// the catalog's sealed and the created ones, no fewer and no more.
func TestCheckSealed(t *testing.T) {
	for _, test := range []struct {
		counted int
		ok      bool
	}{{5, false}, {6, true}, {7, false}} {
		if err := CheckSealed(test.counted, 5, 1); (err == nil) != test.ok {
			t.Errorf("%d sealed with 5 in the catalog and 1 created: %v", test.counted, err)
		}
	}
	if err := CheckSealed(5, 5, 0); err != nil {
		t.Errorf("no sealed ids: %v", err)
	}
}

func TestItemIDs(t *testing.T) {
	got := ItemIDs([]any{
		map[string]any{"id": "unl-131-219", "printings": []emit.Printing{{Finish: "Normal", ID: "unl-131-219"}, {Finish: "Foil", ID: "unl-131-219_foil"}}},
		map[string]any{"id": float64(1951), "printings": []any{map[string]any{"id": "1951_coldfoil"}}},
		map[string]any{"id": -714954},
		"not an item",
	})
	want := map[string]bool{"unl-131-219": true, "unl-131-219_foil": true, "1951": true, "1951_coldfoil": true, "-714954": true}
	if !maps.Equal(got, want) {
		t.Errorf("ItemIDs = %v, want %v", got, want)
	}
}

// TestAddCreated pins what AddCreated reads off the document: its sets, as
// they stand after the empty ones are dropped, and its cards' ids.
func TestAddCreated(t *testing.T) {
	doc := func() *emit.Datastore {
		return &emit.Datastore{
			Sets:   map[string]*emit.Set{"AB": {Name: "Alpha"}},
			Cards:  []*emit.Card{{ID: "ab-ace", Name: "Ace", SetCode: "AB"}},
			Sealed: []*emit.Sealed{{ID: "ab-900", Name: "Alpha Booster Box", SetCode: "AB", ExternalLinks: emit.Links{TCGPlayerID: 900}}},
		}
	}
	ids := readIDs(t, `{
	  "AB": {"Ace": {"mcmId": "1"}, "Alpha Bundle": {"mcmId": "2"}},
	  "ABP": {"Alpha Case": {"mcmId": "3"}}
	}`)
	d := doc()
	var created int
	got := logged(t, func() { created = AddCreated(d, ids, strings.ToLower, nil) })
	if created != 1 || len(d.Sealed) != 2 || d.Sealed[1].ID != "ab-alpha-bundle" {
		t.Errorf("AddCreated = %d, sealed %v, want ab-alpha-bundle alone added", created, d.Sealed)
	}
	if want := `sealed ids: 2 listed products not published: AB "Ace" (id taken), ABP "Alpha Case" (unknown set)` + "\n"; got != want {
		t.Errorf("logged %q, want %q", got, want)
	}

	d = doc()
	if got := logged(t, func() { created = AddCreated(d, nil, strings.ToLower, nil) }); created != 0 || len(d.Sealed) != 1 || got != "" {
		t.Errorf("no ids: AddCreated = %d, sealed %v, logged %q", created, d.Sealed, got)
	}
}

// TestEncodeKeepsSealedIdentifiers pins that a token set aside, which
// re-encodes the whole document, leaves every identifier the string it was.
func TestEncodeKeepsSealedIdentifiers(t *testing.T) {
	identifiers := map[string]string{"tcgplayerProductId": "900", "mcmId": "0731234", "csiId": "12345678901234567890"}
	doc := &emit.Datastore{
		Game: "test",
		Sets: map[string]*emit.Set{"AB": {Name: "Alpha"}},
		Cards: []*emit.Card{{ID: "1_100", Name: "Ace", SetCode: "AB", Rarity: "Rare", Finish: "Normal",
			PromoTypes: []string{"Not A Slug"}, ExternalLinks: emit.Links{TCGPlayerID: 100}}},
		Sealed: []*emit.Sealed{
			{ID: "ab-900", Name: "Box", SetCode: "AB", ExternalLinks: emit.Links{TCGPlayerID: 900}, Identifiers: identifiers},
			{ID: "ab-case", Name: "Case", SetCode: "AB", Identifiers: map[string]string{"scgId": "1e5"}},
		},
	}
	var buf *bytes.Buffer
	logs := logged(t, func() { buf = (&Build{}).Encode(doc) })
	if !strings.Contains(logs, "vocabulary:") {
		t.Fatalf("logged %q, want a token set aside", logs)
	}
	payload, err := emit.Unwrap(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Cards  []map[string]any `json:"cards"`
		Sealed []struct {
			Identifiers map[string]string `json:"identifiers"`
		} `json:"sealed"`
	}
	if err := json.Unmarshal(payload, &got); err != nil {
		t.Fatalf("identifiers no longer strings: %v", err)
	}
	if _, kept := got.Cards[0]["promoTypes"]; kept {
		t.Errorf("token not set aside: %v", got.Cards[0])
	}
	if len(got.Sealed) != 2 || !maps.Equal(got.Sealed[0].Identifiers, identifiers) ||
		!maps.Equal(got.Sealed[1].Identifiers, map[string]string{"scgId": "1e5"}) {
		t.Errorf("sealed identifiers = %+v", got.Sealed)
	}
}

func TestProductIDs(t *testing.T) {
	catalog := tinyCatalog()
	want := map[int]bool{900: true, 100: true, 101: true, 200: true, 800: true}
	if got := ProductIDs(catalog.Products); !maps.Equal(got, want) {
		t.Errorf("ProductIDs = %v, want %v", got, want)
	}
}
