package testutil

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// probeGuardExempt lists live probes that classify provider errors with their
// own typed checks instead of the shared transient helpers. Each entry needs a
// reason; keep it short.
var probeGuardExempt = map[string]string{
	// Asserts on typed Wizz error classes (ErrWizzVersionRotated,
	// ErrWizzBlocked, ErrWizzMarketRejected) and their fix-hint codes.
	"internal/flights/wizzair_probe_test.go": "typed Wizz error classes",
}

// probeGuardMarkers are the shared helpers that route a live-probe error
// through the transient classification.
var probeGuardMarkers = []string{
	"SkipIfTransient(",
	"IsTransientProbeErr(",
	"IsTransientMsg(",
	"RetryTransient(",
	"probeBaseline(", // internal/flights probe helper built on the above
	"throttle.check(",
	"checkResponse(", // internal/flights raw-response helper (#737)
}

// liveProbeTests returns the top-level Test functions in src whose body calls
// RequireLiveProbe.
func liveProbeTests(filename string, src []byte) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), filename, src, 0)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Body == nil || !strings.HasPrefix(fn.Name.Name, "Test") {
			continue
		}
		found := false
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				switch f := call.Fun.(type) {
				case *ast.SelectorExpr:
					found = found || f.Sel.Name == "RequireLiveProbe"
				case *ast.Ident:
					found = found || f.Name == "RequireLiveProbe"
				}
			}
			return !found
		})
		if found {
			names = append(names, fn.Name.Name)
		}
	}
	return names, nil
}

// misnamedProbes lists live-probe tests the nightly `-run Probe` selector
// (which matches test names) would never run.
func misnamedProbes(names []string) []string {
	var bad []string
	for _, n := range names {
		if !strings.Contains(n, "Probe") {
			bad = append(bad, n)
		}
	}
	return bad
}

func TestLiveProbeGuardFindsMisnamedProbe(t *testing.T) {
	src := []byte(`package x
func TestGood(t *testing.T) { testutil.RequireLiveProbe(t) }
func TestProbeFine(t *testing.T) { testutil.RequireLiveProbe(t) }
func TestOffline(t *testing.T) {}
`)
	names, err := liveProbeTests("x_test.go", src)
	if err != nil {
		t.Fatal(err)
	}
	if bad := misnamedProbes(names); len(bad) != 1 || bad[0] != "TestGood" {
		t.Fatalf("misnamed = %v, want [TestGood]", bad)
	}
}

// TestLiveProbesRouteErrorsThroughTransientGate fails when a test file runs a
// live probe (RequireLiveProbe) but never routes provider errors through the
// shared transient classification, or when such a test's name lacks "Probe"
// so the nightly `-run Probe` never selects it (#737). Without the first, a
// throttled night (e.g. Google quota refusals on CI runner IPs, trvl#720) reds
// the Live Probes workflow and is reported as wire-format drift.
func TestLiveProbesRouteErrorsThroughTransientGate(t *testing.T) {
	root := moduleRoot(t)
	checked := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "vendor", "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		s := string(src)
		if !strings.Contains(s, "RequireLiveProbe(") {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		names, err := liveProbeTests(path, src)
		if err != nil {
			return err
		}
		if len(names) == 0 {
			return nil
		}
		checked++
		for _, n := range misnamedProbes(names) {
			t.Errorf("%s: %s runs a live probe but `-run Probe` never selects it; put Probe in its name", rel, n)
		}
		if _, ok := probeGuardExempt[rel]; ok {
			return nil
		}
		for _, m := range probeGuardMarkers {
			if strings.Contains(s, m) {
				return nil
			}
		}
		t.Errorf("%s runs a live probe but never routes errors through testutil.SkipIfTransient / IsTransientProbeErr; "+
			"a throttled run would be reported as drift (add the helper, or an exemption with a reason)", rel)
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	if checked == 0 {
		t.Fatal("found no live probe files; guard is not scanning the module")
	}
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}
