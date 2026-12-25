# shellcheck shell=bash
#
# What a game's build reads, for every script and workflow that builds one:
# the games, the objects each reads from beside its datastore in the bucket,
# the upstreams each fetches live, which games a set of changed files
# reaches, the inputs a measurement fetches once for a run, and a build of
# one game at one commit.
#
# Sourced, not run. A measurement sets WORK (a scratch directory holding the
# inputs and the builds) and BUILD (a git worktree the builds check commits
# out in, never the tree the caller runs from); the publish reads only the
# per-game lists.

GAMES="riftbound lorcana onepiece yugioh fleshandblood pokemon gundam palworld"
GAMES_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
BUCKET=mtgban-datastore

# LorcanaJSON, the one upstream a builder has no default for. DATASTORE_LORCANA
# overrides it, so there is one place to change if it moves.
LORCANA_SOURCE=${DATASTORE_LORCANA:-https://lorcanajson.org/files/current/en/allCards.json}

# The objects beside a game's datastore its build cannot do without, as
# flag:object, each object under $BUCKET/<game>/<object>.json.xz. The builder
# refuses without one rather than publish a datastore quietly missing what
# only it lists: the Cardmarket catalog mkmcatalog publishes, for Pokemon's
# stamped promo shelves, One Piece's pre-errata one and the Cardmarket
# product of each Lorcana foil TCGplayer sells apart.
required_objects() {
  case "$1" in
    lorcana|onepiece|pokemon) echo "cardmarket-catalog:cardmarket_catalog" ;;
  esac
}

# The objects a game's build reads when the bucket has them, as flag:object,
# each under $BUCKET/<game>/sealed/<object>.json.xz: the sealed ids
# mtgban/non-mtg-sealed publishes. Nothing here uploads them back.
optional_objects() {
  case "$1" in
    riftbound|lorcana|onepiece|yugioh|fleshandblood|pokemon|gundam|palworld)
      echo "sealed-ids:sealed-ids" ;;
  esac
}

# Fetch the optional <object> of <game> to <file>, or say it is absent.
fetch_optional() {
  fetch_listed "$1/sealed/" "$2" "$3" || return 1
  [ -f "$3" ] || echo "$1: no $2 in the bucket; building without it"
}

# Fetch what <game>'s build is measured against to <file>: its baseline, or
# the published datastore where the bucket lists no baseline yet, or nothing
# where it lists neither. Only a listing says an object is absent: a build
# measured against nothing publishes whatever it holds and becomes the next
# baseline, so a failed download has to fail the game.
fetch_baseline() {
  fetch_listed "$1/" "$1.baseline" "$2" || return 1
  [ -f "$2" ] && return 0
  fetch_listed "$1/" "$1" "$2" || return 1
  if [ -f "$2" ]; then
    echo "no baseline for $1 yet; seeding from the published datastore"
  else
    echo "nothing published yet for $1; building without a baseline"
  fi
}

# Fetch <object> under the bucket's <folder/> to <file> where the listing has
# it. Absent leaves nothing at <file> and is not an error; a listing that
# fails three times, or an object present but failing to download or
# decompress, is, and leaves nothing either.
fetch_listed() {
  local listing rc try
  for try in 1 2 3; do
    rc=0
    if listing=$(b2 ls --json "b2://$BUCKET/$1"); then
      jq -e --arg name "$1$2.json.xz" 'any(.[]; .fileName == $name)' <<<"$listing" >/dev/null || rc=$?
    else
      rc=100
    fi
    [ "$rc" -le 1 ] && break
    [ "$try" -lt 3 ] && sleep 5
  done
  case $rc in
    0) ;;
    1) return 0 ;;
    100) echo "$1$2: could not list the bucket for it" >&2; return 1 ;;
    *) echo "$1$2: could not read the bucket listing for it" >&2; return 1 ;;
  esac
  if b2 file download --no-progress "b2://$BUCKET/$1$2.json.xz" "$3.xz" >/dev/null && xz -d "$3.xz"; then
    return 0
  fi
  rm -f "$3" "$3.xz"
  echo "$1$2: in the bucket but did not download or decompress" >&2
  return 1
}

# Warn when <game>'s <file> of sealed ids was on disk but its builder's <log>
# says it built without them: the build still exits 0, so this is the trace.
warn_sealed_ids_unread() {
  if [ -f "$2" ] && grep -q 'sealed ids: .*; building without store ids$' "$3"; then
    echo "::warning::$1: the bucket had sealed-ids but the build could not read it and published without store ids"
  fi
}

# The upstream responses a game's builder caches, as flag[:object]: the flag
# the builder reads a pinned file on, and the object beside the datastore the
# response is kept as (the flag's name unless said otherwise), under
# $BUCKET/<game>/<object>.json.xz. The builder asks the live source first and
# falls back on the cached response, so the publish keeps the last one in the
# bucket, and a measurement pins the build to one. Lorcana's is named apart
# because lorcana/lorcana.json.xz is the datastore itself.
cached_objects() {
  case "$1" in
    riftbound)     echo "gallery" ;;
    lorcana)       echo "lorcana:lorcana-allcards" ;;
    onepiece)      echo "punk-cards punk-packs" ;;
    yugioh)        echo "ygoprodeck-sets ygoprodeck-cards" ;;
    fleshandblood) echo "fab-cards fab-sets" ;;
    pokemon)       echo "tcgdex-sets tcgdex-cards pokemontcg-sets cardtrader-images" ;;
    gundam)        echo "gcg-cards" ;;
    palworld)      echo "palworld-cards" ;;
  esac
}

# The live source of one cached object, for a measurement to fetch it once
# from: a URL, or a script that writes it. An object with none here (the
# tcgdex GraphQL responses, Card Trader's pictures, which take a token), or
# whose source will not answer, is read from the bucket, where the last
# publish left it.
live_source() {
  case "$2" in
    gallery)          echo "$GAMES_DIR/fetch-riftbound-gallery.sh" ;;
    lorcana-allcards) echo "$LORCANA_SOURCE" ;;
    punk-cards)       echo https://raw.githubusercontent.com/buhbbl/punk-records/main/english/index/cards_by_id.json ;;
    punk-packs)       echo https://raw.githubusercontent.com/buhbbl/punk-records/main/english/packs.json ;;
    ygoprodeck-sets)  echo https://db.ygoprodeck.com/api/v7/cardsets.php ;;
    ygoprodeck-cards) echo https://db.ygoprodeck.com/api/v7/cardinfo.php ;;
    fab-cards)        echo https://raw.githubusercontent.com/the-fab-cube/flesh-and-blood-cards/develop/json/english/card-flattened.json ;;
    fab-sets)         echo https://raw.githubusercontent.com/the-fab-cube/flesh-and-blood-cards/develop/json/english/set.json ;;
    pokemontcg-sets)  echo "https://api.pokemontcg.io/v2/sets?pageSize=250" ;;
    gcg-cards)        echo https://raw.githubusercontent.com/yzRobo/gcg-api/main/data/cards.json ;;
    palworld-cards)   echo "$GAMES_DIR/fetch-palworld-cards.sh" ;;
  esac
}

# The flags a publish of one game builds with beyond the catalog and the
# baseline, reading the objects fetched into the working directory.
publish_flags() {
  local pair flags=""
  [ "$1" = lorcana ] && flags="-lorcana $LORCANA_SOURCE"
  for pair in $(required_objects "$1"); do
    flags="$flags -${pair%%:*} ${pair#*:}.json"
  done
  [ -n "$(cached_objects "$1")" ] && flags="$flags -upstream-cache ."
  for pair in $(optional_objects "$1"); do
    [ -f "${pair#*:}.json" ] && flags="$flags -${pair%%:*} ${pair#*:}.json"
  done
  echo "$flags"
}

# The flags each builder needs beyond the catalog, and where a measurement
# pins them: the bucket's objects and the live upstreams alike. A builder
# that has not grown a flag yet simply does not get it: every one is checked
# against the source at the commit being built, so one script spans every
# commit since the envelope, which datastorediff reads nothing from before.
upstream_flags() {
  local pair
  for pair in $(required_objects "$1"); do
    echo "${pair%%:*}=$WORK/$1-${pair#*:}.json"
  done
  for pair in $(cached_objects "$1"); do
    # No publish has kept Card Trader's pictures until one has had its token.
    [ "$pair" = cardtrader-images ] && [ ! -f "$WORK/$1-$pair.json" ] && continue
    echo "${pair%%:*}=$WORK/$1-${pair#*:}.json"
  done
  # An optional object is pinned only when the bucket had one to fetch.
  for pair in $(optional_objects "$1"); do
    if [ -f "$WORK/$1-${pair#*:}.json" ]; then
      echo "${pair%%:*}=$WORK/$1-${pair#*:}.json"
    fi
  done
}

# Which games a list of changed files, one per line on stdin, could have
# changed. A builder reaches its own directory, the module files, and the
# internal packages it imports; internal/ is treated as reaching every
# builder rather than reading each one's imports, since a package none of
# them imports yet costs a run of builds that all say "no change".
games_in() {
  local files touched=""
  files=$(cat)
  if grep -qE '^(go\.(mod|sum)|internal/)' <<<"$files"; then
    echo "$GAMES"; return
  fi
  for g in $GAMES; do
    grep -q "^cmd/$g/" <<<"$files" && touched="$touched $g"
  done
  echo "$touched"
}

# One catalog and one set of upstream responses for the whole run. Only the
# games named are fetched, which is what keeps a change touching one builder
# from pulling a quarter of a gigabyte it will not read. An HTTP error
# fails the run, rather than leaving an error page both builds refuse alike;
# an optional object missing from the bucket is the one absence allowed.
fetch_inputs() {
  local g pair object source
  fetch() { curl -fsSL --retry 3 --retry-all-errors --max-time 180 -A "datastore-gen tagger" "$1" -o "$2"; }
  bucket() { b2 file download --no-progress "b2://$BUCKET/$1" "$2.xz" >/dev/null && xz -d "$2.xz"; }
  for g in "$@"; do
    bucket "$g/tcgplayer-catalog.json.xz" "$WORK/$g-cat.json"
    for pair in $(required_objects "$g"); do
      bucket "$g/${pair#*:}.json.xz" "$WORK/$g-${pair#*:}.json"
    done
    for pair in $(cached_objects "$g"); do
      object=${pair#*:}
      source=$(live_source "$g" "$object")
      if [ -n "$source" ]; then
        case "$source" in
          /*) "$source" "$WORK/$g-$object.json" ;;
          *)  fetch "$source" "$WORK/$g-$object.json" ;;
        esac && continue
        echo "$g: $object did not answer; reading the last one a publish built on"
      fi
      if ! bucket "$g/$object.json.xz" "$WORK/$g-$object.json"; then
        [ "$object" = cardtrader-images ] || return 1
        echo "$g: no $object in the bucket yet; building without it"
      fi
    done
    for pair in $(optional_objects "$g"); do
      fetch_optional "$g" "${pair#*:}" "$WORK/$g-${pair#*:}.json"
    done
  done
}

# Build one game at one commit into $WORK/<game>-<sha>[-<suffix>].json, with
# the build's log beside it as .log, and print the path. The flags are read
# off that commit's own source, so a commit predating a flag is built
# without it rather than failing on one it does not define. A suffix names a
# second build of the same commit - again, or with the extra flags after it.
build_at() {
  local g=$1 sha=$2 suffix=${3:-}
  shift 3 2>/dev/null || shift $#
  local out="$WORK/$g-${sha:0:12}${suffix:+-$suffix}.json"
  [ -f "$out" ] && { echo "$out"; return 0; }
  git -C "$BUILD" checkout -q --detach "$sha" || return 1
  # A commit before the builder existed built nothing: measured against an
  # empty datastore, so the commit that adds a builder is measured for what
  # it published rather than skipped as unbuildable at its parent.
  if [ ! -d "$BUILD/cmd/$g" ]; then
    printf '{"meta":{"date":"","version":"1"},"data":{"game":"%s","sets":{},"cards":[],"sealed":[]}}' "$g" > "$out"
    : > "$out.log"
    echo "$out"
    return 0
  fi
  local args="" kv name path
  # A common flag such as -sealed-ids is defined in internal/build instead.
  for kv in $(upstream_flags "$g"); do
    name=${kv%%=*} path=${kv#*=}
    grep -qs "\"$name\"" "$BUILD/cmd/$g/main.go" "$BUILD/internal/build/build.go" && args="$args -$name $path"
  done
  # The commit's own code runs here, which has no use for the bucket's key.
  # shellcheck disable=SC2086
  ( cd "$BUILD" && env -u B2_APPLICATION_KEY_ID -u B2_APPLICATION_KEY go run "./cmd/$g" -tcg-catalog "$WORK/$g-cat.json" $args "$@" -o "$out" ) >"$out.log" 2>&1 || return 1
  echo "$out"
}
