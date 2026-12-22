package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// runInstallCodex installs trvl for the Codex CLI: through `codex mcp add` when the
// CLI is on PATH, otherwise by writing the entry into a missing or empty config.
func runInstallCodex(cfgPath string, force, dryRun bool) error {
	binary, err := installBinaryPath()
	if err != nil {
		return err
	}
	codexPath, lookErr := exec.LookPath("codex")
	switch {
	case lookErr == nil:
		return installViaCodex(codexPath, cfgPath, binary, force, dryRun)
	case errors.Is(lookErr, exec.ErrNotFound):
		// LookPath also says "not found" for a codex that is there but cannot run.
		if broken := codexOnPathThatCannotRun(); broken != "" {
			return fmt.Errorf("cannot use %s: it is on PATH but is not an executable file", broken)
		}
		return installCodexFallback(cfgPath, binary, dryRun)
	default:
		// Found, but not usable (for example only in the current directory): say so.
		return fmt.Errorf("cannot use the codex found on PATH: %w", lookErr)
	}
}

// codexOnPathThatCannotRun returns the first PATH entry named codex that LookPath
// looked at and rejected as a file: a regular file without an execute bit, or a link
// whose target is missing. Directories (and links to them) are no candidates, as in
// every shell. It reads PATH the way LookPath does: an empty component is the
// current directory. On Windows LookPath rejects only directories, so there is
// nothing to find and the result is "".
func codexOnPathThatCannotRun() string {
	if runtime.GOOS == "windows" {
		return ""
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			dir = "."
		}
		p := filepath.Join(dir, "codex")
		// #nosec G703 -- Lstat and Stat only ask what a PATH entry named codex is; nothing is read or written.
		if _, err := os.Lstat(p); err != nil {
			continue
		}
		// #nosec G703 -- same question, following links.
		info, err := os.Stat(p)
		switch {
		case err != nil:
			return p // a dangling link
		case info.IsDir():
			continue
		case info.Mode().IsRegular() && info.Mode().Perm()&0o111 == 0:
			return p
		}
	}
	return ""
}

// codexBackup validates the backup destination for a config that has bytes: one backup
// rule for every client, beside the path the user asked for. Nil when nothing needs
// backing up. The dry run and the publish step share it, so both refuse alike.
func codexBackup(cfg destination, before []byte, cfgPath string) (*destination, error) {
	if len(before) == 0 {
		return nil, nil
	}
	d, err := validateBackup(cfgPath+".trvl.bak", cfg, nil)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// publishCodexConfig puts content in place of the live Codex config (backing up what
// was there when it had bytes) and reports the result.
func publishCodexConfig(cfg destination, content, before []byte, cfgPath, binary, route string) error {
	bak, err := codexBackup(cfg, before, cfgPath)
	if err != nil {
		return err
	}
	dir := filepath.Dir(cfgPath)
	if mkErr := os.MkdirAll(dir, 0o700); mkErr != nil {
		return fmt.Errorf("cannot create %s: %w", dir, mkErr)
	}
	warns, pubErr := publishFiles(cfg, content, before, bak, before)
	if pubErr != nil {
		return pubErr
	}
	for i := range warns {
		fmt.Println("warning:", warns[i])
	}
	fmt.Printf("Installed trvl for Codex%s.\n  config: %s\n  binary: %s\n", route, cfgPath, binary)
	if bak != nil {
		fmt.Printf("  backup: %s (the config as it was before)\n", cfgPath+".trvl.bak")
	}
	return nil
}

// installViaCodex copies the live config into a fresh temporary home, lets Codex edit
// that copy, and publishes the result over the live config only when Codex succeeded
// and still lists trvl. A failed or timed-out Codex cannot touch the live config.
func installViaCodex(codexPath, cfgPath, binary string, force, dryRun bool) error {
	cfgDest, err := validateDestination(cfgPath, nil)
	if err != nil {
		return err
	}
	afterValidate()
	var snapshot []byte
	if cfgDest.exists {
		var readErr error
		// The validated, resolved file is the one read, not the requested name again.
		// #nosec G304 -- cfgDest.path is the resolved local Codex config path.
		if snapshot, readErr = os.ReadFile(cfgDest.path); readErr != nil {
			return fmt.Errorf("cannot read %s: %w", cfgPath, readErr)
		}
	}
	tmp, err := os.MkdirTemp("", "trvl-codex-")
	if err != nil {
		return fmt.Errorf("create a temporary Codex home: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if cfgDest.exists {
		// #nosec G703 -- tmp is the fresh directory os.MkdirTemp created above.
		if wErr := os.WriteFile(filepath.Join(tmp, "config.toml"), snapshot, 0o600); wErr != nil {
			return fmt.Errorf("copy the config into the temporary Codex home: %w", wErr)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), codexDeadline)
	defer cancel()
	names, err := codexServers(ctx, codexPath, tmp)
	if err != nil {
		return err
	}
	if hasName(names, "trvl") && !force {
		fmt.Printf("trvl is already installed in %s (use --force to replace it)\n", cfgPath)
		return nil
	}

	addArgs := []string{"mcp", "add", "trvl", "--", binary, "mcp"}
	if dryRun {
		if _, bakErr := codexBackup(cfgDest, snapshot, cfgPath); bakErr != nil {
			return bakErr
		}
		if hasName(names, "trvl") {
			fmt.Printf("Would replace the existing trvl entry in %s.\n", cfgPath)
		} else {
			fmt.Printf("Would add the trvl entry to %s.\n", cfgPath)
		}
		fmt.Printf("Would run, with CODEX_HOME pointing at a temporary copy of %s:\n  %s", cfgPath, codexPath)
		for _, a := range addArgs {
			fmt.Printf(" %q", a)
		}
		fmt.Println()
		return nil
	}
	if _, addErr := codexRunner(ctx, codexPath, tmp, addArgs...); addErr != nil {
		return addErr
	}
	after, err := codexServers(ctx, codexPath, tmp)
	if err != nil {
		return err
	}
	if why := launchProblem(after, "trvl", binary, []string{"mcp"}); why != "" {
		return fmt.Errorf("codex mcp add reported success but codex mcp list --json %s (wanted %q with [\"mcp\"]); %s was not changed", why, binary, cfgPath)
	}
	// #nosec G304 -- the file is inside the temporary Codex home created above.
	result, err := os.ReadFile(filepath.Join(tmp, "config.toml"))
	if err != nil {
		return fmt.Errorf("read the config Codex wrote: %w", err)
	}
	return publishCodexConfig(cfgDest, result, snapshot, cfgPath, binary, " (via codex mcp add)")
}
