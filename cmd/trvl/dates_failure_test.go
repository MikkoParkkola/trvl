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
