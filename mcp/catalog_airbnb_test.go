package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

// The Airbnb catalog entry must describe the shipped definition: a plain page
// fetch with no key, off until the user enables it.
func TestAirbnbCatalogEntryMatchesShippedDefinition(t *testing.T) {
	var entry *providerSuggestion
	for i := range availableProviders {
		if availableProviders[i].ID == "airbnb" {
			entry = &availableProviders[i]
		}
	}
	if entry == nil {
		t.Fatal("airbnb missing from catalog")
	}
	if entry.AuthPattern != "none" {
		t.Errorf("auth_pattern = %q, want none", entry.AuthPattern)
	}
	skeleton, _ := json.Marshal(entry.ConfigSkeleton)
	for _, bad := range []string{"api_key", "graphql", "GraphQL", "preflight"} {
		if strings.Contains(string(skeleton), bad) {
			t.Errorf("skeleton mentions %q: %s", bad, skeleton)
		}
	}
	if !strings.Contains(entry.AuthHint, "trvl providers enable airbnb") {
		t.Errorf("auth_hint lacks the opt-in command: %q", entry.AuthHint)
	}
	if !strings.Contains(entry.AuthHint, "robots.txt") {
		t.Errorf("auth_hint must say why it is off by default: %q", entry.AuthHint)
	}
}
