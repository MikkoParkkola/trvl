package airportkb

import (
	"strings"
	"testing"
)

func TestGuidanceSaysItIsOurOwnAndMayBeOutOfDate(t *testing.T) {
	t.Parallel()
	for _, want := range []string{"trvl's own", "out of date", "check the airport"} {
		if !strings.Contains(Guidance, want) {
			t.Errorf("Guidance %q lacks %q", Guidance, want)
		}
	}
}
