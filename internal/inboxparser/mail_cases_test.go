package inboxparser

import (
	"slices"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/trips"
)

func importMails(mails ...string) trips.Trip {
	raws := make([][]byte, len(mails))
	for i, m := range mails {
		raws[i] = []byte(m)
	}
	got, _ := IngestConfirmations(trips.Trip{}, raws)
	return got
}

func swap(s, old, repl string) string { return strings.Replace(s, old, repl, 1) }

func sentBy(domain, mail string) string { return swap(mail, "booking@supplier.test", "mail@"+domain) }

func TestUnusualMails(t *testing.T) {
	const (
		second        = "Tue, 02 Feb 2027"
		third         = "Wed, 03 Feb 2027"
		longerInLower = "\u023a\u023a\u023a\u023a"
		bareCancel    = `{"@type":"FlightReservation","reservationNumber":"RXJ34P","reservationStatus":{"@type":"http://schema.org/ReservationCanceled"}}`
		incomplete    = `{"@type":"FlightReservation","reservationNumber":"RXJ34P","reservationFor":{"@type":"Flight"}}`
	)
	on := func(mail, day string) string { return string(dated(mail, day)) }
	text := func(body string) string { return klmMail("Content-Type: text/plain; charset=utf-8", body) }
	confirmed := htmlMail(ld(outbound))
	cancelled := htmlMail(ld(withStatus("ReservationCancelled")))
	table := sentBy("booking.com", htmlMail(bookingTable))
	oneNumber := swap(hotelLD, "H-77", "RXJ34P")

	for name, tc := range map[string]struct {
		mails, legs []string
	}{
		"bold text inside a reference": {[]string{swap(table, "<b>1234567890</b>", "<b>12345</b>67890")}, legLines(importMails(table))},
		"a city that grows in lower case": {[]string{text(strings.ReplaceAll(klmText, "Amsterdam", longerInLower))},
			[]string{swap(klmLeg, "Amsterdam", longerInLower)}},
		"cancelled in the subject of a text mail": {[]string{swap(text(klmText), "Your trip", "Your booking is cancelled")}, nil},
		"cancellation without a flight":           {[]string{confirmed, on(htmlMail(ld(bareCancel)), second)}, nil},
		"undated cancellation":                    {[]string{confirmed, swap(cancelled, "Date:", "X-Other:")}, []string{outLeg}},
		"old cancellation forwarded after a new confirmation": {
			[]string{on(confirmed, second), on(mailWith("Content-Type: message/rfc822", ""), third) + cancelled}, []string{outLeg}},
		"incomplete JSON-LD beside full microdata": {[]string{htmlMail(ld(incomplete) + flightMicrodata)}, []string{outLeg}},
		"incomplete JSON-LD beside full text":      {[]string{sentBy("klm.com", alternative(klmText, ld(incomplete)))}, []string{klmLeg}},
		"several types":                            {[]string{swap(confirmed, `"@type":"FlightReservation"`, `"@type":["Reservation","FlightReservation"]`)}, []string{outLeg}},
		"flight and hotel under one number": {
			[]string{htmlMail(ld("[" + outFor("Eva Green", `,"totalPrice":200,"priceCurrency":"EUR"`) + "," + oneNumber + "]"))},
			[]string{outLeg + " 200.00 EUR", swap(hotelLeg, "H-77", "RXJ34P") + " 1234.50 EUR"}},
		"two currencies": {[]string{htmlMail(ld(outFor("Eva Green", `,"totalPrice":"USD 10.00","priceCurrency":"EUR"`)))}, []string{outLeg}},
		"a multipart attachment": {[]string{mailWith(`Content-Type: multipart/mixed; boundary="m"`,
			"--m\r\nContent-Type: multipart/mixed; boundary=\"n\"\r\nContent-Disposition: attachment\r\n\r\n"+
				"--n\r\nContent-Type: text/html\r\n\r\n"+ld(outbound)+"\r\n--n--\r\n--m--\r\n")}, nil},
	} {
		if got := legLines(importMails(tc.mails...)); !slices.Equal(got, tc.legs) {
			t.Errorf("%s: legs:\n%s\nwant:\n%s", name, strings.Join(got, "\n"), strings.Join(tc.legs, "\n"))
		}
	}
	if len(importMails(table).Legs) != 1 {
		t.Error("the table mail gave no booking, so the bold-text case proves nothing")
	}
}

func TestCancellingTheFirstLegMovesTheRecord(t *testing.T) {
	cancel := dated(htmlMail(ld(withStatus("ReservationCancelled"))), "Tue, 02 Feb 2027")
	got := importMails(htmlMail(ld("["+outbound+","+homeward+"]")), string(cancel))
	if got.Workspace == nil || len(got.Workspace.ImportedRecords) != 1 {
		t.Fatalf("workspace = %+v, want one record", got.Workspace)
	}
	if rec := got.Workspace.ImportedRecords[0]; rec.From != "Lisbon" || rec.TravelDate != "2027-03-09" {
		t.Errorf("record = %+v, want the leg that is left", rec)
	}
}

func TestSavedBookingGainsAPrice(t *testing.T) {
	for _, kind := range []string{"hotel", ""} {
		saved := trips.Trip{Bookings: []trips.Booking{{Type: kind, Provider: "Hotel Azul", Reference: "H-77"}}}
		got, _ := IngestConfirmations(saved, [][]byte{[]byte(htmlMail(ld(hotelLD)))})
		if len(got.Bookings) != 1 || got.Bookings[0].Price != 1234.5 {
			t.Errorf("type %q: bookings = %+v, want the saved one with its price", kind, got.Bookings)
		}
	}
}

// Work must not multiply when nested items carry several property names.
func TestNestedMicrodataStaysCheap(t *testing.T) {
	page := `<div itemscope itemtype="http://schema.org/FlightReservation">` + strings.Repeat(`<div itemscope itemprop="a b c d">`, 400)
	if res := Parse([]byte(htmlMail(page))); len(res.Reservations) != 0 {
		t.Errorf("got %+v", res)
	}
}
