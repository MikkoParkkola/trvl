package main

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/telemetry"
)

// validBody is a well-formed heartbeat matching the wire contract exactly.
const validBody = `{"project":"trvl","event":"heartbeat","version":"1.2.3","runtime":"linux/amd64/go1.26.4","install_id":"deadbeef"}`

// TestServeHTTP_Validation covers every accept/reject path of the collector.
func TestServeHTTP_Validation(t *testing.T) {
	cases := []struct {
		name        string
		method      string
		contentType string
		body        string
		wantStatus  int
	}{
		{
			name:        "happy path returns 204",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        validBody,
			wantStatus:  http.StatusNoContent,
		},
		{
			name:        "install day and machine id are accepted",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        `{"project":"trvl","event":"heartbeat","version":"1.2.3","runtime":"linux/amd64/go1.26.9","install_id":"abc","install_date":"2026-11-12","machine_id":"0123456789abcdef0123456789abcdef"}`,
			wantStatus:  http.StatusNoContent,
		},
		{
			name:        "empty install day and machine id are accepted",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        `{"project":"trvl","event":"heartbeat","version":"1.2.3","runtime":"x","install_date":"","machine_id":""}`,
			wantStatus:  http.StatusNoContent,
		},
		{
			name:        "null install day and machine id are accepted",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        `{"project":"trvl","event":"heartbeat","version":"1.2.3","runtime":"x","install_date":null,"machine_id":null}`,
			wantStatus:  http.StatusNoContent,
		},
		{
			name:        "a two-digit-year install day is accepted, as by the Worker",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        `{"project":"trvl","event":"heartbeat","version":"1.2.3","runtime":"x","install_date":"0050-01-01"}`,
			wantStatus:  http.StatusNoContent,
		},
		{
			name:        "the year-0 leap day is accepted, as by the Worker",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        `{"project":"trvl","event":"heartbeat","version":"1.2.3","runtime":"x","install_date":"0000-02-29"}`,
			wantStatus:  http.StatusNoContent,
		},
		{
			name:        "an install day with a trailing newline is rejected",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        `{"project":"trvl","event":"heartbeat","version":"1.2.3","runtime":"x","install_date":"2026-11-20\n"}`,
			wantStatus:  http.StatusBadRequest,
		},
		{
			name:        "an impossible install day is rejected",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        `{"project":"trvl","event":"heartbeat","version":"1.2.3","runtime":"x","install_date":"2026-02-30"}`,
			wantStatus:  http.StatusBadRequest,
		},
		{
			name:        "a malformed machine id is rejected",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        `{"project":"trvl","event":"heartbeat","version":"1.2.3","runtime":"x","machine_id":"0123456789ABCDEF0123456789ABCDEF"}`,
			wantStatus:  http.StatusBadRequest,
		},
		{
			name:        "content type with charset is accepted",
			method:      http.MethodPost,
			contentType: "application/json; charset=utf-8",
			body:        validBody,
			wantStatus:  http.StatusNoContent,
		},
		{
			name:        "wrong method rejected",
			method:      http.MethodGet,
			contentType: "application/json",
			body:        validBody,
			wantStatus:  http.StatusMethodNotAllowed,
		},
		{
			name:        "wrong content type rejected",
			method:      http.MethodPost,
			contentType: "text/plain",
			body:        validBody,
			wantStatus:  http.StatusUnsupportedMediaType,
		},
		{
			name:        "missing content type rejected",
			method:      http.MethodPost,
			contentType: "",
			body:        validBody,
			wantStatus:  http.StatusUnsupportedMediaType,
		},
		{
			name:        "oversize body rejected",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        `{"project":"trvl","event":"heartbeat","version":"` + strings.Repeat("x", maxPayloadSize) + `"}`,
			wantStatus:  http.StatusRequestEntityTooLarge,
		},
		{
			name:        "unknown field rejected as identity leak",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        `{"project":"trvl","event":"heartbeat","version":"1.2.3","ip":"203.0.113.7"}`,
			wantStatus:  http.StatusBadRequest,
		},
		{
			name:        "malformed json rejected",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        `{"project":"trvl",`,
			wantStatus:  http.StatusBadRequest,
		},
		{
			name:        "missing required field rejected",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        `{"version":"1.2.3","runtime":"linux/amd64/go1.26.4"}`,
			wantStatus:  http.StatusBadRequest,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var sink bytes.Buffer
			srv := httptest.NewServer(newCollector(&sink))
			defer srv.Close()

			req, err := http.NewRequest(tc.method, srv.URL, strings.NewReader(tc.body))
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}

			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("do request: %v", err)
			}
			defer func() { _ = resp.Body.Close() }()

			if resp.StatusCode != tc.wantStatus {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.wantStatus)
			}

			// Only the happy paths may persist anything.
			if tc.wantStatus != http.StatusNoContent && sink.Len() != 0 {
				t.Fatalf("rejected request must not persist, got %q", sink.String())
			}
		})
	}
}

// TestServeHTTP_PersistsToFile proves an accepted heartbeat is appended to the
// NDJSON file with exactly the wire-contract fields and nothing else.
func TestServeHTTP_PersistsToFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "heartbeats.ndjson")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("open file: %v", err)
	}
	defer func() { _ = f.Close() }()

	srv := httptest.NewServer(newCollector(f))
	defer srv.Close()

	// Send two heartbeats to confirm append semantics (one record per line).
	bodies := []string{
		validBody,
		`{"project":"trvl","event":"heartbeat","version":"9.9.9","runtime":"darwin/arm64/go1.26.4","install_id":"cafef00d"}`,
	}
	for _, b := range bodies {
		resp, err := http.Post(srv.URL, "application/json", strings.NewReader(b))
		if err != nil {
			t.Fatalf("post: %v", err)
		}
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("status = %d, want 204", resp.StatusCode)
		}
		_ = resp.Body.Close()
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}

	var lines []string
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		if line := sc.Text(); line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) != 2 {
		t.Fatalf("got %d NDJSON lines, want 2: %q", len(lines), string(data))
	}

	// First record must round-trip to exactly the sent fields.
	var got heartbeat
	if err := json.Unmarshal([]byte(lines[0]), &got); err != nil {
		t.Fatalf("unmarshal stored line: %v", err)
	}
	want := heartbeat{
		Project:   "trvl",
		Event:     "heartbeat",
		Version:   "1.2.3",
		Runtime:   "linux/amd64/go1.26.4",
		InstallID: "deadbeef",
	}
	if got != want {
		t.Fatalf("stored record = %+v, want %+v", got, want)
	}

	// Defense in depth: the stored line must contain only allowed keys.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(lines[0]), &raw); err != nil {
		t.Fatalf("unmarshal stored line to map: %v", err)
	}
	for k := range raw {
		if !allowedFields[k] {
			t.Fatalf("stored record leaked field %q", k)
		}
	}
}

// TestSharedContractCorpus runs workers/heartbeat/contract.json, the same file
// the Worker tests run. Each row gives a body, the status, and for a 204 the
// stored fields (an unsent field is the empty string).
func TestSharedContractCorpus(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "workers", "heartbeat", "contract.json"))
	if err != nil {
		t.Fatalf("read corpus: %v", err)
	}
	var rows []struct {
		Name string `json:"name"`
		Body string `json:"body"`

		// Hex is raw body bytes; it replaces Body when set.
		Hex string `json:"hex"`

		// ContentType defaults to application/json.
		ContentType string `json:"content_type"`

		Status int `json:"status"`

		// BodyCode, when set, is the whole response body byte for byte, newline
		// included: a longer body that merely starts with it does not match.
		BodyCode string `json:"body_code"`

		// Record is optional on a 204: a row that only pins the status omits it.
		Record *heartbeat `json:"record"`

		// Stored, when set, is exactly the fields a usage report must store.
		Stored map[string]string `json:"stored"`
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		t.Fatalf("parse corpus: %v", err)
	}
	if len(rows) == 0 {
		t.Fatal("corpus is empty")
	}
	for _, row := range rows {
		t.Run(row.Name, func(t *testing.T) {
			raw := []byte(expandRepeats(row.Body))
			if row.Hex != "" {
				var err error
				if raw, err = hex.DecodeString(expandRepeats(row.Hex)); err != nil {
					t.Fatalf("bad hex: %v", err)
				}
			}
			contentType := row.ContentType
			if contentType == "" {
				contentType = "application/json"
			}
			var sink bytes.Buffer
			req := httptest.NewRequest(http.MethodPost, "/v1/heartbeat", bytes.NewReader(raw))
			req.Header.Set("Content-Type", contentType)
			rec := httptest.NewRecorder()
			c := newCollector(&sink)
			c.now = func() time.Time { return fixedNow }
			c.ServeHTTP(rec, req)
			if rec.Code != row.Status {
				t.Fatalf("status = %d, want %d", rec.Code, row.Status)
			}
			if row.BodyCode != "" {
				if got := rec.Body.String(); got != row.BodyCode {
					t.Fatalf("body = %q, want exactly %q", got, row.BodyCode)
				}
			}
			if row.Status != http.StatusNoContent {
				if sink.Len() != 0 {
					t.Fatalf("rejected body must not persist, got %q", sink.String())
				}
				return
			}
			if row.Stored != nil {
				var line map[string]string
				if err := json.Unmarshal(sink.Bytes(), &line); err != nil {
					t.Fatalf("stored line is not a flat string object: %v", err)
				}
				want := make(map[string]string, len(row.Stored))
				for key, value := range row.Stored {
					want[key] = expandRepeats(value)
				}
				if !reflect.DeepEqual(line, want) {
					t.Fatalf("stored = %v, want exactly %v", line, want)
				}
			}
			var got heartbeat
			if err := json.Unmarshal(sink.Bytes(), &got); err != nil {
				t.Fatalf("stored line: %v", err)
			}
			if row.Record != nil && got != *row.Record {
				t.Fatalf("stored = %+v, want %+v", got, row.Record)
			}
		})
	}
}

// repeatToken is the corpus's `{{unit*N}}` spelling of a long run, and
// dayToken its `{{today}}`, `{{today-3}}`, `{{today+1}}` spelling of a UTC day
// relative to fixedNow, the clock the collector is given in these tests.
var (
	repeatToken = regexp.MustCompile(`\{\{([^{}]+?)\*(\d+)\}\}`)
	dayToken    = regexp.MustCompile(`\{\{today([+-]\d+)?\}\}`)
	fixedNow    = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
)

// expandRepeats writes out each `{{unit*N}}` as unit repeated N times, so a
// row can sit exactly on a size limit without carrying thousands of characters,
// and each day token as a calendar day.
func expandRepeats(s string) string {
	s = repeatToken.ReplaceAllStringFunc(s, func(m string) string {
		parts := repeatToken.FindStringSubmatch(m)
		n, _ := strconv.Atoi(parts[2])
		return strings.Repeat(parts[1], n)
	})
	return dayToken.ReplaceAllStringFunc(s, func(m string) string {
		offset := 0
		if parts := dayToken.FindStringSubmatch(m); parts[1] != "" {
			offset, _ = strconv.Atoi(parts[1])
		}
		return fixedNow.AddDate(0, 0, offset).Format("2006-01-02")
	})
}

// TestUsageReportIsStored proves an accepted usage report reaches the output
// with its three usage fields, and carries no place.
func TestUsageReportIsStored(t *testing.T) {
	var sink bytes.Buffer
	c := newCollector(&sink)
	c.now = func() time.Time { return fixedNow }
	body := `{"project":"trvl","event":"usage","install_id":"0123456789abcdef0123456789abcdef","usage_day":"2026-12-09","usage_nonce":"0123456789abcdef","usage":"search_flights:3:1:1","version":"9.9.9","runtime":"linux/amd64/go1"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/heartbeat", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	c.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	var got heartbeat
	if err := json.Unmarshal(sink.Bytes(), &got); err != nil {
		t.Fatalf("stored line: %v", err)
	}
	want := heartbeat{
		Project:    "trvl",
		Event:      "usage",
		InstallID:  "0123456789abcdef0123456789abcdef",
		UsageDay:   "2026-12-09",
		UsageNonce: "0123456789abcdef",
		Usage:      "search_flights:3:1:1",
	}
	if got != want {
		t.Fatalf("stored = %+v, want %+v", got, want)
	}
	// A usage record is the six fields only: the caller's version and runtime
	// are not stored.
	if line := sink.String(); strings.Contains(line, "9.9.9") || strings.Contains(line, "linux") {
		t.Fatalf("usage record stored the caller's version or runtime: %q", line)
	}
}

// TestApprovedCapabilitiesAreTheSharedFile checks the one capabilities.json
// (internal/telemetry) that this receiver reads and the Worker imports: 73
// capabilities plus other, no repeats, and the receiver approves exactly those.
func TestApprovedCapabilitiesAreTheSharedFile(t *testing.T) {
	names := telemetry.UsageCapabilities()
	if len(names) != 74 {
		t.Fatalf("capabilities.json has %d names, want 73 plus other", len(names))
	}
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] {
			t.Fatalf("capabilities.json repeats %q", name)
		}
		seen[name] = true
		if !telemetry.ApprovedCapability(name) {
			t.Fatalf("receiver does not approve %q, which the file lists", name)
		}
	}
	if !seen["other"] {
		t.Fatal("capabilities.json must list other")
	}
	if telemetry.ApprovedCapability("not_a_tool") {
		t.Fatal("receiver approves a name the file does not list")
	}
}

// TestReferenceReceiverMatchesWorkerContract locks the claim in this file's
// comment: this binary is the reference receiver, and the Worker in
// workers/heartbeat accepts the same posts. The two copies of the field list
// and the payload cap have to stay the same list.
func TestReferenceReceiverMatchesWorkerContract(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("read main.go: %v", err)
	}
	comment := string(src)
	if !strings.Contains(comment, "reference receiver") || !strings.Contains(comment, "workers/heartbeat") {
		t.Fatal("collector comment must name this binary as the reference receiver and workers/heartbeat as the production receiver")
	}

	worker, err := os.ReadFile(filepath.Join("..", "..", "workers", "heartbeat", "src", "index.js"))
	if err != nil {
		t.Fatalf("read worker: %v", err)
	}
	js := string(worker)
	if !strings.Contains(js, "export const MAX_PAYLOAD = 2048") {
		t.Fatal("worker payload cap is not 2048")
	}
	if maxPayloadSize != 2048 {
		t.Fatalf("reference payload cap = %d, want 2048", maxPayloadSize)
	}
	match := regexp.MustCompile(`const ALLOWED = \[([^\]]+)\]`).FindStringSubmatch(js)
	if match == nil {
		t.Fatal("worker ALLOWED list not found")
	}
	var workerFields []string
	for _, part := range strings.Split(match[1], ",") {
		field := strings.Trim(strings.TrimSpace(part), `"`)
		if field != "" {
			workerFields = append(workerFields, field)
		}
	}
	if len(workerFields) != len(allowedFields) {
		t.Fatalf("worker allows %v, reference allows %d fields", workerFields, len(allowedFields))
	}
	for _, field := range workerFields {
		if !allowedFields[field] {
			t.Fatalf("worker allows %q, which the reference collector rejects", field)
		}
	}
}

// TestUsageProjectGate locks the per-project usage gate: trvl reports the
// shared approved list, nowifi reports exactly its generated technique list,
// and any other project may not report usage at all. Before this gate the
// receiver accepted trvl only, silently dropping every nowifi heartbeat
// report.
func TestUsageProjectGate(t *testing.T) {
	post := func(t *testing.T, c *collector, body string) int {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/v1/heartbeat", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		c.ServeHTTP(rec, req)
		return rec.Code
	}
	usageBody := func(project, usage string) string {
		return `{"project":"` + project + `","event":"usage","install_id":"0123456789abcdef0123456789abcdef","usage_day":"2026-12-10","usage_nonce":"0123456789abcdef","usage":"` + usage + `"}`
	}
	c := newCollector(&bytes.Buffer{})
	c.now = func() time.Time { return fixedNow }
	tests := []struct {
		name   string
		body   string
		status int
	}{
		{"nowifi reports its technique", usageBody("nowifi", "ipv6_bypass:4:0:1"), http.StatusNoContent},
		{"nowifi reports several techniques", usageBody("nowifi", "ipv6_bypass:4:0:1,mac_clone_idle:2:0:0"), http.StatusNoContent},
		{"trvl keeps the shared list", usageBody("trvl", "search_flights:3:1:1"), http.StatusNoContent},
		{"nowifi may not report trvl-only capabilities", usageBody("nowifi", "search_flights:1:0:0"), http.StatusUnprocessableEntity},
		{"an unknown project may not report usage", usageBody("hubble", "ipv6_bypass:1:0:0"), http.StatusUnprocessableEntity},
	}
	for _, tc := range tests {
		if got := post(t, c, tc.body); got != tc.status {
			t.Errorf("%s: status = %d, want %d", tc.name, got, tc.status)
		}
	}
}
