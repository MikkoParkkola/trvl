#!/usr/bin/env bash
# Run CI's pull-request gates locally, cheapest first, and stop at the first
# failure, so the verdict describes the committed HEAD before it is pushed.
#
# Runs, with the commands and pinned versions CI uses (ci.yaml and the
# regression-test-gate workflow):
#   go vet; golangci-lint (pinned version); the six workflow-hygiene scripts;
#   the regression-test gate (same logic as the workflow); goreleaser check,
#   the Homebrew formula test (ruby) and both node --test suites, each when
#   the tool is installed; GOOS=windows GOARCH=amd64 go vet; the race tests
#   with the 80% coverage floor; the 60 s FuzzBuildFilters step; the offline
#   guard when strace is installed (Linux).
# Not covered, run them separately: staticcheck and govulncheck (make lint),
#   gosec (make security-gosec), and CI's osv-scanner and secrets-scan jobs.
#   CI also runs two steps this cannot reproduce on one machine: the Windows
#   -short race tests and the internal/watch timing step; either can fail the
#   pull-request test job after a green prepush.
# A gate whose tool is missing is reported as SKIPPED in the final summary.
#
# Usage: make prepush   (or scripts/ci/prepush.sh)
#   PREPUSH_BASE             base branch for the regression gate (origin/main)
#   PREPUSH_TITLE            the PR title, which the regression gate also reads;
#                            unset, only commit subjects can mark a fix
#   PREPUSH_SKIP_REGRESSION  1 skips the regression gate, like CI's
#                            skip-regression-test label (CI skips it only
#                            when the PR carries that label)
#   PREPUSH_SKIP_TESTS       1 skips the race tests, the fuzz step and the
#                            offline guard (all run the suite), to check the
#                            gate's shell logic on a machine without the room
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

export GOTOOLCHAIN="${GOTOOLCHAIN:-go1.27.4}"
lint_version="${GOLANGCI_LINT_VERSION:-v2.15.0}"
base_ref="${PREPUSH_BASE:-origin/main}"
skipped=""
label_skip=""

step() { printf '\n== prepush: %s\n' "$*"; }
skip() { printf 'SKIPPED: %s\n' "$*"; skipped="${skipped}  - $*
"; }
fail() { printf 'prepush: %s\n' "$*" >&2; exit 1; }

step "working tree is clean"
# --untracked-files=all: status.showUntrackedFiles=no must not hide new files.
dirty="$(git status --porcelain --untracked-files=all)" || fail "git status failed"
if [ -n "${dirty}" ]; then
  fail "uncommitted changes; commit first so the verdict describes HEAD"
fi

step "go vet ./..."
go vet ./...

step "golangci-lint ${lint_version} run ./..."
command -v golangci-lint >/dev/null 2>&1 ||
  fail "golangci-lint not installed. Install with: GOTOOLCHAIN=${GOTOOLCHAIN} go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@${lint_version}"
installed="$(golangci-lint version 2>/dev/null | sed -n 's/.*version v\{0,1\}\([0-9][0-9]*\.[0-9][0-9]*\.[0-9][0-9]*\).*/v\1/p' | head -n 1)" || installed=""
if [ "${installed}" != "${lint_version}" ]; then
  fail "golangci-lint ${installed:-of unknown version} installed, CI uses ${lint_version}; install it with: GOTOOLCHAIN=${GOTOOLCHAIN} go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@${lint_version}"
fi
golangci-lint run ./...

step "workflow-hygiene scripts"
for check in check-workflow-hygiene check-language-hygiene check-file-size \
  check-release-metadata check-home-isolation check-test-only-helpers; do
  echo "-- scripts/ci/${check}.sh"
  "scripts/ci/${check}.sh"
done

step "regression-test gate against ${base_ref}"
if [ "${PREPUSH_SKIP_REGRESSION:-}" = 1 ]; then
  # Not a gate CI "still runs": CI skips it too when the PR carries the label.
  echo "SKIPPED: regression-test gate (PREPUSH_SKIP_REGRESSION=1)"
  label_skip=1
else
  # Same logic as the workflow: commit subjects are BASE..HEAD, the changed
  # files are the PR's own (merge base to HEAD), and the same-package rule is
  # scripts/ci/missing-test-packages.sh.
  base="$(git rev-parse --verify "${base_ref}")" || fail "cannot resolve ${base_ref}; run git fetch"
  if [ -z "${PREPUSH_TITLE:-}" ]; then
    echo "note: PREPUSH_TITLE is unset, so only commit subjects can mark this a fix; set it to the PR title to check what CI checks"
  fi
  # grep reads its whole input (no -q), so pipefail never sees a broken pipe.
  is_fix=false
  if printf '%s\n' "${PREPUSH_TITLE:-}" | grep -iE '^(fix|hotfix|bugfix)(\(|:| )' >/dev/null; then
    is_fix=true
  fi
  subjects="$(git log --format=%s "${base}..HEAD")" || fail "git log ${base}..HEAD failed"
  if printf '%s\n' "${subjects}" | grep -iE '^(fix|hotfix|bugfix)(\(|:| )' >/dev/null; then
    is_fix=true
  fi
  changed="$(git -c core.quotePath=false diff --name-status --no-renames "${base}...HEAD")" || fail "git diff ${base}...HEAD failed"
  missing="$(printf '%s\n' "${changed}" | scripts/ci/missing-test-packages.sh | sort | tr '\n' ' ')" || fail "the same-package check failed"
  echo "is_fix=${is_fix}; packages with source changes and no test change: ${missing:-none}"
  if [ "${is_fix}" = true ] && [ -n "${missing}" ]; then
    fail "a fix changes Go source in ${missing}with no *_test.go change in the same package; add a regression test beside the fix"
  fi
fi

step "release and installer checks"
if command -v goreleaser >/dev/null 2>&1; then goreleaser check; else skip "goreleaser check (goreleaser not installed)"; fi
if command -v ruby >/dev/null 2>&1; then ruby scripts/release/update-homebrew-formula_test.rb; else skip "Homebrew formula test (ruby not installed)"; fi
if command -v node >/dev/null 2>&1; then
  node --test workers/heartbeat/src/index.test.js
  node --test npm/bin/install.test.js
else
  skip "node --test suites (node not installed)"
fi

step "GOOS=windows GOARCH=amd64 go vet ./..."
GOOS=windows GOARCH=amd64 go vet ./...

if [ "${PREPUSH_SKIP_TESTS:-}" = 1 ]; then
  skip "race tests and the 80% coverage floor (PREPUSH_SKIP_TESTS=1)"
  skip "fuzz FuzzBuildFilters (PREPUSH_SKIP_TESTS=1)"
  skip "offline guard (PREPUSH_SKIP_TESTS=1)"
else
  step "go test -p=1 -race -timeout=10m ./... with the 80% coverage floor"
  mkdir -p bin
  coverage="bin/prepush-coverage.out"
  go test -p=1 -race -count=1 -timeout=10m -coverprofile "${coverage}" ./...
  total="$(go tool cover -func="${coverage}" | awk '/^total:/ {print substr($3, 1, length($3)-1)}')" || fail "go tool cover failed"
  echo "total coverage: ${total}%"
  if [ -z "${total}" ] || awk -v c="${total}" 'BEGIN { exit !(c < 80) }'; then
    fail "coverage ${total:-unparsed}% is below CI's 80% threshold"
  fi

  step "fuzz FuzzBuildFilters for 60s"
  go test ./internal/flights/ -run '^$' -fuzz=FuzzBuildFilters -fuzztime=60s

  step "offline guard"
  if command -v strace >/dev/null 2>&1; then
    go test -count=1 ./scripts/ci/offline-guard/
    go run ./scripts/ci/offline-guard
  else
    skip "offline guard (strace not installed; Linux only)"
  fi
fi

if [ -n "${label_skip}" ]; then
  printf '\nprepush: the regression-test gate was skipped (PREPUSH_SKIP_REGRESSION=1); CI skips it only if the PR carries the skip-regression-test label.\n'
fi
if [ -n "${skipped}" ]; then
  printf '\nprepush: every gate that ran passed, but these did NOT run here; CI still runs them:\n%s' "${skipped}"
elif [ -n "${label_skip}" ]; then
  printf '\nprepush: every other gate passed.\n'
else
  printf '\nprepush: every gate passed.\n'
fi
