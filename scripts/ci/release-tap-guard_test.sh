#!/usr/bin/env bash
# Fixtures for release-tap-guard.sh: the good file passes, every bad file
# fails for its own reason (MIK-11337).
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

guard=scripts/ci/release-tap-guard.sh
dir=scripts/ci/testdata/release-tap-guard
rc=0

if ! bash "$guard" "$dir/good.yml" >/dev/null 2>&1; then
  echo "FAIL: good.yml should pass" >&2
  rc=1
fi

for bad in "$dir"/bad-*.yml; do
  if bash "$guard" "$bad" >/dev/null 2>&1; then
    echo "FAIL: $bad should be rejected" >&2
    rc=1
  fi
done

exit "$rc"
