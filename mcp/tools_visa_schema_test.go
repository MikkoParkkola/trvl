package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
)

// Every check_visa answer — a rule, the unknown-code failure and the country
// list — fits the output schema the tool advertises, so a client that validates
// structured output accepts all three (#872).
func TestHandleCheckVisa_OutputMatchesAdvertisedSchema(t *testing.T) {
	t.Parallel()
	schema := roundTripJSON(t, visaOutputSchema())
	for name, args := range map[string]map[string]any{
		"rule":         {"passport": "FI", "destination": "JP"},
		"unknown code": {"passport": "ZZ", "destination": "JP"},
		"country list": {"list_countries": true},
	} {
		_, structured, err := handleCheckVisa(context.Background(), args, nil, nil, nil)
		if err != nil {
			t.Fatalf("%s: handleCheckVisa: %v", name, err)
		}
		out := roundTripJSON(t, structured)
		for _, problem := range schemaProblems(schema, out, "result") {
			t.Errorf("%s: %s", name, problem)
		}
		// The schema can no longer require these per answer, so check them here.
		want := "requirement"
		if name == "country list" {
			want = "countries"
		}
		if _, ok := out.(map[string]any)[want]; !ok {
			t.Errorf("%s: answer has no %q", name, want)
		}
	}
}

func roundTripJSON(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out
}

// schemaProblems checks the subset of JSON Schema the visa schema uses: type,
// required, properties and enum. A key the schema does not declare counts as a
// problem too, so the schema cannot silently drift from the output.
func schemaProblems(schema, value any, path string) []string {
	s, _ := schema.(map[string]any)
	var out []string
	if enum, ok := s["enum"].([]any); ok {
		found := false
		for _, e := range enum {
			if e == value {
				found = true
			}
		}
		if !found {
			out = append(out, fmt.Sprintf("%s = %v is not in enum %v", path, value, enum))
		}
	}
	switch s["type"] {
	case "object":
		obj, ok := value.(map[string]any)
		if !ok {
			return append(out, fmt.Sprintf("%s is %T, want object", path, value))
		}
		props, _ := s["properties"].(map[string]any)
		if req, ok := s["required"].([]any); ok {
			for _, r := range req {
				if _, ok := obj[r.(string)]; !ok {
					out = append(out, fmt.Sprintf("%s lacks required %q", path, r))
				}
			}
		}
		for k, v := range obj {
			p, ok := props[k]
			if !ok {
				out = append(out, fmt.Sprintf("%s.%s is not declared in the schema", path, k))
				continue
			}
			out = append(out, schemaProblems(p, v, path+"."+k)...)
		}
	case "array":
		arr, ok := value.([]any)
		if !ok {
			return append(out, fmt.Sprintf("%s is %T, want array", path, value))
		}
		for i, v := range arr {
			out = append(out, schemaProblems(s["items"], v, fmt.Sprintf("%s[%d]", path, i))...)
		}
	case "string":
		if _, ok := value.(string); !ok {
			out = append(out, fmt.Sprintf("%s is %T, want string", path, value))
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			out = append(out, fmt.Sprintf("%s is %T, want boolean", path, value))
		}
	}
	return out
}
