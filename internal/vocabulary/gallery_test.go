package vocabulary

import (
	"os"
	"path/filepath"
	"testing"
)

// TestGalleryCardsAreHeldToTheRules pins that Riftbound's cards, which sit
// in one blade of the gallery it publishes, are read and fitted like the
// cards of any other game.
func TestGalleryCardsAreHeldToTheRules(t *testing.T) {
	document := envelope(`{"pageProps":{"page":{"blades":[{"type":"masthead"},{"cards":{"items":[` +
		`{"id":"ogn-001","name":"Abandon","printings":[{"id":"ogn-001_foil","finish":"Foil","promoTypes":["launch party","foil"]}]}]}}]}}}`)
	path := filepath.Join(t.TempDir(), "riftbound.json")
	if err := os.WriteFile(path, document, 0o600); err != nil {
		t.Fatal(err)
	}
	printings, err := ReadDatastore(path)
	if err != nil {
		t.Fatal(err)
	}
	if found := Check(printings, nil); len(found.NotSlugs) != 1 || len(found.FinishEchoes) != 1 {
		t.Errorf("Check() found %v, want the token with a space and the finish", found.Lines())
	}
	if _, setAside, err := Fit(document); err != nil || len(setAside) != 2 {
		t.Errorf("Fit set aside %q, %v, want both tokens", setAside, err)
	}
}
