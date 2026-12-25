package flights

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// Google's front page in place of results reads as Google not serving this
// network, never as a changed layout (MIK-11488).
func TestFrontPageReadsAsBlocked(t *testing.T) {
	err := pageError(batchexec.FlightsPage{Status: 200, Shape: batchexec.PageFront}, batchexec.ErrFlightsPageRefused)
	if got := models.ClassifyProviderError(err); got != models.StatusRateLimited {
		t.Errorf("status = %q, want %q", got, models.StatusRateLimited)
	}
	if got := models.ReasonOf(err); got != models.ReasonBlocked {
		t.Errorf("reason = %q, want %q", got, models.ReasonBlocked)
	}
}
