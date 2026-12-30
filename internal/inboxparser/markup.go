package inboxparser

import (
	"encoding/json"
	"slices"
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
		if full := n.ids[id]; full != nil { // else the id itself says what it is
			m = full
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
			if s := CleanText(v); s != "" {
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

// kind is the trip leg type of a reservation, "" for any other object. A type
// can be a name, a full URL, or a list of either.
func (n node) kind() string {
	types, ok := n.props["@type"].([]any)
	if !ok {
		types = []any{n.props["@type"]}
	}
	for _, t := range types {
		if s, ok := t.(string); ok && reservationKinds[lastSegment(s)] != "" {
			return reservationKinds[lastSegment(s)]
		}
	}
	return ""
}

func (n node) number() string { return n.text("reservationNumber", "reservationId") }

// status is "" for a confirmed reservation, else what the supplier calls it.
func (n node) status() string {
	of := n.child("reservationStatus")
	s := strings.ToLower(lastSegment(firstNonEmpty(n.text("reservationStatus"), of.text("name", "@type", "@id"))))
	switch s = strings.TrimPrefix(s, "reservation"); s {
	case "confirmed":
		return ""
	case "canceled":
		return "cancelled"
	}
	return s
}

func lastSegment(s string) string { return s[strings.LastIndexAny(s, "/#")+1:] }

const maxField = 200

// CleanText drops control characters from text that came in a mail, joins
// blanks, and limits the length.
func CleanText(s string) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)), " ")
	if r := []rune(s); len(r) > maxField {
		return string(r[:maxField])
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
			if n := (node{o, ids}); n.kind() != "" {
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
			scoped, names := hasAttr(c, "itemscope"), strings.Fields(attr(c, "itemprop"))
			var v any
			switch {
			case len(names) == 0:
			case scoped:
				v = microdataItem(c)
			default:
				v = firstNonEmpty(attr(c, "content"), attr(c, "datetime"), attr(c, "href"), nodeText(c))
			}
			for _, prop := range names {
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
	var res Result
	for _, page := range pages {
		doc, err := html.Parse(strings.NewReader(page))
		if err != nil {
			continue
		}
		found := mapNodes(jsonLDReservations(doc))
		// A mail often carries both forms of one booking. The second is read
		// only for what the first did not settle.
		settled := map[string]bool{}
		for _, r := range found.Reservations {
			settled[r.Record.Type+r.Record.Reference] = true
		}
		for _, n := range found.NotImported {
			settled[n.Type+n.Reference] = settled[n.Type+n.Reference] || n.Status != incomplete
		}
		micro := mapNodes(slices.DeleteFunc(microdataReservations(doc), func(n node) bool { return settled[n.kind()+n.number()] }))
		for _, r := range micro.Reservations {
			found.NotImported = slices.DeleteFunc(found.NotImported, func(n NotImported) bool { return n.Type == r.Record.Type && n.Reference == r.Record.Reference })
		}
		res.add(found)
		res.add(micro)
	}
	return res
}

func mapNodes(nodes []node) Result {
	objects := map[string]int{}
	for _, n := range nodes {
		objects[n.kind()+"\x00"+n.number()]++
	}
	var res Result
	index := map[string]int{}
	for _, n := range nodes {
		kind, ref, status := n.kind(), n.number(), n.status()
		things := n.all("reservationFor")
		if len(things) == 0 {
			res.NotImported = append(res.NotImported, NotImported{Type: kind, Reference: ref, Status: firstNonEmpty(status, incomplete), whole: true})
		}
		priced := false
		for _, thing := range things {
			leg, notes := legFrom(kind, n, thing)
			leg.Reference = ref
			problem := status
			if problem == "" && (ref == "" || leg.From == "" || leg.To == "" || leg.StartTime == "") {
				problem = incomplete
			}
			if problem != "" {
				res.NotImported = append(res.NotImported, NotImported{Type: kind, Provider: leg.Provider, Reference: ref, Start: leg.StartTime, Status: problem, whole: kind == "hotel"})
				continue
			}
			key := bookingKey(kind, leg.Provider, ref)
			i, ok := index[key]
			if !ok {
				i = len(res.Reservations)
				index[key] = i
				res.Reservations = append(res.Reservations, Reservation{Record: trips.ImportedRecord{
					Type: kind, Provider: leg.Provider, Reference: ref, Source: "email", Notes: notes,
				}})
			}
			r := &res.Reservations[i]
			r.Legs = trips.MergeLegs(r.Legs, []trips.TripLeg{leg}) // one leg per passenger becomes one
			// schema.org's total is for the reservation or for one ticket, so it
			// is only taken when no second object repeats the number, and once
			// when the legs have different carriers.
			if objects[kind+"\x00"+ref] == 1 && !priced {
				priced = true
				r.Record.Price, r.Record.Currency = totalPrice(n)
			}
		}
	}
	for i := range res.Reservations {
		res.Reservations[i].routeFromLegs()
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
