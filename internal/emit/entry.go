package emit

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"
)

// Datastore is the document six of the eight games publish under the
// envelope's data (SPECIFICATIONS §2): every game but Riftbound and Lorcana,
// which publish their upstream payload whole. Its fields are encoded in the
// order they are declared, which is the order §2 lists them in, rather than
// sorted as a map's keys are.
type Datastore struct {
	Game       string              `json:"game"`
	Properties map[string][]string `json:"properties"`
	Sets       map[string]*Set     `json:"sets"`
	Cards      []*Card             `json:"cards"`
	Sealed     []*Sealed           `json:"sealed"`
}

// Set is one entry of sets, keyed by its set code (SPECIFICATIONS §2.1). A
// set no source dates publishes no releaseDate.
type Set struct {
	Name         string `json:"name"`
	ReleaseDate  string `json:"releaseDate,omitempty"`
	Type         string `json:"type,omitempty"`
	BaseSetSize  int    `json:"baseSetSize,omitempty"`
	Abbreviation string `json:"abbreviation,omitempty"`
	Symbol       string `json:"symbol,omitempty"`
}

// Card is one card entry (SPECIFICATIONS §2.2): the fields every game
// shares, then the game facts each publishes under its own name. A field
// is published only where it is set, but for the five every entry carries.
type Card struct {
	ID                  string   `json:"id"`
	Name                string   `json:"name"`
	SetCode             string   `json:"setCode"`
	Number              string   `json:"number,omitempty"`
	Total               string   `json:"total,omitempty"`
	Rarity              string   `json:"rarity"`
	Finish              string   `json:"finish"`
	Variant             string   `json:"variant,omitempty"`
	PromoTypes          []string `json:"promoTypes,omitempty"`
	Watermark           string   `json:"watermark,omitempty"`
	Language            string   `json:"language,omitempty"`
	OriginalReleaseDate string   `json:"originalReleaseDate,omitempty"`

	Type       string   `json:"type,omitempty"`
	Types      []string `json:"types,omitempty"`
	Color      string   `json:"color,omitempty"`
	Colors     []string `json:"colors,omitempty"`
	Pitch      string   `json:"pitch,omitempty"`
	Pitches    []string `json:"pitches,omitempty"`
	Attribute  string   `json:"attribute,omitempty"`
	Attributes []string `json:"attributes,omitempty"`
	Artist     string   `json:"artist,omitempty"`

	Image string `json:"image,omitempty"`
	// ExternalLinks is the builders' working value and is not published.
	ExternalLinks Links `json:"-"`
	// Identifiers holds every id ExternalLinks does, by go-mtgban's names.
	Identifiers map[string]string `json:"identifiers,omitempty"`
}

// Sealed is one sealed product (SPECIFICATIONS §2.3), every field but
// Identifiers always published.
type Sealed struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	SetCode     string `json:"setCode"`
	ReleaseDate string `json:"releaseDate"`
	Image       string `json:"image"`
	// ExternalLinks is the builders' working value and is not published.
	ExternalLinks Links `json:"-"`
	// Identifiers are the product's ids by go-mtgban's identifier names,
	// every one a string. Absent for a product with no TCGplayer id and
	// no store ids.
	Identifiers map[string]string `json:"identifiers,omitempty"`
}

// LinkedSealed is a sealed entry published with its externalLinks, which
// Sealed no longer is.
type LinkedSealed struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	SetCode       string            `json:"setCode"`
	ReleaseDate   string            `json:"releaseDate"`
	Image         string            `json:"image"`
	ExternalLinks Links             `json:"externalLinks"`
	Identifiers   map[string]string `json:"identifiers,omitempty"`
}

// WithLinks gives the entries as LinkedSealed, in order.
func WithLinks(items []*Sealed) []LinkedSealed {
	out := make([]LinkedSealed, len(items))
	for i, s := range items {
		out[i] = LinkedSealed{s.ID, s.Name, s.SetCode, s.ReleaseDate, s.Image, s.ExternalLinks, s.Identifiers}
	}
	return out
}

// Printing is one finish of a card in the two games that publish their
// upstream's cards whole, Lorcana and Riftbound (SPECIFICATIONS §2.5): the
// finish TCGplayer prices it under, the uuid it is quoted by, and the
// treatments it is the printing of.
type Printing struct {
	Finish     string   `json:"finish"`
	ID         string   `json:"id"`
	PromoTypes []string `json:"promoTypes,omitempty"`
}

// Links is the ids an entry carries while it is built: the TCGplayer
// product on every priced entry, and the upstream's id beside it or in its
// place. A minted entry links nothing, unless it names the product
// TCGplayer sold it as before deleting it.
type Links struct {
	TCGPlayerID int `json:"tcgPlayerId,omitempty"`
	// FormerTCGPlayerIDs are products TCGplayer deleted that sold this card,
	// which other sources still file it under.
	FormerTCGPlayerIDs []int `json:"formerTcgPlayerIds,omitempty"`

	FabID        string `json:"fabId,omitempty"`
	TcgdexID     string `json:"tcgdexId,omitempty"`
	CardmarketID int    `json:"cardmarketId,omitempty"`
	BandaiID     string `json:"bandaiId,omitempty"`
	KonamiID     int    `json:"konamiId,omitempty"`
	CardTraderID int    `json:"cardTraderId,omitempty"`
}

// idNames maps each link key to its identifiers name. A list key
// publishes its first id.
var idNames = []struct{ link, name string }{
	{"tcgPlayerId", "tcgplayerProductId"},
	{"cardmarketId", "mcmId"},
	{"cardTraderId", "cardtraderId"},
	{"fabId", "fabId"},
	{"bandaiId", "bandaiId"},
	{"konamiId", "konamiId"},
	{"tcgdexId", "tcgdexId"},
	{"formerTcgPlayerIds", "formerTcgPlayerId"},
	{"tcgPlayerExtraIds", "tcgplayerAlternativeProductId"},
	{"cardmarketExtraIds", "mcmAlternativeId"},
}

// Identifiers gives the links' ids by their identifiers names, nil when
// there are none. Crowded is true when a list holds more than one id.
func (l Links) Identifiers() (ids map[string]string, crowded bool) {
	return IdentifiersOf(map[string]any{
		"tcgPlayerId": l.TCGPlayerID, "cardmarketId": l.CardmarketID, "cardTraderId": l.CardTraderID,
		"fabId": l.FabID, "bandaiId": l.BandaiID, "konamiId": l.KonamiID, "tcgdexId": l.TcgdexID,
		"formerTcgPlayerIds": l.FormerTCGPlayerIDs,
	})
}

// IdentifierName is the identifiers name of the link named, the link's own
// name where the table has none.
func IdentifierName(link string) string {
	for _, n := range idNames {
		if n.link == link {
			return n.name
		}
	}
	return link
}

// IdentifiersOf reads a raw link map the way Links.Identifiers reads the
// struct. A zero or empty id is left out and any other key is ignored.
func IdentifiersOf(links map[string]any) (ids map[string]string, crowded bool) {
	for _, n := range idNames {
		value, found := links[n.link]
		if !found {
			continue
		}
		var list []any
		switch v := value.(type) {
		case []int:
			for _, id := range v {
				list = append(list, id)
			}
		case []any:
			list = v
		default:
			list = []any{value}
		}
		if len(list) > 1 {
			crowded = true
		}
		if len(list) == 0 {
			continue
		}
		if id := spellID(list[0]); id != "" {
			if ids == nil {
				ids = map[string]string{}
			}
			ids[n.name] = id
		}
	}
	return ids, crowded
}

// spellID spells a positive whole id as a plain decimal, a string as it is
// and anything else, a zero or a fraction among it, as "".
func spellID(v any) string {
	switch id := v.(type) {
	case string:
		return id
	case int:
		if id > 0 {
			return strconv.Itoa(id)
		}
	case int64:
		if id > 0 {
			return strconv.FormatInt(id, 10)
		}
	case float64:
		if id > 0 && id == math.Trunc(id) {
			return strconv.FormatFloat(id, 'f', -1, 64)
		}
	case json.Number:
		if n, err := id.Int64(); err == nil && n > 0 {
			return strconv.FormatInt(n, 10)
		}
	}
	return ""
}

// SealedIdentifiers adds the TCGplayer product to a sealed entry's
// Identifiers, replacing any other id the entry held for it.
func SealedIdentifiers(s *Sealed) {
	name := IdentifierName("tcgPlayerId")
	if s.ExternalLinks.TCGPlayerID == 0 {
		return
	}
	if s.Identifiers == nil {
		s.Identifiers = map[string]string{}
	}
	s.Identifiers[name] = strconv.Itoa(s.ExternalLinks.TCGPlayerID)
}

// Identify sets every card's Identifiers from its ExternalLinks, fills
// each sealed entry's TCGplayer product, and returns the ids of the cards
// whose lists hold more than one id.
func (d *Datastore) Identify() []string {
	for _, s := range d.Sealed {
		SealedIdentifiers(s)
	}
	var crowded []string
	for _, c := range d.Cards {
		ids, many := c.ExternalLinks.Identifiers()
		c.Identifiers = ids
		if many {
			crowded = append(crowded, c.ID)
		}
	}
	return crowded
}

// Lists gives every card carrying a colour, a pitch or an attribute the
// same values as the list a reader takes, split where the string joins two
// with a semicolon ("Green;Red"). A card already holding the list keeps it.
func (d *Datastore) Lists() {
	for _, c := range d.Cards {
		for _, field := range []struct {
			value string
			list  *[]string
		}{{c.Color, &c.Colors}, {c.Pitch, &c.Pitches}, {c.Attribute, &c.Attributes}} {
			if field.value != "" && len(*field.list) == 0 {
				*field.list = strings.Split(field.value, ";")
			}
		}
	}
}

// SpellRarities publishes every card's rarity by its name where it holds a
// code names spells out. A builder runs it last, so whatever compared the
// codes on the way still read them.
func (d *Datastore) SpellRarities(names map[string]string) {
	for _, c := range d.Cards {
		if name, found := names[c.Rarity]; found {
			c.Rarity = name
		}
	}
}

// DropRepeatedFinishes keeps the first card pricing each product's finish
// and logs the rest. A product sells a finish once, so a second entry for it
// is a printing nothing tells apart from the first and splits its price; it
// is dropped rather than refusing every card of the game over one product.
// A card no product prices is kept as it is.
func (d *Datastore) DropRepeatedFinishes() {
	type printing struct {
		product int
		finish  string
	}
	seen := map[printing]bool{}
	kept := make([]*Card, 0, len(d.Cards))
	var dropped []string
	for _, c := range d.Cards {
		key := printing{c.ExternalLinks.TCGPlayerID, c.Finish}
		if key.product != 0 && key.finish != "" && seen[key] {
			dropped = append(dropped, fmt.Sprintf("%v (product %d %s)", c.ID, key.product, key.finish))
			continue
		}
		seen[key] = true
		kept = append(kept, c)
	}
	if len(dropped) > 0 {
		log.Printf("finishes: %d entries price a product's finish another entry already prices, dropped: %s",
			len(dropped), strings.Join(dropped, ", "))
	}
	d.Cards = kept
}

// DropEmptySets deletes every set no card and no sealed product names as
// its setCode, and logs them: a set holding neither is one nothing can be
// found in.
func (d *Datastore) DropEmptySets() {
	inUse := map[string]bool{}
	for _, c := range d.Cards {
		inUse[c.SetCode] = true
	}
	for _, product := range d.Sealed {
		inUse[product.SetCode] = true
	}
	dropEmptySets(d.Sets, inUse)
}
