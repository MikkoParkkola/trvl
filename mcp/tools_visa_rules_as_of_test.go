package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/visa"
)

// The visa answer tells the reader how old the rules are, in the text and in
// the structured result its schema advertises.
func TestHandleCheckVisa_ShowsRulesReviewDate(t *testing.T) {
	t.Parallel()
	content, _, err := handleCheckVisa(context.Background(), map[string]any{"passport": "FI", "destination": "JP"}, nil, nil, nil)
	if err != nil {
		t.Fatalf("handleCheckVisa: %v", err)
	}
	var text strings.Builder
	for _, block := range content {
		text.WriteString(block.Text)
	}
	if !strings.Contains(text.String(), visa.RulesAsOf) {
		t.Errorf("summary %q does not name the rules review date %s", text.String(), visa.RulesAsOf)
	}
	props := visaOutputSchema().(map[string]interface{})["properties"].(map[string]interface{})
	if _, ok := props["rules_as_of"]; !ok {
		t.Error("visa output schema does not describe rules_as_of")
	}
}
