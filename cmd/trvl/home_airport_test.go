package main

import (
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
	if out != "Set home = HEL\n" {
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
	run := func(flag string) error {
		stdin, stdout := makeFakeStdin(t, ""), makeFakeStdout(t)
		defer func() { _ = stdin.Close(); _ = stdout.Close() }()
		return runSetup(setupConfig{nonInteractive: true, homeFlag: flag, stdin: stdin, stdout: stdout, mcpClient: "claude-desktop"})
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
	if err := run("xx"); err == nil {
		t.Error("--home xx was accepted")
	}
}
