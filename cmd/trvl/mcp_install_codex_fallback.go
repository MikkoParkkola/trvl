package main

import (
	"fmt"
	"os"
	"unicode/utf8"
)

// literalPathProblem says why a path cannot be written as a TOML literal string
// (single quotes), which has no escapes: it only has to be valid UTF-8 and avoid a
// single quote and control characters other than tab. Backslashes (Windows paths)
// and non-ASCII text are fine. "" means the path is safe.
func literalPathProblem(s string) string {
	if !utf8.ValidString(s) {
		return "it is not valid UTF-8; move or rename the executable to a path that is"
	}
	for _, r := range s {
		switch {
		case r == '\'':
			return "it has a single quote"
		case (r < 0x20 && r != '\t') || r == 0x7f:
			return "it has a control character"
		}
	}
	return ""
}

// installCodexFallback is the route when no codex is on PATH. It writes the entry
// only into a missing or zero-byte config; anything already there is refused, and
// nothing in it is read or edited.
func installCodexFallback(cfgPath, binary string, dryRun bool) error {
	if why := literalPathProblem(binary); why != "" {
		return fmt.Errorf("the trvl path %q cannot be written safely into config.toml without the Codex CLI (%s); install the Codex CLI and run this again, or add the entry by hand", binary, why)
	}
	entry := fmt.Sprintf("[mcp_servers.trvl]\ncommand = '%s'\nargs = [\"mcp\"]\n", binary)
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
