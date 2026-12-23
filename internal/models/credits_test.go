package models

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAttributionFieldIsOmittedUnlessSet(t *testing.T) {
	t.Parallel()
	for name, v := range map[string]any{
		"currency": CurrencyInfo{LocalCurrency: "USD"},
		"guide":    WikivoyageGuide{Location: "Oslo"},
	} {
		raw, _ := json.Marshal(v)
		if strings.Contains(string(raw), "attribution") {
			t.Errorf("%s: unset attribution leaks into JSON: %s", name, raw)
		}
	}
	raw, _ := json.Marshal(CurrencyInfo{Attribution: "x"})
	if !strings.Contains(string(raw), `"attribution":"x"`) {
		t.Errorf("set attribution missing: %s", raw)
	}
	raw, _ = json.Marshal(WikivoyageGuide{Attribution: "y"})
	if !strings.Contains(string(raw), `"attribution":"y"`) {
		t.Errorf("set attribution missing: %s", raw)
	}
}
