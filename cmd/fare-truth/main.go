// Command fare-truth prepares recorded fares for measuring trvl's best-trip
// search. It is a developer tool and not part of the released program:
//
//	unzip -p fares.zip | fare-truth slice DAYS   one file of tickets for each search day
//	fare-truth ask DAYS SEED COUNT               questions as JSON, drawn from those days
//	fare-truth cheapest DAYS > TABLE             the cheapest fare of each route and day
//	fare-truth replay SEED < TABLE               searches a cache and a price model save, as JSON
//
// The replay in internal/optimizer answers and scores the questions.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/MikkoParkkola/trvl/internal/faretruth"
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "fare-truth:", err)
		os.Exit(1)
	}
}

func run(args []string, in io.Reader, out io.Writer) error {
	switch {
	case len(args) == 2 && args[0] == "slice":
		days, err := faretruth.Slice(in, args[1])
		if err == nil {
			_, err = fmt.Fprintln(out, len(days), "search days")
		}
		return err
	case len(args) == 4 && args[0] == "ask":
		seed, errSeed := strconv.ParseUint(args[2], 10, 64)
		count, errCount := strconv.Atoi(args[3])
		if err := errors.Join(errSeed, errCount); err != nil {
			return err
		}
		files, err := filepath.Glob(filepath.Join(args[1], "*.csv"))
		if err != nil {
			return err
		}
		var days []*faretruth.Day
		for _, f := range files {
			day, err := faretruth.ReadDay(f)
			if err != nil {
				return err
			}
			days = append(days, day)
		}
		questions, err := faretruth.Ask(days, seed, count)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(questions)
	case len(args) == 2 && args[0] == "cheapest":
		return faretruth.WriteCheapest(out, args[1])
	case len(args) == 2 && args[0] == "replay":
		seed, err := strconv.ParseUint(args[1], 10, 64)
		if err != nil {
			return err
		}
		table, err := faretruth.ReadCheapest(in)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(faretruth.Replay(table, seed, []int{50, 200, 1000}))
	}
	return errors.New("usage: fare-truth slice DAYS < fares.csv | ask DAYS SEED COUNT | cheapest DAYS > TABLE | replay SEED < TABLE")
}
