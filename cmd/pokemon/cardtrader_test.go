package main

import (
	"encoding/json"
	"maps"
	"testing"
)

// TestCardtraderPictures reads blueprints as the API sends them: a card with
// a picture, one with Card Trader's stand-in, one naming no TCGplayer
// product, and a second blueprint of the first card.
func TestCardtraderPictures(t *testing.T) {
	const listed = `[
		{"id": 335249, "tcg_player_id": 484979, "image": {"show": {"url": "/uploads/blueprints/image/335249/show_second.jpg"}}},
		{"id": 335248, "tcg_player_id": 484979, "image": {"show": {"url": "/uploads/blueprints/image/335248/show_sobble.jpg"}}},
		{"id": 337001, "tcg_player_id": 637514, "image": {"show": {"url": "/assets/fallbacks/card_uploader/show-c23f.png"}}},
		{"id": 337002, "tcg_player_id": 637515, "image": {"show": {"url": null}}},
		{"id": 273496, "tcg_player_id": null, "image": {"show": {"url": "/uploads/blueprints/image/273496/show_dragonite.jpg"}}}
	]`
	var blueprints []cardtraderBlueprint
	err := json.Unmarshal([]byte(listed), &blueprints)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]string{484979: "https://www.cardtrader.com/uploads/blueprints/image/335248/show_sobble.jpg"}
	got := cardtraderPictures(blueprints)
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
