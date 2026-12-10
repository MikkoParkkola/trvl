// Command trvl-telemetry is the reference receiver for the trvl CLI daily
// heartbeat (MIK-6565). The production receiver is the Worker in
// workers/heartbeat. This standalone binary accepts the same POSTs, validates
// them against the exact wire contract, and appends each accepted heartbeat
// to a newline-delimited JSON (NDJSON) file.
//
// Privacy is the whole point: the collector stores only the documented payload
// fields. It never records the client IP, hostname, User-Agent, or any other
// request header — there is no code path that reads them.
package main

import (
	"encoding/json"
	"flag"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// maxPayloadSize mirrors the client cap (internal/telemetry/heartbeat.go). A
// body larger than this is rejected before any parsing.
const maxPayloadSize = 2048

// allowedFields is the entire wire contract, mirroring the `allowed` map in
// internal/telemetry/heartbeat_test.go. Any key outside this set is rejected as
// a possible identity leak — the collector persists only these fields.
var allowedFields = map[string]bool{
	"project":      true,
	"event":        true,
	"version":      true,
	"runtime":      true,
	"install_id":   true,
	"install_date": true,
	"machine_id":   true,
	"usage_day":    true,
	"usage_nonce":  true,
	"usage":        true,
}

// heartbeat is the only shape the collector accepts or stores. It carries no
// IP, host, or identity field by construction.
type heartbeat struct {
	Project   string `json:"project"`
	Event     string `json:"event"`
	Version   string `json:"version"`
	Runtime   string `json:"runtime"`
	InstallID string `json:"install_id,omitempty"`
	// Optional. Missing, null, or empty means not sent, as in the Worker; any
	// other value must be valid.
	InstallDate string `json:"install_date,omitempty"`
	MachineID   string `json:"machine_id,omitempty"`
	// Only on event "usage": the UTC day counted, the sending process's nonce,
	// and the per-capability counts for that day.
	UsageDay   string `json:"usage_day,omitempty"`
	UsageNonce string `json:"usage_nonce,omitempty"`
	Usage      string `json:"usage,omitempty"`
}

// approvedCapabilities is the set of capability names a usage report may carry,
// a copy of workers/heartbeat/capabilities.json that a test keeps in step.
var approvedCapabilities = capabilitySet(
	"add_booking", "add_trip_leg", "arbitrage_report", "assess_trip", "build_profile",
	"calculate_points_value", "calculate_trip_cost", "check_visa", "check_watches",
	"coalesce_trip", "configure_provider", "create_trip", "destination_info",
	"detect_accommodation_hacks", "detect_travel_hacks", "export_ics", "find_interactive",
	"find_trip_window", "get_baggage_rules", "get_preferences", "get_trip", "get_weather",
	"hotel_prices", "hotel_reviews", "hotel_rooms", "interview_trip",
	"list_opportunity_watches", "list_providers", "list_trips", "list_watches",
	"local_events", "lookup_airports", "mark_trip_booked", "nearby_places",
	"onboard_profile", "optimize_booking", "optimize_multi_city", "optimize_nested_rt",
	"optimize_trip_dates", "other", "plan_flight_bundle", "plan_journey",
	"plan_multimodal", "plan_natural", "plan_trip", "provider_health", "remove_provider",
	"search_accommodations", "search_airport_transfers", "search_awards", "search_cars",
	"search_dates", "search_deals", "search_flights", "search_ground",
	"search_hidden_city", "search_hotel_by_name", "search_hotels",
	"search_hotels_with_details", "search_lounges", "search_natural",
	"search_restaurants", "search_route", "suggest_dates", "suggest_providers",
	"test_provider", "travel_guide", "travel_nudges", "trip_workspace",
	"update_preferences", "watch_opportunities", "watch_price",
	"watch_room_availability", "weekend_getaway",
)

func capabilitySet(names ...string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, name := range names {
		set[name] = true
	}
	return set
}

// usageInvalid is the exact response body, with no trailing newline, that marks
// a usage report as permanently unacceptable.
const usageInvalid = "usage_invalid"

// usageKeys are the three fields that belong to event "usage" alone.
var usageKeys = []string{"usage_day", "usage_nonce", "usage"}

// usageRecord is what a usage report stores: six fields, never the caller's
// version or runtime.
type usageRecord struct {
	Project    string `json:"project"`
	Event      string `json:"event"`
	InstallID  string `json:"install_id"`
	UsageDay   string `json:"usage_day"`
	UsageNonce string `json:"usage_nonce"`
	Usage      string `json:"usage"`
}

// isStringOrNull reports whether a raw JSON value is a string or null.
func isStringOrNull(value json.RawMessage) bool {
	return string(value) == "null" || (len(value) > 0 && value[0] == '"')
}

// usageRejected answers 422 with exactly usageInvalid: the one response a
// sender treats as final, because the report breaks a usage rule.
func usageRejected(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusUnprocessableEntity)
	_, _ = io.WriteString(w, usageInvalid)
}

var (
	usageNoncePattern = regexp.MustCompile(`^[0-9a-f]{16}$`)
	usageCountPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,4})$`)
)

// maxUsageCount is the largest per-capability count a report may carry.
const maxUsageCount = 99999

// validUsageFields applies the usage rules. A usage event needs project trvl,
// a 32-character lowercase hex install id (the id trvl itself mints), a nonce,
// a day no more than 15 days old and no more than 1 day ahead of now (the slack
// absorbs a receiver clock that runs behind), and a usage string of approved
// capabilities. Any other event must carry none of the three usage keys,
// whatever their values: present means rejected.
func validUsageFields(hb heartbeat, keyPresent bool, now time.Time) bool {
	if hb.Event != "usage" {
		return !keyPresent
	}
	if hb.Project != "trvl" || !machineIDPattern.MatchString(hb.InstallID) ||
		!usageNoncePattern.MatchString(hb.UsageNonce) || !validDay(hb.UsageDay) {
		return false
	}
	day, _ := time.Parse("2006-01-02", hb.UsageDay)
	today := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	if day.Before(today.AddDate(0, 0, -15)) || day.After(today.AddDate(0, 0, 1)) {
		return false
	}
	return validUsageEntries(hb.Usage)
}

// validUsageEntries checks `capability:calls:empty:errors` entries separated by
// commas: approved names, each at most once, integers 0..99999 with no sign or
// leading zero, calls at least 1, and empty plus errors no more than calls.
func validUsageEntries(usage string) bool {
	if usage == "" {
		return false
	}
	seen := map[string]bool{}
	for _, entry := range strings.Split(usage, ",") {
		parts := strings.Split(entry, ":")
		if len(parts) != 4 || !approvedCapabilities[parts[0]] || seen[parts[0]] {
			return false
		}
		seen[parts[0]] = true
		var n [3]int
		for i, text := range parts[1:] {
			if !usageCountPattern.MatchString(text) {
				return false
			}
			n[i], _ = strconv.Atoi(text)
		}
		calls, empty, errs := n[0], n[1], n[2]
		if calls < 1 || calls > maxUsageCount || empty > calls || errs > calls || empty+errs > calls {
			return false
		}
	}
	return true
}

var machineIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// validDay accepts a real calendar day in the 2006-01-02 layout, nothing else.
func validDay(value string) bool {
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

// collector accepts heartbeats and appends accepted ones to out.
//
// ponytail: NDJSON append is the right amount of machinery for a daily,
// low-volume, single-writer heartbeat — one record per install per day. Move to
// a real store (object storage, a columnar warehouse) only if volume warrants;
// until then a flat append-only file is auditable, greppable, and dependency-free.
type collector struct {
	mu  sync.Mutex
	out io.Writer
	// now is the clock the usage day is checked against; tests replace it.
	now func() time.Time
}

func newCollector(out io.Writer) *collector {
	return &collector{out: out, now: time.Now}
}

// ServeHTTP validates the request against the wire contract and persists it.
// Each failure mode maps to the narrowest correct HTTP status; success is 204.
// No request metadata (remote address, headers beyond Content-Type) is read.
func (c *collector) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Content-Type must be application/json; tolerate a charset parameter.
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		http.Error(w, "unsupported media type", http.StatusUnsupportedMediaType)
		return
	}

	// Cap the read at one byte over the limit so we can detect oversize without
	// buffering an unbounded body.
	body, err := io.ReadAll(io.LimitReader(r.Body, maxPayloadSize+1))
	if err != nil {
		http.Error(w, "read error", http.StatusBadRequest)
		return
	}
	if len(body) > maxPayloadSize {
		http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
		return
	}

	// Identity-leak guard: decode generically first and reject any field outside
	// the allowed set. This also catches malformed JSON. Malformed UTF-8 is
	// refused here: encoding/json would silently turn it into U+FFFD, while the
	// Worker's decoder refuses it, and both must agree.
	if !utf8.Valid(body) {
		http.Error(w, "malformed json", http.StatusBadRequest)
		return
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		http.Error(w, "malformed json", http.StatusBadRequest)
		return
	}
	for k := range raw {
		if !allowedFields[k] {
			http.Error(w, "unexpected field", http.StatusBadRequest)
			return
		}
	}

	// Read each field from the same last-value-wins map the Worker uses
	// (JSON.parse): a duplicate key keeps its last value, and a null or absent
	// key means not sent. Decoding the body straight into the struct would keep
	// an earlier string when a later duplicate is null. Re-encoding the map
	// drops the duplicates, so the struct decode below sees one value per key.
	// workers/heartbeat/contract.json pins this.
	deduped, err := json.Marshal(raw)
	if err != nil {
		http.Error(w, "malformed json", http.StatusBadRequest)
		return
	}
	// A usage field of the wrong type is a usage rule failure, not malformed
	// JSON: the body parsed, and the report will never be acceptable.
	usageKeyPresent := false
	for _, key := range usageKeys {
		value, ok := raw[key]
		if !ok {
			continue
		}
		usageKeyPresent = true
		if !isStringOrNull(value) {
			usageRejected(w)
			return
		}
	}
	var hb heartbeat
	if err := json.Unmarshal(deduped, &hb); err != nil {
		http.Error(w, "malformed json", http.StatusBadRequest)
		return
	}
	if hb.Project == "" || hb.Event == "" {
		http.Error(w, "missing required field", http.StatusBadRequest)
		return
	}
	if (hb.InstallDate != "" && !validDay(hb.InstallDate)) || (hb.MachineID != "" && !machineIDPattern.MatchString(hb.MachineID)) {
		http.Error(w, "malformed json", http.StatusBadRequest)
		return
	}
	if !validUsageFields(hb, usageKeyPresent, c.now()) {
		usageRejected(w)
		return
	}

	var record any = hb
	if hb.Event == "usage" {
		// A usage record is these six fields and nothing the caller adds.
		record = usageRecord{
			Project:    hb.Project,
			Event:      hb.Event,
			InstallID:  hb.InstallID,
			UsageDay:   hb.UsageDay,
			UsageNonce: hb.UsageNonce,
			Usage:      hb.Usage,
		}
	}
	if err := c.append(record); err != nil {
		// Log the failure without any client identity.
		log.Printf("telemetry: append failed: %v", err)
		http.Error(w, "storage error", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// append writes one canonical NDJSON line. Re-marshaling the typed struct (not
// the raw body) guarantees only allowed fields ever reach disk.
func (c *collector) append(record any) error {
	line, err := json.Marshal(record)
	if err != nil {
		return err
	}
	line = append(line, '\n')

	c.mu.Lock()
	defer c.mu.Unlock()
	_, err = c.out.Write(line)
	return err
}

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	out := flag.String("out", "heartbeats.ndjson", "NDJSON output file for accepted heartbeats")
	flag.Parse()

	f, err := os.OpenFile(*out, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		log.Fatalf("telemetry: open output: %v", err)
	}
	defer func() { _ = f.Close() }()

	mux := http.NewServeMux()
	mux.Handle("/v1/heartbeat", newCollector(f))

	srv := &http.Server{
		Addr:              *addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("telemetry collector listening on %s, appending to %s", *addr, *out)
	if err := srv.ListenAndServe(); err != nil {
		log.Fatalf("telemetry: server: %v", err)
	}
}
