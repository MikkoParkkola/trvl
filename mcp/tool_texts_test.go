package mcp

import (
	"encoding/json"
	"regexp"
	"testing"
)

// Assistants repeat tool texts to people who do not know the author.
func TestToolTextsNameNobody(t *testing.T) {
	author := regexp.MustCompile(`(?i)\bmikko\b`)
	for _, tool := range NewServer().tools {
		text, err := json.Marshal(tool)
		if err != nil {
			t.Fatal(err)
		}
		if author.Match(text) {
			t.Errorf("%s names the author", tool.Name)
		}
	}
}
