package ground

import (
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// SNCF Connect has no route trvl can reach (#884, checked live 2026-12-04):
// the calendar API and the three BFF search paths trvl called answer 404 even
// from inside a browser that passed DataDome, and the one live search
// endpoint (POST /bff/api/v1/itineraries) refuses headless Chrome and plain
// HTTP with a DataDome block. Ground search therefore never queries SNCF; it
// reports a disabled/blocked row for French pairs instead. The station table
// stays as the route gate for that row and for a future client.

const sncfBlockedHint = "SNCF Connect's search sits behind DataDome bot protection, which refuses automated clients; " +
	"French trains still come from Trainline, Deutsche Bahn and Transitous"

// sncfBlockedStatus is the status row ground search reports for SNCF on a
// French pair: not attempted, so no Error and no circuit-breaker entry.
func sncfBlockedStatus() models.ProviderStatus {
	return models.ProviderStatus{
		ID:      "sncf",
		Name:    "sncf",
		Status:  models.StatusDisabled,
		Reason:  models.ReasonBlocked,
		FixHint: sncfBlockedHint,
	}
}

// SNCFStation holds metadata for an SNCF station.
type SNCFStation struct {
	Code    string // 5-letter SNCF code (e.g. FRPLY)
	Name    string
	City    string
	Country string
}

// sncfStations maps lowercase city name to station info.
// Station codes are 5-letter codes used by the SNCF internal API.
var sncfStations = map[string]SNCFStation{
	// Paris stations
	"paris":              {Code: "FRPAR", Name: "Paris (toutes gares)", City: "Paris", Country: "FR"},
	"paris gare de lyon": {Code: "FRPLY", Name: "Paris Gare de Lyon", City: "Paris", Country: "FR"},
	"paris nord":         {Code: "FRPNO", Name: "Paris Gare du Nord", City: "Paris", Country: "FR"},
	"paris montparnasse": {Code: "FRPMO", Name: "Paris Montparnasse", City: "Paris", Country: "FR"},
	"paris est":          {Code: "FRPST", Name: "Paris Gare de l'Est", City: "Paris", Country: "FR"},
	// Major French cities
	"lyon":        {Code: "FRLYS", Name: "Lyon Part-Dieu", City: "Lyon", Country: "FR"},
	"marseille":   {Code: "FRMRS", Name: "Marseille Saint-Charles", City: "Marseille", Country: "FR"},
	"bordeaux":    {Code: "FRBOJ", Name: "Bordeaux Saint-Jean", City: "Bordeaux", Country: "FR"},
	"toulouse":    {Code: "FRTLS", Name: "Toulouse Matabiau", City: "Toulouse", Country: "FR"},
	"nice":        {Code: "FRNIC", Name: "Nice Ville", City: "Nice", Country: "FR"},
	"strasbourg":  {Code: "FRSBG", Name: "Strasbourg", City: "Strasbourg", Country: "FR"},
	"lille":       {Code: "FRLIL", Name: "Lille Flandres", City: "Lille", Country: "FR"},
	"nantes":      {Code: "FRNTE", Name: "Nantes", City: "Nantes", Country: "FR"},
	"montpellier": {Code: "FRMPL", Name: "Montpellier Saint-Roch", City: "Montpellier", Country: "FR"},
	"rennes":      {Code: "FRRNS", Name: "Rennes", City: "Rennes", Country: "FR"},
	"avignon":     {Code: "FRAVT", Name: "Avignon TGV", City: "Avignon", Country: "FR"},
	"dijon":       {Code: "FRDIJ", Name: "Dijon Ville", City: "Dijon", Country: "FR"},
	// Connecting international cities served by SNCF/TGV
	"brussels":  {Code: "BEBMI", Name: "Bruxelles-Midi", City: "Brussels", Country: "BE"},
	"geneva":    {Code: "CHGVA", Name: "Genève", City: "Geneva", Country: "CH"},
	"zurich":    {Code: "CHZRH", Name: "Zürich HB", City: "Zurich", Country: "CH"},
	"barcelona": {Code: "ESBCN", Name: "Barcelona Sants", City: "Barcelona", Country: "ES"},
	"turin":     {Code: "ITTOI", Name: "Torino Porta Susa", City: "Turin", Country: "IT"},
	"milan":     {Code: "ITMIL", Name: "Milano Centrale", City: "Milan", Country: "IT"},
	"frankfurt": {Code: "DEFRA", Name: "Frankfurt (Main) Hbf", City: "Frankfurt", Country: "DE"},
	"london":    {Code: "GBSPX", Name: "London St Pancras", City: "London", Country: "GB"},
}

// LookupSNCFStation resolves a city name to an SNCF station (case-insensitive).
func LookupSNCFStation(city string) (SNCFStation, bool) {
	s, ok := sncfStations[strings.ToLower(strings.TrimSpace(city))]
	return s, ok
}

// HasSNCFRoute returns true if both cities have SNCF stations AND at least one is French.
func HasSNCFRoute(from, to string) bool {
	fromStation, fromOK := LookupSNCFStation(from)
	toStation, toOK := LookupSNCFStation(to)
	if !fromOK || !toOK {
		return false
	}
	return fromStation.Country == "FR" || toStation.Country == "FR"
}
