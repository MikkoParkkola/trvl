#!/usr/bin/env bash
# Run gosec once per shipped OS and keep gosec's own JSON report for the gate.
#
# gosec exits non-zero whenever it finds anything, and exits 0 when it finds
# nothing, even if no package type-checked (#895: under Go 1.27 every package
# failed to load and the run still exited 0). So the exit code decides nothing
# here: the report is always kept, and gosec-gate.sh reads its "Golang errors"
# and file count. A sentinel written before each run makes a missing report
# fail the gate instead of passing as clean.
#
# Usage: gosec-run.sh <out-dir> [<target-os>...]   (default: darwin linux windows)
#        GOSEC=path/to/gosec overrides the binary (the self-test uses a stub).
set -euo pipefail

out=${1:?usage: gosec-run.sh <out-dir> [<target-os>...]}
shift
[ "$#" -gt 0 ] || set -- darwin linux windows
gosec=${GOSEC:-gosec}

mkdir -p "$out"
for target_os in "$@"; do
  report="$out/gosec-report.${target_os}.json"
  printf '%s\n' '{"Issues":[],"Golang errors":{"scan-incomplete":[{"error":"gosec produced no report"}]},"Stats":{"found":0}}' > "$report"
  rc=0
  # No -quiet: with it gosec skips writing the report when it finds nothing,
  # which is why the old step faked a clean one. Its per-file progress log
  # goes to a file beside the report instead of the job output.
  GOOS="$target_os" "$gosec" -fmt json -out "$report" -log "$out/gosec.${target_os}.log" ./... || rc=$?
  echo "gosec ${target_os}: exit ${rc}"
  if [ ! -s "$report" ]; then
    printf '%s\n' '{"Issues":[],"Golang errors":{"scan-incomplete":[{"error":"gosec wrote an empty report"}]},"Stats":{"found":0}}' > "$report"
  fi
done
