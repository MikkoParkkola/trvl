package models

import "testing"

func TestCheapestPriced(t *testing.T) {
	if got := CheapestPriced(nil); got != -1 {
		t.Errorf("empty list = %d, want -1", got)
	}
	if got := CheapestPriced([]FlightResult{{Price: 0}, {Price: 0}}); got != -1 {
		t.Errorf("no priced fare = %d, want -1", got)
	}
	list := []FlightResult{{Price: 0}, {Price: 120}, {Price: 100}, {Price: 100}}
	if got := CheapestPriced(list); got != 2 {
		t.Errorf("pick = %d, want 2 (the first 100)", got)
	}
}
