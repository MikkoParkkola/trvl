package optimizer

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/hacks"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// OptimizeInput configures a trip optimization search.
type OptimizeInput struct {
	Origin      string // primary origin IATA (e.g., "HEL")
	Destination string // primary destination IATA or city (e.g., "BCN")
	DepartDate  string // target departure (YYYY-MM-DD)
	ReturnDate  string // target return (YYYY-MM-DD), empty = one-way
	FlexDays    int    // date flexibility +/-N days (default 3)
	Guests      int    // passengers (default 1)
	Currency    string // display currency
	MaxResults  int    // top N results to return (default 5)
	MaxAPICalls int    // API call budget (default 15)

	// User context (from preferences).
	FFStatuses     []FFStatus // frequent flyer statuses
	NeedCheckedBag bool
	CarryOnOnly    bool
	HomeAirports   []string // user's home airports
}

// FFStatus represents a frequent flyer programme membership.
type FFStatus struct {
	Alliance string
	Tier     string
}

// BookingOption is a ranked booking strategy with all-in cost breakdown.
type BookingOption struct {
	Rank              int      `json:"rank"`
	Strategy          string   `json:"strategy"`
	Legs              []Leg    `json:"legs"`
	BaseCost          float64  `json:"base_cost"`
	BagCost           float64  `json:"bag_cost"`
	FFSavings         float64  `json:"ff_savings"`
	TransferCost      float64  `json:"transfer_cost"`
	AllInCost         float64  `json:"all_in_cost"`
	Currency          string   `json:"currency"`
	SavingsVsBaseline float64  `json:"savings_vs_baseline"`
	HacksApplied      []string `json:"hacks_applied"`
}

// Leg is a single transport segment in a booking option.
type Leg struct {
	Type     string  `json:"type"`
	From     string  `json:"from"`
	To       string  `json:"to"`
	Date     string  `json:"date"`
	Price    float64 `json:"price"`
	Currency string  `json:"currency"`
	Airline  string  `json:"airline,omitempty"`
	Duration int     `json:"duration_min,omitempty"`
	Notes    string  `json:"notes,omitempty"`
}

// OptimizeResult is the output of the optimization engine.
type OptimizeResult struct {
	Success  bool            `json:"success"`
	Options  []BookingOption `json:"options"`
	Baseline *BookingOption  `json:"baseline,omitempty"`
	Error    string          `json:"error,omitempty"`
	// Note reports a flex-date range that failed or was not fully searched.
	Note string `json:"note,omitempty"`
}

// candidate is an internal search candidate generated during the EXPAND phase.
type candidate struct {
	origin       string
	dest         string
	departDate   string
	returnDate   string
	strategy     string
	hackTypes    []string
	transferCost float64 // ground, in all; euros for one traveller until priced
	transferTime int     // minutes

	// ground is transferCost by where it is paid, in euros for one traveller:
	// before the outbound, after it, before the return and after it.
	ground [4]float64

	// backFrom and backTo are the return's airports when it is not the outbound
	// reversed.
	backFrom, backTo string

	// window holds the wide search's fares for this trip; fromWindow marks a trip
	// no other search looked at.
	window     []models.FlightResult
	fromWindow bool

	// via, when set, is the airport where the traveller gets off: only flights
	// that stop there before their last leg are priced.
	via string

	// prePriced marks candidates whose cost is known without a flight search
	// (e.g. rail corridors, ferry cabins). These skip the SEARCH phase.
	prePriced bool

	// Populated during SEARCH phase.
	searched bool
	failure  string // why the search gave no fares, when it said so
	flights  []models.FlightResult
	currency string

	// Populated during PRICE phase.
	baseCost  float64
	bagCost   float64
	ffSavings float64
	allInCost float64
	// unknownBagFee is the most the bags could add when the airline's bag rules
	// are not known. It is not in allInCost; the ranking counts it.
	unknownBagFee float64
}

// defaults fills zero-value fields with sensible defaults.
func (in *OptimizeInput) defaults() {
	if in.Guests <= 0 {
		in.Guests = 1
	}
	if in.FlexDays < 0 {
		in.FlexDays = 0
	}
	if in.FlexDays == 0 {
		in.FlexDays = 3
	}
	if in.MaxResults <= 0 {
		in.MaxResults = 5
	}
	if in.MaxAPICalls <= 0 {
		in.MaxAPICalls = 15
	}
	if in.Currency == "" {
		in.Currency = "EUR"
	}
}

// Optimize runs the 4-phase trip optimization engine.
// It expands candidates from pricing primitives, searches them in parallel,
// applies all-in cost adjustments, and ranks the results.
func Optimize(ctx context.Context, input OptimizeInput) (*OptimizeResult, error) {
	if err := validateInput(input); err != nil {
		return &OptimizeResult{Error: err.Error()}, err
	}

	input.defaults()

	// Every candidate asks every flight source, some of which take one search
	// at a time.
	ctx, cancel := context.WithTimeout(ctx, 55*time.Second)
	defer cancel()

	// Phase 1: EXPAND candidates.
	candidates := expandCandidates(input)

	// Phase 2: SEARCH candidates with budget.
	client := flights.DefaultClient()
	candidates, note := searchCandidates(ctx, candidates, client, input)

	// Phase 3: PRICE candidates.
	for _, c := range candidates {
		if c.searched {
			priceCandidate(ctx, c, input)
		}
	}
	candidates = bestPerRoute(candidates)

	// Phase 4: RANK by all-in cost.
	result := rankCandidates(candidates, input)
	if result != nil {
		result.Note = note
	}
	return result, nil
}

func validateInput(in OptimizeInput) error {
	if in.Origin == "" {
		return fmt.Errorf("origin is required")
	}
	if in.Destination == "" {
		return fmt.Errorf("destination is required")
	}
	if in.DepartDate == "" {
		return fmt.Errorf("departure date is required")
	}
	if _, err := models.ParseDate(in.DepartDate); err != nil {
		return fmt.Errorf("invalid departure date: %s", in.DepartDate)
	}
	if in.ReturnDate != "" {
		if _, err := models.ParseDate(in.ReturnDate); err != nil {
			return fmt.Errorf("invalid return date: %s", in.ReturnDate)
		}
	}
	if strings.EqualFold(in.Origin, in.Destination) {
		return fmt.Errorf("origin and destination must differ")
	}
	return nil
}

// expandCandidates generates all candidate search parameters from applicable
// pricing primitives.
func expandCandidates(input OptimizeInput) []*candidate {
	origin := strings.ToUpper(input.Origin)
	dest := strings.ToUpper(input.Destination)

	var candidates []*candidate
	ways := 1.0 // the train and ferry tables hold one-way prices
	if input.ReturnDate != "" {
		ways = 2
	}

	// 1. Baseline: direct search with given parameters.
	candidates = append(candidates, &candidate{
		origin:     origin,
		dest:       dest,
		departDate: input.DepartDate,
		returnDate: input.ReturnDate,
		strategy:   baselineStrategy,
	})

	// 2. Alternative origins (positioning).
	for _, alt := range hacks.NearbyAirports(origin) {
		if alt.IATA == dest {
			continue
		}
		candidates = append(candidates, &candidate{
			origin:       alt.IATA,
			dest:         dest,
			departDate:   input.DepartDate,
			returnDate:   input.ReturnDate,
			strategy:     fmt.Sprintf("Fly from %s (%s via %s)", alt.City, alt.IATA, alt.Mode),
			hackTypes:    []string{alt.HackType},
			transferCost: alt.Cost,
			transferTime: alt.Minutes,
		})
	}

	// 3. Alternative destinations.
	for _, alt := range hacks.DestinationAlternatives(dest) {
		if alt.IATA == origin {
			continue
		}
		candidates = append(candidates, &candidate{
			origin:       origin,
			dest:         alt.IATA,
			departDate:   input.DepartDate,
			returnDate:   input.ReturnDate,
			strategy:     fmt.Sprintf("Fly to %s (%s) + %s to %s", alt.City, alt.IATA, alt.Mode, dest),
			hackTypes:    []string{"destination_airport"},
			transferCost: alt.Cost,
		})
	}

	// 4. Rail+fly stations (fare zone arbitrage).
	for _, station := range hacks.RailFlyStationsForHub(origin) {
		candidates = append(candidates, &candidate{
			origin:     station.IATA,
			dest:       dest,
			departDate: input.DepartDate,
			returnDate: input.ReturnDate,
			strategy:   fmt.Sprintf("Book via %s (%s fare zone, %s)", station.City, station.FareZone, station.AirlineName),
			hackTypes:  []string{"rail_fly_arbitrage"},
			// Rail segment is free — included in the airline ticket.
			transferCost: 0,
			transferTime: station.TrainMins,
		})
	}

	// 5. Date flexibility: shifted-date candidates, priced in the SEARCH phase.
	if input.FlexDays > 0 {
		for d := -input.FlexDays; d <= input.FlexDays; d++ {
			if d == 0 {
				continue // baseline already covers d=0
			}
			shiftedDepart := shiftDate(input.DepartDate, d)
			shiftedReturn := shiftDate(input.ReturnDate, d)
			if shiftedDepart == "" {
				continue
			}
			if input.ReturnDate != "" && shiftedReturn == "" {
				continue
			}
			candidates = append(candidates, &candidate{
				origin:     origin,
				dest:       dest,
				departDate: shiftedDepart,
				returnDate: shiftedReturn,
				strategy:   fmt.Sprintf("Shift dates by %+d days", d),
				hackTypes:  []string{"date_flex"},
			})
		}
	}

	// 6. Hidden city: search to a beyond-destination via airline hub.
	// When the destination is a major airline hub, flights to cities
	// beyond the hub that connect through it can be cheaper.
	hiddenCityBeyond := map[string][]string{
		"AMS": {"HEL", "RIX", "TLL", "ARN"}, // KLM hub — search to Nordics/Baltics via AMS
		"FRA": {"PRG", "WAW", "BUD", "VIE"}, // Lufthansa hub — search to Central/Eastern Europe via FRA
		"CDG": {"BRU", "GVA", "LIS"},        // Air France hub
		"MUC": {"PRG", "VIE", "BUD"},        // Lufthansa hub
		"IST": {"TBS", "SOF", "OTP"},        // Turkish hub
		"CPH": {"ARN", "HEL", "OSL"},        // SAS hub
		"ZRH": {"MXP", "VIE", "MUC"},        // Swiss hub
	}

	// Skipping the last flight cancels a return, and a checked bag travels on
	// to the last stop, so neither traveller is offered this.
	if beyondCities, ok := hiddenCityBeyond[dest]; ok && input.ReturnDate == "" && !input.NeedCheckedBag {
		for _, beyond := range beyondCities {
			if beyond == origin {
				continue
			}
			candidates = append(candidates, &candidate{
				origin:     origin,
				dest:       beyond,
				departDate: input.DepartDate,
				returnDate: input.ReturnDate,
				strategy:   fmt.Sprintf("Hidden city: book to %s, exit at %s", beyond, dest),
				hackTypes:  []string{"hidden_city"},
				via:        dest,
			})
		}
	}

	// 7. Departure tax: fly from a zero-tax country to avoid aviation tax.
	if taxEUR, _, ok := hacks.DepartureTaxSavings(origin); ok {
		for _, alt := range hacks.ZeroTaxAlternatives(origin) {
			if alt.IATA == dest {
				continue
			}
			// Only worth it when the tax saving exceeds the ground transport cost.
			if taxEUR <= alt.Cost {
				continue
			}
			candidates = append(candidates, &candidate{
				origin:       alt.IATA,
				dest:         dest,
				departDate:   input.DepartDate,
				returnDate:   input.ReturnDate,
				strategy:     fmt.Sprintf("Zero-tax departure from %s (%s) — saves €%.0f/person", alt.City, alt.IATA, taxEUR),
				hackTypes:    []string{"departure_tax", "positioning"},
				transferCost: alt.Cost,
				transferTime: alt.Minutes,
			})
		}
	}

	// 8. Rail competition: competitive rail corridor as ground alternative.
	// Note: rail/ferry fares are indicative prices in euros for one traveller.
	// currency is the one to rank them in: priceCandidate converts them into it.
	if minFare, operators, ok := hacks.CompetitiveRailRoute(origin, dest); ok {
		candidates = append(candidates, &candidate{
			origin:     origin,
			dest:       dest,
			departDate: input.DepartDate,
			returnDate: input.ReturnDate,
			strategy:   fmt.Sprintf("Take train (%s) — fares from €%.0f per person", strings.Join(operators, ", "), minFare),
			hackTypes:  []string{"rail_competition", "ground_alternative"},
			prePriced:  true,
			baseCost:   minFare * ways,
			currency:   input.Currency,
			searched:   true,
		})
	}

	// 9. Ferry cabin: overnight ferry replaces a hotel night. The table does not
	// say whether its price is per person or per cabin, so groups are not offered it.
	if cabinEUR, hotelSavings, operator, ok := hacks.OvernightFerryRoute(origin, dest); ok && input.Guests <= 1 {
		candidates = append(candidates, &candidate{
			origin:     origin,
			dest:       dest,
			departDate: input.DepartDate,
			returnDate: input.ReturnDate,
			strategy:   fmt.Sprintf("Overnight ferry (%s) — saves €%.0f vs hotel", operator, hotelSavings),
			hackTypes:  []string{"ferry_cabin_hotel"},
			prePriced:  true,
			baseCost:   cabinEUR * ways,
			currency:   input.Currency,
			searched:   true,
		})
	}

	// Ground to a nearby airport is paid again on the way back.
	for _, c := range candidates {
		if c.transferCost == 0 {
			continue
		}
		out, back := 0, 3
		if slices.Contains(c.hackTypes, "destination_airport") {
			out, back = 1, 2
		}
		c.ground[out] = c.transferCost
		if c.returnDate != "" {
			c.ground[back] = c.transferCost
			c.transferCost *= 2
		}
	}
	return candidates
}

// shiftDate shifts a YYYY-MM-DD date string by the given number of days.
// Returns "" if the input is empty or unparseable.
func shiftDate(date string, days int) string {
	if date == "" {
		return ""
	}
	t, err := models.ParseDate(date)
	if err != nil {
		return ""
	}
	return t.AddDate(0, 0, days).Format("2006-01-02")
}
