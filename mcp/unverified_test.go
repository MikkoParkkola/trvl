package mcp

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/hotels"
)

func TestHotelToolsAdvertiseUnverified(t *testing.T) {
	if _, ok := searchHotelsTool().InputSchema.Properties["unverified"]; !ok {
		t.Fatal("search_hotels schema is missing `unverified`")
	}
}

func TestBuildHotelSearchRequest_Unverified(t *testing.T) {
	base := map[string]any{"location": "Rome", "check_in": "2027-03-01", "check_out": "2027-03-03"}

	req, err := buildHotelSearchRequest(base)
	if err != nil {
		t.Fatal(err)
	}
	if req.Options.Unverified != hotels.UnverifiedKeep {
		t.Errorf("default = %v, want keep", req.Options.Unverified)
	}

	drop := map[string]any{"location": "Rome", "check_in": "2027-03-01", "check_out": "2027-03-03", "unverified": "drop"}
	if req, err = buildHotelSearchRequest(drop); err != nil || req.Options.Unverified != hotels.UnverifiedDrop {
		t.Errorf("drop: opts = %v, err = %v", req.Options.Unverified, err)
	}

	bad := map[string]any{"location": "Rome", "check_in": "2027-03-01", "check_out": "2027-03-03", "unverified": "strict"}
	if _, err = buildHotelSearchRequest(bad); err == nil || !strings.Contains(err.Error(), `unsupported unverified value "strict"`) {
		t.Errorf("err = %v, want the invalid-value refusal", err)
	}
}
