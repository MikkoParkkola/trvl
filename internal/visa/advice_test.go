package visa

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEverySuccessfulAnswerCarriesTheEmbassyAdvice(t *testing.T) {
	t.Parallel()
	for _, p := range [][2]string{{"FI", "JP"}, {"US", "CN"}, {"FI", "DE"}} {
		got := Lookup(p[0], p[1])
		if !got.Success || got.Advice != Advice || !strings.Contains(got.Advice, "embassy") {
			t.Errorf("%v: Advice = %q", p, got.Advice)
		}
		raw, _ := json.Marshal(got)
		if !strings.Contains(string(raw), `"advice"`) {
			t.Errorf("%v: JSON lacks advice: %s", p, raw)
		}
	}
	if got := Lookup("XX", "JP"); got.Advice != "" {
		t.Errorf("a failed lookup carries advice %q", got.Advice)
	}
}
