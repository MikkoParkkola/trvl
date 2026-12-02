package flights

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// Wizz Air answering "InvalidMarket" alone on a 400 means the route is not one
// Wizz flies: a definitive empty answer, never a failure or a breaker strike.
func TestClassifyWizzStatus_InvalidMarketIsNotApplicable(t *testing.T) {
	notServed := map[string]bool{
		`400 {"validationCodes":["InvalidMarket"]}`:               true,
		`400 {"validationCodes":["InvalidDate"]}`:                 false,
		`400 {"validationCodes":["InvalidMarket","InvalidDate"]}`: false,
		`409 {"validationCodes":["InvalidMarket"]}`:               false,
	}
	for reply, want := range notServed {
		code, payload, _ := strings.Cut(reply, " ")
		status := http.StatusBadRequest
		if code == "409" {
			status = http.StatusConflict
		}
		err := classifyWizzStatus(wizzDefaultHost, status, []byte(payload))
		if got := errors.Is(err, models.ErrNotApplicable); got != want {
			t.Errorf("reply %s -> %v; not served = %v, want %v", reply, err, got, want)
		}
	}
}

// unservedRouteServer replies to every request the way Wizz replies for a city
// pair it does not fly.
func unservedRouteServer() *httptest.Server {
	reply := func(rw http.ResponseWriter, _ *http.Request) {
		http.Error(rw, `{"validationCodes":["InvalidMarket"]}`, http.StatusBadRequest)
	}
	return httptest.NewServer(http.HandlerFunc(reply))
}

func TestRunWizzairProvider_RouteNotServedIsCheckedNoHit(t *testing.T) {
	server := unservedRouteServer()
	t.Cleanup(server.Close)
	prev := setWizzVersionForTest("29.3.0")
	t.Cleanup(func() { setWizzVersionForTest(prev) })

	out := runWizzairProvider(context.Background(), batchexec.SharedClient(), "HEL", "BCN", "2027-01-20", "EUR",
		SearchOptions{Adults: 1, wizzHost: server.URL})
	if out.err != nil {
		t.Fatalf("err = %v, want nil for a route Wizz does not fly", out.err)
	}
	if !out.succeeded || out.status.Status != models.StatusCheckedNoHit || out.status.Results != 0 {
		t.Fatalf("outcome = %+v, want succeeded checked_no_hit with 0 results", out.status)
	}
	if outcomeFailed(out) {
		t.Fatal("a route Wizz does not fly counted as a circuit-breaker failure")
	}
}

// Other Wizz validation rejections stay failures, and their hint no longer
// claims the route is unserved.
func TestWizzairFailureStatus_OtherValidationHintIsGeneric(t *testing.T) {
	err := classifyWizzStatus(wizzDefaultHost, http.StatusBadRequest, []byte(`{"validationCodes":["InvalidDate"]}`))
	st := wizzairFailureStatus(wizzDefaultHost, err)
	if st.Status != models.StatusFailed {
		t.Errorf("status = %q, want failed", st.Status)
	}
	if strings.Contains(st.FixHint, "not a market") {
		t.Errorf("fix hint %q claims the route is unserved for a non-market rejection", st.FixHint)
	}
}

// The cooldown skip names when Google can be tried again; the flights wrapper
// must keep that clause and both sentinels.
func TestGoogleRequestError_KeepsRetryTime(t *testing.T) {
	refused := fmt.Errorf("%w; retry after 14:05:00 CET (in 300s)", batchexec.ErrRefused)
	err := googleRequestError(refused)
	if !strings.Contains(err.Error(), "retry after 14:05:00 CET") {
		t.Errorf("error %q dropped the retry time", err)
	}
	if !errors.Is(err, models.ErrRateLimited) || !errors.Is(err, batchexec.ErrRefused) {
		t.Errorf("error %v lost a sentinel", err)
	}
	if got := models.ClassifyProviderError(err); got != models.StatusRateLimited {
		t.Errorf("classified %q, want rate_limited", got)
	}
}

// A carrier that needs a key or an endpoint the user has not set is
// "not_configured", not "skipped" (which means unsupported search options).
func TestKeyedCarriersReportNotConfigured(t *testing.T) {
	for _, env := range []string{"TRANSAVIA_API_KEY", "EASYJET_API_BASE", "VUELING_API_BASE", "NORWEGIAN_API_BASE"} {
		t.Setenv(env, "")
	}
	opts := SearchOptions{Adults: 1}
	client := batchexec.SharedClient()
	ctx := context.Background()
	runs := map[string]func() providerOutcome{
		"transavia": func() providerOutcome {
			return runTransaviaProvider(ctx, client, "AMS", "BCN", "2027-01-20", "EUR", opts)
		},
		"easyjet": func() providerOutcome {
			return runEasyjetProvider(ctx, client, "LGW", "BCN", "2027-01-20", "EUR", opts)
		},
		"vueling": func() providerOutcome {
			return runVuelingProvider(ctx, client, "BCN", "MAD", "2027-01-20", "EUR", opts)
		},
		"norwegian": func() providerOutcome {
			return runNorwegianProvider(ctx, client, "OSL", "BCN", "2027-01-20", "EUR", opts)
		},
	}
	for name, run := range runs {
		t.Run(name, func(t *testing.T) {
			if got := run().status.Status; got != models.StatusNotConfigured {
				t.Errorf("%s status = %q, want not_configured", name, got)
			}
		})
	}
}
