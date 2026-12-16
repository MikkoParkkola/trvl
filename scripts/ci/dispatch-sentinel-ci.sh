#!/usr/bin/env bash
# Start CI for the Wizz Air sentinel's bump PR. A PR opened with GITHUB_TOKEN
# starts no pull_request workflows, but GITHUB_TOKEN may dispatch one, so this
# runs ci.yaml on the sentinel branch. It is safe to repeat: it dispatches only
# when no CI run exists for the PR head, which also repairs a run whose first
# dispatch failed. With a PAT (HAVE_PAT set) the PR starts CI itself, and a
# dispatch would run it twice.
set -euo pipefail

branch=${1:?usage: dispatch-sentinel-ci.sh <auto/wizzair-version-X.Y.Z>}
if [[ ! $branch =~ ^auto/wizzair-version-[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "refusing to dispatch CI for non-sentinel branch: $branch" >&2
  exit 2
fi
if [ -n "${HAVE_PAT:-}" ]; then
  echo "WIZZAIR_SENTINEL_PAT is set: the PR starts CI itself"
  exit 0
fi

head="$(gh pr view "$branch" --json headRefOid --jq .headRefOid)"
# A run held as action_required (GitHub opens one for a GITHUB_TOKEN PR and waits
# for a maintainer's approval) has no jobs: it is not CI, so it does not count.
runs="$(gh run list --workflow ci.yaml --branch "$branch" --commit "$head" --json conclusion |
  jq '[.[] | select(.conclusion != "action_required")] | length')"
if [ "$runs" != 0 ]; then
  echo "CI already has $runs run(s) for $head"
  exit 0
fi
gh workflow run ci.yaml --ref "$branch"
