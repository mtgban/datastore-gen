# A sealed product's store ids

Every builder takes an optional `-sealed-ids <file>`. Given one, each
sealed entry carries `identifiers`, the ids stores other than TCGplayer
sell it under, and the products TCGplayer does not sell at all are
published as sealed entries of their own. This file says where those ids
come from, what a build does with them, what each failure does, and how a
change to them is measured.

## Where the ids come from

The repository `mtgban/non-mtg-sealed` keeps, per game, the list of sealed
products and the ids each store sells them under, and publishes it to the
datastore bucket as `b2://mtgban-datastore/<game>/sealed/sealed-ids.json.xz`.

This repository does not decide any of it. Every id a builder spells is
generative: read off the catalog and the upstreams by rule, every build,
with no map behind it (`AGENTS.md`, "Ids are opaque and generative"). A
store's id for a booster box cannot be spelled that way; it is a match
somebody made between two listings, and keeping those matches here would
be the id map this repository must never have. So they are made and
reviewed in `mtgban/non-mtg-sealed`, and a builder only reads the file. A
wrong id is fixed there; nothing here edits, patches or uploads the file.

## The file

Set code, then product name, then the product's identifiers, every value
a string (`internal/sealedids`):

```json
{
  "GD01": {
    "Newtype Rising Booster Pack": {"tcgplayerProductId": "619067", "mcmId": "812300", "csiId": "401200"},
    "Newtype Rising Booster Box (Japanese)": {"mcmId": "812345", "csiId": "401234"}
  }
}
```

The names an identifier may have are go-mtgban's: `tcgplayerProductId`,
and the store ids `mcmId` (Cardmarket), `cardtraderId`, `csiId`
(CoolStuffInc), `scgId` (Star City Games) and `miniaturemarketId`. A
product with a `tcgplayerProductId` is one TCGplayer sells; one without is
a product only this list knows.

The file is refused whole when it is not JSON of that shape (`null` in
place of the file, a set or a product included), when a key is given
twice at any of the three levels (the error names it), when a set code or
a product name is empty, when an identifier with a name from the list
above has a value that is not a string, when a product has no
identifiers, or when a `tcgplayerProductId` is not a positive decimal or
is claimed by two products.

Two things cost one id instead of the file: an identifier whose name is
outside the list above, so a store added upstream before it is added here
loses only its own ids, and a store id that is empty or has space at
either end. Each is dropped, and the build logs one line counting and
naming them:
`sealed ids: N identifiers dropped, an unknown name or a store id empty or padded: GD01 "Box" ebayId, ...`.
Leading zeros are a store's own spelling and are kept. A product with no
`tcgplayerProductId` left with no id at all is not published.

A file the build reads logs one line saying what it held, so a log tells
a full list from an empty one:
`sealed ids: read N products, M of them not sold by TCGplayer`. A build
without the flag logs nothing about sealed ids.

Every line naming products names the first ten and counts the rest
("and 4 more").

## What a build publishes

A sealed entry for a TCGplayer product gains `identifiers`: its own
`tcgplayerProductId`, always, as the decimal of the product it links, and
the store ids the file lists under that product id. The set and name the
file files it under are not read for these; the product id is the join.
The entry is otherwise what it was:

```json
{"id":"gd01-619067","name":"Newtype Rising Booster Pack","setCode":"GD01",
 "releaseDate":"2025-07-25","image":"https://tcgplayer-cdn.tcgplayer.com/product/619067_400w.jpg",
 "externalLinks":{"tcgPlayerId":619067},
 "identifiers":{"csiId":"401200","mcmId":"812300","tcgplayerProductId":"619067"}}
```

A product the file lists with no `tcgplayerProductId` is published after
the catalog's sealed entries, in set code then name order, with the file's
name and set code, no release date, no image, no TCGplayer link, and its
store ids:

```json
{"id":"gd01-newtype-rising-booster-box-japanese","name":"Newtype Rising Booster Box (Japanese)",
 "setCode":"GD01","releaseDate":"","image":"","externalLinks":{},
 "identifiers":{"csiId":"401234","mcmId":"812345"}}
```

Both examples are the Gundam fixture's (`cmd/gundam/testdata`).

### How a list-only product's id is minted

From its set code and its name, by rule, every build
(`build.CreatedSealed`): the set code as the game stems it (`emit.IDStem`
in Pokemon, lower case in every other game), a dash, then the name lowered
with every run of anything but `a-z` and `0-9` folded into one dash and
the ends trimmed. "Newtype Rising Booster Box (Japanese)" in `GD01` is
`gd01-newtype-rising-booster-box-japanese`. A catalog sealed entry's id is
`<set code>-<product id>`, digits after the dash, so a name that folds to
digits alone would read as a product id and is set aside below; any other
meeting of two ids is caught by the check on ids already taken.

Renaming a product in the list renames its id. That is accepted for the
same reason a renamed finish is: the id is opaque, and a consumer reads
the fields.

### When a list-only product is set aside

It is not published, and is named with its reason in the log line
`sealed ids: N listed products not published: GD01 "2024" (unusable name), ...`,
when

- its set code is not a set in the built document (unknown set);
- its name folds to nothing (`"!!!"`) or to digits alone (`"2024"`)
  (unusable name);
- a sealed entry already in the same set has a name that folds to the
  same slug, so a case or punctuation variant of a catalog name, curly
  quotes included, is that name (name taken);
- its minted id is already taken (id taken): by a catalog sealed entry, by
  a card's id, in Lorcana and Riftbound by a printing's uuid (the
  Riftbound fixture's `"131 219"` mints `unl-131-219`, a gallery card), or
  by another list-only product. Every list-only product minting one id is
  set aside (`"Beta Case"` and `"Beta-Case"` both are, as are `"B Sneaky"`
  in `GD01` and `"Sneaky"` in `GD01-B`), so adding a name to the list can
  take an id off the site but never move it onto another product.

A name with no ASCII letter or digit folds to nothing, and two names that
differ only outside `a-z` and `0-9` collide, so the list's names for
other-language printings have to carry an ASCII spelling to publish.

A product set aside costs nothing else: the rest of the game publishes.

## What each failure does

**No file in the bucket.** The publish lists the game's bucket prefix
first; when the object is not there it logs
`<game>: no sealed-ids in the bucket; building without it` and builds with
no `-sealed-ids`. The datastore carries no `identifiers` and no list-only
products, exactly as before the flag existed. Should a file published
yesterday be gone today, that night's datastore drops its ids. The
baseline guard does not count list-only products (`baseline.CountSealed`),
so a night without the file never reads as a loss and never stops a game.

**A file the build cannot read.** The build logs
`sealed ids: <reason>; building without store ids` and publishes as though
it had been given none. One bad edit to the list must not stop the game,
since the ids are annotation. The reason in the log says where the read
stopped, naming the set and the product when one of them is at fault.
The build still exits 0, and the baseline guard does not count what the
file adds, so the publish greps the builder's log for that line
(`warn_sealed_ids_unread` in `.github/scripts/games.sh`) and, when the
bucket had the file, raises a `::warning::` naming the game on the run.

**The bucket cannot deliver it.** A listing that fails three tries
running, five seconds apart, or an object the listing shows that will not
download or decompress, fails that game's publish (`fetch_optional` in
`.github/scripts/games.sh`). Nothing is uploaded, so yesterday's datastore
stays up with its ids; the other games run on, the matrix not failing
fast. Building on without the file would silently drop every id the site
was serving.

The listing is what tells an absent file from a failed fetch, so the
bucket key the workflows use (`B2_APPLICATION_KEY_ID_DATASTORE` and
`B2_APPLICATION_KEY_DATASTORE`, in the publish, tagging and measure
workflows alike) must be allowed to list files (`listFiles`) as well as
read them. Without it every game's publish fails at the fetch, every
night, whether or not any game has a file.

**A product the catalog no longer has.** A `tcgplayerProductId` no sealed
entry of this build asked for is named in
`sealed ids: N products the catalog no longer has: 1234, ...` when the
catalog lacks it (TCGplayer deleted it), and in
`sealed ids: N listed products the catalog sells as cards: 616633, ...`
when the catalog holds it as a card. Either way it is otherwise ignored.
The join is by product id alone, so a product the list files under
another set than the catalog's gets its ids all the same.

**A name clash with a TCGplayer product.** A list-only product whose name
folds to a catalog sealed product's in the same set is set aside, as
above: TCGplayer sells it after all, and the list should give it that
product's `tcgplayerProductId`.

**A build's own bug.** The re-read refuses a sealed entry whose
`identifiers` name a `tcgplayerProductId` other than the product it links,
and one with no TCGplayer link that carries a `tcgplayerProductId` or no
store id. The tail's sealed recount demands the catalog's sealed products
plus exactly the list-only products added (`build.CheckSealed`).

## The workflows

`publish.yml` fetches the object beside the game's other inputs and passes
`-sealed-ids` only when the file is on disk. It never uploads the object
back: it is another repository's, unlike the upstream caches. The tagging
and measure workflows fetch it the same way through `games.sh`, pin it only
when the bucket had it, and hand the flag only to a commit whose
`cmd/<game>/main.go` or `internal/build/build.go` names it, so a commit
from before the flag builds as it always did.

## Measuring a game once its file is published

Run per game, from a checkout of the branch, with the bucket key in the
environment `b2` reads. These are `AGENTS.md`'s steps 1 to 3 and 5 with
the sealed ids held still on the new side; the numbers they print are the
ones a pull request reports.

```sh
export GOTOOLCHAIN=$(go mod edit -json | jq -r .Toolchain)
git fetch origin
GAME=gundam
export WORK=$(mktemp -d) BUILD=$(mktemp -d)/build
git worktree add -q --detach "$BUILD" origin/master
source .github/scripts/games.sh

# One catalog, one set of upstream responses, and the game's sealed ids.
fetch_inputs "$GAME"
test -f "$WORK/$GAME-sealed-ids.json" || echo "$GAME has no sealed ids published yet"

# Master, the branch, and the branch again: the last two must be identical.
OLD=$(build_at "$GAME" "$(git rev-parse origin/master)")
NEW=$(build_at "$GAME" "$(git rev-parse HEAD)")
AGAIN=$(build_at "$GAME" "$(git rev-parse HEAD)" again)
cmp "$NEW" "$AGAIN" && echo "deterministic"

# What moved, and the log lines one build wrote and the other did not.
go run ./cmd/datastorediff "$OLD" "$NEW"
diff <(sed -E 's/^[0-9/]+ [0-9:]+ //' "$OLD.log" | sort) \
     <(sed -E 's/^[0-9/]+ [0-9:]+ //' "$NEW.log" | sort)
grep 'sealed ids:' "$NEW.log"
```

The counts per store, from the branch's output; the same filter reads the
flat games, Lorcana and the Riftbound gallery:

```sh
jq -c '
  [ (.data.sealed // [])[],
    ((.data.pageProps.page.blades // [])[] | (.sealed.items // [])[]) ] as $s
  | { sealed: ($s | length),
      catalog: ([$s[] | select(.externalLinks.tcgPlayerId)] | length),
      catalog_with_store_id: ([$s[] | select(.externalLinks.tcgPlayerId and
          ((.identifiers // {}) | del(.tcgplayerProductId) | length > 0))] | length),
      created: ([$s[] | select((.externalLinks.tcgPlayerId | not) and
          ((.identifiers // {}) | length > 0))] | length),
      per_store: ([$s[] | (.identifiers // {}) | del(.tcgplayerProductId) | keys[]]
          | group_by(.) | map({(.[0]): length}) | add // {}) }' "$NEW"
```

`created` is the list-only products published; what the file held, the
ids dropped, the products set aside and the product ids no sealed entry
asked for are the `sealed ids:` log lines, each naming what it counts. Then
run go-mtgban against `$NEW` as `AGENTS.md` step 5 says, from a fresh
`origin/master` checkout, and remove the worktree:

```sh
git worktree remove --force "$BUILD"
```

What to expect, and to explain where it differs: the card side unchanged
in the diff; the sealed count up by `created`, or "sealed reworded" where
nothing was created (Riftbound's gallery reads "no change", the diff not
showing its sealed identifiers, so take them from the counts below); and
in the log diff only the `sealed ids:` lines.
