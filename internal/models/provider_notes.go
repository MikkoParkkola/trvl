package models

import "strings"

// Stated limitations (MIK-11488): a provider that answered but could not
// honour part of the search carries one of these codes with a FixHint that
// says what was not done.
const (
	// FixHintFilterUnsupported: a requested filter was not applied by this
	// source (Google Flights' results page has no field for it).
	FixHintFilterUnsupported = "FILTER_UNSUPPORTED"
	// FixHintNotOnPageRoute: a feature the old Google Flights call had is not
	// available on the results-page route (the native round-trip fare).
	FixHintNotOnPageRoute = "NOT_ON_PAGE_ROUTE"
)

// ProviderNoteLines lists the providers that answered but could not honour
// part of the search: a stated limitation, printed whatever the provider's
// status, never left only in JSON. "" when there is none.
func ProviderNoteLines(statuses []ProviderStatus) string {
	var lines []string
	for _, st := range statuses {
		if st.FixHintCode != FixHintFilterUnsupported && st.FixHintCode != FixHintNotOnPageRoute {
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
