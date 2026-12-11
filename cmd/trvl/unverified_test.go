package main

import (
	"strings"
	"testing"
)

func TestHotelsCmd_UnverifiedFlag(t *testing.T) {
	if hotelsCmd().Flags().Lookup("unverified") == nil {
		t.Fatal("hotels is missing --unverified")
	}
	cmd := hotelsCmd()
	cmd.SetArgs([]string{"Rome", "--checkin", "2027-03-01", "--checkout", "2027-03-03", "--unverified", "strict"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), `unsupported unverified value "strict"`) {
		t.Fatalf("err = %v, want the invalid-value refusal", err)
	}
}
