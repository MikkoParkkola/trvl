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

// usageApproved is the approved list as a set, built once; "other" is always
// in it. It is never written after init.
var usageApproved = func() map[string]bool {
	set := map[string]bool{"other": true}
	for _, name := range usageCapabilityList {
		set[name] = true
	}
	return set
}()

// ApprovedCapability reports whether name is on the approved list: the one
// membership check the senders and the reference receiver share.
func ApprovedCapability(name string) bool {
	return usageApproved[name]
}

// usageCapabilitySet is the shared approved set, for a recorder's config.
func usageCapabilitySet() map[string]bool {
	return usageApproved
}
