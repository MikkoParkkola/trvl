package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/cars"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/ground"
	"github.com/MikkoParkkola/trvl/internal/hacks"
	"github.com/MikkoParkkola/trvl/internal/hotels"
	"github.com/MikkoParkkola/trvl/internal/trip"
	trvlmcp "github.com/MikkoParkkola/trvl/mcp"
)

// cliCommandCountMarketed is the marketed CLI command count. It excludes
// meta/utility commands (version, providers, help, completion) that are
// not user-facing search or action commands. Update this constant when
// adding new user-facing commands to the CLI.
// See root.go init() for the full list of registered commands.
// The dynamic count from rootCmd.Commands() includes all cobra-registered
// commands, but marketing materials only count functional travel commands.
// Current exclusions: version, providers (both are utility/meta commands).
// Bumped 51 -> 55 with air, sun, bikes, pricetrends (functional travel commands).
// Bumped 55 -> 56 with cars (rental car search; functional travel command).
// Bumped 56 -> 57 with open-jaw (one flight plus one ground leg).
// 57 -> 58 with airports (city or code to airports with coordinates).
const cliCommandCountMarketed = 58

var readmeToolMarkers = []string{
	"travel",
	"search_flights",
	"search_dates",
	"search_accommodations",
	"search_hotels",
	"search_hotels_with_details",
	"hotel_prices",
	"hotel_reviews",
	"hotel_rooms",
	"destination_info",
	"calculate_trip_cost",
	"weekend_getaway",
	"suggest_dates",
	"optimize_multi_city",
	"nearby_places",
	"travel_guide",
	"local_events",
	"search_ground",
	"search_airport_transfers",
	"search_cars",
	"search_restaurants",
	"search_deals",
	"plan_trip",
	"search_route",
	"get_preferences",
	"detect_travel_hacks",
	"detect_accommodation_hacks",
	"search_natural",
	"list_trips",
	"get_trip",
	"create_trip",
	"add_trip_leg",
	"mark_trip_booked",
	"get_weather",
	"get_baggage_rules",
	"find_trip_window",
	"search_lounges",
	"check_visa",
	"calculate_points_value",
	"search_awards",
}

func bundledSkillMarkdownCount(t *testing.T) int {
	t.Helper()

	entries, err := os.ReadDir(filepath.Join("..", "..", ".claude", "skills"))
	if err != nil {
		t.Fatalf("ReadDir(.claude/skills): %v", err)
	}

	count := 0
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".md") {
			count++
		}
	}
	return count
}

func marketedGroundProviderCount() int {
	return ground.MarketedProviderCount()
}

func marketedTransportProviderCount() int {
	seen := make(map[string]struct{})
	for _, provider := range ground.MarketedProviderNames() {
		seen[provider] = struct{}{}
	}
	for _, provider := range trip.MarketedAdditionalProviderNames() {
		seen[provider] = struct{}{}
	}
	for _, provider := range cars.MarketedProviderNames() {
		seen[provider] = struct{}{}
	}
	return len(seen)
}

// keylessProviderCount counts every provider that searches with no API key or
// setup: ground, taxi estimates, and the keyless flight and hotel sources. The
// README badge advertises this number because no keys is the default promise.
func keylessProviderCount() int {
	seen := make(map[string]struct{})
	for _, list := range [][]string{
		ground.MarketedProviderNames(),
		trip.MarketedAdditionalProviderNames(),
		flights.MarketedKeylessProviderNames(),
		hotels.MarketedKeylessProviderNames(),
	} {
		for _, provider := range list {
			seen[provider] = struct{}{}
		}
	}
	return len(seen)
}

func registeredMCPToolCount(t *testing.T) int {
	t.Helper()

	serverValue := reflect.ValueOf(trvlmcp.NewServer())
	if serverValue.Kind() != reflect.Pointer || serverValue.IsNil() {
		t.Fatal("mcp.NewServer should return a non-nil server pointer")
	}

	tools := serverValue.Elem().FieldByName("tools")
	if !tools.IsValid() {
		t.Fatal("mcp.Server should expose an internal tools field")
	}

	return tools.Len()
}

func registeredMCPCompatibilityAliasCount(t *testing.T) int {
	t.Helper()

	serverValue := reflect.ValueOf(trvlmcp.NewServer())
	if serverValue.Kind() != reflect.Pointer || serverValue.IsNil() {
		t.Fatal("mcp.NewServer should return a non-nil server pointer")
	}

	handlers := serverValue.Elem().FieldByName("handlers")
	if !handlers.IsValid() {
		t.Fatal("mcp.Server should expose an internal handlers field")
	}

	// Exclude the primary travel smart router and any non-alias smart
	// capabilities (e.g. plan_journey) — these are reachable via the travel
	// router intent but are NOT in the legacy-compatible-capability set, so they must not
	// inflate the marketed "legacy-compatible capabilities" count.
	nonAliasCapabilities := map[string]bool{
		"travel":           true, // the smart router itself
		"plan_journey":     true, // Leave-By Scheduler capability (MIK-5734 B)
		"plan_natural":     true, // NL travel-planner supertool (innovation #7)
		"arbitrage_report": true, // unified arbitrage aggregator (innovation #8) — new capability, not a legacy alias
		"plan_multimodal":  true, // Multimodal composer capability (innovation #2)
		"coalesce_trip":    true, // unified trip coalescer (innovation #5) — new capability, not a legacy alias
		"travel_nudges":    true, // personal travel-graph nudges — new capability reachable via the smart router, not a legacy alias
		"lookup_airports":  true, // city or code to airports with coordinates — new capability reachable via the smart router, not a legacy alias
	}
	count := 0
	for _, key := range handlers.MapKeys() {
		if !nonAliasCapabilities[key.String()] {
			count++
		}
	}
	return count
}

func TestPublicDocsAdvertiseCurrentCounts(t *testing.T) {
	t.Parallel()

	toolCount := registeredMCPToolCount(t)
	compatAliasCount := registeredMCPCompatibilityAliasCount(t)
	// Use marketed count (excludes version, providers, help, completion).
	// See cliCommandCountMarketed constant for rationale.
	cliCommandCount := cliCommandCountMarketed
	watchSubcommandCount := len(watchCmd().Commands())
	skillCount := bundledSkillMarkdownCount(t)
	groundProviderCount := marketedGroundProviderCount()
	totalProviderCount := marketedTransportProviderCount()

	checks := []struct {
		path      string
		optional  bool
		required  []string
		forbidden []string
	}{
		{
			// README is now the lean 5-minute storefront; the full reference
			// claims moved to docs/ (see the three checks below). README only
			// needs to keep its headline numbers honest.
			path: filepath.Join("..", "..", "README.md"),
			required: []string{
				fmt.Sprintf("https://img.shields.io/badge/keyless%%20providers-%d-brightgreen", keylessProviderCount()),
				fmt.Sprintf("%d legacy-compatible capabilities", compatAliasCount),
			},
			forbidden: []string{
				"https://img.shields.io/badge/providers-16-brightgreen",
				"https://img.shields.io/badge/providers-24-brightgreen",
				"31 travel tools for your AI assistant",
				"62 travel tools for your AI assistant",
				"standalone CLI with 31 commands",
				"31 travel tools available",
				"62 travel tools available",
				"Full v2025-11-25 — 31 tools",
				"Full v2025-11-25 — 62 tools",
				"31 commands (+ 6 watch subcommands)",
				"Full JSON Schema validation for all 31 tool responses",
				"Full JSON Schema validation for all 62 tool responses",
				"29 travel tools for your AI assistant",
				"standalone CLI with 29 commands",
				"29 travel tools available",
				"Full v2025-11-25 — 29 tools",
				"29 commands (+ 6 watch subcommands)",
				"Full JSON Schema validation for all 29 tool responses",
				"The repo includes 4 skill files",
			},
		},
		{
			// MCP surface reference (extracted from README): smart router,
			// legacy-compatible capabilities, output-schema coverage, and the tool table
			// (per-tool marker uniqueness is asserted below for this file).
			path: filepath.Join("..", "..", "docs", "MCP-TOOLS-REFERENCE.md"),
			required: []string{
				fmt.Sprintf("%d legacy-compatible capabilities", compatAliasCount),
				fmt.Sprintf("Full JSON Schema validation for the `travel` smart router and all %d legacy-compatible capability tool responses", compatAliasCount),
			},
		},
		{
			// CLI reference (extracted from README): command count, watch
			// subcommands, and the at-a-glance capability table.
			path: filepath.Join("..", "..", "docs", "CLI.md"),
			required: []string{
				fmt.Sprintf("2026-07-28 and 2025-11-25 — %d smart MCP tool, %d legacy-compatible capabilities", toolCount, compatAliasCount),
				fmt.Sprintf("%d commands (+ %d watch subcommands)", cliCommandCount, watchSubcommandCount),
				fmt.Sprintf("Searches %d providers in parallel:", groundProviderCount),
			},
		},
		{
			// Providers reference (extracted from README): ground transport
			// roster and total transport provider count.
			path: filepath.Join("..", "..", "docs", "PROVIDERS.md"),
			required: []string{
				fmt.Sprintf("trvl searches %d ground transport providers in parallel, covering most of Europe. Airport transfers add taxi estimates and rental cars add optional Skyscanner Car Hire, so trvl exposes %d transport providers overall:", groundProviderCount, totalProviderCount),
			},
		},
		{
			path: filepath.Join("..", "..", "AGENTS.md"),
			required: []string{
				fmt.Sprintf("trvl is installed with %d smart MCP tool, %d legacy-compatible capabilities, and %d bundled Claude skill", toolCount, compatAliasCount, skillCount),
				fmt.Sprintf("| `display_currency` | Price display across the smart router and all %d legacy-compatible capabilities |", compatAliasCount),
				"### search_lounges — Find airport lounges at a given airport",
				"### check_visa — Check visa requirements for a passport→destination pair",
				"### calculate_points_value — Compare points vs cash for a redemption",
			},
			forbidden: []string{
				"trvl is installed with 32 MCP tools and 5 skills",
				"trvl is installed with 32 MCP tools and 4 skills",
				"trvl is installed with 31 MCP tools and 5 skills",
				"trvl is installed with 31 MCP tools and 4 skills",
				"installed with 22 MCP tools and 5 skills",
				"trvl is installed with 62 MCP tools",
				"You now have 22 MCP tools available.",
				"You now have 62 MCP tools available.",
				"| `display_currency` | Price display across all 35 tools |",
			},
		},
		{
			path: filepath.Join("..", "..", "demo.tape"),
			required: []string{
				fmt.Sprintf("# %d smart MCP tool · %d legacy-compatible capabilities · %d CLI commands · %d providers · No API keys", toolCount, compatAliasCount, cliCommandCount, totalProviderCount),
				"scripts/demo/full-demo.sh",
				"scripts/demo/one-prompt-demo.sh",
			},
			forbidden: []string{
				"# 31 MCP tools · 31 CLI commands · 17 providers · No API keys",
				"# 29 MCP tools · 29 CLI commands · 17 providers · No API keys",
				"# 62 MCP tools",
				"# 61 MCP tools",
			},
		},
		{
			path: filepath.Join("..", "..", "demo.cast"),
			required: []string{
				"Plan a realistic long weekend from HEL to London in July",
				"hotel details, ground transfer, hacks",
				"optional watch_price below EUR 200",
				fmt.Sprintf("%d smart MCP tool + %d legacy-compatible capabilities + %d providers", toolCount, compatAliasCount, totalProviderCount),
				"Manual booking only",
			},
			forbidden: []string{
				"# 61 MCP tools",
				"first travel query: nonstop HEL -> LHR weekend",
			},
		},
		{
			path: filepath.Join("..", "..", "plugin", ".claude-plugin", "plugin.json"),
			required: []string{
				fmt.Sprintf("%d smart MCP tool", toolCount),
				fmt.Sprintf("%d legacy-compatible capabilities", compatAliasCount),
			},
			forbidden: []string{
				"16 MCP tools",
				"31 MCP tools",
				"62 MCP tools",
			},
		},
		{
			path: filepath.Join("..", "..", ".claude", "skills", "trvl.md"),
			required: []string{
				fmt.Sprintf("%d CLI commands", cliCommandCount),
				fmt.Sprintf("## CORE TOOL ROUTING (primary `travel` tool + %d legacy-compatible capabilities)", compatAliasCount),
				fmt.Sprintf("Bus/train/ferry (%d providers)", groundProviderCount),
				"`travel`",
				"`search_airport_transfers`",
				"`plan_trip`",
				"`search_route`",
				"`get_weather`",
				"`get_baggage_rules`",
			},
			forbidden: []string{
				"## TOOLS (via gateway_invoke server=\"trvl\")",
				"trvl exposes 31 MCP tools overall",
				"trvl exposes 62 MCP tools overall",
				"Bus/train (6 providers)",
			},
		},
		{
			path: filepath.Join("..", "..", "docs", "ARCHITECTURE.md"),
			required: []string{
				fmt.Sprintf("Bus + train + ferry search (%d providers in parallel)", groundProviderCount),
				fmt.Sprintf("max(all %d providers)", groundProviderCount),
			},
			forbidden: []string{
				"Bus + train + ferry search (11 providers in parallel)",
				"max(all 11 providers)",
			},
		},
		{
			path: filepath.Join("..", "..", "docs", "COMPARISON.md"),
			required: []string{
				"fli",
				"https://github.com/punitarani/fli",
				"Skiplagged MCP",
				"https://skiplagged.github.io/mcp/",
				"1Stay/stays",
				"https://mcpservers.org/servers/stayker-com/1stay-mcp",
				"https://www.kayak.com/c/help/pricing/",
				"https://support.google.com/travel/answer/16497283",
				"Rental cars now ship in trvl via `trvl cars` and the `search_cars` MCP tool (optional Skyscanner Car Hire), so this is no longer a gap.",
				"Transaction-complete hotel booking is intentionally out of scope",
			},
		},
		{
			path: filepath.Join("..", "..", "docs", "POSITIONING.md"),
			required: []string{
				"fli",
				"Skiplagged MCP",
				"1Stay/stays",
				"rental cars now ship via `trvl cars` and the `search_cars` tool (optional Skyscanner Car Hire)",
				"provider URLs and booking-readiness checks",
			},
		},
		{
			path: filepath.Join("..", "..", "docs", "DEMO.md"),
			required: []string{
				"scripts/demo/full-demo.sh",
				"scripts/demo/one-prompt-demo.sh",
				"flight search with a booking URL",
				"hotel detail enrichment",
				"ground transfer comparison",
				"optional `watch_price` creation",
				"not a booking claim",
			},
		},
		{
			path:     filepath.Join("..", "..", "docs", "ROADMAP.md"),
			optional: true,
			required: []string{
				fmt.Sprintf("## Current: %d providers", groundProviderCount),
			},
			forbidden: []string{
				"## Current: 11 providers",
			},
		},
		{
			// CONTRIBUTING.md states the alias + CLI command counts in its
			// Purpose section; keep them pinned to the live counts.
			path: filepath.Join("..", "..", "CONTRIBUTING.md"),
			required: []string{
				fmt.Sprintf("%d legacy-compatible capabilities", compatAliasCount),
				fmt.Sprintf("%d CLI commands", cliCommandCount),
			},
			forbidden: []string{
				"64 legacy-compatible capabilities",
				"55 CLI commands",
			},
		},
		{
			// llms.txt advertises the CLI command count in its section heading.
			path: filepath.Join("..", "..", "llms.txt"),
			required: []string{
				fmt.Sprintf("CLI (%d commands", cliCommandCount),
			},
			forbidden: []string{
				"## CLI (14 commands)",
			},
		},
	}

	for _, check := range checks {
		check := check
		t.Run(filepath.Base(check.path), func(t *testing.T) {
			t.Parallel()

			data, err := os.ReadFile(check.path)
			if err != nil {
				if os.IsNotExist(err) && check.optional {
					t.Skipf("optional public doc %q not present", check.path)
				}
				t.Fatalf("ReadFile(%q): %v", check.path, err)
			}
			text := string(data)

			for _, needle := range check.required {
				if !strings.Contains(text, needle) {
					t.Errorf("%s missing required text %q", check.path, needle)
				}
			}
			for _, needle := range check.forbidden {
				if strings.Contains(text, needle) {
					t.Errorf("%s still contains stale text %q", check.path, needle)
				}
			}

			if filepath.Base(check.path) == "MCP-TOOLS-REFERENCE.md" {
				for _, tool := range readmeToolMarkers {
					marker := fmt.Sprintf("**%s**", tool)
					if count := strings.Count(text, marker); count != 1 {
						t.Errorf("%s should mention %s exactly once in the MCP tool table, got %d", check.path, marker, count)
					}
				}
			}
		})
	}
}

func TestOnePromptDemoScriptRendersRequiredFlow(t *testing.T) {
	t.Parallel()

	path := filepath.Join("..", "..", "scripts", "demo", "one-prompt-demo.sh")
	cmd := exec.Command("bash", path)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s failed: %v\n%s", path, err, out)
	}
	text := string(out)
	for _, needle := range []string{
		"travel(intent=plan_trip",
		"1. flights:",
		"2. hotel detail:",
		"3. ground:",
		"4. hacks:",
		"5. watch:",
		"Naive -> Optimized -> Saved",
		"Manual booking only",
	} {
		if !strings.Contains(text, needle) {
			t.Fatalf("demo script missing %q:\n%s", needle, text)
		}
	}
}

// TestPublicDocsAdvertiseDetectorCount pins the marketed "N detectors" claim in
// every public doc to hacks.RegisteredDetectorCount(), the single source of
// truth for the detector roster. If a detector is added or removed, the hacks
// package count test fails first; this test then fails until the docs are
// reconciled — a tripwire so the count cannot silently drift again.
//
// Each doc phrases the count slightly differently (e.g. "36 detectors",
// "36 parallel detectors", "36 travel hack detectors"), so the expected needle
// is built per file from the live count. The stale guard forbids the same
// phrasing at count±1.
func TestPublicDocsAdvertiseDetectorCount(t *testing.T) {
	t.Parallel()

	count := hacks.RegisteredDetectorCount()

	// needle builds a count-parameterised phrase, e.g. phrase("%d detectors").
	phrase := func(format string, n int) string { return fmt.Sprintf(format, n) }

	docs := []struct {
		path   string
		format string // contains exactly one %d for the detector count
	}{
		{filepath.Join("..", "..", "README.md"), "%d parallel detectors"},
		{filepath.Join("..", "..", "AGENTS.md"), "%d travel hack detectors"},
		{filepath.Join("..", "..", "docs", "PROVIDERS.md"), "%d detectors in parallel"},
		{filepath.Join("..", "..", "docs", "CLI.md"), "%d detectors"},
		{filepath.Join("..", "..", "docs", "MCP-TOOLS-REFERENCE.md"), "%d parallel detectors"},
		{filepath.Join("..", "..", "npm", "README.md"), "%d detectors"},
		{filepath.Join("..", "..", "docs", "COMPARISON.md"), "%d detectors"},
		{filepath.Join("..", "..", "plugin", ".claude-plugin", "plugin.json"), "%d travel hack detectors"},
	}

	for _, doc := range docs {
		doc := doc
		t.Run(filepath.Base(filepath.Dir(doc.path))+"_"+filepath.Base(doc.path), func(t *testing.T) {
			t.Parallel()

			data, err := os.ReadFile(doc.path)
			if err != nil {
				t.Fatalf("ReadFile(%q): %v", doc.path, err)
			}
			text := string(data)

			current := phrase(doc.format, count)
			if !strings.Contains(text, current) {
				t.Errorf("%s should advertise the current detector count %q", doc.path, current)
			}
			for _, drift := range []int{count + 1, count - 1} {
				if stale := phrase(doc.format, drift); strings.Contains(text, stale) {
					t.Errorf("%s claims a stale detector count %q (registered=%d)", doc.path, stale, count)
				}
			}
		})
	}
}
