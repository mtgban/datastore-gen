#!/usr/bin/env bash
#
# Checks fetch_baseline and fetch_optional of games.sh against a bucket that
# is a directory: what is absent, what fails to list and what fails to
# download each have to read as what they are. Reaches no network.
set -euo pipefail
cd "$(dirname "$0")/../../.."
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
mkdir -p "$dir/bucket/palworld/sealed" "$dir/work"

# shellcheck source=../games.sh
source .github/scripts/games.sh

# The two b2 commands games.sh uses, over $dir/bucket. FAIL names a call to
# refuse: "ls", or the end of an object's name.
b2() {
  local path
  case "$1 $2" in
    "ls --json")
      [ "${FAIL:-}" != ls ] || return 1
      (cd "$dir/bucket" && find "${3#b2://"$BUCKET"/}" -maxdepth 1 -type f) | sed 's://*:/:' |
        jq -R '{fileName: .}' | jq -s . ;;
    "file download")
      path=${4#b2://"$BUCKET"/}
      case "$path" in *"${FAIL:-nothing}") return 1 ;; esac
      cp "$dir/bucket/$path" "$5" ;;
    *) echo "unexpected: b2 $*" >&2; return 2 ;;
  esac
}
sleep() { :; }
put() { echo "$2" | xz > "$dir/bucket/palworld/$1.json.xz"; }

failed=0
# check <what> <want rc> <want content> <command...>: the command writes, or
# does not, $dir/work/got.
check() {
  local what=$1 want_rc=$2 want=$3 rc=0 got=""
  shift 3
  rm -f "$dir/work/got" "$dir/work/got.xz"
  "$@" > "$dir/log" 2>&1 || rc=$?
  [ -f "$dir/work/got" ] && got=$(cat "$dir/work/got")
  if [ "$rc" != "$want_rc" ] || [ "$got" != "$want" ]; then
    echo "FAIL $what: rc $rc, read '$got'; want rc $want_rc, '$want'"
    cat "$dir/log"
    failed=1
  fi
}

got="$dir/work/got"
check "nothing published" 0 "" fetch_baseline palworld "$got"
put palworld published
check "no baseline yet" 0 published fetch_baseline palworld "$got"
FAIL=palworld.json.xz check "the datastore does not download" 1 "" fetch_baseline palworld "$got"
put palworld.baseline baseline
check "a baseline" 0 baseline fetch_baseline palworld "$got"
FAIL=baseline.json.xz check "the baseline does not download" 1 "" fetch_baseline palworld "$got"
FAIL="ls" check "the bucket does not list" 1 "" fetch_baseline palworld "$got"

check "no sealed ids" 0 "" fetch_optional palworld sealed-ids "$got"
put sealed/sealed-ids ids
check "sealed ids" 0 ids fetch_optional palworld sealed-ids "$got"
FAIL=sealed-ids.json.xz check "the sealed ids do not download" 1 "" fetch_optional palworld sealed-ids "$got"
FAIL="ls" check "the sealed ids do not list" 1 "" fetch_optional palworld sealed-ids "$got"

[ "$failed" = 0 ] && echo "ok"
exit "$failed"
