#!/usr/bin/env bash
# Tests for gosec-gate.sh. Fixture-driven: no gosec run required, so this is
# safe to run before the scan and on any machine.
#
# Run: .github/scripts/gosec-gate_test.sh
set -uo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
gate="$here/gosec-gate.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

failures=0
LAST_OUTPUT=""

# The release baseline is empty: every HIGH or MEDIUM must fail.
cat >"$tmp/baseline.json" <<'JSON'
{
  "entries": []
}
JSON

report() {
  # report <outfile> <json-array-of-issues> [<golang-errors-object>] [<files>]
  local errs=${3:-} files=${4:-12}
  [ -n "$errs" ] || errs='{}'
  printf '{"Issues": %s, "Golang errors": %s, "Stats": {"files": %s, "found": 0}}\n' \
    "$2" "$errs" "$files" >"$1"
}

issue() {
  # issue <rule> <severity> <file>
  printf '{"rule_id":"%s","severity":"%s","confidence":"HIGH","file":"%s","line":"1","details":"x","code":"x"}' \
    "$1" "$2" "$3"
}

expect() {
  # expect <name> <want-exit> <report-file> [<baseline-file>]
  local name=$1 want=$2 rep=$3 base=${4:-$tmp/baseline.json} out got
  out="$(GOSEC_REPO_ROOT=/repo GOSEC_BASELINE="$base" "$gate" "$rep" 2>&1)"
  got=$?
  if [ "$got" -ne "$want" ]; then
    printf 'FAIL %s: want exit %s, got %s\n%s\n' "$name" "$want" "$got" "$out" >&2
    failures=$((failures + 1))
    return
  fi
  printf 'ok   %s (exit %s)\n' "$name" "$got"
  LAST_OUTPUT="$out"
}

# 1. No HIGH or MEDIUM: pass.
report "$tmp/match.json" "[$(issue G104 LOW /repo/internal/example.go)]"
expect "LOW alone passes" 0 "$tmp/match.json"

# 2. A HIGH in a (rule, file) pair the baseline has never seen: fail.
#    This is the assertion the whole gate exists for.
report "$tmp/newpair.json" "[$(issue G404 HIGH /repo/internal/newthing/rng.go)]"
expect "unbaselined HIGH fails the build" 1 "$tmp/newpair.json"
case "$LAST_OUTPUT" in
  *"G404 internal/newthing/rng.go"*) ;;
  *) echo "FAIL: failure message does not name the offending rule and file" >&2
     failures=$((failures + 1)) ;;
esac

# 3. Multiple HIGH findings in the same rule/file pair still fail.
report "$tmp/extra.json" "[$(issue G704 HIGH /repo/internal/providers/auth.go),$(issue G704 HIGH /repo/internal/providers/auth.go)]"
expect "multiple HIGH findings fail the build" 1 "$tmp/extra.json"

# 4. Any MEDIUM now gates; LOW remains informational.
report "$tmp/medium.json" "[$(issue G304 MEDIUM /repo/internal/newthing/read.go),$(issue G306 LOW /repo/internal/newthing/write.go)]"
expect "MEDIUM fails the build" 1 "$tmp/medium.json"

# 5. A clean report passes with the empty baseline.
report "$tmp/fixed.json" "[]"
expect "clean report passes" 0 "$tmp/fixed.json"
case "$LAST_OUTPUT" in
  *"zero HIGH and zero MEDIUM"*) ;;
  *) echo "FAIL: clean result did not state the zero-finding contract" >&2
     failures=$((failures + 1)) ;;
esac

# 6. The active baseline may not suppress a finding, even with a real reason.
cat >"$tmp/reasoned.json" <<'JSON'
{
  "entries": [
    {"rule": "G704", "file": "internal/providers/auth.go", "count": 1, "status": "accepted", "reason": "This reason is deliberately long enough to pass the reason-quality check."}
  ]
}
JSON
expect "active baseline entry fails the build" 1 "$tmp/match.json" "$tmp/reasoned.json"
case "$LAST_OUTPUT" in
  *"active gosec baseline must remain empty"*) ;;
  *) echo "FAIL: active-baseline failure did not state the zero-baseline contract" >&2
     failures=$((failures + 1)) ;;
esac

# 7. A suppression with no written reason is independently a failure.
cat >"$tmp/noreason.json" <<'JSON'
{
  "entries": [
    {"rule": "G704", "file": "internal/providers/auth.go", "count": 1, "status": "accepted", "reason": "ok"}
  ]
}
JSON
expect "suppression without a reason fails the build" 1 "$tmp/match.json" "$tmp/noreason.json"

# 8. A missing report is an operator error, not a silent pass.
expect "missing report file exits 2" 2 "$tmp/does-not-exist.json"

# 9. gosec could not compile a package, so it reported no findings for it. The
#    finding set is smaller than reality and the gate must not read that as
#    clean. Observed for real on this repo: an unused import in
#    internal/flights made two G115 findings disappear.
report "$tmp/broken.json" "[]" \
  '{"/repo/internal/flights/x.go": [{"line": 30, "column": 2, "error": "imported and not used"}]}'
expect "incomplete scan fails the build" 1 "$tmp/broken.json"
case "$LAST_OUTPUT" in
  *"internal/flights/x.go"*) ;;
  *) echo "FAIL: incomplete-scan message does not name the uncompilable file" >&2
     failures=$((failures + 1)) ;;
esac

# 10. The report was produced under a different root, so relpath cannot strip
#     the prefix and every path stays absolute. It must name the real cause.
report "$tmp/otherroot.json" "[$(issue G704 HIGH /elsewhere/internal/providers/auth.go)]"
expect "unresolved paths report the root mismatch" 2 "$tmp/otherroot.json"
case "$LAST_OUTPUT" in
  *"did not resolve relative to"*) ;;
  *) echo "FAIL: root mismatch was not diagnosed as such" >&2
     failures=$((failures + 1)) ;;
esac

# 11. A report that scanned no files cannot clear the gate, even with no
#     findings and no errors (#895).
report "$tmp/nofiles.json" "[]" "" 0
expect "a scan of zero files fails the build" 1 "$tmp/nofiles.json"
printf '{"Issues": [], "Golang errors": {}, "Stats": {"found": 0}}\n' >"$tmp/nostats.json"
expect "a report without a file count fails the build" 1 "$tmp/nostats.json"

# 12. gosec exits 0 while every package failed to type-check (#895: Go 1.27
#     export data that gosec's loader could not read). The runner must keep
#     gosec's own report so the gate sees the errors. A stub stands in for
#     gosec: it writes such a report and exits 0.
cat >"$tmp/fake-gosec" <<'STUB'
#!/usr/bin/env bash
while [ "$#" -gt 0 ]; do [ "$1" = "-out" ] && out=$2; shift; done
printf '{"Issues":[],"Golang errors":{"/repo/internal/a/x.go":[{"line":1,"column":1,"error":"could not import context (export data version 5 is greater than maximum supported version 4)"}]},"Stats":{"files":363,"found":0}}\n' >"$out"
exit 0
STUB
chmod +x "$tmp/fake-gosec"
(cd "$tmp" && GOSEC="$tmp/fake-gosec" "$here/gosec-run.sh" "$tmp/run" linux >/dev/null)
expect "gosec exit 0 with type errors fails the build" 1 "$tmp/run/gosec-report.linux.json"
# Failing is not enough: a runner that swapped in an empty report would also
# fail, on the zero-file check. The failure must come from gosec's own report.
case "$LAST_OUTPUT" in
  *"could not compile"*"internal/a/x.go"*) ;;
  *) echo "FAIL: the runner did not keep gosec's own report (type errors not seen)" >&2
     failures=$((failures + 1)) ;;
esac

# 13. gosec writes no report at all: the runner's sentinel fails the gate.
printf '#!/usr/bin/env bash\nexit 0\n' >"$tmp/silent-gosec"
chmod +x "$tmp/silent-gosec"
(cd "$tmp" && GOSEC="$tmp/silent-gosec" "$here/gosec-run.sh" "$tmp/silent" linux >/dev/null)
expect "gosec that writes nothing fails the build" 1 "$tmp/silent/gosec-report.linux.json"

if [ "$failures" -ne 0 ]; then
  printf '\n%s gosec-gate test(s) failed\n' "$failures" >&2
  exit 1
fi
echo
echo "all gosec-gate tests passed"
