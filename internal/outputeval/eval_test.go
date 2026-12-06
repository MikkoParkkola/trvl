package outputeval

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type evalCase struct {
	File string             `json:"file"`
	Kind string             `json:"kind"`
	Exit int                `json:"exit"`
	Want map[string]verdict `json:"want"`
}

// knownKinds are the commands the collection covers. An unknown kind would
// make C2 and C3 silently n/a and inflate the score, so the scorer refuses it.
var knownKinds = map[string]bool{
	"flights": true, "hotels": true, "ground": true, "route": true,
	"deals": true, "destination": true, "weekend": true, "explore": true,
}

// TestOutputEval checks each real capture gets exactly the verdicts recorded
// before the checks were written. Failing captures are detection controls.
func TestOutputEval(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []evalCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no cases")
	}
	// Every capture in testdata is listed exactly once.
	files, _ := filepath.Glob(filepath.Join("testdata", "*.json"))
	listed := map[string]int{}
	for _, tc := range cases {
		if tc.File != filepath.Base(tc.File) {
			t.Errorf("case file %q must be a bare file name", tc.File)
		}
		listed[tc.File]++
	}
	for _, f := range files {
		if b := filepath.Base(f); b != "cases.json" && listed[b] != 1 {
			t.Errorf("testdata/%s listed %d times in cases.json, want 1", b, listed[b])
		}
	}
	for _, tc := range cases {
		t.Run(tc.File, func(t *testing.T) {
			out, err := os.ReadFile(filepath.Join("testdata", tc.File))
			if err != nil {
				t.Fatal(err)
			}
			got := evaluate(capture{Kind: tc.Kind, Exit: tc.Exit, Stdout: out})
			for _, id := range []string{"c1", "c2", "c3", "c4"} {
				if got[id].V != tc.Want[id] {
					t.Errorf("%s = %s (%s), want %s", id, got[id].V, got[id].Reason, tc.Want[id])
				}
			}
		})
	}
}

// TestChecksPassFixedShapes gives each check a passing counterpart, so no
// check can satisfy the controls by failing everything.
func TestChecksPassFixedShapes(t *testing.T) {
	cases := []struct {
		name, check string
		c           capture
	}{
		{"failed command with JSON error", "c1", capture{"weekend", 1, []byte(`{"success":false,"error":"google refused further requests"}`)}},
		{"route with surfaced failure", "c2", capture{"route", 0, []byte(`{"success":false,"count":0,"error":"no routes: db failed","provider_statuses":[{"id":"db","status":"failed"}]}`)}},
		{"genuine no-match", "c2", capture{"route", 0, []byte(`{"success":true,"count":0,"provider_statuses":[{"id":"db","status":"checked_no_hit"}]}`)}},
		{"euro deal read", "c3", capture{"deals", 0, []byte(`{"deals":[{"title":"Flights from Paris to Rome for €57","price":57,"currency":"EUR"}]}`)}},
		{"unpriced labelled", "c4", capture{"ground", 0, []byte(`{"routes":[{"price":0,"price_provenance":"unavailable"},{"price":12,"price_provenance":"live"}]}`)}},
		{"thousands separator read", "c3", capture{"deals", 0, []byte(`{"deals":[{"title":"Bali from €1,299","price":1299,"currency":"EUR"}]}`)}},
		{"ISO code offer read", "c3", capture{"deals", 0, []byte(`{"deals":[{"title":"Hotel for EUR 59","price":59,"currency":"EUR"}]}`)}},
		{"decimal amount read", "c3", capture{"deals", 0, []byte(`{"deals":[{"title":"Bus from £7.50","price":7.5,"currency":"GBP"}]}`)}},
		{"underscore id named alone", "c2", capture{"flights", 0, []byte(`{"flights":[],"error":"google_flights refused","provider_statuses":[{"id":"google_flights","status":"rate_limited"}]}`)}},
		{"huge number in an unchecked field", "c1", capture{"destination", 0, []byte(`{"population":1e400}`)}},
		{"capitalised From read", "c3", capture{"deals", 0, []byte(`{"deals":[{"title":"From €468: Germany to Taiwan","price":468,"currency":"EUR"}]}`)}},
		{"space-grouped amount read", "c3", capture{"deals", 0, []byte(`{"deals":[{"title":"Bali from EUR 1 299","price":1299,"currency":"EUR"}]}`)}},
		{"shorter id named next to a longer one", "c2", capture{"ground", 0, []byte(`{"routes":[],"error":"eurostar snapped offline","provider_statuses":[{"id":"eurostar","status":"failed"},{"id":"eurostar snap","status":"ok"}]}`)}},
	}
	for _, tc := range cases {
		if r := evaluate(tc.c)[tc.check]; r.V != pass {
			t.Errorf("%s: %s = %s (%s), want pass", tc.name, tc.check, r.V, r.Reason)
		}
	}
}

// TestChecksCatchBrokenShapes flips each property and expects a fail.
func TestChecksCatchBrokenShapes(t *testing.T) {
	cases := []struct {
		name, check string
		c           capture
	}{
		{"failed command, empty JSON object", "c1", capture{"weekend", 1, []byte(`{}`)}},
		{"failed command, null", "c1", capture{"weekend", 1, []byte(`null`)}},
		{"failed provider not surfaced", "c2", capture{"flights", 0, []byte(`{"flights":[],"provider_statuses":[{"id":"kiwi","status":"timeout"}],"completeness":{"missing":[]}}`)}},
		{"deal price wrong currency", "c3", capture{"deals", 0, []byte(`{"deals":[{"title":"Hotel in Porto for €59/double","price":59,"currency":"GBP"}]}`)}},
		{"null price without label", "c4", capture{"hotels", 0, []byte(`{"hotels":[{"price":null}]}`)}},
		{"estimated at zero", "c4", capture{"hotels", 0, []byte(`{"hotels":[{"price":0,"price_provenance":"estimated"}]}`)}},
		{"empty status list", "c2", capture{"route", 0, []byte(`{"success":true,"count":0,"provider_statuses":[]}`)}},
		{"provider id only inside another word", "c2", capture{"ground", 0, []byte(`{"routes":[],"error":"feedback unavailable","provider_statuses":[{"id":"db","status":"failed"}]}`)}},
		{"invalid JSON from a successful command", "c1", capture{"flights", 0, []byte(`{"flights":[`)}},
		{"search output not an object", "c2", capture{"flights", 0, []byte(`[]`)}},
		{"search output null", "c2", capture{"hotels", 0, []byte(`null`)}},
		{"status entry without id", "c2", capture{"ground", 0, []byte(`{"routes":[],"error":"x failed","provider_statuses":[{"id":"","status":"failed"}]}`)}},
		{"null status entry", "c2", capture{"ground", 0, []byte(`{"routes":[],"provider_statuses":[null]}`)}},
		{"longer id named, shorter one not", "c2", capture{"ground", 0, []byte(`{"routes":[],"error":"eurostar snap failed","provider_statuses":[{"id":"eurostar","status":"failed"},{"id":"eurostar snap","status":"failed"}]}`)}},
		{"trailing data after the JSON", "c1", capture{"flights", 0, []byte(`{"flights":[]} {"extra":1}`)}},
		{"stray closing brace after the JSON", "c1", capture{"flights", 0, []byte(`{"flights":[]}}`)}},
		{"whitespace-padded status", "c2", capture{"ground", 0, []byte(`{"routes":[],"provider_statuses":[{"id":"db","status":"timeout "}]}`)}},
		{"unknown status not surfaced", "c2", capture{"ground", 0, []byte(`{"routes":[],"provider_statuses":[{"id":"db","status":"quarantined"}]}`)}},
		{"partial amount before a unit", "c3", capture{"deals", 0, []byte(`{"deals":[{"title":"Rome hotel from £49.99pp","price":49,"currency":"GBP"}]}`)}},
		{"id inside a longer snake_case token", "c2", capture{"flights", 0, []byte(`{"flights":[],"error":"google_flights_cache failed","provider_statuses":[{"id":"google_flights","status":"failed"}]}`)}},
		{"wrong amount, right currency", "c3", capture{"deals", 0, []byte(`{"deals":[{"title":"Rome for €57","price":75,"currency":"EUR"}]}`)}},
		{"price as a string", "c3", capture{"deals", 0, []byte(`{"deals":[{"title":"Rome for €57","price":"57","currency":"EUR"}]}`)}},
		{"thousands read as decimals", "c3", capture{"deals", 0, []byte(`{"deals":[{"title":"Bali from €1,299","price":1.29,"currency":"EUR"}]}`)}},
		{"priced item labelled unavailable", "c4", capture{"ground", 0, []byte(`{"routes":[{"price":12,"price_provenance":"unavailable"}]}`)}},
	}
	for _, tc := range cases {
		if r := evaluate(tc.c)[tc.check]; r.V != fail {
			t.Errorf("%s: %s = %s, want fail", tc.name, tc.check, r.V)
		}
	}
	// A savings figure is not an offer price.
	if r := evaluate(capture{"deals", 0, []byte(`{"deals":[{"title":"Save €100 on Rome hotels"}]}`)})["c3"]; r.V != na {
		t.Errorf("savings-only title: c3 = %s, want n/a", r.V)
	}
	// A search command that failed outright is judged by C1, not C2.
	if r := evaluate(capture{"flights", 1, []byte(`{"error":"invalid date"}`)})["c2"]; r.V != na {
		t.Errorf("failed search command: c2 = %s, want n/a", r.V)
	}
	// When C1 fails, nothing else is judged.
	for id, r := range evaluate(capture{"deals", 1, []byte(`{"deals":[{"title":"Rome for €57"}]}`)}) {
		if id != "c1" && r.V != na {
			t.Errorf("after a C1 failure %s = %s, want n/a", id, r.V)
		}
	}
}

// TestOutputEvalDir scores a fresh collection (index.tsv: id, exit, seconds,
// command; one <id>.json stdout per row) when TRVL_EVAL_DIR is set.
func TestOutputEvalDir(t *testing.T) {
	dir := os.Getenv("TRVL_EVAL_DIR")
	if dir == "" {
		t.Skip("set TRVL_EVAL_DIR to score a collection")
	}
	index, err := os.ReadFile(filepath.Join(dir, "index.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]map[verdict]int{}
	seen := map[string]bool{}
	digest := sha256.New()
	allPass, n := 0, 0
	sc := bufio.NewScanner(strings.NewReader(string(index)))
	for sc.Scan() {
		f := strings.SplitN(sc.Text(), "\t", 4)
		if len(f) < 4 {
			t.Fatalf("bad index row %q", sc.Text())
		}
		if f[0] == "" || f[0] != filepath.Base(f[0]) || strings.ContainsAny(f[0], `/\.`) {
			t.Fatalf("row %q: capture id must be a plain file stem", f[0])
		}
		if seen[f[0]] {
			t.Fatalf("duplicate capture id %s", f[0])
		}
		seen[f[0]] = true
		exit, err := strconv.Atoi(f[1])
		if err != nil {
			t.Fatalf("row %s: bad exit code %q", f[0], f[1])
		}
		fields := strings.Fields(f[3])
		if len(fields) == 0 {
			t.Fatalf("row %s: empty command", f[0])
		}
		out, err := os.ReadFile(filepath.Join(dir, f[0]+".json"))
		if err != nil {
			t.Fatalf("capture %s: %v", f[0], err)
		}
		digest.Write([]byte(f[0] + "\n"))
		digest.Write(out)
		kind := fields[0]
		if !knownKinds[kind] {
			t.Fatalf("row %s: unknown command kind %q; add it to knownKinds with the checks it needs", f[0], kind)
		}
		res := evaluate(capture{kind, exit, out})
		ok := true
		for id, r := range res {
			if counts[id] == nil {
				counts[id] = map[verdict]int{}
			}
			counts[id][r.V]++
			if r.V == fail {
				ok = false
				t.Logf("%s %s: %s", f[0], id, r.Reason)
			}
		}
		if ok {
			allPass++
		}
		n++
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("reading index.tsv: %v", err)
	}
	if n == 0 {
		t.Fatal("index.tsv lists no captures")
	}
	for _, id := range []string{"c1", "c2", "c3", "c4"} {
		t.Logf("%s pass=%d fail=%d n/a=%d", id, counts[id][pass], counts[id][fail], counts[id][na])
	}
	t.Logf("captures passing every applicable check: %d of %d; index sha256 %x; captures sha256 %x",
		allPass, n, sha256.Sum256(index), digest.Sum(nil))
}
