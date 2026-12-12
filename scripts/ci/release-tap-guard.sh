#!/usr/bin/env bash
# Verify the release workflow fails loudly when HOMEBREW_TAP_TOKEN is missing
# (MIK-11337). Usage: release-tap-guard.sh <release workflow file>.
#
# Only active (uncommented) lines count, so a commented-out guard, exit or tap
# gate cannot satisfy the check. The guard lives in its own homebrew-tap job
# that needs goreleaser, so it runs after publication and a red tap job cannot
# block the sibling publish jobs.
set -euo pipefail

wf=${1:?usage: release-tap-guard.sh <workflow file>}
die() { printf 'release-tap-guard: %s\n' "$1" >&2; exit 1; }

active="$(grep -v '^[[:space:]]*#' "$wf")"
job="$(printf '%s\n' "$active" | awk '/^  homebrew-tap:/ { on = 1; print; next } on && /^  [A-Za-z0-9_-]+:/ { exit } on { print }')"
[ -n "$job" ] || die "no homebrew-tap job"

printf '%s\n' "$job" | grep -Eq '^    needs:[[:space:]]*(\[[^]]*)?goreleaser' ||
  die "homebrew-tap job must need goreleaser"
printf '%s\n' "$job" | grep -qF "HAS_HOMEBREW_TAP_TOKEN: \${{ secrets.HOMEBREW_TAP_TOKEN != '' }}" ||
  die "homebrew-tap job must define HAS_HOMEBREW_TAP_TOKEN"

[ "$(printf '%s\n' "$active" | grep -cF -- '- name: Require HOMEBREW_TAP_TOKEN')" = 1 ] ||
  die "exactly one active Require HOMEBREW_TAP_TOKEN step in the workflow"
[ "$(printf '%s\n' "$job" | grep -cF -- '- name: Require HOMEBREW_TAP_TOKEN')" = 1 ] ||
  die "the Require step must be in the homebrew-tap job"

require_line="$(printf '%s\n' "$job" | grep -nF -- '- name: Require HOMEBREW_TAP_TOKEN' | cut -d: -f1)"
checkout_line="$(printf '%s\n' "$job" | grep -nF -- '- name: Checkout Homebrew tap' | cut -d: -f1)"
[ -n "$checkout_line" ] && [ "$require_line" -lt "$checkout_line" ] ||
  die "the Require step must come before the tap checkout"

step="$(printf '%s\n' "$job" | awk '/- name: Require HOMEBREW_TAP_TOKEN/ { on = 1; print; next } on && /^ *- / { exit } on { print }')"
printf '%s\n' "$step" | grep -qE "^ +if: github\.repository == 'MikkoParkkola/trvl' && env\.HAS_HOMEBREW_TAP_TOKEN != 'true'$" ||
  die "the Require step condition must be repository == main AND token missing"
printf '%s\n' "$step" | grep -qE '^ +exit 1$' || die "the Require step must exit 1"
printf '%s\n' "$step" | grep -E '::error' | grep -qF 'HOMEBREW_TAP_TOKEN is missing' ||
  die "the Require step must emit an ::error naming HOMEBREW_TAP_TOKEN"
if printf '%s\n' "$step" | grep -E '::error' | grep -qF '>&2'; then
  die "the ::error annotation must go to stdout, not stderr"
fi

[ "$(printf '%s\n' "$job" | grep -cF "if: env.HAS_HOMEBREW_TAP_TOKEN == 'true'")" = 4 ] ||
  die "each of the four tap steps must keep its active token gate"
