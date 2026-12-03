#!/usr/bin/env bash
# Prints each Go package directory whose non-test source changed with no
# *_test.go added or modified in the same directory, one per line.
#
# Input on stdin: `git -c core.quotePath=false diff --name-status --no-renames`
# lines (STATUS<TAB>PATH). A deleted test is not coverage. Directory names are
# compared as literal strings, never as patterns, so internal/a.b cannot match
# internal/axb. Go files under docs/ and .github/ are not package source. One
# path per line: a path holding a newline or a tab would be misread, and no Go
# package directory can hold either.
#
# Shared by scripts/ci/prepush.sh and the regression-test-gate workflow so the
# local check and the CI gate apply one rule.
set -euo pipefail

awk -F '\t' '
{
	status = $1; f = $2
	if (f !~ /\.go$/) next
	d = f
	if (sub(/\/[^\/]*$/, "", d) == 0) d = "."
	if (f ~ /_test\.go$/) {
		if (status != "D") tested[d] = 1
		next
	}
	if (f ~ /^(docs|\.github)\//) next
	src[d] = 1
}
END { for (d in src) if (!(d in tested)) print d }
' | while IFS= read -r d; do
	# A directory with no Go file left is a removed or moved package: its
	# tests went with it, so there is nothing left here to cover. Run from the
	# repository root of the checked-out head. The quoted directory is never a
	# pattern; only the *.go part expands.
	shopt -s nullglob
	gofiles=("$d"/*.go)
	if [ "${#gofiles[@]}" -gt 0 ]; then printf '%s\n' "$d"; fi
done
