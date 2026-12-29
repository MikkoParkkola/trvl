package main

import (
	"strings"
	"testing"
)

func TestAnswer(t *testing.T) {
	in := `{"id": "1", "first": {"name": "Heron Suite", "bed": "1 King Bed", "description": "A sea view."}, "second": {"name": "Heron Suite"}, "list_first": ["Heron Suite [1 King Bed]"], "list_second": ["Heron Suite"]}
{"id": "2", "first": {"name": "Heron Suite", "bed": "1 King Bed"}, "second": {"name": "Heron Suite"}, "list_first": ["Heron Suite [1 King Bed]", "Heron Suite [2 Twin Beds]"], "list_second": ["Heron Suite"]}
{"id": "3", "first": {"name": "King Room", "floorsize": "200"}, "second": {"name": "King Room", "description": "It has 30 m2."}}
{"id": "4", "first": {"name": "King Room", "floorsize": "1,076"}, "second": {"name": "King Room", "description": "It has 30 m2."}}
`
	// Two rows with one name and bed line are two rooms, and only one is this offer.
	in += `{"id": "5", "first": {"name": "Heron Suite", "description": "A sea view."}, "second": {"name": "Heron Suite"}, "list_first": ["Heron Suite", "Heron Suite"], "list_second": ["Heron Suite"]}
`
	var out strings.Builder
	if err := answer(strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	want := "pair,answer,reason\n1,same,one name\n2,unsure,bed\n3,different,size\n4,different,size\n5,unsure,view\n"
	if out.String() != want {
		t.Errorf("got:\n%swant:\n%s", out.String(), want)
	}
}

func TestAnswerRejectsBrokenInput(t *testing.T) {
	if err := answer(strings.NewReader(`{"id": `), &strings.Builder{}); err == nil {
		t.Error("a cut-off line was accepted")
	}
}
