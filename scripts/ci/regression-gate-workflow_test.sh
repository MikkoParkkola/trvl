#!/usr/bin/env bash
# Structural test for the regression-test-gate workflow. GitHub counts a SKIPPED
# required job as satisfied, so the job that carries the required check name must
# never be skippable: no job-level `if` on any trigger. The gate also needs a
# workflow_dispatch trigger (the sentinel's bump PR gets no pull_request run), and
# must request read access only.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
wf=.github/workflows/regression-test-gate.yml
fail=0
bad() { printf 'error: %s\n' "$1" >&2; fail=1; }

grep -q '^  workflow_dispatch:' "$wf" || bad "the workflow has no workflow_dispatch trigger"

# The job block: from "  require-test-for-fix:" to the next two-space key.
job="$(awk '/^  require-test-for-fix:/{on=1; print; next} on && /^  [A-Za-z_-]+:/{exit} on{print}' "$wf")"
[ -n "$job" ] || bad "the job named require-test-for-fix does not exist"

# A job-level key sits at four spaces; a step-level `if` sits deeper.
if printf '%s\n' "$job" | grep -q '^    if:'; then
  bad "require-test-for-fix has a job-level if: it could be skipped, and a skipped required job counts as satisfied"
fi
[ "$(awk '/^  require-test-for-fix:/{c++} END{print c+0}' "$wf")" = 1 ] || bad "there must be exactly one job named require-test-for-fix"

# Permissions: contents read and pull-requests read, nothing that writes.
perms="$(awk '/^permissions:/{on=1; next} on && /^[A-Za-z]/{exit} on{print}' "$wf")"
printf '%s\n' "$perms" | grep -q '^  contents: read$' || bad "permissions must include contents: read"
printf '%s\n' "$perms" | grep -q '^  pull-requests: read$' || bad "permissions must include pull-requests: read"
if printf '%s\n%s\n' "$perms" "$job" | grep -Eq ':[[:space:]]*write'; then
  bad "the gate must not request any write permission"
fi

[ "$fail" -eq 0 ] && echo "ok: regression-test-gate workflow structure"
exit "$fail"
