#!/usr/bin/env bash
#
# Tags every commit in a range whose datastore output actually changed.
#
# The tags are {game}-vN, numbered per game in commit order. They are the
# repository's own answer to "when did this datastore last change", which
# its commit messages cannot give: roughly half the commits here leave the
# built output byte-identical, and a tag on each of those says nothing.
#
# The measurement only means anything with the inputs held still. Every
# build in one run reads the same catalog and the same upstream responses,
# fetched once below, so a card TCGplayer added overnight is present on
# both sides of every comparison and cancels out. What is left is the
# code's doing, which is what a tag should mark.
#
# Where the last range ended is kept on the remote, as the message of the
# commit $MARKER names, and moves only once a range is measured and every
# tag of it sent. A run that failed, or was dropped from the queue, leaves it
# where it was, so the next one measures those commits too. The marker's
# commits hold no file, so no credential is refused it over a workflow.
#
# Usage: tag-output-changes.sh <before-sha> <after-sha>
#   before-sha  the commit already tagged; the range is exclusive of it. ""
#               is where the last range ended
#   after-sha   the tip to tag up to
#
# Set DRY_RUN=1 to print the tags without creating them, or PUSH_TAGS=0 to
# create them locally without sending any; neither moves the marker.
set -euo pipefail

BEFORE=${1?before sha required, or ""}
AFTER=$(git rev-parse --verify "${2:?after sha required}^{commit}")
MARKER=refs/tagged/through
DRY_RUN=${DRY_RUN:-}
PUSH_TAGS=${PUSH_TAGS:-1}
WORK=$(mktemp -d)
# Builds happen in a worktree of their own, never by checking out in the
# tree this script is running from: checking out a commit that predates
# this file, or carries a different version of it, rewrites the script
# under the shell reading it.
BUILD="$WORK/build"
cleanup() {
  git worktree remove --force "$BUILD" 2>/dev/null || true
  rm -rf "$WORK"
}
trap cleanup EXIT

# shellcheck source=games.sh
source "$(dirname "$0")/games.sh"

# Which games a commit could possibly have changed.
games_touched() {
  git diff-tree --no-commit-id --name-only -r "$1" | games_in
}

is_ancestor() { git merge-base --is-ancestor "$1" "$2" 2>/dev/null; }

# Where the last range ended: the marker, or, where there is none or a
# rewritten master no longer holds its commit, the newest tagged commit.
# Asked with ls-remote first, so a remote that does not answer fails the run
# rather than reading as a marker nobody has set.
THROUGH="" MARKED=""
LISTED=$(git ls-remote origin "$MARKER")
if [ -n "$LISTED" ]; then
  git fetch -q origin "+$MARKER:$MARKER"
  MARKED=$(git rev-parse "$MARKER")
  THROUGH=$(git log -1 --format=%s "$MARKED")
fi
if [ -z "$THROUGH" ] || { ! is_ancestor "$THROUGH" "$AFTER" && ! is_ancestor "$AFTER" "$THROUGH"; }; then
  tag=$(git describe --tags --match '*-v*' --abbrev=0 "$AFTER" 2>/dev/null || true)
  THROUGH=${tag:+$(git rev-parse "$tag^{commit}")}
  echo "no usable marker; the newest tagged commit is ${THROUGH:-none}"
fi
if [ -z "$BEFORE" ]; then
  [ -n "$THROUGH" ] || { echo "no tagged commit to measure from; dispatch a range"; exit 1; }
  BEFORE=$THROUGH
fi
BEFORE=$(git rev-parse --verify "$BEFORE^{commit}")

# Moves the marker to AFTER where this range runs on from it. A dispatched
# range further back, or one that starts past it, leaves it alone. Each move
# is a commit on the last, so one made meanwhile is never overwritten.
advance() {
  [ -z "$DRY_RUN" ] && [ "$PUSH_TAGS" = 1 ] || return 0
  if [ -n "$THROUGH" ]; then
    is_ancestor "$BEFORE" "$THROUGH" && is_ancestor "$THROUGH" "$AFTER" || return 0
  fi
  [ -n "$MARKED" ] && [ "$THROUGH" = "$AFTER" ] && return 0
  local empty moved
  empty=$(git mktree </dev/null)
  moved=$(git commit-tree "$empty" ${MARKED:+-p "$MARKED"} -m "$AFTER")
  git push -q origin "$moved:$MARKER"
  echo "tagged through ${AFTER:0:9}"
}

COMMITS=$(git rev-list --reverse --no-merges "$BEFORE..$AFTER")
if [ -z "$COMMITS" ]; then
  echo "nothing to tag: ${BEFORE:0:9}..${AFTER:0:9} is empty"
  exit 0
fi
echo "measuring ${BEFORE:0:9}..${AFTER:0:9}"

NEEDED=""
for sha in $COMMITS; do
  for g in $(games_touched "$sha"); do
    grep -qw "$g" <<<"$NEEDED" || NEEDED="$NEEDED $g"
  done
done
if [ -z "${NEEDED// /}" ]; then
  echo "nothing to tag: no commit in the range touches a builder"
  advance
  exit 0
fi
echo "games this range could have changed:$NEEDED"

echo "::group::fetching inputs"
# shellcheck disable=SC2086 # one game per word
fetch_inputs $NEEDED
echo "::endgroup::"

# Built from the tip, where the tool exists, rather than from whichever
# commit is being measured - most of them predate it.
go build -o "$WORK/datastorediff" ./cmd/datastorediff
git worktree add -q --detach "$BUILD" "$AFTER"

# The next number for a game, counted forward from the highest tag that
# already exists. It is held rather than re-read, so a run that assigns two
# numbers to one game gets two numbers - re-reading the tags would hand out
# the same one twice on a dry run, which creates none.
seed_number() {
  local g=$1 last
  # A game with no tag yet starts at 1; the empty grep must not end the run.
  last=$(git tag --list "$g-v*" | sed "s/^$g-v//" | grep -E '^[0-9]+$' | sort -n | tail -1 || true)
  eval "NEXT_$g=$(( ${last:-0} + 1 ))"
}
# Sets TAKEN rather than printing, because a command substitution runs in a
# subshell and the increment would be lost with it - which is how a dry run
# came to offer one number to two commits.
take_number() {
  local g=$1 n
  eval "n=\$NEXT_$g"
  TAKEN=$n
  eval "NEXT_$g=$(( n + 1 ))"
}

for g in $NEEDED; do
  seed_number "$g"
done

TAGGED=0
CREATED=""
for sha in $COMMITS; do
  subject=$(git log -1 --format=%s "$sha")
  for g in $(games_touched "$sha"); do
    # Already tagged: a re-run must not renumber what a previous run did.
    if git tag --points-at "$sha" | grep -q "^$g-v"; then
      echo "  ${sha:0:9} $g already tagged $(git tag --points-at "$sha" | grep "^$g-v")"
      continue
    fi
    # Measured against this commit's own parent, never against whatever the
    # walk built last. They are the same thing on a linear push and are not
    # on a merge: a pull request's first commit has an older master for a
    # parent, and comparing it to today's tip would put everything master
    # did since the branch point into that one commit's tag. A root commit
    # has no parent and cannot be measured at all.
    parent=$(git rev-parse --verify --quiet "$sha^1") || {
      echo "  ${sha:0:9} $g has no parent to measure against; skipped"; continue; }
    prev=$(build_at "$g" "$parent") || {
      echo "  ${sha:0:9} $g does not build at its parent; skipped"; continue; }
    out=$(build_at "$g" "$sha") || { echo "  ${sha:0:9} $g does not build; skipped"; continue; }
    change=$("$WORK/datastorediff" "$prev" "$out")
    [ "$change" = "no change" ] && continue
    take_number "$g"
    tag="$g-v$TAKEN"
    echo "  ${sha:0:9} $tag  $change"
    if [ -z "$DRY_RUN" ]; then
      CREATED="$CREATED $tag"
      git tag -a "$tag" "$sha" -m "$subject

Built output changed: $change.
Measured by building cmd/$g at this commit and at the commit before it
against one catalog and one set of upstream responses, and comparing the
two datastores."
    fi
    TAGGED=$((TAGGED+1))
  done
done

echo "$TAGGED tags"
[ -n "$DRY_RUN" ] && exit 0
[ "$PUSH_TAGS" = "1" ] || { echo "not pushing:$CREATED"; exit 0; }
# Only the tags this run made. "git push --tags" sends every tag the local
# repository holds, which on a machine carrying unpushed work is a much
# larger thing than this run decided to do. --no-force so a name already
# taken on the remote fails loudly instead of moving under someone.
#
# A game's tags after one that did not go are held back with it: sent, they
# would take the numbers past the one the next run gives the commit again.
HELD=""
for t in $CREATED; do
  g=${t%-v*}
  if grep -qw "$g" <<<"$HELD" || ! git push --no-force origin "refs/tags/$t"; then
    grep -qw "$g" <<<"$HELD" || HELD="$HELD $g"
    echo "not sent: $t"
  fi
done
if [ -n "$HELD" ]; then
  echo "::error::tags of$HELD were not sent, so the next run measures this range again. A push refused for lacking the workflows permission needs the TAGGING_DEPLOY_KEY secret: a deploy key with write access."
  exit 1
fi
advance
exit 0
