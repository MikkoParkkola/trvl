package inboxparser

import (
	"slices"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/trips"
)

// IngestSummary reports what an ingest run added to a trip.
type IngestSummary struct {
	trips.MergeSummary
	// BookingsAdded counts top-level bookings appended to trip.Bookings.
	BookingsAdded int `json:"bookings_added"`
	// Parsed counts raw messages that were recognised and parsed.
	Parsed int `json:"parsed"`
	// Unrecognised counts raw messages no provider matched.
	Unrecognised int `json:"unrecognised"`
	// UnrecognisedMails are the positions of those messages in the input.
	UnrecognisedMails []int `json:"-"`
	// NotImported lists bookings that are cancelled, on hold or incomplete.
	NotImported []NotImported `json:"not_imported,omitempty"`
}

// IngestConfirmations parses each raw confirmation email and merges the results
// into the trip, populating trip.Legs and trip.Workspace.ImportedRecords via
// trips.MergeReservationArtifacts and trip.Bookings directly from the parsed
// records. Unrecognised messages are counted and skipped (no error, no panic).
//
// This is the no-manual-entry ingest path: the caller hands over raw bytes and
// receives a fully populated trip plus a summary of what changed.
func IngestConfirmations(t trips.Trip, raws [][]byte) (trips.Trip, IngestSummary) {
	var (
		records []trips.ImportedRecord
		legs    []trips.TripLeg
		summary IngestSummary
	)

	results := make([]Result, len(raws))
	for i, raw := range raws {
		results[i] = Parse(raw)
		if results[i].empty() {
			summary.Unrecognised++
			summary.UnrecognisedMails = append(summary.UnrecognisedMails, i)
			continue
		}
		summary.Parsed++
	}
	dropCancelled(results)
	for _, res := range results {
		for _, r := range res.Reservations {
			records = append(records, r.Record)
			legs = append(legs, r.Legs...)
		}
		for _, n := range res.NotImported {
			for _, leg := range t.Legs {
				n.StillInTrip = n.StillInTrip || n.isLeg(leg)
			}
			summary.NotImported = append(summary.NotImported, n)
		}
	}

	merged, ms := trips.MergeReservationArtifacts(t, records, legs, nil)
	summary.MergeSummary = ms

	before := len(merged.Bookings)
	merged.Bookings = mergeBookings(merged.Bookings, records)
	summary.BookingsAdded = len(merged.Bookings) - before

	return merged, summary
}

// isLeg reports whether n is about this leg.
func (n NotImported) isLeg(leg trips.TripLeg) bool {
	return n.Reference != "" && n.Start != "" && n.Type == leg.Type && n.Reference == leg.Reference && n.Start == leg.StartTime &&
		(n.Provider == "" || leg.Provider == "" || strings.EqualFold(n.Provider, leg.Provider))
}

// dropCancelled removes legs that another mail of the same import cancels,
// unless a later mail confirms them again.
func dropCancelled(results []Result) {
	for _, by := range results {
		for _, n := range by.NotImported {
			if n.Status != "cancelled" {
				continue
			}
			for i := range results {
				res := &results[i]
				if !by.Date.IsZero() && res.Date.After(by.Date) {
					continue
				}
				for j := range res.Reservations {
					res.Reservations[j].Legs = slices.DeleteFunc(res.Reservations[j].Legs, n.isLeg)
				}
				res.Reservations = slices.DeleteFunc(res.Reservations, func(r Reservation) bool { return len(r.Legs) == 0 })
			}
		}
	}
}

// mergeBookings appends a top-level Booking for each parsed record, skipping any
// whose provider+reference pair is already present so re-ingesting the same mail
// is idempotent.
func mergeBookings(existing []trips.Booking, records []trips.ImportedRecord) []trips.Booking {
	seen := make(map[string]bool, len(existing))
	for _, b := range existing {
		seen[bookingKey(b.Provider, b.Reference)] = true
	}
	out := append([]trips.Booking(nil), existing...)
	for _, r := range records {
		key := bookingKey(r.Provider, r.Reference)
		if r.Reference == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, trips.Booking{
			Type:        r.Type,
			Provider:    r.Provider,
			Reference:   r.Reference,
			Price:       r.Price,
			Currency:    r.Currency,
			ConfirmedAt: time.Now(),
			Notes:       r.Notes,
		})
	}
	return out
}

func bookingKey(provider, reference string) string {
	return provider + "\x00" + reference
}
