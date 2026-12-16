package mcp

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl"
)

func TestSkillsGetReturnsTheSameManifestAsList(t *testing.T) {
	s := NewServer()
	listed := listedSkill(t, s)
	resp := s.HandleRequest(req2026(t, "skills/get", map[string]any{"uri": "skill://trvl/SKILL.md"}))
	if resp.Error != nil {
		t.Fatalf("skills/get: %s", resp.Error.Message)
	}
	m := resultMap(t, resp.Result)
	if m["resultType"] != "complete" {
		t.Errorf("resultType = %v, want complete", m["resultType"])
	}
	got := mapField(t, m, "skill")
	if mustString(t, got) != mustString(t, listed) {
		t.Errorf("get and list disagree:\n get  %v\n list %v", got, listed)
	}
}

func mustString(t *testing.T, v any) string { return string(mustJSON(t, v)) }

func TestSkillsGetRefusesWhatItDoesNotServe(t *testing.T) {
	s := NewServer()
	for name, params := range map[string]map[string]any{
		"unknown uri":        {"uri": "skill://other/SKILL.md"},
		"a supporting file":  {"uri": "skill://trvl/references/x.md"},
		"the folder, no end": {"uri": "skill://trvl"},
		"no uri":             {},
	} {
		resp := s.HandleRequest(req2026(t, "skills/get", params))
		if resp.Error == nil || resp.Error.Code != -32602 {
			t.Errorf("%s: response = %+v, want error -32602", name, resp)
		}
	}
}

// resources/read returns the exact bytes of the file; they hash to the advertised
// digest and have the advertised size.
func TestSkillsResourceReadReturnsTheAdvertisedBytes(t *testing.T) {
	s := NewServer()
	resp := s.HandleRequest(req2026(t, "resources/read", map[string]any{"uri": "skill://trvl/SKILL.md"}))
	if resp.Error != nil {
		t.Fatalf("resources/read: %s", resp.Error.Message)
	}
	contents, _ := resultMap(t, resp.Result)["contents"].([]any)
	if len(contents) != 1 {
		t.Fatalf("contents = %v, want one entry", contents)
	}
	c, _ := contents[0].(map[string]any)
	text, _ := c["text"].(string)
	if c["uri"] != "skill://trvl/SKILL.md" || c["mimeType"] != "text/markdown" {
		t.Errorf("content = uri %v mime %v, want the full uri and text/markdown", c["uri"], c["mimeType"])
	}
	entry := listedSkill(t, s)
	adv := entry["resources"].([]any)[0].(map[string]any)
	if skillDigest([]byte(text)) != adv["digest"] || float64(len(text)) != adv["size"] {
		t.Errorf("read bytes hash to %s (%d bytes), advertised %v (%v)", skillDigest([]byte(text)), len(text), adv["digest"], adv["size"])
	}
	if text != string(trvl.SkillMarkdown()) {
		t.Error("read bytes differ from the embedded skill")
	}
}

// Below 2026-07-28 nothing about skills exists: skills/* is method-not-found and
// reading the URI is the ordinary unknown-resource error.
func TestSkillsAreInvisibleBelow2026(t *testing.T) {
	s := NewServer()
	for _, method := range []string{"skills/list", "skills/get"} {
		resp := s.HandleRequest(jsonRequest(t, method, 1, map[string]any{"uri": "skill://trvl/SKILL.md"}))
		if resp.Error == nil || resp.Error.Code != -32601 {
			t.Errorf("%s on a 2025 session = %+v, want method not found", method, resp)
		}
	}
	read := s.HandleRequest(jsonRequest(t, "resources/read", 1, map[string]any{"uri": "skill://trvl/SKILL.md"}))
	unknown := s.HandleRequest(jsonRequest(t, "resources/read", 2, map[string]any{"uri": "skill://nothing/here"}))
	if read.Error == nil || unknown.Error == nil || read.Error.Code != unknown.Error.Code {
		t.Fatalf("2025 read of the skill = %+v, want the same error as an unknown resource (%+v)", read, unknown)
	}
	if read.Result != nil {
		t.Error("a 2025 session was served the skill bytes")
	}
}

// Claude Code 2.1.349 reads serverInfo from the discover answer; without it the
// client falls back to initialize on 2025-11-25 and never asks for skills. The
// answer carries the same {name, version} as initialize does.
func TestDiscoverCarriesServerInfoLikeInitialize(t *testing.T) {
	s := NewServer()
	discover := resultMap(t, s.HandleRequest(req2026(t, "server/discover", nil)).Result)
	info := mapField(t, discover, "serverInfo")
	initResult := resultMap(t, s.HandleRequest(jsonRequest(t, "initialize", 1, map[string]any{"protocolVersion": "2025-11-25"})).Result)
	want := mapField(t, initResult, "serverInfo")
	if info["name"] != want["name"] || info["version"] != want["version"] || info["name"] == "" {
		t.Errorf("discover serverInfo = %v, want the initialize one %v", info, want)
	}
}

// A discover request that names 2025-11-25 explicitly gets no skills extension,
// because that revision refuses the methods.
func TestDiscoverOn2025DoesNotAdvertiseSkills(t *testing.T) {
	s := NewServer()
	resp := s.HandleRequest(jsonRequest(t, "server/discover", 1, map[string]any{
		"_meta": map[string]any{metaProtocolVersion: protocolVersion20251125},
	}))
	if resp.Error != nil {
		return // refusing the request is as good as not advertising
	}
	if got := string(mustJSON(t, resp.Result)); strings.Contains(got, "io.modelcontextprotocol/skills") {
		t.Errorf("a 2025-11-25 discover advertises the skills extension: %s", got)
	}
}

func TestDiscoverDeclaresTheSkillsExtensionOn2026Only(t *testing.T) {
	s := NewServer()
	resp := s.HandleRequest(req2026(t, "server/discover", nil))
	ext := mapField(t, mapField(t, resultMap(t, resp.Result), "capabilities"), "extensions")
	if _, ok := ext["io.modelcontextprotocol/skills"]; !ok {
		t.Errorf("discover extensions = %v, want io.modelcontextprotocol/skills", ext)
	}
	init := s.HandleRequest(jsonRequest(t, "initialize", 1, map[string]any{"protocolVersion": "2025-11-25"}))
	if got := string(mustJSON(t, init.Result)); strings.Contains(got, "io.modelcontextprotocol/skills") {
		t.Errorf("a 2025-11-25 initialize result mentions the skills extension: %s", got)
	}
}
