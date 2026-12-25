#!/usr/bin/env bash
#
# Checks that pr-measure.sh gives a change's code no bucket key: the fetch
# builds nothing, the build asks the bucket nothing, and one run doing both
# takes the key out of the builds. Every command that would reach out or
# compile is a stub.
set -euo pipefail
cd "$(dirname "$0")/../../.."
root=$PWD
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null

mkdir -p "$dir/bin"
cat > "$dir/bin/go" <<'STUB'
#!/usr/bin/env bash
echo "go $1 key=${B2_APPLICATION_KEY:-none}" >> "$CALLS"
case "$1" in
  build) printf '#!/bin/sh\necho changed\n' > "$3"; chmod +x "$3" ;;
  run) main=$2/main.go; while [ "$1" != -o ]; do shift; done; cp "$main" "$2" ;;
esac
STUB
cat > "$dir/bin/b2" <<'STUB'
#!/usr/bin/env bash
echo "b2 key=${B2_APPLICATION_KEY:-none}" >> "$CALLS"
[ "$1" = ls ] && echo "[]" || echo "{}" | xz > "$5"
STUB
cat > "$dir/bin/curl" <<'STUB'
#!/usr/bin/env bash
while [ "$1" != -o ]; do shift; done
echo "{}" > "$2"
STUB
chmod +x "$dir"/bin/*
export PATH="$dir/bin:$PATH" CALLS="$dir/calls" OUT="$dir/out" INPUTS="$dir/inputs"
unset GOMTGBAN GITHUB_STEP_SUMMARY

git init -q -b master "$dir/repo"
cd "$dir/repo"
git config user.name test
git config user.email test@example.com
mkdir -p cmd/gundam
for content in 0 1; do
  echo "$content" > cmd/gundam/main.go
  git add -A
  git commit -q -m "gundam $content"
done

failed=0
# want <what> <pattern> <count>: how many recorded calls match.
want() {
  local got
  got=$(grep -c "$2" "$CALLS" || true)
  [ "$got" = "$3" ] && return
  echo "FAIL $1: $got calls match '$2', want $3"
  cat "$CALLS" "$dir/log"
  failed=1
}
measure() {
  : > "$CALLS"
  bash "$root/.github/scripts/pr-measure.sh" HEAD^ HEAD "$@" > "$dir/log" 2>&1 || { cat "$dir/log"; exit 1; }
}

B2_APPLICATION_KEY=secret measure fetch
want "the fetch builds nothing" "^go" 0
want "the fetch has the key" "^b2 key=secret" 3
measure build
want "the build asks the bucket nothing" "^b2" 0
want "the builds, both ends, again and the guard, have no key" "^go run key=none" 4
grep -q "| gundam | changed | yes |" "$OUT/summary.md" || { echo "FAIL no summary"; cat "$OUT/summary.md"; failed=1; }
B2_APPLICATION_KEY=secret measure
want "one run doing both fetches" "^b2 key=secret" 3
want "and takes the key out of all it compiles" "^go .*key=secret" 0

echo notes > README.md
git add -A
git commit -q -m "docs"
export GITHUB_STEP_SUMMARY="$dir/summary"
measure fetch
measure build
got=$(grep -c "No builder is reached" "$GITHUB_STEP_SUMMARY" || true)
[ "$got" = 1 ] || { echo "FAIL an unmeasured change is said $got times in the summary, want 1"; failed=1; }

[ "$failed" = 0 ] && echo "ok"
exit "$failed"
