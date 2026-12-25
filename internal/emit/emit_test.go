package emit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mtgban/go-tcgplayer"
)

// sameJSON reports whether two decoded documents encode to the same bytes;
// encoding/json writes map keys in sorted order.
func sameJSON(a, b any) bool {
	left, err := json.Marshal(a)
	if err != nil {
		return false
	}
	right, err := json.Marshal(b)
	if err != nil {
		return false
	}
	return bytes.Equal(left, right)
}

// TestFinishSuffixIsDerived pins that nothing about a category's printings
// is written here. TCGplayer names them, adds to them and renames them, and
// every one has to reach an id without a release: the plain printing takes
// the bare id and every other takes its own name.
func TestFinishSuffixIsDerived(t *testing.T) {
	for _, test := range []struct{ in, want string }{
		// The one convention: TCGplayer calls a plain printing "Normal"
		// in every category.
		{"Normal", ""},
		{"normal", ""},
		{"Foil", "_foil"},
		{"Holofoil", "_holofoil"},
		{"Reverse Holofoil", "_reverseholofoil"},
		{"1st Edition", "_1stedition"},
		{"Cold Foil", "_coldfoil"},
		// A printing the category has yet to grow
		{"Prismatic Foil", "_prismaticfoil"},
		{"", ""},
	} {
		if got := FinishSuffix(test.in); got != test.want {
			t.Errorf("FinishSuffix(%q) = %q, want %q", test.in, got, test.want)
		}
	}
}

// TestPlainPrintingComesFromTheCatalog pins that the printing taking the
// bare id is read off the dump, and that a category selling none - Yu-Gi-Oh
// prices by print run and calls no printing plain - says so rather than
// inventing one.
func TestPlainPrintingComesFromTheCatalog(t *testing.T) {
	with := &tcgplayer.CatalogDump{Printings: []tcgplayer.Printing{
		{Name: "Holofoil"}, {Name: "Normal"},
	}}
	if got := PlainPrinting(with); got != "Normal" {
		t.Errorf("PlainPrinting = %q, want Normal", got)
	}
	without := &tcgplayer.CatalogDump{Printings: []tcgplayer.Printing{
		{Name: "1st Edition"}, {Name: "Unlimited"},
	}}
	if got := PlainPrinting(without); got != "" {
		t.Errorf("PlainPrinting = %q, want none", got)
	}
}

// TestOrderedFinishesFollowsTheCatalog pins that a product's entries come
// out in the order TCGplayer displays the category's printings, with the
// name settling a tie.
func TestOrderedFinishesFollowsTheCatalog(t *testing.T) {
	rank := map[string]int{"Normal": 1, "Holofoil": 2, "Alpha Foil": 2, "Prismatic Foil": 9}
	got := OrderedFinishes([]string{"Prismatic Foil", "Holofoil", "Alpha Foil", "Normal"}, rank)
	want := []string{"Normal", "Alpha Foil", "Holofoil", "Prismatic Foil"}
	if !slices.Equal(got, want) {
		t.Errorf("OrderedFinishes = %v, want %v", got, want)
	}
}

// TestPromoSlugKeepsLettersAndDigits pins the one spelling a token has: lower
// case, letters and digits, nothing else - the same spelling a finish takes
// in an id, which the builders used to spell with a regular expression and
// a rune filter respectively.
func TestPromoSlugKeepsLettersAndDigits(t *testing.T) {
	for _, test := range []struct{ in, want string }{
		{"Pokemon Center Exclusive", "pokemoncenterexclusive"},
		{"Non-Holo", "nonholo"},
		{"SWSH287-290", "swsh287290"},
		{"Rocket's Secret Machine", "rocketssecretmachine"},
		{"Pokémon GO", "pokmongo"},
		{"", ""},
	} {
		if got := PromoSlug(test.in); got != test.want {
			t.Errorf("PromoSlug(%q) = %q, want %q", test.in, got, test.want)
		}
		if got := FinishSlug(test.in); got != test.want {
			t.Errorf("FinishSlug(%q) = %q, want %q", test.in, got, test.want)
		}
	}
}

// TestPlainQuotesRewritesTheEncodedDocument pins that the typographic quotes
// are rewritten wherever the encoded document holds them, a key and a list
// among them, that the result still decodes, and that nothing else moves.
func TestPlainQuotesRewritesTheEncodedDocument(t *testing.T) {
	doc := map[string]any{
		"name":                "Rocket’s Hitmonchan",
		"promoTypes":          []string{"‘quoted’"},
		"Eustass“Captain”Kid": 7,
	}
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(doc); err != nil {
		t.Fatal(err)
	}
	PlainQuotes(&buf)
	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("rewritten document does not decode: %v", err)
	}
	want := map[string]any{
		"name":                "Rocket's Hitmonchan",
		"promoTypes":          []any{"'quoted'"},
		`Eustass"Captain"Kid`: float64(7),
	}
	if !sameJSON(got, want) {
		t.Errorf("PlainQuotes = %v, want %v", got, want)
	}
}

// TestImageURLTakesTheLargerRendition pins the one substitution, made once.
func TestImageURLTakesTheLargerRendition(t *testing.T) {
	in := "https://tcgplayer-cdn.tcgplayer.com/product/42382_200w.jpg"
	if got, want := ImageURL(in), "https://tcgplayer-cdn.tcgplayer.com/product/42382_400w.jpg"; got != want {
		t.Errorf("ImageURL = %q, want %q", got, want)
	}
	if got := ImageURL("plain.jpg"); got != "plain.jpg" {
		t.Errorf("ImageURL(plain.jpg) = %q", got)
	}
}

// TestFetchReadsAFileOrTheWire pins the two sides of a location: a path is
// read as it is, a URL is fetched as this build, named, and a status other
// than 200 is an error naming the location.
func TestFetchReadsAFileOrTheWire(t *testing.T) {
	path := filepath.Join(t.TempDir(), "held.json")
	if err := os.WriteFile(path, []byte(`{"held":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := Fetch(path); err != nil || string(got) != `{"held":true}` {
		t.Errorf("Fetch(file) = %q, %v", got, err)
	}
	var agent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agent = r.Header.Get("User-Agent")
		if r.URL.Path == "/missing" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"live":true}`))
	}))
	defer server.Close()
	if got, err := Fetch(server.URL + "/list"); err != nil || string(got) != `{"live":true}` {
		t.Errorf("Fetch(url) = %q, %v", got, err)
	}
	if !strings.HasPrefix(agent, "datastore-gen/") {
		t.Errorf("fetched as %q, want this build named", agent)
	}
	if _, err := Fetch(server.URL + "/missing"); err == nil || !strings.HasSuffix(err.Error(), ": HTTP 404") {
		t.Errorf("Fetch(missing) = %v, want the status named", err)
	}
}

// TestEnvelopeShape pins the shape every builder now publishes: meta names
// the build date and the schema version and nothing else, and data carries
// the payload exactly as given - encoding the result and reading "data"
// back off it is how every dual-shape reader in this migration finds it.
// meta is encoded first, which is why Envelope returns a struct: a reader
// that wants the version before decoding fourteen megabytes has to meet it
// first, and a map would sort "data" ahead of it.
func TestEnvelopeShape(t *testing.T) {
	got := Envelope("2026-09-14", map[string]any{"sets": "x"})

	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Meta struct {
			Date    string `json:"date"`
			Version string `json:"version"`
		} `json:"meta"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Meta.Date != "2026-09-14" || decoded.Meta.Version != SchemaVersion {
		t.Errorf("meta = %+v", decoded.Meta)
	}
	// meta leads, so a reader meets the version before the payload.
	if !bytes.HasPrefix(encoded, []byte(`{"meta":`)) {
		t.Errorf("document opens %.24q, want it to open with meta", encoded)
	}
	if !sameJSON(decoded.Data, map[string]any{"sets": "x"}) {
		t.Errorf("data = %v, want the payload unchanged", decoded.Data)
	}
}

// TestTodayIsYYYYMMDD pins the one shape meta.date may take.
func TestTodayIsYYYYMMDD(t *testing.T) {
	got := Today()
	if _, err := time.Parse("2006-01-02", got); err != nil {
		t.Errorf("Today() = %q: %v", got, err)
	}
}

// TestStringsOfReadsBothShapes pins the list before and after encoding, and
// that an empty string in it is nothing.
func TestStringsOfReadsBothShapes(t *testing.T) {
	if got := StringsOf([]string{"a", "b"}); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("StringsOf([]string) = %v", got)
	}
	if got := StringsOf([]any{"a", "", 3, "b"}); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("StringsOf([]any) = %v", got)
	}
	if got := StringsOf("a"); got != nil {
		t.Errorf("StringsOf(string) = %v, want nil", got)
	}
}

// TestUnwrapRefusesAnythingButAnEnvelope holds the discriminator to "meta
// and data, both objects", and refuses every other document now that no
// datastore is published bare: a decoy "data" key, a null or a list under
// it, meta alone, and the bare shapes the games published before the
// envelope, Riftbound's and Lorcana's among them.
func TestUnwrapRefusesAnythingButAnEnvelope(t *testing.T) {
	got, err := Unwrap([]byte(`{"meta":{"date":"2026-09-14","version":"1"},"data":{"game":"pokemon"}}`))
	if err != nil || string(got) != `{"game":"pokemon"}` {
		t.Errorf("an envelope: Unwrap = %s, %v", got, err)
	}
	for _, document := range []string{
		`{"game":"pokemon","sets":{}}`,
		`{"game":"pokemon","data":{"x":1}}`,
		`{"meta":{"version":"1"},"game":"x"}`,
		`{"meta":{"version":"1"},"data":null}`,
		`{"meta":{"version":"1"},"data":"nope"}`,
		`{"meta":{"version":"1"},"data":[1]}`,
		`{"__N_SSG":true,"pageProps":{"page":{}}}`,
		`{"metadata":{"formatVersion":"2"},"cards":[]}`,
	} {
		if _, err := Unwrap([]byte(document)); !errors.Is(err, ErrNotEnvelope) {
			t.Errorf("%s: Unwrap error = %v, want ErrNotEnvelope", document, err)
		}
	}
}

// TestUnwrapRefusesAnotherSchema is what meta.version is written first for:
// a version this build does not know is refused, not decoded on the chance
// that data still reads.
func TestUnwrapRefusesAnotherSchema(t *testing.T) {
	document := []byte(`{"meta":{"date":"2026-09-14","version":"2"},"data":{"game":"pokemon"}}`)
	if _, err := Unwrap(document); !errors.Is(err, ErrUnknownSchema) {
		t.Errorf("Unwrap error = %v, want ErrUnknownSchema", err)
	}
	decoded := map[string]any{
		"meta": map[string]any{"version": "2"},
		"data": map[string]any{"game": "pokemon"},
	}
	if _, err := UnwrapDocument(decoded); !errors.Is(err, ErrUnknownSchema) {
		t.Errorf("UnwrapDocument error = %v, want ErrUnknownSchema", err)
	}
}

// TestUnwrapAgreesWithItself holds the two spellings to one rule, since a
// bytes reader and a decoded reader that disagreed would read one file two
// ways: both peel an envelope alike and both refuse anything else.
func TestUnwrapAgreesWithItself(t *testing.T) {
	for _, document := range []string{
		`{"meta":{"date":"d","version":"1"},"data":{"game":"pokemon"}}`,
		`{"game":"pokemon","sets":{}}`,
		`{"game":"pokemon","data":{"x":1}}`,
		`{"meta":{"version":"1"},"data":null}`,
	} {
		var whole map[string]any
		if err := json.Unmarshal([]byte(document), &whole); err != nil {
			t.Fatalf("decode %s: %v", document, err)
		}
		peeled, errBytes := Unwrap([]byte(document))
		asDocument, errDocument := UnwrapDocument(whole)
		if !errors.Is(errBytes, ErrNotEnvelope) || !errors.Is(errDocument, ErrNotEnvelope) {
			if errBytes != nil || errDocument != nil {
				t.Errorf("%s: Unwrap error %v, UnwrapDocument error %v", document, errBytes, errDocument)
				continue
			}
			var asBytes map[string]any
			if err := json.Unmarshal(peeled, &asBytes); err != nil {
				t.Fatalf("decode %s: %v", peeled, err)
			}
			if !sameJSON(asBytes, asDocument) {
				t.Errorf("%s: Unwrap = %v, UnwrapDocument = %v", document, asBytes, asDocument)
			}
		}
	}
}

// TestSharedIdentities holds the double-listing rule: a pair of products is
// counted once however many of its printings collide, a handful is
// published, and one past SharedIdentityLimit refuses the build.
func TestSharedIdentities(t *testing.T) {
	var s SharedIdentities
	for _, finish := range []string{"Normal", "Foil", "Normal"} {
		s.Add("product 1", "product 2", "Hizack|GD03-013|"+finish)
	}
	if len(s.pairs) != 1 {
		t.Errorf("one pair colliding in several printings counted %d times", len(s.pairs))
	}
	for i := 2; i <= SharedIdentityLimit; i++ {
		s.Add(fmt.Sprintf("product %d", 10*i), fmt.Sprintf("product %d", 10*i+1), "card")
	}
	if err := s.Check(); err != nil {
		t.Errorf("%d pairs refused: %v", SharedIdentityLimit, err)
	}
	s.Add("product 998", "product 999", "card")
	if err := s.Check(); err == nil {
		t.Errorf("%d pairs published", SharedIdentityLimit+1)
	}
}

// TestCoverageNamesTheLowestOffender pins the zero-skip check every builder
// runs: a product missing or extra is named lowest id first, and an exact
// match passes.
func TestCoverageNamesTheLowestOffender(t *testing.T) {
	want := map[int][]string{1: nil, 2: nil, 3: nil}
	if err := Coverage(map[int][]string{1: nil, 2: nil, 3: nil}, want); err != nil {
		t.Errorf("exact coverage refused: %v", err)
	}
	if err := Coverage(map[int][]string{1: nil}, want); err == nil || !strings.Contains(err.Error(), "2 catalog card products carry no entry, first is 2") {
		t.Errorf("missing products: %v", err)
	}
	if err := Coverage(map[int][]string{1: nil, 2: nil, 3: nil, 9: nil, 7: nil}, want); err == nil || !strings.Contains(err.Error(), "first is 7") {
		t.Errorf("extra products: %v", err)
	}
}

// TestReadCatalogRefusesAnotherGame pins that a dump of the wrong category
// stops a build before anything reads it.
func TestReadCatalogRefusesAnotherGame(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog.json")
	if err := os.WriteFile(path, []byte(`{"category":{"categoryId":91},"groups":[],"products":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadCatalog(path, 91); err != nil {
		t.Errorf("right category refused: %v", err)
	}
	if _, err := ReadCatalog(path, 86); err == nil || err.Error() != "category 91, want 86 (wrong game's dump)" {
		t.Errorf("wrong category: %v", err)
	}
}

// TestReadCatalogDropsRepeats pins that a product or group served twice is
// read once, as it was served first, in order, and that products with no id
// are all kept.
func TestReadCatalogDropsRepeats(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog.json")
	data := `{"category":{"categoryId":91},"groups":[{"groupId":1},{"groupId":1}],"products":[
		{"productId":5,"name":"Ace"},{"productId":6,"name":"Two"},{"productId":5,"name":"Ace (Again)"},{"productId":7,"name":"Two"},
		{"name":"Unnumbered"},{"name":"Unnumbered"}]}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog, err := ReadCatalog(path, 91)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, product := range catalog.Products {
		names = append(names, fmt.Sprintf("%d %s", product.ProductID, product.Name))
	}
	want := []string{"5 Ace", "6 Two", "7 Two", "0 Unnumbered", "0 Unnumbered"}
	if !slices.Equal(names, want) || len(catalog.Groups) != 1 {
		t.Errorf("products %q, %d groups; want %q, 1", names, len(catalog.Groups), want)
	}
}

// TestReadCatalogSetsAsideTheNameless pins that a product with no name is
// logged and left out, and every other one kept.
func TestReadCatalogSetsAsideTheNameless(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog.json")
	data := `{"category":{"categoryId":91},"products":[{"productId":5,"name":"Ace"},{"productId":6},{"productId":7,"name":" "},{"productId":8,"name":"Two"}]}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	said := capturedLog(t)
	catalog, err := ReadCatalog(path, 91)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Products) != 2 || catalog.Products[0].ProductID != 5 || catalog.Products[1].ProductID != 8 {
		t.Errorf("read %+v, want products 5 and 8", catalog.Products)
	}
	if want := "2 carry no name, set aside until they do: 6, 7"; !strings.Contains(said.String(), want) {
		t.Errorf("logged %q, want %q", said, want)
	}
}

// TestDropRepeatedFinishesKeepsTheFirst pins that a second card pricing a
// product's finish is dropped, the first kept whatever else it carries, and
// that cards no product prices, or pricing another finish, are kept.
func TestDropRepeatedFinishesKeepsTheFirst(t *testing.T) {
	card := func(id string, product int, finish string) *Card {
		return &Card{ID: id, Finish: finish, ExternalLinks: Links{TCGPlayerID: product}}
	}
	doc := Datastore{Cards: []*Card{
		card("a", 100, "Normal"), card("a_foil", 100, "Foil"), card("b", 100, "Normal"),
		card("m1", 0, "Normal"), card("m2", 0, "Normal"), card("c", 200, "Normal"),
	}}
	doc.DropRepeatedFinishes()
	var ids []string
	for _, c := range doc.Cards {
		ids = append(ids, c.ID)
	}
	if !slices.Equal(ids, []string{"a", "a_foil", "m1", "m2", "c"}) {
		t.Errorf("kept %v, want b alone dropped", ids)
	}
}

// TestDatastoreDropsEmptySets pins the typed document's drop, which reads
// the cards' and the sealed products' set codes alike.
func TestDatastoreDropsEmptySets(t *testing.T) {
	doc := Datastore{
		Sets:   map[string]*Set{"AB": {}, "BOX": {}, "NEXT": {}},
		Cards:  []*Card{{ID: "a", SetCode: "AB"}},
		Sealed: []*Sealed{{ID: "b", SetCode: "BOX"}},
	}
	doc.DropEmptySets()
	if _, kept := doc.Sets["NEXT"]; kept || len(doc.Sets) != 2 {
		t.Errorf("sets %v, want AB and BOX alone", doc.Sets)
	}
}

// TestDropEmptySetsKeepsWhatHoldsSomething pins that a set no card and no
// sealed product names is dropped, and one either names is kept.
func TestDropEmptySetsKeepsWhatHoldsSomething(t *testing.T) {
	sets := map[string]any{"AB": map[string]any{}, "BOX": map[string]any{}, "NEXT": map[string]any{}}
	cards := []any{map[string]any{"id": "a", "setCode": "AB"}}
	sealed := []*Sealed{{ID: "b", SetCode: "BOX"}}
	DropEmptySets(sets, SetsInUse(cards, sealed))
	if _, kept := sets["NEXT"]; kept || len(sets) != 2 {
		t.Errorf("sets %v, want AB and BOX alone", sets)
	}
}

// TestSetCodeOfFolds pins that a set code leaves a build folded up and in
// the shape a query can carry. A set code is a case-insensitive token to
// every reader of one: go-mtgban's GetSet, GetUUIDsInSet and
// GetSealedUUIDsInSet each fold the caller's spelling before the lookup, so
// a code that is not already folded is listed everywhere and found nowhere.
//
// TCGplayer abbreviates Gundam's Edition Beta "GD01_b", the one mixed-case
// abbreviation in category 86, and the "GD01-b" once minted from it took its
// set, its 83 cards and the two sealed products sold with them out of reach.
func TestSetCodeOfFolds(t *testing.T) {
	queryable := regexp.MustCompile(`^[A-Z0-9-]+$`)
	for _, test := range []struct{ in, want string }{
		{"GD01_b", "GD01-B"},
		{"GD01", "GD01"},
		{"gd01_b", "GD01-B"},
		{"GCG PR", "GCG-PR"},
		{"OP11 RE", "OP11-RE"},
		{"crz:gg", "CRZ-GG"},
		{"-EVX01-", "EVX01"},
		{"", ""},
	} {
		got := SetCodeOf(test.in)
		if got != test.want {
			t.Errorf("SetCodeOf(%q) = %q, want %q", test.in, got, test.want)
		}
		if got != "" && !queryable.MatchString(got) {
			t.Errorf("SetCodeOf(%q) = %q, which a query cannot carry", test.in, got)
		}
	}
}

// TestSetCodesKeepsTheFirstClaim pins that codes are claimed in group-id
// order, a later group under a taken code is suffixed with its id, and a
// group with no abbreviation is given one from its id.
func TestSetCodesKeepsTheFirstClaim(t *testing.T) {
	codes := SetCodes([]tcgplayer.Group{
		{GroupID: 30, Abbreviation: "GD01"},
		{GroupID: 10, Abbreviation: "gd01"},
		{GroupID: 20, Abbreviation: " "},
	})
	for _, want := range []struct {
		group int
		code  string
	}{
		{10, "GD01"},
		{20, "G20"},
		{30, "GD01-30"},
	} {
		if codes[want.group] != want.code {
			t.Errorf("group %d: %q, want %q", want.group, codes[want.group], want.code)
		}
	}
}

// TestSetCodesNeverStopsOnARepairedCode pins that a group whose own code is
// another's repaired one is still carried: group 3 finds both D23 and D23-3
// taken, so it is given D23-3-2, and every earlier claim stands.
func TestSetCodesNeverStopsOnARepairedCode(t *testing.T) {
	codes := SetCodes([]tcgplayer.Group{
		{GroupID: 1, Abbreviation: "D23"},
		{GroupID: 2, Abbreviation: "D23-3"},
		{GroupID: 3, Abbreviation: "D23"},
		{GroupID: 4, Abbreviation: "D23-3-2"},
	})
	for _, want := range []struct {
		group int
		code  string
	}{
		{1, "D23"},
		{2, "D23-3"},
		{3, "D23-3-2"},
		{4, "D23-3-2-4"},
	} {
		if codes[want.group] != want.code {
			t.Errorf("group %d: %q, want %q", want.group, codes[want.group], want.code)
		}
	}
	if got := FreeSetCode(map[string]bool{"X": true, "X-2": true}, "X"); got != "X-3" {
		t.Errorf("FreeSetCode: %q, want X-3", got)
	}
}

// TestSetCodesByRepairsTheHooksCode pins that the code a hook returns is
// claimed and repaired as an abbreviation is: one already taken is
// suffixed with the group id, and an empty one is minted from it.
func TestSetCodesByRepairsTheHooksCode(t *testing.T) {
	prefix := map[int]string{1: "LOB", 2: "LOB", 4: "PFX"}
	codes := SetCodesBy([]tcgplayer.Group{
		{GroupID: 4, Abbreviation: "XYZ"},
		{GroupID: 2, Abbreviation: "MRD"},
		{GroupID: 1, Abbreviation: "LOB"},
		{GroupID: 3, Abbreviation: "SRL"},
	}, func(g tcgplayer.Group) string { return prefix[g.GroupID] })
	for _, want := range []struct {
		group int
		code  string
	}{
		{1, "LOB"},
		{2, "LOB-2"},
		{3, "G3"},
		{4, "PFX"},
	} {
		if codes[want.group] != want.code {
			t.Errorf("group %d: %q, want %q", want.group, codes[want.group], want.code)
		}
	}
}

func TestHasDateReadsAMidnightStamp(t *testing.T) {
	for _, test := range []struct {
		publishedOn string
		want        bool
	}{
		{"2024-03-22T00:00:00", true},
		{"2026-10-01T17:14:22.183", false},
	} {
		if got := HasDate(tcgplayer.Group{PublishedOn: test.publishedOn}); got != test.want {
			t.Errorf("HasDate(%q) = %v, want %v", test.publishedOn, got, test.want)
		}
	}
}

func TestQueryNumberKeepsOneToken(t *testing.T) {
	for _, test := range []struct{ in, want string }{
		{"WTR040 // WTR039", "WTR040//WTR039"},
		{"PW 1", "PW1"},
		{" 128/202 ", "128/202"},
		{"", ""},
	} {
		if got := QueryNumber(test.in); got != test.want {
			t.Errorf("QueryNumber(%q) = %q, want %q", test.in, got, test.want)
		}
	}
}

func TestIDBaseSpellsTheNumberIntoTheID(t *testing.T) {
	for _, test := range []struct {
		number  string
		product int
		want    string
	}{
		{"GD01-001", 528, "gd01-001_528"},
		{"BP01/091", 713, "bp01-091_713"},
		{"", 42, "42"},
		{" -/ ", 42, "42"},
	} {
		if got := IDBase(test.number, test.product); got != test.want {
			t.Errorf("IDBase(%q, %d) = %q, want %q", test.number, test.product, got, test.want)
		}
	}
}

func TestLoweredAndMonth(t *testing.T) {
	if got := Lowered([]string{"Store Championship", "SDCC"}); !slices.Equal(got, []string{"store championship", "sdcc"}) {
		t.Errorf("Lowered = %q", got)
	}
	for _, test := range []struct {
		name string
		want int
	}{
		{"september", 9},
		{"September", 9},
		{"Sept", 0},
		{"", 0},
	} {
		if got := Month(test.name); got != test.want {
			t.Errorf("Month(%q) = %d, want %d", test.name, got, test.want)
		}
	}
}

// TestPrintingNamesFollowTheCatalogsOrder pins that a product's printings
// come in the order the catalog displays them, a shared displayOrder broken
// by name, each once however many skus carry it.
func TestPrintingNamesFollowTheCatalogsOrder(t *testing.T) {
	c := &tcgplayer.CatalogDump{
		Printings: []tcgplayer.Printing{
			{PrintingID: 1, Name: "Unlimited Edition Normal", DisplayOrder: 2},
			{PrintingID: 2, Name: "1st Edition Normal", DisplayOrder: 2},
			{PrintingID: 3, Name: "Normal", DisplayOrder: 1},
		},
		Products: []tcgplayer.Product{{ProductID: 7, Skus: []tcgplayer.SKU{
			{PrintingID: 1}, {PrintingID: 2}, {PrintingID: 1}, {PrintingID: 3}, {PrintingID: 99},
		}}},
	}
	want := []string{"Normal", "1st Edition Normal", "Unlimited Edition Normal"}
	if got := PrintingNames(c)[7]; !slices.Equal(got, want) {
		t.Errorf("PrintingNames = %q, want %q", got, want)
	}
}

// TestEnglishPrintingNamesCountOnlyEnglishSkus pins that a printing priced
// only in another language is not one the English product is sold in.
func TestEnglishPrintingNamesCountOnlyEnglishSkus(t *testing.T) {
	c := &tcgplayer.CatalogDump{
		Printings: []tcgplayer.Printing{
			{PrintingID: 1, Name: "Normal", DisplayOrder: 1},
			{PrintingID: 2, Name: "Holofoil", DisplayOrder: 2},
		},
		Products: []tcgplayer.Product{
			{ProductID: 7, Skus: []tcgplayer.SKU{{PrintingID: 2, LanguageID: 7}, {PrintingID: 1, LanguageID: 1}}},
			{ProductID: 8, Skus: []tcgplayer.SKU{{PrintingID: 2, LanguageID: 7}}},
		},
	}
	got := EnglishPrintingNames(c)
	if want := []string{"Normal"}; !slices.Equal(got[7], want) {
		t.Errorf("EnglishPrintingNames[7] = %q, want %q", got[7], want)
	}
	if len(got[8]) != 0 {
		t.Errorf("EnglishPrintingNames[8] = %q, want none", got[8])
	}
}

// TestProductLanguageNamesTheNonEnglishOnes pins that a product with an
// English sku is the English program, and another is named by its
// language, spelled the way the matcher tags it.
func TestProductLanguageNamesTheNonEnglishOnes(t *testing.T) {
	names := LanguageNames(&tcgplayer.CatalogDump{Languages: []tcgplayer.Language{
		{LanguageID: 1, Name: "English"}, {LanguageID: 5, Name: "Chinese (S)"}, {LanguageID: 7, Name: "Japanese"},
	}})
	for _, test := range []struct {
		skus []int
		want string
	}{
		{[]int{1, 7}, ""},
		{[]int{5}, "Chinese Simplified"},
		{[]int{7}, "Japanese"},
		{nil, ""},
	} {
		var skus []tcgplayer.SKU
		for _, id := range test.skus {
			skus = append(skus, tcgplayer.SKU{LanguageID: id})
		}
		if got := ProductLanguage(names, tcgplayer.Product{Skus: skus}); got != test.want {
			t.Errorf("ProductLanguage(%v) = %q, want %q", test.skus, got, test.want)
		}
	}
}

// TestAsList pins the list a datastore publishes beside a string field.
func TestAsList(t *testing.T) {
	entries := []any{
		map[string]any{"color": "Green;Red"},
		map[string]any{"attribute": "DARK"},
		map[string]any{"color": "Amber-Steel", "colors": []string{"Amber", "Steel"}},
		map[string]any{"color": ""},
	}
	AsList(entries[:1], "color", "colors")
	AsList(entries[1:2], "attribute", "attributes")
	AsList(entries[2:], "color", "colors")
	for i, want := range [][]string{{"Green", "Red"}, nil, {"Amber", "Steel"}, nil} {
		got, _ := entries[i].(map[string]any)["colors"].([]string)
		if !slices.Equal(got, want) {
			t.Errorf("entry %d lists colors %v, want %v", i, got, want)
		}
	}
	got, _ := entries[1].(map[string]any)["attributes"].([]string)
	if !slices.Equal(got, []string{"DARK"}) {
		t.Errorf("attributes %v, want [DARK]", got)
	}
}

// TestLists pins the list a card publishes beside its colour, pitch or
// attribute, and that a list already held is kept.
func TestLists(t *testing.T) {
	doc := Datastore{Cards: []*Card{
		{Color: "Green;Red"},
		{Attribute: "DARK"},
		{Pitch: "Red"},
		{Color: "Amber-Steel", Colors: []string{"Amber", "Steel"}},
		{},
	}}
	doc.Lists()
	for i, want := range [][]string{{"Green", "Red"}, nil, nil, {"Amber", "Steel"}, nil} {
		if got := doc.Cards[i].Colors; !slices.Equal(got, want) {
			t.Errorf("card %d lists colors %v, want %v", i, got, want)
		}
	}
	if got := doc.Cards[1].Attributes; !slices.Equal(got, []string{"DARK"}) {
		t.Errorf("attributes %v, want [DARK]", got)
	}
	if got := doc.Cards[2].Pitches; !slices.Equal(got, []string{"Red"}) {
		t.Errorf("pitches %v, want [Red]", got)
	}
}

// TestSpellRarities pins the name a code publishes as, read off the
// catalog's own table whichever way round it lists a rarity.
func TestSpellRarities(t *testing.T) {
	names := RarityNames([]tcgplayer.Rarity{
		{DisplayText: "Super Rare", DBValue: "SR"},
		{DisplayText: "SSS", DBValue: "Super Special Soul"},
		{DisplayText: "DON!!", DBValue: "DON!!"},
	})
	doc := Datastore{Cards: []*Card{
		{Rarity: "SR"}, {Rarity: "Super Special Soul"}, {Rarity: "DON!!"}, {Name: "no rarity"},
	}}
	doc.SpellRarities(names)
	for i, want := range []string{"Super Rare", "Super Special Soul", "DON!!", ""} {
		if got := doc.Cards[i].Rarity; got != want {
			t.Errorf("card %d publishes rarity %q, want %q", i, got, want)
		}
	}
}

// TestCardEncodesInDeclaredOrder pins what a card publishes when almost
// nothing is set: the five fields every card carries, in SPECIFICATIONS §2.2's
// order, and never an externalLinks key.
func TestCardEncodesInDeclaredOrder(t *testing.T) {
	got, err := json.Marshal(&Card{ID: "gd01-001", Name: "Gundam", SetCode: "GD01"})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":"gd01-001","name":"Gundam","setCode":"GD01","rarity":"","finish":""}`
	if string(got) != want {
		t.Errorf("encoded %s, want %s", got, want)
	}

	got, err = json.Marshal(&Card{ID: "a", ExternalLinks: Links{TCGPlayerID: 5}, Identifiers: map[string]string{"tcgplayerProductId": "5"}})
	if err != nil {
		t.Fatal(err)
	}
	want = `"identifiers":{"tcgplayerProductId":"5"}}`
	if !bytes.HasSuffix(got, []byte(want)) || bytes.Contains(got, []byte("externalLinks")) {
		t.Errorf("encoded %s, want it to end %s with no externalLinks", got, want)
	}
}

func TestLinksIdentifiers(t *testing.T) {
	links := Links{TCGPlayerID: 616528, CardmarketID: 7, CardTraderID: 9, FabID: "f", BandaiID: "b",
		KonamiID: 12345678, TcgdexID: "t", FormerTCGPlayerIDs: []int{5}}
	want := map[string]string{"tcgplayerProductId": "616528", "mcmId": "7", "cardtraderId": "9", "fabId": "f",
		"bandaiId": "b", "konamiId": "12345678", "tcgdexId": "t", "formerTcgPlayerId": "5"}
	got, crowded := links.Identifiers()
	if !maps.Equal(got, want) || crowded {
		t.Errorf("got %v crowded %v, want %v", got, crowded, want)
	}
	if got, crowded := (Links{}).Identifiers(); got != nil || crowded {
		t.Errorf("empty links gave %v, %v", got, crowded)
	}
	got, crowded = Links{FormerTCGPlayerIDs: []int{5, 6}}.Identifiers()
	if !maps.Equal(got, map[string]string{"formerTcgPlayerId": "5"}) || !crowded {
		t.Errorf("got %v crowded %v", got, crowded)
	}
}

func TestIdentifiersOf(t *testing.T) {
	want := map[string]string{"tcgplayerProductId": "616528", "mcmId": "7", "cardtraderId": "9",
		"tcgplayerAlternativeProductId": "650001", "mcmAlternativeId": "800001"}
	var decoded map[string]any
	body := `{"tcgPlayerId":616528,"tcgPlayerUrl":"u","cardmarketId":7,"cardTraderId":9,"tcgPlayerExtraIds":[650001],"cardmarketExtraIds":[800001]}`
	if err := json.Unmarshal([]byte(body), &decoded); err != nil {
		t.Fatal(err)
	}
	if got, crowded := IdentifiersOf(decoded); !maps.Equal(got, want) || crowded {
		t.Errorf("decoded: got %v crowded %v", got, crowded)
	}
	typed := map[string]any{"tcgPlayerId": 616528, "cardmarketId": int64(7), "cardTraderId": json.Number("9"),
		"tcgPlayerExtraIds": []int{650001}, "cardmarketExtraIds": []int{800001}, "other": "x"}
	if got, crowded := IdentifiersOf(typed); !maps.Equal(got, want) || crowded {
		t.Errorf("typed: got %v crowded %v", got, crowded)
	}
	big, _ := IdentifiersOf(map[string]any{"tcgPlayerId": float64(12345678901)})
	if !maps.Equal(big, map[string]string{"tcgplayerProductId": "12345678901"}) {
		t.Errorf("big: got %v", big)
	}
	for _, odd := range []any{json.Number("1e3"), json.Number("0.0"), json.Number("-5"), -5, int64(-5), float64(-5), 1.5, json.Number("1.5")} {
		if got, _ := IdentifiersOf(map[string]any{"tcgPlayerId": odd}); got != nil {
			t.Errorf("%#v: got %v, want no id", odd, got)
		}
	}
	empty := map[string]any{"tcgPlayerId": 0, "fabId": "", "tcgPlayerExtraIds": []any{}}
	if got, _ := IdentifiersOf(empty); got != nil {
		t.Errorf("empty: got %v", got)
	}
	got, crowded := IdentifiersOf(map[string]any{"tcgPlayerExtraIds": []any{float64(1), float64(2)}})
	if !maps.Equal(got, map[string]string{"tcgplayerAlternativeProductId": "1"}) || !crowded {
		t.Errorf("crowded: got %v crowded %v", got, crowded)
	}
	if got, crowded := IdentifiersOf(nil); got != nil || crowded {
		t.Errorf("nil: got %v, %v", got, crowded)
	}
}

func TestIdentify(t *testing.T) {
	d := &Datastore{Cards: []*Card{
		{ID: "a", ExternalLinks: Links{TCGPlayerID: 5}},
		{ID: "b"},
		{ID: "c", ExternalLinks: Links{FormerTCGPlayerIDs: []int{1, 2}}},
	}}
	crowded := d.Identify()
	if !slices.Equal(crowded, []string{"c"}) {
		t.Errorf("crowded %v", crowded)
	}
	if !maps.Equal(d.Cards[0].Identifiers, map[string]string{"tcgplayerProductId": "5"}) ||
		d.Cards[1].Identifiers != nil ||
		!maps.Equal(d.Cards[2].Identifiers, map[string]string{"formerTcgPlayerId": "1"}) {
		t.Errorf("identifiers %v %v %v", d.Cards[0].Identifiers, d.Cards[1].Identifiers, d.Cards[2].Identifiers)
	}
}

// TestSealedIdentifiers pins the identifiers object as the last field and
// no externalLinks, and its absence when a product has no ids.
func TestSealedIdentifiers(t *testing.T) {
	with := Sealed{
		ExternalLinks: Links{TCGPlayerID: 5},
		Identifiers:   map[string]string{"tcgplayerProductId": "5", "mcmId": "7"},
	}
	encoded, err := json.Marshal(with)
	if err != nil {
		t.Fatal(err)
	}
	want := `"image":"","identifiers":{"mcmId":"7","tcgplayerProductId":"5"}}`
	if !bytes.HasSuffix(encoded, []byte(want)) {
		t.Errorf("encoded %s, want it to end %s", encoded, want)
	}

	encoded, err = json.Marshal(Sealed{ExternalLinks: Links{TCGPlayerID: 5}})
	if err != nil {
		t.Fatal(err)
	}
	want = `{"id":"","name":"","setCode":"","releaseDate":"","image":""}`
	if string(encoded) != want {
		t.Errorf("encoded %s, want %s", encoded, want)
	}
}

func TestIdentifySealed(t *testing.T) {
	d := &Datastore{Sealed: []*Sealed{
		{ID: "a", ExternalLinks: Links{TCGPlayerID: 5}},
		{ID: "b", Identifiers: map[string]string{"mcmId": "7"}},
		{ID: "c", ExternalLinks: Links{TCGPlayerID: 6}, Identifiers: map[string]string{"tcgplayerProductId": "60", "mcmId": "8"}},
		{ID: "d", ExternalLinks: Links{TCGPlayerID: 9}, Identifiers: map[string]string{"mcmId": "9"}},
	}}
	d.Identify()
	for i, want := range []map[string]string{
		{"tcgplayerProductId": "5"},
		{"mcmId": "7"},
		{"tcgplayerProductId": "6", "mcmId": "8"},
		{"tcgplayerProductId": "9", "mcmId": "9"},
	} {
		if got := d.Sealed[i].Identifiers; !maps.Equal(got, want) {
			t.Errorf("sealed %s identifiers %v, want %v", d.Sealed[i].ID, got, want)
		}
	}
}
