#!/usr/bin/env bash
# Behaviour test for dispatch-sentinel-ci.sh with a fake gh on PATH. The script starts
# ci.yaml and regression-test-gate.yml on the sentinel branch. Per workflow it skips
# when a run for the PR head is active or has succeeded; a held (action_required),
# cancelled or failed run allows a retry, at most 3 dispatches per workflow per head.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
script=scripts/ci/dispatch-sentinel-ci.sh
branch=auto/wizzair-version-29.32.0
ci=ci.yaml
gate=regression-test-gate.yml

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
cat >"$tmp/gh" <<'FAKE'
#!/usr/bin/env bash
# Records every call; answers the read calls from the environment, per workflow. A
# run list must name the current PR head with --commit and gets only the runs of that
# commit (a run without a headSha belongs to the current head), as GitHub's filter does.
printf '%s\n' "$*" >>"$FAKE_GH_LOG"
case "$1 $2" in
  "pr view") echo "abc123" ;;
  "run list")
    commit=""
    prev=""
    for a in "$@"; do
      [ "$prev" = "--commit" ] && commit=$a
      prev=$a
    done
    [ -n "$commit" ] || { echo "run list without --commit: $*" >&2; exit 9; }
    case "$*" in
      *"--workflow ci.yaml"*) [ -z "${FAKE_FAIL_LIST_CI:-}" ] || { echo "run list failed (fake)" >&2; exit 1; }; runs="${FAKE_CI_RUNS:-[]}" ;;
      *"--workflow regression-test-gate.yml"*) [ -z "${FAKE_FAIL_LIST_GATE:-}" ] || { echo "run list failed (fake)" >&2; exit 1; }; runs="${FAKE_GATE_RUNS:-[]}" ;;
      *) echo "unexpected run list: $*" >&2; exit 9 ;;
    esac
    printf '%s\n' "$runs" | jq -c --arg c "$commit" 'map(select((.headSha // "abc123") == $c))' ;;
  "workflow run")
    case "$3" in
      ci.yaml) [ -z "${FAKE_FAIL_RUN_CI:-}" ] || { echo "dispatch failed (fake)" >&2; exit 1; } ;;
      regression-test-gate.yml) [ -z "${FAKE_FAIL_RUN_GATE:-}" ] || { echo "dispatch failed (fake)" >&2; exit 1; } ;;
    esac ;;
  "run view")
    # gh run view ID --json jobs: the jobs of that run with their steps and conclusions.
    var="FAKE_JOBS_$3"
    printf '%s\n' "${!var:-{\"jobs\":[]\}}" ;;
  *) echo "unexpected gh call: $*" >&2; exit 9 ;;
esac
FAKE
chmod +x "$tmp/gh"

fail=0
# The exact ref passed to each dispatch: the sentinel branch, nothing else.
dispatched() { grep -cFx "workflow run $1 --ref ${BRANCH:-$branch}" "$tmp/log" || true; }

run_case() { # name want_ci want_gate want_exit env...
  local name=$1 want_ci=$2 want_gate=$3 want_exit=$4 rc=0
  shift 4
  : >"$tmp/log"
  env "$@" FAKE_GH_LOG="$tmp/log" PATH="$tmp:$PATH" bash "$script" "${BRANCH:-$branch}" >/dev/null 2>&1 || rc=$?
  local got_ci got_gate
  got_ci="$(dispatched "$ci")"
  got_gate="$(dispatched "$gate")"
  if [ "$rc" -eq "$want_exit" ] && [ "$got_ci" = "$want_ci" ] && [ "$got_gate" = "$want_gate" ]; then
    printf 'ok: %s\n' "$name"
  else
    printf 'error: %s (exit %s want %s; ci %s want %s; gate %s want %s)\n' "$name" "$rc" "$want_exit" "$got_ci" "$want_ci" "$got_gate" "$want_gate" >&2
    fail=1
  fi
}

ok='[{"status":"completed","conclusion":"success","event":"workflow_dispatch"}]'
active='[{"status":"in_progress","conclusion":"","event":"workflow_dispatch"}]'
queued='[{"status":"queued","conclusion":"","event":"workflow_dispatch"}]'
held='[{"status":"completed","conclusion":"action_required","event":"pull_request"}]'
cancelled='[{"status":"completed","conclusion":"cancelled","event":"workflow_dispatch"}]'
failed='[{"status":"completed","conclusion":"failure","event":"workflow_dispatch"}]'
failed3='[{"status":"completed","conclusion":"failure","event":"workflow_dispatch"},{"status":"completed","conclusion":"cancelled","event":"workflow_dispatch"},{"status":"completed","conclusion":"failure","event":"workflow_dispatch"}]'
failed2_held='[{"status":"completed","conclusion":"failure","event":"workflow_dispatch"},{"status":"completed","conclusion":"failure","event":"workflow_dispatch"},{"status":"completed","conclusion":"action_required","event":"pull_request"}]'

run_case "no runs: both workflows are dispatched" 1 1 0 FAKE_CI_RUNS='[]' FAKE_GATE_RUNS='[]'
run_case "CI succeeded, gate has none: only the gate" 0 1 0 FAKE_CI_RUNS="$ok" FAKE_GATE_RUNS='[]'
run_case "both succeeded: none" 0 0 0 FAKE_CI_RUNS="$ok" FAKE_GATE_RUNS="$ok"
run_case "gate in progress: it is not dispatched again" 0 0 0 FAKE_CI_RUNS="$ok" FAKE_GATE_RUNS="$active"
run_case "gate queued: it is not dispatched again" 0 0 0 FAKE_CI_RUNS="$ok" FAKE_GATE_RUNS="$queued"
run_case "CI in progress, gate none: only the gate" 0 1 0 FAKE_CI_RUNS="$active" FAKE_GATE_RUNS='[]'
# GitHub holds a pull_request run for a GITHUB_TOKEN PR: it has no jobs, it is not a run.
run_case "only held runs: both are dispatched" 1 1 0 FAKE_CI_RUNS="$held" FAKE_GATE_RUNS="$held"
run_case "a cancelled gate run is retried" 0 1 0 FAKE_CI_RUNS="$ok" FAKE_GATE_RUNS="$cancelled"
run_case "a failed gate run is retried" 0 1 0 FAKE_CI_RUNS="$ok" FAKE_GATE_RUNS="$failed"
run_case "three dispatches already: the fourth is refused, exit non-zero" 0 0 1 FAKE_CI_RUNS="$ok" FAKE_GATE_RUNS="$failed3"
run_case "two dispatches and a held run: one more is allowed" 0 1 0 FAKE_CI_RUNS="$ok" FAKE_GATE_RUNS="$failed2_held"
run_case "the bound counts per workflow: CI at three, gate none" 0 1 0 FAKE_CI_RUNS="$failed3" FAKE_GATE_RUNS='[]'

# CI retry policy, by run conclusion only (no job inspection): a completed run that
# failed (or timed out) is CI's answer and is not dispatched again; only a run that
# never really ran (action_required, cancelled, startup_failure) is retried.
ci_failed='[{"status":"completed","conclusion":"failure","event":"workflow_dispatch"}]'
ci_timed_out='[{"status":"completed","conclusion":"timed_out","event":"workflow_dispatch"}]'
ci_startup='[{"status":"completed","conclusion":"startup_failure","event":"workflow_dispatch"}]'
cancel3='[{"status":"completed","conclusion":"cancelled","event":"workflow_dispatch"},{"status":"completed","conclusion":"cancelled","event":"workflow_dispatch"},{"status":"completed","conclusion":"cancelled","event":"workflow_dispatch"}]'
run_case "a failed CI run is CI's answer: not dispatched again" 0 0 0 FAKE_CI_RUNS="$ci_failed" FAKE_GATE_RUNS="$ok"
run_case "a timed-out CI run is answered too" 0 0 0 FAKE_CI_RUNS="$ci_timed_out" FAKE_GATE_RUNS="$ok"
run_case "a cancelled CI run is retried" 1 0 0 FAKE_CI_RUNS="$cancelled" FAKE_GATE_RUNS="$ok"
run_case "a CI run that failed to start is retried" 1 0 0 FAKE_CI_RUNS="$ci_startup" FAKE_GATE_RUNS="$ok"
run_case "three cancelled CI dispatches: the fourth is refused, exit non-zero" 0 0 1 FAKE_CI_RUNS="$cancel3" FAKE_GATE_RUNS="$ok"
# Paired failed gate runs. The structured signal is the conclusion of the step named
# "Regression rule": a run whose rule step ran and FAILED has its answer (the change
# needs a test), so a retry would only repeat it. A run that failed before the rule
# (eligibility, infrastructure) has that step skipped or absent and is retried.
rule_failed='[{"databaseId":11,"status":"completed","conclusion":"failure","event":"workflow_dispatch"}]'
early_failed='[{"databaseId":12,"status":"completed","conclusion":"failure","event":"workflow_dispatch"}]'
jobs_rule_failed='{"jobs":[{"steps":[{"name":"Eligibility and checkout","conclusion":"success"},{"name":"Regression rule","conclusion":"failure"}]}]}'
jobs_early_failed='{"jobs":[{"steps":[{"name":"Eligibility and checkout","conclusion":"failure"},{"name":"Regression rule","conclusion":"skipped"}]}]}'
jobs_no_rule_step='{"jobs":[{"steps":[{"name":"Set up job","conclusion":"failure"}]}]}'
run_case "a gate run whose rule step failed is answered: not retried" 0 0 0 FAKE_CI_RUNS="$ok" FAKE_GATE_RUNS="$rule_failed" FAKE_JOBS_11="$jobs_rule_failed"
run_case "a gate run that failed before the rule step is retried" 0 1 0 FAKE_CI_RUNS="$ok" FAKE_GATE_RUNS="$early_failed" FAKE_JOBS_12="$jobs_early_failed"
run_case "a failed gate run with no rule step at all is retried" 0 1 0 FAKE_CI_RUNS="$ok" FAKE_GATE_RUNS="$early_failed" FAKE_JOBS_12="$jobs_no_rule_step"
run_case "a failed gate run with no job information is retried" 0 1 0 FAKE_CI_RUNS="$ok" FAKE_GATE_RUNS="$early_failed"

# Only a success, failure or timeout is CI's answer; a skipped or neutral run is not.
ci_skipped='[{"status":"completed","conclusion":"skipped","event":"workflow_dispatch"}]'
ci_neutral='[{"status":"completed","conclusion":"neutral","event":"workflow_dispatch"}]'
skipped3='[{"status":"completed","conclusion":"skipped","event":"workflow_dispatch"},{"status":"completed","conclusion":"skipped","event":"workflow_dispatch"},{"status":"completed","conclusion":"skipped","event":"workflow_dispatch"}]'
run_case "a skipped CI run is not an answer: retried" 1 0 0 FAKE_CI_RUNS="$ci_skipped" FAKE_GATE_RUNS="$ok"
run_case "a neutral CI run is not an answer: retried" 1 0 0 FAKE_CI_RUNS="$ci_neutral" FAKE_GATE_RUNS="$ok"
# A stuck PR must be visible: reaching the bound is an error exit, not a quiet success.
run_case "three skipped CI dispatches: refused, and the exit is non-zero" 0 0 1 FAKE_CI_RUNS="$skipped3" FAKE_GATE_RUNS="$ok"

run_case "PAT set: the PR starts everything itself, none" 0 0 0 HAVE_PAT=yes FAKE_CI_RUNS='[]' FAKE_GATE_RUNS='[]'

# Each workflow is handled on its own: an error with one never stops the other, and
# the script exits non-zero at the end when either failed.
run_case "listing CI runs fails: the gate is still dispatched, exit 1" 0 1 1 FAKE_FAIL_LIST_CI=1 FAKE_GATE_RUNS='[]'
run_case "listing gate runs fails: CI is still dispatched, exit 1" 1 0 1 FAKE_FAIL_LIST_GATE=1 FAKE_CI_RUNS='[]'
run_case "dispatching CI fails: the gate is still dispatched, exit 1" 1 1 1 FAKE_FAIL_RUN_CI=1 FAKE_CI_RUNS='[]' FAKE_GATE_RUNS='[]'
run_case "dispatching the gate fails: CI was dispatched, exit 1" 1 1 1 FAKE_FAIL_RUN_GATE=1 FAKE_CI_RUNS='[]' FAKE_GATE_RUNS='[]'
# A run for an OLD head of the branch proves nothing about the current head.
old_ok='[{"status":"completed","conclusion":"success","event":"workflow_dispatch","headSha":"old999"}]'
old_active='[{"status":"in_progress","conclusion":"","event":"workflow_dispatch","headSha":"old999"}]'
old_failed3='[{"status":"completed","conclusion":"failure","event":"workflow_dispatch","headSha":"old999"},{"status":"completed","conclusion":"failure","event":"workflow_dispatch","headSha":"old999"},{"status":"completed","conclusion":"failure","event":"workflow_dispatch","headSha":"old999"}]'
run_case "a success on an old head does not stop the dispatch" 1 1 0 FAKE_CI_RUNS="$old_ok" FAKE_GATE_RUNS="$old_ok"
run_case "an active run on an old head does not stop the dispatch" 1 1 0 FAKE_CI_RUNS="$old_active" FAKE_GATE_RUNS="$old_active"
run_case "three dispatches on an old head do not use up the bound" 1 1 0 FAKE_CI_RUNS="$old_failed3" FAKE_GATE_RUNS="$old_failed3"
BRANCH=feature/not-automation run_case "a non-sentinel branch is refused" 0 0 2 FAKE_CI_RUNS='[]' FAKE_GATE_RUNS='[]'

exit "$fail"
