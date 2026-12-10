package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

func marshalForLeakCheck(content []ContentBlock, res travelSmartResult) string {
	raw, _ := json.Marshal(struct {
		C []ContentBlock
		R travelSmartResult
	}{content, res})
	return string(raw)
}

func TestRedactSecretsInText_URLShapes(t *testing.T) {
	for _, c := range []struct{ in, mustNotContain, want string }{
		{"HTTPS://hooks.example.com/services/T0/B0/SECRET", "SECRET", "HTTPS://hooks.example.com/[redacted]"},
		{"https://user:pw@host.example/path", "pw", "https://host.example/[redacted]"},
		{"https://user:pw@host.example", "pw", "https://host.example"},
		{"https://host.example?token=SECRET", "SECRET", "https://host.example/[redacted]"},
		{"see Http://host.example#frag=SECRET now", "SECRET", "see Http://host.example/[redacted] now"},
		{"plain https://host.example text", "", "plain https://host.example text"},
	} {
		got := redactSecretsInText(c.in)
		if got != c.want || (c.mustNotContain != "" && strings.Contains(got, c.mustNotContain)) {
			t.Errorf("redactSecretsInText(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestLookupAirports_EchoRedactsURLShapes runs the unusual URL shapes through
// the lookup itself, so both echoes (result query and router params) are
// covered.
func TestLookupAirports_EchoRedactsURLShapes(t *testing.T) {
	s := NewServer()
	for _, q := range []string{"HTTPS://user:pw@evil.example/a?b=TOPSECRET", "https://evil.example?k=TOPSECRET"} {
		content, res := travelLookup(t, s, map[string]any{"query": q})
		if out := marshalForLeakCheck(content, res); strings.Contains(out, "TOPSECRET") || strings.Contains(out, "pw@") {
			t.Errorf("query %q leaked: %s", q, out)
		}
	}
}
