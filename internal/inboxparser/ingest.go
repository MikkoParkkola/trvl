package inboxparser

import (
	"slices"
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

// isLeg reports whether n is about this leg. The supplier is not compared: one
// mail can name the hotel and another the site that sold it. A cancellation that
// names one flight without its time matches none: which leg it means is unknown.
func (n NotImported) isLeg(leg trips.TripLeg) bool {
	if n.Reference == "" || n.Type != leg.Type || n.Reference != leg.Reference {
		return false
	}
	if len(n.Start) == len(leg.StartTime) {
		return n.Start == leg.StartTime
	}
	return (n.Start == "" && n.whole && n.Status == cancelled) || (n.Start != "" && day(n.Start) == day(leg.StartTime))
}

// dropCancelled removes legs that another mail of the same import cancels,
// unless a later mail confirms them again. When only one of the two mails is
// dated the order is unknown: the leg stays and the cancellation is listed.
func dropCancelled(results []Result) {
	cancels := map[string][]NotImported{}
	for _, res := range results {
		for _, n := range res.NotImported {
			if n.Status == cancelled {
				cancels[n.Reference] = append(cancels[n.Reference], n)
			}
		}
	}
	for i := range results {
		res := &results[i]
		for j := range res.Reservations {
			r := &res.Reservations[j]
			before, first := len(r.Legs), r.Legs[0].StartTime
			r.Legs = slices.DeleteFunc(r.Legs, func(leg trips.TripLeg) bool {
				return slices.ContainsFunc(cancels[r.Record.Reference], func(n NotImported) bool {
					return n.isLeg(leg) && !r.sent.After(n.sent) && r.sent.IsZero() == n.sent.IsZero()
				})
			})
			if len(r.Legs) > 0 && len(r.Legs) < before {
				r.routeFromLegs()
				if r.Legs[0].StartTime != first {
					r.Record.Notes = "" // the number of the cancelled flight
				}
			}
		}
		res.Reservations = slices.DeleteFunc(res.Reservations, func(r Reservation) bool { return len(r.Legs) == 0 })
	}
}

// mergeBookings appends a top-level Booking for each parsed record. A booking
// that is already present is not added again, so re-ingesting the same mail is
// idempotent; it only gains a price it did not have.
func mergeBookings(existing []trips.Booking, records []trips.ImportedRecord) []trips.Booking {
	out := append([]trips.Booking(nil), existing...)
	index := make(map[string]int, len(existing))
	for i, b := range existing {
		index[bookingKey(b.Type, b.Provider, b.Reference)] = i
	}
	for _, r := range records {
		if r.Reference == "" {
			continue
		}
		i, ok := index[bookingKey(r.Type, r.Provider, r.Reference)]
		if !ok { // a booking saved by hand may have no type
			untyped := bookingKey("", r.Provider, r.Reference)
			if i, ok = index[untyped]; ok {
				out[i].Type = r.Type
				delete(index, untyped)
				index[bookingKey(r.Type, r.Provider, r.Reference)] = i
			}
		}
		if ok {
			if out[i].Price == 0 {
				out[i].Price, out[i].Currency = r.Price, r.Currency
			}
			continue
		}
		index[bookingKey(r.Type, r.Provider, r.Reference)] = len(out)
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

func bookingKey(kind, provider, reference string) string {
	return kind + "\x00" + provider + "\x00" + reference
}
