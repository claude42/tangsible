package host

import (
	"os"
	"testing"
)

// The tests that write stub plays share the one directory stubDir makes.
func TestMain(m *testing.M) {
	code := m.Run()
	CleanupExtraStubs()
	os.Exit(code)
}
