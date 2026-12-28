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

// nowifiTechniquesJSON is nowifi's generated technique list
// (nowifi repo, `go run ./cmd/genusage`), re-committed here when nowifi adds
// techniques. The worker imports the same file.
//
//go:embed nowifi-techniques.json
var nowifiTechniquesJSON []byte

// usageProjects maps every project that may report usage to its approved
// capability set, built once: trvl gets the shared list ("other" included),
// nowifi gets exactly its generated technique names. A project missing from
// the map may not report usage at all.
var usageProjects = func() map[string]map[string]bool {
	sets := map[string]map[string]bool{"trvl": usageApproved}
	var names []string
	if err := json.Unmarshal(nowifiTechniquesJSON, &names); err == nil {
		set := make(map[string]bool, len(names))
		for _, name := range names {
			set[name] = true
		}
		sets["nowifi"] = set
	}
	return sets
}()

// ProjectCapabilities returns the approved capability set for project and
// whether project may report usage. The reference receiver
// (cmd/trvl-telemetry) validates each report against its own project's set,
// exactly like the worker's PROJECT_CAPABILITIES.
func ProjectCapabilities(project string) (map[string]bool, bool) {
	set, ok := usageProjects[project]
	return set, ok
}

// anyApproved is the union of every project's approved set, built once; it is
// never written after init.
var anyApproved = func() map[string]bool {
	set := map[string]bool{}
	for _, projectSet := range usageProjects {
		for name := range projectSet {
			set[name] = true
		}
	}
	return set
}()

// AnyProjectCapability reports whether name is approved for at least one
// project that may report usage. The readout parses rows the receivers
// already accepted, which can belong to any project, so it validates against
// the union rather than one project's set.
func AnyProjectCapability(name string) bool {
	return anyApproved[name]
}

// ApprovedCapability reports whether name is on the approved list: the one
// membership check the senders and the reference receiver share.
func ApprovedCapability(name string) bool {
	return usageApproved[name]
}

// usageCapabilitySet is the shared approved set, for a recorder's config.
func usageCapabilitySet() map[string]bool {
	return usageApproved
}
