package main

import (
	"strings"
	"testing"
)

func TestShippedProviderNoticeNamesTheRisk(t *testing.T) {
	for _, want := range []string{"robots.txt", "terms", "responsibility"} {
		if !strings.Contains(shippedProviderNotice, want) {
			t.Errorf("enable notice lacks %q", want)
		}
	}
}
