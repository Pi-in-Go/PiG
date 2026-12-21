package base

import (
	"context"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestSupervisorHelperProcess is invoked as a subprocess by supervisor tests.
func TestSupervisorHelperProcess(t *testing.T) {
	mode := os.Getenv("P4_TEST_HELPER_MODE")
	if mode == "" {
		return
	}
	marker := os.Getenv("P4_TEST_HELPER_MARKER")
	switch mode {
	case "fail-before-listen":
		os.Exit(2)
	case "crash-once-then-stay":
		_, err := os.Stat(marker)
		first := os.IsNotExist(err)
		if first {
			_ = os.WriteFile(marker, []byte("1"), 0o600)
		}
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGTERM, os.Interrupt)
		NotifySupervisorListening()
		if first {
			os.Exit(1)
		}
		<-sigCh
		os.Exit(0)
	case "clean-exit":
		NotifySupervisorListening()
		os.Exit(0)
	}
}

func waitForLogMatch(t *testing.T, logPath, substr string, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(logPath)
		if err == nil && strings.Contains(string(raw), substr) {
			return string(raw)
		}
		time.Sleep(25 * time.Millisecond)
	}
	raw, _ := os.ReadFile(logPath)
	t.Fatalf("timed out waiting for %q in %s; got:\n%s", substr, logPath, string(raw))
	return ""
}

// Ports apps/p4/test/command.test.ts supervisor lifecycle cases:
// - fails without retry if child exits before listening
// - restarts crashed post-listen child with backoff and logs to 0600 logs/server.log
// - answers status/stop over supervisor.sock and exits 0 cleanly
func TestSupervisorLifecycle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX supervisor FD notification test")
	}
	testBin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	t.Run("does not retry child that exits before listening", func(t *testing.T) {
		dir := shortTempDir(t, "p4-sup-fail-")
		code := RunSupervisor(context.Background(), SupervisorOptions{
			DataDir:      dir,
			Executable:   testBin,
			Args:         []string{"-test.run=^TestSupervisorHelperProcess$"},
			Env:          append(os.Environ(), "P4_TEST_HELPER_MODE=fail-before-listen"),
			FirstDelay:   50 * time.Millisecond,
			LongestDelay: 200 * time.Millisecond,
		})
		if code != 2 {
			t.Fatalf("supervisor exit code = %d, want 2", code)
		}
		logPath := filepath.Join(dir, "logs", "server.log")
		info, err := os.Stat(logPath)
		if err != nil {
			t.Fatalf("server.log missing: %v", err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("server.log mode = %o, want 600", info.Mode().Perm())
		}
		raw, _ := os.ReadFile(logPath)
		if strings.Count(string(raw), "supervisor: the server starts") != 1 {
			t.Fatalf("expected exactly 1 start attempt, log:\n%s", string(raw))
		}
	})

	t.Run("restarts post-listen crash with backoff and stops cleanly via supervisor.sock", func(t *testing.T) {
		dir := shortTempDir(t, "p4-sup-crash-")
		marker := filepath.Join(dir, "crashed")
		doneCh := make(chan int, 1)
		go func() {
			doneCh <- RunSupervisor(context.Background(), SupervisorOptions{
				DataDir:      dir,
				Executable:   testBin,
				Args:         []string{"-test.run=^TestSupervisorHelperProcess$"},
				Env:          append(os.Environ(), "P4_TEST_HELPER_MODE=crash-once-then-stay", "P4_TEST_HELPER_MARKER="+marker),
				FirstDelay:   60 * time.Millisecond,
				LongestDelay: 240 * time.Millisecond,
			})
		}()

		logPath := filepath.Join(dir, "logs", "server.log")
		waitForLogMatch(t, logPath, "starting it again in 60 ms", 20*time.Second)

		// Wait until the second start is recorded and supervisor.sock reports supervising with a live server PID.
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			raw, _ := os.ReadFile(logPath)
			if strings.Count(string(raw), "supervisor: the server starts") >= 2 {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}

		var stReply Reply[SupervisorAnswer]
		var err error
		statusDeadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(statusDeadline) {
			stReply, err = AskSupervisor(dir, SupervisorRequest{Kind: "status"}, AskTimeout)
			if err == nil && stReply.Kind == ReplyAnswered && stReply.Answer.Kind == "supervising" &&
				stReply.Answer.Server != nil && *stReply.Answer.Server > 1 {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if err != nil || stReply.Kind != ReplyAnswered || stReply.Answer.Kind != "supervising" {
			t.Fatalf("unexpected supervisor status: (%+v, %v)", stReply, err)
		}
		if stReply.Answer.Server == nil || *stReply.Answer.Server <= 1 {
			t.Fatalf("expected live server PID in supervisor status, got %+v", stReply.Answer)
		}

		stopReply, err := AskSupervisor(dir, SupervisorRequest{Kind: "stop"}, AskTimeout)
		if err != nil || stopReply.Kind != ReplyAnswered || stopReply.Answer.Kind != "stopping" {
			t.Fatalf("unexpected supervisor stop reply: (%+v, %v)", stopReply, err)
		}

		select {
		case code := <-doneCh:
			if code != 0 {
				t.Fatalf("supervisor exit code after stop = %d, want 0", code)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("supervisor did not exit after stop")
		}

		// Socket must be released after exit.
		after, err := AskSupervisor(dir, SupervisorRequest{Kind: "status"}, 100*time.Millisecond)
		if err != nil || after.Kind != ReplyNone {
			t.Fatalf("expected supervisor.sock released, got (%+v, %v)", after, err)
		}
	})

	t.Run("stops cleanly when child exits 0 without retry", func(t *testing.T) {
		dir := shortTempDir(t, "p4-sup-clean-")
		_ = exec.Command("true") // keep os/exec referenced
		code := RunSupervisor(context.Background(), SupervisorOptions{
			DataDir:    dir,
			Executable: testBin,
			Args:       []string{"-test.run=^TestSupervisorHelperProcess$"},
			Env:        append(os.Environ(), "P4_TEST_HELPER_MODE=clean-exit"),
			FirstDelay: 50 * time.Millisecond,
		})
		if code != 0 {
			t.Fatalf("supervisor exit code = %d, want 0", code)
		}
	})
}
