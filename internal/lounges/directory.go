package lounges

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

const (
	priorityPassSite = "https://www.prioritypass.com" // #nosec G101 -- public site address
	pagePath         = "/en-GB/lounges/"
	maxPageBytes     = 5 << 20
	keepPage         = 24 * time.Hour
	keepFailure      = 10 * time.Minute
)

// directory reads Priority Pass's public country and airport pages, the ones
// its robots.txt leaves open. It never asks for anything outside pagePath.
type directory struct {
	site   string
	client *http.Client
	now    func() time.Time

	// ponytail: one turn, held while a page loads. Requests go out one after
	// another, two callers never load the same page, and a caller whose time
	// is up stops waiting.
	turn  chan struct{}
	pages map[string]page
	// The site refused or did not answer: nothing is asked before this time.
	downUntil time.Time
	downErr   error
}

// page is what one address gave: a parsed value or the reason there is none.
type page struct {
	value  any
	err    error
	readAt time.Time
}

func newDirectory(site string) *directory {
	d := &directory{site: site, now: time.Now, pages: map[string]page{}, turn: make(chan struct{}, 1)}
	d.client = &http.Client{Timeout: 8 * time.Second, CheckRedirect: d.staysOnPages}
	return d
}

func (d *directory) staysOnPages(next *http.Request, earlier []*http.Request) error {
	if len(earlier) > 3 || !strings.HasPrefix(next.URL.String(), d.site+pagePath) || strings.Contains(next.URL.Path, "..") {
		return errors.New("redirected away from the lounge pages")
	}
	return nil
}

type airportEntry struct {
	IATA    string `json:"iata"`
	Slug    string `json:"airportSlug"`
	Country string `json:"countrySlug"`
}

type airportPage struct {
	Code       string `json:"code"`
	Categories []struct {
		Key   string   `json:"key"`
		Items []outlet `json:"items"`
	} `json:"categories"`
}

type outlet struct {
	Name        string `json:"name"`
	Terminal    string `json:"terminalName"`
	OpenHours   string `json:"openHours"`
	AccessTimes struct {
		AccessHours map[string][]period `json:"accessHours"`
	} `json:"accessTimes"`
}

type period struct {
	Start string `json:"startTime"`
	End   string `json:"endTime"`
}

// search reads what Priority Pass lists at an airport. An error means that
// nothing is known; zero lounges means that the pages were read and list none.
func (d *directory) search(ctx context.Context, code string) (*SearchResult, error) {
	slug, ok := countryPages[models.AirportCountry(code)]
	if !ok {
		return nil, fmt.Errorf("trvl knows no Priority Pass page for the country of %s; see %s/en-GB/lounges", code, d.site)
	}
	address := d.site + pagePath + slug
	found, readAt, err := readPage(ctx, d, address, func(body []byte) (map[string]string, error) {
		return parseCountryPage(body, slug)
	})
	if err != nil {
		return nil, err
	}
	result := &SearchResult{Success: true, Airport: code, Source: address, ReadAt: readAt, Lounges: []Lounge{}}
	airport, ok := found[code]
	if !ok {
		return result, nil
	}

	address += "/" + airport
	listed, readAt, err := readPage(ctx, d, address, func(body []byte) (airportPage, error) {
		return parseAirportPage(body, code)
	})
	if err != nil {
		return nil, err
	}
	result.Source, result.ReadAt = address, readAt
	for _, category := range listed.Categories {
		if category.Key != "LOUNGE" {
			result.OtherPlaces += len(category.Items)
			continue
		}
		for _, o := range category.Items {
			result.Lounges = append(result.Lounges, Lounge{
				Name: o.Name, Airport: code, Terminal: o.Terminal,
				Cards: []string{PriorityPass}, OpenHours: o.hours(),
			})
		}
	}
	result.Count = len(result.Lounges)
	return result, nil
}

// readPage returns the parsed page at address, from memory while it is fresh.
func readPage[T any](ctx context.Context, d *directory, address string, parse func([]byte) (T, error)) (T, time.Time, error) {
	var none T
	unread := func(why error) error {
		return fmt.Errorf("could not read Priority Pass's page (%w); see %s", why, address)
	}
	select {
	case d.turn <- struct{}{}: // a free turn first: a kept page answers even a caller out of time
	default:
		select {
		case d.turn <- struct{}{}:
		case <-ctx.Done():
			return none, time.Time{}, unread(ctx.Err())
		}
	}
	defer func() { <-d.turn }()
	now := d.now()
	p, seen := d.pages[address]
	switch age := now.Sub(p.readAt); {
	case seen && p.err == nil && age < keepPage:
		return p.value.(T), p.readAt, nil
	case seen && p.err != nil && age < keepFailure:
		return none, time.Time{}, p.err
	case now.Before(d.downUntil):
		return none, time.Time{}, unread(d.downErr)
	}

	var body bytes.Buffer
	if err := d.load(ctx, address, &body); err != nil {
		switch {
		case ctx.Err() != nil: // the caller giving up says nothing about the site
		case errors.Is(err, errNoPage):
			d.pages[address] = page{err: unread(err), readAt: now}
		default:
			d.downUntil, d.downErr = now.Add(keepFailure), err
		}
		return none, time.Time{}, unread(err)
	}
	value, err := parse(body.Bytes())
	if err != nil {
		d.pages[address] = page{err: unread(err), readAt: now}
		return none, time.Time{}, unread(err)
	}
	d.pages[address] = page{value: value, readAt: now}
	return value, now, nil
}

// load copies the page at address into body, up to maxPageBytes.
func (d *directory) load(ctx context.Context, address string, body *bytes.Buffer) error {
	ask, err := http.NewRequest(http.MethodGet, address, http.NoBody)
	if err != nil {
		return err
	}
	answer, err := d.client.Do(ask.WithContext(ctx))
	if err != nil {
		return err
	}
	defer answer.Body.Close() //nolint:errcheck // read only
	if answer.StatusCode == http.StatusNotFound || answer.StatusCode == http.StatusGone {
		return fmt.Errorf("HTTP %d: %w", answer.StatusCode, errNoPage)
	}
	if answer.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", answer.StatusCode)
	}
	switch _, err := io.CopyN(body, answer.Body, maxPageBytes+1); {
	case err == nil:
		return errors.New("the page is too large")
	case errors.Is(err, io.EOF):
		return nil
	default:
		return err
	}
}

var (
	errChanged = errors.New("its layout has changed")
	errNoPage  = errors.New("there is no such page")
)

// The pages carry their data in script calls, each with one string literal. A
// long value can run on from one call to the next.
var pushedText = regexp.MustCompile(`self\.__next_f\.push\(\[1,("(?:[^"\\]|\\.)*")\]\)`)

// pageValue decodes the JSON value that follows "name": in the page's data.
func pageValue(body []byte, name string, into any) error {
	var data bytes.Buffer
	for _, m := range pushedText.FindAllSubmatch(body, -1) {
		var text string
		if err := json.Unmarshal(m[1], &text); err != nil {
			return errChanged
		}
		data.WriteString(text)
	}
	_, value, ok := bytes.Cut(data.Bytes(), []byte(`"`+name+`":`))
	if !ok || json.NewDecoder(bytes.NewReader(value)).Decode(into) != nil {
		return errChanged
	}
	return nil
}

var (
	iataCode    = regexp.MustCompile(`^[A-Z]{3}$`)
	airportSlug = regexp.MustCompile(`^[a-z0-9-]+$`)
)

// parseCountryPage maps the airports a country page lists to their page names.
// It takes the list only whole: a missing airport reads as "no lounge there".
func parseCountryPage(body []byte, country string) (map[string]string, error) {
	var entries []airportEntry
	if err := pageValue(body, "airports", &entries); err != nil || len(entries) == 0 {
		return nil, errChanged
	}
	found := make(map[string]string, len(entries))
	for _, e := range entries {
		if !iataCode.MatchString(e.IATA) || !airportSlug.MatchString(e.Slug) || e.Country != country {
			return nil, errChanged
		}
		found[e.IATA] = e.Slug
	}
	return found, nil
}

func parseAirportPage(body []byte, code string) (airportPage, error) {
	var p airportPage
	if err := pageValue(body, "airportData", &p); err != nil || p.Code != code || p.Categories == nil {
		return airportPage{}, errChanged
	}
	lounges, unknown := 0, false
	for _, c := range p.Categories {
		if c.Key == "" || c.Items == nil {
			return airportPage{}, errChanged
		}
		switch c.Key {
		case "LOUNGE":
			lounges += len(c.Items)
		case "EAT", "REFRESH", "REST", "UNWIND":
		default:
			unknown = true
		}
		for _, o := range c.Items {
			if o.Name == "" {
				return airportPage{}, errChanged
			}
		}
	}
	if lounges == 0 && unknown { // the lounges may be under the new name
		return airportPage{}, errChanged
	}
	return p, nil
}

// hours writes the opening times of the week, days with the same times joined:
// "Mon-Sat 06:00-23:59, Sun 10:00-23:59". The page's own short form leaves out
// a second period, so it serves only when there is no table.
func (o outlet) hours() string {
	if len(o.AccessTimes.AccessHours) == 0 {
		return o.OpenHours
	}
	type run struct{ first, last, times string }
	var runs []run
	for _, day := range []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"} {
		var periods []string
		for _, p := range o.AccessTimes.AccessHours[strings.ToLower(day)] {
			periods = append(periods, p.Start+"-"+p.End)
		}
		times := strings.Join(periods, " and ")
		if times == "" {
			times = "closed"
		}
		if n := len(runs); n > 0 && runs[n-1].times == times {
			runs[n-1].last = "-" + day[:3]
			continue
		}
		runs = append(runs, run{first: day[:3], times: times})
	}
	if len(runs) == 1 {
		return runs[0].times
	}
	out := make([]string, len(runs))
	for i, r := range runs {
		out[i] = r.first + r.last + " " + r.times
	}
	return strings.Join(out, ", ")
}
