package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/MikkoParkkola/trvl"
)

// The Skills extension (SEP-2640, io.modelcontextprotocol/skills): trvl serves its
// own skill so the file a client loads is the one this binary ships. It exists on
// protocol 2026-07-28 only; a 2025-11-25 session sees none of it.

const (
	skillsExtensionID = "io.modelcontextprotocol/skills"
	trvlSkillURI      = "skill://trvl/SKILL.md"
)

var (
	skillEntryOnce sync.Once
	skillEntryVal  map[string]any
	skillEntryErr  error
)

// trvlSkillEntry is the skills/list entry of the one skill: the full URI, the
// frontmatter copied verbatim, and the one file with its digest and size over the
// exact embedded bytes.
func trvlSkillEntry() (map[string]any, error) {
	skillEntryOnce.Do(func() {
		md := trvl.SkillMarkdown()
		fm, err := parseSkillFrontmatter(md)
		if err != nil {
			skillEntryErr = err
			return
		}
		if fm["name"] != "trvl" {
			skillEntryErr = fmt.Errorf("skill name %v must equal the last segment of %s", fm["name"], trvlSkillURI)
			return
		}
		sum := sha256.Sum256(md)
		skillEntryVal = map[string]any{
			"uri":         trvlSkillURI,
			"frontmatter": fm,
			"resources": []any{map[string]any{
				"uri":    trvlSkillURI,
				"digest": "sha256:" + hex.EncodeToString(sum[:]),
				"size":   len(md),
			}},
		}
	})
	return skillEntryVal, skillEntryErr
}

// skillsServed reports whether the request is a 2026-07-28 request, the only
// revision on which skills exist.
func skillsServed(req *Request) bool {
	version, err := protocolOf(req)
	return err == nil && isProtocol2026(version)
}

func (s *Server) handleSkillsList(req *Request) *Response {
	if !skillsServed(req) {
		return methodNotFound(req)
	}
	entry, err := trvlSkillEntry()
	if err != nil {
		return &Response{JSONRPC: "2.0", ID: req.ID, Error: &Error{Code: -32603, Message: "skills unavailable: " + err.Error()}}
	}
	return &Response{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"skills": []any{entry}}}
}

func (s *Server) handleSkillsGet(req *Request) *Response {
	if !skillsServed(req) {
		return methodNotFound(req)
	}
	var params struct {
		URI string `json:"uri"`
	}
	if len(req.Params) > 0 {
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return invalidParams(req, "invalid params: "+err.Error())
		}
	}
	if params.URI != trvlSkillURI {
		return invalidParams(req, "no such skill: "+params.URI)
	}
	entry, err := trvlSkillEntry()
	if err != nil {
		return &Response{JSONRPC: "2.0", ID: req.ID, Error: &Error{Code: -32603, Message: "skills unavailable: " + err.Error()}}
	}
	return &Response{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"skill": entry}}
}

// readSkillResource answers resources/read for the skill file, or reports false
// when the request is not for it or the session is below 2026-07-28 (the read is
// then the ordinary unknown-resource error).
func readSkillResource(req *Request, uri string) (*ResourcesReadResult, bool) {
	if uri != trvlSkillURI || !skillsServed(req) {
		return nil, false
	}
	return &ResourcesReadResult{Contents: []ResourceContent{{
		URI:      trvlSkillURI,
		MimeType: "text/markdown",
		Text:     string(trvl.SkillMarkdown()),
	}}}, true
}

// parseSkillFrontmatter reads the YAML frontmatter of a skill file into the JSON
// shape the Skills extension serves verbatim. It reads only the subset the skill
// uses: top-level `key: value` lines (a plain or double-quoted scalar) and `key:`
// followed by `  - item` lines. Any other line is an error, so a new nested key
// breaks the build instead of being dropped from the served copy.
func parseSkillFrontmatter(data []byte) (map[string]any, error) {
	rest, ok := strings.CutPrefix(string(data), "---\n")
	if !ok {
		return nil, fmt.Errorf("skill does not start with a frontmatter fence")
	}
	block, _, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		return nil, fmt.Errorf("skill frontmatter is not closed")
	}
	out := map[string]any{}
	var listKey string
	for n, line := range strings.Split(block, "\n") {
		switch {
		case strings.TrimSpace(line) == "":
			continue
		case strings.HasPrefix(line, "  - "):
			if listKey == "" {
				return nil, fmt.Errorf("frontmatter line %d: a list item outside a list", n+1)
			}
			item, err := frontmatterScalar(strings.TrimSpace(line[len("  - "):]))
			if err != nil {
				return nil, fmt.Errorf("frontmatter line %d: %w", n+1, err)
			}
			out[listKey] = append(out[listKey].([]any), item)
			continue
		case line[0] == ' ' || line[0] == '\t':
			return nil, fmt.Errorf("frontmatter line %d: cannot read %q", n+1, line)
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok || key == "" || strings.ContainsAny(key, " \t\"'#") {
			return nil, fmt.Errorf("frontmatter line %d: cannot read %q", n+1, line)
		}
		if _, dup := out[key]; dup {
			return nil, fmt.Errorf("frontmatter line %d: key %q twice", n+1, key)
		}
		value = strings.TrimSpace(value)
		if value == "" {
			listKey = key
			out[key] = []any{}
			continue
		}
		listKey = ""
		scalar, err := frontmatterScalar(value)
		if err != nil {
			return nil, fmt.Errorf("frontmatter line %d: %w", n+1, err)
		}
		out[key] = scalar
	}
	for k, v := range out {
		if list, isList := v.([]any); isList && len(list) == 0 {
			return nil, fmt.Errorf("frontmatter key %q has no value and no list", k)
		}
	}
	return out, nil
}

// frontmatterScalar reads a plain or double-quoted scalar. A plain scalar may not
// hold ": " or " #" (they change its meaning in YAML) and is always a string.
func frontmatterScalar(v string) (string, error) {
	if v == "" {
		return "", fmt.Errorf("cannot read an empty value")
	}
	if strings.HasPrefix(v, `"`) {
		s, err := strconv.Unquote(v)
		if err != nil {
			return "", fmt.Errorf("cannot read the quoted value %s: %w", v, err)
		}
		return s, nil
	}
	if strings.ContainsAny(v[:1], "'[{&*!|>%@`") || strings.Contains(v, ": ") || strings.Contains(v, " #") {
		return "", fmt.Errorf("cannot read the value %q", v)
	}
	return v, nil
}
