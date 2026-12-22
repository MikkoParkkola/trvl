package batchexec

import (
	"net/http"
	"testing"
)

// MIK-11523 STOP.1: the whole rows of a cut-off answer are kept, brackets
// inside strings do not end a row, and a row cut in half is dropped.
func TestReadableRowsKeepsWholeRowsOfACutAnswer(t *testing.T) {
	cut := []byte(")]}'\n\n[[\"wrb.fr\",\"rpc\",\"{\\\"error\\\":{\\\"code\\\":429,\\\"message\\\":\\\"[x]\\\",\\\"status\\\":\\\"RESOURCE_EXHAUSTED\\\"}}\",null],[\"wrb.fr\",\"rpc2\",\"[1,")
	got := readableRows(cut)
	if !QuotaRefusal(http.StatusOK, got) {
		t.Fatalf("readable rows %q do not read as the quota refusal", got)
	}
	if string(readableRows([]byte("no rows here"))) != "no rows here" {
		t.Fatal("a body with no whole row must come back unchanged")
	}
}
