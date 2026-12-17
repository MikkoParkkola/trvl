#!/usr/bin/env bash
# Decides whether a dispatched regression-test-gate run may report for the commit it
# runs on. The check carries the required name, so an ineligible dispatch must FAIL
# (a skipped required job counts as satisfied). Eligible means: the ref is a sentinel
# branch, exactly one OPEN pull request has it as its head, that PR comes from the
# expected bot, targets main, lives in this repository (not a fork) and its head is
# exactly GITHUB_SHA, the commit being evaluated.
#
# Environment: GITHUB_REF, GITHUB_SHA, GITHUB_REPOSITORY, GH_TOKEN (the job token).
# Prints {"title","base_sha","labels"} for the rule as one JSON line; on rejection it
# prints the reason to stderr and exits 1.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
# shellcheck source=sentinel-branch.sh
source "$here/sentinel-branch.sh"

die() { printf 'gate-eligibility: %s\n' "$1" >&2; exit 1; }

ref="${GITHUB_REF:?GITHUB_REF is not set}"
sha="${GITHUB_SHA:?GITHUB_SHA is not set}"
repo="${GITHUB_REPOSITORY:?GITHUB_REPOSITORY is not set}"

[[ $ref == refs/heads/* ]] || die "$ref is not a branch ref"
branch="${ref#refs/heads/}"
is_sentinel_branch "$branch" || die "$branch is not a sentinel branch"

prs="$(gh pr list --repo "$repo" --head "$branch" --state open --limit 100 \
  --json number,title,author,baseRefName,baseRefOid,headRefOid,isCrossRepository,labels)"
printf '%s' "$prs" | jq -e 'type == "array"' >/dev/null 2>&1 || die "gh did not return a JSON list of pull requests"
# A fork can open a PR from a same-named branch; that is not one of ours and must not
# make the bot's PR ambiguous. Fork PRs are dropped before counting; the same-repo
# check below stays for the one that remains.
prs="$(printf '%s' "$prs" | jq -c '[.[] | select(.isCrossRepository != true)]')"
[ "$(printf '%s' "$prs" | jq 'length')" = 1 ] || die "$branch must have exactly one open pull request"

pr="$(printf '%s' "$prs" | jq -c '.[0]')"
jq -e '.author.login | IN("app/github-actions", "github-actions[bot]", "github-actions")' <<<"$pr" >/dev/null ||
  die "the pull request is not from the expected bot"
jq -e '.baseRefName == "main"' <<<"$pr" >/dev/null || die "the pull request does not target main"
jq -e '.isCrossRepository == false' <<<"$pr" >/dev/null || die "the pull request head is not in this repository"
jq -e --arg sha "$sha" '.headRefOid == $sha' <<<"$pr" >/dev/null ||
  die "the branch moved: the pull request head is not the dispatched commit $sha"

jq -c '{title: .title, base_sha: .baseRefOid, labels: [.labels[].name]}' <<<"$pr"
