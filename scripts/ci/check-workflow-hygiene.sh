#!/usr/bin/env bash
# Guard GitHub Actions supply-chain hygiene. Keep this small and dependency-free
# so it can run early in CI before heavier Go and security jobs.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

fail=0

check() {
  local message=$1
  shift
  if "$@"; then
    printf 'ok: %s\n' "$message"
  else
    printf 'error: %s\n' "$message" >&2
    fail=1
  fi
}

all_workflow_uses_are_sha_pinned() {
  local bad=0 line file line_no text ref
  while IFS= read -r line; do
    file=${line%%:*}
    text=${line#*:}
    line_no=${text%%:*}
    text=${text#*:}
    ref="$(printf '%s\n' "$text" | sed -E 's/^[[:space:]]*uses:[[:space:]]*([^[:space:]#]+).*/\1/')"
    if [[ ! $ref =~ @[0-9a-f]{40}$ ]]; then
      printf '%s:%s: %s\n' "$file" "$line_no" "$ref" >&2
      bad=1
    fi
  done < <(grep -RInE '^[[:space:]]*uses:[[:space:]]*' .github/workflows/*.yml .github/workflows/*.yaml 2>/dev/null || true)

  [ "$bad" -eq 0 ]
}

all_setup_node_jobs_use_node24() {
  local bad=0 line file line_no text version
  while IFS= read -r line; do
    file=${line%%:*}
    text=${line#*:}
    line_no=${text%%:*}
    text=${text#*:}
    version="$(printf '%s\n' "$text" | sed -E 's/^[[:space:]]*node-version:[[:space:]]*["'\'']?([^"'\''[:space:]]+)["'\'']?.*/\1/')"
    if [ "$version" != "24" ]; then
      printf '%s:%s: node-version %s\n' "$file" "$line_no" "$version" >&2
      bad=1
    fi
  done < <(grep -RInE '^[[:space:]]*node-version:' .github/workflows/*.yml .github/workflows/*.yaml 2>/dev/null || true)

  [ "$bad" -eq 0 ]
}

no_unpinned_gitnexus_cli_calls() {
  ! grep -RInE 'npx --yes gitnexus([[:space:]]|$)' \
    .github/workflows scripts/gitnexus
}

gitnexus_version_is_pinned_consistently() {
  local workflow_version script_default
  workflow_version="$(sed -nE 's/^  GITNEXUS_VERSION:[[:space:]]*"([^"]+)".*/\1/p' .github/workflows/gitnexus-index.yml)"
  script_default="$(sed -nE 's/.*GITNEXUS_VERSION:-([^}]+)}.*/\1/p' scripts/gitnexus/refresh.sh)"

  [ -n "$workflow_version" ] &&
    [ "$workflow_version" = "$script_default" ] &&
    grep -q "gitnexus@\$GITNEXUS_VERSION" .github/workflows/gitnexus-index.yml &&
    grep -q 'gitnexus@\$gitnexus_version' scripts/gitnexus/refresh.sh
}

gitnexus_docs_use_sha_pinned_cache_example() {
  ! grep -q 'actions/cache@v4' scripts/gitnexus/README.md &&
    grep -q 'actions/cache@[0-9a-f]\{40\}' scripts/gitnexus/README.md
}

release_goreleaser_action_uses_node24_pin() {
  ! grep -qF 'goreleaser/goreleaser-action@e435ccd777264be153ace6237001ef4d979d3a7a' .github/workflows/release.yml &&
    [ "$(grep -cF 'goreleaser/goreleaser-action@a4f02ab5355a589de60d917a659ce617ed19b3de # v7.3.0' .github/workflows/release.yml)" -eq 1 ] &&
    grep -qF 'install-only: true' .github/workflows/release.yml &&
    grep -qF 'run: goreleaser check' .github/workflows/release.yml &&
    grep -qF 'run: goreleaser build --single-target --snapshot --clean' .github/workflows/release.yml &&
    [ "$(grep -cF 'run: goreleaser release --clean --skip=docker --skip=homebrew' .github/workflows/release.yml)" -eq 1 ]
}

release_docker_job_has_timeout() {
  awk '
    /^  docker:/ { in_job=1; next }
    in_job && /^  [a-zA-Z0-9_-]+:/ { exit }
    in_job && /^[[:space:]]+timeout-minutes:[[:space:]]*[0-9]+/ { found=1 }
    END { exit found ? 0 : 1 }
  ' .github/workflows/release.yml
}

release_docker_builds_emit_plain_progress() {
  [ "$(grep -c -- '--progress=plain' .github/workflows/release.yml)" -ge 2 ]
}

release_docker_trivy_blocks_before_push() {
  local trivy_line push_line
  trivy_line="$(grep -nF 'name: Trivy image scan (block push on fixable HIGH/CRITICAL CVEs)' .github/workflows/release.yml | cut -d: -f1)"
  push_line="$(grep -nF 'name: Build and push multi-arch image' .github/workflows/release.yml | cut -d: -f1)"

  [ -n "$trivy_line" ] &&
    [ -n "$push_line" ] &&
    [ "$trivy_line" -lt "$push_line" ] &&
    grep -qF 'exit-code: "1"' .github/workflows/release.yml &&
    grep -qF 'severity: HIGH,CRITICAL' .github/workflows/release.yml &&
    grep -qF 'ignore-unfixed: true' .github/workflows/release.yml
}

release_homebrew_stays_formula_only_until_notarized() {
  ! grep -q '^brews:' .goreleaser.yaml &&
    ! grep -q '^homebrew_casks:' .goreleaser.yaml &&
    ! grep -q 'homebrew_casks' .github/workflows/release.yml &&
    grep -qF 'scripts/release/update-homebrew-formula.rb' .github/workflows/release.yml &&
    grep -qF 'homebrew-tap/Formula/trvl.rb' .github/workflows/release.yml &&
    grep -qF 'git -C homebrew-tap push origin HEAD:main' .github/workflows/release.yml &&
    grep -q 'Formula-only until Developer ID notarization is proven in release CI' docs/DISTRIBUTION.md
}

# The trufflehog action runs `docker run IMAGE:VERSION` with VERSION defaulting
# to "latest", so pinning the action's commit does not pin the scanner (#755).
# The image release must also match the action's release comment, so a
# Dependabot bump of the action cannot leave the scanner behind unnoticed.
secret_scan_image_is_digest_pinned() {
  # Only the trufflehog step's own lines count: from its `uses:` to the next step.
  local step action image
  # Exactly one trufflehog reference in the file, so step-shaped text inside
  # some other block (a run: script, a comment) cannot stand in for the real
  # step: a second match fails the check instead of being picked.
  [ "$(grep -c 'trufflesecurity/trufflehog@' .github/workflows/ci.yaml)" = 1 ] || return 1
  step="$(awk '/^ *- uses: trufflesecurity\/trufflehog@/ { on = 1; print; next } on && /^ *- / { exit } on { print }' .github/workflows/ci.yaml)"
  action="$(printf '%s\n' "${step}" | sed -n 's/^ *- uses: trufflesecurity\/trufflehog@[0-9a-f]\{40\} # v\([0-9.]*\)$/\1/p')"
  # Only a direct key of the step's own `with:` (at the step's key indent, not
  # text inside a block scalar or a nested map) sets the image; a `version:`
  # under `env:` or deeper is ignored by the action.
  image="$(printf '%s\n' "${step}" | awk '
    NR == 1 { match($0, /^ *- /); keyindent = RLENGTH; next }
    match($0, /^ */) { indent = RLENGTH }
    indent == keyindent && /^ *with:[[:space:]]*$/ { inwith = 1; next }
    inwith && $0 !~ /^ *(#.*)?$/ && indent <= keyindent { inwith = 0 }
    inwith && indent == keyindent + 2 { print }
  ' | sed -n 's/^ *version: "\{0,1\}\([0-9][0-9.]*\)@sha256:[0-9a-f]\{64\}"\{0,1\}$/\1/p')"
  [ -n "${action}" ] && [ "${action}" = "${image}" ]
}

# A missing HOMEBREW_TAP_TOKEN must fail the release run on the main repository
# (MIK-11337) instead of skipping the tap update and leaving the tap behind the
# release. Forks without the secret keep skipping, so the four tap steps keep
# their token gate and only the main repository gets the failing step.
release_fails_loudly_without_homebrew_tap_token() {
  local wf=.github/workflows/release.yml step require_line checkout_line
  [ "$(grep -cF -- '- name: Require HOMEBREW_TAP_TOKEN' "$wf")" = 1 ] || return 1
  require_line="$(grep -nF -- '- name: Require HOMEBREW_TAP_TOKEN' "$wf" | cut -d: -f1)"
  checkout_line="$(grep -nF -- '- name: Checkout Homebrew tap' "$wf" | cut -d: -f1)"
  # The check runs before the tap is touched.
  [ -n "$checkout_line" ] && [ "$require_line" -lt "$checkout_line" ] || return 1
  # Only the step's own lines: from its name to the next step.
  step="$(awk '/^ *- name: Require HOMEBREW_TAP_TOKEN/ { on = 1; print; next } on && /^ *- / { exit } on { print }' "$wf")"
  printf '%s\n' "$step" | grep -qF "github.repository == 'MikkoParkkola/trvl'" &&
    printf '%s\n' "$step" | grep -qF "env.HAS_HOMEBREW_TAP_TOKEN != 'true'" &&
    printf '%s\n' "$step" | grep -qF '::error' &&
    printf '%s\n' "$step" | grep -qF 'HOMEBREW_TAP_TOKEN is missing' &&
    printf '%s\n' "$step" | grep -qF 'exit 1' &&
    # The fork-only skip stays: each of the four tap steps keeps its gate.
    [ "$(grep -cF "if: env.HAS_HOMEBREW_TAP_TOKEN == 'true'" "$wf")" = 4 ]
}

check "workflow action uses refs are pinned to commit SHAs" all_workflow_uses_are_sha_pinned
check "setup-node jobs use Node 24" all_setup_node_jobs_use_node24
check "Wizz sentinel safely recovers orphaned automation branches" scripts/ci/push-wizzair-version-branch_test.sh
check "Wizz sentinel version extraction matches the runtime reader" scripts/ci/wizzair-config-version_test.sh
check "the same-package regression-test rule reads paths literally" scripts/ci/missing-test-packages_test.sh
check "the secret scan runs a digest-pinned trufflehog image" secret_scan_image_is_digest_pinned
check "GitNexus CLI calls include an explicit npm package version" no_unpinned_gitnexus_cli_calls
check "GitNexus CI and local refresh use the same pinned CLI version" gitnexus_version_is_pinned_consistently
check "GitNexus cached-index docs use a SHA-pinned cache action example" gitnexus_docs_use_sha_pinned_cache_example
check "release GoReleaser action uses the reviewed Node 24 pin" release_goreleaser_action_uses_node24_pin
check "release Docker job has an explicit timeout" release_docker_job_has_timeout
check "release Docker buildx commands emit plain progress logs" release_docker_builds_emit_plain_progress
check "release Docker push remains behind the Trivy HIGH/CRITICAL gate" release_docker_trivy_blocks_before_push
check "release Homebrew distribution stays Formula-only until notarized casks are proven" release_homebrew_stays_formula_only_until_notarized
check "release fails loudly when the Homebrew tap token is missing on the main repository" release_fails_loudly_without_homebrew_tap_token

exit "$fail"
