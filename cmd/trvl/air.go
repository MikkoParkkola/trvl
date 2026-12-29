package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/weather"
	"github.com/spf13/cobra"
)

func airCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "air CITY",
		Short: "Show current air quality for a city (free, no API key)",
		Long: `Fetch current air quality for any city using the Open-Meteo Air Quality API
(free, no API key). Reports the European AQI band plus key pollutants.

Examples:
  trvl air "Funchal"
  trvl air "Helsinki" --format json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			city, err := placeArg(args[0])
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), 20*time.Second)
			defer cancel()

			res, err := weather.GetAirQuality(ctx, city)
			if err != nil {
				return err
			}
			f, _ := cmd.Flags().GetString("format")
			if f == "json" || !res.Success {
				return endLookup(os.Stdout, f, res, "air quality", res.Error)
			}
			models.Banner(os.Stdout, "💨", fmt.Sprintf("Air quality · %s", res.City),
				fmt.Sprintf("%s AQI %.0f — %s", weather.AQIEmoji(res.AQI), res.AQI, res.Category))
			fmt.Println()
			fmt.Printf("  European AQI : %.0f (%s)\n", res.AQI, res.Category)
			fmt.Printf("  PM2.5        : %.1f µg/m³\n", res.PM25)
			fmt.Printf("  PM10         : %.1f µg/m³\n", res.PM10)
			fmt.Printf("  Ozone        : %.1f µg/m³\n", res.Ozone)
			fmt.Printf("  NO₂          : %.1f µg/m³\n", res.NO2)
			if res.Time != "" {
				fmt.Printf("  As of        : %s\n", res.Time)
			}
			fmt.Println()
			fmt.Println("  " + res.Attribution)
			return nil
		},
	}
	return cmd
}

func sunCmd() *cobra.Command {
	var date string
	cmd := &cobra.Command{
		Use:   "sun CITY",
		Short: "Show sunrise, sunset & twilight for a city (free, no API key)",
		Long: `Fetch sunrise, sunset, solar noon and civil twilight for any city using
sunrise-sunset.org (free, no API key). Times are the city's own local time.

Examples:
  trvl sun "Funchal"
  trvl sun "Helsinki" --date 2026-06-21 --format json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			city, err := placeArg(args[0])
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), 20*time.Second)
			defer cancel()

			res, err := weather.GetSunTimes(ctx, city, date)
			if err != nil {
				return err
			}
			f, _ := cmd.Flags().GetString("format")
			if f == "json" || !res.Success {
				return endLookup(os.Stdout, f, res, "sun times", res.Error)
			}
			printSunTimes(os.Stdout, res)
			return nil
		},
	}
	cmd.Flags().StringVar(&date, "date", "", "Date (YYYY-MM-DD); default today")
	return cmd
}

// endLookup writes res when JSON was asked for, and returns the lookup's
// failure so that the command ends with an error status.
func endLookup(w io.Writer, format string, res any, what, failure string) error {
	var failed error
	if failure != "" {
		failed = fmt.Errorf("%s lookup failed: %s", what, failure)
	}
	if format == "json" {
		return errors.Join(models.FormatJSON(w, res), afterOwnJSON(failed))
	}
	return failed
}

// printSunTimes writes the sun times table. An event that does not happen that
// day prints "none", and the polar night and the midnight sun each get one
// plain line (#1080).
func printSunTimes(w io.Writer, res *weather.SunTimesResult) {
	orNone := func(t string) string {
		if t == "" {
			return "none"
		}
		at, err := time.Parse(time.RFC3339, t)
		if err != nil {
			return t
		}
		if day := at.Format(time.DateOnly); res.Date != "" && day != res.Date {
			return at.Format("15:04") + " on " + day // after midnight, in a bright summer night
		}
		return at.Format("15:04")
	}
	models.Banner(w, "🌅", "Sun times · "+res.City, fmt.Sprintf("%s, local time (%s)", res.Date, res.TimeZone))
	_, _ = fmt.Fprintln(w)
	switch res.SunStatus {
	case "polar_night":
		_, _ = fmt.Fprintln(w, "  The sun does not rise on this day (polar night).")
		_, _ = fmt.Fprintln(w)
	case "midnight_sun":
		_, _ = fmt.Fprintln(w, "  The sun does not set on this day (midnight sun).")
		_, _ = fmt.Fprintln(w)
	}
	_, _ = fmt.Fprintf(w, "  Dawn (civil) : %s\n", orNone(res.CivilTwilightBegin))
	_, _ = fmt.Fprintf(w, "  Sunrise      : %s\n", orNone(res.Sunrise))
	_, _ = fmt.Fprintf(w, "  Solar noon   : %s\n", orNone(res.SolarNoon))
	_, _ = fmt.Fprintf(w, "  Sunset       : %s\n", orNone(res.Sunset))
	_, _ = fmt.Fprintf(w, "  Dusk (civil) : %s\n", orNone(res.CivilTwilightEnd))
	_, _ = fmt.Fprintf(w, "  Day length   : %dh %02dm\n", res.DayLength/3600, (res.DayLength%3600)/60)
	_, _ = fmt.Fprintln(w)
	_, _ = fmt.Fprintln(w, "  "+res.Attribution)
}
