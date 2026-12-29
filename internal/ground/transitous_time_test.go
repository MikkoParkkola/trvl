package ground

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// stubTransitous answers every request to the service with body.
func stubTransitous(t *testing.T, body string) <-chan *url.URL {
	t.Helper()
	seen := make(chan *url.URL, 1)
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.URL
		_, _ = w.Write([]byte(body))
	}))
	client, limiter := transitousClient, transitousLimiter
	transitousLimiter = rate.NewLimiter(rate.Inf, 1)
	transitousClient = &http.Client{Timeout: 5 * time.Second, Transport: &redirectTransport{target: stub.URL}}
	t.Cleanup(func() {
		stub.Close()
		transitousClient, transitousLimiter = client, limiter
	})
	return seen
}

// The service answers in UTC. Train AVE 03093 leaves Madrid at 09:27, and trvl
// listed it at 08:27 (seen live 2026-12-29).
func TestTransitousTimesAreLocal(t *testing.T) {
	stubTransitous(t, `{"itineraries":[
	 {"duration":9000,"startTime":"2027-01-20T08:20:00Z","endTime":"2027-01-20T10:57:00Z","legs":[
	  {"mode":"HIGHSPEED_RAIL","agencyName":"RENFE OPERADORA","duration":9000,"startTime":"2027-01-20T08:27:00Z","endTime":"2027-01-20T10:57:00Z",
	   "from":{"name":"Madrid-Atocha","tz":"Europe/Madrid"},"to":{"name":"London St Pancras","tz":"Europe/London"}}]},
	 {"duration":9000,"startTime":"2027-01-20T08:20:00Z","endTime":"2027-01-20T10:57:00Z","legs":[
	  {"mode":"BUS","duration":9000,"startTime":"2027-01-20T08:27:00Z","endTime":"2027-01-20T10:57:00Z",
	   "from":{"name":"A"},"to":{"name":"B","tz":"Nowhere/Known"}}]},
	 {"duration":9000,"startTime":"2027-01-20T08:20:00Z","endTime":"2027-01-21T10:57:00Z","legs":[
	  {"mode":"AIRPLANE","duration":9000,"startTime":"2027-01-20T08:27:00Z","endTime":"2027-01-20T10:57:00Z",
	   "from":{"name":"Rome"},"to":{"name":"Cagliari"}}]}]}`)
	routes, err := SearchTransitous(context.Background(), 40.4, -3.7, 51.5, -0.1, "2027-01-20")
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 2 {
		t.Fatalf("got %d routes, want 2: the one by plane is no train or bus", len(routes))
	}
	if got := routes[0].Operators(); got != "RENFE OPERADORA" {
		t.Errorf("operators = %q, want the railway the service names", got)
	}
	for i, want := range [][2]string{
		{"2027-01-20T09:27:00+01:00", "2027-01-20T10:57:00Z"},
		{"2027-01-20T08:27:00Z", "2027-01-20T10:57:00Z"}, // no known zone: as it came
	} {
		r := routes[i]
		if got := [2]string{r.Departure.Time, r.Arrival.Time}; got != want {
			t.Errorf("route %d: %v, want %v", i, got, want)
		}
		if got := [2]string{r.Legs[0].Departure.Time, r.Legs[0].Arrival.Time}; got != want {
			t.Errorf("route %d leg: %v, want %v", i, got, want)
		}
		if r.Duration != 150 {
			t.Errorf("route %d: %d minutes, want 150", i, r.Duration)
		}
	}
}

func TestLocalTimeSummerAndHalfHours(t *testing.T) {
	for zone, want := range map[string]string{
		"Europe/Madrid": "2027-07-20T10:27:00+02:00",
		"Asia/Kolkata":  "2027-07-20T13:57:00+05:30",
	} {
		if got := localTime("2027-07-20T08:27:00Z", zone); got != want {
			t.Errorf("%s: %s, want %s", zone, got, want)
		}
	}
}

func TestTransitousStart(t *testing.T) {
	now := time.Date(2027, 1, 20, 15, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, date string
		lon        float64
		want       string
	}{
		{"London", "2027-02-01", -0.1, "2027-02-01T07:00:00Z"},
		{"New York", "2027-02-01", -74, "2027-02-01T12:00:00Z"},
		{"Tokyo", "2027-02-01", 139.7, "2027-01-31T22:00:00Z"},
		{"London today", "2027-01-20", -0.1, "2027-01-20T15:00:00Z"},
		{"New York today", "2027-01-20", -74, "2027-01-20T15:00:00Z"},
		{"Tokyo tomorrow, already the 21st there", "2027-01-21", 139.7, "2027-01-20T22:00:00Z"},
		{"a day gone by", "2027-01-10", -0.1, "2027-01-10T07:00:00Z"},
		{"a given time", "2027-01-20T14:30:00+01:00", 2, "2027-01-20T14:30:00+01:00"},
	} {
		if got := transitousStart(tc.date, tc.lon, now); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestAirportStation(t *testing.T) {
	fco, _ := models.LookupAirport("FCO")
	rail := []string{"BUS", "REGIONAL_RAIL"}
	at := func(name string, km float64, modes []string) transitousMapStop {
		return transitousMapStop{Name: name, Lat: fco.Latitude + km/111, Lon: fco.Longitude, Tz: "Europe/Rome", Modes: modes}
	}
	for _, tc := range []struct {
		name  string
		stops []transitousMapStop
		want  string
	}{
		{"named after the airport beats nearer", []transitousMapStop{at("Parco Leonardo", 0.5, rail), at("FIUMICINO AEROPORTO", 1.2, rail)}, "FIUMICINO AEROPORTO"},
		{"nearest of two", []transitousMapStop{at("Aeroporto T2", 2, rail), at("Aeroporto T1", 1.2, rail)}, "Aeroporto T1"},
		{"a far one with another name is not it", []transitousMapStop{at("Parco", 1.5, rail), at("Bus Terminal", 2, rail)}, ""},
		{"a close one with another name", []transitousMapStop{at("Parco", 0.5, rail)}, "Parco"},
		{"a bus stop is no station", []transitousMapStop{at("Aeroporto T3", 0.1, []string{"BUS"})}, ""},
	} {
		got, err := pickAirportStation(fco, tc.stops)
		if err != nil || got.Station != tc.want || got.Zone.String() != "Europe/Rome" {
			t.Errorf("%s: %+v, %v; want %q in Rome's zone", tc.name, got, err, tc.want)
		}
	}
	if _, err := pickAirportStation(fco, nil); err == nil {
		t.Error("no stops at all: want an error")
	}

	seen := stubTransitous(t, `[{"name":"FIUMICINO AEROPORTO","lat":41.7934,"lon":12.2519,"tz":"Europe/Rome","modes":["REGIONAL_RAIL"]}]`)
	got, err := AirportStation(context.Background(), fco)
	if err != nil || got.Station != "FIUMICINO AEROPORTO" || got.Lat != 41.7934 {
		t.Errorf("AirportStation = %+v, %v", got, err)
	}
	if u := <-seen; u.Path != "/api/v1/map/stops" || u.Query().Get("min") == "" || u.Query().Get("max") == "" {
		t.Errorf("asked %s", u)
	}
}
