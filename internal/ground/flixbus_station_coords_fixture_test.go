package ground

import "fmt"

// flixbusSyntheticSearch is a hand-written FlixBus search answer with two
// direct buses. r1 runs from station-dep-77 to numeric station 88; r2 from
// station-dep-77 to station-half-9. status is the result status of both.
func flixbusSyntheticSearch(fromCity, toCity, status string) string {
	endpoint := func(when, city, station string) string {
		return fmt.Sprintf(`{"date":%q,"city_id":%q,"station_id":%q}`, when, city, station)
	}
	result := func(price float64, arrivalStation string) string {
		dep := endpoint("2027-06-01T08:00:00+02:00", fromCity, "station-dep-77")
		arr := endpoint("2027-06-01T11:15:00+02:00", toCity, arrivalStation)
		return fmt.Sprintf(`{"status":%q,"departure":%s,"arrival":%s,"duration":{"hours":3,"minutes":15},
			"price":{"total":%v},"available":{"seats":6},
			"legs":[{"means_of_transport":"bus","departure":%s,"arrival":%s}]}`, status, dep, arr, price, dep, arr)
	}
	return fmt.Sprintf(`{"trips":[{"departure_city_id":%q,"arrival_city_id":%q,"results":{"r1":%s,"r2":%s}}]}`,
		fromCity, toCity, result(21.5, "88"), result(30, "station-half-9"))
}
