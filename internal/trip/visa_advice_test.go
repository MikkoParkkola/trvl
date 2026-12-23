package trip

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/visa"
)

func TestViabilityVisaCheckCarriesDateAndEmbassyAdvice(t *testing.T) {
	t.Parallel()
	got := buildVisaCheck(visa.Lookup("FI", "JP"))
	if !strings.Contains(got.Summary, "rules as of "+visa.RulesAsOf) || !strings.Contains(got.Summary, "embassy") {
		t.Fatalf("Summary = %q", got.Summary)
	}
}
