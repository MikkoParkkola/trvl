package mcp

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl"
	"github.com/MikkoParkkola/trvl/internal/skillinstall"
)

// One end-to-end run over the stdio transport with 2026-07-28 requests: the
// extension is declared, list and get return the same manifest, the advertised
// size equals the bytes read, the digest matches them, and the file the
// installer wrote has that same digest.
func TestSkillsOverStdioMatchTheInstalledFile(t *testing.T) {
	home := t.TempDir()
	plan, err := skillinstall.PlanInstall(home, trvl.SkillMarkdown(), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.Apply(); err != nil {
		t.Fatal(err)
	}

	meta := map[string]any{"_meta": map[string]any{metaProtocolVersion: protocolVersion20260728}}
	with := func(extra map[string]any) map[string]any {
		out := map[string]any{"_meta": meta["_meta"]}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	requests := []Request{
		*jsonRequest(t, "server/discover", float64(1), meta),
		*jsonRequest(t, "skills/list", float64(2), meta),
		*jsonRequest(t, "skills/get", float64(3), with(map[string]any{"uri": "skill://trvl/SKILL.md"})),
		*jsonRequest(t, "resources/read", float64(4), with(map[string]any{"uri": "skill://trvl/SKILL.md"})),
	}
	var in bytes.Buffer
	for _, r := range requests {
		line, _ := json.Marshal(r)
		in.Write(line)
		in.WriteString("\n")
	}
	var out bytes.Buffer
	if err := NewServer().ServeStdio(&in, &out); err != nil {
		t.Fatalf("ServeStdio: %v", err)
	}
	answers := map[float64]map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var resp map[string]any
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			t.Fatalf("not JSON: %q", line)
		}
		id, _ := resp["id"].(float64)
		if resp["error"] != nil {
			t.Fatalf("request %v failed: %v", id, resp["error"])
		}
		answers[id], _ = resp["result"].(map[string]any)
	}

	ext := mapField(t, mapField(t, answers[1], "capabilities"), "extensions")
	if _, ok := ext["io.modelcontextprotocol/skills"]; !ok {
		t.Errorf("discover does not declare the skills extension: %v", ext)
	}
	listed, _ := answers[2]["skills"].([]any)
	if len(listed) != 1 {
		t.Fatalf("skills/list = %v, want one skill", answers[2]["skills"])
	}
	if got := mapField(t, answers[3], "skill"); !reflect.DeepEqual(got, listed[0]) {
		t.Errorf("get and list disagree:\n get  %v\n list %v", got, listed[0])
	}
	entry, _ := listed[0].(map[string]any)
	file, _ := entry["resources"].([]any)[0].(map[string]any)

	contents, _ := answers[4]["contents"].([]any)
	text, _ := contents[0].(map[string]any)["text"].(string)
	if float64(len(text)) != file["size"] {
		t.Errorf("advertised size %v, bytes read %d", file["size"], len(text))
	}
	if skillDigest([]byte(text)) != file["digest"] {
		t.Errorf("digest of the bytes read = %s, advertised %v", skillDigest([]byte(text)), file["digest"])
	}
	installed, err := os.ReadFile(plan.Path)
	if err != nil {
		t.Fatal(err)
	}
	if skillDigest(installed) != file["digest"] {
		t.Errorf("installed file digest = %s, advertised %v", skillDigest(installed), file["digest"])
	}
}
