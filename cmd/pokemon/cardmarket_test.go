package main

import (
	"testing"

	"github.com/mtgban/datastore-gen/internal/emit"
)

// TestStampedName pins the spellings of one card the stamped-promo join
// brings together.
func TestStampedName(t *testing.T) {
	for _, test := range []struct{ cardmarket, ours string }{
		{"Professor's Research - Professor Sada", "Professor's Research"},
		{"Professor's Research - Professor Juniper", "Professor's Research (Professor Juniper)"},
		{"Basic Grass Energy", "Grass Energy"},
	} {
		if a, b := stampedName(test.cardmarket), stampedName(test.ours); a != b {
			t.Errorf("%q folds to %q and %q to %q", test.cardmarket, a, test.ours, b)
		}
	}
}

// TestSharedMark pins that a stamped promo takes the mark of its source only
// where every copy of the source wears it.
func TestSharedMark(t *testing.T) {
	sada, season, plain := &emit.Card{Watermark: "professor sada"}, &emit.Card{Watermark: "series 24-25"}, &emit.Card{}
	for _, test := range []struct {
		from []*emit.Card
		want string
	}{
		{[]*emit.Card{sada, sada}, "professor sada"},
		{[]*emit.Card{season, plain}, ""},
		{[]*emit.Card{plain, season}, ""},
	} {
		if got := sharedMark(test.from); got != test.want {
			t.Errorf("the mark of %d copies is %q, want %q", len(test.from), got, test.want)
		}
	}
}
