package ground

import "fmt"

// flixbusSyntheticSearch is a hand-written FlixBus search answer with one
// direct bus: station station-dep-77 to numeric station 88.
func flixbusSyntheticSearch(fromCity, toCity string) string {
	endpoint := func(when, city, station string) string {
		return fmt.Sprintf(`{"date":%q,"city_id":%q,"station_id":%q}`, when, city, station)
	}
	dep := endpoint("2027-06-01T08:00:00+02:00", fromCity, "station-dep-77")
	arr := endpoint("2027-06-01T11:15:00+02:00", toCity, "88")
	return fmt.Sprintf(`{"trips":[{"departure_city_id":%q,"arrival_city_id":%q,"results":{"r1":{
		"status":"available","departure":%s,"arrival":%s,"duration":{"hours":3,"minutes":15},
		"price":{"total":21.5},"available":{"seats":6},
		"legs":[{"means_of_transport":"bus","departure":%s,"arrival":%s}]}}}]}`,
		fromCity, toCity, dep, arr, dep, arr)
}
