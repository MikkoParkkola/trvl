package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/preferences"
)

func TestPrefsSetHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	if _, err := airportArg("origin", "home"); err == nil || !strings.Contains(err.Error(), "trvl prefs set home") {
		t.Errorf("nothing saved: %v, want the command that saves it", err)
	}
	out := captureStdout(t, func() {
		if err := runPrefsSet(nil, []string{"home", "Helsinki"}); err != nil {
			t.Fatal(err)
		}
	})
	if out != "Set home = HEL (Helsinki Vantaa Airport, FI)\n" {
		t.Errorf("printed %q", out)
	}
	if err := runPrefsSet(nil, []string{"home", "xx"}); err == nil {
		t.Error("a name that is no airport was saved")
	}
	if code, err := airportArg("origin", "home"); err != nil || code != "HEL" {
		t.Errorf("home = %q, %v, want HEL", code, err)
	}
}

// Setup used to save Helsinki for everyone who pressed Enter.
func TestSetupInventsNoHomeAirport(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	pressEnter := false
	run := func(flag string) error {
		stdin, stdout := makeFakeStdin(t, ""), makeFakeStdout(t)
		defer func() { _ = stdin.Close(); _ = stdout.Close() }()
		return runSetup(setupConfig{nonInteractive: !pressEnter, homeFlag: flag, stdin: stdin, stdout: stdout, mcpClient: "claude-desktop"})
	}
	for flag, want := range map[string]string{"": "", "Tallinn": "TLL"} {
		if err := preferences.Save(preferences.Default()); err != nil {
			t.Fatal(err)
		}
		if err := run(flag); err != nil {
			t.Fatal(err)
		}
		p, err := preferences.Load()
		if err != nil {
			t.Fatal(err)
		}
		if p.HomeAirport() != want {
			t.Errorf("--home %q saved %q, want %q", flag, p.HomeAirport(), want)
		}
	}
	// A name saved long ago that is several airports: setup leaves it alone, and
	// using it names the airports to choose from.
	p := preferences.Default()
	p.HomeAirports = []string{"London"}
	if err := preferences.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := run(""); err != nil {
		t.Errorf("setup without --home refused the saved home: %v", err)
	}
	if _, err := airportArg("origin", "home"); err == nil || !strings.Contains(err.Error(), "LHR") {
		t.Errorf("home = London: %v, want its airports named", err)
	}
	// A preferences file that cannot be read is said as that.
	if err := os.WriteFile(filepath.Join(home, ".trvl", "preferences.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := airportArg("origin", "home"); err == nil || strings.Contains(err.Error(), "no home airport is saved") {
		t.Errorf("broken preferences: %v, want the read error", err)
	}
	if err := preferences.Save(preferences.Default()); err != nil {
		t.Fatal(err)
	}
	if err := run("xx"); err == nil {
		t.Error("--home xx was accepted")
	}
	pressEnter = true
	if err := run("London"); err == nil {
		t.Error("--home London was accepted in the wizard")
	}
}
