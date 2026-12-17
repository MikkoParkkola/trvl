#!/usr/bin/env bash
# Behaviour test for gate-eligibility.sh with a fake gh on PATH. A dispatched gate
# run may report only for exactly one open PR from the expected bot, into main, from
# this repository, whose head is the dispatched commit; anything else fails (and the
# job that runs it carries the required check name, so a rejection is a red check,
# never a skipped one).
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/gate-eligibility.sh"
sha=1111111111111111111111111111111111111111
branch=auto/wizzair-version-29.32.1
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

cat >"$tmp/gh" <<'FAKE'
#!/usr/bin/env bash
# Validates the whole argument vector (any deviation is exit 9, so the script cannot
# silently call something else) and answers with ONLY the fields it was asked for.
printf '%s\n' "$*" >>"$FAKE_GH_LOG"
if [ "$*" != "pr list --repo owner/repo --head auto/wizzair-version-29.32.1 --state open --limit 100 --json number,title,author,baseRefName,baseRefOid,headRefOid,isCrossRepository,labels" ]; then
  echo "unexpected gh call: $*" >&2
  exit 9
fi
fields="${*: -1}"
printf '%s\n' "$FAKE_PR_JSON" | jq -c --arg f "$fields" '($f | split(",")) as $keep | map(with_entries(select(.key as $k | $keep | index($k))))' 2>/dev/null || printf '%s\n' "$FAKE_PR_JSON"
FAKE
chmod +x "$tmp/gh"

pr() { # head_sha author base cross labels_json title
  printf '[{"number":1002,"title":"%s","author":{"login":"%s"},"baseRefName":"%s","baseRefOid":"2222222222222222222222222222222222222222","headRefOid":"%s","isCrossRepository":%s,"labels":%s}]' \
    "$6" "$2" "$3" "$1" "$4" "$5"
}

fail=0
case_run() { # name want_exit ref pr_json
  local name=$1 want=$2 ref=$3 json=$4 rc=0 out
  : >"$tmp/log"
  out="$(FAKE_PR_JSON="$json" FAKE_GH_LOG="$tmp/log" PATH="$tmp:$PATH" GITHUB_REF="$ref" GITHUB_SHA="$sha" GITHUB_REPOSITORY=owner/repo GH_TOKEN=x bash "$script" 2>"$tmp/err")" || rc=$?
  if [ "$rc" -eq "$want" ]; then
    printf 'ok: %s\n' "$name"
  else
    printf 'error: %s (exit %s, want %s): %s\n' "$name" "$rc" "$want" "$(cat "$tmp/err")" >&2
    fail=1
  fi
  LAST_OUT=$out
}

good="$(pr "$sha" app/github-actions main false '[{"name":"skip-regression-test"}]' 'fix(flights): bump')"
case_run "the eligible PR passes" 0 "refs/heads/$branch" "$good"
if ! printf '%s' "$LAST_OUT" | jq -e '.title == "fix(flights): bump" and .base_sha == "2222222222222222222222222222222222222222" and .labels == ["skip-regression-test"]' >/dev/null; then
  echo "error: the facts printed for the workflow are wrong: $LAST_OUT" >&2
  fail=1
fi
if ! grep -q -- "--repo owner/repo" "$tmp/log" || ! grep -q -- "--head $branch" "$tmp/log" || ! grep -q -- "--state open" "$tmp/log"; then
  echo "error: gh must be called with --repo, --head and --state open: $(cat "$tmp/log")" >&2
  fail=1
fi

case_run "no open PR" 1 "refs/heads/$branch" "[]"
case_run "two open PRs" 1 "refs/heads/$branch" "$(printf '%s' "$good" | jq -c '. + .')"
# Exactly one PR is required even when only one of two would qualify.
case_run "two open PRs, only one from the bot into main" 1 "refs/heads/$branch" \
  "$(jq -c -n --argjson a "$good" --argjson b "$(pr "$sha" someone release false '[]' t)" '$a + $b')"
# A fork may open a PR from a branch with the same name; it is not a PR of ours and
# must not make the bot's PR ambiguous (anyone could otherwise block the gate).
fork="$(pr "$sha" someone main true '[]' t)"
case_run "a fork PR with the same branch name does not count" 0 "refs/heads/$branch" \
  "$(jq -c -n --argjson a "$good" --argjson b "$fork" '$a + $b')"
case_run "only a fork PR: nothing to evaluate" 1 "refs/heads/$branch" "$fork"
case_run "an extra unrequested field is not needed (projection only)" 0 "refs/heads/$branch" \
  "$(printf '%s' "$good" | jq -c '.[0].url = "https://example.invalid" | .[0].body = "x"')"
case_run "a human author" 1 "refs/heads/$branch" "$(pr "$sha" someone main false '[]' t)"
case_run "a base that is not main" 1 "refs/heads/$branch" "$(pr "$sha" app/github-actions release false '[]' t)"
case_run "a head from a fork" 1 "refs/heads/$branch" "$(pr "$sha" app/github-actions main true '[]' t)"
case_run "the branch moved since the dispatch" 1 "refs/heads/$branch" "$(pr 3333333333333333333333333333333333333333 app/github-actions main false '[]' t)"
case_run "a branch outside the sentinel pattern" 1 "refs/heads/feature/x" "$good"
case_run "a tag ref" 1 "refs/tags/$branch" "$good"
case_run "gh printing something that is not JSON" 1 "refs/heads/$branch" "oops"

exit "$fail"
