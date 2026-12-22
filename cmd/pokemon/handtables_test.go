package main

import (
	"testing"

	"github.com/mtgban/go-tcgplayer"
)

func TestImageURL(t *testing.T) {
	const cdn = "https://tcgplayer-cdn.tcgplayer.com/product/"
	for _, tt := range []struct {
		name    string
		product tcgplayer.Product
		want    string
	}{
		{"Battle Academy", tcgplayer.Product{GroupID: 2686, ImageURL: cdn + "219029_200w.jpg"}, cdn + "219029_in_1000x1000.jpg"},
		{"Battle Academy 2024", tcgplayer.Product{GroupID: 23520, ImageURL: cdn + "557054_200w.jpg"}, cdn + "557054_400w.jpg"},
	} {
		got := imageURL(tt.product)
		if got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.name, got, tt.want)
		}
	}
}
