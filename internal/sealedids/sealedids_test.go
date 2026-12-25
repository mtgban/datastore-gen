package sealedids

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// example is the shape mtgban/non-mtg-sealed publishes: one product
// TCGplayer sells and one it does not.
const example = `{
  "ROF": {
    "Rise of the Floodborn Booster Box": {"tcgplayerProductId": "543210", "mcmId": "731234", "csiId": "390123"},
    "Rise of the Floodborn Booster Box (Japanese)": {"mcmId": "745678"}
  }
}`

// readString writes body to a file and reads it back.
func readString(t *testing.T, body string) (*IDs, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ids.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return Read(path)
}

func mustRead(t *testing.T, body string) *IDs {
	t.Helper()
	ids, err := readString(t, body)
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func TestReadIdentifiers(t *testing.T) {
	ids := mustRead(t, example)
	want := map[string]string{"tcgplayerProductId": "543210", "mcmId": "731234", "csiId": "390123"}
	if got := ids.Identifiers(543210); !maps.Equal(got, want) {
		t.Errorf("Identifiers(543210) = %v, want %v", got, want)
	}
	want = map[string]string{"tcgplayerProductId": "1"}
	if got := ids.Identifiers(1); !maps.Equal(got, want) {
		t.Errorf("Identifiers(1) = %v, want %v", got, want)
	}
}

// TestReadLoneTCGplayerID accepts a sold product listing no store id,
// which answers its own id.
func TestReadLoneTCGplayerID(t *testing.T) {
	ids := mustRead(t, `{"ROF": {"Box": {"tcgplayerProductId": "7"}}}`)
	if got := ids.Identifiers(7); !maps.Equal(got, map[string]string{"tcgplayerProductId": "7"}) {
		t.Errorf("Identifiers(7) = %v", got)
	}
	if got := ids.Created(); len(got) != 0 {
		t.Errorf("Created() = %v, want none", got)
	}
}

func TestNil(t *testing.T) {
	var ids *IDs
	if got := ids.Identifiers(5); got != nil {
		t.Errorf("Identifiers(5) = %v, want nil", got)
	}
	if got := ids.Created(); got != nil {
		t.Errorf("Created() = %v, want nil", got)
	}
	if got := ids.Unused(); got != nil {
		t.Errorf("Unused() = %v, want nil", got)
	}
}

func TestReadEmptyPath(t *testing.T) {
	ids, err := Read("")
	if ids != nil || err != nil {
		t.Errorf("Read(\"\") = %v, %v, want nil, nil", ids, err)
	}
}

func TestCreated(t *testing.T) {
	got := mustRead(t, example).Created()
	if len(got) != 1 {
		t.Fatalf("Created() = %v, want one", got)
	}
	c := got[0]
	if c.SetCode != "ROF" || c.Name != "Rise of the Floodborn Booster Box (Japanese)" ||
		!maps.Equal(c.Identifiers, map[string]string{"mcmId": "745678"}) {
		t.Errorf("Created()[0] = %+v", c)
	}

	got = mustRead(t, `{
	  "TFC": {"B": {"mcmId": "2"}, "A": {"scgId": "1"}},
	  "ROF": {"Z": {"csiId": "3"}}
	}`).Created()
	var order []string
	for _, c := range got {
		order = append(order, c.SetCode+"/"+c.Name)
	}
	if want := []string{"ROF/Z", "TFC/A", "TFC/B"}; !slices.Equal(order, want) {
		t.Errorf("Created() order = %v, want %v", order, want)
	}
}

// TestReadPassesOverIgnored keeps the ignored section from being read as a
// set of products to create.
func TestReadPassesOverIgnored(t *testing.T) {
	ids := mustRead(t, `{"ROF": {"Box": {"mcmId": "1"}}, "ignored": {"mcmId": {"2": "Playmat"}}}`)
	got := ids.Created()
	if len(got) != 1 || got[0].SetCode != "ROF" {
		t.Errorf("Created() = %v, want ROF's box alone", got)
	}
	if products, _ := ids.Listed(); products != 1 {
		t.Errorf("Listed() = %d products, want 1", products)
	}
}

func TestUnused(t *testing.T) {
	ids := mustRead(t, `{"ROF": {
	  "Box": {"tcgplayerProductId": "543210", "mcmId": "1"},
	  "Case": {"tcgplayerProductId": "99", "mcmId": "2"}
	}}`)
	ids.Identifiers(543210)
	if got := ids.Unused(); !slices.Equal(got, []int{99}) {
		t.Errorf("Unused() = %v, want [99]", got)
	}
}

func TestReadRejects(t *testing.T) {
	for name, body := range map[string]string{
		"truncated":        `{"ROF": {"Box": {"mcmId": "7"}`,
		"number value":     `{"ROF": {"Box": {"mcmId": 7}}}`,
		"later store":      `{"ROF": {"Box": {"aStoreAddedLaterId": 7}}}`,
		"array value":      `{"ROF": {"Box": {"mcmId": ["7"]}}}`,
		"non-decimal tcg":  `{"ROF": {"Box": {"tcgplayerProductId": "abc"}}}`,
		"zero tcg":         `{"ROF": {"Box": {"tcgplayerProductId": "0"}}}`,
		"padded tcg":       `{"ROF": {"Box": {"tcgplayerProductId": "07"}}}`,
		"one tcg twice":    `{"ROF": {"Box": {"tcgplayerProductId": "5", "mcmId": "1"}}, "TFC": {"Case": {"tcgplayerProductId": "5", "mcmId": "2"}}}`,
		"empty name":       `{"ROF": {"": {"mcmId": "7"}}}`,
		"empty set code":   `{"": {"Box": {"mcmId": "7"}}}`,
		"created, no ids":  `{"ROF": {"Box": {}}}`,
		"created, null":    `{"ROF": {"Box": null}}`,
		"products a list":  `{"ROF": ["Box"]}`,
		"top level a list": `[]`,
		"null":             `null`,
		"null set":         `{"ROF": null}`,
		"null value":       `{"ROF": {"Box": {"mcmId": null}}}`,
		"padded tcg space": `{"ROF": {"Box": {"tcgplayerProductId": " 7"}}}`,
		"two documents":    `{} {}`,
		"set twice":        `{"ROF": {"Box": {"mcmId": "1"}}, "ROF": {"Case": {"mcmId": "2"}}}`,
		"product twice":    `{"ROF": {"Box": {"mcmId": "1"}, "Box": {"mcmId": "2"}}}`,
		"id twice":         `{"ROF": {"Box": {"mcmId": "1", "mcmId": "2"}}}`,
	} {
		if _, err := readString(t, body); err == nil {
			t.Errorf("%s: Read accepted %s", name, body)
		}
	}
	if _, err := Read(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Error("Read accepted a missing file")
	}
}

// TestReadNamesWhere pins that an error says which product broke.
func TestReadNamesWhere(t *testing.T) {
	_, err := readString(t, `{"ROF": {"Box": {"mcmId": 7}}}`)
	if err == nil || !strings.Contains(err.Error(), "ROF") || !strings.Contains(err.Error(), "Box") ||
		!strings.Contains(err.Error(), "mcmId") {
		t.Errorf("error %v, want it to name ROF, Box and mcmId", err)
	}
}

func TestReadEmptyObject(t *testing.T) {
	ids := mustRead(t, `{}`)
	if ids == nil {
		t.Fatal("Read({}) = nil")
	}
	if got := ids.Identifiers(5); !maps.Equal(got, map[string]string{"tcgplayerProductId": "5"}) {
		t.Errorf("Identifiers(5) = %v", got)
	}
	if got := ids.Created(); len(got) != 0 {
		t.Errorf("Created() = %v", got)
	}
	if got := ids.Unused(); len(got) != 0 {
		t.Errorf("Unused() = %v", got)
	}
}

func TestIdentifiersFresh(t *testing.T) {
	ids := mustRead(t, example)
	first := ids.Identifiers(543210)
	first["mcmId"] = "changed"
	first["scgId"] = "added"
	if got := ids.Identifiers(543210); got["mcmId"] != "731234" || got["scgId"] != "" {
		t.Errorf("second call = %v, want the file's ids", got)
	}
	created := ids.Created()
	created[0].Identifiers["mcmId"] = "changed"
	if got := ids.Created(); got[0].Identifiers["mcmId"] != "745678" {
		t.Errorf("second Created() = %v, want the file's ids", got)
	}
}

func TestIsStore(t *testing.T) {
	for _, name := range []string{"mcmId", "gamenerdzId", "aStoreAddedLaterId"} {
		if !IsStore(name) {
			t.Errorf("IsStore(%q) = false", name)
		}
	}
	for _, name := range []string{TCGplayer, "", " mcmId"} {
		if IsStore(name) {
			t.Errorf("IsStore(%q) = true", name)
		}
	}
}

// TestReadNamesTheRepeatedKey pins that a key given twice, at any of the
// three levels, refuses the file with the key named.
func TestReadNamesTheRepeatedKey(t *testing.T) {
	for body, key := range map[string]string{
		`{"ROF": {"Box": {"mcmId": "1"}}, "ROF": {"Case": {"mcmId": "2"}}}`: `"ROF"`,
		`{"ROF": {"Box": {"mcmId": "1"}, "Box": {"mcmId": "2"}}}`:           `"Box"`,
		`{"ROF": {"Box": {"mcmId": "1", "mcmId": "2"}}}`:                    `"mcmId"`,
	} {
		_, err := readString(t, body)
		if err == nil || !strings.Contains(err.Error(), key+" twice") {
			t.Errorf("%s: %v, want it to name %s twice", body, err, key)
		}
	}
}

// TestReadDropsWhatItCannotUse pins that a store id empty or padded, in its
// name or its value, costs that one id and not the file, and that any other
// name is kept.
func TestReadDropsWhatItCannotUse(t *testing.T) {
	ids := mustRead(t, `{"ROF": {
	  "Box": {"tcgplayerProductId": "5", "mcmId": " 12 ", "csiId": "", " ebayId": "2", "aStoreAddedLaterId": "3", "scgId": "0012"},
	  "Case": {"": "3"},
	  "Tin": {"cardtraderId": "9\t", "csiId": "4"}
	}}`)
	if got, want := ids.Identifiers(5), map[string]string{"tcgplayerProductId": "5", "aStoreAddedLaterId": "3", "scgId": "0012"}; !maps.Equal(got, want) {
		t.Errorf("Identifiers(5) = %v, want %v", got, want)
	}
	created := ids.Created()
	if len(created) != 1 || created[0].Name != "Tin" || !maps.Equal(created[0].Identifiers, map[string]string{"csiId": "4"}) {
		t.Errorf("Created() = %+v, want Tin alone with its csiId", created)
	}
	want := []string{`ROF "Box" " ebayId"`, `ROF "Box" "csiId"`, `ROF "Box" "mcmId"`, `ROF "Case" ""`, `ROF "Tin" "cardtraderId"`}
	if got := ids.Dropped(); !slices.Equal(got, want) {
		t.Errorf("Dropped() = %v, want %v", got, want)
	}
	if products, unsold := ids.Listed(); products != 3 || unsold != 2 {
		t.Errorf("Listed() = %d, %d, want 3 products, 2 not sold by TCGplayer", products, unsold)
	}
	var none *IDs
	if got := none.Dropped(); got != nil {
		t.Errorf("nil Dropped() = %v", got)
	}
	if products, unsold := none.Listed(); products != 0 || unsold != 0 {
		t.Errorf("nil Listed() = %d, %d", products, unsold)
	}
}
