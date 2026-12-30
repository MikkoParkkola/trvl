package inboxparser

import (
	"encoding/json"
	"strings"
	"time"
	"unicode"

	"github.com/MikkoParkkola/trvl/internal/trips"
	"golang.org/x/net/html"
)

// Airlines, hotels and rail companies can describe a booking in their mails
// with schema.org reservations, which mail programs read. The description comes
// as JSON-LD or as microdata, with the same names, so one reader covers every
// supplier that sends either.

// reservationKinds maps a schema.org type to a trip leg type.
var reservationKinds = map[string]string{
	"FlightReservation":  "flight",
	"TrainReservation":   "train",
	"BusReservation":     "bus",
	"BoatReservation":    "ferry",
	"LodgingReservation": "hotel",
	"HotelReservation":   "hotel",
}

// node is one schema.org object. ids holds the named objects of its block, so
// that {"@id": "#x"} can be looked up.
type node struct {
	props map[string]any
	ids   map[string]map[string]any
}

func (n node) wrap(v any) (node, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return node{}, false
	}
	if id, isRef := m["@id"].(string); isRef && len(m) == 1 {
		if m, ok = n.ids[id]; !ok {
			return node{}, false
		}
	}
	return node{m, n.ids}, true
}

// all returns the objects under key, whether it holds one or a list.
func (n node) all(key string) []node {
	list, ok := n.props[key].([]any)
	if !ok {
		list = []any{n.props[key]}
	}
	var out []node
	for _, v := range list {
		if c, ok := n.wrap(v); ok {
			out = append(out, c)
		}
	}
	return out
}

// child returns the first object under the first key that has one, else an
// empty node.
func (n node) child(keys ...string) node {
	for _, k := range keys {
		if c := n.all(k); len(c) > 0 {
			return c[0]
		}
	}
	return node{}
}

// text returns the first non-empty plain value under keys.
func (n node) text(keys ...string) string {
	for _, k := range keys {
		v := n.props[k]
		if l, ok := v.([]any); ok && len(l) > 0 {
			v = l[0]
		}
		switch v := v.(type) {
		case string:
			if s := cleanText(v); s != "" {
				return s
			}
		case json.Number:
			return v.String()
		}
	}
	return ""
}

// name returns the name of the first of keys that has one, given as text or as
// an object.
func (n node) name(keys ...string) string {
	for _, k := range keys {
		if s := firstNonEmpty(n.text(k), n.child(k).text("name", "iataCode")); s != "" {
			return s
		}
	}
	return ""
}

// typeName is the last part of the type, so a full URL works too.
func (n node) typeName() string { return lastSegment(n.text("@type")) }

func lastSegment(s string) string { return s[strings.LastIndexAny(s, "/#")+1:] }

// cleanText drops control characters from text that came in a mail, joins
// blanks, and limits the length.
func cleanText(s string) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)), " ")
	if r := []rune(s); len(r) > 200 {
		return string(r[:200])
	}
	return s
}

// jsonLDReservations returns the reservations in the JSON-LD blocks of a page.
// A block that is not valid JSON is passed over.
func jsonLDReservations(doc *html.Node) []node {
	var out []node
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode || n.Data != "script" || n.FirstChild == nil ||
			!strings.EqualFold(strings.TrimSpace(attr(n, "type")), "application/ld+json") {
			continue
		}
		dec := json.NewDecoder(strings.NewReader(n.FirstChild.Data))
		dec.UseNumber()
		var block any
		if dec.Decode(&block) != nil {
			continue
		}
		var objects []map[string]any
		var walk func(v any)
		walk = func(v any) {
			switch v := v.(type) {
			case []any:
				for _, e := range v {
					walk(e)
				}
			case map[string]any:
				objects = append(objects, v)
				walk(v["@graph"])
			}
		}
		walk(block)
		ids := map[string]map[string]any{}
		for _, o := range objects {
			if id, ok := o["@id"].(string); ok && len(o) > 1 {
				ids[id] = o
			}
		}
		for _, o := range objects {
			if n := (node{o, ids}); reservationKinds[n.typeName()] != "" {
				out = append(out, n)
			}
		}
	}
	return out
}

// microdataReservations returns the reservations marked up with itemscope.
func microdataReservations(doc *html.Node) []node {
	var out []node
	for n := range doc.Descendants() {
		if n.Type == html.ElementNode && hasAttr(n, "itemscope") && reservationKinds[lastSegment(attr(n, "itemtype"))] != "" {
			out = append(out, node{props: microdataItem(n)})
		}
	}
	return out
}

func microdataItem(item *html.Node) map[string]any {
	props := map[string]any{"@type": attr(item, "itemtype")}
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		for c := range n.ChildNodes() {
			if c.Type != html.ElementNode {
				continue
			}
			scoped := hasAttr(c, "itemscope")
			for _, prop := range strings.Fields(attr(c, "itemprop")) {
				var v any
				if scoped {
					v = microdataItem(c)
				} else {
					v = firstNonEmpty(attr(c, "content"), attr(c, "datetime"), attr(c, "href"), nodeText(c))
				}
				list, _ := props[prop].([]any)
				props[prop] = append(list, v)
			}
			if !scoped {
				walk(c)
			}
		}
	}
	walk(item)
	return props
}

func hasAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Key == key {
			return true
		}
	}
	return false
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func nodeText(n *html.Node) string {
	var sb strings.Builder
	for c := range n.Descendants() {
		if c.Type == html.TextNode {
			sb.WriteString(c.Data)
		}
	}
	return sb.String()
}

// fromMarkup maps the reservations of a mail's HTML parts.
func fromMarkup(pages []string) Result {
	var found []node
	number := func(n node) string { return n.text("reservationNumber", "reservationId") }
	for _, page := range pages {
		doc, err := html.Parse(strings.NewReader(page))
		if err != nil {
			continue
		}
		known := map[string]bool{}
		for _, n := range jsonLDReservations(doc) {
			known[number(n)] = true
			found = append(found, n)
		}
		// A mail often carries both forms of the same booking.
		for _, n := range microdataReservations(doc) {
			if !known[number(n)] {
				found = append(found, n)
			}
		}
	}
	objects := map[string]int{}
	for _, n := range found {
		objects[number(n)]++
	}

	var res Result
	index := map[string]int{}
	for _, n := range found {
		kind, ref := reservationKinds[n.typeName()], number(n)
		status := strings.TrimPrefix(lastSegment(n.text("reservationStatus")), "Reservation")
		for _, thing := range n.all("reservationFor") {
			leg, notes := legFrom(kind, n, thing)
			leg.Reference = ref
			problem := ""
			switch {
			case status != "" && !strings.EqualFold(status, "Confirmed"):
				problem = strings.ToLower(status)
			case ref == "" || leg.From == "" || leg.To == "" || leg.StartTime == "":
				problem = "incomplete"
			}
			if problem != "" {
				res.NotImported = append(res.NotImported, NotImported{Type: kind, Provider: leg.Provider, Reference: ref, Start: leg.StartTime, Status: problem})
				continue
			}
			key := kind + "\x00" + leg.Provider + "\x00" + ref
			i, ok := index[key]
			if !ok {
				i = len(res.Reservations)
				index[key] = i
				res.Reservations = append(res.Reservations, Reservation{Record: trips.ImportedRecord{
					Type: kind, Provider: leg.Provider, Reference: ref, Source: "email",
					TravelDate: leg.StartTime[:len("2006-01-02")], From: leg.From, To: leg.To, Notes: notes,
				}})
			}
			r := &res.Reservations[i]
			r.Legs = trips.MergeLegs(r.Legs, []trips.TripLeg{leg}) // one leg per passenger becomes one
			// schema.org's total is for the reservation or for one ticket, so it
			// is only taken when no second object repeats the number.
			if objects[ref] == 1 {
				r.Record.Price, r.Record.Currency = totalPrice(n)
			}
		}
	}
	for i := range res.Reservations {
		res.Reservations[i].priceSingleLeg()
	}
	return res
}

// legFrom maps what a reservation is for. Times stay on the local clock the
// supplier wrote, as in every other trip leg.
func legFrom(kind string, r, thing node) (leg trips.TripLeg, notes string) {
	leg = trips.TripLeg{Type: kind, Confirmed: true}
	if kind == "hotel" {
		notes = thing.text("name")
		leg.From = firstNonEmpty(thing.child("address").text("addressLocality"), notes)
		leg.To = leg.From
		leg.Provider = firstNonEmpty(r.name("provider", "bookingAgent", "broker"), notes)
		leg.StartTime = localTime(r.text("checkinTime", "checkinDate"))
		leg.EndTime = localTime(r.text("checkoutTime", "checkoutDate"))
		return leg, notes
	}
	leg.From = thing.name("departureAirport", "departureStation", "departureBusStop", "departureBoatTerminal")
	leg.To = thing.name("arrivalAirport", "arrivalStation", "arrivalBusStop", "arrivalBoatTerminal")
	leg.Provider = firstNonEmpty(thing.name("airline", "provider", "trainCompany", "busCompany", "seller"), r.name("provider", "bookingAgent", "broker"))
	leg.StartTime = localTime(thing.text("departureTime"))
	leg.EndTime = localTime(thing.text("arrivalTime"))
	return leg, thing.text("flightNumber", "trainNumber", "busNumber")
}

func localTime(s string) string {
	for _, f := range []string{time.RFC3339, "2006-01-02T15:04Z07:00", "2006-01-02T15:04:05Z0700"} {
		if t, err := time.Parse(f, s); err == nil {
			return t.Format("2006-01-02T15:04")
		}
	}
	iso, _, _ := parseFlexibleTime(s)
	return iso
}
