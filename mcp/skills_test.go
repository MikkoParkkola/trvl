package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/MikkoParkkola/trvl"
)

func req2026(t *testing.T, method string, params map[string]any) *Request {
	t.Helper()
	if params == nil {
		params = map[string]any{}
	}
	params["_meta"] = map[string]any{metaProtocolVersion: protocolVersion20260728}
	return jsonRequest(t, method, 1, params)
}

func skillDigest(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// entryOf unwraps the one skill of a skills/list answer.
func listedSkill(t *testing.T, s *Server) map[string]any {
	t.Helper()
	resp := s.HandleRequest(req2026(t, "skills/list", nil))
	if resp.Error != nil {
		t.Fatalf("skills/list: %s", resp.Error.Message)
	}
	skills, _ := resultMap(t, resp.Result)["skills"].([]any)
	if len(skills) != 1 {
		t.Fatalf("skills/list returned %d skills, want exactly the trvl skill", len(skills))
	}
	entry, _ := skills[0].(map[string]any)
	return entry
}

// The entry is the spec's: the full URI, the verbatim frontmatter, and the one
// file with its digest and size, computed over the exact embedded bytes.
func TestSkillsListEntryShape(t *testing.T) {
	skill := trvl.SkillMarkdown()
	s := NewServer()
	resp := s.HandleRequest(req2026(t, "skills/list", nil))
	if resp.Error != nil {
		t.Fatalf("skills/list: %s", resp.Error.Message)
	}
	m := resultMap(t, resp.Result)
	if m["resultType"] != "complete" || m["cacheScope"] != "public" {
		t.Errorf("resultType/cacheScope = %v/%v, want complete/public", m["resultType"], m["cacheScope"])
	}
	if _, ok := m["ttlMs"]; !ok {
		t.Error("ttlMs missing")
	}
	entry := listedSkill(t, s)
	if entry["uri"] != "skill://trvl/SKILL.md" {
		t.Errorf("uri = %v, want skill://trvl/SKILL.md", entry["uri"])
	}
	fm := mapField(t, entry, "frontmatter")
	if fm["name"] != "trvl" {
		t.Errorf("frontmatter.name = %v, want trvl (the last path segment)", fm["name"])
	}
	res, _ := entry["resources"].([]any)
	if len(res) != 1 {
		t.Fatalf("resources = %v, want one file", entry["resources"])
	}
	file, _ := res[0].(map[string]any)
	if file["uri"] != "skill://trvl/SKILL.md" || file["digest"] != skillDigest(skill) || file["size"] != float64(len(skill)) {
		t.Errorf("resource = %v, want the full uri, digest %s and size %d", file, skillDigest(skill), len(skill))
	}
}

// The served frontmatter equals an independent YAML parse of the served bytes.
func TestSkillsFrontmatterMatchesAnIndependentYAMLParse(t *testing.T) {
	fm := mapField(t, listedSkill(t, NewServer()), "frontmatter")
	text := string(trvl.SkillMarkdown())
	block := text[len("---\n"):]
	block = block[:strings.Index(block, "\n---\n")]
	var want map[string]any
	if err := yaml.Unmarshal([]byte(block), &want); err != nil {
		t.Fatal(err)
	}
	var wantJSON map[string]any
	raw, _ := json.Marshal(want)
	_ = json.Unmarshal(raw, &wantJSON)
	if !reflect.DeepEqual(fm, wantJSON) {
		t.Errorf("served frontmatter differs from the YAML parse:\n served %v\n parsed %v", fm, wantJSON)
	}
	if _, ok := fm["allowed-tools"].(string); !ok {
		t.Errorf("allowed-tools = %T, want the single string", fm["allowed-tools"])
	}
}

// No input makes the reader panic: whatever it cannot read is an error.
func TestSkillFrontmatterReaderNeverPanics(t *testing.T) {
	for _, in := range []string{
		"---\nname: x\nlist:\n  - \n---\n",
		"---\nname: x\nlist:\n  -  \n---\n",
		"---\nname: x\nempty: \"\"\n---\n",
		"---\nname:\n---\n",
		"---\n:\n---\n",
		"---\n- x\n---\n",
		"---\nname: x\nk: '\n---\n",
		"---\nname: \"unterminated\n---\n",
		"---\n\n---\n",
		"---\n---\n",
		"---\n",
		"",
	} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("parseSkillFrontmatter(%q) panicked: %v", in, r)
				}
			}()
			_, _ = parseSkillFrontmatter([]byte(in))
		}()
	}
}

func TestSkillFrontmatterReaderRefusesWhatItCannotRead(t *testing.T) {
	good := []byte("---\nname: x\ndescription: \"a: b\"\nlist:\n  - one\n  - two\n---\nbody")
	fm, err := parseSkillFrontmatter(good)
	if err != nil || fm["name"] != "x" || fm["description"] != "a: b" || !reflect.DeepEqual(fm["list"], []any{"one", "two"}) {
		t.Fatalf("good frontmatter = %v, %v", fm, err)
	}
	for _, bad := range []string{
		"---\nname: x\nnested:\n  key: value\n---\n",
		"---\nname: x\nlist:\n  -\n---\n",
		"---\nname: x\nlist:\n  - \n---\n",
		"---\nname: x\n\tbroken\n---\n",
		"no fence at all",
		"---\nname: x\n",
	} {
		if _, err := parseSkillFrontmatter([]byte(bad)); err == nil {
			t.Errorf("parseSkillFrontmatter(%q) = nil error, want a refusal", bad)
		}
	}
}
