#!/usr/bin/env bash
# Table test for the shared sentinel branch validator (sentinel-branch.sh): the
# dispatcher and the regression-test gate must accept exactly the same names.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
# shellcheck source=sentinel-branch.sh
source "$here/sentinel-branch.sh"

fail=0
expect() { # name want(0|1) branch
  local name=$1 want=$2 branch=$3 got=0
  is_sentinel_branch "$branch" || got=$?
  if [ "$got" -eq "$want" ]; then
    printf 'ok: %s\n' "$name"
  else
    printf 'error: %s (%q gave %s, want %s)\n' "$name" "$branch" "$got" "$want" >&2
    fail=1
  fi
}

expect "a sentinel branch" 0 "auto/wizzair-version-29.32.1"
expect "a larger version" 0 "auto/wizzair-version-100.0.12"
expect "the refs/heads form is not a bare name" 1 "refs/heads/auto/wizzair-version-29.32.1"
expect "a missing patch number" 1 "auto/wizzair-version-29.32"
expect "a suffix after the version" 1 "auto/wizzair-version-29.32.1-x"
expect "a prefix before the name" 1 "x/auto/wizzair-version-29.32.1"
expect "a non-numeric part" 1 "auto/wizzair-version-29.x.1"
expect "an ordinary feature branch" 1 "feature/not-automation"
expect "an empty name" 1 ""
expect "a newline smuggled after a valid name" 1 $'auto/wizzair-version-29.32.1\nextra'

exit "$fail"
