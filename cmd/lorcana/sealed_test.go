package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mtgban/datastore-gen/internal/sealedids"
)

// TestCreatedSealedKeepsOffTheCards pins that a product only the sealed
// ids list is set aside where its minted id is a card's or a printing's,
// and published otherwise.
func TestCreatedSealedKeepsOffTheCards(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sealed-ids.json")
	body := `{"1": {"Promo Box": {"mcmId": "1"}, "Gift Set": {"mcmId": "2"}, "Starter Deck": {"mcmId": "3"}}, "99": {"Tin": {"mcmId": "4"}}}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	ids, err := sealedids.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	cards := []any{
		map[string]any{"id": "1-gift-set", "printings": []any{map[string]any{"id": "1-promo-box"}}},
	}
	sets := map[string]any{"1": map[string]any{}}
	sealed, created := createdSealed(nil, ids, sets, cards, nil)
	if created != 1 || len(sealed) != 1 || sealed[0].ID != "1-starter-deck" {
		t.Errorf("createdSealed = %d, %v, want 1-starter-deck alone", created, sealed)
	}
}
