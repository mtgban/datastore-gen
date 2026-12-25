package validate

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mtgban/datastore-gen/internal/emit"
)

// TestDatastoreRefusesAPileOfCollisions pins the bound a double listing is
// published within: pairs of products wearing one identity up to
// emit.SharedIdentityLimit, the cards nothing sells counted one by one.
func TestDatastoreRefusesAPileOfCollisions(t *testing.T) {
	alike := func(cards int, sold bool) (string, map[int][]string) {
		var out []string
		want := map[int][]string{}
		for i := range cards {
			ids := ""
			if sold {
				ids = fmt.Sprintf(`,"image":"a.jpg","identifiers":{"tcgplayerProductId":"%d"}`, 100+i)
				want[100+i] = []string{"Normal"}
			}
			out = append(out, fmt.Sprintf(`{"id":"ab1_%d","name":"Ace","number":"1","setCode":"AB","rarity":"R","finish":"Normal"%s}`, i, ids))
		}
		return strings.Join(out, ","), want
	}
	for _, sold := range []bool{true, false} {
		for _, pairs := range []int{1, 5, 6} {
			cards, want := alike(pairs+1, sold)
			_, err := Datastore(envelope(`{"game":"test",`+sets+`,"cards":[`+cards+`],`+sealed+`}`), want, rules)
			refused := err != nil && strings.Contains(err.Error(), fmt.Sprintf("%d pairs of products wear one identity", pairs))
			if pairs > 5 != refused || !refused && err != nil {
				t.Errorf("%d pairs, sold %v: %v", pairs, sold, err)
			}
		}
	}
	if emit.SharedIdentityLimit != 5 {
		t.Errorf("SharedIdentityLimit is %d; the pairs above no longer sit on either side of it", emit.SharedIdentityLimit)
	}
}

// TestDatastoreRefusesABrokenSealedSideOrSet pins the checks of the sealed
// products and the set codes, and the product no catalog sells.
func TestDatastoreRefusesABrokenSealedSideOrSet(t *testing.T) {
	const box = `{"id":"ab-900","name":"Box","setCode":"AB","identifiers":{"tcgplayerProductId":"900"}}`
	doc := func(sets, extraCard, sealed string) []byte {
		return envelope(`{"game":"test","sets":{"AB":{"name":"Alpha"}` + sets + `},"cards":[` + priced + `,` + foil + extraCard + `],"sealed":[` + box + sealed + `]}`)
	}
	for _, test := range []struct {
		desc    string
		data    []byte
		refused string
	}{
		{"a clean file", doc("", "", ""), ""},
		{"a sealed product in a set the file lacks", doc("", "", `,{"id":"zz-901","name":"Case","setCode":"ZZ","identifiers":{"tcgplayerProductId":"901"}}`), `sealed "Case" in unknown set ZZ`},
		{"a sealed id used twice", doc("", "", ","+box), "duplicate sealed id ab-900"},
		{"a sealed id a query cannot carry", doc("", "", `,{"id":"ab 901","name":"Case","setCode":"AB","identifiers":{"tcgplayerProductId":"901"}}`), "a uuid nothing can carry"},
		{"a tcgplayer id that is no product beside a store id", doc("", "", `,{"id":"ab-901","name":"Case","setCode":"AB","identifiers":{"tcgplayerProductId":"x","mcmId":"1"}}`), `sealed "Case" (ab-901) missing identity`},
		{"a set code a query cannot carry", doc(`,"A B":{"name":"Beta"}`, "", ""), `set code "A B" holds what a query cannot carry`},
		{"a set with no name", doc(`,"BB":{"name":""}`, "", ""), "set BB missing its name"},
		{"a product the catalog does not sell", doc("", `,`+strings.NewReplacer("ab1_100", "ab2_101", `"number":"1"`, `"number":"2"`, `"100"`, `"101"`).Replace(priced), ""), "101"},
	} {
		_, err := Datastore(test.data, map[int][]string{100: {"Normal", "Foil"}}, rules)
		switch {
		case test.refused == "" && err != nil:
			t.Errorf("%s: refused: %v", test.desc, err)
		case test.refused != "" && (err == nil || !strings.Contains(err.Error(), test.refused)):
			t.Errorf("%s: %v, want a refusal naming %q", test.desc, err, test.refused)
		}
	}
}
