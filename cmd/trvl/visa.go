package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/visa"
	"github.com/spf13/cobra"
)

func visaCmd() *cobra.Command {
	var (
		passport    string
		destination string
		listAll     bool
	)

	cmd := &cobra.Command{
		Use:   "visa [PASSPORT DESTINATION]",
		Short: "Check visa and entry requirements for a passport→destination pair",
		Long: `Look up visa requirements between countries, by name or ISO country code.

Examples:
  trvl visa FI JP
  trvl visa Finland "South Korea"
  trvl visa --passport FI --destination JP
  trvl visa --passport US --destination TH
  trvl visa --passport GB --destination CN --format json
  trvl visa --list                             # list all supported country codes`,
		Args: cobra.MaximumNArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			if listAll {
				codes := visa.ListCountries()
				if format == "json" {
					type entry struct {
						Code string `json:"code"`
						Name string `json:"name"`
					}
					var entries []entry
					for _, c := range codes {
						entries = append(entries, entry{Code: c, Name: visa.CountryName(c)})
					}
					return models.FormatJSON(os.Stdout, entries)
				}
				models.Banner(os.Stdout, "🌍", "Supported Countries")
				fmt.Println()
				for _, c := range codes {
					fmt.Printf("  %s  %s\n", c, visa.CountryName(c))
				}
				fmt.Println()
				return nil
			}

			if len(args) > 0 {
				if len(args) != 2 || passport != "" || destination != "" {
					return fmt.Errorf("give the passport country, then the destination, for example: trvl visa FI JP")
				}
				passport, destination = args[0], args[1]
			}
			if passport == "" || destination == "" {
				return fmt.Errorf("give the passport country and the destination, for example: trvl visa FI JP")
			}

			result := visa.Lookup(passport, destination)

			if format == "json" {
				return models.FormatJSON(os.Stdout, result)
			}

			if !result.Success {
				return errors.New(result.Error)
			}

			return printVisaResult(result)
		},
	}

	cmd.Flags().StringVar(&passport, "passport", "", "Passport country, name or code (e.g. FI)")
	cmd.Flags().StringVar(&destination, "destination", "", "Destination country, name or code (e.g. JP)")
	cmd.Flags().BoolVar(&listAll, "list", false, "List all supported country codes")
	return cmd
}

func printVisaResult(result visa.Result) error {
	req := result.Requirement
	from := visa.CountryName(req.Passport)
	to := visa.CountryName(req.Destination)

	models.Banner(os.Stdout, "🌍", fmt.Sprintf("Visa · %s (%s) → %s (%s)", from, req.Passport, to, req.Destination))
	fmt.Println()

	emoji := visa.StatusEmoji(req.Status)
	statusLabel := strings.ReplaceAll(req.Status, "-", " ")
	statusLabel = strings.ToUpper(statusLabel[:1]) + statusLabel[1:]

	fmt.Printf("  Status:    %s %s\n", emoji, colorizeVisaStatus(req.Status, statusLabel))

	if req.MaxStay != "" {
		fmt.Printf("  Max stay:  %s\n", req.MaxStay)
	}

	if req.Notes != "" {
		fmt.Println()
		fmt.Printf("  %s\n", models.Dim(req.Notes))
	}

	fmt.Println()
	note := "Data is advisory only. Always verify with the destination embassy before travel."
	if result.RulesAsOf != "" {
		note = "Rules as of " + result.RulesAsOf + ". " + note
	}
	fmt.Println("  " + models.Dim(note))
	fmt.Println()
	return nil
}

func colorizeVisaStatus(status, label string) string {
	switch status {
	case "visa-free", "freedom-of-movement":
		return models.Green(label)
	case "visa-on-arrival":
		return models.Yellow(label)
	case "e-visa":
		return models.Yellow(label)
	case "visa-required":
		return models.Red(label)
	default:
		return label
	}
}
