package main

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// notExistNames are names agents commonly invent, each with the real one. The
// table is the only hand-kept part of llms-full.txt. TestLLMSTxtDoesNotExistTableIsTrue
// checks the two names against the live command tree (an alias counts as
// existing), so a name cannot rot; the Note text is hand-written and unchecked.
var notExistNames = []struct{ Invented, Real, Note string }{
	{"trvl flights --providers", "trvl flights --provider", "one flag; give a comma-separated list"},
	{"trvl hotels --providers", "trvl hotels --provider", "one flag; give a comma-separated list of source ids"},
	{"trvl flights --airlines", "trvl flights --airline", "repeatable: --airline AY --airline AF"},
	{"trvl hotel", "trvl hotels", "the hotel search command is plural"},
	{"trvl hotels --property", "trvl hotels --property-type", "hotel, apartment, hostel, resort, bnb or villa"},
	{"trvl hotels --strict-stars", "trvl hotels --unverified", "--unverified drop removes results with no star rating"},
}

// llmsNameExists reports whether a "trvl <command> [--flag]" name exists in the
// real command tree.
func llmsNameExists(name string) bool {
	parts := strings.Fields(name)
	if len(parts) == 0 || parts[0] != "trvl" {
		return false
	}
	cmd := rootCmd
	i := 1
	for ; i < len(parts) && !strings.HasPrefix(parts[i], "-"); i++ {
		var next *cobra.Command
		for _, c := range cmd.Commands() {
			if c.Name() == parts[i] || slices.Contains(c.Aliases, parts[i]) {
				next = c
			}
		}
		if next == nil {
			return false
		}
		cmd = next
	}
	if i == len(parts) {
		return true
	}
	flag := strings.TrimLeft(parts[i], "-")
	return cmd.Flags().Lookup(flag) != nil || cmd.PersistentFlags().Lookup(flag) != nil || cmd.InheritedFlags().Lookup(flag) != nil
}

var changelogVersionRE = regexp.MustCompile(`(?m)^## \[(\d+\.\d+\.\d+[^\]]*)\]`)

type pflagFlag = pflag.Flag

// releasedVersion is the newest released version in CHANGELOG.md. The Version
// variable reads "dev" in a checkout, so the changelog is the in-repo source.
func releasedVersion() (string, error) {
	b, err := os.ReadFile("../../CHANGELOG.md")
	if err != nil {
		return "", err
	}
	return newestReleaseIn(string(b))
}

// newestReleaseIn returns the first numbered release heading, skipping an
// "Unreleased" one.
func newestReleaseIn(changelog string) (string, error) {
	m := changelogVersionRE.FindStringSubmatch(normalizeNewlines(changelog))
	if m == nil {
		return "", fmt.Errorf("no released version heading in CHANGELOG.md")
	}
	return m[1], nil
}

// llmsCommands returns the visible, non-help commands below root, depth first,
// in name order.
func llmsCommands(root *cobra.Command) []*cobra.Command {
	var out []*cobra.Command
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			if sub.Hidden || sub.Name() == "help" || sub.Name() == "completion" {
				continue
			}
			out = append(out, sub)
			walk(sub)
		}
	}
	walk(root)
	return out
}

// llmsShowFlag reports whether a flag belongs in the reference. pflag marks a
// deprecated flag hidden too, but an agent must still be told it is deprecated.
func llmsShowFlag(f *pflag.Flag) bool {
	return (!f.Hidden || f.Deprecated != "") && !llmsSyntheticFlag(f)
}

// llmsSyntheticFlag reports cobra's own help flag, which appears on a command
// only after a test has run or helped it.
func llmsSyntheticFlag(f *pflag.Flag) bool {
	return f.Name == "help" && strings.HasPrefix(f.Usage, "help for ")
}

func llmsFlagLine(f *pflag.Flag, inherited bool) string {
	line := "- --" + f.Name
	if f.Shorthand != "" {
		line += " (-" + f.Shorthand + ")"
	}
	line += " " + f.Value.Type()
	if f.DefValue != "" && f.DefValue != "[]" && f.DefValue != "false" && f.DefValue != "0" && f.DefValue != "0s" {
		line += " (default " + llmsDefault(f.DefValue) + ")"
	}
	line += ": " + strings.Join(strings.Fields(f.Usage), " ")
	if inherited {
		line += " [also applies to its subcommands]"
	}
	if f.Deprecated != "" {
		line += " [deprecated: " + f.Deprecated + "]"
	}
	return llmsScrub(line)
}

var absolutePathRE = regexp.MustCompile(`^(/|[A-Za-z]:[\\/])`)

// llmsDefault keeps environment-derived defaults out of the generated text: a
// default that is an absolute path becomes a placeholder.
func llmsDefault(s string) string {
	s = llmsScrub(s)
	if absolutePathRE.MatchString(s) {
		return "<absolute path>"
	}
	return s
}

// llmsScrub keeps machine-specific paths out of the generated text, and path
// separators the same on every OS.
func llmsScrub(s string) string {
	if home, err := os.UserHomeDir(); err == nil {
		// HOME=/ in a container trims to nothing; replacing "" would mangle the text.
		if home = strings.TrimRight(home, `/\`); home != "" {
			s = strings.ReplaceAll(s, home, "~")
		}
	}
	return strings.ReplaceAll(s, `\`, "/")
}
