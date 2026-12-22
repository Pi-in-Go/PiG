package extension

import (
	"context"
	"os"
	"runtime"
	"testing"
)

func TestInitialKillState(t *testing.T) {
	cases := []struct {
		name           string
		attachKilled   bool
		ctxErr         error
		wantKilled     bool
		wantTerminated bool
	}{
		{
			name:           "not killed during attach, active context",
			attachKilled:   false,
			ctxErr:         nil,
			wantKilled:     false,
			wantTerminated: false,
		},
		{
			name:           "not killed during attach, cancelled context",
			attachKilled:   false,
			ctxErr:         context.Canceled,
			wantKilled:     false,
			wantTerminated: false,
		},
		{
			name:           "killed during attach, active context",
			attachKilled:   true,
			ctxErr:         nil,
			wantKilled:     false,
			wantTerminated: false,
		},
		{
			name:           "killed during attach, cancelled context",
			attachKilled:   true,
			ctxErr:         context.Canceled,
			wantKilled:     true,
			wantTerminated: true,
		},
		{
			name:           "killed during attach, deadline exceeded",
			attachKilled:   true,
			ctxErr:         context.DeadlineExceeded,
			wantKilled:     true,
			wantTerminated: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			killed, terminated := initialKillState(tc.attachKilled, tc.ctxErr)
			if killed != tc.wantKilled || terminated != tc.wantTerminated {
				t.Fatalf("initialKillState(%v, %v) = (killed=%v, terminated=%v), want (%v, %v)",
					tc.attachKilled, tc.ctxErr, killed, terminated, tc.wantKilled, tc.wantTerminated)
			}
		})
	}
}

func TestExecCommandPrecancelledKillsSynchronously(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	signalCalls := 0
	ctx = WithExecBeforeSignal(ctx, func(_, _ *os.File) {
		signalCalls++
	})

	cmd, args := "sh", []string{"-c", "echo should-not-run; sleep 10"}
	if runtime.GOOS == "windows" {
		cmd, args = "cmd", []string{"/c", "echo should-not-run & ping -n 10 127.0.0.1 >NUL"}
	}
	res, err := ExecCommand(ctx, t.TempDir(), cmd, args, &ExecOptions{})
	if err != nil {
		t.Fatalf("ExecCommand returned unexpected error: %v", err)
	}
	if !res.Killed {
		t.Fatalf("expected Killed=true for pre-cancelled context, got %+v", res)
	}
	if signalCalls != 1 {
		t.Fatalf("expected beforeSignal to run exactly once, ran %d times", signalCalls)
	}
}
