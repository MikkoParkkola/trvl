#!/usr/bin/env bash
# What a dispatched regression-test-gate run does, as one script the workflow calls:
# prove the dispatch is eligible (gate-eligibility.sh), move the checkout to exactly the
# dispatched commit, then run the regression rule on it with the facts of the one
# validated pull request. Any failure here fails the required check; nothing is
# skipped. An ineligible dispatch is reported under the title "Gate eligibility", the
# rule's own failure under "Regression test required": the dispatcher retries only a
# run that failed before the rule.
#
# Environment: GITHUB_REF, GITHUB_SHA, GITHUB_REPOSITORY, GH_TOKEN, RUNNER_TEMP.
# Run from the root of the repository checkout.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
sha="${GITHUB_SHA:?GITHUB_SHA is not set}"
facts="${RUNNER_TEMP:?RUNNER_TEMP is not set}/gate-facts.json"

if ! reason="$("$here/gate-eligibility.sh" 2>&1 >"$facts")"; then
  echo "::error title=Gate eligibility::${reason//$'\n'/ }"
  exit 1
fi

git checkout -q --detach "$sha"
if [ "$(git rev-parse HEAD)" != "$sha" ]; then
  echo "::error title=Gate checkout::the checkout is not the dispatched commit $sha"
  exit 1
fi

PR_TITLE="$(jq -r .title "$facts")"
PR_LABELS="$(jq -r '.labels | join(",")' "$facts")"
BASE_SHA="$(jq -r .base_sha "$facts")"
HEAD_SHA="$sha"
export PR_TITLE PR_LABELS BASE_SHA HEAD_SHA

echo "gate-dispatch: evaluating $HEAD_SHA"
echo "title: $PR_TITLE"
echo "labels: $PR_LABELS"
echo "base: $BASE_SHA"

# The checkout has full history; this only makes sure both commits are present.
git fetch --no-tags origin "$BASE_SHA" "$HEAD_SHA" 2>/dev/null || true
exec "$here/regression-gate.sh"
