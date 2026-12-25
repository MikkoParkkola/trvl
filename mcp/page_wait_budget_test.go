package mcp

import (
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
)

// A tool call must outlast a flight search that first waits for Google's turn
// (MIK-11547): the wait, then the 30 s a search may take. With less, a search
// right after another one would skip Google every time.
func TestAToolCallHasRoomForTheGoogleWait(t *testing.T) {
	const search = 30 * time.Second
	if need := batchexec.GooglePageGap + search; toolTimeout < need {
		t.Fatalf("a tool call gets %v, a search that waits for Google needs %v", toolTimeout, need)
	}
}
