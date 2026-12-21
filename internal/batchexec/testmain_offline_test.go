package batchexec

import (
	"os"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/testoffline"
)

// TestMain keeps every test in this package off the network (see
// internal/testoffline): a test that reaches for a live host fails, named.
func TestMain(m *testing.M) { os.Exit(testoffline.GuardMain(m)) }
