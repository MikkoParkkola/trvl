package main

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/providers"
)

// offerAirbnb asks once, on the first hotel search, whether to add Airbnb
// (#912). Only a person at a terminal can answer; anything else gets a hint and
// nothing is recorded. It returns the hint to print after the results, or "".
func offerAirbnb(reg *providers.Registry, in io.Reader, out io.Writer, interactive bool) string {
	if reg == nil {
		return ""
	}
	offer := reg.PendingOffer()
	if offer == nil {
		return ""
	}
	if !interactive {
		return "Airbnb listings are off; run 'trvl providers enable airbnb' to add them."
	}
	_, _ = fmt.Fprintf(out, "\n%s\n\nAdd Airbnb listings to hotel searches? [y/N]: ", providers.ConsentNotice(offer.EndpointDomain()))
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil {
		// Ctrl-D, a read error or a cut-off line is no answer: ask again next time.
		_, _ = fmt.Fprintln(out)
		return ""
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	yes := answer == "y" || answer == "yes"
	if err := reg.AnswerOffer(offer.ID, yes); err != nil {
		_, _ = fmt.Fprintf(out, "Could not save your answer: %v\n", err)
		return ""
	}
	// Report what was saved: another process may have answered first.
	if reg.IsEnabled(offer.ID) {
		_, _ = fmt.Fprintln(out, "Airbnb is on. 'trvl providers disable airbnb' turns it off.")
	} else {
		_, _ = fmt.Fprintln(out, "Airbnb stays off. 'trvl providers enable airbnb' adds it later.")
	}
	return ""
}
