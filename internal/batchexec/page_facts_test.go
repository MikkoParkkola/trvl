package batchexec

import (
	"strings"
	"testing"
)

// The facts name each block, its properties and the kind of its data. Route
// text inside a block must stay out of them.
func TestPageFacts(t *testing.T) {
	body := strings.Join([]string{
		`<head><title>Google Flights</title></head>`,
		`<script>AF_initDataCallback({key: 'ds:0', hash: '1', data:[["OSLO-ROME"]], sideChannel: {}});</script>`,
		`<script>AF_initDataCallback({key: 'ds:1', isError:  true , hash: '2', data:null, sideChannel: {}});</script>`,
	}, "\n")
	want := `0 KB; title "Google Flights"; ds:0 (hash: '1') list; ds:1 (isError: true , hash: '2') null`
	if got := pageFacts([]byte(body)); got != want {
		t.Errorf("facts = %s\nwant    %s", got, want)
	}
	if got := pageFacts([]byte(strings.Repeat(" ", 2048))); got != "2 KB; no data blocks" {
		t.Errorf("facts of a blank page = %s", got)
	}
}
