#!/usr/bin/env bash
# The rule behind the require-test-for-fix check: a fix-type change that touches Go
# source in a package must also change a *_test.go in the same package. A fix is a PR
# title or any commit subject that starts with fix, hotfix or bugfix (any case). The
# skip-regression-test label exempts a change that cannot be tested.
#
# Run from the root of the checked-out head. Input, from the environment:
#   PR_TITLE   the pull request title
#   PR_LABELS  the label names as a JSON array (may be empty or unset)
#   BASE_SHA   the base commit; HEAD_SHA the head commit
#
# Used by .github/workflows/regression-test-gate.yml for pull_request and for the
# dispatched run on a sentinel branch, so both apply one rule.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"

# A dispatched run takes the facts of its one validated pull request from the file
# gate-dispatch.sh wrote, and evaluates the dispatched commit itself.
if [ -n "${GATE_FACTS:-}" ]; then
  PR_TITLE="$(jq -r .title "$GATE_FACTS")"
  PR_LABELS="$(jq -c .labels "$GATE_FACTS")"
  BASE_SHA="$(jq -r .base_sha "$GATE_FACTS")"
  HEAD_SHA="${GITHUB_SHA:?GITHUB_SHA is not set}"
fi

# The exemption matches a whole label name, ignoring case: what GitHub's contains()
# over the labels array did when the workflow checked the label itself. A look-alike
# such as no-skip-regression-test-here is not the label. A malformed list exempts
# nothing.
if jq -e -s 'length == 1 and (.[0] | type == "array" and all(.[]; type == "string") and any(.[]; ascii_downcase == "skip-regression-test"))' <<<"${PR_LABELS:-[]}" >/dev/null 2>&1; then
  echo "regression-test-gate: skipped by the skip-regression-test label"
  exit 0
fi

# grep reads its whole input (no -q): quitting at the first match would break the
# pipe, which pipefail turns into "not a fix".
fix_re='^(fix|hotfix|bugfix)(\(|:| )'
is_fix=false
if printf '%s\n' "${PR_TITLE:-}" | grep -iE "$fix_re" >/dev/null; then
  is_fix=true
fi
subjects="$(git log --format=%s "${BASE_SHA}..${HEAD_SHA}")"
if printf '%s\n' "$subjects" | grep -iE "$fix_re" >/dev/null; then
  is_fix=true
fi

# The change itself: merge base to head, so base-branch commits the change has not
# merged are not counted against it.
changed="$(git -c core.quotePath=false diff --name-status --no-renames "${BASE_SHA}...${HEAD_SHA}")"
missing="$(printf '%s\n' "$changed" | "$here/missing-test-packages.sh" | sort | tr '\n' ' ')"

echo "is_fix=$is_fix"
echo "packages with source changes and no test change: ${missing:-none}"

if [ "$is_fix" = true ] && [ -n "$missing" ]; then
  echo "::error title=Regression test required::This fix changes Go source in package(s): ${missing}with no matching *_test.go change in the same package(s). A bug fix must ship a regression test beside the code it fixes (fail-before / pass-after). Add the test, or label the PR 'skip-regression-test' with a justification if genuinely untestable."
  exit 1
fi

echo "regression-test-gate: ok"
