package main

import (
	"fmt"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

var llmsExampleRE = regexp.MustCompile("(?s)```json ([A-Za-z]+)\n(.*?)```")

// llmsJSONKind names a Go type the way a JSON reader sees it.
func llmsJSONKind(rt reflect.Type) string {
	switch rt.Kind() {
	case reflect.Pointer:
		return llmsJSONKind(rt.Elem())
	case reflect.Slice, reflect.Array:
		return "array of " + llmsJSONKind(rt.Elem())
	case reflect.Map:
		return "object (map of " + llmsJSONKind(rt.Elem()) + ")"
	case reflect.Struct:
		if rt.Name() == "Time" && rt.PkgPath() == "time" {
			return "string (RFC 3339 time)"
		}
		return "object " + rt.Name()
	case reflect.Bool:
		return "boolean"
	case reflect.String:
		return "string"
	case reflect.Interface:
		return "any"
	}
	return "number"
}

// llmsStructs collects the named struct types reachable from roots.
func llmsStructs(roots ...reflect.Type) []reflect.Type {
	seen := map[reflect.Type]bool{}
	var out []reflect.Type
	var visit func(reflect.Type)
	visit = func(rt reflect.Type) {
		for rt.Kind() == reflect.Pointer || rt.Kind() == reflect.Slice || rt.Kind() == reflect.Array || rt.Kind() == reflect.Map {
			rt = rt.Elem()
		}
		if rt.Kind() != reflect.Struct || seen[rt] || rt.PkgPath() == "time" {
			return
		}
		seen[rt] = true
		out = append(out, rt)
		for i := 0; i < rt.NumField(); i++ {
			visit(rt.Field(i).Type)
		}
	}
	for _, rt := range roots {
		visit(rt)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}

func llmsJSONSection() string {
	var b strings.Builder
	b.WriteString("## JSON output\n\n")
	b.WriteString("What `--format json` and the MCP tools return. A field marked optional is left out when it has no value; absent never means false or zero.\n\n")
	for _, st := range llmsStructs(reflect.TypeOf(models.HotelSearchResult{}), reflect.TypeOf(models.FlightSearchResult{}), reflect.TypeOf(models.GroundSearchResult{})) {
		fmt.Fprintf(&b, "### %s\n\n", st.Name())
		for i := 0; i < st.NumField(); i++ {
			f := st.Field(i)
			tag := f.Tag.Get("json")
			name, opts, _ := strings.Cut(tag, ",")
			if name == "" || name == "-" {
				continue
			}
			line := fmt.Sprintf("- %s: %s", name, llmsJSONKind(f.Type))
			if strings.Contains(opts, "omitempty") {
				line += " (optional)"
			}
			b.WriteString(line + "\n")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// llmsExamplesSection takes the typed json examples of docs/integrating.md, the
// single source for them.
func llmsExamplesSection() (string, error) {
	raw, err := os.ReadFile("../../docs/integrating.md")
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("## Examples\n\n")
	b.WriteString("Excerpts from docs/integrating.md; each decodes into the type named. Never claim \"no results\" unless completeness.state is \"complete\".\n\n")
	for _, m := range llmsExampleRE.FindAllStringSubmatch(normalizeNewlines(string(raw)), -1) {
		fmt.Fprintf(&b, "### %s example\n\n```json\n%s```\n\n", m[1], m[2])
	}
	return b.String(), nil
}

func llmsNotExistSection() string {
	var b strings.Builder
	b.WriteString("## Names that do not exist\n\n")
	b.WriteString("Agents often invent these. Use the real name.\n\n")
	for _, n := range notExistNames {
		fmt.Fprintf(&b, "- `%s` does not exist: use `%s` (%s)\n", n.Invented, n.Real, n.Note)
	}
	return b.String()
}

func renderLLMSTxt() (string, error) {
	version, err := releasedVersion()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# trvl\n\n> %s\n\n", rootCmd.Short)
	fmt.Fprintf(&b, "Generated for trvl %s (the newest release in CHANGELOG.md). Do not edit by hand: it is rendered from the command tree and the JSON tags of the result types by `go test ./cmd/trvl -run LLMSTxt -update`, and a test fails when it is stale. When something was added: see CHANGELOG.md.\n\n", version)

	b.WriteString("## Global flags\n\n")
	rootCmd.PersistentFlags().VisitAll(func(f *pflagFlag) {
		if !f.Hidden {
			b.WriteString(llmsFlagLine(f) + "\n")
		}
	})
	b.WriteString("\n## Commands\n\n")
	for _, c := range llmsCommands(rootCmd) {
		fmt.Fprintf(&b, "### %s\n\n", c.CommandPath())
		// Not UseLine(): cobra appends "[flags]" once other tests have run the
		// command and merged the global flags into it, which would make the
		// output depend on test order.
		fmt.Fprintf(&b, "Usage: %s %s\n\n", c.Parent().CommandPath(), c.Use)
		if c.Short != "" {
			fmt.Fprintf(&b, "%s\n\n", c.Short)
		}
		if c.Deprecated != "" {
			fmt.Fprintf(&b, "Status: deprecated: %s\n\n", c.Deprecated)
		} else {
			b.WriteString("Status: current (not deprecated).\n\n")
		}
		var flags []string
		c.LocalNonPersistentFlags().VisitAll(func(f *pflagFlag) {
			if !f.Hidden {
				flags = append(flags, llmsFlagLine(f))
			}
		})
		if len(flags) > 0 {
			b.WriteString("Flags:\n" + strings.Join(flags, "\n") + "\n\n")
		}
	}
	b.WriteString(llmsJSONSection())
	ex, err := llmsExamplesSection()
	if err != nil {
		return "", err
	}
	b.WriteString(ex)
	b.WriteString(llmsNotExistSection())
	return b.String(), nil
}
