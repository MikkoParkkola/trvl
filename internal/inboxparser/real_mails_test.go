package inboxparser

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/trips"
)

// Every person, booking and number in these mails is invented.

func mailWith(headers, body string) string {
	return "From: Sender <booking@supplier.test>\r\nTo: traveller@mail.test\r\nSubject: Your trip\r\n" +
		"Date: Mon, 01 Feb 2027 09:15:00 +0000\r\nMIME-Version: 1.0\r\n" + headers + "\r\n\r\n" + body
}

func klmMail(headers, body string) string {
	return strings.Replace(mailWith(headers, body), "Sender <booking@supplier.test>", "KLM <noreply@klm.com>", 1)
}

func htmlMail(body string) string {
	return mailWith("Content-Type: text/html; charset=utf-8", "<html><body>"+body+"</body></html>")
}

func ld(json string) string { return `<script type="application/ld+json">` + json + `</script>` }

func alternative(plain, html string) string {
	return mailWith(`Content-Type: multipart/alternative; boundary="b1"`,
		"--b1\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n"+plain+
			"\r\n--b1\r\nContent-Type: text/html; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n"+
			b64(html)+"\r\n--b1--\r\n")
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

const (
	klmText = `Booking reference: ABC123
Flight: KL1166 Amsterdam to Krakow
From: Amsterdam
To: Krakow
Departure: 2027-06-16T07:30
Arrival: 2027-06-16T09:05
`
	klmLeg   = "flight KLM ABC123 Amsterdam>Krakow 2027-06-16T07:30 2027-06-16T09:05"
	outLeg   = "flight Nordair RXJ34P Helsinki>Lisbon 2027-03-04T20:15 2027-03-04T23:30"
	homeLeg  = "flight Nordair RXJ34P Lisbon>Helsinki 2027-03-09T10:00 2027-03-09T17:00"
	hotelLeg = "hotel Hotel Azul H-77 Lisbon>Lisbon 2027-03-04T15:00 2027-03-09T11:00"

	hotelLD = `{"@context":"http://schema.org","@type":"LodgingReservation","reservationNumber":"H-77",
"reservationStatus":"http://schema.org/Confirmed","totalPrice":"1.234,50","priceCurrency":"EUR",
"reservationFor":{"@type":"LodgingBusiness","name":"Hotel Azul","address":{"@type":"PostalAddress","addressLocality":"Lisbon"}},
"checkinDate":"2027-03-04T15:00:00+00:00","checkoutDate":"2027-03-09T11:00:00+00:00"}`

	trainLD = `{"@type":"TrainReservation","reservationId":"T9","reservationStatus":"ReservationConfirmed",
"totalPrice":{"@type":"PriceSpecification","price":135.5,"priceCurrency":"EUR"},"reservationFor":[
{"@type":"TrainTrip","provider":{"name":"Railco"},"departureStation":{"name":"Porto"},"departureTime":"2027-04-01T08:00","arrivalStation":{"name":"Lisbon"},"arrivalTime":"2027-04-01T11:00"},
{"@type":"TrainTrip","provider":{"name":"Railco"},"departureStation":{"name":"Lisbon"},"departureTime":"2027-04-03T18:00","arrivalStation":{"name":"Porto"},"arrivalTime":"2027-04-03T21:00"}]}`

	hotelByID = `{"@graph":[{"@type":"LodgingReservation","reservationNumber":"H-77","reservationFor":{"@id":"#h"},"checkinTime":"2027-03-04","checkoutTime":"2027-03-09"},
{"@id":"#h","@type":"Hotel","name":"Hotel Azul","address":"Rua 1"}]}`

	flightMicrodata = `<div itemscope itemtype="http://schema.org/FlightReservation">
<meta itemprop="reservationNumber" content="RXJ34P"/>
<link itemprop="reservationStatus" href="http://schema.org/Confirmed"/>
<div itemprop="underName" itemscope itemtype="http://schema.org/Person"><meta itemprop="name" content="Eva Green"/></div>
<div itemprop="reservationFor" itemscope itemtype="http://schema.org/Flight">
<meta itemprop="flightNumber" content="110"/>
<div itemprop="airline" itemscope itemtype="http://schema.org/Airline"><span itemprop="name">Nordair</span></div>
<div itemprop="departureAirport" itemscope itemtype="http://schema.org/Airport"><meta itemprop="name" content="Helsinki"/></div>
<time itemprop="departureTime" datetime="2027-03-04T20:15:00+02:00">4 March</time>
<div itemprop="arrivalAirport" itemscope itemtype="http://schema.org/Airport"><meta itemprop="name" content="Lisbon"/></div>
<meta itemprop="arrivalTime" content="2027-03-04T23:30:00+00:00"/>
</div></div>`

	bookingTable = `<style>td{}</style><table>
<tr><td>Confirmation number:</td><td><b>1234567890</b></td></tr><tr><td>Property:</td><td><div>Hotel Stary</div></td></tr>
<tr><td>City:</td><td>Krakow</td></tr><tr><td>Check-in:</td><td>2027-06-16</td></tr><tr><td>Check-out:</td><td>2027-06-19</td></tr>
<tr><td>Total price:</td><td>€ 412.50</td></tr></table>`
)

func flightLD(passenger, from, to, dep, arr, extra string) string {
	return fmt.Sprintf(`{"@context":"http://schema.org","@type":"FlightReservation","reservationNumber":"RXJ34P",
"reservationStatus":"http://schema.org/ReservationConfirmed","underName":{"@type":"Person","name":%q},
"reservationFor":{"@type":"Flight","flightNumber":"110","airline":{"@type":"Airline","name":"Nordair","iataCode":"NX"},
"departureAirport":{"@type":"Airport","name":%q},"departureTime":%q,
"arrivalAirport":{"@type":"Airport","name":%q},"arrivalTime":%q}%s}`, passenger, from, dep, to, arr, extra)
}

func outFor(passenger, extra string) string {
	return flightLD(passenger, "Helsinki", "Lisbon", "2027-03-04T20:15:00+02:00", "2027-03-04T23:30:00Z", extra)
}

var (
	outbound = outFor("Eva Green", "")
	homeward = flightLD("Eva Green", "Lisbon", "Helsinki", "2027-03-09T10:00:00Z", "2027-03-09T17:00:00+02:00", "")
)

func withStatus(s string) string {
	return strings.Replace(outbound, "ReservationConfirmed", s, 1)
}

func legLines(t trips.Trip) []string {
	var out []string
	for _, l := range t.Legs {
		s := fmt.Sprintf("%s %s %s %s>%s %s %s", l.Type, l.Provider, l.Reference, l.From, l.To, l.StartTime, l.EndTime)
		if l.Price != 0 {
			s += fmt.Sprintf(" %.2f %s", l.Price, l.Currency)
		}
		out = append(out, s)
	}
	return out
}

func bookingPrices(t trips.Trip) string {
	var out []string
	for _, b := range t.Bookings {
		if b.Price != 0 {
			out = append(out, fmt.Sprintf("%s %.2f %s", b.Reference, b.Price, b.Currency))
		}
	}
	return strings.Join(out, ",")
}

func TestIngestReadsOrdinaryMails(t *testing.T) {
	const plain = "Content-Type: text/plain; charset=utf-8"
	const share = `,"totalPrice":"200","priceCurrency":"EUR"`
	softBreaks := strings.ReplaceAll(klmText, "2027-06", "2027=\r\n-06")
	fromBooking := strings.Replace(htmlMail(bookingTable), "Sender <booking@supplier.test>", "Booking.com <confirmation@booking.com>", 1)
	encodedSubject := strings.Replace(mailWith(plain, "Confirmation code: HM1\nCity: Porto\nCheck-in: 2027-05-01\nCheckout: 2027-05-03\n"),
		"Your trip", "=?utf-8?B?"+b64("Reservation confirmed – Porto")+"?=", 1)
	forwarded := mailWith(`Content-Type: multipart/mixed; boundary="f"`,
		"--f\r\nContent-Type: text/plain\r\n\r\nSee below\r\n--f\r\nContent-Type: message/rfc822\r\n\r\n"+htmlMail(ld(outbound))+"\r\n--f--\r\n")

	for _, tc := range []struct {
		name, mail string
		legs       []string
		price      string
	}{
		{"1 plain text", klmMail(plain, klmText), []string{klmLeg}, ""},
		{"2 base64", klmMail(plain+"\r\nContent-Transfer-Encoding: base64", b64(klmText)), []string{klmLeg}, ""},
		{"3 quoted-printable", klmMail(plain+"\r\nContent-Transfer-Encoding: quoted-printable", softBreaks), []string{klmLeg}, ""},
		{"4 JSON-LD in one of two parts", alternative("Thank you.", ld("["+outbound+","+homeward+"]")), []string{outLeg, homeLeg}, ""},
		{"5 microdata", htmlMail(flightMicrodata), []string{outLeg}, ""},
		{"6 only an HTML table", fromBooking, []string{"hotel Booking.com 1234567890 Krakow>Krakow 2027-06-16 2027-06-19 412.50 EUR"}, "1234567890 412.50 EUR"},
		{"7 Latin-1 body", klmMail("Content-Type: text/plain; charset=iso-8859-1", strings.ReplaceAll(klmText, "Krakow", "M\xe1laga")),
			[]string{strings.Replace(klmLeg, "Krakow", "Málaga", 1)}, ""},
		{"8 encoded subject", encodedSubject, []string{"hotel Airbnb HM1 Porto>Porto 2027-05-01 2027-05-03"}, ""},
		{"9 hotel with a total", htmlMail(ld(hotelLD)), []string{hotelLeg + " 1234.50 EUR"}, "H-77 1234.50 EUR"},
		{"10 train there and back, one total", htmlMail(ld(trainLD)), []string{
			"train Railco T9 Porto>Lisbon 2027-04-01T08:00 2027-04-01T11:00",
			"train Railco T9 Lisbon>Porto 2027-04-03T18:00 2027-04-03T21:00"}, "T9 135.50 EUR"},
		{"11 two passengers, a repeated price", htmlMail(ld("[" + outFor("Eva Green", share) + "," + outFor("Max Green", share) + "]")), []string{outLeg}, ""},
		{"12 flight and hotel in one graph", htmlMail(ld(`{"@graph":[` + outbound + "," + hotelLD + "]}")),
			[]string{outLeg, hotelLeg + " 1234.50 EUR"}, "H-77 1234.50 EUR"},
		{"13 forwarded as an attachment", forwarded, []string{outLeg}, ""},
		{"14 cancelled", htmlMail(ld(withStatus("ReservationCancelled"))), nil, ""},
		{"15 newsletter", htmlMail("<p>Flight sale! From: Helsinki To: anywhere. Total: EUR 49</p>" + ld(`{"@type":"NewsArticle","name":"Flights"}`)), nil, ""},
		{"both forms in one mail", htmlMail(ld(outbound) + flightMicrodata), []string{outLeg}, ""},
		{"a broken block beside a good one", htmlMail(ld(`{"@type":"FlightReservation",`) + ld(outbound)), []string{outLeg}, ""},
		{"hotel named by @id", htmlMail(ld(hotelByID)), []string{"hotel Hotel Azul H-77 Hotel Azul>Hotel Azul 2027-03-04 2027-03-09"}, ""},
		{"on hold", htmlMail(ld(withStatus("ReservationHold"))), nil, ""},
		{"total without currency", htmlMail(ld(strings.Replace(hotelLD, `"priceCurrency":"EUR",`, "", 1))), []string{hotelLeg}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raws := [][]byte{[]byte(tc.mail)}
			got, _ := IngestConfirmations(trips.Trip{Name: "T"}, raws)
			if g, w := strings.Join(legLines(got), "\n"), strings.Join(tc.legs, "\n"); g != w {
				t.Errorf("legs:\n%s\nwant:\n%s", g, w)
			}
			if g := bookingPrices(got); g != tc.price {
				t.Errorf("booking price %q, want %q", g, tc.price)
			}
			again, _ := IngestConfirmations(got, raws)
			if len(again.Legs) != len(got.Legs) || len(again.Bookings) != len(got.Bookings) {
				t.Errorf("a second import added: %v", legLines(again))
			}
		})
	}
}
