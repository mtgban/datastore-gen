# cmd/riftbound

Builds the Riftbound datastore file consumed by
[go-mtgban](https://github.com/mtgban/go-mtgban)'s `matcher/riftbound`
loader. See the [repository README](../../README.md) for how the builders
are run and published.

The tool merges two sources:

- the official card gallery payload from playriftbound.com
  (resolving the current site build id automatically), which provides the
  main sets. A render that lists a card row twice has dropped another card
  for it, so it is fetched again, half a minute later, and the build stops
  when twenty never come back clean or a saved one (`-gallery`) repeats a row;
- our own TCGplayer catalog dump for category 89, written by tcgdumper and
  published beside the datastore, passed in with `-tcg-catalog`. It provides
  the TCGplayer product id stamped onto every printing (feeding the matcher's
  external identifier index), the printings the gallery does not carry, the
  finishes each printing is sold in, and every sealed product.

The gallery says which printings are published, never which products exist.
Every product the catalog types as a card becomes a printing:

- a product whose collector number the gallery already carries stamps its
  id onto that printing;
- a product the gallery has no printing for — the rune variants, the
  dual-faced tokens the gallery files one row per face of — is adopted into
  the set on the catalog's word, with the parenthetical qualifiers of its
  name becoming promo types;
- a group the gallery has no set for is a set of its own rather than a
  group to skip, typed `promo` only when the group actually hands out
  promotional printings, so a set the gallery has merely not published yet
  stays a main set.

An adopted printing goes by the gallery's name for its card where the
gallery carries another printing of it (Radiance's Heartsteel Signatures,
"Aphelios, Exalted" in the catalog, are Riot's "Aphelios"), with that
printing's subtitle ("Exalted") and tags, and by the catalog's otherwise. An adopted or minted printing takes its card's domain:
the one every gallery printing of its name carries, or else the catalog's `Domain`, whose "None"
is the gallery's colorless. Without one it would read as colorless.

A gallery row with no id, no name or no set, or in a set neither the gallery
nor the catalog lists, is set aside and logged, and its product is adopted on
the catalog's word. More than ten such rows refuse the build: that is the
page's shape changing, not a row.

The encoded output is read back one printing at a time and held to the
checks every game shares (`internal/validate`), which refuse to publish if
any catalog card product carries no printing or a printing other than the
ones its skus sell. On top, it refuses two sets wearing one id, which would
fold two groups onto one set while every card naming it still resolved.

The gallery says nothing about finish, and most of Riftbound is sold in one
finish only - promotional printings foil, starter cards plain - so the
finishes come from the printings the catalog lists for a product, named the
way TCGplayer names them ("Normal", "Foil") as the other games name theirs.
The vocabulary is open: a printing TCGplayer adds to the category is carried
under its own name rather than dropped, and the matcher places it by
normalizing, so a third finish arrives as data rather than as a release. The
dump is used rather than a price feed because it names a printing whether or
not anyone is selling it today.

The output is the gallery payload itself with the extra data merged into the
gallery blade, so the loader reads it unchanged. Before writing anything the
result is re-read and structurally verified, and compared against the last
build (see the [repository README](../../README.md)), so a broken upstream
payload can never be published.

This builder is deliberately standalone: it produces JSON and depends on
nothing outside this repository but the catalog reader, so a datastore change never waits on a
go-mtgban release. The few helpers the loader also has are duplicated here
instead of imported.

## Usage

```sh
go run . -tcg-catalog tcgplayer-catalog.json -o riftbound.json
```

- `-tcg-catalog` (required) — a tcgdumper dump of TCGplayer category 89
- `-gallery` — a saved card-gallery payload (the live gallery by default)
- `-sealed-ids` — the list of sealed products and their store ids that
  `mtgban/non-mtg-sealed` publishes (none by default)
- `-upstream-cache` — a directory keeping the last gallery payload that read,
  used when the site does not answer
- `-o` — output file (stdout by default)
- `-against` — the baseline to compare this build against, with
  `-against-tolerance` and `-baseline-fit`

## License

MIT, see [LICENSE](../../LICENSE). Card data, images, and trademarks belong
to Riot Games; this project is not affiliated with or endorsed by Riot Games.
