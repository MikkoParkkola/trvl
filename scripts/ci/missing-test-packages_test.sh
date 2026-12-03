#!/usr/bin/env bash
# Fixture test for missing-test-packages.sh, the same-package rule shared by
# scripts/ci/prepush.sh and the regression-test-gate workflow. Directory names
# must compare as literal strings: as a regex, internal/a.b also matches
# internal/axb, and a fix could pass on a test in a different package. A
# deleted test must not count as one.
set -euo pipefail

helper="$(cd "$(dirname "$0")" && pwd)/missing-test-packages.sh"
fail=0

# The helper drops directories with no Go file left (a removed or moved
# package), so the fixtures run in a scratch tree where the surviving packages
# exist and internal/gone does not.
tree="$(mktemp -d)"
trap 'rm -rf "$tree"' EXIT
for d in internal/a internal/a.b "internal/my pkg" internal/b "internal/br[ak]"; do
	mkdir -p "$tree/$d" && : >"$tree/$d/x.go"
done
: >"$tree/main.go"
cd "$tree"

# expect NAME WANT LINE... ; each LINE is "STATUS PATH" as git --name-status
# prints it (the space here becomes the tab).
expect() {
	local name="$1" want="$2" got
	shift 2
	got="$( (for l in "$@"; do printf '%s\t%s\n' "${l%% *}" "${l#* }"; done) | bash "$helper" | sort | tr '\n' '|')"
	if [ "$got" = "$want" ]; then
		echo "ok: $name"
	else
		echo "FAIL: $name — want '${want}', got '${got}'" >&2
		fail=1
	fi
}

expect "a test beside the source clears the package" "" \
	"M internal/a/x.go" "M internal/a/x_test.go"
expect "an added test clears the package" "" \
	"M internal/a/x.go" "A internal/a/new_test.go"
expect "a deleted test is not coverage" "internal/a|" \
	"M internal/a/x.go" "D internal/a/x_test.go"
expect "a deleted source file still needs a test" "internal/a|" \
	"D internal/a/x.go"
expect "a test in another package does not count" "internal/a|" \
	"M internal/a/x.go" "M cmd/trvl/y_test.go"
expect "a dot in a directory name is not a pattern" "internal/a.b|" \
	"M internal/a.b/x.go" "M internal/axb/x_test.go"
expect "a space in a directory name is one package" "internal/my pkg|" \
	"M internal/my pkg/x.go" "M internal/my/x_test.go"
expect "a root-package source change" ".|" \
	"M main.go" "M README.md"
expect "docs and .github Go files are not package source" "" \
	"M docs/gen.go" "A .github/scripts/tool.go"
expect "non-Go changes are ignored" "" \
	"M README.md" "M Makefile"
expect "every untested package is listed once" "internal/a|internal/b|" \
	"M internal/a/x.go" "A internal/a/y.go" "M internal/b/z.go"
expect "a package moved whole, tests and all, needs nothing in its old place" "" \
	"D internal/gone/x.go" "D internal/gone/x_test.go" "A internal/b/x.go" "A internal/b/x_test.go"
expect "a deleted file in a surviving package still needs a test" "internal/b|" \
	"D internal/b/old.go"
expect "a glob character in a directory name is not a pattern" "internal/br[ak]|" \
	"M internal/br[ak]/x.go"
expect "no changes" ""

exit "$fail"
