#!/usr/bin/env bash
# End-to-end test for gate-dispatch.sh, the one script the workflow runs on a
# dispatched gate run: eligibility, then a checkout of exactly the dispatched commit,
# then the regression rule with the PR facts. A fake gh stands in for GitHub and a
# throwaway repository holds the commits. No workflow emulator: the workflow's own
# wiring is asserted separately (cmd/trvl/regression_gate_workflow_test.go).
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/gate-dispatch.sh"
rule="$(cd "$(dirname "$0")" && pwd)/regression-gate.sh"
branch=auto/wizzair-version-29.32.1
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

cat >"$tmp/gh" <<'FAKE'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"$FAKE_GH_LOG"
if [ "$1 $2" = "pr list" ]; then printf '%s\n' "$FAKE_PR_JSON"; exit 0; fi
echo "unexpected gh call: $*" >&2
exit 9
FAKE
chmod +x "$tmp/gh"

repo="$tmp/repo"
git_in() { git -C "$repo" -c user.email=t@example.com -c user.name=t "$@"; }

# build WITH_TEST: base, then a change commit touching Go source (and its test when
# WITH_TEST=yes); leaves the checkout on the BASE commit, so the script must move it.
build() {
  rm -rf "$repo" && mkdir -p "$repo/internal/a" && git_in init -q -b main
  : >"$repo/internal/a/x.go" && git_in add -A && git_in commit -q -m "base"
  base="$(git_in rev-parse HEAD)"
  printf '// change\n' >>"$repo/internal/a/x.go"
  if [ "$1" = yes ]; then printf '// test\n' >>"$repo/internal/a/x_test.go"; fi
  git_in add -A && git_in commit -q -m "chore: bump"
  head="$(git_in rev-parse HEAD)"
  git_in checkout -q --detach "$base"
}

fail=0
# case NAME WANT_EXIT WITH_TEST AUTHOR LABELS_JSON TITLE
case_run() {
  local name=$1 want=$2 with_test=$3 author=$4 labels=$5 title=$6 rc=0 out
  build "$with_test"
  local json
  json="$(printf '[{"number":1002,"title":"%s","author":{"login":"%s"},"baseRefName":"main","baseRefOid":"%s","headRefOid":"%s","isCrossRepository":false,"labels":%s}]' "$title" "$author" "$base" "$head" "$labels")"
  : >"$tmp/log"
  # Step one of a dispatched run (eligibility and checkout); step two, the rule, runs
  # only when step one succeeded, from the facts file step one wrote.
  out="$(cd "$repo" && FAKE_PR_JSON="$json" FAKE_GH_LOG="$tmp/log" PATH="$tmp:$PATH" GITHUB_REF="refs/heads/$branch" GITHUB_SHA="$head" GITHUB_REPOSITORY=owner/repo GH_TOKEN=x RUNNER_TEMP="$tmp" bash "$script" 2>&1)" || rc=$?
  if [ "$rc" -eq 0 ]; then
    rule_out="$(cd "$repo" && GATE_FACTS="$tmp/gate-facts.json" GITHUB_SHA="$head" bash "$rule" 2>&1)" || rc=$?
    out="$out"$'\n'"$rule_out"
  fi
  CASE_OUT=$out
  if [ "$rc" -eq "$want" ]; then printf 'ok: %s\n' "$name"; else printf 'error: %s (exit %s, want %s):\n%s\n' "$name" "$rc" "$want" "$out" >&2; fail=1; fi
}
expect_in() { # description needle
  if ! printf '%s' "$CASE_OUT" | grep -qF -- "$2"; then printf 'error: %s: output lacks %q\n%s\n' "$1" "$2" "$CASE_OUT" >&2; fail=1; fi
}
expect_not_in() {
  if printf '%s' "$CASE_OUT" | grep -qF -- "$2"; then printf 'error: %s: output has %q\n%s\n' "$1" "$2" "$CASE_OUT" >&2; fail=1; fi
}

case_run "a rejected PR (human author) fails and the rule never runs" 1 no someone '[]' "fix: crash"
expect_not_in "a rejected PR" "regression-test-gate:"
expect_not_in "a rejected PR" "packages with source changes"

case_run "an eligible fix without a test and without the label fails" 1 no app/github-actions '[]' "fix: crash"
expect_in "the failing fix" "evaluating $head"
expect_in "the failing fix" "title: fix: crash"
expect_in "the failing fix" "base: $base"
expect_in "the failing fix" "packages with source changes and no test change: internal/a"
if [ "$(cd "$repo" && git rev-parse HEAD)" != "$head" ]; then
  echo "error: the script did not check out the dispatched commit" >&2
  fail=1
fi

case_run "an eligible fix with the skip label passes" 0 no app/github-actions '[{"name":"skip-regression-test"}]' "fix: crash"
expect_in "the labelled fix" "skipped by the skip-regression-test label"

case_run "a look-alike label on the dispatch path does not exempt" 1 no app/github-actions '[{"name":"no-skip-regression-test-here"}]' "fix: crash"
expect_in "the look-alike label" "packages with source changes and no test change: internal/a"

case_run "an eligible fix with a same-package test passes" 0 yes app/github-actions '[]' "fix: crash"
expect_in "the passing fix" "regression-test-gate: ok"

case_run "an eligible non-fix passes without a test" 0 no app/github-actions '[]' "chore: bump"
expect_in "the non-fix" "is_fix=false"

# The base commit named by the PR is not in the checkout and cannot be fetched (the
# throwaway repo has no origin): eligibility must fail with a clear error, not go on to
# a rule that reads a history it does not have.
build no
gone=2222222222222222222222222222222222222222
json="$(printf '[{"number":1002,"title":"chore: bump","author":{"login":"app/github-actions"},"baseRefName":"main","baseRefOid":"%s","headRefOid":"%s","isCrossRepository":false,"labels":[]}]' "$gone" "$head")"
rc=0
CASE_OUT="$(cd "$repo" && FAKE_PR_JSON="$json" FAKE_GH_LOG="$tmp/log" PATH="$tmp:$PATH" GITHUB_REF="refs/heads/$branch" GITHUB_SHA="$head" GITHUB_REPOSITORY=owner/repo GH_TOKEN=x RUNNER_TEMP="$tmp" bash "$script" 2>&1)" || rc=$?
if [ "$rc" -ne 1 ]; then printf 'error: a missing base commit must fail the step (exit %s, want 1):\n%s\n' "$rc" "$CASE_OUT" >&2; fail=1; fi
expect_in "the missing base commit" "::error title=Gate commits"
expect_in "the missing base commit" "$gone"

exit "$fail"
