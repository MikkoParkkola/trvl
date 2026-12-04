package mcp

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// A key split by a zero-width character must not dodge the router's
// credential redaction and then come out whole after sanitizing (#917).
func TestRouterEchoRedactsAfterNormalizing(t *testing.T) {
	params := map[string]any{"web\u200bhook_url": "https://hooks.example.com/T0/B0/secret"}
	echo := redactSecretParams(sanitizeParamTree(params))
	if echo["webhook_url"] != "[redacted]" {
		t.Errorf("echo = %#v, want webhook_url redacted", echo)
	}
	q := redactSecretsInText(sanitizeProviderText("alert me at https:\u200b//hooks.example.com/T0/B0/secret"))
	if strings.Contains(q, "secret") {
		t.Errorf("query echo leaked the URL: %q", q)
	}
}

func TestCleanTreeKeyCollisionsAreDeterministic(t *testing.T) {
	for i := 0; i < 50; i++ {
		out := cleanTree(map[string]any{"na\u200bme": "first", "nam\u200be": "second"}).(map[string]any)
		if len(out) != 1 || out["name"] != "second" {
			t.Fatalf("run %d: %#v, want the sorted-first dirty key's value", i, out)
		}
	}
}

func TestRequiredFieldsKeepPlaceholder(t *testing.T) {
	blocks := sanitizeContent([]ContentBlock{{Type: "resource_link", URI: "https://example.com/x", Name: "\u200b\u202e"}})
	if blocks[0].Name != removedPlaceholder {
		t.Errorf("resource_link name = %q, want the placeholder", blocks[0].Name)
	}
	out := callStub(t, func(context.Context, map[string]any, ElicitFunc, SamplingFunc, ProgressFunc) ([]ContentBlock, interface{}, error) {
		return nil, nil, errors.New("\u202e\u200b")
	})
	text := out["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"]
	if text != removedPlaceholder {
		t.Errorf("error text = %#v, want the placeholder", text)
	}
}
