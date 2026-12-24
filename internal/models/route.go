package models

// RouteLeg is one segment of a multi-modal itinerary.
type RouteLeg struct {
	Mode      string  `json:"mode"`      // "flight", "train", "bus", "ferry"
	Provider  string  `json:"provider"`  // "google_flights", "flixbus", "db", "tallink", etc.
	From      string  `json:"from"`      // City name
	To        string  `json:"to"`        // City name
	FromCode  string  `json:"from_code"` // IATA code for flights, station code for others
	ToCode    string  `json:"to_code"`   // IATA code for flights, station code for others
	Departure string  `json:"departure"` // ISO 8601 datetime
	Arrival   string  `json:"arrival"`   // ISO 8601 datetime
	Duration  int     `json:"duration"`  // minutes
	Price     float64 `json:"price"`
	Currency  string  `json:"currency"`
	Transfers int     `json:"transfers"` // internal transfers within this leg
	// TransfersUnknown: the provider sent no change data, so Transfers is
	// not known (see GroundRoute.TransfersUnknown).
	TransfersUnknown bool   `json:"transfers_unknown,omitempty"`
	BookingURL       string `json:"booking_url,omitempty"`
	// BookingURLKind says what BookingURL opens; absent without a link.
	BookingURLKind BookingURLKind `json:"booking_url_kind,omitempty"`
}

// RouteItinerary is a complete multi-modal journey from origin to destination.
type RouteItinerary struct {
	Legs       []RouteLeg `json:"legs"`
	TotalPrice float64    `json:"total_price"`
	// PriceProvenance is "unavailable" when any leg has no fare (a
	// timetable-only result), no currency, or a currency the other legs do
	// not share; TotalPrice is then 0 and Currency empty, never a partial sum.
	PriceProvenance PriceProvenance `json:"price_provenance,omitempty"`
	Currency        string          `json:"currency"`
	TotalDuration   int             `json:"total_duration"` // minutes including connection times
	Transfers       int             `json:"transfers"`      // mode changes at hubs plus changes within legs
	// TransfersUnknown: some leg's change count is not known, so Transfers
	// is a lower bound.
	TransfersUnknown bool   `json:"transfers_unknown,omitempty"`
	DepartTime       string `json:"depart_time"` // first leg departure
	ArriveTime       string `json:"arrive_time"` // last leg arrival
}

// RouteSearchResult is the top-level response from a multi-modal route search.
type RouteSearchResult struct {
	Success     bool             `json:"success"`
	Origin      string           `json:"origin"`
	Destination string           `json:"destination"`
	Date        string           `json:"date"`
	Count       int              `json:"count"`
	Itineraries []RouteItinerary `json:"itineraries"`
	Error       string           `json:"error,omitempty"`
	// ProviderStatuses holds the outcome of every flight and ground provider
	// the route's leg searches queried, worst outcome per provider, so an
	// empty or short result says which sources failed.
	ProviderStatuses []ProviderStatus `json:"provider_statuses,omitempty"`
	Completeness     Completeness     `json:"completeness,omitempty"`
	// Notes are stated limitations of the whole answer, shown with it.
	Notes []string `json:"notes,omitempty"`
}
