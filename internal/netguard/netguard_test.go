package netguard

import "testing"

// Either live opt-in lets tests reach live providers; with neither, the
// offline guards stay in place (MIK-11523).
func TestLiveTestsAllowedReadsEitherOptIn(t *testing.T) {
	for _, c := range []struct {
		integrations, probes string
		want                 bool
	}{
		{"", "", false},
		{"1", "", true},
		{"", "1", true},
		{"  ", "", false},
	} {
		t.Setenv(LiveIntegrationEnv, c.integrations)
		t.Setenv(LiveProbeEnv, c.probes)
		if got := LiveTestsAllowed(); got != c.want {
			t.Errorf("integrations=%q probes=%q: LiveTestsAllowed() = %v, want %v", c.integrations, c.probes, got, c.want)
		}
	}
}
