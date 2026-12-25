package main

import (
	"maps"
	"slices"
	"testing"
)

// TestUnmintable pins which dataset rows are set aside rather than minted: a
// card needs a number an id can spell, a set and a name.
func TestUnmintable(t *testing.T) {
	for _, test := range []struct {
		row  fabRow
		want string
	}{
		{fabRow{ID: "AJV011", SetID: "AJV", Name: "Ice Quake"}, ""},
		{fabRow{ID: "AJV011", SetID: "", Name: "Ice Quake"}, "set"},
		{fabRow{ID: "AJV011", SetID: " - ", Name: "Ice Quake"}, "set"},
		{fabRow{ID: "AJV011", SetID: "AJV", Name: " "}, "name"},
		{fabRow{ID: "?", SetID: "AJV", Name: "Ice Quake"}, "number"},
	} {
		if got := unmintable(test.row); got != test.want {
			t.Errorf("unmintable(%+v) = %q, want %q", test.row, got, test.want)
		}
	}
}

// TestTooMany pins that a few bad rows are set aside and a dataset of them is
// refused.
func TestTooMany(t *testing.T) {
	for _, test := range []struct {
		bad, rows int
		want      bool
	}{
		{0, 0, false},
		{1, 1, false},
		{5, 150, false},
		{8, 150, true},
		{8, 14000, false},
		{14000, 14000, true},
	} {
		if got := tooMany(test.bad, test.rows); got != test.want {
			t.Errorf("tooMany(%d, %d) = %v, want %v", test.bad, test.rows, got, test.want)
		}
	}
}

// TestSetAsideUnmintable pins that a number loses its bad rows and goes only
// with its last one.
func TestSetAsideUnmintable(t *testing.T) {
	mintable := map[string][]fabRow{
		"AJV011": {{ID: "AJV011", Name: "Mangle"}},
		"AJV024": {{ID: "AJV024", SetID: "AJV", Name: "Strong Yield"}, {ID: "AJV024", Name: "Strong Yield"}},
	}
	setAside, rows := setAsideUnmintable(mintable)
	if setAside != 2 || rows != 3 {
		t.Errorf("set aside %d of %d rows, want 2 of 3", setAside, rows)
	}
	if left := slices.Sorted(maps.Keys(mintable)); !slices.Equal(left, []string{"AJV024"}) || len(mintable["AJV024"]) != 1 {
		t.Errorf("mintable numbers left %v, want AJV024 with one row", mintable)
	}
}
