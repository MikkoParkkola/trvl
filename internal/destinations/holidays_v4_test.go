package destinations

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// INVENTED fixture in the documented version 4 shape (fields date, name, countryCode, nationalHoliday,
// subdivisionCodes, holidayTypes). It is not a recorded answer.
const holidaysV4Fixture = `[
 {"date":"2027-05-17","name":"Constitution Day","countryCode":"NO","nationalHoliday":true,"subdivisionCodes":null,"holidayTypes":["Public"]},
 {"date":"2027-05-27","name":"Ascension Day","countryCode":"NO","nationalHoliday":true,"subdivisionCodes":["NO-03"],"holidayTypes":["Bank","Public"]}
]`

func resetHolidayCache() {
	holidayCache.Lock()
	holidayCache.entries = make(map[string]holidayCacheEntry)
	holidayCache.Unlock()
}

// holidayServer answers every request with body and reports the request paths it saw.
func holidayServer(t *testing.T, body string) (url string, paths chan string) {
	t.Helper()
	paths = make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case paths <- r.URL.Path:
		default:
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	prev := setTestNagerDateURL(srv.URL)
	t.Cleanup(func() { setTestNagerDateURL(prev) })
	resetHolidayCache()
	return srv.URL, paths
}

// The service's address is version 4 of the holiday API, which replaces version 3 after 2027-01-31.
func TestHolidayServiceIsVersion4(t *testing.T) {
	if nagerDateURL != "https://nagerholidays.com/api/v4/Holidays" {
		t.Fatalf("holiday base address = %q, want the version 4 address", nagerDateURL)
	}
}

// Version 4 puts the country before the year in the path.
func TestFetchHolidaysAsksForCountryThenYear(t *testing.T) {
	_, paths := holidayServer(t, holidaysV4Fixture)
	if _, err := FetchHolidays(context.Background(), "NO", 2027, "", ""); err != nil {
		t.Fatal(err)
	}
	if got := <-paths; got != "/NO/2027" {
		t.Fatalf("request path = %q, want /NO/2027", got)
	}
}

// The type comes from holidayTypes (the first entry); the old types field is not read.
func TestFetchHolidaysTypeComesFromHolidayTypes(t *testing.T) {
	holidayServer(t, holidaysV4Fixture)
	got, err := FetchHolidays(context.Background(), "NO", 2027, "", "")
	if err != nil || len(got) != 2 {
		t.Fatalf("FetchHolidays = %+v, %v", got, err)
	}
	if got[0].Type != "Public" || got[1].Type != "Bank" {
		t.Fatalf("types = %q and %q, want Public and Bank", got[0].Type, got[1].Type)
	}
	if got[0].Name != "Constitution Day" || got[0].Date != "2027-05-17" {
		t.Fatalf("first holiday = %+v", got[0])
	}
}

// An entry with no holidayTypes keeps the default type, as before.
func TestFetchHolidaysWithoutTypesDefaultsToPublic(t *testing.T) {
	holidayServer(t, `[{"date":"2027-06-01","name":"Day","countryCode":"NO","nationalHoliday":true}]`)
	got, err := FetchHolidays(context.Background(), "NO", 2027, "", "")
	if err != nil || len(got) != 1 || !strings.EqualFold(got[0].Type, "public") {
		t.Fatalf("FetchHolidays = %+v, %v", got, err)
	}
}
