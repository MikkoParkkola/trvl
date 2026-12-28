package telemetry

import (
	"encoding/json"
	"testing"
)

// TestProjectCapabilitiesPerProject locks the per-project gate: trvl reports
// the shared approved list ("other" included), nowifi reports exactly its
// generated technique list, and no other project may report usage at all.
func TestProjectCapabilitiesPerProject(t *testing.T) {
	trvl, ok := ProjectCapabilities("trvl")
	if !ok {
		t.Fatal("trvl may not report usage")
	}
	if !trvl["other"] || !trvl["search_flights"] {
		t.Fatal("trvl does not approve the shared capability list")
	}

	nowifi, ok := ProjectCapabilities("nowifi")
	if !ok {
		t.Fatal("nowifi may not report usage")
	}
	var want []string
	if err := json.Unmarshal(nowifiTechniquesJSON, &want); err != nil || len(want) == 0 {
		t.Fatalf("nowifi-techniques.json does not parse: %v", err)
	}
	if len(nowifi) != len(want) {
		t.Fatalf("nowifi set has %d names, want exactly the %d generated techniques", len(nowifi), len(want))
	}
	for _, name := range want {
		if !nowifi[name] {
			t.Fatalf("nowifi does not approve %q, which its generated list has", name)
		}
	}
	if nowifi["other"] || nowifi["search_flights"] {
		t.Fatal("nowifi approves a shared capability its generated list does not have")
	}

	for _, project := range []string{"", "unknown", "trvl "} {
		if _, ok := ProjectCapabilities(project); ok {
			t.Fatalf("project %q may report usage", project)
		}
	}
}

// TestAnyProjectCapabilityUnion locks the union rule: a name approved for at
// least one reporting project passes, everything else fails.
func TestAnyProjectCapabilityUnion(t *testing.T) {
	if !AnyProjectCapability("other") {
		t.Fatal("the union lacks other")
	}
	if !AnyProjectCapability("ipv6_bypass") {
		t.Fatal("the union lacks a nowifi technique")
	}
	if !AnyProjectCapability("search_flights") {
		t.Fatal("the union lacks a trvl capability")
	}
	if AnyProjectCapability("not_a_tool") {
		t.Fatal("the union approves a name no project lists")
	}
}
