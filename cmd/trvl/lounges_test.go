package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/lounges"
	"github.com/MikkoParkkola/trvl/internal/preferences"
)

func TestLoungesCmd_Shape(t *testing.T) {
	cmd := loungesCmd()
	if want := "lounges AIRPORT"; cmd.Use != want {
		t.Errorf("loungesCmd Use = %q, want %q", cmd.Use, want)
	}
	if cmd.ValidArgsFunction == nil {
		t.Error("loungesCmd completes no airport")
	}
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	cmd.SetArgs([]string{})
	if err := cmd.Execute(); err == nil {
		t.Error("no airport given, and no error")
	}
}

func TestPrintLoungesTable(t *testing.T) {
	out := captureStdout(t, func() {
		_ = printLoungesTable(&lounges.SearchResult{
			Airport: "HEL", Count: 1, OtherPlaces: 2, Source: "prioritypass.com/x",
			ReadAt:  time.Date(2026, 12, 29, 6, 0, 0, 0, time.UTC),
			Lounges: []lounges.Lounge{{Name: "Plaza Lounge", Terminal: "Terminal 2", OpenHours: "05:00-22:00"}},
		})
	})
	for _, want := range []string{"Plaza Lounge", "Terminal 2", "05:00-22:00", "Priority Pass: 2", "prioritypass.com/x", "2026-12-29 06:00", lounges.NotCovered} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	out = captureStdout(t, func() { _ = printLoungesTable(&lounges.SearchResult{Airport: "QQQ"}) })
	if !strings.Contains(out, "Priority Pass lists no lounge at QQQ") || strings.Contains(out, "Source:") {
		t.Errorf("the empty answer reads:\n%s", out)
	}
}

// Only a saved Priority Pass turns the lounge filter of find on by itself, so
// a new user loses no connection to it.
func TestHoldsPriorityPass(t *testing.T) {
	for _, tc := range []struct {
		cards []string
		want  bool
	}{
		{nil, false},
		{[]string{"Diners Club"}, false},
		{[]string{"PP"}, true},
		{[]string{"Diners Club", " priority pass "}, true},
	} {
		home := t.TempDir()
		setTestHome(t, home)
		prefs := preferences.Default()
		prefs.LoungeCards = tc.cards
		if err := preferences.SaveTo(filepath.Join(home, ".trvl", "preferences.json"), prefs); err != nil {
			t.Fatal(err)
		}
		if got := holdsPriorityPass(); got != tc.want {
			t.Errorf("cards %q: %v, want %v", tc.cards, got, tc.want)
		}
	}
}
