// Package lounges says which airport lounges Priority Pass lists, read from its
// public pages. Airline and card-company lounges are not covered: a lounge is
// named only when a page that lists it was read.
package lounges

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// PriorityPass is the one programme whose lounges trvl can read.
const PriorityPass = "Priority Pass"

// NotCovered is what every lounge answer has to say about its limits.
const NotCovered = "Priority Pass lounges only: airline and card-company lounges are not covered. Guests, fees and entry rules are on the linked page."

// Lounge represents a single airport lounge.
type Lounge struct {
	// Name is the lounge name, e.g. "Plaza Premium Lounge".
	Name string `json:"name"`
	// Airport is the IATA code of the airport where the lounge is located.
	Airport string `json:"airport"`
	// Terminal is the terminal as the page names it, e.g. "Terminal 2".
	Terminal string `json:"terminal,omitempty"`
	// Cards names the programmes that list the lounge.
	Cards []string `json:"cards,omitempty"`
	// OpenHours is a readable opening time, e.g. "05:00-09:00 and 13:00-18:00".
	OpenHours string `json:"open_hours,omitempty"`
	// AccessibleWith holds the user's own cards whose programme lists the
	// lounge. The programme can still refuse entry, for example when it is full.
	AccessibleWith []string `json:"accessible_with,omitempty"`
}

// SearchResult is the top-level response for a lounge search.
type SearchResult struct {
	Success bool     `json:"success"`
	Airport string   `json:"airport"`
	Count   int      `json:"count"`
	Lounges []Lounge `json:"lounges"`
	// OtherPlaces counts restaurants, spas and rest pods on the same page.
	OtherPlaces int       `json:"other_places,omitempty"`
	Source      string    `json:"source,omitempty"` // the page that was read
	ReadAt      time.Time `json:"read_at,omitzero"`
	Note        string    `json:"note,omitempty"`
}

var priorityPass = newDirectory(priorityPassSite)

// SearchLounges reads the lounges Priority Pass lists at an airport (IATA
// code). It returns an error, never an older list, when a page cannot be read.
func SearchLounges(ctx context.Context, airport string) (*SearchResult, error) {
	airport = strings.ToUpper(strings.TrimSpace(airport))
	if !iataCode.MatchString(airport) {
		return nil, fmt.Errorf("airport must be a 3-letter IATA code, got %q", airport)
	}
	result, err := priorityPass.search(ctx, airport)
	if err != nil {
		return nil, err
	}
	result.Note = NotCovered
	return result, nil
}

// HasLounge reports whether Priority Pass lists a lounge at an airport. An
// error means that nobody knows, which is not a no.
func HasLounge(ctx context.Context, airport string) (bool, error) {
	result, err := SearchLounges(ctx, airport)
	return err == nil && result.Count > 0, err
}

// IsPriorityPass reports whether a card a user saved is a Priority Pass.
func IsPriorityPass(card string) bool {
	name := strings.ToLower(strings.Join(strings.Fields(card), ""))
	return name == "pp" || name == "prioritypass"
}

// AnnotateAccess marks the lounges that the user's own cards are listed for.
func AnnotateAccess(result *SearchResult, userCards []string) {
	if result == nil {
		return
	}
	i := slices.IndexFunc(userCards, IsPriorityPass)
	if i < 0 {
		return
	}
	for n := range result.Lounges {
		result.Lounges[n].AccessibleWith = []string{userCards[i]}
	}
}
