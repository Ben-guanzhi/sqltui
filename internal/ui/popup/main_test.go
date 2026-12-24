package popup

import (
	"os"
	"testing"
)

// TestMain registers the overlay factories once for every test in this
// package; production callers call Register explicitly.
func TestMain(m *testing.M) {
	Register()
	os.Exit(m.Run())
}
