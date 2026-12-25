# datastore-gen

Builders for the mtgban game datastores. Each command ingests the TCGplayer
catalog dump for its game, joins it against a public card dataset for that
game, and emits one JSON datastore, published to
b2://mtgban-datastore/<game>/<game>.json.xz for go-mtgban and the website to
consume.

The builders are standalone on purpose: no dependency on go-mtgban, no
external modules beyond the catalog reader (go-tcgplayer) and the Cardmarket
reader (go-cardmarket), types duplicated rather than imported, so a
datastore change never drags a library upgrade behind it.
What they do share lives under internal/ - the baseline guard every one of
them runs before writing - which is inside this module and drags nothing.

- cmd/riftbound - Riftbound (League of Legends TCG), from the official
  card gallery and the category 89 catalog dump
- cmd/lorcana - Disney Lorcana, from LorcanaJSON and the category 71
  catalog dump
- cmd/onepiece - One Piece Card Game, from the category 68 catalog dump
  annotated with punk-records' mirror of the official Bandai card list
- cmd/yugioh - Yu-Gi-Oh, from the category 2 catalog dump with release
  dates filled from YGOPRODeck's set list
- cmd/fleshandblood - Flesh and Blood, from the category 62 catalog dump
  annotated with the-fab-cube's card dataset
- cmd/pokemon - Pokemon, from the category 3 catalog dump annotated with
  the tcgdex card database
- cmd/gundam - Gundam Card Game, from the category 86 catalog dump
  annotated with yzRobo's gcg-api mirror of the Bandai card list
- cmd/palworld - Palworld OFFICIAL CARD GAME, from the category 91 catalog
  dump annotated with palworldtcg.gg's card API

One command builds no datastore:

- cmd/datastorediff - reads two built datastores and says what the second
  did to the first, for the tagging below

## The repository is tagged by what it published

Every commit that changed a game's datastore carries a `{game}-vN` tag,
numbered per game in commit order. About half the commits here leave the
built output byte-identical - a comment, a log line, a refactor that lands
on the same bytes - and the tags are how the other half can be found
without reading every message and hoping it was accurate.

They are made by .github/workflows/tag-output-changes.yml, which builds
every game a pushed commit could have touched, at that commit and the one
before it, and compares the two. Both sides of every comparison read one
catalog and one set of upstream responses, fetched once per run, so a card
TCGplayer added overnight is present in both and cancels out; what is left
is the code's doing.

A run starts from where the last finished one ended, which the remote keeps
in `refs/tagged/through`, so a run that failed or was dropped from the queue
is measured by the next. GitHub refuses the workflow's own token a tag on a
commit whose workflow files are not master's; the secret
`TAGGING_DEPLOY_KEY`, the private half of a deploy key with write access,
is what pushes such a tag. Without it the run says which tags it could not
send, and fails.

A tag says what changed, not just that something did: publishing a field
for the first time reads differently from rewording one already published,
which matters because both touch the same entries.


## Every datastore is the sum of both sources

A datastore holds every product the catalog types as a card *and* every
card the upstream dataset publishes. Neither source alone is the answer:
TCGplayer sells printings no card database has published yet, and the
games print cards - tokens, trainer kits, regional promos - that TCGplayer
never lists as singles. A datastore missing either half leaves every
listing of the missing printings unresolvable.

The two halves are reached differently depending on which source carries
identity.

**The catalog carries the identity** (gundam, palworld). Both join a
community mirror of the publisher's card list - yzRobo/gcg-api for Gundam,
palworldtcg.gg's public API for Palworld - and take from it only what the
catalog cannot supply: the cards the game prints and TCGplayer sells no
single of. Those are minted, naming no product because none exists: for
Gundam the resource and token cards handed out with decks, for Palworld the
promos and the cards of a coming set the list has first. A Palworld product
the catalog files with no collector number takes the number the list gives
the card, where the list names one, rather than being minted a second time
beside itself. No upstream image or
rules text is stored: gcg-api publishes under no clear licence, so what is
taken is the fact that a card exists and the identity it exists under.

Palworld's two sources number the same card differently, and the join sets
the difference aside rather than picking a winner. Bushiroad's English site
serves the card as EBP01-001 and its Japanese site as BP01-001, so the
prefixed form is what is printed on the card TCGplayer sells; every number
this datastore publishes wears it, minted rows included.

**Upstream is the datastore** (riftbound, lorcana). The output is the
upstream payload itself with the catalog's data merged in, so every
upstream card is carried by construction, and the products upstream has no
card for are minted alongside it.

**The catalog is the datastore** (onepiece, fleshandblood, pokemon). Every
entry is one priced printing of a catalog product, and the upstream dataset
supplies both annotation - a printing id, a clean image, a release date -
and the cards the catalog has no product for, which are minted from it.

A minted entry names no TCGplayer product, because none exists; nothing
prices it, and the loaders group its printings by the upstream id it was
minted from - `tcgdexId` for pokemon, `fabId` for fleshandblood - which is
published under `identifiers`, like any other id. Ids are opaque: a consumer
reads the fields, never the shape of an id, and the builders are free to
respell one. Where the upstream set has no catalog group at all, the set is
minted too, from upstream's own code, name and release date, deduplicated
against the codes the catalog groups already hold. Counts on the 2026-10-21
catalog (each build logs its own):

| builder | upstream cards minted | sets minted |
|---|---|---|
| lorcana | 215 catalog products upstream has no card for | 3 |
| fleshandblood | 196 entries over 196 collector numbers | 5 |
| pokemon | 283 entries over 893 tcgdex cards, and 75 Cardmarket-only stamped promos; on the 2026-11-26 catalog also 56 Japanese products TCGplayer deleted | 18; on 2026-11-26 also 1 for an emptied group |
| onepiece | 117 printings hand-carried (56 pre-errata, 61 reissues, reprints and misprints), 38 promos carried from CardTrader and Cardmarket, 40 minted from Cardmarket's pre-errata shelf | 0 |
| gundam | 9 printings TCGplayer sells no single of, and 8 hand-carried promotional reprints | 0 |
| palworld | 24 cards TCGplayer lists no single of, on the 2026-12-24 catalog | 0 |
| yugioh | 1,341 entries over 691 European first prints, 688 joined to their North American sibling | 0 |

One Piece mints from neither source: the catalog carries every number
Bandai publishes, and Bandai files an errata as a correction to a card
rather than as a new printing, so neither knows the pre-errata print runs
that collectors and marketplaces price separately. Those are carried by
hand in `cmd/onepiece`, keyed on CardTrader's blueprint id and reading
finish, artwork and rarity from the printing each is an errata of. A row
stands down the day any source carries its identity, so the hand-carried
entry never becomes a second card wearing a name a product already holds.

Yu-Gi-Oh mints one thing: the European first-print run of a set the catalog
sells only the North American run of, joined to the catalog's printing of
the same card by Konami's passcode and labelled "European" so a plain
listing still lands on the North American card. YGOPRODeck's cardinfo.php
is read for Konami's passcodes, joined onto the catalog's printings by
collector number and checked against the name, and cardsets.php for the
release dates TCGplayer lacks; no YGOPRODeck image is stored, their terms
forbidding hotlinking. See `docs/yugioh-european-prints.md` for the full
mechanism and the replay evidence behind the label.

## What a datastore carries

Cards, and the sealed product that holds cards. Not accessories: no coins,
dice, pins, sleeves, playmats, binders, portfolios or deck boxes, and none
of the empty boxes and tins sold once the cards are out of them. A thing
holding no card is not this datastore's to price.

That holds today without a rule enforcing it, and it holds structurally: the
sealed side is whatever a game's own category dump does not type as a card,
and TCGplayer files supplies under a category of their own, so they never
reach a builder. All eight games were checked in 2026-09: no accessory-only
entry in any of them.

It is worth saying anyway, because the obvious way to enforce it is wrong. A
pattern matching accessory words against sealed names flags 130 entries and
128 of them are genuine product - "Collector's Pin Three Pack Blisters
(Chespin)" is three booster packs and a pin, and the pin is why the name
says pin. The test that matters is whether the product holds cards, never
what its name mentions.

The vendors do sell accessories, and a coverage report comparing their
shelves against this datastore will count them as things it lacks. It does
not lack them.

## The zero-skip invariant

Every builder re-reads its own encoded output and checks it before writing
anything. The core check is coverage: the products the emitted entries
carry must be exactly the products the catalog types as a card. A product
no rule knew what to do with stops the publish instead of quietly leaving
the datastore. Set codes are checked the same way - a code claimed twice
would fold two groups onto one set, so the builders mint unique codes, and
Gundam, One Piece and Palworld also refuse a set count that does not match
the populated group count.

## Refusing a build that lost something

There used to be a `-min-cards` floor per game, a number invented once and
never revisited, sitting so far below what the datastores actually hold
that a build could lose a third of itself and still publish. It is gone.
What replaces it is `-against <baseline>`, which compares this build
against the last one and needs no number maintained by anyone.

Only shrinkage is suspicious - these datastores grow every week - and only
three shapes of it are refused:

- a card or sealed total that fell by more than `-against-tolerance`
  (1% by default) and by more than ten entries;
- a set that holds no card at all any more;
- a set that lost more than half of what it held.

A set's cards still in the build under another set count as held: a card
is known by its TCGplayer product and finish (or its id where nothing sells
it), so a set TCGplayer renamed, or a card refiled by its catalog group, is
logged as a move rather than refused as a loss.

The last two are what a whole-file count cannot see. One set folding onto
another - the bug the unique set codes now prevent - moves the total by a
fraction of a percent while emptying a set completely. Every other per-set
drop is logged rather than refused, because a product delisted here and
there is ordinary and a check that cried wolf would be turned off.

### The catalog decides the finishes

A printing TCGplayer prices a sku for is one that exists, so the catalog
settles which finishes a card has, in every game. Four of the builders get
this for free: onepiece, yugioh, fleshandblood and pokemon emit one entry
per catalog sku printing, so no upstream dataset has any say. cmd/riftbound
takes them from the catalog too and says so out loud on the only case that
could fall back to the gallery's own. cmd/lorcana is the one that had to be
taught: it builds on LorcanaJSON, whose foilTypes drive the loader's uuids,
so a card upstream called foil-only got no nonfoil uuid and every nonfoil
listing of it resolved to nothing while TCGplayer sold one. The catalog now
settles which finishes exist and upstream still names the foils, its
sub-types being what storefront wording resolves against.

### The baseline only moves forward

The baseline is its own object, `<game>/<game>.baseline.json.xz`, and not
simply the datastore the run is about to replace. A build that comes in a
little smaller still publishes, but does not become the baseline: were it
to, a run of individually tolerated drops would ratchet the baseline down a
step a night, and the whole loss would never be large enough for any single
run to see. Measuring from the high-water mark instead means the drift has
to stay under the tolerance in total, not per night.

`-baseline-fit <path>` is how the builder says so: it writes that file only
when the build holds at least as much as the baseline it was measured
against, and the workflow promotes the build to the baseline only when the
file is there.

A game whose baseline has not been written yet is seeded from the published
datastore. A game with nothing published at all has neither, and builds
without a baseline that first time rather than failing. A baseline left
standing above a genuine, lasting shrinkage is reset by running the publish
workflow with `rebaseline` set, which ignores it for that run and promotes
whatever the build holds.

## Usage

Every builder takes the catalog dump with `-tcg-catalog` and writes to
`-o` (stdout by default). The upstream source defaults to its public
location and can be overridden with a path or URL:

```sh
go run ./cmd/riftbound      -tcg-catalog tcgplayer-catalog.json -o riftbound.json
go run ./cmd/lorcana        -tcg-catalog tcgplayer-catalog.json -lorcana allCards.json -cardmarket-catalog cardmarket_catalog.json -o lorcana.json
go run ./cmd/onepiece       -tcg-catalog tcgplayer-catalog.json -cardmarket-catalog cardmarket_catalog.json -o onepiece.json
go run ./cmd/yugioh         -tcg-catalog tcgplayer-catalog.json -o yugioh.json
go run ./cmd/fleshandblood  -tcg-catalog tcgplayer-catalog.json -o fleshandblood.json
go run ./cmd/pokemon        -tcg-catalog tcgplayer-catalog.json -cardmarket-catalog cardmarket_catalog.json -o pokemon.json
go run ./cmd/gundam         -tcg-catalog tcgplayer-catalog.json -o gundam.json
go run ./cmd/palworld       -tcg-catalog tcgplayer-catalog.json -o palworld.json
```

`-lorcana` and `-cardmarket-catalog` are the two required upstream flags -
the Cardmarket catalog mkmcatalog publishes is the only source of the
stamped promos cmd/pokemon mints, of the pre-errata printings
cmd/onepiece mints and of the Cardmarket product cmd/lorcana links to each
foil TCGplayer sells apart, and a build without it would publish a datastore
quietly missing them; the other upstreams default to their public
URLs. `cmd/pokemon` additionally takes `-tcgdex-sets`, `-tcgdex-cards` and
`-pokemontcg-sets` to read saved responses instead of querying the live
APIs, and `-cardtrader-images` for Card Trader's pictures, which it queries
with the token in `CARDTRADER_TOKEN_BEARER` and builds without when it has
neither. `cmd/fleshandblood` takes `-fab-cards` and `-fab-sets`,
`cmd/riftbound` takes `-gallery` to read a saved card-gallery payload,
`cmd/gundam` takes `-gcg-cards` and `cmd/palworld` `-palworld-cards`.

Every builder takes `-upstream-cache <dir>` to keep the last good response
of each live upstream: the upstream is asked first, retried on a network
error, a 5xx or a 429, and its answer refreshes the cache once it has been
read; when it will not answer the cached response stands in, dated in the
log, rather than the publish being lost. The workflow keeps that cache in
the bucket beside the datastore, one object per upstream, listed in
`.github/scripts/games.sh`. A path given on an upstream flag bypasses the
cache. Every builder takes `-against`, `-against-tolerance` and
`-baseline-fit`.

Every builder also takes `-sealed-ids <file>`, which is optional: the list
of a game's sealed products that the repository `mtgban/non-mtg-sealed`
publishes beside each datastore at
`b2://mtgban-datastore/<game>/sealed/sealed-ids.json.xz`. With it, each sealed
entry carries `identifiers` (its TCGplayer product id and its ids at
Cardmarket, CardTrader, CoolStuffInc, Star City Games and Miniature
Market, as far as the list holds them), and the products TCGplayer does
not sell are published as sealed entries of their own. Those ids are
reviewed in that repository; this one only reads them. A build without
the file, or with one it cannot read, publishes what it would have
without, and the publish workflow builds without it whenever the bucket
has none, raising a warning on the run when the bucket had one the build
could not read. See `docs/sealed-store-ids.md`.

The dump itself is written by tcgdumper
(github.com/mtgban/go-tcgplayer/cmd/tcgdumper) and published nightly beside
each datastore at `b2://mtgban-datastore/<game>/tcgplayer-catalog.json.xz`.

## Publishing

The `publish` workflow runs when `mtgban/non-mtg-sealed`'s `sync` finishes,
which go-tcgplayer's catalog dump starts after a full night, so it reads that
night's catalog and sealed ids; sync starts it through `workflow_dispatch`.
Sync's own daily run at 16:17 UTC starts it again, and when go-tcgplayer has
no token to start sync, the dump starts it directly. It also runs on demand
for one game or all of them. It downloads the dump
from B2, builds the datastore, compresses it, and uploads it to
`b2://mtgban-datastore/<game>/<game>.json.xz`. Consumers decompress by
suffix, so the extension matters. It needs the secrets
`B2_APPLICATION_KEY_ID_DATASTORE` and `B2_APPLICATION_KEY_DATASTORE`, an
application key allowed to write that bucket and to list its files as
well as read them (the sealed ids are looked for in a listing, so without
`listFiles` every game's publish fails at the fetch; the tagging and
measure workflows use the same key), and `BAN_SECRET`, which
signs the request asking `<game>.mtgban.com` to reload what it uploaded.
`CARDTRADER_TOKEN_BEARER` is optional: Pokemon's build asks Card Trader for
pictures with it, and without it uses the last ones a publish kept. It
reads the repository variables `DATASTORE_LORCANA`, for the LorcanaJSON
location, and `RELOAD_GAMES`, the games whose site is told to reload.

## License

MIT, see [LICENSE](LICENSE). Card data, images, and trademarks belong to
their respective publishers; this project is not affiliated with or
endorsed by any of them.
