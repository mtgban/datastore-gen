#!/usr/bin/env bash
#
# Checks which commits tag-output-changes.sh measures and what it leaves on
# the remote, on a repository of its own: a run that fails, or that the queue
# drops, must have its commits measured by the next. Every command that would
# reach out is a stub, and the stub of a build is a copy of the builder's
# source, so a commit changed the output when it changed main.go.
set -euo pipefail
cd "$(dirname "$0")/../../.."
root=$PWD
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null

mkdir -p "$dir/bin"
cat > "$dir/bin/go" <<'STUB'
#!/usr/bin/env bash
case "$*" in
  "build -o "*) printf '#!/bin/sh\ncmp -s "$1" "$2" && echo "no change" || echo "changed"\n' > "$3"; chmod +x "$3" ;;
  "run ./cmd/"*) main=$2/main.go; while [ "$1" != -o ]; do shift; done; cp "$main" "$2" ;;
  *) echo "unexpected: go $*" >&2; exit 2 ;;
esac
STUB
cat > "$dir/bin/b2" <<'STUB'
#!/usr/bin/env bash
case "$1 $2" in
  "ls --json") echo "[]" ;;
  "file download") [ ! -f "$OUTAGE" ] && echo "{}" | xz > "$5" ;;
esac
STUB
cat > "$dir/bin/curl" <<'STUB'
#!/usr/bin/env bash
while [ "$1" != -o ]; do shift; done
echo "{}" > "$2"
STUB
chmod +x "$dir"/bin/*
export PATH="$dir/bin:$PATH" OUTAGE="$dir/outage"

# The remote refuses the refs named in its file "refuse", as GitHub does a
# tag over a workflow its token may not write.
git init -q --bare -b master "$dir/remote"
cat > "$dir/remote/hooks/update" <<'STUB'
#!/usr/bin/env bash
! grep -qx "$1" refuse 2>/dev/null || { echo "refusing $1" >&2; exit 1; }
STUB
chmod +x "$dir/remote/hooks/update"
git init -q -b master "$dir/repo"
cd "$dir/repo"
git config user.name test
git config user.email test@example.com
git remote add origin "$dir/remote"

# commit <game> <content>: a commit that changes one game's output.
commit() {
  mkdir -p "cmd/$1"
  echo "$2" > "cmd/$1/main.go"
  git add -A
  git commit -q -m "$1 $2"
  git push -q origin master
}
# run <before> <after>: the script in a fresh clone, as a workflow run is.
run() {
  rm -rf "$dir/clone"
  git clone -q "$dir/remote" "$dir/clone"
  (
    cd "$dir/clone"
    git config user.name test
    git config user.email test@example.com
    bash "$root/.github/scripts/tag-output-changes.sh" "$1" "$2"
  ) > "$dir/log" 2>&1
}
tags() { git ls-remote --tags origin | grep -c '\^{}$' || true; }
at() { git ls-remote origin "refs/tags/$1^{}" | cut -f1; }
failed=0
want() {
  [ "$2" = "$3" ] && return
  echo "FAIL $1: got '$2', want '$3'"
  cat "$dir/log"
  failed=1
}
passes() { run "$@" && return; want "a run of '$1'" failed passed; }
fails() { run "$@" || return 0; want "a run of '$1'" passed failed; }

commit gundam 0; commit onepiece 0; root_commit=$(git rev-parse HEAD)
commit gundam 1; first=$(git rev-parse HEAD)
fails "" "$first"
want "nothing tagged and no marker" "$(tags)" 0
passes "$root_commit" "$first"
want "a dispatched range is tagged" "$(at gundam-v1)" "$first"

# The run of this push is dropped from the queue; the next one's covers it.
commit gundam 2; dropped=$(git rev-parse HEAD)
commit onepiece 2; second=$(git rev-parse HEAD)
passes "" "$second"
want "a dropped push is measured" "$(at gundam-v2)" "$dropped"
want "beside the push after it" "$(at onepiece-v1)" "$second"

# A run that cannot fetch its inputs leaves its range to the next.
commit gundam 3; outage=$(git rev-parse HEAD)
touch "$OUTAGE"; fails "" "$outage"; rm "$OUTAGE"

# A refused tag holds back its game's later ones, and no other game's.
commit gundam 4; held=$(git rev-parse HEAD)
commit onepiece 4; other=$(git rev-parse HEAD)
echo refs/tags/gundam-v3 > "$dir/remote/refuse"
fails "" "$other"
want "a refused tag" "$(at gundam-v3)$(at gundam-v4)" ""
want "another game's tag" "$(at onepiece-v2)" "$other"
rm "$dir/remote/refuse"
passes "" "$other"
want "a failed range is measured again" "$(at gundam-v3)" "$outage"
want "in order" "$(at gundam-v4)" "$held"
want "each once" "$(tags)" 6

# A range dispatched again leaves the marker where it was.
passes "$root_commit" "$first"
commit gundam 5; fifth=$(git rev-parse HEAD)
passes "" "$fifth"
want "one push after a range dispatched again" "$(at gundam-v5)" "$fifth"
want "and nothing else" "$(tags)" 7
grep -q "measuring ${other:0:9}\.\." "$dir/log" || want "the start of the range" "$(grep measuring "$dir/log")" "${other:0:9}"

# A commit from before a builder existed is an empty datastore.
cd "$root"
export PATH=${PATH#"$dir/bin:"}
# shellcheck source=../games.sh
source "$root/.github/scripts/games.sh"
export WORK=$dir BUILD=$dir/repo
before=$(build_at riftbound "$(git -C "$BUILD" rev-parse HEAD)")
change=$(go run ./cmd/datastorediff "$before" cmd/riftbound/testdata/golden.json 2> "$dir/log" || true)
[ -n "$change" ] && [ "$change" != "no change" ] || want "an added builder's change" "$change" "ids added"

[ "$failed" = 0 ] && echo "ok"
exit "$failed"
