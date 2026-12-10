package testenv

import (
	"fmt"
	"strings"
	"testing"
)

type subprocessRecorder struct {
	testing.TB
	skipped string
}

func (r *subprocessRecorder) Helper() {}
func (r *subprocessRecorder) Skipf(format string, args ...any) {
	r.skipped = fmt.Sprintf(format, args...)
	panic(r)
}

func callRequireSubprocess(r *subprocessRecorder, short bool, kind string) {
	defer func() {
		if v := recover(); v != nil && v != r {
			panic(v)
		}
	}()
	requireSubprocess(r, short, kind)
}

func TestRequireSubprocess(t *testing.T) {
	t.Run("normal mode never skips", func(t *testing.T) {
		t.Setenv(SubprocessTestsEnv, "")
		r := &subprocessRecorder{TB: t}
		callRequireSubprocess(r, false, "node")
		if r.skipped != "" {
			t.Fatalf("normal mode skipped: %q", r.skipped)
		}
	})

	t.Run("short mode skips when env unset", func(t *testing.T) {
		t.Setenv(SubprocessTestsEnv, "")
		r := &subprocessRecorder{TB: t}
		callRequireSubprocess(r, true, "node")
		if !strings.Contains(r.skipped, "node") || !strings.Contains(r.skipped, SubprocessTestsEnv) {
			t.Fatalf("short mode skip = %q, want message naming node and %s", r.skipped, SubprocessTestsEnv)
		}
	})

	t.Run("short mode empty kind defaults to subprocess", func(t *testing.T) {
		t.Setenv(SubprocessTestsEnv, "")
		r := &subprocessRecorder{TB: t}
		callRequireSubprocess(r, true, "")
		if !strings.Contains(r.skipped, "subprocess") {
			t.Fatalf("short mode empty kind skip = %q, want subprocess", r.skipped)
		}
	})

	t.Run("short mode runs when PIG_RUN_SUBPROCESS_TESTS=1", func(t *testing.T) {
		t.Setenv(SubprocessTestsEnv, "1")
		r := &subprocessRecorder{TB: t}
		callRequireSubprocess(r, true, "node")
		if r.skipped != "" {
			t.Fatalf("short mode with %s=1 skipped: %q", SubprocessTestsEnv, r.skipped)
		}
	})

	t.Run("short mode still skips when env is not 1", func(t *testing.T) {
		t.Setenv(SubprocessTestsEnv, "0")
		r := &subprocessRecorder{TB: t}
		callRequireSubprocess(r, true, "rpc")
		if !strings.Contains(r.skipped, "rpc") {
			t.Fatalf("short mode with %s=0 skip = %q, want skip naming rpc", SubprocessTestsEnv, r.skipped)
		}
	})
}
