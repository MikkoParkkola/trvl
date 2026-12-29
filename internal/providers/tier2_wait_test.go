package providers

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/chromedp/cdproto/network"
)

// The browser closes as soon as the site has let it in, not after a fixed wait.
func TestAwaitClearance(t *testing.T) {
	other := &network.Cookie{Name: "bkng", Value: "x"}
	pass := &network.Cookie{Name: clearanceCookie, Value: "t"}
	reads := 0
	arrivesThird := func() ([]*network.Cookie, error) {
		if reads++; reads < 3 {
			return []*network.Cookie{other, {Name: clearanceCookie}}, nil // empty: not passed yet
		}
		return []*network.Cookie{other, pass}, nil
	}
	begun := time.Now()
	got, err := awaitClearance(t.Context(), time.Minute, arrivesThird)
	if err != nil || len(got) != 2 || got[1] != pass || reads != 3 || time.Since(begun) > 10*time.Second {
		t.Errorf("%d cookies after %d reads in %s, error %v; want both at the third read", len(got), reads, time.Since(begun), err)
	}

	never := func() ([]*network.Cookie, error) { return []*network.Cookie{other}, nil }
	if got, err := awaitClearance(t.Context(), 250*time.Millisecond, never); err != nil || len(got) != 1 {
		t.Errorf("never let in: %d cookies, error %v; want the one there is", len(got), err)
	}

	stopped, stop := context.WithCancel(t.Context())
	stop()
	if _, err := awaitClearance(stopped, time.Minute, never); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped search: %v", err)
	}
	broken := errors.New("browser gone")
	if _, err := awaitClearance(t.Context(), time.Minute, func() ([]*network.Cookie, error) { return nil, broken }); !errors.Is(err, broken) {
		t.Errorf("failed read: %v", err)
	}
}
