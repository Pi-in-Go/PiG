package testenv

import (
	"os"
	"testing"
)

// SubprocessTestsEnv overrides testing.Short() for RequireSubprocess when set to "1".
const SubprocessTestsEnv = "PIG_RUN_SUBPROCESS_TESTS"

// RequireSubprocess skips a subprocess-spawning E2E or oracle test when
// go test -short is active and PIG_RUN_SUBPROCESS_TESTS != "1".
// Normal go test runs (merge queue, ci:full, release/*, nightly) never skip.
func RequireSubprocess(t testing.TB, kind string) {
	t.Helper()
	requireSubprocess(t, testing.Short(), kind)
}

func requireSubprocess(t testing.TB, short bool, kind string) {
	t.Helper()
	if !short || os.Getenv(SubprocessTestsEnv) == "1" {
		return
	}
	if kind == "" {
		kind = "subprocess"
	}
	t.Skipf("skipping %s subprocess test in -short mode (set %s=1 to run)", kind, SubprocessTestsEnv)
}
