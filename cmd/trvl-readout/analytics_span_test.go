package main

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"
)

// spanPoint is one stored point of the fake dataset: its UTC write day, kind,
// layout and sample interval.
type spanPoint struct {
	day, kind, layout string
	si                int
}

var spanStartRe = regexp.MustCompile(`timestamp >= toDateTime\('(\d{4}-\d{2}-\d{2}) 00:00:00'\)`)

// fakeSpanAE answers the gate and the detail query from points, keeping only
// those written on or after the span start the query names, as the dataset
// would. A gate or detail query without that span fails the test. The usage
// and count queries answer rows and counts.
func fakeSpanAE(t *testing.T, points []spanPoint, rows, counts []byte) *[]string {
	t.Helper()
	var sqls []string
	prev := aeSend
	t.Cleanup(func() { aeSend = prev })
	aeSend = func(_ context.Context, _ string, sql string) ([]byte, error) {
		sqls = append(sqls, sql)
		switch {
		case strings.Contains(sql, qMax) || strings.Contains(sql, qSampled):
			m := spanStartRe.FindStringSubmatch(sql)
			if m == nil {
				t.Fatalf("sampling query names no write-day span: %s", sql)
			}
			var in []spanPoint
			for _, p := range points {
				if p.day >= m[1] {
					in = append(in, p)
				}
			}
			var b bytes.Buffer
			if strings.Contains(sql, qMax) {
				if len(in) == 0 {
					return nil, nil
				}
				hi := 0
				for _, p := range in {
					hi = max(hi, p.si)
				}
				fmt.Fprintf(&b, `{"m":%d}`, hi)
				return b.Bytes(), nil
			}
			for _, p := range in {
				if p.si > 1 {
					fmt.Fprintf(&b, `{"day":%q,"kind":%q,"layout":%q,"si":%d,"n":1}`+"\n", p.day, p.kind, p.layout, p.si)
				}
			}
			return b.Bytes(), nil
		case strings.Contains(sql, qRows):
			return rows, nil
		case strings.Contains(sql, "count()"):
			return counts, nil
		}
		t.Fatalf("unexpected query: %s", sql)
		return nil, nil
	}
	return &sqls
}

// The window 2026-12-17..23 starts the span at 2026-12-13 (four days of slack).
const spanWindowStart, spanWindowEnd, spanStart = "2026-12-17", "2026-12-23", "2026-12-13"

func cleanDays(from, to string) []spanPoint {
	var ps []spanPoint
	for d, _ := time.Parse(time.DateOnly, from); d.Format(time.DateOnly) <= to; d = d.AddDate(0, 0, 1) {
		ps = append(ps, spanPoint{d.Format(time.DateOnly), "heartbeat", "", 1})
	}
	return ps
}

func TestSamplingSpanStartsFourDaysBeforeTheWindow(t *testing.T) {
	if got := samplingSpanStart(spanWindowStart); got != spanStart {
		t.Fatalf("span start = %s, want %s", got, spanStart)
	}
}

// A sampled heartbeat written before the span says nothing about the window.
func TestSampledHeartbeatBeforeTheSpanPasses(t *testing.T) {
	points := append([]spanPoint{{"2026-12-10", "heartbeat", "", 10}, {"2026-12-12", "heartbeat", "", 4}}, cleanDays(spanStart, "2026-12-24")...)
	sqls := fakeSpanAE(t, points, nil, nil)
	if _, err := readAnalyticsEngine(context.Background(), "token", spanWindowStart, spanWindowEnd); err != nil {
		t.Fatalf("a sampled point before the span refused the readout: %v", err)
	}
	for _, s := range *sqls {
		if strings.Contains(s, "INTERVAL '120' DAY") {
			t.Errorf("a query still spans 120 days: %s", s)
		}
	}
}

// Inside the span, a sampled point of either kind refuses, from the span's
// first day on, and the detail names it.
func TestSampledPointInsideTheSpanRefuses(t *testing.T) {
	for name, p := range map[string]spanPoint{
		"heartbeat on the first day": {spanStart, "heartbeat", "", 10},
		"usage in the window":        {"2026-12-20", "usage", "usage-layout-1", 4},
	} {
		t.Run(name, func(t *testing.T) {
			fakeSpanAE(t, append(cleanDays(spanStart, "2026-12-24"), p), nil, nil)
			_, err := readAnalyticsEngine(context.Background(), "token", spanWindowStart, spanWindowEnd)
			want := fmt.Sprintf("%s (UTC write day) %s, interval %d", p.day, p.kind, p.si)
			if err == nil || !strings.Contains(err.Error(), "would not be exact") || !strings.Contains(err.Error(), want) {
				t.Fatalf("err = %v, want a refusal naming %q", err, want)
			}
		})
	}
}

// A missing or empty gate answer is still refused.
func TestSpanGateWithNoAnswerRefuses(t *testing.T) {
	fakeSpanAE(t, nil, nil, nil)
	if _, err := readAnalyticsEngine(context.Background(), "token", spanWindowStart, spanWindowEnd); err == nil || !strings.Contains(err.Error(), "returned no answer") {
		t.Fatalf("err = %v, want the no-answer refusal", err)
	}
}

// The retention check covers the whole sampling span: a window whose span
// starts more than the retention ago is refused before any query.
func TestRetentionCheckCoversTheSamplingSpan(t *testing.T) {
	sqls := fakeSpanAE(t, nil, nil, nil)
	t.Setenv("CLOUDFLARE_API_TOKEN", "test-not-a-token")
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	// The window's first day is 87 days back, inside the retention; its span
	// starts 91 days back, outside it.
	end := now.AddDate(0, 0, -(aeRetentionDays - 3 - (windowDays - 1))).Format(time.DateOnly)
	var out, errOut bytes.Buffer
	if code := run([]string{"-end", end}, &out, &errOut, now); code != 1 || !strings.Contains(errOut.String(), "sampling check") {
		t.Fatalf("code %d, stderr %q; want the span refused for retention", code, errOut.String())
	}
	if len(*sqls) != 0 {
		t.Errorf("a query ran for a span past the retention: %v", *sqls)
	}
}

// The readout says which write days were checked, and that Cloudflare may drop
// points without a trace.
func TestReadoutNamesTheCheckedSpanAndTheCaveat(t *testing.T) {
	var rows, counts bytes.Buffer
	for d, _ := time.Parse(time.DateOnly, spanWindowStart); d.Format(time.DateOnly) <= spanWindowEnd; d = d.AddDate(0, 0, 1) {
		day := d.Format(time.DateOnly)
		fmt.Fprintf(&rows, `{"install":"i1","day":%q,"nonce":"n%s","usage":"search_cars:2:1:0","si":1}`+"\n", day, strings.ReplaceAll(day, "-", ""))
		fmt.Fprintf(&counts, `{"day":%q,"n":1}`+"\n", day)
	}
	fakeSpanAE(t, cleanDays(spanStart, "2026-12-24"), rows.Bytes(), counts.Bytes())
	t.Setenv("CLOUDFLARE_API_TOKEN", "test-not-a-token")
	var out, errOut bytes.Buffer
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	if code := run([]string{"-end", spanWindowEnd}, &out, &errOut, now); code != 0 {
		t.Fatalf("code %d, stderr %q", code, errOut.String())
	}
	for _, want := range []string{
		"sampling checked for write days 2026-12-13 to 2026-12-24",
		"Cloudflare may drop points without a trace, so these counts may understate usage by an unknown amount.",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("readout lacks %q:\n%s", want, out.String())
		}
	}
}
