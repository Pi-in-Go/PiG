package base

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// Supervisor backoff constants (apps/p4/src/supervisor.ts:22-26).
const (
	SupervisorFirstDelay   = 1 * time.Second
	SupervisorLongestDelay = 30 * time.Second
	SupervisorSettledAfter = 60 * time.Second

	// SupervisorListenEnv is the env var passed to supervised child servers so they
	// can notify the supervisor once they are listening.
	SupervisorListenEnv = "PIG_ROAM_SUPERVISOR_LISTEN_FD"
	// LegacySupervisorListenEnv is accepted for backwards compatibility.
	LegacySupervisorListenEnv = "PIGGY_SUPERVISOR_LISTEN_FD"
	// SupervisorListenFileEnv passes a temp path or marker when FD passing isn't used.
	SupervisorListenFileEnv = "PIG_ROAM_SUPERVISOR_LISTEN_FILE"
	// LegacySupervisorListenFileEnv is accepted for backwards compatibility.
	LegacySupervisorListenFileEnv = "PIGGY_SUPERVISOR_LISTEN_FILE"
)

// SupervisorOptions configures a Supervisor run (customizable for tests).
type SupervisorOptions struct {
	DataDir      string
	Executable   string
	Args         []string
	Env          []string
	FirstDelay   time.Duration
	LongestDelay time.Duration
	SettledAfter time.Duration
}

// RunSupervisor runs the background server supervisor loop for opts.DataDir
// (apps/p4/src/supervisor.ts:32).
//
// Behaviour:
//   - Acquires supervisor.sock; exits 1 if already held (logging to logs/server.log on error).
//   - Opens <dataDir>/logs/server.log (mode 0600) and redirects child stdout+stderr there.
//   - Answers {kind:"status"} with {kind:"supervising", pid, server} and {kind:"stop"} with
//     {kind:"stopping"} while signalling the child SIGTERM and waking any backoff sleep.
//   - Exits without retry if child exits 0, or if stopping, or if child exited before reporting
//     that it listened (e.g. EADDRINUSE or another server holds server.sock).
//   - On post-listen crash, restarts with exponential backoff FirstDelay -> 2x -> ... -> LongestDelay,
//     resetting to FirstDelay if the child ran for at least SettledAfter.
//   - Releases supervisor.sock before returning exit code.
func RunSupervisor(ctx context.Context, opts SupervisorOptions) int {
	if ctx == nil {
		ctx = context.Background()
	}
	firstDelay := opts.FirstDelay
	if firstDelay <= 0 {
		firstDelay = SupervisorFirstDelay
	}
	longestDelay := opts.LongestDelay
	if longestDelay <= 0 {
		longestDelay = SupervisorLongestDelay
	}
	settledAfter := opts.SettledAfter
	if settledAfter <= 0 {
		settledAfter = SupervisorSettledAfter
	}

	var mu sync.Mutex
	stopping := false
	var child *exec.Cmd
	var wakeCh chan struct{}

	stop := func() {
		mu.Lock()
		stopping = true
		c := child
		ch := wakeCh
		wakeCh = nil
		mu.Unlock()

		if c != nil && c.Process != nil {
			_ = signalTerminate(c.Process.Pid)
		}
		if ch != nil {
			// Wake after socket answer flushes (matches upstream setImmediate(() => wake?.())).
			go func() {
				time.Sleep(10 * time.Millisecond)
				close(ch)
			}()
		}
	}

	taken, err := TakeSocket(SupervisorSocketPath(opts.DataDir), ctx, func(req any) (any, error) {
		m, _ := req.(map[string]any)
		kind, _ := m["kind"].(string)
		switch kind {
		case "status":
			mu.Lock()
			var serverPID *int
			if child != nil && child.Process != nil {
				p := child.Process.Pid
				serverPID = &p
			}
			mu.Unlock()
			return map[string]any{
				"kind":   "supervising",
				"pid":    os.Getpid(),
				"server": serverPID,
			}, nil
		case "stop":
			stop()
			return map[string]any{"kind": "stopping"}, nil
		default:
			return map[string]any{"kind": "invalid"}, nil
		}
	})
	if err != nil {
		if logFile, say, logErr := openSupervisorLog(opts.DataDir); logErr == nil {
			say(fmt.Sprintf("could not take %s: %v", SupervisorSocketPath(opts.DataDir), err))
			_ = logFile.Close()
		}
		return 1
	}
	if taken.Kind == TakeHeld {
		return 1
	}
	defer func() { _ = taken.Socket.Release() }()

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	go func() {
		select {
		case <-sigCh:
			stop()
		case <-ctx.Done():
			stop()
		}
	}()

	logFile, say, err := openSupervisorLog(opts.DataDir)
	if err != nil {
		return 1
	}
	defer logFile.Close()

	delay := firstDelay
	exitCode := 0

	for {
		mu.Lock()
		isStopping := stopping
		mu.Unlock()
		if isStopping {
			break
		}

		started := time.Now()
		listenR, listenW, pipeErr := os.Pipe()
		if pipeErr != nil {
			say(fmt.Sprintf("the server did not start: %v", pipeErr))
			exitCode = 1
			break
		}

		cmd := exec.Command(opts.Executable, opts.Args...)
		cmd.Stdout = logFile
		cmd.Stderr = logFile
		env := opts.Env
		if len(env) == 0 {
			env = os.Environ()
		}
		// Pass listen notification pipe via ExtraFiles (fd 3 on Unix) and fallback env marker.
		cmd.Env = append(append([]string(nil), env...), SupervisorListenEnv+"=3")
		configureSupervisedChild(cmd, listenW)

		if err := cmd.Start(); err != nil {
			_ = listenR.Close()
			_ = listenW.Close()
			say(fmt.Sprintf("the server did not start: %v", err))
			exitCode = 1
			break
		}
		_ = listenW.Close()

		mu.Lock()
		child = cmd
		mu.Unlock()

		say(fmt.Sprintf("the server starts (pid %d)", cmd.Process.Pid))

		listenedCh := make(chan bool, 1)
		go func() {
			defer listenR.Close()
			sc := bufio.NewScanner(listenR)
			if sc.Scan() && sc.Text() != "" {
				listenedCh <- true
				// Drain remaining bytes if any.
				_, _ = io.Copy(io.Discard, listenR)
				return
			}
			listenedCh <- false
		}()

		waitErr := cmd.Wait()
		listened := <-listenedCh

		mu.Lock()
		child = nil
		isStopping = stopping
		mu.Unlock()

		code, sig := exitStatus(waitErr)
		if isStopping && sig == syscall.SIGTERM {
			exitCode = 0
		} else {
			exitCode = code
		}

		if isStopping || code == 0 || !listened {
			break
		}

		if time.Since(started) >= settledAfter {
			delay = firstDelay
		}
		say(fmt.Sprintf("the server exited with %d; starting it again in %d ms", code, delay.Milliseconds()))

		ch := make(chan struct{})
		mu.Lock()
		if stopping {
			mu.Unlock()
			exitCode = 0
			break
		}
		wakeCh = ch
		mu.Unlock()

		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
		case <-ch:
			timer.Stop()
		}

		mu.Lock()
		wakeCh = nil
		if stopping {
			exitCode = 0
			mu.Unlock()
			break
		}
		mu.Unlock()

		delay *= 2
		if delay > longestDelay {
			delay = longestDelay
		}
	}

	return exitCode
}

// NotifySupervisorListening signals to a parent supervisor (if any) that this server
// has bound its listener and is ready (apps/p4/src/bin.ts:185).
func NotifySupervisorListening() bool {
	return notifySupervisorListeningPlatform()
}

// IsSupervised reports whether this process was launched by a PiG Roam supervisor.
func IsSupervised() bool {
	return os.Getenv(SupervisorListenEnv) != "" ||
		os.Getenv(LegacySupervisorListenEnv) != "" ||
		os.Getenv(SupervisorListenFileEnv) != "" ||
		os.Getenv(LegacySupervisorListenFileEnv) != ""
}

func openSupervisorLog(dataDir string) (*os.File, func(string), error) {
	logsDir := filepath.Join(dataDir, "logs")
	if err := PrivateDirectory(logsDir); err != nil {
		return nil, nil, err
	}
	logPath := filepath.Join(logsDir, "server.log")
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, nil, err
	}
	_ = chmodPrivateFile(logPath)
	var writeMu sync.Mutex
	say := func(text string) {
		writeMu.Lock()
		defer writeMu.Unlock()
		_, _ = fmt.Fprintf(f, "%s supervisor: %s\n", time.Now().UTC().Format(time.RFC3339Nano), text)
	}
	return f, say, nil
}

func exitStatus(err error) (code int, sig syscall.Signal) {
	if err == nil {
		return 0, 0
	}
	var exitErr *exec.ExitError
	if ok := asExitError(err, &exitErr); ok {
		if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok {
			if ws.Signaled() {
				return 1, ws.Signal()
			}
		}
		if c := exitErr.ExitCode(); c >= 0 {
			return c, 0
		}
	}
	return 1, 0
}

func asExitError(err error, target **exec.ExitError) bool {
	if ee, ok := err.(*exec.ExitError); ok {
		*target = ee
		return true
	}
	return false
}
