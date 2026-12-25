package flights

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// Compares ordinary forms of one search address (MIK-11488). Not for main.
func TestProbeAAddressVariants(t *testing.T) {
	testutil.RequireLiveProbe(t)
	date := time.Now().AddDate(0, 0, 30).Format("2006-01-02")
	title := regexp.MustCompile(`<title[^>]*>([^<]*)`)
	var out []string
	for _, v := range []struct{ name, from, to, gl, curr string }{
		{"HEL-LHR plain", "HEL", "LHR", "", ""},
		{"HEL-LHR gl=FI curr=EUR", "HEL", "LHR", "FI", "EUR"},
		{"HEL-LHR gl=US curr=USD", "HEL", "LHR", "US", "USD"},
		{"JFK-LAX plain", "JFK", "LAX", "", ""},
		{"JFK-LAX gl=US curr=USD", "JFK", "LAX", "US", "USD"},
	} {
		u, err := url.Parse(GooglePageURL(v.from, v.to, date, SearchOptions{Adults: 1}))
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if v.gl != "" {
			q.Set("gl", v.gl)
			q.Set("curr", v.curr)
		}
		u.RawQuery = q.Encode()
		page, err := batchexec.NewClient().FetchFlightsPage(context.Background(), u.String())
		entries := -1
		if d, ok := page.Data.([]any); ok {
			entries = len(d)
		}
		head := ""
		if m := title.FindSubmatch(page.Body); m != nil {
			head = string(m[1])
		}
		out = append(out, fmt.Sprintf("VARIANT %s: status=%d entries=%d title=%.60q err=%v", v.name, page.Status, entries, head, err))
		time.Sleep(20 * time.Second)
	}
	t.Error("report only\n" + strings.Join(out, "\n"))
}
