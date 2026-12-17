#!/usr/bin/env bash
# The first step of a dispatched regression-test-gate run: prove the dispatch is
# eligible (gate-eligibility.sh) and move the checkout to exactly the dispatched
# commit. The facts of the one validated pull request are left in
# $RUNNER_TEMP/gate-facts.json for the separate step named "Regression rule"
# (regression-gate.sh with GATE_FACTS), so the dispatcher can tell a run that failed
# before the rule from one whose rule failed. Any failure here fails the required
# check; nothing is skipped.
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

echo "gate-dispatch: evaluating $sha"
echo "title: $(jq -r .title "$facts")"
echo "labels: $(jq -c .labels "$facts")"
echo "base: $(jq -r .base_sha "$facts")"

# The checkout has full history; this only makes sure both commits are present. A
# failed fetch is fine when the commits are there; when one is not, the rule would
# read a history it does not have, so the step fails and names the commit.
base_sha="$(jq -r .base_sha "$facts")"
git fetch --no-tags origin "$base_sha" "$sha" 2>/dev/null || true
for c in "$base_sha" "$sha"; do
  if ! git cat-file -e "${c}^{commit}" 2>/dev/null; then
    echo "::error title=Gate commits::commit $c is not in the checkout and could not be fetched"
    exit 1
  fi
done
