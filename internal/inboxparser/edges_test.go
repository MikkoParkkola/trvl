package inboxparser

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/trips"
)

func TestParseAmount(t *testing.T) {
	for in, want := range map[string]float64{
		"1234.50": 1234.5, "1,234.50": 1234.5, "1.234,50": 1234.5, "1 234,50": 1234.5, "1'234.50": 1234.5,
		"1\u00a0234,50": 1234.5, "1.234.567": 1234567, "200": 200, "12,5": 12.5,
		// Two readings, or not an amount: refused.
		"1.234": 0, "1,234": 0, "1,23,456.00": 0, "1.234.56": 0, "-5": 0, "0.00": 0, "": 0, "12.": 0, ",50": 0, "1e5": 0, "NaN": 0, "1,234.567": 0, "12 34": 0, "1'23": 0,
	} {
		got, ok := parseAmount(in)
		if ok != (want > 0) || (ok && got != want) {
			t.Errorf("parseAmount(%q) = %v, %v; want %v", in, got, ok, want)
		}
	}
}

func TestTextTotalRefusesWhatItCannotTell(t *testing.T) {
	for body, want := range map[string]string{
		"Total: EUR 10.00": "EUR", "Total: 10,00 €": "EUR", "Total: £10.00": "GBP",
		"Total: $10.00": "", "Total: 10.00": "", "Total: EUR 10.00\nTotal price: EUR 12.00": "", "Total: ask us": "",
	} {
		if _, code := textTotal(body); code != want {
			t.Errorf("textTotal(%q) currency = %q, want %q", body, code, want)
		}
	}
}

func dated(mail, day string) []byte {
	return []byte(strings.Replace(mail, "Mon, 01 Feb 2027", day, 1))
}

func TestCancellationInAnotherMail(t *testing.T) {
	confirm, cancel := htmlMail(ld("["+outbound+","+homeward+"]")), htmlMail(ld(withStatus("ReservationCancelled")))
	early, late := "Mon, 01 Feb 2027", "Tue, 02 Feb 2027"

	got, sum := IngestConfirmations(trips.Trip{}, [][]byte{dated(cancel, late), dated(confirm, early)})
	if g := strings.Join(legLines(got), "\n"); g != homeLeg {
		t.Errorf("after cancelling one leg: %s, want only %s", g, homeLeg)
	}
	if len(sum.NotImported) != 1 || sum.NotImported[0].Status != "cancelled" || sum.NotImported[0].StillInTrip {
		t.Errorf("not imported = %+v, want one cancelled leg that is not in the trip", sum.NotImported)
	}

	got, _ = IngestConfirmations(trips.Trip{}, [][]byte{dated(cancel, early), dated(confirm, late)})
	if len(got.Legs) != 2 {
		t.Errorf("a later confirmation did not win: %v", legLines(got))
	}

	saved, _ := IngestConfirmations(trips.Trip{}, [][]byte{dated(confirm, early)})
	after, sum := IngestConfirmations(saved, [][]byte{dated(cancel, late)})
	if len(after.Legs) != 2 || len(sum.NotImported) != 1 || !sum.NotImported[0].StillInTrip {
		t.Errorf("a cancelled leg of a saved trip must stay and be named: %v, %+v", legLines(after), sum.NotImported)
	}
}

func TestHeldBookingIsNotReadAgainFromTheText(t *testing.T) {
	mail := strings.Replace(alternative(klmText, ld(withStatus("ReservationHold"))), "Sender <booking@supplier.test>", "KLM <noreply@klm.com>", 1)
	res := Parse([]byte(mail))
	if len(res.Reservations) != 0 || len(res.NotImported) != 1 || res.NotImported[0].Status != "hold" {
		t.Errorf("result = %+v, want one booking on hold and none imported", res)
	}
}

func TestMailTextIsCleaned(t *testing.T) {
	bad := strings.Replace(outbound, `"name":"Nordair"`, `"name":"Nord\u001b[31mair\u202e`+strings.Repeat("n", 500)+`"`, 1)
	res := Parse([]byte(htmlMail(ld(bad))))
	if len(res.Reservations) != 1 {
		t.Fatalf("got %+v", res)
	}
	if p := res.Reservations[0].Record.Provider; strings.ContainsAny(p, "\x1b\u202e") || len(p) > 200 {
		t.Errorf("provider keeps control characters or is too long: %q", p)
	}
	res = Parse([]byte(klmMail("Content-Type: text/plain", strings.ReplaceAll(klmText, "ABC123", "ABC\x1b[31m123"))))
	if len(res.Reservations) != 1 || strings.Contains(res.Reservations[0].Legs[0].Reference, "\x1b") {
		t.Errorf("text mail keeps control characters: %+v", res)
	}
}

func TestHostileMailsGiveNothing(t *testing.T) {
	forwarded := htmlMail(ld(outbound))
	for range maxNesting + 3 {
		forwarded = mailWith("Content-Type: message/rfc822", forwarded)
	}
	for name, raw := range map[string]string{
		"empty": "", "binary": "\x00\xff\xfe\x01", "nested too deep": forwarded,
		"unknown charset": klmMail("Content-Type: text/plain; charset=no-such-set", strings.ReplaceAll(klmText, "Krakow", "M\xe1laga")),
		"over the limit":  htmlMail(ld(outbound)) + strings.Repeat(" ", MaxMailBytes),
	} {
		if res := Parse([]byte(raw)); !res.empty() {
			t.Errorf("%s: got %+v, want nothing", name, res)
		}
	}
}

func TestSaysCancelled(t *testing.T) {
	for subject, want := range map[string]bool{
		"Your booking is cancelled": true, "Flight cancellation KL1166": true, "Booking canceled": true, "Cancelation confirmed": true,
		"Booking confirmed, free cancellation": false, "Your trip": false, "New flight for your cancelled flight": false,
	} {
		if saysCancelled(subject) != want {
			t.Errorf("saysCancelled(%q) = %v", subject, !want)
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{
		klmMail("Content-Type: text/plain", klmText), alternative("text", ld(outbound)),
		htmlMail(flightMicrodata), htmlMail(ld(trainLD)), htmlMail(ld(hotelByID)),
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		for _, r := range Parse(raw).Reservations {
			if r.Record.Reference == "" || len(r.Legs) == 0 {
				t.Errorf("booking without reference or legs: %+v", r)
			}
		}
	})
}
