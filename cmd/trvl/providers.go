package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/providers"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func providersCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "providers",
		Aliases: []string{"provider"},
		Short:   "Manage external data providers",
		Long: `View, enable, disable, and monitor external data providers.

Providers are optional integrations that extend trvl with additional data
sources. Definitions are reviewed in source and embedded in the binary; runtime
state can enable or disable them but cannot replace their network behavior.

Examples:
  trvl providers list
  trvl providers enable openstreetmap-hotels --accept-tos
  trvl providers disable openstreetmap-hotels
  trvl providers reset openstreetmap-hotels
  trvl providers status`,
	}

	cmd.AddCommand(providersListCmd())
	cmd.AddCommand(providersEnableCmd())
	cmd.AddCommand(providersDisableCmd())
	cmd.AddCommand(providersResetCmd())
	cmd.AddCommand(providersStatusCmd())

	return cmd
}

func init() {
	rootCmd.AddCommand(providersCmd())
}

// --- list ---

func providersListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List reviewed providers shipped in this binary",
		Long: `List reviewed provider definitions embedded in the trvl binary.
Shows ID, name, category, domain, enabled state, health, and last success time.

Examples:
  trvl providers list
  trvl providers list --format json`,
		RunE: runProvidersList,
	}
}

func runProvidersList(cmd *cobra.Command, _ []string) error {
	reg, err := providers.NewRegistry()
	if err != nil {
		return fmt.Errorf("list providers: %w", err)
	}
	configs := reg.List()
	if reg.IsSourceOnly() {
		configs = reg.ListShipped()
	}

	f, _ := cmd.Flags().GetString("format")
	if f == "json" {
		views := providers.CredentialFreeViews(configs)
		type listView struct {
			providers.View
			Enabled bool `json:"enabled"`
		}
		output := make([]listView, 0, len(views))
		for _, view := range views {
			output = append(output, listView{View: view, Enabled: reg.IsEnabled(view.ID)})
		}
		return models.FormatJSON(os.Stdout, output)
	}

	if len(configs) == 0 {
		fmt.Println("This binary contains no reviewed optional provider definitions.")
		return nil
	}

	headers := []string{"ID", "Name", "Category", "Domain", "Status", "Last Success"}
	rows := make([][]string, 0, len(configs))
	for _, cfg := range configs {
		status := cfg.Status()
		if !reg.IsEnabled(cfg.ID) {
			status = models.Dim("disabled")
		} else {
			switch status {
			case "ok":
				status = models.Green(status)
			case "error":
				status = models.Red(status)
			default:
				status = models.Dim(status)
			}
		}

		lastSuccess := ""
		if !cfg.LastSuccess.IsZero() {
			lastSuccess = cfg.LastSuccess.Format("2006-01-02 15:04")
		}

		rows = append(rows, []string{
			cfg.ID,
			cfg.Name,
			cfg.Category,
			cfg.EndpointDomain(),
			status,
			lastSuccess,
		})
	}

	models.FormatTable(os.Stdout, headers, rows)
	return nil
}

// --- enable ---

func providersEnableCmd() *cobra.Command {
	var acceptTOS bool

	cmd := &cobra.Command{
		Use:   "enable <id>",
		Short: "Enable a reviewed external provider",
		Long: `Enable an external data provider whose reviewed JSON definition ships in the trvl binary.
Runtime custom definitions are not accepted; contribute one by pull request or use a fork.

The --accept-tos flag bypasses the interactive confirmation prompt, which is
useful for scripted/non-interactive environments.

Examples:
  trvl providers enable openstreetmap-hotels
  trvl providers enable openstreetmap-hotels --accept-tos`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProvidersEnable(args[0], acceptTOS)
		},
	}

	cmd.Flags().BoolVar(&acceptTOS, "accept-tos", false, "Accept terms of service without interactive prompt")

	return cmd
}

func runProvidersEnable(id string, acceptTOS bool) error {
	reg, err := providers.NewRegistry()
	if err != nil {
		return fmt.Errorf("enable provider: %w", err)
	}
	if reg.IsSourceOnly() {
		return enableShippedProvider(reg, id, acceptTOS)
	}

	// Try to read provider config from stdin if piped.
	var cfg providers.ProviderConfig
	cfg.ID = id

	if !term.IsTerminal(int(os.Stdin.Fd())) {
		// Stdin is piped — read JSON config.
		dec := json.NewDecoder(os.Stdin)
		if err := dec.Decode(&cfg); err != nil {
			return fmt.Errorf("parse provider config from stdin: %w", err)
		}
		// Ensure ID matches the argument.
		if cfg.ID == "" {
			cfg.ID = id
		}
	} else {
		// Interactive mode — check if provider already exists.
		if existing := reg.Get(id); existing != nil {
			cfg = *existing
		} else {
			// No existing config; prompt for basic info.
			scanner := bufio.NewScanner(os.Stdin)
			_, _ = fmt.Fprintf(os.Stderr, "  Name: ")
			if scanner.Scan() {
				cfg.Name = strings.TrimSpace(scanner.Text())
			}
			_, _ = fmt.Fprintf(os.Stderr, "  Endpoint URL: ")
			if scanner.Scan() {
				cfg.Endpoint = strings.TrimSpace(scanner.Text())
			}
			_, _ = fmt.Fprintf(os.Stderr, "  Category (flights/hotels/ground): ")
			if scanner.Scan() {
				cfg.Category = strings.TrimSpace(scanner.Text())
			}
		}
	}

	if cfg.Name == "" {
		cfg.Name = id
	}

	// Show consent prompt unless --accept-tos is set.
	if !acceptTOS {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return fmt.Errorf("interactive confirmation required; use --accept-tos for non-interactive mode")
		}

		domain := cfg.EndpointDomain()
		if domain == "" {
			domain = "(unknown)"
		}

		_, _ = fmt.Fprintf(os.Stderr, "\nProvider: %s\n", cfg.Name)
		_, _ = fmt.Fprintf(os.Stderr, "Accesses: %s\n", domain)
		_, _ = fmt.Fprintf(os.Stderr, "\nThis service may restrict automated access.\n")
		_, _ = fmt.Fprintf(os.Stderr, "By enabling, you accept responsibility for ToS compliance.\n\n")
		_, _ = fmt.Fprintf(os.Stderr, "Enable? [y/N]: ")

		scanner := bufio.NewScanner(os.Stdin)
		if !scanner.Scan() {
			return fmt.Errorf("enable cancelled")
		}
		answer := strings.TrimSpace(strings.ToLower(scanner.Text()))
		if answer != "y" && answer != "yes" {
			fmt.Println("Cancelled.")
			return nil
		}
	}

	cfg.Consent = &providers.ConsentRecord{
		Granted:   true,
		Timestamp: time.Now(),
		Domain:    cfg.EndpointDomain(),
	}
	if err := reg.Save(&cfg); err != nil {
		return fmt.Errorf("save provider: %w", err)
	}

	fmt.Printf("Provider %q enabled.\n", cfg.Name)
	return nil
}

func enableShippedProvider(reg *providers.Registry, id string, acceptTOS bool) error {
	shipped := reg.Get(id)
	if shipped == nil {
		return fmt.Errorf("provider %q is not shipped with this binary; contribute a reviewed JSON definition or use a fork", id)
	}
	_, _ = fmt.Fprintf(os.Stderr, "\n%s\n\n", providers.ConsentNotice(shipped.EndpointDomain()))
	if !acceptTOS {
		if interactive := term.IsTerminal(int(os.Stdin.Fd())); !interactive {
			return fmt.Errorf("enabling a shipped provider non-interactively requires --accept-tos")
		}
		_, _ = fmt.Fprintf(os.Stderr, "Enable reviewed provider %q at %s? [y/N]: ", shipped.Name, shipped.EndpointDomain())
		scanner := bufio.NewScanner(os.Stdin)
		if !scanner.Scan() {
			return fmt.Errorf("enable cancelled")
		}
		answer := strings.TrimSpace(strings.ToLower(scanner.Text()))
		if answer != "y" && answer != "yes" {
			fmt.Println("Cancelled.")
			return nil
		}
	}
	copy := *shipped
	copy.Consent = &providers.ConsentRecord{
		Granted:   true,
		Timestamp: time.Now(),
		Domain:    copy.EndpointDomain(),
	}
	if err := reg.Save(&copy); err != nil {
		return fmt.Errorf("enable shipped provider: %w", err)
	}
	fmt.Printf("Provider %q enabled from its reviewed embedded definition.\n", copy.Name)
	return nil
}

// --- disable ---

func providersDisableCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "disable <id>",
		Short: "Disable a reviewed provider",
		Long: `Disable a provider preference. Its reviewed embedded definition is not removed.
Prompts for confirmation unless stdin is not a terminal.

Examples:
  trvl providers disable openstreetmap-hotels`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProvidersDisable(args[0])
		},
	}
}

func runProvidersDisable(id string) error {
	reg, err := providers.NewRegistry()
	if err != nil {
		return fmt.Errorf("disable provider: %w", err)
	}

	cfg := reg.Get(id)
	if cfg == nil {
		return fmt.Errorf("provider %q not found", id)
	}

	// Confirm disabling interactively.
	if term.IsTerminal(int(os.Stdin.Fd())) {
		_, _ = fmt.Fprintf(os.Stderr, "Disable provider %q? [y/N]: ", cfg.Name)
		scanner := bufio.NewScanner(os.Stdin)
		if !scanner.Scan() {
			return fmt.Errorf("disable cancelled")
		}
		answer := strings.TrimSpace(strings.ToLower(scanner.Text()))
		if answer != "y" && answer != "yes" {
			fmt.Println("Cancelled.")
			return nil
		}
	}

	// The offered provider's disable also answers the first-search offer
	// (#912) with no, in the same write; MCP remove_provider deliberately does not.
	if id == providers.OfferedProvider {
		if err := reg.DisableAndDecline(id); err != nil {
			return fmt.Errorf("disable provider: %w", err)
		}
	} else if err := reg.Delete(id); err != nil {
		return fmt.Errorf("disable provider: %w", err)
	}

	fmt.Printf("Provider %q disabled.\n", cfg.Name)
	return nil
}

// --- reset ---

func providersResetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "reset <id>",
		Short: "Clear a provider circuit breaker",
		Long: `Clear the error counter and last-error fields for a configured provider.

Use this after fixing upstream login, browser session, or a temporary provider
block. Provider endpoint details are fixed by the reviewed embedded definition.

Examples:
  trvl providers reset openstreetmap-hotels`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProvidersReset(args[0])
		},
	}
}

func runProvidersReset(id string) error {
	reg, err := providers.NewRegistry()
	if err != nil {
		return fmt.Errorf("reset provider: %w", err)
	}
	if err := reg.ResetBreaker(id); err != nil {
		return fmt.Errorf("reset provider %q: %w", id, err)
	}
	fmt.Printf("Provider %q circuit breaker reset.\n", id)
	return nil
}

// --- status ---

func providersStatusCmd() *cobra.Command {
	var probe bool

	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show health status of all providers",
		Long: `Show the health status of all configured providers.

Each provider is classified as:
  healthy       last successful request within 24 hours
  stale         last successful request more than 24 hours ago
  error         has a recorded error
  unconfigured  no requests have been made yet

Use --probe to run a live test request against each provider (slow).

Examples:
  trvl providers status
  trvl providers status --probe
  trvl providers status --format json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProvidersStatus(cmd, args, probe)
		},
	}

	cmd.Flags().BoolVar(&probe, "probe", false, "Run a live test request against each provider")

	return cmd
}

func runProvidersStatus(cmd *cobra.Command, _ []string, probe bool) error {
	reg, err := providers.NewRegistry()
	if err != nil {
		return fmt.Errorf("providers status: %w", err)
	}
	configs := reg.List()

	f, _ := cmd.Flags().GetString("format")
	if f == "json" {
		return models.FormatJSON(os.Stdout, providers.CredentialFreeViews(configs))
	}

	if len(configs) == 0 {
		fmt.Println("No reviewed optional providers are enabled.")
		fmt.Println("Run 'trvl providers enable openstreetmap-hotels' to enable a shipped definition.")
		return nil
	}

	headers := []string{"Name", "Category", "Status", "Last Success", "Last Error"}
	rows := make([][]string, 0, len(configs))

	for _, cfg := range configs {
		status := classifyProviderStatus(cfg)
		displayStatus := colorProviderStatus(status)

		lastSuccess := relativeTimeStr(cfg.LastSuccess)

		lastErr := "-"
		if cfg.LastError != "" {
			lastErr = truncateStr(cfg.LastError, 80)
		}

		rows = append(rows, []string{
			cfg.Name,
			cfg.Category,
			displayStatus,
			lastSuccess,
			lastErr,
		})
	}

	models.Banner(os.Stdout, "\U0001F50C", "Provider Status", fmt.Sprintf("%d configured", len(configs)))
	fmt.Println()
	models.FormatTable(os.Stdout, headers, rows)

	// Show stale/error summary.
	var staleNames, errorNames []string
	for _, cfg := range configs {
		status := classifyProviderStatus(cfg)
		switch status {
		case "stale":
			staleNames = append(staleNames, cfg.ID)
		case "error":
			errorNames = append(errorNames, cfg.ID)
		}
	}
	if len(errorNames) > 0 {
		fmt.Println()
		_, _ = fmt.Fprintf(os.Stderr, "  %s Errors: %s\n",
			models.Red("!"), strings.Join(errorNames, ", "))
	}
	if len(staleNames) > 0 {
		if len(errorNames) == 0 {
			fmt.Println()
		}
		_, _ = fmt.Fprintf(os.Stderr, "  %s Stale: %s (no success in 24h)\n",
			models.Yellow("!"), strings.Join(staleNames, ", "))
	}

	// Probe mode: run a live test against each provider.
	if probe {
		fmt.Println()
		fmt.Println(models.Bold("Running live probes..."))
		fmt.Println()
		runStatusProbes(cmd.Context(), configs)
	}

	return nil
}
