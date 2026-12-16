#!/usr/bin/env bash
# Behaviour test for dispatch-sentinel-ci.sh with a fake gh on PATH: one dispatch
# when no PAT is set and the PR head has no CI run, none otherwise.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
script=scripts/ci/dispatch-sentinel-ci.sh
branch=auto/wizzair-version-29.32.0

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
cat >"$tmp/gh" <<'FAKE'
#!/usr/bin/env bash
# Records every call; answers the two read calls from the environment.
printf '%s\n' "$*" >>"$FAKE_GH_LOG"
case "$1 $2" in
  "pr view") echo "abc123" ;;
  "run list") echo "${FAKE_RUNS_JSON:-[]}" ;;
  "workflow run") ;;
  *) echo "unexpected gh call: $*" >&2; exit 9 ;;
esac
FAKE
chmod +x "$tmp/gh"

fail=0
dispatches() { grep -c '^workflow run ci.yaml --ref ' "$FAKE_GH_LOG" || true; }

run_case() { # name want_dispatches want_exit env...
  local name=$1 want=$2 want_exit=$3 rc=0
  shift 3
  : >"$tmp/log"
  env "$@" FAKE_GH_LOG="$tmp/log" PATH="$tmp:$PATH" bash "$script" "${BRANCH:-$branch}" >/dev/null 2>&1 || rc=$?
  FAKE_GH_LOG="$tmp/log"
  local got
  got="$(FAKE_GH_LOG="$tmp/log" dispatches)"
  if [ "$rc" -eq "$want_exit" ] && [ "$got" = "$want" ]; then
    printf 'ok: %s\n' "$name"
  else
    printf 'error: %s (exit %s want %s, dispatches %s want %s)\n' "$name" "$rc" "$want_exit" "$got" "$want" >&2
    fail=1
  fi
}

run_case "no PAT and no CI run for the head: one dispatch" 1 0 'FAKE_RUNS_JSON=[]'
run_case "no PAT and a finished CI run for the head: none" 0 0 'FAKE_RUNS_JSON=[{"conclusion":"success"}]'
run_case "no PAT and a CI run still in progress: none" 0 0 'FAKE_RUNS_JSON=[{"conclusion":""}]'
# GitHub opens a pull_request run for a GITHUB_TOKEN PR but holds it for approval:
# it has no jobs, so it is not CI and the dispatch must still happen.
run_case "no PAT and only a run awaiting approval: one dispatch" 1 0 'FAKE_RUNS_JSON=[{"conclusion":"action_required"}]'
run_case "PAT set: the PR starts CI itself, none" 0 0 HAVE_PAT=yes 'FAKE_RUNS_JSON=[]'
BRANCH=feature/not-automation run_case "a non-sentinel branch is refused" 0 2 'FAKE_RUNS_JSON=[]'

exit "$fail"
