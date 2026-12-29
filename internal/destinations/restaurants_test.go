package destinations

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// fakeMap stands in for the map database: near answers questions about the
// first kilometre, wide the ones about five.
type fakeMap struct {
	near, wide string
	questions  []string
}

func (m *fakeMap) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	question := r.PostFormValue("data")
	m.questions = append(m.questions, question)
	reply := m.near
	if strings.Contains(question, "around:5000") {
		reply = m.wide
	}
	_, _ = io.WriteString(w, reply)
}

func (m *fakeMap) start(t *testing.T) {
	t.Helper()
	clearAllCaches()
	host := httptest.NewServer(m)
	before := setTestOverpassURL(host.URL)
	t.Cleanup(func() {
		host.Close()
		setTestOverpassURL(before)
		clearAllCaches()
	})
}

// eateries builds a reply with one place per name, each at its latitude.
func eateries(places map[string]float64) string {
	var rows []string
	for name, lat := range places {
		rows = append(rows, `{"lat":`+strconv.FormatFloat(lat, 'f', 4, 64)+`,"lon":12.48,"tags":{"amenity":"restaurant","name":"`+name+`"}}`)
	}
	return `{"elements":[` + strings.Join(rows, ",") + `]}`
}

func TestRestaurantsComeNearestFirst(t *testing.T) {
	m := &fakeMap{near: eateries(map[string]float64{"Third": 41.899, "First": 41.891, "Second": 41.895})}
	m.start(t)
	got, err := SearchRestaurants(t.Context(), 41.89, 12.48, "restaurants", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "First" || got[1].Name != "Second" {
		t.Errorf("places = %+v, want First then Second", got)
	}
	// Overpass sorts by id: a low bound would cut off nearer places.
	if !strings.Contains(m.questions[0], "out center 1000;") {
		t.Errorf("question = %s", m.questions[0])
	}
}

func TestRestaurantsWidenOnceWhenNoneAreClose(t *testing.T) {
	m := &fakeMap{near: eateries(nil), wide: eateries(map[string]float64{"Village inn": 41.92})}
	m.start(t)
	got, err := SearchRestaurants(t.Context(), 41.89, 12.48, "", 10)
	if err != nil || len(got) != 1 || len(m.questions) != 2 {
		t.Errorf("%d questions gave %+v, %v; want two questions and one place", len(m.questions), got, err)
	}
}

func TestAMapTimeoutIsNoEmptyAnswer(t *testing.T) {
	for _, k := range []string{"FOURSQUARE_API_KEY", "GEOAPIFY_API_KEY", "OPENTRIPMAP_API_KEY"} {
		t.Setenv(k, "")
	}
	m := &fakeMap{near: `{"elements":[],"remark":"runtime error: Query timed out"}`}
	m.start(t)
	if got, err := SearchRestaurants(t.Context(), 41.89, 12.48, "", 10); err == nil {
		t.Errorf("restaurants = %v without an error", got)
	}
	if got, err := GetNearbyPlaces(t.Context(), 41.89, 12.48, 500, "restaurant"); err == nil {
		t.Errorf("nearby = %+v without an error", got)
	}
}

func TestRestaurantQueryWords(t *testing.T) {
	for words, filter := range map[string]string{
		"":                  "[amenity=restaurant]",
		"Restaurants":       "[amenity=restaurant]",
		"breakfast":         "[amenity=cafe]",
		"fast-food":         "[amenity=fast_food]",
		"Sushi restaurants": `[cuisine~"sushi",i]`,
		"gluten-free":       `["diet:gluten_free"~"^(yes|only)$"]`,
		"ラーメン":              `[name~"ラーメン",i]`,
		// Quotes and brackets never reach the question.
		`a"];out;node[b`: `[cuisine~"a[ _-]out[ _-]node[ _-]b",i]`,
	} {
		if all := strings.Join(restaurantFilters(words), " "); !strings.Contains(all, filter) {
			t.Errorf("%q became %s, want %s in it", words, all, filter)
		}
	}
}
