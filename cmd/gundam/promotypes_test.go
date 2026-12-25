package main

import (
	"slices"
	"testing"
)

// TestNamedPromotions pins that the sets a release event leads with come off
// it, one code, two by slash or a range of them, and that a code further in
// stays.
func TestNamedPromotions(t *testing.T) {
	cases := map[string][]string{
		"st09 release event":           {"release event"},
		"st10 / eb01 release event":    {"release event"},
		"st11-st14 release event":      {"release event"},
		"evx07 resource set":           {"resource set"},
		"championship-gd01":            {"championship-gd01"},
		"store tournament winner pack": {"store tournament", "winner pack"},
	}
	for tag, want := range cases {
		if got := namedPromotions(tag); !slices.Equal(got, want) {
			t.Errorf("namedPromotions(%q) = %q, want %q", tag, got, want)
		}
	}
}

// TestPromoAbbrevs pins that the two spellings of San Diego Comic-Con are
// one promo type, and that the promoAbbrevs row is what makes them one.
func TestPromoAbbrevs(t *testing.T) {
	for _, tag := range []string{"sdcc 2025", "san diego comic-con 2025"} {
		if got := generalPromotion(tag); got != "san diego comic-con" {
			t.Errorf("generalPromotion(%q) = %q", tag, got)
		}
	}
	if got := promoTypesOf([]string{"SDCC 2025"}); !slices.Equal(got, []string{"san diego comic-con"}) {
		t.Errorf("promoTypesOf(SDCC 2025) = %q", got)
	}
}
