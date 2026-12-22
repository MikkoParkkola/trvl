package main

import (
	"os"
	"strings"
	"testing"
)

// The multi-city capability passes the return date to the CLI, as the second
// --dates value, so a capability caller's flight home is priced on its day.
func TestMIK11533_MultiCityCapabilityPassesTheReturnDate(t *testing.T) {
	raw, err := os.ReadFile("../../capabilities/trvl_optimize_multi_city.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `- "{depart_date},{return_date}"`) {
		t.Errorf("capability args do not pass both dates to --dates:\n%s", raw)
	}
}
