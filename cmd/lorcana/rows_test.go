package main

import (
	"testing"
)

// TestCardsSetAside pins that a card missing its id, name or set, or left in
// a set nothing lists, is taken out alone and named in the log.
func TestCardsSetAside(t *testing.T) {
	card := func(id any, name, setCode string) any {
		return map[string]any{"id": id, "fullName": name, "setCode": setCode}
	}
	kept, aside := namedCards([]any{
		card(1.0, "Ariel - On Human Legs", "1"),
		card(nil, "No ID", "1"),
		card(2.0, "", "1"),
		card(3.0, "No Set", ""),
		"not a card",
		card(4.0, "Unknown Set", "99"),
	})
	if len(kept) != 2 || len(aside) != 4 {
		t.Errorf("kept %v, set aside %q; want 2 and 4", kept, aside)
	}
	kept, aside = filedCards(kept, map[string]any{"1": map[string]any{}})
	if len(kept) != 1 || len(aside) != 1 {
		t.Errorf("kept %v, set aside %q; want the card of set 1 alone", kept, aside)
	}
}
