package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/MikkoParkkola/trvl"
	"github.com/MikkoParkkola/trvl/internal/skillinstall"
)

// mcpInstallCmd adds trvl to Claude Desktop's MCP configuration file.
//
// This is the single most important friction reducer for non-technical users:
// instead of asking them to find and hand-edit a JSON config file, they run
// one command and trvl installs itself as an MCP server for Claude Desktop.
func mcpInstallCmd() *cobra.Command {
	var (
		client string
		force  bool
		dryRun bool
	)

	cmd := &cobra.Command{
		Use:   "install",
		Short: "Install trvl as an MCP server in your AI client's config",
		Long: `Install trvl into your AI client's MCP configuration automatically.

No JSON editing, no file-path hunting. Just run this command and restart
your client — trvl will appear as an MCP server ready to search flights
and hotels.

By default, installs into Claude Desktop. Use --client to target other
MCP-aware clients:

  trvl mcp install                          # Claude Desktop (default)
  trvl mcp install --client cursor          # Cursor
  trvl mcp install --client claude-code     # Claude Code
  trvl mcp install --client windsurf        # Windsurf
  trvl mcp install --client codex           # OpenAI Codex CLI
  trvl mcp install --client vscode          # VS Code Copilot
  trvl mcp install --client gemini          # Gemini CLI
  trvl mcp install --client amazon-q        # Amazon Q Developer
  trvl mcp install --client zed             # Zed
  trvl mcp install --client lm-studio       # LM Studio
  trvl mcp install --client --list          # show all supported clients
  trvl mcp install --dry-run                # show what would change

--client claude-code also installs the trvl skill as
~/.claude/skills/trvl/SKILL.md. An existing config entry is left alone without
--force; a skill file that differs from this version is never replaced without
--force. With --force both are replaced.
`,
		Aliases: []string{"install-claude-desktop"},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runInstall(client, force, dryRun)
		},
	}

	cmd.Flags().StringVar(&client, "client", "claude-desktop", "MCP client: claude-desktop, cursor, claude-code, windsurf, codex, vscode, gemini, amazon-q, zed, lm-studio")
	cmd.Flags().BoolVar(&force, "force", false, "Rewrite an existing trvl config entry, and replace a differing skill file (claude-code)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Print the planned change without writing the file")

	return cmd
}

// clientConfigPath returns the MCP config file path for the given client.
func clientConfigPath(client string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	switch strings.ToLower(client) {
	case "claude-desktop", "claude":
		switch runtime.GOOS {
		case "darwin":
			return filepath.Join(home, "Library", "Application Support", "Claude", "claude_desktop_config.json"), nil
		case "linux":
			return filepath.Join(home, ".config", "Claude", "claude_desktop_config.json"), nil
		case "windows":
			appdata := os.Getenv("APPDATA")
			if appdata == "" {
				appdata = filepath.Join(home, "AppData", "Roaming")
			}
			return filepath.Join(appdata, "Claude", "claude_desktop_config.json"), nil
		}
	case "cursor":
		return filepath.Join(home, ".cursor", "mcp.json"), nil
	case "claude-code":
		return filepath.Join(home, ".claude.json"), nil
	case "windsurf":
		return filepath.Join(home, ".codeium", "windsurf", "mcp_config.json"), nil
	case "codex":
		return filepath.Join(home, ".codex", "config.toml"), nil
	case "vscode", "vs-code", "copilot":
		return filepath.Join(".vscode", "mcp.json"), nil // workspace-relative
	case "gemini":
		return filepath.Join(home, ".gemini", "settings.json"), nil
	case "amazon-q", "q":
		return filepath.Join(home, ".aws", "amazonq", "mcp.json"), nil
	case "zed":
		switch runtime.GOOS {
		case "darwin":
			return filepath.Join(home, "Library", "Application Support", "Zed", "settings.json"), nil
		default:
			return filepath.Join(home, ".config", "zed", "settings.json"), nil
		}
	case "lm-studio":
		return filepath.Join(home, ".lm-studio", "mcp.json"), nil
	}
	return "", fmt.Errorf("unknown client %q\n\nSupported clients:\n  claude-desktop  Claude Desktop (default)\n  cursor          Cursor\n  claude-code     Claude Code\n  windsurf        Windsurf\n  codex           OpenAI Codex CLI\n  vscode          VS Code Copilot\n  gemini          Gemini CLI\n  amazon-q        Amazon Q Developer\n  zed             Zed\n  lm-studio       LM Studio", client)
}

// trvlBinaryPath returns the absolute path to the currently-running trvl
// binary, so the config points at the exact tool the user just invoked.
func trvlBinaryPath() (string, error) {
	// Prefer argv[0] resolved, then fall back to $PATH lookup.
	if exe, err := os.Executable(); err == nil {
		if abs, err := filepath.Abs(exe); err == nil {
			return abs, nil
		}
	}
	if path, err := exec.LookPath("trvl"); err == nil {
		return filepath.Abs(path)
	}
	return "", fmt.Errorf("cannot locate trvl binary")
}

// mcpConfigKey returns the JSON key name used for MCP server entries in a given client.
// Most clients use "mcpServers", but VS Code Copilot uses "servers", Zed uses "context_servers".
func mcpConfigKey(client string) string {
	switch strings.ToLower(client) {
	case "vscode", "vs-code", "copilot":
		return "servers"
	case "zed":
		return "context_servers"
	default:
		return "mcpServers"
	}
}

// isCodexTOML returns true if the client uses TOML config instead of JSON.
func isCodexTOML(client string) bool {
	return strings.ToLower(client) == "codex"
}

// sameFile reports whether a and b are both existing files and the same file
// (device and inode; links and hard links included). A path that does not exist is
// not the same as anything: writes to it are checked after the fact.
func sameFile(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

// configPlanError marks a failure while reading or planning the config, before
// anything was written: the skill half must not write after one.
// collision is set when the failure is the config file (or its backup) being the
// same file as a skill file.
type configPlanError struct {
	err       error
	collision bool
}

func (e *configPlanError) Error() string { return e.err.Error() }
func (e *configPlanError) Unwrap() error { return e.err }

// applySkillPlan reports and, unless dryRun, performs the skill half. A skill that
// is refused, differs without --force, or fails to write is an error (the exit
// status is non-zero); installed, up to date and replaced are not.
func applySkillPlan(out *bytes.Buffer, p skillinstall.Plan, dryRun bool) error {
	var err error
	switch p.Action {
	case skillinstall.ActionRefused:
		fmt.Fprintf(out, "skill: refused: %s\n", p.Refusal)
		err = fmt.Errorf("skill not installed: %s", p.Refusal)
	case skillinstall.ActionDiffers:
		fmt.Fprintf(out, "skill: %s %s\n", p.Action, p.Path)
		fmt.Fprintln(out, "  the file differs from this version of the skill (older, or edited).")
		fmt.Fprintln(out, "  Rerun with --force to replace it, or move the file away and rerun.")
		err = fmt.Errorf("skill not installed: %s differs from this version", p.Path)
	case skillinstall.ActionUpToDate:
		fmt.Fprintf(out, "skill: %s %s\n", p.Action, p.Path)
	default: // write or replace
		if dryRun {
			fmt.Fprintf(out, "skill: would be %s: %s\n", p.Action, p.Path)
			break
		}
		if applyErr := p.Apply(); applyErr != nil {
			fmt.Fprintf(out, "skill: failed %s\n", p.Path)
			err = fmt.Errorf("skill not installed: %w", applyErr)
			break
		}
		fmt.Fprintf(out, "skill: %s %s\n", p.Action, p.Path)
	}
	if p.Legacy != "" {
		fmt.Fprintf(out, "  note: %s is a second copy of the skill; remove it if you do not want both.\n", p.Legacy)
	}
	if dryRun {
		return nil // a dry run reports what a real run would hit, and exits clean
	}
	return err
}

// runInstall wires trvl into the target client's MCP config and, for Claude Code,
// installs the skill. Both halves are planned before either is applied: a plan
// error stops everything before a write. The config is applied first, then the
// skill; a failed config write still lets the skill install. Each half reports its
// own line, and the exit status is non-zero when either half did not finish.
func runInstall(client string, force, dryRun bool) error {
	cfgPath, err := clientConfigPath(client)
	if err != nil {
		return err
	}
	binary, err := trvlBinaryPath()
	if err != nil {
		return err
	}

	// Codex uses TOML, not JSON.
	if isCodexTOML(client) {
		return runInstallCodexTOML(cfgPath, binary, force, dryRun)
	}

	// The skill half applies to Claude Code only (~/.claude/skills is its folder).
	var skill *skillinstall.Plan
	var protect []string
	if strings.EqualFold(client, "claude-code") {
		home, homeErr := os.UserHomeDir()
		if homeErr != nil {
			return fmt.Errorf("resolve home directory: %w", homeErr)
		}
		plan, planErr := skillinstall.PlanInstall(home, trvl.SkillMarkdown(), force)
		if planErr != nil {
			return planErr
		}
		skill = &plan
		protect = []string{plan.Path, plan.LegacyPath}
	}

	if skill == nil {
		var plain bytes.Buffer
		_, err := installClientConfig(&plain, client, cfgPath, binary, force, dryRun, nil)
		return errors.Join(err, flushOutput(&plain))
	}

	// Each half reports its own lines into buf. The combined success text is held
	// until read-back verification passes: a run that cannot prove the files landed
	// reports only the failure, never "installed". A half that failed on its own
	// reports normally and exits non-zero.
	var buf bytes.Buffer
	backup, cfgErr := installClientConfig(&buf, client, cfgPath, binary, force, dryRun, protect)
	var planErr *configPlanError
	if errors.As(cfgErr, &planErr) {
		if dryRun && planErr.collision {
			// A dry run reports what a real run would hit, and exits clean.
			fmt.Printf("config: refused (planned): %v\nskill: skipped (config refused)\n", cfgErr)
			return nil
		}
		return cfgErr
	}
	skillErr := applySkillPlan(&buf, *skill, dryRun)
	err = errors.Join(cfgErr, skillErr)
	if err == nil && !dryRun {
		if verr := verifyInstall(client, cfgPath, backup, *skill); verr != nil {
			return verr
		}
	}
	return errors.Join(err, flushOutput(&buf))
}

// flushOutput copies the held install report to stdout and returns the write
// error, so a report that could not be shown (closed pipe, full disk) is not lost
// silently.
func flushOutput(buf *bytes.Buffer) error {
	if _, err := buf.WriteTo(os.Stdout); err != nil {
		return fmt.Errorf("write install report: %w", err)
	}
	return nil
}

// verifyInstall reads the files back after the writes. Destinations that did not
// exist when planned cannot be compared by identity, so the proof is the content:
// the config must parse as JSON holding the trvl entry, the backup (when one was
// written) must hold the old config, and the skill path must hold the skill. If one
// write landed on another's file, one of these fails.
func verifyInstall(client, cfgPath string, backup []byte, p skillinstall.Plan) error {
	fail := func(what string, cause error) error {
		return fmt.Errorf("verification failed: %s (config %s, skill %s; they may be the same file): %w", what, cfgPath, p.Path, cause)
	}
	// #nosec G304 -- paths come from the installer's resolved client locations.
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return fail("config not readable", err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		return fail("config is not JSON", err)
	}
	servers, _ := cfg[mcpConfigKey(client)].(map[string]any)
	if _, ok := servers["trvl"]; !ok {
		return fail("config has no trvl entry", errors.New("entry missing"))
	}
	if backup != nil {
		// #nosec G304 -- see above.
		got, err := os.ReadFile(cfgPath + ".trvl.bak")
		if err != nil {
			return fail("backup not readable", err)
		}
		if !bytes.Equal(got, backup) {
			return fail("backup differs from the old config", errors.New("content mismatch"))
		}
	}
	// #nosec G304 -- see above.
	got, err := os.ReadFile(p.Path)
	if err != nil {
		return fail("skill not readable", err)
	}
	if !bytes.Equal(got, trvl.SkillMarkdown()) {
		return fail("skill file does not hold the skill", errors.New("content mismatch"))
	}
	return nil
}

// refuseSameFile returns a collision plan error when dest is an existing file that
// is the same file as one of the protected skill files.
func refuseSameFile(dest string, protect []string) error {
	for _, skillFile := range protect {
		if sameFile(dest, skillFile) {
			return &configPlanError{
				err:       fmt.Errorf("refusing to write %s: it is the same file as the skill file %s", dest, skillFile),
				collision: true,
			}
		}
	}
	return nil
}

// installClientConfig writes trvl into a JSON client config and returns the bytes of
// the backup it wrote (nil when none). An error before the first write is a
// *configPlanError. protect lists skill files the config file and its backup must
// not be the same file as; the check runs before any write, and only for a backup
// that will actually be written. Destinations that do not exist are created
// exclusively, never written through a link.
func installClientConfig(out *bytes.Buffer, client, cfgPath, binary string, force, dryRun bool, protect []string) ([]byte, error) {
	// Identity first: a config that is a skill file would otherwise fail as bad JSON.
	if err := refuseSameFile(cfgPath, protect); err != nil {
		return nil, err
	}
	cfg, existingData, err := loadJSONConfig(cfgPath, force)
	if err != nil {
		return nil, &configPlanError{err: err}
	}

	key := mcpConfigKey(client)

	// Ensure MCP servers section exists.
	servers, _ := cfg[key].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}

	// Check for existing trvl entry.
	if existing, ok := servers["trvl"]; ok && !force {
		if dryRun {
			fmt.Fprintf(out, "trvl is already installed in %s\n  existing: %v\n  would not change (use --force to overwrite)\n", cfgPath, existing)
			return nil, nil
		}
		fmt.Fprintf(out, "trvl is already installed in %s\nUse --force to overwrite.\n", cfgPath)
		return nil, nil
	}

	// The config is written before the skill. A config file (or backup) that is the
	// same file as a skill file would overwrite it, and the skill write would then
	// replace the config, reporting success.
	if len(existingData) > 0 {
		if err := refuseSameFile(cfgPath+".trvl.bak", protect); err != nil {
			return nil, err
		}
		if err := refuseDangling(cfgPath + ".trvl.bak"); err != nil {
			return nil, err
		}
	}
	if err := refuseDangling(cfgPath); err != nil {
		return nil, err
	}

	// Write the trvl entry.
	servers["trvl"] = map[string]any{
		"command": binary,
		"args":    []string{"mcp"},
	}
	cfg[key] = servers

	enc, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode config: %w", err)
	}

	if dryRun {
		fmt.Fprintf(out, "Would write to %s:\n\n%s\n", cfgPath, enc)
		return nil, nil
	}

	// Create parent directory if missing.
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		return nil, fmt.Errorf("create config directory: %w", err)
	}

	// Backup existing file if present. It is written before the config, so a refusal
	// leaves everything as it was.
	var backupData []byte
	if len(existingData) > 0 {
		if err := writeDestination(cfgPath+".trvl.bak", existingData, protect); err != nil {
			if refusal := planRefusal(err); refusal != err {
				return nil, refusal
			}
			return nil, fmt.Errorf("write backup %s: %w", cfgPath+".trvl.bak", err)
		}
		backupData = existingData
	}

	if err := writeDestination(cfgPath, enc, protect); err != nil {
		if refusal := planRefusal(err); refusal != err {
			return backupData, refusal
		}
		return backupData, fmt.Errorf("write config %s: %w", cfgPath, err)
	}

	fmt.Fprintf(out, "Installed trvl as MCP server for %s.\n", client)
	fmt.Fprintf(out, "  config: %s\n", cfgPath)
	fmt.Fprintf(out, "  binary: %s\n", binary)
	fmt.Fprintln(out)
	fmt.Fprintln(out, "Restart your AI client to pick up the change.")
	fmt.Fprintln(out, "Then ask: \"Use trvl to find flights from AMS to BCN next month.\"")
	return backupData, nil
}

// exclusiveCreateError is a refusal to create a destination that is not an
// existing file but whose name is taken (a dangling link, typically).
type exclusiveCreateError struct {
	path string
	err  error
}

func (e *exclusiveCreateError) Error() string {
	if errors.Is(e.err, fs.ErrExist) {
		return fmt.Sprintf("refusing to create %s: %v", e.path, e.err)
	}
	return fmt.Sprintf("create %s: %v", e.path, e.err)
}
func (e *exclusiveCreateError) Unwrap() error { return e.err }

// writeDestination writes data to path. An existing file is opened first and its
// identity is checked on the open handle against protect (so a file swapped in
// after the earlier check is still caught) before it is truncated. A path that is
// not an existing file is created exclusively (O_EXCL): the kernel refuses if
// anything, a dangling link included, already sits at that name, so nothing is
// ever written through a link to elsewhere.
func writeDestination(path string, data []byte, protect []string) error {
	if _, err := os.Stat(path); err == nil {
		// #nosec G304 -- path is one of the installer's resolved client config paths.
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		held, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return err
		}
		for _, skillFile := range protect {
			if other, err := os.Stat(skillFile); err == nil && os.SameFile(held, other) {
				_ = f.Close()
				return &configPlanError{
					err:       fmt.Errorf("refusing to write %s: it is the same file as the skill file %s", path, skillFile),
					collision: true,
				}
			}
		}
		if err := f.Truncate(0); err != nil {
			_ = f.Close()
			return err
		}
		return writeAndClose(f, data)
	}
	// #nosec G304 -- path is one of the installer's resolved client config paths.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return &exclusiveCreateError{path: path, err: err}
	}
	return writeAndClose(f, data)
}

// writeAndClose writes data and closes w exactly once. A failed Close is an error
// when the write itself succeeded: a destination whose data may not have reached
// the disk is not "written".
func writeAndClose(w io.WriteCloser, data []byte) error {
	if err := stageWrite(w, data); err != nil {
		_ = w.Close()
		return err
	}
	return w.Close()
}

// planRefusal turns a refusal from writeDestination (a skill-file collision, or a
// name that is taken) into a *configPlanError; any other error (permissions, a full
// disk) is returned unchanged and is an ordinary write failure.
func planRefusal(err error) error {
	var plan *configPlanError
	if errors.As(err, &plan) {
		return plan
	}
	var ex *exclusiveCreateError
	if errors.As(err, &ex) && errors.Is(ex.err, fs.ErrExist) {
		return &configPlanError{err: err, collision: true}
	}
	return err
}

// refuseDangling reports a name that holds a link to nothing: a real run would
// refuse to create it, so a dry run must say so too.
func refuseDangling(dest string) error {
	if _, err := os.Lstat(dest); err != nil {
		return nil
	}
	if _, err := os.Stat(dest); err != nil {
		return &configPlanError{err: &exclusiveCreateError{path: dest, err: fs.ErrExist}, collision: true}
	}
	return nil
}

func loadJSONConfig(cfgPath string, force bool) (map[string]any, []byte, error) {
	// #nosec G304 -- cfgPath is resolved from the selected supported MCP client
	// to that client's local config location.
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]any{}, nil, nil
		}
		return nil, nil, fmt.Errorf("read config %s: %w", cfgPath, err)
	}
	if len(data) == 0 {
		return map[string]any{}, data, nil
	}

	cfg := map[string]any{}
	if err := json.Unmarshal(data, &cfg); err != nil {
		if force {
			return map[string]any{}, data, nil
		}
		return nil, data, fmt.Errorf("parse existing config %s: %w (fix the file or use --force to overwrite)", cfgPath, err)
	}
	return cfg, data, nil
}

// runInstallCodexTOML writes trvl config in OpenAI Codex's TOML format.
func runInstallCodexTOML(cfgPath, binary string, force, dryRun bool) error {
	// Codex uses: [mcp_servers.trvl]
	// command = "/usr/local/bin/trvl"
	// args = ["mcp"]
	entry := fmt.Sprintf("\n[mcp_servers.trvl]\ncommand = %q\nargs = [\"mcp\"]\n", binary)

	// #nosec G304 -- cfgPath is the resolved local Codex config path.
	existing, _ := os.ReadFile(cfgPath)
	content := string(existing)

	if strings.Contains(content, "[mcp_servers.trvl]") && !force {
		if dryRun {
			fmt.Printf("trvl is already in %s (use --force to overwrite)\n", cfgPath)
			return nil
		}
		fmt.Printf("trvl is already installed in %s\nUse --force to overwrite.\n", cfgPath)
		return nil
	}

	if dryRun {
		fmt.Printf("Would append to %s:\n%s\n", cfgPath, entry)
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}

	// Backup existing.
	if len(existing) > 0 {
		// #nosec G703 -- cfgPath is one of the installer's resolved client config
		// paths; the fixed suffix cannot escape its directory.
		_ = os.WriteFile(cfgPath+".trvl.bak", existing, 0o600)
	}

	// #nosec G304 -- cfgPath is the resolved local Codex config path; 0600 keeps
	// any adjacent client settings owner-only.
	f, err := os.OpenFile(cfgPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open config %s: %w", cfgPath, err)
	}
	defer func() { _ = f.Close() }()

	if _, err := f.WriteString(entry); err != nil {
		return fmt.Errorf("write config %s: %w", cfgPath, err)
	}

	fmt.Printf("Installed trvl as MCP server for Codex.\n")
	fmt.Printf("  config: %s\n", cfgPath)
	fmt.Printf("  binary: %s\n", binary)
	return nil
}
