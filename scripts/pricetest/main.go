// Command pricetest measures how often an AI assistant quotes the flight price
// a buyer really pays, with and without trvl. docs/price-test.md has the rules.
// Run it from the top of the repository:
//
//	go run ./scripts/pricetest draw 2027-01-05 DIR
//	go run ./scripts/pricetest ask DIR
//	go run ./scripts/pricetest score DIR [SECOND.csv]
package main

import (
	"errors"
	"fmt"
	"os"
	"time"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "pricetest:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	switch {
	case len(args) == 3 && args[0] == "draw":
		day, err := time.Parse(time.DateOnly, args[1])
		if err != nil {
			return err
		}
		airports, err := largeAirports("internal/models/data/airport_coords.csv")
		if err != nil {
			return err
		}
		return writeDraw(args[2], day, airports)
	case len(args) == 2 && args[0] == "ask":
		used, err := versions()
		if err != nil {
			return err
		}
		return askNext(args[1], func() time.Time { return time.Now().UTC() }, used, askClaude)
	case len(args) == 2 && args[0] == "score":
		return show(scoreDir(args[1], ""))
	case len(args) == 3 && args[0] == "score":
		return show(compare(args[1], args[2]))
	}
	return errors.New("usage: pricetest draw YYYY-MM-DD DIR | ask DIR | score DIR [SECOND.csv]")
}

func show(report string, err error) error {
	if err == nil {
		fmt.Print(report)
	}
	return err
}
