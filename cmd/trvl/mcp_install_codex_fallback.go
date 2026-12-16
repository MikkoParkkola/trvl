package main

import (
	"fmt"
	"os"
)

// safeInTOMLString reports whether a path can sit inside a TOML basic string with no
// escaping: printable ASCII, no double quote, no backslash.
func safeInTOMLString(s string) bool {
	for _, r := range s {
		if r < 0x20 || r > 0x7e || r == '"' || r == '\\' {
			return false
		}
	}
	return true
}

// installCodexFallback is the route when no codex is on PATH. It writes the entry
// only into a missing or zero-byte config; anything already there is refused, and
// nothing in it is read or edited.
func installCodexFallback(cfgPath, binary string, dryRun bool) error {
	if !safeInTOMLString(binary) {
		return fmt.Errorf("the trvl path %q cannot be written safely into config.toml without the Codex CLI (it has a quote, a backslash or a character outside printable ASCII); install the Codex CLI and run this again, or add the entry by hand", binary)
	}
	entry := fmt.Sprintf("[mcp_servers.trvl]\ncommand = \"%s\"\nargs = [\"mcp\"]\n", binary)
	cfgDest, err := validateDestination(cfgPath, nil)
	if err != nil {
		return err
	}
	afterValidate()
	if cfgDest.exists {
		info, statErr := os.Stat(cfgDest.path)
		if statErr != nil {
			return fmt.Errorf("check %s: %w", cfgPath, statErr)
		}
		if info.Size() > 0 {
			return fmt.Errorf("%s already has content and the Codex CLI is not on PATH, so trvl will not edit it. Add this entry by hand:\n\n%s\nOr install the Codex CLI, which updates the file in place", cfgPath, entry)
		}
	}
	if dryRun {
		fmt.Printf("Would write to %s:\n%s", cfgPath, entry)
		return nil
	}
	return publishCodexConfig(cfgDest, []byte(entry), nil, cfgPath, binary, "")
}
