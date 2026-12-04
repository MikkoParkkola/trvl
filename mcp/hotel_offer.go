package mcp

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/MikkoParkkola/trvl/internal/providers"
)

// offerRegistry is the provider registry the hotel search tools offer Airbnb
// from (#912). The server sets it beside the hotel runtime; nil turns the offer off.
var offerRegistry atomic.Pointer[providers.Registry]

func setOfferRegistry(reg *providers.Registry) { offerRegistry.Store(reg) }

// serverOffersAirbnb lets server start-up install the offer registry. Package
// tests switch it off (see TestMain) so one test's server cannot leave the
// offer armed for the next test's hotel handler.
var serverOffersAirbnb = true

// offerInFlight keeps a second concurrent search from asking again while the
// user is still looking at the first question.
var offerInFlight atomic.Bool

// offerWait caps how long a search waits for the user's answer. After it the
// search runs without Airbnb; the answer, when it comes, still counts.
var offerWait = 45 * time.Second

// airbnbOfferNote tells the assistant how the user can turn Airbnb on. It is
// never allowed to answer for them.
const airbnbOfferNote = "Airbnb listings are off. Airbnb's robots.txt disallows automated search, so only the user can turn them on: ask them, and if they agree they run `trvl providers enable airbnb` in a terminal (or `trvl providers disable airbnb` to stop this note). Do not enable it on their behalf."

// offerSchema is the one-field form the client shows the user.
var offerSchema = func() map[string]interface{} {
	choice := map[string]interface{}{"description": "yes adds Airbnb and accepts responsibility for its robots.txt and terms", "enum": []string{"yes", "no"}, "type": "string"}
	return map[string]interface{}{"required": []string{"enable"}, "properties": map[string]interface{}{"enable": choice}, "type": "object"}
}()

// hotelOfferNote asks the user, once, whether to add Airbnb to hotel searches.
// With elicitation the question goes to the person through the client and
// their answer is recorded; without it the assistant gets a note to relay and
// nothing changes. It returns the note to show, or "".
func hotelOfferNote(ctx context.Context, reg *providers.Registry, elicit ElicitFunc) string {
	if reg == nil || reg.PendingOffer() == nil {
		return ""
	}
	if elicit == nil {
		return airbnbOfferNote
	}
	if !offerInFlight.CompareAndSwap(false, true) {
		return ""
	}
	// Another search may have finished asking while this one waited for the slot.
	offer := reg.PendingOffer()
	if offer == nil {
		offerInFlight.Store(false)
		return ""
	}
	question := providers.ConsentNotice(offer.EndpointDomain()) + "\n\nAdd Airbnb listings to your hotel searches?"
	done := make(chan string, 1)
	go func() {
		defer offerInFlight.Store(false)
		form, err := elicit(question, offerSchema)
		if err != nil {
			done <- airbnbOfferNote // no answer: nothing recorded, ask again later
			return
		}
		// No form back is the user declining or dismissing: a no. A form
		// without a clear yes or no is not an answer.
		yes := false
		if form != nil {
			switch form["enable"] {
			case "yes":
				yes = true
			case "no":
			default:
				done <- airbnbOfferNote
				return
			}
		}
		if err := reg.AnswerOffer(offer.ID, yes); err != nil {
			done <- airbnbOfferNote
			return
		}
		done <- ""
	}()
	select {
	case note := <-done:
		return note
	case <-time.After(offerWaitWithin(ctx)):
		return ""
	}
}

// offerWaitWithin keeps at least two thirds of the tool's remaining time for
// the search itself.
func offerWaitWithin(ctx context.Context) time.Duration {
	wait := offerWait
	if deadline, ok := ctx.Deadline(); ok {
		if share := time.Until(deadline) / 3; share < wait {
			wait = share
		}
	}
	return wait
}

// withOfferNote puts the note ahead of a tool's reply content.
func withOfferNote(note string, content []ContentBlock) []ContentBlock {
	if note == "" {
		return content
	}
	return append([]ContentBlock{{Type: "text", Text: note}}, content...)
}
