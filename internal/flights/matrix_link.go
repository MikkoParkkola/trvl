package flights

import (
	"encoding/base64"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/preferences"
)

// The ITA Matrix link (MIK-11550). trvl only BUILDS an address for the user to
// open in their own browser; it never contacts Matrix. The address format
// follows github.com/ak2k/flight-cli (MIT, Copyright (c) 2026 Adam Kirby),
// whose fixtures were captured from Matrix's own page. This encoder is trvl's
// own and copies none of that code.

// MatrixNote is the sentence that goes with the link, as response data.
const MatrixNote = "Same search on ITA Matrix (opens in your browser; trvl sends nothing to it). " +
	"Matrix shows published fares, and some of them cannot be booked there."

var matrixAirportCode = regexp.MustCompile(`^[A-Z]{3}$`)

// The parts of the address, in the order Matrix's own page writes them. Field
// order is part of the proven link, so these are structs, not maps.
type matrixSearch struct {
	Type    string          `json:"type"`
	Slices  []matrixSlice   `json:"slices"`
	Options matrixOptions   `json:"options"`
	Pax     matrixPassenger `json:"pax"`
}

type matrixSlice struct {
	Origin []string    `json:"origin"`
	Dest   []string    `json:"dest"`
	Dates  matrixDates `json:"dates"`
}

type matrixDates struct {
	SearchDateType              string   `json:"searchDateType"`
	DepartureDate               string   `json:"departureDate"`
	DepartureDateType           string   `json:"departureDateType"`
	DepartureDateModifier       string   `json:"departureDateModifier"`
	DepartureDatePreferredTimes []string `json:"departureDatePreferredTimes"`
	ReturnDate                  string   `json:"returnDate"`
	ReturnDateType              string   `json:"returnDateType"`
	ReturnDateModifier          string   `json:"returnDateModifier"`
	ReturnDatePreferredTimes    []string `json:"returnDatePreferredTimes"`
}

type matrixOptions struct {
	Cabin               string `json:"cabin"`
	Stops               string `json:"stops"`
	ExtraStops          string `json:"extraStops"`
	AllowAirportChanges string `json:"allowAirportChanges"`
	ShowOnlyAvailable   string `json:"showOnlyAvailable"`
}

type matrixPassenger struct {
	Adults string `json:"adults"`
}

// MatrixSearchURL returns the ITA Matrix address of a search, or "" with the
// names of the settings that stop it. Carried: fixed dates, one way
// or return, economy or business, all stops or none, adults, airport lists.
// Two addresses, which between them use all of these, were tried in a browser;
// the other combinations were not. Every other setting suppresses the link, so it never
// opens a different search than the one the user made. A test requires a
// decision (read here, or ignored with a reason) for every SearchOptions field.
func MatrixSearchURL(origins, dests []string, date string, opts SearchOptions) (link string, notCarried []string) {
	notCode := func(s string) bool { return !matrixAirportCode.MatchString(s) }
	if len(origins) == 0 || len(dests) == 0 || slices.ContainsFunc(origins, notCode) || slices.ContainsFunc(dests, notCode) {
		notCarried = append(notCarried, "airport")
	}
	if !matrixDate(date) || (opts.ReturnDate != "" && !matrixDate(opts.ReturnDate)) {
		notCarried = append(notCarried, "date")
	}
	cabin := "COACH"
	switch opts.CabinClass {
	case 0, models.Economy:
	case models.Business:
		cabin = "BUSINESS"
	case models.PremiumEconomy:
		notCarried = append(notCarried, "premium economy")
	case models.First:
		notCarried = append(notCarried, "first cabin")
	default:
		notCarried = append(notCarried, "cabin")
	}
	stops, extraStops := "-1", "1"
	switch opts.MaxStops {
	case models.AnyStops:
	case models.NonStop:
		stops, extraStops = "0", "-1"
	case models.OneStop:
		notCarried = append(notCarried, "one stop")
	default:
		notCarried = append(notCarried, "stops")
	}
	for _, c := range []struct {
		set  bool
		name string
	}{
		{len(opts.Airlines) > 0, "airlines"},
		{len(opts.Alliances) > 0, "alliances"},
		{len(opts.LayoverAt) > 0 || opts.MinLayover > 0, "layover filter"},
		{opts.DepartureFlexDays != 0, "flexible departure"},
		{opts.ReturnFlexDays != 0, "flexible return"},
		{opts.Currency != "", "currency"},
		{opts.MaxPrice != 0, "price limit"},
		{opts.MaxDuration != 0, "duration limit"},
		{opts.CarryOnBags != 0, "carry-on bags"},
		{opts.CheckedBags != 0, "checked bags"},
		{opts.RequireCheckedBag, "free checked bag"},
		{opts.ExcludeBasic, "exclude basic economy"},
		{opts.DepartAfter != "", "earliest departure"},
		{opts.DepartBefore != "", "latest departure"},
		{opts.Arrive != TimeWindow{}, "landing time"},
		{opts.ReturnDepart != TimeWindow{}, "return departure"},
		{opts.ReturnArrive != TimeWindow{}, "return landing"},
		{opts.LessEmissions, "less emissions"},
	} {
		if c.set {
			notCarried = append(notCarried, c.name)
		}
	}
	if len(notCarried) > 0 {
		return "", notCarried
	}

	kind := "round-trip"
	if opts.ReturnDate == "" {
		kind = "one-way"
	}
	payload, err := json.Marshal(matrixSearch{
		Type: kind,
		Slices: []matrixSlice{{
			Origin: origins,
			Dest:   dests,
			Dates: matrixDates{
				SearchDateType: "specific",
				DepartureDate:  date, DepartureDateType: "depart", DepartureDateModifier: "0",
				DepartureDatePreferredTimes: []string{},
				ReturnDate:                  opts.ReturnDate, ReturnDateType: "depart", ReturnDateModifier: "0",
				ReturnDatePreferredTimes: []string{},
			},
		}},
		Options: matrixOptions{Cabin: cabin, Stops: stops, ExtraStops: extraStops, AllowAirportChanges: "true", ShowOnlyAvailable: "true"},
		Pax:     matrixPassenger{Adults: strconv.Itoa(max(opts.Adults, 1))},
	})
	if err != nil {
		return "", []string{"address"}
	}
	// Matrix's own address leaves "/" as it is and escapes "+" and "=".
	query := strings.NewReplacer("+", "%2B", "=", "%3D").Replace(base64.StdEncoding.EncodeToString(payload))
	return "https://matrix.itasoftware.com/flights?search=" + query, nil
}

func matrixDate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// SavedLimitNames names the saved preferences that ApplySharedFlightPolicy
// applies to this search's fares and that Matrix cannot carry: the flight
// budget (unless an explicit price limit replaced it) and the time-of-day
// window. A search under either is not "the same search" on Matrix.
func SavedLimitNames(prefs *preferences.Preferences, explicitMaxPrice bool) []string {
	if prefs == nil {
		return nil
	}
	var names []string
	if prefs.BudgetFlightMax > 0 && !explicitMaxPrice {
		names = append(names, "saved flight budget")
	}
	if prefs.FlightTimeEarliest != "" || prefs.FlightTimeLatest != "" {
		names = append(names, "saved time window")
	}
	return names
}

// AttachMatrixLink sets the ITA Matrix link and its sentence on a search
// result when the search is the proven case. It is built from the final
// request alone and leaves everything else in the result as it is. otherLimits
// names limits the caller applies to the result that Matrix cannot carry (the
// MCP layover filters, the saved preferences): any of them suppresses the link.
func AttachMatrixLink(result *models.FlightSearchResult, origins, dests []string, date string, opts SearchOptions, otherLimits []string) {
	if result == nil || len(otherLimits) > 0 {
		return
	}
	if link, _ := MatrixSearchURL(origins, dests, date, opts); link != "" {
		result.MatrixURL, result.MatrixNote = link, MatrixNote
	}
}
