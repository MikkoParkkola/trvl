package telemetry

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// usageReport is a usage request body as the collector decodes it.
type usageReport struct {
	Project    string `json:"project"`
	Event      string `json:"event"`
	Version    string `json:"version"`
	Runtime    string `json:"runtime"`
	InstallID  string `json:"install_id"`
	UsageDay   string `json:"usage_day"`
	UsageNonce string `json:"usage_nonce"`
	Usage      string `json:"usage"`

	size int // bytes of the request body as sent
}

// usageCollector is a fake receiver that records every usage POST and answers
// with whatever the test chooses.
type usageCollector struct {
	srv *httptest.Server

	mu      sync.Mutex
	reports []usageReport
	// answer picks the status and body for the nth request (1-based). Nil
	// answers 204.
	answer func(n int, r usageReport) (int, string)
}

func newUsageCollector(t *testing.T) *usageCollector {
	t.Helper()
	c := &usageCollector{}
	c.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		var rep usageReport
		if err := json.Unmarshal(body, &rep); err != nil {
			t.Errorf("collector got a body that is not JSON: %v", err)
		}
		rep.size = len(body)
		if ct := req.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("content type = %q, want application/json", ct)
		}
		c.mu.Lock()
		c.reports = append(c.reports, rep)
		n := len(c.reports)
		answer := c.answer
		c.mu.Unlock()
		status, text := http.StatusNoContent, ""
		if answer != nil {
			status, text = answer(n, rep)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, text)
	}))
	t.Cleanup(c.srv.Close)
	return c
}

func (c *usageCollector) got() []usageReport {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]usageReport(nil), c.reports...)
}

// first returns the first report, failing the test when none arrived.
func (c *usageCollector) first(t *testing.T) usageReport {
	t.Helper()
	reports := c.got()
	if len(reports) == 0 {
		t.Fatal("the collector received no report")
	}
	return reports[0]
}

// approvedNames reads the one capability list the receivers share.
func approvedNames(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "cmd", "trvl-telemetry", "capabilities.json"))
	if err != nil {
		t.Fatalf("read capabilities: %v", err)
	}
	var names []string
	if err := json.Unmarshal(data, &names); err != nil {
		t.Fatalf("parse capabilities: %v", err)
	}
	return names
}

// fullDay is a day's counts with every approved capability at the largest
// encoding the wire allows: five digits in every field (calls 99999, empty
// 50000, errors 49999, which still satisfies empty + errors <= calls).
func fullDay(t *testing.T) map[string]usageCount {
	t.Helper()
	counts := map[string]usageCount{}
	for _, name := range approvedNames(t) {
		counts[name] = usageCount{Calls: 99999, Empty: 50000, Errors: 49999}
	}
	return counts
}
