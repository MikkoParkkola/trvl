package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"runtime"
	"strings"
	"testing"
)

// MIK-11425, Codex (TOML) path. There is no TOML parser in the module, so "the
// result parses" is checked as: no table is declared twice and every header that
// is not inside a multi-line string is accounted for.

func codexFixture(t *testing.T) (cfg, bak string) {
	t.Helper()
	setInstallTestHome(t)
	cfg = installConfigPath(t, "codex")
	return cfg, cfg + ".trvl.bak"
}

// tomlHeaders returns the table headers of content, skipping lines inside
// multi-line strings.
func tomlHeaders(content string) []string {
	var headers []string
	inString := ""
	for _, line := range strings.Split(content, "\n") {
		if inString != "" {
			if strings.Contains(line, inString) {
				inString = ""
			}
			continue
		}
		trimmed := strings.TrimSpace(line)
		for _, q := range []string{`"""`, `'''`} {
			if strings.Count(trimmed, q) == 1 {
				inString = q
			}
		}
		if strings.HasPrefix(trimmed, "[") && !strings.HasPrefix(trimmed, "[[") && strings.HasSuffix(trimmed, "]") && inString == "" {
			headers = append(headers, trimmed)
		}
	}
	return headers
}

func isTrvlTable(h string) bool {
	h = strings.ReplaceAll(h, `"`, "")
	h = strings.ReplaceAll(h, `'`, "")
	h = strings.ReplaceAll(h, " ", "")
	return h == "[mcp_servers.trvl]" || strings.HasPrefix(h, "[mcp_servers.trvl.")
}

func TestPublishCodex_BackupThatIsTheConfigIsRefused(t *testing.T) {
	cfg, bak := codexFixture(t)
	old := []byte("model = \"x\"\n")
	writeInstallFile(t, cfg, old)
	if err := os.Link(cfg, bak); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	var err error
	out := captureStdout(t, func() { err = runInstall("codex", false, false) })
	if err == nil {
		t.Fatalf("expected a refusal, got success:\n%s", out)
	}
	if got, _ := os.ReadFile(cfg); string(got) != string(old) {
		t.Errorf("config changed: %q", got)
	}
}

func TestPublishCodex_BackupIsAlways0600(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX mode bits are not meaningful on Windows")
	}
	cfg, bak := codexFixture(t)
	writeInstallFile(t, cfg, []byte("model = \"x\"\n"))
	writeInstallFile(t, bak, []byte("older backup"))
	if err := os.Chmod(bak, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runInstall("codex", false, false); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(bak); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("backup mode = %v (%v), want 0600", info.Mode().Perm(), err)
	}
}

// A config that exists but cannot be read must stop the install: appending to a
// file whose content is unknown (and skipping its backup) loses the safety net.
func TestPublishCodex_UnreadableConfigAbortsTheInstall(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions and a non-root user")
	}
	cfg, bak := codexFixture(t)
	fixture := "model = \"x\"\n"
	writeInstallFile(t, cfg, []byte(fixture))
	if err := os.Chmod(cfg, 0o200); err != nil { // writable, not readable
		t.Fatal(err)
	}
	err := runInstall("codex", false, false)
	if err == nil {
		t.Error("expected the unreadable config to abort the install")
	} else if !strings.Contains(err.Error(), "read config") || !errors.Is(err, fs.ErrPermission) {
		t.Errorf("the error must name the denied read, got %v", err)
	}
	if _, statErr := os.Stat(bak); !os.IsNotExist(statErr) {
		t.Errorf("a backup appeared although nothing could be read (%v)", statErr)
	}
	if err := os.Chmod(cfg, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(cfg); string(got) != fixture {
		t.Errorf("the config changed: %q", got)
	}
}

// A forced reinstall leaves exactly one trvl table, repairs configs broken by the
// old duplicate append, and keeps unrelated settings (including a header-like
// string inside unrelated content) untouched.
func TestPublishCodex_ForcedReinstallConsolidatesTrvlTables(t *testing.T) {
	cfg, _ := codexFixture(t)
	unrelated := "model = \"x\"\n\n[other]\na = 1\nnote = \"\"\"\n[mcp_servers.trvl]\nnot a table\n\"\"\"\n"
	existing := unrelated +
		"\n[mcp_servers.trvl]\ncommand = \"old\"\nargs = [\"mcp\"]\n" +
		"\n[mcp_servers.\"trvl\".env]\nKEY = \"v\"\n" +
		"\n[mcp_servers.trvl]\ncommand = \"older\"\nargs = [\"mcp\"]\n"
	writeInstallFile(t, cfg, []byte(existing))

	if err := runInstall("codex", true, false); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(cfg)
	bin, err := trvlBinaryPath()
	if err != nil {
		t.Fatal(err)
	}
	// The whole document is known: the unrelated content, then one fresh trvl table.
	want := unrelated + "\n" + fmt.Sprintf("\n[mcp_servers.trvl]\ncommand = %q\nargs = [\"mcp\"]\n", bin)
	if string(got) != want {
		t.Errorf("the output differs from the expected document:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	trvlTables := 0
	for _, h := range tomlHeaders(string(got)) {
		if isTrvlTable(h) {
			trvlTables++
		}
	}
	if trvlTables != 1 {
		t.Errorf("want exactly one trvl table, got %d:\n%s", trvlTables, got)
	}
}
