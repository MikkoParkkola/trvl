package main

import (
	"encoding"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

var llmsExampleRE = regexp.MustCompile("(?s)```json ([A-Za-z]+)[ \t]*\n(.*?)```")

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
			f := rt.Field(i)
			if tag := f.Tag.Get("json"); tag == "-" || (!f.IsExported() && !f.Anonymous) {
				continue // encoding/json never writes these
			}
			visit(f.Type)
		}
	}
	for _, rt := range roots {
		visit(rt)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name() != out[j].Name() {
			return out[i].Name() < out[j].Name()
		}
		return out[i].PkgPath() < out[j].PkgPath()
	})
	return out
}

var (
	jsonMarshalerType = reflect.TypeOf((*json.Marshaler)(nil)).Elem()
	textMarshalerType = reflect.TypeOf((*encoding.TextMarshaler)(nil)).Elem()
)

// llmsMarshalerOK names the types with a custom marshaler that keeps the keys
// the struct tags declare (so the tags still describe the output), with why.
// Keys are import path plus type name. Any other custom marshaler fails
// generation: the tags could be wrong.
var llmsMarshalerOK = map[string]string{
	"github.com/MikkoParkkola/trvl/internal/models.ProviderStatus":     "fills in reason from error; the keys are the tags",
	"github.com/MikkoParkkola/trvl/internal/models.Room":               "fills booking_url_kind from the provider link; the keys are the tags",
	"github.com/MikkoParkkola/trvl/internal/models.ProviderPrice":      "fills booking_url_kind from the provider link; the keys are the tags",
	"github.com/MikkoParkkola/trvl/internal/models.RoomInventoryQuote": "fills booking_url_kind from the provider link; the keys are the tags",
	"github.com/MikkoParkkola/trvl/internal/hotels.RoomType":           "fills booking_url_kind from the provider link; the keys are the tags",
	"time.Time": "RFC 3339 string, described as such",
}

// llmsMarshalerProblem says why a type's custom json or text marshaler makes
// its output undescribable, or "". It looks at the type itself, before any
// slice, map, pointer or embedding is unwrapped.
func llmsMarshalerProblem(rt reflect.Type) string {
	for _, t := range []reflect.Type{rt, reflect.PointerTo(rt)} {
		if t.Implements(jsonMarshalerType) || t.Implements(textMarshalerType) {
			key := rt.PkgPath() + "." + rt.Name()
			if _, ok := llmsMarshalerOK[key]; ok {
				return ""
			}
			return fmt.Sprintf("%s has a custom marshaler; its output is not described (allow it in llmsMarshalerOK once checked)", key)
		}
	}
	return ""
}

type llmsEntry struct{ name, line string }

// llmsFields lists the JSON fields of a struct the way encoding/json sees
// them, flattening embedded structs, and returns an error for any shape this
// renderer cannot describe correctly (so a model change cannot be silently
// mis-documented), including a JSON name emitted twice.
func llmsFields(st reflect.Type) ([]string, error) {
	entries, err := llmsEntries(st)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var lines []string
	for _, e := range entries {
		if seen[e.name] {
			return nil, fmt.Errorf("%s emits the json name %q twice (embedded fields; encoding/json's dominance rules are not reimplemented here)", st.Name(), e.name)
		}
		seen[e.name] = true
		lines = append(lines, e.line)
	}
	return lines, nil
}

// llmsOptional reports whether encoding/json can leave the field out: omitzero
// always; omitempty for everything except a struct value (which it never omits).
func llmsOptional(rt reflect.Type, opts string) bool {
	for _, o := range strings.Split(opts, ",") {
		switch o {
		case "omitzero":
			return true
		case "omitempty":
			if rt.Kind() == reflect.Struct {
				continue
			}
			if rt.Kind() == reflect.Array && rt.Len() > 0 {
				continue
			}
			return true
		}
	}
	return false
}

func llmsEntries(st reflect.Type) ([]llmsEntry, error) {
	if p := llmsMarshalerProblem(st); p != "" {
		return nil, fmt.Errorf("%s: %s", st.Name(), p)
	}
	var lines []llmsEntry
	for i := 0; i < st.NumField(); i++ {
		f := st.Field(i)
		tag, hasTag := f.Tag.Lookup("json")
		name, opts, _ := strings.Cut(tag, ",")
		if name == "-" && opts == "" {
			continue
		}
		if f.Anonymous && name == "" {
			et := f.Type
			if et.Kind() == reflect.Pointer {
				et = et.Elem()
			}
			if et.Kind() == reflect.Struct {
				if p := llmsMarshalerProblem(et); p != "" {
					return nil, fmt.Errorf("%s embeds %s: %s", st.Name(), et.Name(), p)
				}
				inner, err := llmsEntries(et)
				if err != nil {
					return nil, err
				}
				lines = append(lines, inner...)
				continue
			}
		}
		if !f.IsExported() {
			continue
		}
		if !hasTag || name == "" {
			return nil, fmt.Errorf("%s.%s has no json name; llms-full.txt cannot describe it: tag it", st.Name(), f.Name)
		}
		for _, o := range strings.Split(opts, ",") {
			if o == "string" {
				return nil, fmt.Errorf("%s.%s uses the json string option, which the renderer does not describe", st.Name(), f.Name)
			}
		}
		if problem := llmsTypeProblem(f.Type); problem != "" {
			return nil, fmt.Errorf("%s.%s: %s", st.Name(), f.Name, problem)
		}
		line := fmt.Sprintf("- %s: %s", name, llmsJSONKind(f.Type))
		if llmsOptional(f.Type, opts) {
			line += " (optional)"
		}
		lines = append(lines, llmsEntry{name: name, line: line})
	}
	return lines, nil
}

// llmsTypeProblem says why a field type cannot be described, or "". Every type
// on the way down (named slices, maps and pointers included) is checked for a
// custom marshaler before it is unwrapped.
func llmsTypeProblem(rt reflect.Type) string {
	for {
		if p := llmsMarshalerProblem(rt); p != "" {
			return p
		}
		switch rt.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
			if rt.Kind() == reflect.Slice && rt.Elem().Kind() == reflect.Uint8 {
				return "byte slices encode as base64 strings; not described"
			}
			rt = rt.Elem()
			continue
		}
		return ""
	}
}

func llmsJSONSection() (string, error) {
	var b strings.Builder
	b.WriteString("## JSON output\n\n")
	b.WriteString("What `--format json` returns for flight, hotel and ground searches (other commands print their own JSON). An optional field is left out when it is false, 0, null, or an empty string, array, slice or map (a nested object is only left out when marked so). So an absent field can mean false or zero as well as not set.\n\n")
	for _, st := range llmsStructs(reflect.TypeOf(models.HotelSearchResult{}), reflect.TypeOf(models.FlightSearchResult{}), reflect.TypeOf(models.GroundSearchResult{})) {
		lines, err := llmsFields(st)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "### %s\n\n%s\n\n", st.Name(), strings.Join(lines, "\n"))
	}
	return b.String(), nil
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
	known := map[string]bool{"HotelSearchResult": true, "FlightSearchResult": true, "GroundSearchResult": true}
	seen := map[string]bool{}
	for _, m := range llmsExampleRE.FindAllStringSubmatch(normalizeNewlines(string(raw)), -1) {
		if !known[m[1]] {
			return "", fmt.Errorf("docs/integrating.md has an example of unknown type %q", m[1])
		}
		var probe map[string]any
		if err := json.Unmarshal([]byte(m[2]), &probe); err != nil {
			return "", fmt.Errorf("docs/integrating.md %s example is not valid json: %w", m[1], err)
		}
		seen[m[1]] = true
		fmt.Fprintf(&b, "### %s example\n\n```json\n%s```\n\n", m[1], m[2])
	}
	for name := range known {
		if !seen[name] {
			return "", fmt.Errorf("docs/integrating.md has no %s example", name)
		}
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
		if llmsShowFlag(f) {
			b.WriteString(llmsFlagLine(f, false) + "\n")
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
			if llmsShowFlag(f) {
				flags = append(flags, llmsFlagLine(f, false))
			}
		})
		// Persistent flags the command itself defines also reach its subcommands.
		c.PersistentFlags().VisitAll(func(f *pflagFlag) {
			if llmsShowFlag(f) {
				flags = append(flags, llmsFlagLine(f, true))
			}
		})
		if len(flags) > 0 {
			b.WriteString("Flags:\n" + strings.Join(flags, "\n") + "\n\n")
		}
	}
	jsonSection, err := llmsJSONSection()
	if err != nil {
		return "", err
	}
	b.WriteString(jsonSection)
	ex, err := llmsExamplesSection()
	if err != nil {
		return "", err
	}
	b.WriteString(ex)
	b.WriteString(llmsNotExistSection())
	return b.String(), nil
}
