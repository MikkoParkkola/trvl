#!/usr/bin/env bash
# Collect the 50-output eval set (MIK-11044), then score it:
#   internal/outputeval/testdata/collect.sh <trvl binary> <output dir>
#   TRVL_EVAL_DIR=<output dir> go test -run TestOutputEvalDir ./internal/outputeval/
# queries.tsv is "<id><TAB><trvl arguments>". The first word of the arguments is
# the command kind. Each run writes <id>.json (stdout) and one index.tsv row:
# id, exit code, seconds, command.
set -u
bin="$1"
out="$2"
here="$(cd "$(dirname "$0")" && pwd)"
mkdir -p "$out"
: > "$out/index.tsv"
while IFS="$(printf '\t')" read -r id args; do
	[ -z "$id" ] && continue
	start=$(date +%s)
	# shellcheck disable=SC2086
	"$bin" $args --format json > "$out/$id.json" 2> "$out/$id.err"
	code=$?
	end=$(date +%s)
	printf '%s\t%s\t%s\t%s\n' "$id" "$code" "$((end - start))" "$args" >> "$out/index.tsv"
	# A pause keeps a long run under the sources' rate limits (Google Hotels
	# refuses a burst); the 2026-12-13 baseline used 20.
	sleep "${EVAL_PAUSE:-0}"
done < "$here/queries.tsv"
