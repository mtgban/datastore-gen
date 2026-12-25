# datastore-gen — Specification

What the builders read, what they publish, and what every build is held
to. `AGENTS.md` says how to work here; this document says what "here" is.
Facts below were read off the code on 2026-09-14, and §2's envelope on
2026-09-24 (master at `7bdb114`, plus this branch); where a number is
quoted it is the earlier day's.

Module `github.com/mtgban/datastore-gen`, Go 1.26 (toolchain go1.26.12).
Direct dependencies: `github.com/mtgban/go-tcgplayer` (the catalog reader) and
`github.com/mtgban/go-cardmarket` (the Cardmarket catalog reader: Lorcana,
One Piece and Pokemon). Nothing from go-mtgban is imported; the consumer and the producer
meet only at the published file.

## 1. What a datastore is

One JSON document per game, published at
`b2://mtgban-datastore/<game>/<game>.json.xz`, holding every product the
TCGplayer catalog types as a card *and* every card the game's upstream list
publishes, plus the sealed product that holds cards. Neither source alone is
the answer: TCGplayer sells printings no database has published yet, and
the games print cards TCGplayer never lists as singles.

The join runs one of three ways, and it decides what an entry is:

| shape | games | an entry is |
|---|---|---|
| the catalog is the datastore | onepiece, fleshandblood, pokemon | one priced sku printing of one catalog product; upstream annotates and mints the cards the catalog lacks |
| the catalog carries the identity | gundam, palworld | one priced sku printing; upstream supplies only the cards TCGplayer sells no single of |
| upstream is the datastore | riftbound, lorcana | the upstream payload itself with the catalog merged in; catalog products upstream lacks are minted beside it |

Yu-Gi-Oh mints one thing: the European first-print run of a set the catalog
sells only the North American run of - LOB, MRD, MRL, PSV, LON, SDY, SDK,
DOR, PCY, TP1 and DL1's own run, joined to the catalog's North American
printing of the same card by Konami's passcode, and by nothing for three
cards (Time Wizard, Barrel Dragon, Beaver Warrior) the North American set
never printed at all. It mints no other card: YGOPRODeck otherwise lends
only passcodes and release dates for printings the catalog already sells.
See `docs/yugioh-european-prints.md` for why, and for the replay evidence
that a plain listing still lands on the North American card.

A **minted** entry names no TCGplayer product, because none exists; nothing
prices it, and the loader groups its printings by the upstream id it was
minted from (`fabId`, `tcgdexId`, `mcmId`, the gallery id), and
Yu-Gi-Oh's by its collector number, one entry per run of a European first
print; Konami's passcode travels in `Identifiers` for the matcher's own
use, never as a join key. What is minted: lorcana the catalog products
upstream has no card for, fleshandblood the dataset's numbers, pokemon
tcgdex's cards, the Cardmarket-only stamped promos and the Japanese
products TCGplayer deleted from the category, onepiece pre-errata
printings hand-carried from CardTrader or minted from Cardmarket's
pre-errata shelf, gundam tokens and hand-carried promotional reprints,
yugioh European first prints (joined to their North American sibling by
passcode, or minted from YGOPRODeck's own name for cards the North American
set never printed; a code whose sibling is not itself a plain row stands
down instead of minting). The README carries the counts.

## 2. The document

One envelope per file: `meta` says when the file was built and which
schema it is, `data` holds the document. The shape is MTGJSON's own idiom
(`matcher/magic`'s `AllPrintings{Meta, Data}`), spelled once in
`emit.Envelope` for all eight builders.

```json
{
  "meta": {
    "date":    "2026-09-14",
    "version": "1"
  },
  "data": {
    "game":       "pokemon",
    "properties": { "<property>": [ "<value>", ... ] },
    "sets":       { "<setCode>": { ...set } },
    "cards":      [ { ...card } ],
    "sealed":     [ { ...sealed } ]
  }
}
```

`meta` is encoded from a struct, not a map, so it is written first: the
version exists to be read before the rest is decoded, and a sorted map put
it in the last sixty bytes of the file behind everything it qualifies.
`meta.date` is the build's own date, UTC (`emit.Today`); `meta.version` is
`emit.SchemaVersion`, and moves only when what `data` holds changes in a
way a reader must know about before it decodes.

`meta` says nothing else. The game in particular stays in the document,
where it has always been and where the loaders' wrong-file guard reads it:
nothing detects a game from a file, callers name the game to `Open`, and
putting it in `meta` would split one fact across two places and buy nothing.

`data` holds exactly what used to sit at the top level, unchanged: a reader
that unwraps `data` decodes what it always did. Every game but Riftbound
and Lorcana writes the `game`/`sets`/`cards`/`sealed` shape above; those
two put their upstream payload there whole, and are in §2.5.

`properties` orders the values a consumer sorts cards by, one list per
property, named in the singular for what it sorts and spelled as the cards
spell its values: rarities rarest first, colours in the game's own order.
Every game publishes it at `data.properties`, Riftbound and Lorcana beside
their payload. No upstream publishes an order, so each builder writes its
own table; a card holding a value its field's list lacks is logged (§4),
and go-mtgban's loader tests fail on it.

| game | properties (the card field each orders) |
|---|---|
| Flesh and Blood | `rarity`, `pitch` (`pitches`) |
| Gundam | `rarity`, `color` (`colors`) |
| Lorcana | `rarity`, `color` (`colors`) |
| One Piece | `rarity`, `color` (`colors`) |
| Palworld | `rarity`, `color` (`colors`) |
| Pokemon | `rarity`, `type` (`types`) |
| Riftbound | `rarity`, `domain` (the ids of `rarity.value` and `domain.values`) |
| Yu-Gi-Oh | `rarity`, `attribute` (`attributes`) |

Once the envelope is encoded, `emit.PlainQuotes` rewrites every typographic
quote in it to its ASCII form, key and value, typed entry and upstream
payload alike, before anything re-reads it: the checks see what is
published, and a query spells names the way the file does.

Every reader here peels through `emit.Unwrap`, or `emit.UnwrapDocument`
where it holds the document already decoded, and none spells the peel
again. A file that is not an envelope is refused (`emit.ErrNotEnvelope`):
it is an upstream payload or a build from before the envelope, and reading
it as the document would measure a build against the wrong thing.

A document is an envelope when it carries **both** `meta` and `data`, both
objects. `data` alone is not the test: a document is free to publish a
field of its own by that name, and peeling on the key alone would re-root
a reader into it and lose the real document without saying so. None of the
eight games publishes either key bare today — Lorcana's upstream carries
`metadata`, which is a different name — and asking for both keeps that
true should one ever start. A `meta.version` this build does not know is
refused (`emit.ErrUnknownSchema`), not decoded on the chance that `data`
still reads: that refusal is what writing the version first is for.

Reading both shapes was a migration cost, and it ended on the condition
this section set for it rather than on a date: every game has published
under the envelope since 2026-09-21, and the last bare baseline, pokemon's,
was rebuilt on 2026-09-24. Nothing bare can arrive any more, so `Unwrap`
refuses a document that is not an envelope instead of handing it back
whole.

### 2.1 Sets

Keys are set codes: the catalog group's abbreviation, upper case, repaired
where the catalog leaves it blank or claims it twice (a derived code, or the
abbreviation with `-<groupId>`, then `-2`, `-3`… where that too is taken).
A code is never claimed twice; Gundam, One
Piece and Palworld also refuse a build whose set count differs from its
populated group count.

| field | meaning |
|---|---|
| `name` | the catalog group's name (Pokemon strips a leading code such as `SWSH07:`) |
| `releaseDate` | `YYYY-MM-DD`, the group's, or YGOPRODeck's where the catalog's is a placeholder; absent where no source dates the set |
| `type` | `"promo"` on the sets that hand out promotional printings; absent otherwise |
| `baseSetSize` | the set's printed size; only where the game prints or publishes one (see §3.4) |
| `abbreviation`, `symbol` | Pokemon: the code and the tcgdex/pokemontcg.io symbol URL |
| `collectorNumberMax` | Riftbound, from the gallery |

A set upstream publishes and the catalog has no group for is **minted**
from upstream's own code, name and date (lorcana, fleshandblood, pokemon,
riftbound). A fleshandblood set of promos the dataset gives no date takes
the date of the catalog's largest promotional group, the game's running
promo series. A set holding neither a card nor a sealed product is refused
(pokemon) or never emitted.

### 2.2 Cards

Common to every game:

| field | meaning |
|---|---|
| `id` | the entry's uuid, see §2.4; unique across the file |
| `name` | the card's name, as the game's own list spells it; parentheticals that are part of the name stay (`"Dark Magician (Arkana)"`, `"Unicorn Gundam (Destroy Mode)"`) |
| `setCode` | key into `sets` |
| `number` | the collector number as the card prints it, without the printed total (`"SWSH252"`, `"GD03-057"`, `"072"`, `"Z"`); a string in every game, because an absent number and a printed `0` are different facts and an integer spells them alike; absent on the few products the catalog files with none |
| `total` | Pokemon and Lorcana: the printed total behind the slash (`"167"`, `"204"`, Lorcana's promo runs `"P1"`), kept apart because it is the set's fact and the only thing telling `8/102` from `8/130`, or `1/204` from `1/P1` |
| `rarity` | the catalog's rarity by the name its rarity table gives it ("Super Rare", never the code "SR" One Piece and Palworld's trial decks are filed under), corrected where the catalog's own name says another (Yu-Gi-Oh reads a rarity written into a name as the rarity) |
| `finish` | the catalog's printing name for the sku this entry prices: `Normal`, `Holofoil`, `Reverse Holofoil`, `1st Edition`, `Unlimited`, `Rainbow Foil`, `Cold Foil`… One entry per sku printing; the catalog decides which exist |
| `variant` | the catalog's qualifiers, joined with spaces, wording untouched: the prose everything below is distilled from |
| `promoTypes` | the promotions the printing wears, as lowercase slug tokens (§3.1); absent when none |
| `watermark` | the mark: which copy of this number the printing is (§3.2); absent when none. Flesh and Blood, One Piece, Pokemon and Yu-Gi-Oh write one |
| `language` | the printing's language where it is not the game's default (`"Japanese"`, `"German"`) |
| `originalReleaseDate` | a date a label stated that the set's date does not cover (§3.3) |
| `image` | the catalog image at the 400-wide rendition; Pokemon and Lorcana also carry `images.{full,thumbnail}` |
| `identifiers` | the card's ids as strings under go-mtgban's names (below): `tcgplayerProductId` on every priced entry; the upstream id beside it or instead of it |
| `color`, `pitch`, `type`, `attribute`, `artist` | game facts where the source carries them: Flesh and Blood `pitch` ("Red", "Yellow" or "Blue") in place of a colour, Gundam and Palworld colour and card type, Yu-Gi-Oh attribute, One Piece colour and type |
| `colors`, `pitches`, `attributes`, `types` | the same facts as lists, each under the game's own name, which is what a reader takes: One Piece's, Lorcana's, Gundam's and Palworld's `colors`, Flesh and Blood's `pitches`, Yu-Gi-Oh's `attributes`, and the `types` a Pokemon prints (tcgdex's, else the catalog's Card Type; none on a Trainer or Energy). Riftbound's `domain.values` is a list already |

Per game, on top of the common keys: under `identifiers`, `fabId`
(fleshandblood), `tcgdexId` (pokemon), `bandaiId` (onepiece), `konamiId`
(yugioh, only where the passcode join is unambiguous and not contradicted
by the name), `mcmId` (lorcana, onepiece, pokemon), `cardtraderId`
(lorcana, onepiece) and `formerTcgPlayerId` (pokemon, the product TCGplayer
deleted that sold the card); `printings[]` (lorcana, §2.5).

A card's `identifiers` is where its ids are published; there is no
`externalLinks` key on a card or a sealed entry. The names:

| id | `identifiers` |
|---|---|
| the TCGplayer product | `tcgplayerProductId` |
| the Cardmarket product | `mcmId` |
| the CardTrader blueprint | `cardtraderId` |
| the upstream's own | `fabId`, `bandaiId`, `konamiId`, `tcgdexId` |
| the products TCGplayer deleted | `formerTcgPlayerId`, the first of the list |
| a foil TCGplayer sells as a product of its own | `tcgplayerAlternativeProductId`, the first of the list |
| the Cardmarket product of that foil | `mcmAlternativeId`, the first of the list |

Every value is a string, a number spelled as a decimal. A zero or empty id is
left out, and a card with no id has no `identifiers` key. When the key is
present its object is non-empty and every value a string. A build with a card
whose list holds more than one id is refused, naming the card, since only the
first would be published. The builders hold a card's ids as a typed
`emit.Links` and spell `identifiers` from it at publish; `Links` itself is not
published. Lorcana's `tcgPlayerUrl`, `cardmarketUrl` and `cardTraderUrl` are
not published. The vocabulary check sets `identifiers` aside. A sealed entry's
`identifiers` are §2.3's.

### 2.3 Sealed

`id`, `name`, `setCode`, `releaseDate`, `image`, `identifiers.tcgplayerProductId`.
The sealed side is every catalog product the game's category does not type
as a card: boosters, decks, bundles, tins that hold cards. No accessories
reach a builder, structurally, because TCGplayer files supplies under a
category of their own. Do not add a name filter for accessories; a check
in 2026-09 found 128 of 130 names such a filter flags are real product.

A sealed entry's `identifiers` is an object of strings under go-mtgban's
identifier names: a TCGplayer product's entry always holds its
`tcgplayerProductId` (the product id as a decimal string), with or without
`-sealed-ids` (§5), and given the file whichever store ids (`mcmId`,
`csiId`, ...) it lists for it. Without the flag, or with a file the build
cannot read, an entry holds its product id alone.

The file also lists products TCGplayer does not sell, with no
`tcgplayerProductId`. Each becomes a sealed entry of its own, after the
catalog's, in set code then name order: `name` and `setCode` are the
file's, `releaseDate` and `image` are empty and
`identifiers` holds the store ids alone. Its `id` is minted from set and
name: the set code as the game stems it (`emit.IDStem` in Pokemon, lower
case elsewhere), a dash, and the name lowered with every run of anything
but `a-z` and `0-9` folded to one dash (`gd01-newtype-rising-booster-box-japanese`).
One is set aside, and named in the log with the reason, when its set is
not in the document (unknown set), its name folds to nothing or to digits
alone (unusable name), a sealed entry already in the same set has a name
that folds the same, case and punctuation aside (name taken), or its id
is already a sealed entry's or a card's (a printing's uuid too, in Lorcana
and Riftbound) or another list-only product mints it too, when every one
of them is set aside (id taken).
Where the ids come from, and what each failure does:
`docs/sealed-store-ids.md`.

### 2.4 Ids

An id is generative: spelled from the number, the product and the printing
by rule, every build, with no map behind it. The loader treats it as
opaque. The spellings per game, with `<suffix>` = `emit.FinishSuffix` of
the printing name (`""` for the plain printing, else `_` plus the slug:
`_holofoil`, `_1stedition`, `_rainbowfoil`):

| game | priced entry | minted entry |
|---|---|---|
| fleshandblood | `<number>_<productId><suffix>` (`her156_664534_rainbowfoil`) | `<number><suffix>` (`her156_rainbowfoil`) |
| gundam | `<number>_<productId><suffix>` (`gd03-057_673481`) | `<number>` alone; hand-carried reprints `<number>-<label><suffix>` (`gd01-073-premium-card-collection-02_holofoil`) |
| onepiece | `<number>_<productId><suffix>` | hand-carried: `<number>_ct<blueprint><suffix>`, or `<number>_mkm<cardmarketId><suffix>` where CardTrader has no blueprint, and `ct<blueprint><suffix>` for a DON!! card, which has no number; Cardmarket: `<number>_mkm<cardmarketId><suffix>` |
| palworld | `<number>_<productId><suffix>` | `<number>` alone |
| pokemon | `<number>-<total>_<productId><suffix>` (`226-164_268081`, `sm04_147224`) | tcgdex: `<tcgdexId><suffix>`; Cardmarket: `<number>-<total>_mkm<cardmarketId><suffix>`; a product TCGplayer deleted keeps its priced spelling, of the deleted id |
| yugioh | `<number>_<productId><suffix>` (`blgg-en116_695673_1stedition`) | `<number><suffix>`, lower-cased (`lob-e003_unlimited`, `dl1-e001_limited`) |
| riftbound | the gallery's own id (`unl-131-219`); uuids per printing `unl-131-219`, `unl-131-219_foil` | adopted and sealed: `<set code>-<productId>`, lower-cased |
| lorcana | integer: LorcanaJSON's card id; uuids per printing `1951`, `1951_coldfoil`, `1951_holofoil` | `-<productId>`, uuids `m-714954`, `m-714954_holofoil` |

A product with no collector number takes the bare product id as its stem.
The number in an id is lower-cased and its separators folded to dashes;
Yu-Gi-Oh only lower-cases it. The two namespaces of a game (with
and without `_<productId>`) can never collide, which is what lets a minted
entry stand beside a priced one without a check; TCGplayer never reuses a
product id, so a deleted one cannot meet a live one either.

### 2.5 The two other shapes

**Riftbound** publishes the card-gallery payload itself with the catalog
merged in, under `data`. The cards are at
`data.pageProps.page.blades[].cards.items[]`; each item keeps the gallery's
own fields (`id`, `name`, `publicCode`, `set.value.{id,label}`,
`rarity.value.id`, `cardImage.url`) and gains `setCode`, `number`, `image`,
`identifiers.tcgplayerProductId` and `printings` (`{finish, id}`, one per
finish the catalog prices), the names every game shares and the ones
`matcher/riftbound` reads. A gallery card naming no product, because
the catalog sells none or prices the one it has in nothing yet, carries no
`tcgplayerProductId` and one printing per finish the catalog knows. A catalog
product the gallery has no row for is adopted as a printing with the same
shape, named as the gallery names its card where the gallery carries another
printing of it, its `domain` taken from a gallery printing of the same name or
else from the catalog's `Domain`. One the catalog files with no number carries
neither `publicCode` nor `number`. The sealed products at
`blades[].sealed.items[]` are ours alone and carry only the shared names: `id`,
`name`, `setCode`, `releaseDate`, `image` and `identifiers`, which holds
`tcgplayerProductId` and, under `-sealed-ids`, the store ids; the products only
that file lists join them as §2.3 says, once the cards' ids and their
printings' uuids are final. There is no `cards` key at any level;
`internal/vocabulary`, `internal/datastorediff` and `internal/baseline`
(through a reader the builder supplies) walk the path.

**Lorcana** publishes LorcanaJSON's card objects with the catalog merged in,
likewise whole under `data` — upstream's own `metadata` key travels with
them untouched, and is not the envelope's `meta`:
`identifiers.tcgplayerProductId` and `tcgplayerAlternativeProductId` (a foil
TCGplayer sells as a product of its own, the Panorama foils; a card takes at
most one, and a further candidate is minted as a card of its own),
`mcmAlternativeId` (the Cardmarket product selling that same foil, the later
version of the card's own `mcmId` at its number), and a `printings[]` array of
`{finish, id, promoTypes}` with one uuid per finish the catalog sells;
upstream's `foilTypes` is folded into it and removed, and is what names the
finishes of a card the catalog sells none of. Upstream's card for a product
priced in nothing yet is one of those: its product id is dropped until the
product is priced. The catalog decides which finishes exist (a card upstream
calls foil-only still gets a nonfoil uuid when TCGplayer sells one); upstream
still names the foil sub-type as a
`promoTypes` label. A promo on a TCGplayer promo shelf also carries the label
its product name qualifies it with ("(Puzzle Promo)", "(Store Championship
Participant)"), as a minted card always has. `baseSetSize` comes from upstream's `cardCounts.base`.
A card sits in the set of the catalog group that sells it: a promo on
TCGplayer's promo shelf (D23, DLPC, D100), not in the set upstream says it
is legal in, and a card the catalog sells nowhere in upstream's own set.

## 3. Field semantics that carry rules

### 3.1 `promoTypes`

The query vocabulary of promotions. Each token is `^[a-z0-9]+$`, at most
`vocabulary.TokenLimit` = 22 characters, spelled by `emit.PromoSlug`
(lower case, letters and digits, nothing else). The words behind a token
are the loader's to keep (its word table, `promoTypeLabels`); this side
publishes the token and keeps the words in `variant`.

What is a token and what is not, the same in every builder:

- **A rarity is not a label.** A qualifier equal to the entry's rarity is a
  restatement and goes; a qualifier naming *a* rarity is the rarity
  (Yu-Gi-Oh publishes it as `rarity`).
- **A finish is not a label.** `holo`, `nonholo`, `holofoil` on the sku
  they describe are the finish field; where two products share a number
  apart from finish, the wording becomes the mark.
- **A number is not a label.** Bare numbering, a deck place (`#42
  Charizard Stamped` is card 42 of the Charizard deck), a span
  (`SWSH287-290`), a restatement of the entry's own number.
- **A subject is not a promotion.** What the card pictures stays the
  variant it is: a Gundam form or part, a Pal on a Soul card. Where it is
  the only thing telling two printings apart it is also the mark: a
  Pokemon on a promo, a character on a DON!! card. Tested against the card names
  the datastore carries where the game names every printing alike.
- **A set the shelf reprints from is provenance, not promotion**, on the
  shelves that hold cards from everywhere (Deck and Blister Exclusives, the
  jumbo cards, the Burger King and World Collection promos, the miscellany),
  and a label that is a set name plus a promotion splits (`Team Up Stamped`
  is `stamped` with the set as the mark).
- **One label, one spelling.** Folded to the wording most listings arrive
  in; a tie folds nothing; the sealed side is the authority where the
  singles disagree; a hand table names the rest, and reports rows nothing
  uses.
- **A token names a promotion in its own right.** A set name in front of a
  promotion comes off at any length when what is left is a label the
  catalog writes on its own (`Prerelease`, `Stamped`), and is forced off
  past 22 characters.

The checks `internal/vocabulary.Check` runs on a built file: `NotSlugs`
(a token that is not a slug), `TooLong` (past 22 characters *and* holding a
published set name), `RarityEchoes`, `FinishEchoes`, and `Alike` (two
printings no published field tells apart). Different products alike that way
are `Shared` instead, logged and published, up to the
`emit.SharedIdentityLimit` pairs the re-read lets through (§4).

### 3.2 `watermark`, the mark

Which copy of a collector number this printing is, where nothing else says:
the player whose World Championship deck a card came in, the set a shelf
reprinted it from, the character on a DON!! card, the Duelist League ink,
the deck and place of a Battle Academy stamp, the finish where two
products differ by nothing else, a print run (`red cheeks`, `black dot
error`), an energy kind, an instalment (`series 7`). Lower case, words and
spaces, the catalog's own wording. It is published wherever the label is
one of these by nature, and put back by the **collision guard** wherever a
dropped label turns out to be the only thing between two printings: every
drop is set aside rather than deleted, and the guard compares
`name|number|total|setCode|rarity|finish|promoTypes|watermark|date|language`
after the drops. The guard has caught something in every game it was
written for.

### 3.3 `originalReleaseDate`, `language`

A fact a fold would take away is published as a field rather than folded
away: the year in `World Championships 2013` (18 spellings of one promotion
otherwise) and the language in `Japanese Meiji Chocolate Exclusive Promo`.
The ink in `Dark Magician Girl (Blue)` is the mark (§3.2). The date is published only where the
set's own date does not already cover it, which is what makes it an
*original* release date; the TCGplayer catalog carries no per-product date
and its group dates are wrong for every promo bucket. A copyright year
(`2021 Copyright Date`) is a mark, not a date.

### 3.4 `number`, `total`, `baseSetSize`

`number` is as the card prints it; the loader's `PlainNumber` folds the
padding and the total. Two spellings that differ by zero padding alone are
one number and the card's own spelling wins over a padded catalog field
(Flesh and Blood's `HER0156` is `HER156`). A set size is published only
where the game prints one on the card (Pokemon, read back off the cards
that agree) or publishes one in data (Lorcana `cardCounts.base`, Riftbound
`collectorNumberMax`); Yu-Gi-Oh, Flesh and Blood, One Piece, Gundam and
Palworld publish none and none is derived from the highest number carried.
A pooled set whose cards print different totals (World Championship Decks,
the promo shelves) carries no size; 58 of Pokemon's 226 sets are like that.

A card's own `total` is the denominator its face prints, which is not the
set's size and is not always a number: Lorcana numbers a set's promos from
1 alongside the set's own cards and prints the run in place of the size,
`1/P1` beside `1/204`, so the number alone named two cards on 155 of its
(set, number) pairs. Lorcana's is read from `promoGrouping` where upstream
writes one and from the leading `N/D` of `fullIdentifier` otherwise; the
two never disagree on the 185 cards carrying both, and the grouping is
read first only because seven identifiers spell the promo number last.

## 4. Invariants every build enforces

`validate` re-reads the encoded output before anything is written,
peeling it through `emit.Unwrap` first: the output is the envelope now,
and a check that decoded the top level would validate a shape nothing
publishes. Lorcana and Riftbound, whose documents hold a card's printings
inside it, read theirs one printing at a time into the same checks.
Refused
in every game: a card or sealed entry carrying an `externalLinks` key; a
card whose `identifiers` is not a non-empty object of strings
(`validate.CardIdentifiers`); a card missing its identity fields; an id
outside the id shape; a number carrying whitespace; a duplicate id; more than
`emit.SharedIdentityLimit` (5) pairs of products wearing one identity
(`name|number|setCode|variant|…`, the exact tuple per game) - fewer are a
card TCGplayer listed twice, published and logged; a card in an unknown
set; a product emitting a
finish twice or emitting a set of finishes other than the catalog's skus
for it (**coverage, the zero-skip invariant**); a sealed entry missing its
identity or its set (its identity is its `tcgplayerProductId` or,
with none, a store id from `identifiers`); a set holding no card and no sealed
product, which every builder drops and logs before encoding, so meeting one is
a build's own bug; a build whose every priced printing has no image, which is a
broken image link (one printing without is logged, not refused). Per game on
top: a Yu-Gi-Oh card with no product id that is neither a European first print
(`konamiId` set, number shaped `<PREFIX>-E###`) nor linked by a
`cardmarketId`, a Flesh and Blood minted entry
wearing a priced entry's `fabId` or its set, number and name (both builders
drop and log such an entry before encoding, so the re-read refusing one is a
backstop), a Riftbound gallery with no card blade or two sets under one id, a
Riftbound sealed product wearing a printing's id. Logged in every game rather
than refused: a value of a field `properties` orders that its list lacks, which
publishes sorted last by name. Lorcana alone logs rather than refuses a product
upstream links that the catalog types as no card, since the dump can lag a day
behind upstream.

Then the **baseline guard** (`internal/baseline.Guard`): against the
previous baseline, refuse a card or sealed total that fell by more than
`-against-tolerance` (1%) and more than `MinLoss` (10) entries, or sets that
hold no card any more or lost more than half, once they lost more than
`MinLoss` entries between them or are more than `MinSets` (3); fewer are
logged, since one delisted product empties a set of one card. A set counts as held
the cards a set had that the build still carries under another set (by
`Identity`: product and finish, or the id where nothing sells it); log
every other per-set drop and every move. The sealed total leaves out the
entries only `-sealed-ids` lists (no `tcgplayerProductId`, some store ids):
that file is optional, and a night built without it has lost nothing the
catalog sells. The guard reads a product from `identifiers.tcgplayerProductId`,
and from `externalLinks.tcgPlayerId` on a baseline file that carries
`externalLinks` and lacks it. The sealed recount in the tail demands the
catalog's sealed products plus exactly the entries the file added
(`build.CheckSealed`). Write `-baseline-fit` only when the build holds at least
as much as the baseline, so the baseline only ever moves forward.

And **determinism**: unchanged inputs produce byte-identical output. Every
election, fold and tie-break sorts before it decides, and `OrderedFinishes`
breaks a shared `displayOrder` by name.

## 5. The builders

Common flags: `-tcg-catalog <file>` (required), `-o <file>` (stdout by
default), `-against <baseline.json>`, `-against-tolerance <fraction>`
(0.01), `-baseline-fit <path>`, `-sealed-ids <file>` (optional).

`-sealed-ids` reads the list of a game's sealed products that the
repository `mtgban/non-mtg-sealed` publishes to the bucket as
`<game>/sealed/sealed-ids.json.xz`: set code, then product name, then that
product's identifiers, every value a string. The ids are decided and
reviewed there, and nothing here edits them. A build never waits on it.
Its `ignored` section, the store products that are not ours, is for
go-mtgban's scrapers, and the build passes over it.
Without the flag the build publishes what it did before, and logs
nothing of it; with a file it cannot read (bad JSON, `null` in place of
an object, a key given twice at any level, an empty set code or name, an
identifier whose value is not a string, a product with no identifiers, a
`tcgplayerProductId` that is not a positive decimal or is listed twice) it
logs `sealed ids: ...; building without store ids` and publishes as though
it had none. A store id is published under whatever name the file gives
it. One whose name or value is empty or has space at either end is dropped
alone and counted in one line; leading zeros are kept. A file it reads logs
`sealed ids: read N products, M of them not sold by TCGplayer`.

| game | category | upstream | upstream flags | what upstream adds |
|---|---|---|---|---|
| fleshandblood | 62 | the-fab-cube `flesh-and-blood-cards` (`card-flattened.json`, `set.json`) | `-fab-cards`, `-fab-sets` | `fabId`, pitch colour, artist; mints tokens and cards with no product, joined by dataset product id, then number (padding folded), then numberless same-name product |
| gundam | 86 | yzRobo `gcg-api` `data/cards.json` | `-gcg-cards` | the witness for names; mints the EX Base, EX Resource and Resource tokens; no image or text taken (licence unclear) |
| lorcana | 71 | LorcanaJSON `allCards.json`, the Cardmarket catalog | `-lorcana` (required), `-cardmarket-catalog` (required) | is the datastore; catalog adds product ids and the finishes sold; the Cardmarket catalog names the product of each foil TCGplayer sells apart |
| onepiece | 68 | punk-records `cards_by_id.json`, `packs.json`, the Cardmarket catalog | `-punk-cards`, `-punk-packs`, `-cardmarket-catalog` (required) | the witness for names; `bandaiId` where the pack agrees with the group; 117 printings hand-carried (56 pre-errata, four OP-RP, 54 PRB-01 reprints, one Learn Together deck card, one misprint, one corrected starter leader), 64 from CardTrader blueprints and the 52 PRB-01 reprints and one pre-errata CardTrader has none for from their Cardmarket product; 38 event prizes and promos only Cardmarket and CardTrader sell, on the promo shelf with CardTrader's picture, 19 of them with facts stated by hand; three products the catalog files under another card's number renumbered by product id, and the ones Cardmarket's pre-errata shelf sells beyond them minted from their product, read off the printing their number names |
| palworld | 91 | palworldtcg.gg `api/v1/cards` | `-palworld-cards` | numbers a product the catalog leaves numberless where the list names one card of its set, name and rarity (2 of 17); mints the cards TCGplayer lists no single of; English (`EBP01-001`) and Japanese (`BP01-001`) numbering reconciled to the printed form |
| pokemon | 3 | tcgdex GraphQL, pokemontcg.io sets, the Cardmarket catalog, Card Trader's blueprints | `-tcgdex-sets`, `-tcgdex-cards`, `-pokemontcg-sets`, `-cardmarket-catalog` (required), `-cardtrader-images` | `tcgdexId`, symbols, set dates; Card Trader's picture of a product TCGplayer has none of, joined by product id; mints tcgdex cards and sets the catalog lacks and the Cardmarket-only stamped promos (SEA, Professor Program) from the printing their number names |
| riftbound | 89 | the official card gallery (Next.js data URL resolved from the page) | `-gallery` | is the datastore; catalog decides finishes and adds the products the gallery lacks |
| yugioh | 2 | YGOPRODeck `cardsets.php`, `cardinfo.php` | `-ygoprodeck-sets`, `-ygoprodeck-cards` | release dates, passcodes (`konamiId`), the witness for names; mints the European first-print run of a set the catalog sells only the North American run of; no image (hotlinking forbidden) |

Every upstream flag accepts a path or a URL (`emit.Upstream`: a local file
as it is, or an http(s) request named `datastore-gen/1.0`, bounded at three
minutes and asked up to four times, 2, 4 and 8 seconds apart, on a network
error, a 5xx or a 429). Every builder takes `-upstream-cache <dir>`, which
keeps the last response of each live upstream that decoded into the struct
the build reads and listed something, and answers from it, dated in the
log, when the upstream will not answer. The objects are named for their
flags in `.github/scripts/games.sh` (`cached_objects`): `gallery`,
`lorcana-allcards`, `punk-cards`, `punk-packs`, `ygoprodeck-sets`,
`ygoprodeck-cards`, `fab-cards`, `fab-sets`, `tcgdex-sets`, `tcgdex-cards`,
`pokemontcg-sets`, `cardtrader-images`, `gcg-cards`, `palworld-cards`.

Per-game notes an agent needs:

- **fleshandblood**: one entry per sku printing; pitch colour is read off
  the name (`(Red)`) before the dataset's field; `(Marvel)` stays in the
  name because the loader pins it (paired change outstanding). A product
  the catalog files at another pitch's number of the same card is numbered
  where the dataset prints its own pitch; the catalog's number stands
  wherever the dataset agrees or cannot say.
- **gundam**: rarity is the variant axis (`C`, `C+`, `C++` at one number
  are three products); promotional reprints TCGplayer does not sell are
  hand-carried in `handCarriedPrintings` and stand down when a product
  appears.
- **lorcana**: a set code covers the set and its promo runs alike, because
  upstream files them under one and tells them apart by the denominator
  (§3.4); the puzzle inserts, lore cards and oversized components the
  catalog files with no `Number` carry no number rather than a `0`, which
  is only what an empty string parses to. The number is a string like
  every other game's, which it was not until the absence had to survive a
  consumer's own decoding: the re-read refuses any other type, so a build
  publishing an integer again cannot get past it.
  An upstream card with no id, name or set, or left in a
  set nothing lists, is set aside and logged, its product minted; more than
  ten refuse the build.
- **onepiece**: DON!! cards are all named `DON!! Card`, so the character on
  one is the mark, tested against the card names in the catalog with the
  epithet fold (`Rocks D. Xebec` is `Rocks.D.Xebec`); labels are cut at the
  pack seam (`Store Championship` + `Participation Pack`).
- **palworld**: each rarity of a card has a number of its own, and two
  products share one only where the set was printed twice (162 numbers of
  BP01, the second labelled `2nd Edition`); every published number wears
  the English prefix.
- **pokemon**: the biggest builder; a qualifier is part of the name where
  tcgdex's own name for the card carries it; the promo shelves (`shelfNames`)
  read a set name as provenance; `variantOnlyQuals` is the hand list of
  marks; 22-character tokens split at a set or Pokemon head when the tail
  is a label the catalog writes on its own; a printing wearing a Play!
  Pokemon event's token (`organizedPlayTokens`) also wears `organizedplay`,
  the category Lorcana's upstream publishes and neither Pokemon source does.
- **riftbound**: a group the gallery has no set for becomes its own set,
  including a group sold only sealed, so its sealed is not orphaned; a two-faced token product keeps both faces in
  its number; minted sets publish no size. A gallery render listing a card
  row twice is fetched again, up to twenty times, and the build refuses one
  that never comes back clean.
  A row naming no id, name or set, or a set neither the
  gallery nor the catalog lists, is set aside and logged, its product adopted;
  more than ten refuse the build.
- **yugioh**: editions (`1st Edition`, `Unlimited`, `Limited`) are the
  finish; a rarity written into a name is the rarity; Speed Duel deck
  letters `(A)`…`(G)` stay in the name because the loader pins them
  (paired change outstanding); passcodes are checked against the name and
  withheld on contradiction. `mintEuropeanPrints` runs after `foldPromoTypes`
  (so the fold cannot rewrite its own label) and mints a `card_sets` code
  shaped `<PREFIX>-E###` for a set this build publishes, when no priced
  product already carries that exact number (that product's plain rows wear
  the label instead) and the joined North American
  sibling is itself a plain row - a labelled sibling (a qualifier like
  Dark Hole's "Magic") would leave every candidate a variant and no plain
  listing able to choose between them, so that code stands down instead:
  one entry per run the sibling's plain rows sell, in `europeanFinishOrder`
  (Unlimited, 1st Edition, Limited), or, with no sibling or none of those
  runs, one entry at the set's own default run (the first in that order the
  set actually prices, which is a search order, not a claim about which run
  is historically earliest), each carrying the "European" variant and
  `european` promo type and the North American sibling's name, type,
  attribute and
  rarity - never YGOPRODeck's own name or `set_rarity`, so the label
  stays the only difference between the two rows (a sibling's modern
  Konami rename, or YGOPRODeck's own rarity reading where it differs from
  the catalog's, would otherwise let a listing that names one leave the
  North American row for the European one). The 3 cards with no sibling
  mint YGOPRODeck's own name, type, attribute and `set_rarity` instead,
  the rarity spelled through this build's own rarity table (Short Print
  and Super Short Print folded to Common). A bad upstream rarity on an
  unjoined candidate, a set pricing no card, or an unverifiable unjoined
  name each stand their own candidate down and are logged, rather than
  stopping the build. See `docs/yugioh-european-prints.md`.

## 6. Internal packages

**`internal/emit`** — `Datastore`, `Set`, `Card`, `Sealed`, `Printing` and
`Links`, the entries of §2.1–§2.3 and §2.5 as typed structs: six builders
build their whole document from them and Lorcana and Riftbound what they
add to their upstream's, so a field name is the compiler's to check. A
struct encodes its fields in the order it declares them, which is the order
§2 lists them in; a document `vocabulary.Fit` re-encodes comes out with a
map's sorted keys instead. `FinishSlug`, `FinishSuffix`, `PlainPrinting`,
`OrderedFinishes`, `PromoSlug`, `PlainQuotes`, `ImageURL`, `Fetch`,
`StringsOf`, `ReadCatalog`, `Coverage`. `Links.Identifiers`, `IdentifiersOf`
and `Datastore.Identify` spell a card's `identifiers` from its links, which
are held typed and not published (the entry's field is tagged `-`). The helpers
every builder used to carry; one spelling each. `ReadCatalog` reads the
tcgdumper dump and refuses another game's; `Coverage` is the zero-skip
invariant. `PromoSlug` and `FinishSlug` are one function under two names.
`Envelope`, `Today` and the `SchemaVersion` constant spell §2's wrapper;
`Unwrap`, `UnwrapDocument` and `ErrUnknownSchema` read it back. One spelling
each, for all eight builders and for every reader of a built file — the peel
was eleven copies of a `json.RawMessage` peek before, and a discriminator that
has to be fixed in eleven places is fixed in none.

**`internal/build`** — `Game`, `Build`, `Start`, `ReadCatalog`,
`LogCatalogf`, `GroupsByID`, `SplitProducts`, `Split`, `Coverage`,
`LogCoverage`, `ProductsIn`, `Sets`, `SetTally`, `SealedEntries`,
`GroupShelf`, `SealedIDs`, `CreatedSealed`, `AddCreated`, `ItemIDs`,
`ProductIDs`, `Capped`, `Contract`, `CheckSealed`, `Publish`, `Encode`, `Write`. What every
builder's main does alike: the common flags (`-o`, `-tcg-catalog`,
`-upstream-cache`, `-against`, `-against-tolerance`, `-baseline-fit`,
`-sealed-ids`), the
catalog read, the split into singles, sealed and unpriced, the coverage
contract, the set and sealed entries (`emit.Set`, `emit.Sealed`, each
sealed entry with the identifiers `-sealed-ids` holds for it), the
entries for the products only that file lists (`CreatedSealed`, which
`AddCreated` calls on a typed document and Lorcana and Riftbound call with
`ItemIDs` of their cards), and the
tail (`Publish` fills the cards' identifiers before it encodes; encode, plain quotes, `FitInto`, re-read, sealed recount, baseline
guard, write). The builder calls each piece where its log goes, so the
logs read as they did. Lorcana and riftbound take the flags, the catalog
read, `SealedIDs`, `CreatedSealed`, `ItemIDs`, `CheckSealed`, `Encode` and
`Write`, and read their own shapes back.

**`internal/validate`** — `Rules`, `Card`, `Sealed`, `Counts`, `Datastore`,
`SetCode`, `CardIdentifiers`, which refuses a card carrying `externalLinks`
or an `identifiers` that is not a non-empty object of strings. The re-read of a
built file six builders share (lorcana and riftbound read their own shapes):
the shared checks once, and each game's identity fields, minted key and own
checks as its `Rules`. A `Sealed` carries its `Identifiers`, which is what lets
a product only the sealed ids list pass as identified.

**`internal/sealedids`**, with `Read`, `IDs`, `Created`, `TCGplayer` and
`IsStore`, reads the `-sealed-ids` file (§5) and refuses a malformed one
whole, dropping alone an id it cannot use. `IDs.Identifiers(productID)`
answers a TCGplayer product's identifiers, its own id included;
`IDs.Created()` lists the products with no `tcgplayerProductId`, sorted by
set code then name; `IDs.Unused()` the TCGplayer product ids no sealed
entry asked for; `IDs.Listed()` and `IDs.Dropped()` what the file held and
what was dropped, for the log. A nil `IDs`, which is what a build without
the file holds, answers nothing.

**`internal/baseline`** — `Counts`, `Count`, `Identity`, `MinLoss`, `MinSets`, `Reader`, `Regression`,
`Options{Against, Tolerance, FitPath, Unit}`, `Guard`, and `CountSealed` over
`SealedEntry`, which leaves out the sealed entries only the sealed ids list
(§4), and `TCGplayerID`, which reads `identifiers.tcgplayerProductId` and
falls back to `externalLinks.tcgPlayerId` on an older file. Riftbound hands
`Guard` a reader of its own for its shape, which reads the same way. `Count`
peels through `emit.Unwrap`, so a baseline that is not an envelope stops the
build at `-against`: "not a datastore envelope".

**`internal/vocabulary`** — `TokenLimit`, `Slug`, `Printing`, `Problems`,
`Check`, `Fit`, `FitInto`, `SetNames`, `ReadDatastore`, `ErrNotDatastore`.
Every builder passes its encoded output through `FitInto`, which takes off
each printing the tokens `Check` would refuse and logs them, and returns the
bytes untouched when there are none; `SetNames` and
`ReadDatastore` peel through `emit`, the envelope being plumbing rather
than an answer this package re-derives. `Slug` is kept
separate from `emit.PromoSlug` on purpose: a check that spelled its tokens
with the builders' own function would pass a builder whose spelling had
gone wrong. `TestPublishedVocabulary` reads `STORE_DIR/<game>.json` for the
eight games, skipping a file that is absent or is not an envelope: the raw
upstream, or a build from before the envelope.

**`internal/datastorediff`** — `Compare(before, after) (Change, error)`,
`Change.String()`: ids added and removed, fields published and dropped
(by name), values reworded, sets and sealed counted, read off
`emit.GalleryBlade` for Riftbound; any other key that moved is named, and
entries only put in another order are said to be, so "no change" is said of
the same document alone. Both sides are peeled by
`emit.UnwrapDocument`, and a bare side is refused, so a range tagged again
now has to start after the envelope. Only meaningful when both files were
built from one catalog.

**`internal/buildtest`** — `Run(t, game, upstream flags...)`: builds the
binary, runs it twice offline on its `testdata` fixture, demands identical
bytes, and compares the build to `testdata/golden.json`, one card or sealed
product to a line, with `meta.date` held still (`-update` rewrites it). It
then demands two refusals of the same binary: every single listed eight more
times, and the fixture against a baseline with 20 more sealed products.

## 7. Workflows

**`ci.yml`** (push to master, pull requests): gofmt `-s`, vet, revive
1.17.1, staticcheck 2026.2.2, govulncheck, build, `go test -race`.

**`hostile-review-wake.yml`** (a pull request opened, pushed, reopened or
marked ready, unless it touches only Markdown or `docs/`): one curl, no
checkout, that posts the pull request's number, title, tip and refs to the
hostile review's webhook so it reviews the change. Skipped on drafts, fork
and Dependabot pull requests, which get no secrets. Same file as
go-mtgban's. Secrets: `HOSTILE_REVIEW_WEBHOOK_URL`,
`HOSTILE_REVIEW_WEBHOOK_KEY`.

**`publish.yml`** (`workflow_dispatch` with `game` and `rebaseline`, which
the nightly catalog dump sets off once it is up; no cron of its own):
one job compiles every builder and the vocabulary check
(`go test -c ./internal/vocabulary`) for the run; then per game, the games
running side by side,

1. `b2 file download b2://mtgban-datastore/<game>/tcgplayer-catalog.json.xz`;
2. the baseline, `<game>/<game>.baseline.json.xz`, else the published
   `<game>/<game>.json.xz` to seed one, else nothing (`fetch_baseline`):
   the bucket listing says which there is, and a listing or a download
   that fails is that game's failure, never a game without a baseline;
3. the game's upstream caches (`<game>/<object>.json.xz` for each of its
   `cached_objects`, missing until its first publish); Lorcana, One Piece
   and Pokemon: the required `<game>/cardmarket_catalog.json.xz`; and the
   game's `optional_objects`, today `<game>/sealed/sealed-ids.json.xz`
   (`fetch_optional`): the bucket listing is read first, so an object it
   lacks is said and the game builds without it, while a listing that
   fails three tries running, or an object listed that will not download
   or decompress, fails that game's publish and leaves its last datastore
   up;
4. `bin/<game> -tcg-catalog tcgplayer-catalog.json [-against
   previous.json] [-lorcana …] -upstream-cache . [-cardmarket-catalog …]
   [-sealed-ids sealed-ids.json] -baseline-fit baseline.fit -o <game>.json`,
   `-sealed-ids` only when step 3 left the file on disk, its log kept in
   `build.log`, which raises a `::warning::` naming the game when the file
   was on disk and the log says the build went without store ids
   (`warn_sealed_ids_unread`);
5. `STORE_DIR="$PWD" bin/vocabulary.test -test.run TestPublishedVocabulary`;
6. `xz -9`, upload `<game>/<game>.json.xz`, and the same bytes as
   `<game>/<game>.baseline.json.xz` only when `baseline.fit` exists; the
   upstream caches go back up, the optional objects never do, being
   `mtgban/non-mtg-sealed`'s;
7. optionally tell `https://<game>.mtgban.com/api/load/datastore` to
   reload, signed with `BAN_SECRET`, for the games in `RELOAD_GAMES`, once
   the datastore is up, whether or not the baseline and the caches went up
   after it.

One publish of a game runs at a time; a third waiting for it drops the
second, which would have built the same game from older inputs, and no
other game's.

Secrets: `B2_APPLICATION_KEY_ID_DATASTORE`, `B2_APPLICATION_KEY_DATASTORE`,
`BAN_SECRET`, and `CARDTRADER_TOKEN_BEARER` for Pokemon's pictures, optional;
variables: `DATASTORE_LORCANA`, `RELOAD_GAMES`.

**`tag-output-changes.yml`** (push to master, or a dispatched range): for
every commit, builds each touched game at the commit and at its parent on
one catalog and one set of upstream responses, runs `datastorediff`, and
tags the commit `<game>-vN` with the one-line difference when there is
one. A push measures from where the last finished run ended, the commit
`refs/tagged/through` names on the remote, or from the newest tagged commit
where nothing names one; a range that failed, or that the queue dropped, is
in the next one's. A tag the remote refuses holds back its game's later
ones, and fails the run. Secrets: the two bucket keys, and optionally
`TAGGING_DEPLOY_KEY`, a deploy key with write access, for a commit whose
workflow files are not master's. A change under `internal/`, `go.mod` or `go.sum` counts as touching
every game. An optional object is fetched the same way as in the publish,
pinned only when the bucket had it, and handed to a commit's build only
when that commit's `cmd/<game>/main.go` or `internal/build/build.go` names
the flag, so a parent from before `-sealed-ids` builds as it always did.
`measure.yml` (`pr-measure.sh`) fetches and builds through the same
`games.sh` functions, so it does the same. It does so in two steps, `fetch`
with the bucket's key and `build` without it, since what it builds is a pull
request's code.

## 8. The consumer's contract

go-mtgban loads each file through `matcher/<game>` and locates it by
environment variable: `FLESHANDBLOOD_PATH`, `GUNDAM_PATH`, `LORCANA_PATH`,
`ONEPIECE_PATH`, `PALWORLD_PATH`, `POKEMON_PATH`, `RIFTBOUND_PATH`,
`YUGIOH_PATH`, absolute paths. All eight loaders read §2's envelope and,
since go-mtgban's `710af946d`, nothing else. What it reads, and therefore
what a change here must keep true:

- **Identity** is `name` + `number` (+ `rarity` where the game sells one
  number at several rarities; + `total` in Pokemon, and in Lorcana where
  the number alone answers twice), narrowed by the
  edition a storefront names. The loader folds the number's padding and
  total itself.
- **`promoTypes`** are declared as tags and used to tier candidates: a
  listing whose wording names a token reaches the printing wearing it; a
  listing naming none means the printing wearing none. A token's words come
  from the loader's `promoTypeLabels` table; a multi-word token with no row
  is reported as due by `internal/vocabulary.TestLoadersReadWhatIsPublished`
  there, without failing it.
- **`watermark`** narrows when the wording names it, and an unmarked
  printing outranks a marked one for wording that names none (go-mtgban
  #543), which is what let print runs and energy kinds become marks.
- **`variant`** is indexed as the qualified name `name (variant)` for
  search and, in Yu-Gi-Oh, kept per printing so a plain listing means the
  product sold under the bare name.
- **`finish`** maps onto the loader's finish vocabulary (`Holofoil`,
  `Reverse Holofoil`, `1st Edition`…); a printing name it has not been
  taught passes through as itself.
- **`properties`** is the order a loader lists a set's rarities and colours
  in. A value its list lacks loads all the same, sorted last by name, and
  fails `internal/vocabulary.TestLoaderContracts` there.
- **`originalReleaseDate`** is preferred over the set's date wherever the
  loader dates a card; `language` refuses a listing in another language.
- **Riftbound** is read as the gallery payload and **Lorcana** as
  LorcanaJSON, both from under `data`, with Lorcana's `printings[]`
  deciding the uuids.

The measurement that ties the two sides together is go-mtgban's
`TestReplayCatalogNames` (`REPLAY_CATALOG=<catalog> <GAME>_PATH=<file>
REPLAY_OUT=<out>`): every card product name in the catalog, split into
name, number and qualifiers the way a storefront writes them, matched
against the datastore. Its output for the old and the new build, compared
by answer, is what every datastore PR reports. Its `REPLAY_SHELF_TOTALS=1`
mode composes each number over the shelf's usual total, the way a
storefront that derives `number/size` from its shelf writes it.

## 9. Glossary

- **catalog** — the TCGplayer category dump written by tcgdumper: groups
  (sets), products (cards and sealed) with `extendedData` (`Number`,
  `Rarity`, …), skus (printings by `printingId`).
- **printing** — one finish of one product, one entry, one uuid.
- **minted** — an entry or set built from upstream because the catalog has
  no product or group for it.
- **hand-carried** — an entry kept in a table in the builder because no
  source carries it (One Piece pre-errata prints, Gundam promotional
  reprints); each stands down when a source starts carrying it.
- **witness** — the upstream list's own name for a number, which decides
  whether a parenthetical is part of the card's name.
- **election** — the per-number vote that decides the same where no
  witness exists: a qualifier every product of the number carries is name.
- **fold** — collapsing two spellings of one label onto the one most
  listings use.
- **mark** — the `watermark` field: which copy of a number a printing is.
- **collision guard** — the pass that puts a dropped label back as the
  mark wherever losing it would leave two printings identical.
- **shelf** — a catalog group that pools cards from many sets (Deck
  Exclusives, Jumbo Cards, the promo buckets).
- **zero-skip invariant** — the emitted entries carry exactly the products
  the catalog types as a card and prices a sku for. One it prices nothing
  for yet has no printing to carry; it is logged as unpriced, and a builder
  with an upstream list mints the card from it in the meantime.
- **baseline** — the high-water mark a build is measured against;
  `<game>.baseline.json.xz` in the bucket.
- **replay** — go-mtgban's matching of every catalog product name against
  a datastore, the regression corpus for both repositories.
