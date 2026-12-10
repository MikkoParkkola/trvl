package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/spf13/cobra"
)

func airportsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "airports CITY_OR_CODE",
		Short: "Find the airports serving a city, with coordinates",
		Long: `List the airports that serve a city, or look one up by IATA code, with
name, country and latitude/longitude. Works offline.

Examples:
  trvl airports Berlin
  trvl airports london --format json
  trvl airports HEL`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			result := models.LookupAirports(args[0])
			if format == "json" {
				return models.FormatJSON(os.Stdout, result)
			}
			if !result.Success {
				_, _ = fmt.Fprintf(os.Stderr, "No airports found for %q.\n", result.Query)
				return nil
			}
			models.Banner(os.Stdout, "🛫", fmt.Sprintf("Airports · %s", result.Query), fmt.Sprintf("%d airport(s)", result.Count))
			fmt.Println()
			headers := []string{"Code", "Name", "City", "Country", "Lat", "Lon"}
			var rows [][]string
			for _, a := range result.Airports {
				rows = append(rows, []string{a.Code, a.Name, a.City, strings.ToUpper(a.Country),
					fmt.Sprintf("%.4f", a.Latitude), fmt.Sprintf("%.4f", a.Longitude)})
			}
			models.FormatTable(os.Stdout, headers, rows)
			return nil
		},
	}
}
