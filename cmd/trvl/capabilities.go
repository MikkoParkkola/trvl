package main

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/ground"
	"github.com/MikkoParkkola/trvl/internal/headless"
	"github.com/MikkoParkkola/trvl/internal/hotels"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/providers"
)

// capabilitiesSchemaVersion versions the capabilities payload only (MIK-11198).
// It goes up when a key is removed or renamed or a value changes type; adding a
// key does not change it. The other JSON replies carry no version yet.
const capabilitiesSchemaVersion = 1

type capFlag struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	Default   string `json:"default"`
	Usage     string `json:"usage"`
	Inherited bool   `json:"inherited,omitempty"`
}

type capCommand struct {
	Name  string    `json:"name"`
	Short string    `json:"short"`
	Flags []capFlag `json:"flags"`
}

// capProvider is one data provider. Category is the domain of a built-in
// provider (flights, hotels, ground) or the category of a reviewed optional
// definition. Enabled is only known for optional providers; a built-in one is
// part of the binary.
type capProvider struct {
	ID       string `json:"id"`
	Category string `json:"category"`
	Kind     string `json:"kind"` // builtin | optional
	Enabled  *bool  `json:"enabled,omitempty"`
}

type capabilitiesReport struct {
	SchemaVersion int           `json:"schema_version"`
	Version       string        `json:"version"`
	Headless      bool          `json:"headless"`
	GlobalFlags   []capFlag     `json:"global_flags"`
	Commands      []capCommand  `json:"commands"`
	Providers     []capProvider `json:"providers"`
}

func capabilitiesCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "capabilities",
		Short: "List this build's version, commands, flags and providers as JSON",
		Long: `Print what this trvl build can do, as JSON, for tools that package or drive it:
the version, every command with its flags, the global flags, every provider
(built in or optional) and whether headless mode (TRVL_HEADLESS) is on. It reads
the live command tree, so a new command or flag appears by itself. Offline.

The output is always JSON; --format does not change it.

Examples:
  trvl capabilities`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			provs, err := capabilityProviders()
			if err != nil {
				return fmt.Errorf("capabilities: %w", err)
			}
			return models.FormatJSON(cmd.OutOrStdout(), buildCapabilities(cmd.Root(), Version, provs))
		},
	}
}

func init() {
	rootCmd.AddCommand(capabilitiesCmd())
}

// capabilityProviders is every provider this binary ships: the built-in flight,
// hotel and ground sources, then the reviewed optional definitions with their
// enabled state. A registry that cannot be loaded is an error, never a shorter
// list passed off as complete.
func capabilityProviders() ([]capProvider, error) {
	var out []capProvider
	for _, id := range flights.ProviderNames() {
		out = append(out, capProvider{ID: id, Category: "flights", Kind: "builtin"})
	}
	for _, id := range hotels.MarketedKeylessProviderNames() {
		out = append(out, capProvider{ID: id, Category: "hotels", Kind: "builtin"})
	}
	for _, id := range ground.MarketedProviderNames() {
		out = append(out, capProvider{ID: id, Category: "ground", Kind: "builtin"})
	}
	reg, err := providers.NewRegistry()
	if err != nil {
		return nil, fmt.Errorf("load the optional provider registry: %w", err)
	}
	configs := reg.List()
	if reg.IsSourceOnly() {
		configs = reg.ListShipped()
	}
	for _, v := range providers.CredentialFreeViews(configs) {
		enabled := reg.IsEnabled(v.ID)
		out = append(out, capProvider{ID: v.ID, Category: v.Category, Kind: "optional", Enabled: &enabled})
	}
	return out, nil
}

// buildCapabilities walks the command tree under root. Hidden commands and
// flags, the generated help and completion commands and the help flag are left
// out; the root's persistent flags are listed once, as global flags, and a
// persistent flag of any other ancestor is listed on each descendant, marked
// inherited.
func buildCapabilities(root *cobra.Command, version string, provs []capProvider) capabilitiesReport {
	report := capabilitiesReport{
		SchemaVersion: capabilitiesSchemaVersion,
		Version:       version,
		Headless:      headless.Enabled(),
		GlobalFlags:   flagList(root.PersistentFlags(), false),
		Commands:      []capCommand{},
		Providers:     provs,
	}
	if report.Providers == nil {
		report.Providers = []capProvider{}
	}
	slices.SortStableFunc(report.Providers, func(a, b capProvider) int {
		return strings.Compare(a.Category+"\x00"+a.ID+"\x00"+a.Kind, b.Category+"\x00"+b.ID+"\x00"+b.Kind)
	})
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, child := range c.Commands() {
			if child.Hidden || child.Name() == "help" || child.Name() == "completion" {
				continue
			}
			// The closest definition of a flag wins: the command's own, then each
			// ancestor's, nearest first.
			flags := flagList(child.LocalNonPersistentFlags(), false)
			flags = append(flags, flagList(child.PersistentFlags(), false)...)
			for a := child.Parent(); a != nil && a != root; a = a.Parent() {
				flags = append(flags, flagList(a.PersistentFlags(), true)...)
			}
			seen := map[string]bool{}
			unique := flags[:0]
			for _, f := range flags {
				if !seen[f.Name] {
					seen[f.Name] = true
					unique = append(unique, f)
				}
			}
			flags = unique
			slices.SortFunc(flags, func(a, b capFlag) int { return strings.Compare(a.Name, b.Name) })
			report.Commands = append(report.Commands, capCommand{
				Name:  strings.TrimPrefix(child.CommandPath(), root.Name()+" "),
				Short: child.Short,
				Flags: flags,
			})
			walk(child)
		}
	}
	walk(root)
	slices.SortFunc(report.Commands, func(a, b capCommand) int { return strings.Compare(a.Name, b.Name) })
	return report
}

// flagList lists the visible flags of a set, sorted by name, without help.
func flagList(set *pflag.FlagSet, inherited bool) []capFlag {
	out := []capFlag{}
	set.VisitAll(func(f *pflag.Flag) {
		if f.Hidden || f.Name == "help" {
			return
		}
		out = append(out, capFlag{
			Name: f.Name, Type: f.Value.Type(), Default: tildePaths(f.DefValue),
			Usage: f.Usage, Inherited: inherited,
		})
	})
	slices.SortFunc(out, func(a, b capFlag) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// tildePaths shows the user's home directory as ~, so a default that is a path
// under it reads the same on every machine. Only a leading home-directory
// segment is replaced, at a path boundary: /home/someone/x becomes ~/x, while
// /home/someone2/x and a mid-string mention are left alone.
func tildePaths(s string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return s
	}
	home = strings.TrimRight(home, `/\`)
	if home == "" || strings.HasSuffix(home, ":") {
		// Empty, or a filesystem root (/ or C:\): every path is "under" it.
		return s
	}
	if s == home {
		return "~"
	}
	if len(s) > len(home) && s[:len(home)] == home && (s[len(home)] == '/' || s[len(home)] == '\\') {
		return "~" + s[len(home):]
	}
	return s
}
