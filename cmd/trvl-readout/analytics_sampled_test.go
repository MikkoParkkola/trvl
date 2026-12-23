package main

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// stubAE answers readAnalyticsEngine's queries from saved bodies, keyed by a
// fragment of the SQL, and records which queries ran.
func stubAE(t *testing.T, answers map[string][]byte, fail map[string]bool) *[]string {
	t.Helper()
	var ran []string
	prev := aeSend
	t.Cleanup(func() { aeSend = prev })
	aeSend = func(_ context.Context, _ string, sql string) ([]byte, error) {
		for key, body := range answers {
			if strings.Contains(sql, key) {
				ran = append(ran, key)
				if fail[key] {
					return nil, errors.New("query failed")
				}
				return body, nil
			}
		}
		t.Fatalf("unexpected query: %s", sql)
		return nil, nil
	}
	return &ran
}

const (
	qMax     = "max(_sample_interval)"
	qSampled = "GROUP BY day, kind, layout, si"
	qRows    = "AS install"
)

// MIK-10352 AC3: a sampling refusal names the UTC write days, the kind of
// point and the interval, with counts only. A heartbeat's event name is text
// the client chose, so it is never printed, only the label "heartbeat".
func TestSamplingRefusalNamesDaysKindsAndIntervals(t *testing.T) {
	ran := stubAE(t, map[string][]byte{
		qMax: []byte(`{"m":10}`),
		qSampled: []byte(`{"day":"2026-10-04","kind":"heartbeat","si":10,"n":3}
{"day":"2026-10-04","kind":"secret-event-from-a-client","si":10,"n":2}
{"day":"2026-12-20","kind":"usage","layout":"usage-layout-1","si":4,"n":1}
{"day":"2026-12-20","kind":"usage","layout":"2026-01-01","si":4,"n":2}
`),
	}, nil)
	_, err := readAnalyticsEngine(context.Background(), "token", "2026-12-14", "2026-12-20")
	if err == nil {
		t.Fatal("a sampled dataset was read as exact")
	}
	msg := err.Error()
	for _, want := range []string{
		"the dataset holds sampled points (interval 10): the readout would not be exact",
		"2026-10-04 (UTC write day) heartbeat, interval 10: 5 point(s) observed",
		"2026-12-20 (UTC write day) usage, interval 4: 1 point(s) observed",
		// A point named usage without the usage layout is not a usage point.
		"2026-12-20 (UTC write day) heartbeat, interval 4: 2 point(s) observed",
	} {
		if !strings.Contains(msg, want) {
			t.Fatalf("refusal lacks %q:\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "secret-event-from-a-client") {
		t.Fatalf("refusal prints a client-supplied event name:\n%s", msg)
	}
	if strings.Join(*ran, ",") != qMax+","+qSampled {
		t.Fatalf("queries run %v, want the gate then the detail only", *ran)
	}
}

// The detail query only explains a refusal; when it fails or finds nothing,
// the refusal stands and says the detail could not be read.
func TestSamplingRefusalStandsWithoutItsDetail(t *testing.T) {
	for name, tc := range map[string]struct {
		body []byte
		fail bool
	}{"failed": {fail: true}, "empty": {body: []byte("")}} {
		t.Run(name, func(t *testing.T) {
			stubAE(t, map[string][]byte{qMax: []byte(`{"m":10}`), qSampled: tc.body}, map[string]bool{qSampled: tc.fail})
			_, err := readAnalyticsEngine(context.Background(), "token", "2026-12-14", "2026-12-20")
			if err == nil || !strings.Contains(err.Error(), "would not be exact") || !strings.Contains(err.Error(), "the sampled days could not be read") {
				t.Fatalf("got %v", err)
			}
		})
	}
}

// A clean gate runs no detail query.
func TestCleanGateRunsNoDetailQuery(t *testing.T) {
	ran := stubAE(t, map[string][]byte{
		qMax:      []byte(`{"m":1}`),
		qRows:     []byte(""),
		"count()": []byte(""),
	}, nil)
	if _, err := readAnalyticsEngine(context.Background(), "token", "2026-12-14", "2026-12-20"); err != nil {
		t.Fatalf("clean dataset refused: %v", err)
	}
	for _, q := range *ran {
		if q == qSampled {
			t.Fatal("the detail query ran although the gate was clean")
		}
	}
}

// Sampled usage rows in the window are refused with every usage day and
// interval named, counts only.
func TestSampledUsageRowsNameTheirDays(t *testing.T) {
	rows := []byte(`{"install":"a","day":"2026-12-15","nonce":"n1","usage":"u","si":10}
{"install":"b","day":"2026-12-15","nonce":"n2","usage":"u","si":10}
{"install":"c","day":"2026-12-16","nonce":"n3","usage":"u","si":4}
{"install":"d","day":"2026-12-17","nonce":"n4","usage":"u","si":1}
`)
	_, err := decodeAE(rows, []byte(""))
	if err == nil {
		t.Fatal("sampled rows were read as exact")
	}
	msg := err.Error()
	for _, want := range []string{
		"usage day 2026-12-15, interval 10: 2 row(s) observed",
		"usage day 2026-12-16, interval 4: 1 row(s) observed",
	} {
		if !strings.Contains(msg, want) {
			t.Fatalf("refusal lacks %q:\n%s", want, msg)
		}
	}
	for _, id := range []string{`"a"`, "n1", "install a"} {
		if strings.Contains(msg, id) {
			t.Fatalf("refusal names an install or nonce (%s):\n%s", id, msg)
		}
	}
}
