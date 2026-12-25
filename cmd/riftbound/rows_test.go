package main

import (
	"fmt"
	"strings"
	"testing"
)

// TestListedRows pins what becomes of a gallery row missing part of its
// identity: it is set aside, and one whose set only the catalog has brings
// the set with it.
func TestListedRows(t *testing.T) {
	row := func(id, name, set string) any {
		return map[string]any{"id": id, "name": name, "set": map[string]any{"value": map[string]any{"id": set}}}
	}
	sets := []any{
		map[string]any{"id": "OGN", "name": "Origins"},
		map[string]any{"id": "UNL"},
		map[string]any{"id": "OGN", "name": "Origins again"},
		map[string]any{"name": "No Code"},
	}
	cards := []any{
		row("ogn-1", "Jinx", "OGN"),
		row("", "No ID", "OGN"),
		row("ogn-2", "", "OGN"),
		row("ogn-3", "No Set", ""),
		row("ogn-4", "Unknown Set", "ZZZ"),
		row("ven-1", "Ahri", "VEN"),
		"not a row",
	}
	gotSets, gotCards, aside := listedRows(sets, cards, map[string]string{"UNL": "Unleashed", "VEN": "Vendetta"})

	var got []string
	for _, raw := range gotSets {
		set, _ := raw.(map[string]any)
		got = append(got, fmt.Sprintf("%v=%v", set["id"], set["name"]))
	}
	if want := "OGN=Origins UNL=Unleashed VEN=Vendetta"; strings.Join(got, " ") != want {
		t.Errorf("sets %v, want %s", got, want)
	}
	got = nil
	for _, raw := range gotCards {
		card, _ := raw.(map[string]any)
		got = append(got, fmt.Sprint(card["id"]))
	}
	if want := "ogn-1 ven-1"; strings.Join(got, " ") != want {
		t.Errorf("cards %v, want %s", got, want)
	}
	if len(aside) != 7 {
		t.Errorf("set aside %d rows, want 7: %q", len(aside), aside)
	}
}
