package main

import (
	"fmt"
	"os"

	"github.com/MikkoParkkola/trvl/internal/baggage"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/spf13/cobra"
)

func baggageCmd() *cobra.Command {
	var (
		all         bool
		carryOnOnly bool
	)

	cmd := &cobra.Command{
		Use:   "baggage [AIRLINE]",
		Short: "Show airline baggage allowance rules",
		Long: `Look up baggage rules for airlines — the free small bag, the cabin bag and the checked bag of the cheapest economy fare.

Examples:
  trvl baggage finnair            # by name
  trvl baggage KL                 # by code: KLM rules
  trvl baggage FR                 # by code: Ryanair rules
  trvl baggage --all              # list all airlines
  trvl baggage --all --format json
  trvl baggage --carry-on-only    # only airlines whose cheapest fare has a cabin bag`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && !all && !carryOnOnly {
				return cmd.Help()
			}

			if all || carryOnOnly {
				airlines := baggage.All()
				if carryOnOnly {
					var filtered []baggage.AirlineBaggage
					for _, ab := range airlines {
						if !ab.OverheadOnly {
							filtered = append(filtered, ab)
						}
					}
					airlines = filtered
				}
				if format == "json" {
					return models.FormatJSON(os.Stdout, airlines)
				}
				return printBaggageList(airlines)
			}

			// Single airline lookup
			ab, ok := baggage.Find(args[0])
			if !ok {
				return fmt.Errorf("unknown airline %q — use --all to see available airlines", args[0])
			}
			if format == "json" {
				return models.FormatJSON(os.Stdout, ab)
			}
			return printBaggageDetail(ab)
		},
	}

	cmd.Flags().BoolVar(&all, "all", false, "List all airlines")
	cmd.Flags().BoolVar(&carryOnOnly, "carry-on-only", false, "Only show airlines with full overhead carry-on included in base fare")
	return cmd
}

func printBaggageDetail(ab baggage.AirlineBaggage) error {
	models.Banner(os.Stdout, "✈️", fmt.Sprintf("Baggage rules · %s (%s)", ab.Name, ab.Code))
	fmt.Println()

	for _, line := range ab.Lines() {
		fmt.Printf("  %s\n", line)
	}
	return nil
}

func printBaggageList(airlines []baggage.AirlineBaggage) error {
	models.Banner(os.Stdout, "✈️", "Airline Baggage Rules")
	fmt.Println()

	headers := []string{"Code", "Airline", "Free small bag", "Cabin bag", "Checked bag"}
	var rows [][]string
	for _, ab := range airlines {
		small := ab.SmallBag
		if small == "" {
			small = "not confirmed"
		}
		cabin, checked := ab.Row()
		rows = append(rows, []string{ab.Code, ab.Name, small, cabin, checked})
	}
	models.FormatTable(os.Stdout, headers, rows)
	fmt.Println("Cheapest economy fare. Dearer fares include more. Sizes and notes: trvl baggage <airline>")
	return nil
}
