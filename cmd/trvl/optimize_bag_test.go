package main

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/optimizer"
)

// A direct booking without its bag fee is not called the cheapest when another
// option ranks first.
func TestPrintOptimizeResults_BaselineWithoutItsBagFee(t *testing.T) {
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	defer func() { os.Stdout = old }()
	direct := optimizer.BookingOption{Rank: 2, Strategy: "Direct booking (bag fee not included: airline's bag rules not known)", AllInCost: 100, Currency: "EUR"}
	printOptimizeResults(&optimizer.OptimizeResult{Success: true, Baseline: &direct, Options: []optimizer.BookingOption{
		{Rank: 1, Strategy: "Fly another day", AllInCost: 120, Currency: "EUR"}, direct,
	}}, "", nil, false)
	_ = w.Close()
	out, _ := io.ReadAll(r)
	if s := string(out); strings.Contains(s, "already the cheapest") || !strings.Contains(s, "leaves out its bag fee") {
		t.Errorf("summary calls a fare without its bag fee the cheapest:\n%s", s)
	}
}
