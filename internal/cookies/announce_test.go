package cookies

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/consent"
)

// captureStderr points os.Stderr at a file for the rest of the test. The
// cookie notice goes to stderr itself, not through the logger (MIK-9169,
// round 3), so this file is what the tests read. Its path also lets the fake
// nab below ask "was the notice already on stderr when I ran?", which is the
// ordering under test.
func captureStderr(t *testing.T) (path string, read func() string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "stderr")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = f
	t.Cleanup(func() { os.Stderr = old; _ = f.Close() })
	return path, func() string {
		raw, _ := os.ReadFile(path)
		return string(raw)
	}
}

const noticeMark = "about to read your browser's cookie store"

// TestCookieReadIsAnnouncedBeforeTheHelperStarts is the half of #521 the env var
// does not answer.
//
// The opt-out only helps someone who already knows it exists. Everything else
// about this read is silent: it begins from an ordinary search, it reaches a
// local credential store, and on macOS it can raise a Keychain prompt that never
// mentions trvl. So the requirement is not merely that a notice exists, but that
// it precedes the helper process -- a disclosure printed after the prompt has
// appeared discloses nothing.
//
// Ordering is proven at the seam rather than by inspecting timestamps: the fake
// nab on PATH records whether the notice marker was already on disk when it ran.
// Moving the announcement below safeexec.Output leaves the notice present and
// this assertion failing, which is the point.
func TestCookieReadIsAnnouncedBeforeTheHelperStarts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake nab is a shell script")
	}

	dir := t.TempDir()
	notice, readStderr := captureStderr(t)
	ran := filepath.Join(dir, "nab-ran")
	sawNotice := filepath.Join(dir, "nab-saw-notice")

	// `: > file` and not `touch`: PATH below holds only this directory, so the
	// fake nab cannot call any external program. `-s` asks whether stderr
	// already holds the notice when the helper starts.
	script := "#!/bin/sh\n" +
		"if [ -s " + notice + " ]; then : > " + sawNotice + "; fi\n" +
		": > " + ran + "\n" +
		"exit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "nab"), []byte(script), 0o755); err != nil {
		t.Fatalf("writing the fake nab: %v", err)
	}
	t.Setenv("PATH", dir)
	useNabPath(t, filepath.Join(dir, "nab"))
	t.Setenv(DisableEnv, "")

	resetCookieCache()
	if _, err := extractViaNab(context.Background(), "brave", "thetrainline.com"); err != nil {
		t.Fatalf("extractViaNab with a fake nab on PATH: %v", err)
	}

	if _, err := os.Stat(ran); err != nil {
		t.Fatal("the fake nab never ran, so this test proves nothing about ordering")
	}
	if _, err := os.Stat(sawNotice); err != nil {
		t.Error("the cookie-store read started before the user was told it would; " +
			"the notice must precede the helper, not follow it")
	}

	got := readStderr()
	if n := strings.Count(got, noticeMark); n != 1 {
		t.Fatalf("got %d cookie-read notices on stderr, want exactly 1: %q", n, got)
	}
	// The domain, so the user knows which site prompted it, and the variable,
	// so the notice is actionable rather than merely informative. A disclosure
	// that does not say how to refuse leaves the user exactly where #521 found
	// them. It is on stderr itself, so no log level can drop it.
	for _, want := range []string{"thetrainline.com", consent.CookiesEnv} {
		if !strings.Contains(got, want) {
			t.Errorf("the notice does not mention %q; it reads: %s", want, got)
		}
	}
}

// TestCookieReadNoticeIsSaidOnceAndNotAtAllOnADecline pins the two ways the
// notice itself becomes a defect.
//
// Repeated for one site, it is noise: a WAF challenge fires for every property
// in a result set. The operator's rule (MIK-9169) is one notice per site, kept
// across runs on the machine. Emitted on a decline, it is
// worse than noise -- it announces a read that did not happen, which is the
// disclosure the opt-out exists to prevent.
func TestCookieReadNoticeIsSaidOnceAndNotAtAllOnADecline(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake nab is a shell script")
	}

	dir := t.TempDir()
	script := "#!/bin/sh\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "nab"), []byte(script), 0o755); err != nil {
		t.Fatalf("writing the fake nab: %v", err)
	}
	t.Setenv("PATH", dir)
	useNabPath(t, filepath.Join(dir, "nab"))

	t.Run("once per site across browsers", func(t *testing.T) {
		_, readStderr := captureStderr(t)

		t.Setenv(DisableEnv, "")
		resetCookieCache()
		// MIK-9169: once per site, not once per process. Two sites of their
		// own (no other test reads them), each read by two browsers.
		for _, d := range []string{"notice-one.invalid", "notice-two.invalid"} {
			for _, b := range []string{"brave", "chrome"} {
				_, _ = extractViaNab(context.Background(), b, d)
			}
		}
		if n := strings.Count(readStderr(), noticeMark); n != 2 {
			t.Errorf("got %d notices for 2 sites across 4 reads, want 2", n)
		}
	})

	t.Run("silent on a decline", func(t *testing.T) {
		_, readStderr := captureStderr(t)

		t.Setenv(DisableEnv, "1")
		resetCookieCache()
		_, _ = extractViaNab(context.Background(), "brave", "thetrainline.com")
		if n := strings.Count(readStderr(), noticeMark); n != 0 {
			t.Errorf("got %d notices after an explicit decline, want 0", n)
		}
	})
}
