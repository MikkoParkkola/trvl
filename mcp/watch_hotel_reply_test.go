package mcp

import (
	"context"
	"strings"
	"testing"
)

// The reply to a hotel watch names the stay it stored. The summary used to print
// the scan-window fields, which a hotel watch leaves empty, so the stay's dates
// were missing from the very reply that follows a relative date like tomorrow.
func TestHotelWatchReplyStatesTheStoredStay(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	content, _, err := handleWatchPrice(context.Background(), map[string]any{
		"type":         "hotel",
		"location":     "Porto",
		"check_in":     "2027-04-10",
		"check_out":    "2027-04-12",
		"target_price": 150.0,
		"currency":     "EUR",
	}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, block := range content {
		texts = append(texts, block.Text)
	}
	all := strings.Join(texts, "\n")
	for _, want := range []string{"2027-04-10", "2027-04-12"} {
		if !strings.Contains(all, want) {
			t.Errorf("the reply lacks the stored date %s:\n%s", want, all)
		}
	}
}
