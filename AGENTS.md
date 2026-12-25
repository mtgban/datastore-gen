# AGENTS.md

Guidance for AI coding agents working on **datastore-gen**, the builders
behind the mtgban game datastores. Each command under `cmd/` ingests the
TCGplayer catalog dump for one game, joins it against a public card dataset,
and emits one JSON datastore that go-mtgban and the mtgban website consume.
Read `SPECIFICATIONS.md` for the document format, the per-game sources and
the invariants; read `README.md` for the human-facing overview.

## The one rule that matters

**A datastore is the catalog's products and the upstream's cards, joined,
and nothing is ever dropped silently.** Every builder re-reads its own
encoded output before writing and refuses to publish when the products the
entries carry are not exactly the products the catalog prices (the
zero-skip invariant), when a set code is claimed twice (and in Gundam, One
Piece and Palworld when the set count misses a populated group), when more than a
handful of product pairs wear one identity, or when the build shrank past
the baseline.

**One product never stops a game.** A refusal takes every card in the game
off the nightly, so it has to be about all of them: an upstream that will
not read, coverage, the baseline, a pile of collisions, every image gone. A
product or upstream row that no rule expected is carried by the general
rule, or set aside when there is nothing to carry, and logged either way.
So a card filed with no number goes on its bare product id, a second card
under a taken upstream id goes on an id of its own, a card listed twice is
published as the pair it is, and a product priced for nothing yet waits
until it is. Before this was the rule, riftbound stopped for three nights
in 2026-09 on one gallery row, and onepiece on one trophy card.

Two corollaries shape every change:

- **Ids are opaque and generative.** An id is spelled from the collector
  number, the TCGplayer product id and the printing name, by rule, every
  build. There is no id map to maintain and there must never be one; a rare
  respelling when a finish is renamed is accepted rather than carried. A
  consumer reads the fields, never the shape of an id. That holds for a
  sealed product TCGplayer does not sell too: its id is minted from its set
  code and its name, by rule, every build. What a sealed product carries
  beside its id, its store ids (`mcmId`, `csiId`, ...) and the products
  TCGplayer does not sell at all, is not decided here: it is read from the
  list `mtgban/non-mtg-sealed` publishes (`-sealed-ids`), where it is
  reviewed, and nothing in this repository maintains it. A new store needs
  no change here, and a wrong store id is fixed there, never patched here
  (`docs/sealed-store-ids.md`).
- **The catalog decides the finishes.** A printing TCGplayer prices a sku
  for exists; one it does not is not invented from upstream. Upstream
  supplies annotation (a printing id, a clean image, a release date) and the
  cards the catalog has no product for, which are *minted* beside the priced
  entries and name no product because none exists.

## Layout

```
cmd/<game>/            one builder per game (main.go, and files beside it
                       where it has grown): fleshandblood, gundam, lorcana,
                       onepiece, palworld, pokemon, riftbound, yugioh
cmd/datastorediff      reads two built datastores, prints what the second did
                       to the first (used by the tagging workflow)
internal/emit          what every builder spells the same way: the entry types
                       (Datastore, Set, Card, Sealed, Printing, Links), finish suffix,
                       plain printing, finish order, promo slug, quote
                       normalisation, image link, the retrying fetch and its
                       last-good cache (Upstream), StringsOf, the
                       catalog read and the coverage check, set codes
internal/build         what every builder's main does alike: the common
                       flags, the catalog read, the split of the products,
                       coverage, the set and sealed entries, and the tail
                       that encodes, fits, re-reads, guards and writes
internal/baseline      the guard that refuses a build which lost too much
internal/sealedids     the reader of mtgban/non-mtg-sealed's list of a
                       game's sealed products and their store ids
internal/naming        the qualifier reading Gundam and Palworld share: a
                       product name split into base and qualifiers, and the
                       qualifiers that echo a field or name a provenance
internal/validate      the re-read of a built file every builder shares,
                       with the game's rules; lorcana and riftbound read
                       theirs into it one printing at a time
internal/vocabulary    the promo-type rules, checked against a built file
internal/datastorediff the comparison behind cmd/datastorediff
internal/handtable     the tables carried by hand, which report the rows a
                       build used nothing of
internal/buildtest     every builder's end-to-end test on cmd/<game>/testdata
.github/workflows      ci.yml, publish.yml, tag-output-changes.yml, measure.yml,
                       hostile-review-wake.yml
.github/scripts        games.sh (the games, what each build reads, a build
                       at a commit; publish and measure both read it),
                       pr-measure.sh, tag-output-changes.sh,
                       fetch-datastores.sh, the palworld and riftbound
                       upstream fetches
docs/                  evidence too long for a comment or a commit
```

A builder is one package, `package main`, and its code is one large file
until that file has grown past reading, when it is split by theme into files
beside it: `cmd/pokemon` is the example (`tcgdex.go`, `numbers.go`,
`qualifiers.go`, `promotypes.go`, `cardmarket.go` and so on). The builders
are standalone: no dependency on go-mtgban, no external module beyond the
catalog reader (`github.com/mtgban/go-tcgplayer`) and the Cardmarket reader
(`github.com/mtgban/go-cardmarket`). Shared code lives only under
`internal/`, which is inside this module and drags nothing. Do not add a
dependency to move a helper.

A rule keeps its evidence, or the next reader deletes what they cannot see
the point of. Keep it short: a comment is two or three lines carrying the
one number that justifies the rule ("111 of the 116 that name a set we
carry"). Evidence that runs longer goes in a file under `docs/`, committed
with the change, and the comment points at it.

## Build, test, format

```sh
export GOTOOLCHAIN=$(go mod edit -json | jq -r .Toolchain)   # as CI
"$(go env GOROOT)/bin/gofmt" -s -l .            # must print nothing
go vet ./...
scripts/lint.sh github.com/mgechev/revive@v1.17.1
go run honnef.co/go/tools/cmd/staticcheck@2026.2.2 ./...
go run golang.org/x/vuln/cmd/govulncheck@latest ./...
go build ./...
go test -race ./...
```

That is what `ci.yml` runs on every push and pull request, on the toolchain
`go.mod` names; run all of it before committing. A newer Go on the machine
lints differently: govulncheck reads its standard library, which on Go 1.27.1
carried nine advisories the pinned toolchain did not. `gofmt` is called by
the toolchain's path because the one on `PATH` is the installed Go's, not
`GOTOOLCHAIN`'s.

Unit tests live in `internal/*` and in every builder; most builder
behaviour is verified by building, below.

Every builder also has `TestBuild` (`internal/buildtest`): it builds the
binary, runs it offline on a fixture cut from real inputs under
`cmd/<game>/testdata`, and compares the output to `testdata/golden.json`.
A change to what a builder publishes is regenerated with `go test
./cmd/<game> -run TestBuild -update` and its diff read in the PR.

## Inputs, and where they come from

Every builder takes the TCGplayer catalog dump with `-tcg-catalog` and
writes with `-o`. The dump is written nightly by tcgdumper
(`github.com/mtgban/go-tcgplayer/cmd/tcgdumper`) and sits in the bucket
beside the published datastore:

```sh
b2 file download b2://mtgban-datastore/<game>/tcgplayer-catalog.json.xz <game>.json.xz
xz -d <game>.json.xz
```

Every upstream can be pinned to a saved file, which is how a comparison is
held still. Per game: fleshandblood `-fab-cards`, `-fab-sets`; gundam
`-gcg-cards`; lorcana `-lorcana` and `-cardmarket-catalog` (both required);
onepiece `-punk-cards`, `-punk-packs`, `-cardmarket-catalog` (required);
palworld `-palworld-cards`; pokemon `-tcgdex-sets`, `-tcgdex-cards`,
`-pokemontcg-sets`, `-cardtrader-images`, `-cardmarket-catalog` (required); riftbound `-gallery`;
yugioh `-ygoprodeck-sets`, `-ygoprodeck-cards`. The rest default to a
public URL or the live API, asked through `emit.Upstream`, which retries a
blip and, given `-upstream-cache <dir>`, falls back on the last response
that read; the publish carries those caches in the bucket, one per object
in `games.sh`'s `cached_objects`. Full list in `SPECIFICATIONS.md`.

Every builder also takes `-sealed-ids`, optional: the list of the game's
sealed products and their store ids that `mtgban/non-mtg-sealed` publishes
as `<game>/sealed/sealed-ids.json.xz` in the same bucket (`games.sh`'s
`optional_objects`). The publish builds without it when the bucket has
none, and never uploads it back. Measure with the same file on both sides,
held still like any upstream; `docs/sealed-store-ids.md` has the commands.

**Never measure on a stale catalog.** The catalog changes nightly, and a
finding measured against last week's dump is confidently wrong ("34 Palworld
colours lost" was the catalog, not the code). Re-pull the catalog before the
first measurement of a task, and hold one catalog and one set of upstream
files still across every build you compare.

## How to verify a change

Every behaviour change to a builder is measured, not argued. The method,
which every PR body in the history reports, follows. The `measure` workflow
runs its first five steps on every pull request that reaches a builder
(`.github/scripts/pr-measure.sh`, runnable locally with the bucket key) and
puts the table in the job summary; reading the rows behind each number is
still yours.

1. **Build master and the branch on identical inputs.** Build the master
   binary once, build the branch, run both against the same catalog and the
   same saved upstream files, and build the branch twice: the two branch
   outputs must be byte-identical (determinism).
2. **Diff the outputs.** `go run ./cmd/datastorediff old.json new.json`
   says what moved in the terms a reader asks about: ids added or removed,
   fields published or dropped, values reworded, sets and sealed counts. Then
   look at the rows behind each number; a count is not an explanation.
3. **Diff the logs** (strip the timestamps first). The builders log every
   election, fold and refusal.
4. **Run the vocabulary check on the new file**, with an absolute path,
   because `go test` runs in the package directory:

   ```sh
   mkdir -p /abs/dir && cp new.json /abs/dir/<game>.json
   STORE_DIR=/abs/dir go test ./internal/vocabulary -run TestPublishedVocabulary -count=1
   ```
5. **Run go-mtgban against the new file.** A datastore change is tested by
   the loader that reads it, from a checkout of go-mtgban at `origin/master`
   (fetch first; a stale loader measures code nobody runs):

   ```sh
   # every package that reads the game, the loader word table included
   <GAME>_PATH=/abs/new.json go test ./matcher/... ./internal/... -count=1
   # the catalog replay: every product name, before and after
   REPLAY_CATALOG=/abs/catalog.json <GAME>_PATH=/abs/old.json REPLAY_OUT=/abs/before.txt \
     go test ./internal/vocabulary/ -run TestReplayCatalogNames -count=1
   REPLAY_CATALOG=/abs/catalog.json <GAME>_PATH=/abs/new.json REPLAY_OUT=/abs/after.txt \
     go test ./internal/vocabulary/ -run TestReplayCatalogNames -count=1
   ```

   Set only the one game's path for a replay (the harness replays every
   game whose path is set, and the last one overwrites the output file), and
   classify the diff by what each answer did: error to resolved, resolved to
   error, resolved to a different printing. Compare by answer, not by line:
   the edition column is rewritten by the matcher, so lines move. A change
   that turns a resolved answer into an error or another printing is a
   regression unless the old answer was wrong, and the PR says which.
6. **Report the numbers in the PR body.** The commit message carries the
   one that proves the change; a long classification or table goes in a
   file under `docs/`. Only numbers measured on the final code against the
   current master count; one measured before a rebase is re-measured.
7. **A change to what a build refuses is measured by breaking one
   product.** Put the one anomaly into a real catalog or upstream file:
   strip a product's number, its skus or its image, list it a second time
   under a new id, repeat an upstream row. Build master and the branch on
   it. Master refusing and the branch publishing is the finding. The
   unmodified catalog must still come out byte-identical to master's, and
   go-mtgban has to read the new output.

The catalog replay is what finds things; the unit tests pin what it found.
Every real defect in the 2026-09 review came out of the replay and none out
of a suite.

## The conventions every builder follows

These are settled across all eight games; a change that breaks one in one
game is wrong even if it improves that game.

**Names.** The card's name is what the game's own list calls it. Which
parenthetical is part of the name is decided by an upstream *witness*
(gcg-api for Gundam, palworldtcg.gg for Palworld, YGOPRODeck for Yu-Gi-Oh,
punk-records for One Piece) where one exists, and otherwise by election
within a collector number (a qualifier every product of the number carries
is name; the rest is variant). A qualifier that restates the number or the rarity is dropped.

**`promoTypes` is a query vocabulary of promotions.** Each token is a
lowercase slug of letters and digits, at most 22 characters, and names what
promoted a printing: a stamp, an event, a shelf. Four things are never a
token: a rarity, a finish, a number (bare, a deck place, a span, a
restatement), and a subject (what the card pictures: a Pokemon, a One Piece
character on a DON!! card, a Gundam form). One label has one spelling,
folded to the wording most listings arrive in; where the singles disagree
the sealed side is the authority. Every builder runs `vocabulary.Fit` on its
output, which sets aside a token breaking these from the one printing
wearing it and logs it, so one label never stops a game; the publish
workflow's `internal/vocabulary` check is the backstop.

**A fact a fold removes is published as a field.** The set a promo reprints,
the year in "World Championships 2013", the language in "Japanese Exclusive"
and the ink of a Duelist League printing come off the token and go to
`watermark` (the set, the ink), `originalReleaseDate` and `language`. `variant`
always keeps the catalog's own wording, joined, so nothing is lost.

**The mark (`watermark`) says which copy of a number a printing is**, not
what promoted it: the player whose deck a card came in, the set a shelf
reprinted it from, the character on a DON!! card, the finish where two
products share a number apart from it. Every drop goes through the
collision guard, which puts a dropped label back as the mark wherever
losing it would leave two printings identical.

**Numbers are as written on the card.** `number` is the catalog's own
spelling with a printed total split into `total` where the game prints one;
a set size is published only where the game prints or publishes one, never
derived from the highest number carried. Two spellings of one number that
differ by zero padding alone are one number, and the card's spelling wins.

**Cards and the sealed that holds them, nothing else.** No accessories.
Do not write a filter for it; the sealed side is whatever the category dump
does not type as a card, and a name-pattern filter flags real product.

**Hand tables report their own staleness.** A row carried by hand (a
subject, a hand-carried printing, a respelling) logs when nothing uses it
any more, and stands down the day a source carries the same fact. A plain
lookup table goes through `internal/handtable`, whose report every builder
logs before encoding; a table with a richer rule logs its own.

## The loader is the other half of every rule

go-mtgban reads what this repository publishes, and its matcher has
semantics a datastore change must respect. The ones that have bitten:

- **A token demotes; a mark narrows.** A plain listing means the printing
  with no token where a sibling has one, and, since go-mtgban#543, the
  unmarked one where a sibling is marked. Before #543 a label could move
  from token to mark only where no plain sibling shared the number.
- **A qualified name is searchable.** The loader indexes `name (variant)`
  beside the name, and for Yu-Gi-Oh keeps the catalog's qualifier per
  printing: a listing that says nothing means the product sold under the
  bare name.
- **A multi-word token wants a row in the loader's word table**
  (`promoTypeLabels`, in `matcher/<game>/promolabels.go`,
  `promolabels_table.go` for One Piece, or the game's main file for Lorcana
  and Palworld), or a reader sees it run together.
  A token published before its row is reported by go-mtgban's
  `TestLoadersReadWhatIsPublished` as a label that is due, without
  failing. Since go-mtgban#779, a row for a token no datastore declares
  fails nothing either, so the row can land before the publish or after
  it. List it in the PR body either way.
- **Names carrying their own parenthetical** ("Delta Plus (Waverider
  Mode)") need the loader to rejoin what a storefront splits; Gundam got
  that in go-mtgban#540. Check the replay before publishing a name shape a
  game has not published before.
- **A total no printing prints** ("Blastoise 2/25" on a 25-card shelf) is
  the loader's to forgive (go-mtgban#542), not the datastore's to publish.
- **A change to the document's shape is a paired change.** The envelope
  parses as nothing in a consumer that does not unwrap it, so the loader
  side lands and deploys before the writer does (go-mtgban#604), and reads
  both shapes for as long as a file built before the change might still
  arrive. Anything that moves what `data` holds owes the same order, and
  `meta.version` is what tells a reader it has to care.
- **A published field moves in four steps.**
  1. Publish the new name beside the old.
  2. Switch go-mtgban's loader. Its CI reads the published file, so it fails
     until step 1's publish.
  3. Release the site on that loader.
  4. Drop the old name.

  Each step taken early loses data without an error. The loader's
  `AddSealed` skips a product whose set the file lacks, and a loader reading
  a dropped id finds none. Riftbound's move to the common names ran #94,
  go-mtgban#814, the site release and #95 in that order. go-mtgban's
  `docs/agents/loader-cleanup/README.md` has the proof for each step.
- **What the datastore can publish is part of the loader's contract.**
  go-mtgban's onepiece loader refused a whole file over one card with no
  number, until go-mtgban#771. Gundam's and palworld's reachability tests
  failed on a card listed twice, until go-mtgban#780. Before a build
  publishes a shape its game has not published before, run go-mtgban
  against a build that carries it, and land the loader side first.

The go-mtgban pre-push hook sources `.env` (the worktree's own, else the
main checkout's) and runs the whole `go test ./...` against the datastores
it names, which are the ones in this repository's `output/`. go-mtgban
reads only the envelope since `710af946d`, so a bare file left there fails
every loader, and with it every push, until `output/` is refreshed (below).
A session that has to push before then can give its worktree an `.env`
that sources the main one and points the `*_PATH` variables at datastores
downloaded from the bucket. `.env` is gitignored.

## Publishing

`publish.yml` runs when non-mtg-sealed's `sync` finishes for every game
(go-tcgplayer's catalog dump starts sync after a full night, and sync also
runs daily at 16:17 UTC), when the dump starts it directly for want of a sync
token, and on demand for one game or all, the games running side by side: each downloads the catalog and the game's upstream
caches from `b2://mtgban-datastore/<game>/`, builds with `-against` the
previous baseline and `-baseline-fit`, runs `TestPublishedVocabulary` on
the built file, and uploads `<game>/<game>.json.xz`; the build becomes
`<game>.baseline.json.xz` only when it held at least as much as the
baseline it was measured against. `rebaseline` on a dispatch ignores the
baseline for that run. `tag-output-changes.yml` then builds every touched
game at the commit and its parent on one catalog and tags the commit
`<game>-vN` with what changed, so the history can be read by output.

The run's last step asks `<game>.mtgban.com` to reload what it uploaded, for
every game in the repository variable `RELOAD_GAMES`. A published change is
therefore live on the site at once, and it is read by the go-mtgban the site
was released with, not by go-mtgban master. `publish` must never start
`sync`, or the two would start each other in a loop.

Publishing is not the end of a change: go-mtgban's tests and hook read the
datastores from datastore-gen's `output/` directory on the developer's
machine, so after a publish, refresh `output/<game>.json` (and
`output/catalogs/`) from the bucket. `.github/scripts/fetch-datastores.sh
[game ...]` does the former, into this checkout's `output/` unless
`OUTPUT_DIR` names another.

## Git

- **Work in your own worktree**, never in the developer's main checkout:
  `git worktree add <dir> origin/master`, and remove it when done. Worktrees
  share the branch list, so delete only the branches you created, by name.
  Never sweep "merged" branches; that deleted someone else's on 2026-09-10.
- **Sync before measuring.** `git fetch origin` in every repo the task
  touches, and rebase the branch onto `origin/master` before trusting a
  test or a number.
- **One PR per concern, every PR based on `master`, never stacked** on
  another open PR. Rebase onto master before opening and after siblings
  merge; the builders' import blocks are where PRs collide.
- **Commit as the repository's identity** (the repo's git config). The
  title is as short as the change allows, judged case by case rather than
  to a character limit; the body, a few lines of why and the number that
  proves it, points at a `docs/` file for anything longer.
  Never name a person in a comment, a commit or a doc; attribute a
  decision to its date.
- **Push feature branches and open PRs freely**, force-pushes to your own
  branch included: nothing on master moves until it is merged. A push to
  master is the one that needs its own yes, every time. Never
  `--no-verify` around a hook without being told to.

## Working with subagents

Delegate the reading to subagents and keep the reasoning: inventories of a
builder's flags and entry keys, sweeps across the eight builders,
"which rows carry token X", the replay classification. Use a Sonnet-class
model (`model: sonnet`) for those subagents; they are search and summary
work and do not need the largest model. Give each a precise question, a
root path, and the instruction not to modify files, and ask for the exact
quotes and paths rather than paraphrase. Keep one rule for yourself: a
subagent's report is evidence to check against the file, not a finding.

## Gotchas

- `STORE_DIR` for the vocabulary check must be absolute; `go test` runs the
  binary in `internal/vocabulary`, and `STORE_DIR=.` reads nothing (that
  shipped once and broke every publish until #65).
- Every datastore is a `{"meta":…,"data":…}` envelope (SPECIFICATIONS
  §2), and since 2026-09-24 every reader here refuses anything else: a
  bare file is an upstream payload or a build from before the envelope.
  Read one through `emit.Unwrap` (or `emit.UnwrapDocument`) and never by
  hand: an envelope is `meta` *and* `data`, and a peel that keys on `data`
  alone silently re-roots into any document that happens to publish a
  field by that name.
- Riftbound's datastore is the gallery payload itself, under the envelope's
  `data`: the cards are at `data.pageProps.page.blades[].cards.items[]`,
  not under a `cards` key at any level. A reader that stops at the top
  level reports the game empty and clean. `emit.GalleryBlade` finds
  it for `internal/vocabulary` and `internal/datastorediff`.
- Lorcana's card ids are integers (LorcanaJSON's own; a minted product is
  the negated product id), and each card carries a `printings[]` array with
  a uuid per finish (`1951`, `1951_coldfoil`, `m-714954_holofoil`).
- In zsh an unquoted variable is not word-split: `env $FLAGS cmd` passes
  one argument. Spell the flags out or use `${=FLAGS}`. The symptom is a
  replay whose every answer is "unknown card name" because another game's
  backend answered.
- TCGplayer's catalog contradicts itself in places: a Number field padded
  to four digits under a name that says three, a name whose number
  disagrees with the field, a rarity in the name the field does not carry.
  The builders resolve each by a stated rule with its evidence in a short
  comment; add to those rather than special-casing a product id.
- `go-mtgban` has its own `AGENTS.md`; read it before touching the loader
  side of a paired change.
