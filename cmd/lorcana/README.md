# cmd/lorcana

Builds the Lorcana datastore file consumed by
[go-mtgban](https://github.com/mtgban/go-mtgban)'s `matcher/lorcana`
loader. See the [repository README](../../README.md) for how the builders
are run and published.

The datastore is the [LorcanaJSON](https://lorcanajson.org) allCards payload,
enriched with what our TCGplayer catalog dump for category 71 knows and it
does not:

- the product id on cards upstream publishes none for, when exactly one
  unclaimed catalog product matches by name and collector number (by name and
  set for a card printing no number) and no other card would take it; an
  errata, oversized, serial-numbered or region-exclusive listing is another
  object and is minted instead; a product id upstream puts on two cards is
  dropped from both and left to that match, since two cards sharing an id
  merge their price histories;
- the extra product TCGplayer uses for a card's foil, which it sells as
  a separate product (`tcgplayerAlternativeProductId` in `identifiers`); a
  card takes at most one, and a further candidate is minted as a card of
  its own;
- the TCGplayer printing names each card is sold under, as each
  printing's `finish` (Normal, Holofoil, Cold Foil) — the catalog settles
  which of them exist, a printing TCGplayer prices a sku for being one that
  exists — with LorcanaJSON's richer foil sub-types published as that
  printing's `promoTypes` in place of upstream's `foilTypes`;
- every sealed product the catalog carries, in a top-level `sealed` array a
  stock LorcanaJSON reader ignores, with a set entry minted for the groups
  LorcanaJSON has no set for;
- one card per printing: a card upstream lists under the `fullIdentifier`
  of another is the same printing under another name (Vaiana is Moana's in
  Europe), and only the card with the lower id is carried; a card listed twice with
  some text changed is carried once, as first listed.

The promotional printings TCGplayer files in their own groups (DLPC, D23,
D100) are matched onto upstream's own cards wherever the id fill can do it
by name and number, because upstream files them under the set they belong
to and its card is the better one. What no card claims or matches is minted
here rather than dropped: a product TCGplayer sells is a printing that
exists, and a datastore leaving it out leaves every listing of it
unresolvable. A minted card is filed under the negated product id, so it
cannot collide with an id upstream publishes later, and the day upstream
publishes the real card its own entry claims the product and the minted one
stops being minted.

The result is the union of both sources: every card LorcanaJSON publishes,
and every product the catalog types as a card. The encoded output is read
back one printing at a time and held to the checks every game shares
(`internal/validate`), which refuse to publish if any catalog card product
carries no card or a printing other than the ones its skus sell.

The finishes a card is sold in are named the way TCGplayer names them
("Normal", "Cold Foil", "Holofoil"), as the other games name theirs, and
LorcanaJSON's own richer foil types reach them as a promo type on the
printing they name, so a storefront asking for one lands on that printing
rather than on the standard foil beside it.

Card identity is left entirely to LorcanaJSON: its integer card ids spell
the matcher's uuids, one per printing (`1951`, `1951_coldfoil`). Set codes are LorcanaJSON's too; a catalog group whose
abbreviation another group already claimed gets its own group id suffixed,
so two groups can never fold onto one set.

The output is the LorcanaJSON payload itself with the extra data merged in,
so the loader reads it unchanged and a stock LorcanaJSON reader still parses
it. Before writing anything the result is re-read and structurally verified,
and compared against the last build (see the [repository
README](../../README.md)), so a broken upstream payload can never be
published.

This builder is deliberately standalone: it produces JSON and depends on
nothing outside this repository but the catalog and Cardmarket readers, so a datastore change never waits on a
go-mtgban release. The few helpers the loader also has are duplicated here
instead of imported.

## Usage

```sh
go run . -tcg-catalog tcgplayer-catalog.json \
  -lorcana https://lorcanajson.org/files/current/en/allCards.json \
  -cardmarket-catalog cardmarket_catalog.json \
  -o lorcana.json
```

- `-tcg-catalog` (required) — a tcgdumper dump of TCGplayer category 71,
  published nightly at `b2://mtgban-datastore/lorcana/tcgplayer-catalog.json.xz`
- `-lorcana` (required) — the LorcanaJSON allCards file, as a path or URL
- `-cardmarket-catalog` (required) — the published Cardmarket catalog, read
  for the product selling each foil TCGplayer sells apart, at
  `b2://mtgban-datastore/lorcana/cardmarket_catalog.json.xz`
- `-sealed-ids` — the list of sealed products and their store ids that
  `mtgban/non-mtg-sealed` publishes (none by default)
- `-upstream-cache` — a directory keeping the last LorcanaJSON payload that
  read, used when its URL does not answer
- `-o` — output file (stdout by default)
- `-against` — the baseline to compare this build against, with
  `-against-tolerance` and `-baseline-fit`
