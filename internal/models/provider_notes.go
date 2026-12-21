package models

import "strings"

// FixHintFilterUnsupported marks a stated limitation (MIK-11488): a requested
// filter was not applied by this source (Google Flights' results page has no
// field for it). The FixHint names the filters.
const FixHintFilterUnsupported = "FILTER_UNSUPPORTED"

// FixHintFilterAppliedLocally marks the other stated limitation: a requested
// filter the source could not apply was applied by trvl to that source's
// rows only, so matches outside them were not seen. Used when no filter was
// left unapplied (FILTER_UNSUPPORTED then wins, its FixHint naming both).
const FixHintFilterAppliedLocally = "FILTER_APPLIED_LOCALLY"

// FixHintRowsLeftOut marks a source whose rows the result does not all show:
// the FixHint says how many were left out and by which rule.
const FixHintRowsLeftOut = "ROWS_LEFT_OUT"

// ProviderNoteLines lists the providers that answered but could not honour
// part of the search: a stated limitation, printed whatever the provider's
// status, never left only in JSON. "" when there is none.
func ProviderNoteLines(statuses []ProviderStatus) string {
	var lines []string
	for _, st := range statuses {
		if st.FixHintCode != FixHintFilterUnsupported && st.FixHintCode != FixHintFilterAppliedLocally && st.FixHintCode != FixHintRowsLeftOut {
			continue
		}
		name := st.Name
		if name == "" {
			name = st.ID
		}
		lines = append(lines, "- "+name+": "+st.FixHint)
	}
	if len(lines) == 0 {
		return ""
	}
	return "Not covered by this search:\n" + strings.Join(lines, "\n")
}
