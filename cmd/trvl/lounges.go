package main

import (
	"context"
	"fmt"
	"os"

	"github.com/MikkoParkkola/trvl/internal/lounges"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/preferences"
	"github.com/spf13/cobra"
)

func loungesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "lounges AIRPORT",
		Short: "Search airport lounges and check which list your card",
		Long: `Find airport lounges and see which ones list your Priority Pass. A lounge can still
charge or refuse entry: its page has the rules.

The lounges come from Priority Pass's own pages, read when you ask. Airline and
card-company lounges are not covered.

Examples:
  trvl lounges HEL
  trvl lounges LHR --format json
  trvl lounges JFK`,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: airportCompletion,
		RunE: func(cmd *cobra.Command, args []string) error {
			airport, err := airportArg("airport", args[0])
			if err != nil {
				return err
			}

			ctx, cancel := context.WithTimeout(cmd.Context(), cliTimeout)
			defer cancel()

			result, err := lounges.SearchLounges(ctx, airport)
			if err != nil {
				return fmt.Errorf("lounge search: %w", err)
			}

			prefs, _ := preferences.Load()
			if prefs != nil {
				lounges.AnnotateAccess(result, prefs.LoungeCards)
			}

			if format == "json" {
				return models.FormatJSON(os.Stdout, result)
			}

			return printLoungesTable(result)
		},
	}
	return cmd
}

func printLoungesTable(result *lounges.SearchResult) error {
	models.Banner(os.Stdout, "🛋️", fmt.Sprintf("Lounges · %s", result.Airport), fmt.Sprintf("%d listed by Priority Pass", result.Count))
	fmt.Println()
	if result.Count == 0 {
		fmt.Printf("  Priority Pass lists no lounge at %s.\n", result.Airport)
	} else {
		rows := make([][]string, 0, len(result.Lounges))
		for _, l := range result.Lounges {
			yours := ""
			if len(l.AccessibleWith) > 0 {
				yours = models.Green("✓")
			}
			rows = append(rows, []string{l.Name, l.Terminal, l.OpenHours, yours})
		}
		models.FormatTable(os.Stdout, []string{"Name", "Terminal", "Hours", "Your card"}, rows)
	}
	fmt.Println()
	if result.OtherPlaces > 0 {
		fmt.Printf("  Other places there that take Priority Pass: %d\n", result.OtherPlaces)
	}
	if !result.ReadAt.IsZero() {
		fmt.Printf("  Source: %s, read %s\n", result.Source, result.ReadAt.Format("2006-01-02 15:04"))
	}
	fmt.Println("  " + models.Dim(lounges.NotCovered))
	return nil
}
