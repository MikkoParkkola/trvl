package main

import (
	"encoding/json"
	"errors"
	"fmt"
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

// sameFileIdentity reports whether a and b are the same file, decided by identity
// and not by spelling: both paths are resolved through links (dangling ones, and
// links in any parent directory, included) and compared; where both files exist
// they are also compared by device and inode, which covers hard links.
func sameFileIdentity(a, b string) bool {
	ra, rb := landingPath(a), landingPath(b)
	if ra == rb {
		return true
	}
	ia, errA := os.Stat(ra)
	ib, errB := os.Stat(rb)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

// landingPath is where a write to path would land: the deepest existing ancestor
// is resolved with EvalSymlinks (a dangling link is followed by hand), and the
// components that do not exist yet are appended unchanged.
func landingPath(path string) string {
	path = filepath.Clean(path)
	for hops := 0; hops < 40; hops++ {
		cur, missing := path, []string(nil)
		for {
			if _, err := os.Lstat(cur); err == nil {
				break
			}
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			missing = append(missing, filepath.Base(cur))
			cur = parent
		}
		join := func(base string) string {
			for i := len(missing) - 1; i >= 0; i-- {
				base = filepath.Join(base, missing[i])
			}
			return filepath.Clean(base)
		}
		if info, err := os.Lstat(cur); err == nil && info.Mode()&os.ModeSymlink != 0 {
			dest, readErr := os.Readlink(cur)
			if readErr != nil {
				return join(cur)
			}
			if !filepath.IsAbs(dest) {
				dest = filepath.Join(filepath.Dir(cur), dest)
			}
			path = join(dest)
			continue
		}
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			return join(real)
		}
		return join(cur)
	}
	return path
}

// configPlanError marks a failure while reading or planning the config, before
// anything was written: the skill half must not write after one.
type configPlanError struct{ err error }

func (e *configPlanError) Error() string { return e.err.Error() }
func (e *configPlanError) Unwrap() error { return e.err }

// applySkillPlan reports and, unless dryRun, performs the skill half. A skill that
// is refused, differs without --force, or fails to write is an error (the exit
// status is non-zero); installed, up to date and replaced are not.
func applySkillPlan(p skillinstall.Plan, dryRun bool) error {
	var err error
	switch p.Action {
	case skillinstall.ActionRefused:
		fmt.Printf("skill: refused: %s\n", p.Refusal)
		err = fmt.Errorf("skill not installed: %s", p.Refusal)
	case skillinstall.ActionDiffers:
		fmt.Printf("skill: %s %s\n", p.Action, p.Path)
		fmt.Println("  the file differs from this version of the skill (older, or edited).")
		fmt.Println("  Rerun with --force to replace it, or move the file away and rerun.")
		err = fmt.Errorf("skill not installed: %s differs from this version", p.Path)
	case skillinstall.ActionUpToDate:
		fmt.Printf("skill: %s %s\n", p.Action, p.Path)
	default: // write or replace
		if dryRun {
			fmt.Printf("skill: would be %s: %s\n", p.Action, p.Path)
			break
		}
		if applyErr := p.Apply(); applyErr != nil {
			fmt.Printf("skill: failed %s\n", p.Path)
			err = fmt.Errorf("skill not installed: %w", applyErr)
			break
		}
		fmt.Printf("skill: %s %s\n", p.Action, p.Path)
	}
	if p.Legacy != "" {
		fmt.Printf("  note: %s is a second copy of the skill; remove it if you do not want both.\n", p.Legacy)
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
	if strings.EqualFold(client, "claude-code") {
		home, homeErr := os.UserHomeDir()
		if homeErr != nil {
			return fmt.Errorf("resolve home directory: %w", homeErr)
		}
		plan, planErr := skillinstall.PlanInstall(home, trvl.SkillMarkdown(), force)
		if planErr != nil {
			return planErr
		}
		// The config file and its backup are written before the skill. If either is
		// the same file as a skill file, the config write would create or overwrite
		// it and the skill write would then replace it, reporting success. Refuse
		// before any write. In a dry run the refusal is part of the plan.
		for _, dest := range []string{cfgPath, cfgPath + ".trvl.bak"} {
			for _, skillFile := range []string{plan.Path, plan.LegacyPath} {
				if !sameFileIdentity(dest, skillFile) {
					continue
				}
				collision := fmt.Errorf("refusing to write %s: it is the same file as the skill file %s", dest, skillFile)
				if !dryRun {
					return collision
				}
				fmt.Printf("config: refused (planned): %v\n", collision)
				return applySkillPlan(plan, true)
			}
		}
		skill = &plan
	}

	cfgErr := installClientConfig(client, cfgPath, binary, force, dryRun)
	var planErr *configPlanError
	if skill == nil || errors.As(cfgErr, &planErr) {
		return cfgErr
	}
	return errors.Join(cfgErr, applySkillPlan(*skill, dryRun))
}

// installClientConfig writes trvl into a JSON client config. An error before the
// first write is a *configPlanError.
func installClientConfig(client, cfgPath, binary string, force, dryRun bool) error {
	cfg, existingData, err := loadJSONConfig(cfgPath, force)
	if err != nil {
		return &configPlanError{err}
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
			fmt.Printf("trvl is already installed in %s\n  existing: %v\n  would not change (use --force to overwrite)\n", cfgPath, existing)
			return nil
		}
		fmt.Printf("trvl is already installed in %s\nUse --force to overwrite.\n", cfgPath)
		return nil
	}

	// Write the trvl entry.
	servers["trvl"] = map[string]any{
		"command": binary,
		"args":    []string{"mcp"},
	}
	cfg[key] = servers

	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}

	if dryRun {
		fmt.Printf("Would write to %s:\n\n%s\n", cfgPath, out)
		return nil
	}

	// Create parent directory if missing.
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}

	// Backup existing file if present.
	if len(existingData) > 0 {
		backup := cfgPath + ".trvl.bak"
		_ = os.WriteFile(backup, existingData, 0o600)
	}

	if err := os.WriteFile(cfgPath, out, 0o600); err != nil {
		return fmt.Errorf("write config %s: %w", cfgPath, err)
	}

	fmt.Printf("Installed trvl as MCP server for %s.\n", client)
	fmt.Printf("  config: %s\n", cfgPath)
	fmt.Printf("  binary: %s\n", binary)
	fmt.Println()
	fmt.Println("Restart your AI client to pick up the change.")
	fmt.Println("Then ask: \"Use trvl to find flights from AMS to BCN next month.\"")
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
