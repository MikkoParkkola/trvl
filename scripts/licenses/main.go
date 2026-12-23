// Command licenses writes THIRD-PARTY-LICENSES: the licence and notice texts of
// the Go modules compiled into the trvl release binaries, plus the standalone
// third-party texts the repository carries. With -check it fails when the
// committed file no longer matches (MIK-11555, licence texts in downloads).
//
// Run from the repository root:
//
//	go run ./scripts/licenses          # rewrite THIRD-PARTY-LICENSES
//	go run ./scripts/licenses -check   # fail when it is stale
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// The release builds (.goreleaser.yaml, Dockerfile.release): one entry point,
// no build tags, CGO off, these targets. The module set differs per target, so
// the file is the union.
const entryPoint = "./cmd/trvl"

var (
	targetOS   = []string{"linux", "darwin", "windows"}
	targetArch = []string{"amd64", "arm64"}
)

// listFormat prints, per package: dir, module path, version, module dir, main.
const listFormat = `{{.Dir}}{{"\t"}}{{with .Module}}{{.Path}}{{end}}{{"\t"}}{{with .Module}}{{.Version}}{{end}}{{"\t"}}{{with .Module}}{{.Dir}}{{end}}{{"\t"}}{{with .Module}}{{.Main}}{{end}}`

func main() {
	check := flag.Bool("check", false, "fail when the committed file is out of date")
	outPath := flag.String("o", "THIRD-PARTY-LICENSES", "output file")
	reviewedPath := flag.String("reviewed", "scripts/licenses/reviewed.txt", "reviewed entries")
	fliPath := flag.String("fli", "third_party/fli/LICENSE", "licence of the code behind internal/flights/tfs.go")
	flag.Parse()
	if err := run(*check, *outPath, *reviewedPath, *fliPath); err != nil {
		fmt.Fprintln(os.Stderr, "licenses:", err)
		os.Exit(1)
	}
}

func run(check bool, outPath, reviewedPath, fliPath string) error {
	if _, err := os.Stat("go.mod"); err != nil {
		return fmt.Errorf("run from the repository root: %w", err)
	}
	mods, err := listModules()
	if err != nil {
		return err
	}
	goroot, err := goRoot()
	if err != nil {
		return err
	}
	var rev map[string]reviewed
	if data, err := readFile(reviewedPath); err == nil {
		if rev, err = parseReviewed(string(data)); err != nil {
			return err
		}
	}
	out, problems := render(mods, rev, goroot, fliPath)
	if len(problems) > 0 {
		return fmt.Errorf("%d licence problem(s), each needs a reviewed entry in %s:\n  %s",
			len(problems), reviewedPath, strings.Join(problems, "\n  "))
	}
	if check {
		have, err := readFile(outPath)
		if err != nil || !bytes.Equal(have, out) {
			return fmt.Errorf("%s is out of date: run `go run ./scripts/licenses` and commit the result", outPath)
		}
		return nil
	}
	// 0600: git records only the executable bit, so the committed file stays 100644.
	return os.WriteFile(outPath, out, 0o600)
}

// readFile reads one file through an fs.FS rooted at the file's own directory,
// so a path taken from a flag, a reviewed entry or go list is never joined into
// an open call.
func readFile(path string) ([]byte, error) {
	return fs.ReadFile(os.DirFS(filepath.Dir(path)), filepath.Base(path))
}

// listModules runs go list for every release target and merges the modules.
func listModules() ([]*module, error) {
	all := map[string]*module{}
	for _, goos := range targetOS {
		for _, goarch := range targetArch {
			cmd := exec.Command("go", "list", "-deps", "-f", listFormat, entryPoint)
			cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=0", "GOFLAGS=-mod=readonly")
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			if err != nil {
				return nil, fmt.Errorf("go list for %s/%s: %w\n%s", goos, goarch, err, stderr.String())
			}
			mods, err := parseGoList(string(out))
			if err != nil {
				return nil, err
			}
			for key, m := range mods {
				if have, ok := all[key]; ok {
					have.PkgDirs = unionDirs(have.PkgDirs, m.PkgDirs)
				} else {
					all[key] = m
				}
			}
		}
	}
	list := make([]*module, 0, len(all))
	for _, m := range all {
		list = append(list, m)
	}
	return list, nil
}

func goRoot() (string, error) {
	out, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return "", fmt.Errorf("go env GOROOT: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}
