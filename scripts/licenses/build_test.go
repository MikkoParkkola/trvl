package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestParseGoListMergesPackageDirsPerModule(t *testing.T) {
	t.Parallel()
	out := strings.Join([]string{
		"/m/a@v1/x\tgithub.com/a/a\tv1.0.0\t/m/a@v1",
		"/m/a@v1/y\tgithub.com/a/a\tv1.0.0\t/m/a@v1",
		"/m/b@v2\tgithub.com/b/b\tv2.0.0\t/m/b@v2",
		"/goroot/src/fmt\t\t\t", // standard library: no module
	}, "\n")
	mods, err := parseGoList(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 2 {
		t.Fatalf("want 2 modules, got %d", len(mods))
	}
	a := mods["github.com/a/a v1.0.0"]
	if a == nil || len(a.PkgDirs) != 2 {
		t.Fatalf("module a: %+v", a)
	}
}

func TestParseGoListRejectsAShortLine(t *testing.T) {
	t.Parallel()
	if _, err := parseGoList("only\ttwo"); err == nil {
		t.Fatal("want an error for a malformed line")
	}
}

func TestParseReviewed(t *testing.T) {
	t.Parallel()
	text := "# comment\n\ngithub.com/x/y v1.2.3 BSD-3-Clause text=GOROOT/LICENSE states no licence of its own\n"
	rev, err := parseReviewed(text)
	if err != nil {
		t.Fatal(err)
	}
	got := rev["github.com/x/y v1.2.3"]
	if got.SPDX != "BSD-3-Clause" || got.Text != "GOROOT/LICENSE" || !strings.Contains(got.Note, "no licence") {
		t.Fatalf("entry: %+v", got)
	}
	if _, err := parseReviewed("github.com/x/y v1"); err == nil {
		t.Fatal("want an error for a short entry")
	}
}

func fixtureModule(t *testing.T, root, path, version string, files map[string]string, pkgDirs ...string) *module {
	t.Helper()
	dir := filepath.Join(root, strings.ReplaceAll(path, "/", "_")+"@"+version)
	for name, text := range files {
		write(t, filepath.Join(dir, name), text)
	}
	m := &module{Path: path, Version: version, Dir: dir}
	m.PkgDirs = append(m.PkgDirs, dir)
	for _, p := range pkgDirs {
		m.PkgDirs = append(m.PkgDirs, filepath.Join(dir, p))
	}
	return m
}

func TestRenderCollectsModuleAndPackageLicenceFiles(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	m := fixtureModule(t, root, "github.com/a/a", "v1.0.0", map[string]string{
		"LICENSE":          mitText,
		"sub/LICENSE":      apacheText,
		"sub/NOTICE":       "Notice text of the sub package",
		"unrelated/README": "not a licence",
	}, "sub")
	out, problems := render([]*module{m}, nil, "", "")
	if len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
	text := string(out)
	for _, want := range []string{"github.com/a/a v1.0.0", "MIT", "Apache-2.0", "Notice text of the sub package", "LICENSE", "sub/LICENSE"} {
		if !strings.Contains(text, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	if strings.Contains(text, "not a licence") {
		t.Error("a README must not be included")
	}
}

func TestRenderReportsAModuleWithoutALicenceFile(t *testing.T) {
	t.Parallel()
	m := fixtureModule(t, t.TempDir(), "github.com/n/n", "v0.1.0", map[string]string{"main.go": "package n"})
	_, problems := render([]*module{m}, nil, "", "")
	if len(problems) != 1 || !strings.Contains(problems[0], "github.com/n/n") {
		t.Fatalf("problems: %v", problems)
	}
}

func TestRenderUsesAReviewedEntryAndSaysSo(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	goroot := filepath.Join(root, "goroot")
	write(t, filepath.Join(goroot, "LICENSE"), bsd3Text)
	m := fixtureModule(t, root, "github.com/n/n", "v0.1.0", map[string]string{"main.go": "package n"})
	rev := map[string]reviewed{"github.com/n/n v0.1.0": {SPDX: "BSD-3-Clause", Text: "GOROOT/LICENSE", Note: "Go headers"}}
	out, problems := render([]*module{m}, rev, goroot, "")
	if len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
	if !strings.Contains(string(out), "states no licence of its own") {
		t.Error("the output must say the module has no licence of its own")
	}
	// An entry for another version does not apply.
	m.Version = "v0.2.0"
	if _, problems := render([]*module{m}, rev, goroot, ""); len(problems) != 1 {
		t.Fatalf("a version bump must need a new review, problems: %v", problems)
	}
}

func TestRenderRefusesAnUnrecognisedLicenceFile(t *testing.T) {
	t.Parallel()
	m := fixtureModule(t, t.TempDir(), "github.com/g/g", "v1.0.0", map[string]string{"LICENSE": gplText})
	if _, problems := render([]*module{m}, nil, "", ""); len(problems) != 1 {
		t.Fatalf("problems: %v", problems)
	}
}

func TestAReviewedEntryWithFileCoversOnlyThatFile(t *testing.T) {
	t.Parallel()
	m := fixtureModule(t, t.TempDir(), "github.com/s/s", "v1.0.0", map[string]string{
		"LICENSE":           mitText,
		"ftoa/LICENSE_ODD":  "Do whatever you want.",
		"other/LICENSE_ODD": "Also whatever.",
	}, "ftoa", "other")
	rev := map[string]reviewed{"github.com/s/s v1.0.0": {SPDX: "HPND", File: "ftoa/LICENSE_ODD", Note: "seen"}}
	_, problems := render([]*module{m}, rev, "", "")
	if len(problems) != 1 || !strings.Contains(problems[0], "other/LICENSE_ODD") {
		t.Fatalf("only the unreviewed file may be a problem: %v", problems)
	}
}

func TestAReviewedEntryForAMissingLicenceNeedsAText(t *testing.T) {
	t.Parallel()
	m := fixtureModule(t, t.TempDir(), "github.com/n/n", "v0.1.0", map[string]string{"main.go": "package n"})
	rev := map[string]reviewed{"github.com/n/n v0.1.0": {SPDX: "MIT", Note: "no text given"}}
	if _, problems := render([]*module{m}, rev, "", ""); len(problems) == 0 {
		t.Fatal("an entry without text= must not clear a missing licence")
	}
}

func TestRenderReadsLicenceFilesOfIntermediateDirectories(t *testing.T) {
	t.Parallel()
	m := fixtureModule(t, t.TempDir(), "github.com/i/i", "v1.0.0", map[string]string{
		"LICENSE":          mitText,
		"mid/LICENSE":      apacheText,
		"mid/leaf/main.go": "package leaf",
	}, "mid/leaf")
	out, problems := render([]*module{m}, nil, "", "")
	if len(problems) != 0 || !strings.Contains(string(out), "mid/LICENSE") {
		t.Fatalf("problems %v, output lacks mid/LICENSE", problems)
	}
}

func TestParseReviewedReadsFileAndText(t *testing.T) {
	t.Parallel()
	rev, err := parseReviewed("m v1 X file=a/B text=GOROOT/LICENSE the note")
	if err != nil {
		t.Fatal(err)
	}
	if got := rev["m v1"]; got.File != "a/B" || got.Text != "GOROOT/LICENSE" || got.Note != "the note" {
		t.Fatalf("entry: %+v", got)
	}
}

func TestRenderIsSortedAndAddsTheStandaloneTexts(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	z := fixtureModule(t, root, "github.com/z/z", "v1.0.0", map[string]string{"LICENSE": mitText})
	a := fixtureModule(t, root, "github.com/a/a", "v1.0.0", map[string]string{"LICENSE": mitText})
	goroot := filepath.Join(root, "goroot")
	write(t, filepath.Join(goroot, "LICENSE"), bsd3Text)
	fli := filepath.Join(root, "fli", "LICENSE")
	write(t, fli, mitText)
	first, _ := render([]*module{z, a}, nil, goroot, fli)
	second, _ := render([]*module{a, z}, nil, goroot, fli)
	if string(first) != string(second) {
		t.Fatal("the output must not depend on the input order")
	}
	text := string(first)
	if strings.Index(text, "github.com/a/a") > strings.Index(text, "github.com/z/z") {
		t.Error("modules must be sorted by path")
	}
	for _, want := range []string{"PolyForm Noncommercial", "Go standard library", "fli"} {
		if !strings.Contains(text, want) {
			t.Errorf("output lacks %q", want)
		}
	}
}
