#!/usr/bin/env bash
# Fixture test for regression-gate.sh, the rule behind the require-test-for-fix check:
# a fix-type change (PR title or any commit subject) that changes Go source in a
# package must also change a *_test.go in the same package, unless the PR carries the
# skip-regression-test label. Each case runs in a throwaway git repository.
set -euo pipefail

gate="$(cd "$(dirname "$0")" && pwd)/regression-gate.sh"
fail=0
tree="$(mktemp -d)"
trap 'rm -rf "$tree"' EXIT

git_in() { git -C "$tree" -c user.email=t@example.com -c user.name=t "$@"; }

# case NAME WANT_EXIT TITLE LABELS SUBJECT FILE...: base has internal/a/x.go; the
# change commit (subject SUBJECT) touches the listed files.
run_case() {
  local name=$1 want=$2 title=$3 labels=$4 subject=$5 base head rc=0 f
  shift 5
  rm -rf "$tree" && mkdir -p "$tree/internal/a" && git_in init -q -b main
  : >"$tree/internal/a/x.go" && git_in add -A && git_in commit -q -m "base"
  base="$(git_in rev-parse HEAD)"
  for f in "$@"; do
    mkdir -p "$tree/$(dirname "$f")" && printf '// %s\n' "$name" >>"$tree/$f"
  done
  git_in add -A && git_in commit -q -m "$subject"
  head="$(git_in rev-parse HEAD)"
  (cd "$tree" && PR_TITLE="$title" PR_LABELS="$(jq -cn --arg l "$labels" '$l | split(",") | map(select(. != ""))')" BASE_SHA="$base" HEAD_SHA="$head" bash "$gate") >/dev/null 2>&1 || rc=$?
  if [ "$rc" -eq "$want" ]; then
    printf 'ok: %s\n' "$name"
  else
    printf 'error: %s (exit %s, want %s)\n' "$name" "$rc" "$want" >&2
    fail=1
  fi
}

src=internal/a/x.go
tst=internal/a/x_test.go
run_case "fix title, source without a same-package test: refused" 1 "fix: crash" "" "wip" "$src"
run_case "fix title with a same-package test: passes" 0 "fix: crash" "" "wip" "$src" "$tst"
run_case "fix title with a test in another package: refused" 1 "fix: crash" "" "wip" "$src" internal/b/y_test.go
run_case "non-fix title and subjects, source only: passes" 0 "feat: add" "" "feat: add" "$src"
run_case "skip label exempts a fix without a test" 0 "fix: crash" "skip-regression-test" "wip" "$src"
run_case "other labels do not exempt" 1 "fix: crash" "bug,provider-drift" "wip" "$src"
# PR_LABELS is a JSON array of names; a name must equal the label as a whole (GitHub's
# own contains() over the labels array, which the workflow on main used, compares
# whole elements and ignores case). Look-alikes and substrings never exempt.
run_case "a look-alike label does not exempt" 1 "fix: crash" "no-skip-regression-test-here" "wip" "$src"
run_case "a longer label that starts with the name does not exempt" 1 "fix: crash" "skip-regression-test-later" "wip" "$src"
run_case "a label that contains a comma-joined look-alike does not exempt" 1 "fix: crash" "skip-regression,test" "wip" "$src"
run_case "the exact label among others exempts" 0 "fix: crash" "bug,skip-regression-test,provider-drift" "wip" "$src"
run_case "the label's case is ignored, as in GitHub's contains()" 0 "fix: crash" "Skip-Regression-Test" "wip" "$src"
run_case "title-only fix (subjects are not fixes): refused" 1 "fix(flights): bump" "" "chore: bump" "$src"
run_case "commit-only fix (the title is not a fix): refused" 1 "chore: bump" "" "fix: crash" "$src"
run_case "an uppercase prefix counts as a fix" 1 "Fix: crash" "" "wip" "$src"
run_case "hotfix and bugfix prefixes count" 1 "hotfix(x): y" "" "wip" "$src"
run_case "fixup! is not a fix prefix" 0 "chore: tidy" "" "fixup! chore: tidy" "$src"
run_case "a prefix inside the subject is not a fix" 0 "chore: prefix fix: in text" "" "chore: x" "$src"
run_case "a fix touching no Go source: passes" 0 "fix: docs" "" "wip" "README.md"

# Only a JSON array of label names can exempt: an object or a nested list that happens
# to hold the label text is malformed input and exempts nothing.
run_raw_labels() { # name want labels_json
  local name=$1 want=$2 raw=$3 base head rc=0
  rm -rf "$tree" && mkdir -p "$tree/internal/a" && git_in init -q -b main
  : >"$tree/internal/a/x.go" && git_in add -A && git_in commit -q -m "base"
  base="$(git_in rev-parse HEAD)"
  printf '// c\n' >>"$tree/internal/a/x.go" && git_in add -A && git_in commit -q -m "wip"
  head="$(git_in rev-parse HEAD)"
  (cd "$tree" && PR_TITLE="fix: crash" PR_LABELS="$raw" BASE_SHA="$base" HEAD_SHA="$head" bash "$gate") >/dev/null 2>&1 || rc=$?
  if [ "$rc" -eq "$want" ]; then printf 'ok: %s\n' "$name"; else printf 'error: %s (exit %s, want %s)\n' "$name" "$rc" "$want" >&2; fail=1; fi
}
run_raw_labels "an object whose value is the label does not exempt" 1 '{"a":"skip-regression-test"}'
run_raw_labels "a nested list does not exempt" 1 '[["skip-regression-test"]]'
run_raw_labels "a mixed-type array does not exempt" 1 '[1,"skip-regression-test"]'
run_raw_labels "a stream of values ending in the label array does not exempt" 1 '{} ["skip-regression-test"]'
run_raw_labels "a plain array of the label exempts" 0 '["skip-regression-test"]'

# Two packages. The rule is per package over the WHOLE diff (merge base to head): a
# test in one package never covers source in another (this is the current rule of the
# workflow on main, moved unchanged).
run_case "two packages, only one has its test: refused" 1 "fix: crash" "" "wip" "$src" "$tst" internal/b/y.go
run_case "two packages, each with its test: passes" 0 "fix: crash" "" "wip" "$src" "$tst" internal/b/y.go internal/b/y_test.go

# A fix commit followed by a non-fix commit, under a non-fix title. The current rule
# reads EVERY commit subject in base..head: one fix subject makes the whole change a
# fix, so source without a test is refused even though the last commit is not a fix.
run_series() { # name want title subject1 subject2
  local name=$1 want=$2 title=$3 s1=$4 s2=$5 base head rc=0
  rm -rf "$tree" && mkdir -p "$tree/internal/a" && git_in init -q -b main
  : >"$tree/internal/a/x.go" && git_in add -A && git_in commit -q -m "base"
  base="$(git_in rev-parse HEAD)"
  printf '// one\n' >>"$tree/internal/a/x.go" && git_in add -A && git_in commit -q -m "$s1"
  printf '// two\n' >>"$tree/README.md" && git_in add -A && git_in commit -q -m "$s2"
  head="$(git_in rev-parse HEAD)"
  (cd "$tree" && PR_TITLE="$title" PR_LABELS="[]" BASE_SHA="$base" HEAD_SHA="$head" bash "$gate") >/dev/null 2>&1 || rc=$?
  if [ "$rc" -eq "$want" ]; then printf 'ok: %s\n' "$name"; else printf 'error: %s (exit %s, want %s)\n' "$name" "$rc" "$want" >&2; fail=1; fi
}
run_series "fix commit then non-fix commit, non-fix title: refused (any fix subject counts)" 1 "chore: bump" "fix: crash" "chore: docs"
run_series "non-fix commits only, non-fix title: passes" 0 "chore: bump" "chore: a" "chore: b"

exit "$fail"
