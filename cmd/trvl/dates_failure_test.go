package main

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11488: a date range with no prices where a sub-search failed is a
// failed range, not "no prices"; prices from another duration keep it a
// success, and the note is kept either way.
func TestMergedDatesFailureIsNotAnEmptySuccess(t *testing.T) {
	failed := &models.DateSearchResult{Error: "no date priced; 2027-03-01: kiwi timed out", Note: "sweep note"}
	merged := &models.DateSearchResult{Success: true}
	mergeDateResults(merged, failed)
	finalizeMergedDates(merged)
	if merged.Success || merged.Error != failed.Error || merged.Note != "sweep note" {
		t.Fatalf("all failed: %+v, want a failure carrying the error and the note", merged)
	}

	priced := &models.DateSearchResult{Success: true, Count: 1,
		Dates: []models.DatePriceResult{{Date: "2027-03-02", Price: 80, Currency: "EUR"}}}
	merged = &models.DateSearchResult{Success: true}
	mergeDateResults(merged, failed)
	mergeDateResults(merged, priced)
	finalizeMergedDates(merged)
	if !merged.Success || merged.Count != 1 || merged.Error != "" {
		t.Fatalf("one duration priced: %+v, want a success with 1 date and no error", merged)
	}
}

// MIK-11523: dates in different currencies are never ordered by raw amount:
// the range's main currency sorts first by price, then each other currency.
func TestMergedDatesSortWithinACurrency(t *testing.T) {
	r := &models.DateSearchResult{Success: true, Dates: []models.DatePriceResult{
		{Date: "2027-03-01", Price: 120, Currency: "EUR"},
		{Date: "2027-03-02", Price: 90, Currency: "USD"},
		{Date: "2027-03-03", Price: 100, Currency: "EUR"},
	}}
	finalizeMergedDates(r)
	got := []string{r.Dates[0].Date, r.Dates[1].Date, r.Dates[2].Date}
	if got[0] != "2027-03-03" || got[1] != "2027-03-01" || got[2] != "2027-03-02" {
		t.Fatalf("order %v; want EUR 100, EUR 120, then USD 90", got)
	}
}

// MIK-11523 DATES.4: each stay length's gaps survive the merge, named by the
// stay length, even when two lengths report the same text.
func TestMergedDatesKeepEveryPartialRange(t *testing.T) {
	same := "partial: 1 searched in part (2027-03-01)."
	a := &models.DateSearchResult{Success: true, Partial: same}
	b := &models.DateSearchResult{Success: true, Partial: same}
	merged := &models.DateSearchResult{Success: true}
	labelStayPartial(a, 3)
	labelStayPartial(b, 4)
	mergeDateResults(merged, a)
	mergeDateResults(merged, b)
	if merged.Partial != "3 nights: "+same+" 4 nights: "+same {
		t.Fatalf("merged partial %q, want both stay lengths' gaps, labelled", merged.Partial)
	}
}
