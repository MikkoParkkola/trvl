#!/usr/bin/env bash
# The one definition of a sentinel branch name, sourced by dispatch-sentinel-ci.sh and
# gate-eligibility.sh so the dispatcher and the gate accept exactly the same names.

# is_sentinel_branch NAME: succeeds for auto/wizzair-version-X.Y.Z (a bare branch name,
# not a refs/heads/ path).
is_sentinel_branch() {
  [[ $1 =~ ^auto/wizzair-version-[0-9]+\.[0-9]+\.[0-9]+$ ]]
}
