package flights

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"
)

// googleGrantedSearches are the searches that ask Google only when their
// context carries the action's grant (MIK-11488). Called without one they
// skip Google, and with a fresh client every other source too, so a live probe
// ends with "no flight source was asked" before any request: the six nightly
// failures of 2026-12-23. A new Google entry point belongs on this list.
var googleGrantedSearches = map[string]bool{
	"SearchFlights":               true,
	"SearchFlightsWithClient":     true,
	"searchFlightsWithClient":     true,
	"searchFlightsCore":           true,
	"searchRoundTripComposed":     true,
	"searchNativeRoundTrip":       true,
	"searchGoogleNativeRoundTrip": true,
	"SearchGooglePage":            true,
	"SearchAirportList":           true,
	"SearchMultiAirport":          true,
	"searchMultiAirport":          true,
}

// grantlessProbeSearches lists each call in src to a granted search whose
// first argument is not WithGoogleGrant(...), as "file:line name".
func grantlessProbeSearches(t *testing.T, fset *token.FileSet, name string, src any) []string {
	t.Helper()
	f, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	var bad []string
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		fn, ok := call.Fun.(*ast.Ident)
		if !ok || !googleGrantedSearches[fn.Name] {
			return true
		}
		if len(call.Args) > 0 {
			if inner, ok := call.Args[0].(*ast.CallExpr); ok {
				if id, ok := inner.Fun.(*ast.Ident); ok && id.Name == "WithGoogleGrant" {
					return true
				}
			}
		}
		p := fset.Position(call.Pos())
		bad = append(bad, fmt.Sprintf("%s:%d %s", filepath.Base(p.Filename), p.Line, fn.Name))
		return true
	})
	return bad
}

// TestLiveProbesSearchGoogleWithAGrant fails, offline, when a live probe in
// this package calls a granted search without WithGoogleGrant on that very
// call: one grant per search, so the nightly probes ask Google as a user's
// command would.
func TestLiveProbesSearchGoogleWithAGrant(t *testing.T) {
	// "*probe*" and not "*_probe": the shared baseline search lives in
	// probe_throttle_test.go.
	files, err := filepath.Glob("*probe*_test.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no probe files found (err %v)", err)
	}
	fset := token.NewFileSet()
	for _, file := range files {
		for _, b := range grantlessProbeSearches(t, fset, file, nil) {
			t.Errorf("%s: live probe searches without WithGoogleGrant; Google is never asked", b)
		}
	}
}

// TestGrantGuardCatchesAGrantlessProbe proves the guard can fail: the probes'
// 2026-12-23 call shape is reported, the granted one is not.
func TestGrantGuardCatchesAGrantlessProbe(t *testing.T) {
	src := `package flights
func probe() {
	SearchFlightsWithClient(ctx, client, "HEL", "NRT", d, o)
	SearchFlightsWithClient(WithGoogleGrant(ctx), client, "HEL", "NRT", d, o)
	client.SearchFlights(ctx, encoded)
}`
	bad := grantlessProbeSearches(t, token.NewFileSet(), "x_probe_test.go", src)
	if len(bad) != 1 || bad[0] != "x_probe_test.go:3 SearchFlightsWithClient" {
		t.Fatalf("guard reported %v, want only the grantless call on line 3", bad)
	}
}
