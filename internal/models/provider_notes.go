package models

// ProviderNoteLines lists the providers that answered but could not honour
// part of the search (MIK-11488): a stated limitation, printed whatever the
// provider's status, never left only in JSON.
func ProviderNoteLines(statuses []ProviderStatus) string {
	return "" // RED PROOF ONLY: replaced in the next commit
}
