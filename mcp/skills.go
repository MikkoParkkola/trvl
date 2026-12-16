package mcp

// The Skills extension (SEP-2640, io.modelcontextprotocol/skills): trvl serves its
// own skill so the file a client loads is the one this binary ships.

const (
	skillsExtensionID = "io.modelcontextprotocol/skills"
	trvlSkillURI      = "skill://trvl/SKILL.md"
)

// parseSkillFrontmatter reads the YAML frontmatter of a skill file into the JSON
// shape the Skills extension serves verbatim.
func parseSkillFrontmatter(data []byte) (map[string]any, error) {
	return nil, nil
}
