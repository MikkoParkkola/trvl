#!/usr/bin/env bash
# Start CI and the regression-test gate for the Wizz Air sentinel's bump PR. A PR opened
# with GITHUB_TOKEN starts no pull_request workflows (GitHub holds them for approval),
# but GITHUB_TOKEN may dispatch a workflow, so each is run on the sentinel branch. Per
# workflow it dispatches unless a run for the PR head is active or has answered. CI is
# answered by any completed run that really ran (success, failure, timed out); the
# gate is answered by a success or by a failed "Regression rule" step. A run that never
# really ran (held as action_required, cancelled, startup_failure) or, for the gate,
# failed before the rule, is retried, but never more than MAX_DISPATCHES dispatches per
# workflow per head, so a persistent failure cannot loop.
# With a PAT (HAVE_PAT set) the PR starts everything itself, and a dispatch would run it
# twice.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
# shellcheck source=sentinel-branch.sh
source "$here/sentinel-branch.sh"
MAX_DISPATCHES=3

branch=${1:?usage: dispatch-sentinel-ci.sh <auto/wizzair-version-X.Y.Z>}
if ! is_sentinel_branch "$branch"; then
  echo "refusing to dispatch for non-sentinel branch: $branch" >&2
  exit 2
fi
if [ -n "${HAVE_PAT:-}" ]; then
  echo "WIZZAIR_SENTINEL_PAT is set: the PR starts its workflows itself"
  exit 0
fi

head="$(gh pr view "$branch" --json headRefOid --jq .headRefOid)"

# rule_outcome_recorded RUNS_JSON: succeeds when a failed gate run got as far as the
# rule and the rule failed: the conclusion of its step named "Regression rule" is
# `failure`. That failure is the answer (the change needs a test), so a retry would
# only repeat it. A run that failed before the rule (eligibility, infrastructure) has
# that step skipped or absent. The step name is set in regression-test-gate.yml.
rule_outcome_recorded() {
  local id
  for id in $(jq -r '.[] | select(.conclusion == "failure") | .databaseId' <<<"$1"); do
    if gh run view "$id" --json jobs |
      jq -e 'any(.jobs[]?.steps[]?; .name == "Regression rule" and .conclusion == "failure")' >/dev/null 2>&1; then
      return 0
    fi
  done
  return 1
}

# handle_workflow WORKFLOW: dispatch it unless it is running or answered for the PR
# head. It is called as `handle_workflow w || status=1`, where `set -e` does not
# apply inside the function, so every command that can fail is checked explicitly: an
# error with one workflow is reported and returned, and never stops the other.
handle_workflow() {
  local workflow=$1 runs active succeeded dispatched
  if ! runs="$(gh run list --workflow "$workflow" --branch "$branch" --commit "$head" --limit 100 --json databaseId,status,conclusion,event)"; then
    echo "error: cannot list the runs of $workflow for $head" >&2
    return 1
  fi
  if ! active="$(jq '[.[] | select(.status | IN("queued", "in_progress", "waiting", "pending", "requested"))] | length' <<<"$runs")" ||
    ! succeeded="$(jq '[.[] | select(.conclusion == "success")] | length' <<<"$runs")" ||
    ! dispatched="$(jq '[.[] | select(.event == "workflow_dispatch")] | length' <<<"$runs")"; then
    echo "error: the run list of $workflow is not readable" >&2
    return 1
  fi
  if [ "$active" != 0 ]; then
    echo "$workflow is already running for $head"
    return 0
  fi
  if [ "$succeeded" != 0 ]; then
    echo "$workflow already succeeded for $head"
    return 0
  fi
  # CI: any other completed run is its answer, decided by the conclusion alone. Only
  # a run that never really ran (held, cancelled, failed to start) is retried.
  if [ "$workflow" = ci.yaml ] && [ "$(jq '[.[] | select(.status == "completed" and (.conclusion | IN("action_required", "cancelled", "startup_failure", "") | not))] | length' <<<"$runs")" != 0 ]; then
    echo "$workflow already finished for $head: that is its answer"
    return 0
  fi
  if [ "$workflow" = regression-test-gate.yml ] && rule_outcome_recorded "$runs"; then
    echo "$workflow already failed the rule for $head: that is its answer"
    return 0
  fi
  if [ "$dispatched" -ge "$MAX_DISPATCHES" ]; then
    echo "$workflow has been dispatched $dispatched times for $head without success: not dispatching again" >&2
    return 0
  fi
  if ! gh workflow run "$workflow" --ref "$branch"; then
    echo "error: cannot dispatch $workflow on $branch" >&2
    return 1
  fi
}

status=0
for workflow in ci.yaml regression-test-gate.yml; do
  handle_workflow "$workflow" || status=1
done
exit "$status"
