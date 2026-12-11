package telemetry

import (
	_ "embed" // capabilities.json
	"encoding/json"
)

// capabilitiesJSON is the one approved capability list: every usage sender
// checks against it, the reference receiver (cmd/trvl-telemetry) reads it
// through UsageCapabilities, and the Worker (workers/heartbeat) imports the
// file itself.
//
//go:embed capabilities.json
var capabilitiesJSON []byte

// usageCapabilityList is capabilitiesJSON parsed once; nil if it does not
// parse, in which case no sender uploads anything.
var usageCapabilityList = func() []string {
	var names []string
	if err := json.Unmarshal(capabilitiesJSON, &names); err != nil {
		return nil
	}
	return names
}()

// UsageCapabilities returns the approved capability names, "other" included.
func UsageCapabilities() []string {
	return append([]string(nil), usageCapabilityList...)
}

// usageCapabilitySet is the approved list as a set, "other" always included.
func usageCapabilitySet() map[string]bool {
	set := map[string]bool{"other": true}
	for _, name := range usageCapabilityList {
		set[name] = true
	}
	return set
}
