// Package sealedids reads the store ids mtgban/non-mtg-sealed lists for a
// game's sealed products: set code, then product name, then the product's
// identifiers by go-mtgban's names, every one a string. It passes over the
// "ignored" section, the store products that are not ours.
package sealedids

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
)

// TCGplayer is the identifier naming the product TCGplayer sells; a
// product without one is a product TCGplayer does not sell.
const TCGplayer = "tcgplayerProductId"

// ignored is the key, beside the set codes, of the store products
// non-mtg-sealed settled as not ours. go-mtgban's scrapers read it.
const ignored = "ignored"

// IsStore is whether name is a store id's, which is any name but
// TCGplayer's: non-mtg-sealed decides which stores there are, and refuses a
// name that is not one of them before it publishes.
func IsStore(name string) bool {
	return name != TCGplayer && usable(name)
}

// usable is whether s is neither empty nor padded with space.
func usable(s string) bool {
	return s != "" && strings.TrimSpace(s) == s
}

// IDs are a game's sealed products as mtgban/non-mtg-sealed lists them.
// A nil IDs knows nothing.
type IDs struct {
	// stores are the store ids of each TCGplayer product, its own id aside.
	stores  map[int]map[string]string
	created []Created
	// asked records what Identifiers answered, for Unused. A builder reads
	// its sealed products on one goroutine, so it takes no lock.
	asked map[int]bool
	// products and unsold count what the file lists; dropped names each id
	// left out, as set "product" "name".
	products, unsold int
	dropped          []string
}

// Created is a product the list holds that TCGplayer does not sell.
type Created struct {
	SetCode     string
	Name        string
	Identifiers map[string]string
}

// Read reads the file at path. An empty path is nil and no error.
func Read(path string) (*IDs, error) {
	if path == "" {
		return nil, nil
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	sets, err := decode(body)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	ids := &IDs{stores: map[int]map[string]string{}, asked: map[int]bool{}}
	owner := map[int]string{}
	for _, code := range slices.Sorted(maps.Keys(sets)) {
		if code == ignored {
			continue
		}
		if code == "" {
			return nil, fmt.Errorf("%s: an empty set code", path)
		}
		products := sets[code]
		for _, name := range slices.Sorted(maps.Keys(products)) {
			if name == "" {
				return nil, fmt.Errorf("%s: %s: an empty product name", path, code)
			}
			where := fmt.Sprintf("%s: %s: %q", path, code, name)
			if len(products[name]) == 0 {
				return nil, fmt.Errorf("%s: no identifiers", where)
			}
			fields, dropped, err := stringsOf(products[name])
			if err != nil {
				return nil, fmt.Errorf("%s: %w", where, err)
			}
			for _, key := range dropped {
				ids.dropped = append(ids.dropped, fmt.Sprintf("%s %q %q", code, name, key))
			}
			ids.products++
			tcg, sold := fields[TCGplayer]
			if !sold {
				ids.unsold++
				// Left with nothing once its ids are dropped, it has
				// nothing to be published under.
				if len(fields) > 0 {
					ids.created = append(ids.created, Created{SetCode: code, Name: name, Identifiers: fields})
				}
				continue
			}
			productID, err := strconv.Atoi(tcg)
			if err != nil || productID <= 0 || strconv.Itoa(productID) != tcg {
				return nil, fmt.Errorf("%s: %s %q is not a positive decimal", where, TCGplayer, tcg)
			}
			if first, taken := owner[productID]; taken {
				return nil, fmt.Errorf("%s: %s %d is also %s", where, TCGplayer, productID, first)
			}
			owner[productID] = fmt.Sprintf("%s: %q", code, name)
			delete(fields, TCGplayer)
			ids.stores[productID] = fields
		}
	}
	return ids, nil
}

// decode reads the three levels as objects, refusing null in place of one
// and a key given twice: json.Unmarshal keeps the last of two silently.
func decode(body []byte) (map[string]map[string]map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	sets := map[string]map[string]map[string]any{}
	err := object(dec, "the file", func(code string) error {
		products := map[string]map[string]any{}
		sets[code] = products
		return object(dec, code, func(name string) error {
			fields := map[string]any{}
			products[name] = fields
			return object(dec, fmt.Sprintf("%s: %q", code, name), func(key string) error {
				var value any
				if err := dec.Decode(&value); err != nil {
					return fmt.Errorf("%s: %q: %s: %w", code, name, key, err)
				}
				fields[key] = value
				return nil
			})
		})
	})
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("more after the object")
	}
	return sets, nil
}

// object reads one JSON object off dec, handing each key to value to read
// what follows it; what names the object in an error.
func object(dec *json.Decoder, what string, value func(key string) error) error {
	open, err := dec.Token()
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if open == nil {
		return fmt.Errorf("%s: null where an object belongs", what)
	}
	if open != json.Delim('{') {
		return fmt.Errorf("%s: %v where an object belongs", what, open)
	}
	seen := map[string]bool{}
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
		key, _ := token.(string)
		if seen[key] {
			return fmt.Errorf("%s: %q twice", what, key)
		}
		seen[key] = true
		if err := value(key); err != nil {
			return err
		}
	}
	if _, err := dec.Token(); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

// stringsOf checks one product's identifiers. A value other than a string
// refuses the file; a store id whose name or value is empty or padded with
// space is dropped and named in dropped.
func stringsOf(raw map[string]any) (fields map[string]string, dropped []string, err error) {
	fields = make(map[string]string, len(raw))
	for _, key := range slices.Sorted(maps.Keys(raw)) {
		value, ok := raw[key].(string)
		if !ok {
			return nil, nil, fmt.Errorf("%s is %v, not a string", key, raw[key])
		}
		if key != TCGplayer && (!IsStore(key) || !usable(value)) {
			dropped = append(dropped, key)
			continue
		}
		fields[key] = value
	}
	return fields, dropped, nil
}

// Identifiers are the identifiers of the product TCGplayer sells under
// productID: its tcgplayerProductId, and the store ids the file holds
// for it. Nil for a nil IDs.
func (ids *IDs) Identifiers(productID int) map[string]string {
	if ids == nil {
		return nil
	}
	ids.asked[productID] = true
	out := maps.Clone(ids.stores[productID])
	if out == nil {
		out = map[string]string{}
	}
	out[TCGplayer] = strconv.Itoa(productID)
	return out
}

// Created are those products, sorted by set code then name.
func (ids *IDs) Created() []Created {
	if ids == nil {
		return nil
	}
	out := make([]Created, len(ids.created))
	for i, c := range ids.created {
		c.Identifiers = maps.Clone(c.Identifiers)
		out[i] = c
	}
	return out
}

// Unused are the TCGplayer product ids the file holds that Identifiers
// was never asked for, sorted: products the catalog no longer has.
func (ids *IDs) Unused() []int {
	if ids == nil {
		return nil
	}
	var out []int
	for _, productID := range slices.Sorted(maps.Keys(ids.stores)) {
		if !ids.asked[productID] {
			out = append(out, productID)
		}
	}
	return out
}

// Listed is how many products the file lists and how many of them have
// no tcgplayerProductId, which TCGplayer does not sell.
func (ids *IDs) Listed() (products, unsold int) {
	if ids == nil {
		return 0, 0
	}
	return ids.products, ids.unsold
}

// Dropped names each store id the file gave that Read left out, its name or
// value empty or padded, as set "product" "name".
func (ids *IDs) Dropped() []string {
	if ids == nil {
		return nil
	}
	return slices.Clone(ids.dropped)
}
