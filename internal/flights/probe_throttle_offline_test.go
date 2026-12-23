package flights

import (
	"errors"
	"runtime"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
)

// outcomeTB records whether checkResponse skipped or failed, and stops the
// call there like the real testing.T does.
type outcomeTB struct {
	testing.TB
	skipped, failed bool
}

func (o *outcomeTB) Helper()               {}
func (o *outcomeTB) Skipf(string, ...any)  { o.skipped = true; runtime.Goexit() }
func (o *outcomeTB) Fatalf(string, ...any) { o.failed = true; runtime.Goexit() }

func runCheckResponse(p *probeThrottle, status int, body []byte, err error) *outcomeTB {
	o := &outcomeTB{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.checkResponse(o, status, body, err)
	}()
	<-done
	return o
}

// TestCheckResponseClassifiesThrottling pins #737: the raw client's nil-error
// 429 and 200 quota body skip and mark the run throttled; any other error
// fails; a plain 200 or an exploratory 400 passes through.
func TestCheckResponseClassifiesThrottling(t *testing.T) {
	quota := []byte(`)]}'` + "\n" + `[["wrb.fr",null,null,null,null,[13]]]`)
	if !batchexec.QuotaRefusal(200, quota) {
		t.Fatal("fixture is not a quota body")
	}
	cases := []struct {
		name          string
		status        int
		body          []byte
		err           error
		skip, fail    bool
		marksThrottle bool
	}{
		{name: "429 nil error", status: 429, skip: true, marksThrottle: true},
		{name: "200 quota body", status: 200, body: quota, skip: true, marksThrottle: true},
		{name: "200 automation refusal (code 9)", status: 200, body: []byte(`)]}'` + "\n" + `[["wrb.fr",null,null,null,null,[9]]]`), skip: true, marksThrottle: true},
		{name: "transient error", err: errors.New("google: cooling down"), skip: true, marksThrottle: true},
		{name: "real error", err: errors.New("unexpected flight data format"), fail: true},
		{name: "plain 200", status: 200, body: []byte(`)]}'` + "\n[]")},
		{name: "exploratory 400", status: 400},
		{name: "edge block 403", status: 403, skip: true, marksThrottle: true},
		{name: "unexpected 404", status: 404, fail: true},
		{name: "server error 503", status: 503, skip: true},
	}
	for _, c := range cases {
		p := &probeThrottle{}
		o := runCheckResponse(p, c.status, c.body, c.err)
		if o.skipped != c.skip || o.failed != c.fail || p.hit.Load() != c.marksThrottle {
			t.Errorf("%s: skipped=%v failed=%v throttled=%v, want %v %v %v",
				c.name, o.skipped, o.failed, p.hit.Load(), c.skip, c.fail, c.marksThrottle)
		}
	}
}
