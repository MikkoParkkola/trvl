#!/usr/bin/env bash
# Fail CI on any gosec HIGH or MEDIUM finding. The committed baseline is empty;
# keeping the baseline mechanism preserves fail-closed path and scan checks.
#
# Placement note: this script belongs next to the other CI guards in
# scripts/ci/. It lives here because the change that introduced it was scoped
# to .github/ only. Move it when that constraint is gone.
#
# Contract:
#   gosec itself runs unfiltered (no -severity, no -exclude). This gate never
#   lowers gosec's threshold. The active baseline is intentionally empty, so
#   every HIGH or MEDIUM finding is a regression.
#
#   fail  -> any HIGH or MEDIUM finding (the baseline permits zero)
#   fail  -> a baseline entry without a real reason
#   note  -> LOW counts, printed and not gated
#
# Usage: gosec-gate.sh <gosec-report.json>
#        GOSEC_BASELINE=path/to/baseline.json gosec-gate.sh <report.json>
set -euo pipefail

report=${1:-}
baseline=${GOSEC_BASELINE:-.github/gosec-baseline.json}

if [ -z "$report" ]; then
  echo "usage: gosec-gate.sh <gosec-report.json>" >&2
  exit 2
fi
for f in "$report" "$baseline"; do
  if [ ! -f "$f" ]; then
    echo "error: file not found: $f" >&2
    exit 2
  fi
done

# gosec emits absolute paths; the baseline stores repo-relative ones. Override
# GOSEC_REPO_ROOT when the report was produced somewhere other than this
# checkout. If the prefix does not match, paths stay absolute and nothing
# matches the baseline, so the gate fails closed rather than passing blind.
root=${GOSEC_REPO_ROOT:-$(git rev-parse --show-toplevel 2>/dev/null || pwd)}

summary="$(
  jq -n \
    --slurpfile rep "$report" \
    --slurpfile base "$baseline" \
    --arg root "${root%/}/" '
    def relpath($r): if startswith($r) then .[($r | length):] else . end;
    def key: .rule + "|" + .file;

    ($rep[0].Issues // []) as $issues
    | ($base[0].entries // []) as $entries
    | ($issues
        | map(select(.severity == "HIGH" or .severity == "MEDIUM")
              | {rule: .rule_id, file: (.file | relpath($root))})
        | group_by(.rule + "|" + .file)
        | map({rule: .[0].rule, file: .[0].file, count: length})) as $actual
    | ($entries | map({rule, file, count}) | INDEX(key)) as $allowed
    | ($actual | INDEX(key)) as $seen
    | {
        regressions: (
          $actual
          | map(. + {allowed: (($allowed[key].count) // 0)})
          | map(select(.count > .allowed))
          | sort_by(.rule, .file)
        ),
        stale: (
          $entries
          | map({rule, file, allowed: .count, actual: (($seen[key].count) // 0)})
          | map(select(.actual < .allowed))
          | sort_by(.rule, .file)
        ),
        unreasoned: (
          $entries
          | map(select(((.reason // "") | gsub("\\s"; "") | length) < 20))
          | map({rule, file})
          | sort_by(.rule, .file)
        ),
        high: ($issues | map(select(.severity == "HIGH")) | length),
        medium: ($issues | map(select(.severity == "MEDIUM")) | length),
        low: ($issues | map(select(.severity == "LOW")) | length),
        compile_errors: (
          ($rep[0]["Golang errors"] // {})
          | to_entries
          | map({file: (.key | relpath($root))})
          | sort_by(.file)
        ),
        unresolved: ($actual | map(select(.file | startswith("/"))) | length),
        files: ($rep[0].Stats.files // 0),
        active_entries: ($entries | length),
        baselined: ($entries | map(.count) | add // 0)
      }
  '
)"

get() { printf '%s' "$summary" | jq -r "$1"; }

printf 'gosec findings: HIGH=%s MEDIUM=%s LOW=%s\n' \
  "$(get .high)" "$(get .medium)" "$(get .low)"
printf 'active HIGH/MEDIUM baseline allowance: %s (must be zero)\n' \
  "$(get .baselined)"
printf 'HIGH and MEDIUM are gated at zero; LOW remains informational.\n'

status=0

if [ "$(get .active_entries)" -ne 0 ]; then
  echo "error: the active gosec baseline must remain empty" >&2
  echo "Fix the finding or use a narrow inline #nosec RULE with a written reason." >&2
  status=1
fi

# The baseline stores repo-relative paths, so a report produced under a
# different root leaves every path absolute, nothing matches, and all
# findings read as brand-new. That looks like a broken gate rather than
# a misconfigured one, so name the real cause instead of printing the list.
# Checked first: nothing below can be trusted while paths are unresolved.
if [ "$(get .unresolved)" -ne 0 ]; then
  echo "error: gosec paths did not resolve relative to $root" >&2
  echo "Set GOSEC_REPO_ROOT to the directory the scan ran in and re-run." >&2
  exit 2
fi

# A package gosec cannot type-check is a package it silently reports zero
# findings for, which would let the gate pass on a shrunken finding set.
# Observed for real: a broken import made two G115 findings vanish and the gate
# went green. Treat an incomplete scan as a failed scan.
if [ "$(get '.compile_errors | length')" -ne 0 ]; then
  echo "error: gosec could not compile some packages, so the scan is incomplete:" >&2
  get '.compile_errors[] | "  \(.file)"' >&2
  echo "Fix the build first; a partial scan cannot clear this gate." >&2
  status=1
fi

# A report that counts no scanned files proves nothing, however clean it looks:
# the old runner replaced gosec's report with an empty one on exit 0, and the
# gate passed while gosec type-checked nothing (#895).
if [ "$(get .files)" -le 0 ]; then
  echo "error: the gosec report counts no scanned files, so nothing was checked" >&2
  status=1
fi

if [ "$(get '.unreasoned | length')" -ne 0 ]; then
  echo "error: baseline entries without a usable reason:" >&2
  get '.unreasoned[] | "  \(.rule) \(.file)"' >&2
  echo "Every suppression must carry a written reason. Add one or delete the entry." >&2
  status=1
fi

if [ "$(get '.stale | length')" -ne 0 ]; then
  echo "notice: baseline is now looser than reality (someone fixed findings):"
  get '.stale[] | "  \(.rule) \(.file): baseline allows \(.allowed), found \(.actual)"'
  echo "Tighten .github/gosec-baseline.json when convenient. Not a failure."
fi

if [ "$(get '.regressions | length')" -ne 0 ]; then
  echo "error: HIGH or MEDIUM gosec findings:" >&2
  get '.regressions[] | "  \(.rule) \(.file): found \(.count), baseline allows \(.allowed)"' >&2
  echo "Fix it, add an inline #nosec with a reason, or add a baseline entry with a reason." >&2
  status=1
fi

if [ "$status" -eq 0 ]; then
  echo "ok: zero HIGH and zero MEDIUM gosec findings"
fi

exit "$status"
