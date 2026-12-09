// SPDX-License-Identifier: MIT

package env

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func waitForFile(t *testing.T, path string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for file %s", path)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Upstream d1e8cced2: Connection.close() resolves once the daemon's process exited.
func TestConnectionCloseWaitsForDaemonProcessExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("scripted daemon is a POSIX shell script")
	}
	directory := t.TempDir()
	started := filepath.Join(directory, "started")
	exited := filepath.Join(directory, "exited")
	program := filepath.Join(directory, "daemon")
	// A daemon that never says hello and takes a moment to exit when stopped.
	script := "#!/bin/sh\ntrap 'sleep 0.3; touch " + exited + "; kill $! 2>/dev/null; exit 0' TERM\nsleep 30 &\ntouch " + started + "\nwait\n"
	writeProgram(t, program, script)

	connection := NewConnection(ConnectionOptions{Command: []string{program}})
	t.Cleanup(connection.Close)

	starting := make(chan error, 1)
	go func() {
		_, err := connection.Info(context.Background())
		starting <- err
	}()
	waitForFile(t, started, 5*time.Second)

	connection.Close()

	if _, err := os.Stat(exited); err != nil {
		t.Fatalf("daemon had not exited when Connection.Close returned: %v", err)
	}
	err := <-starting
	if _, ok := errors.AsType[*RemoteError](err); !ok {
		t.Fatalf("Info err = %v, want *RemoteError", err)
	}
}

// Upstream d1e8cced2: Connection.close() stops a start in flight through its signal and waits for it.
func TestConnectionCloseStopsStartInFlightAndWaits(t *testing.T) {
	var stopped atomic.Bool
	entered := make(chan struct{})
	connection := NewConnection(ConnectionOptions{
		CommandFunc: func(ctx context.Context) ([]string, error) {
			close(entered)
			<-ctx.Done()
			time.Sleep(50 * time.Millisecond)
			stopped.Store(true)
			return nil, errors.New("stopped")
		},
	})
	t.Cleanup(connection.Close)

	starting := make(chan error, 1)
	go func() {
		_, err := connection.Info(context.Background())
		starting <- err
	}()
	<-entered

	connection.Close()

	if !stopped.Load() {
		t.Fatal("CommandFunc had not finished stopping when Connection.Close returned")
	}
	err := <-starting
	if err == nil || err.Error() != "Connection closed" {
		t.Fatalf("Info err = %v, want message %q", err, "Connection closed")
	}
}

// Upstream d1e8cced2: Connection.close() waits for a slow Transport.Close already in progress from an earlier teardown.
func TestConnectionCloseWaitsForTransportTeardown(t *testing.T) {
	var closed atomic.Bool
	closingStarted := make(chan struct{})
	eventsCh := make(chan TransportEvents, 1)
	connection := NewConnection(ConnectionOptions{
		Transport: func(_ context.Context, token string, events TransportEvents) (Transport, error) {
			eventsCh <- events
			ft := &fakeTransport{
				onClose: func() {
					close(closingStarted)
					time.Sleep(150 * time.Millisecond)
					closed.Store(true)
				},
			}
			var buf []byte
			ft.onWrite = func(data []byte) {
				buf = append(buf, data...)
				if len(buf) < 4 {
					return
				}
				length := int(buf[0])<<24 | int(buf[1])<<16 | int(buf[2])<<8 | int(buf[3])
				if len(buf) < 4+length {
					return
				}
				body := buf[4 : 4+length]
				id := uint32(body[1])<<24 | uint32(body[2])<<16 | uint32(body[3])<<8 | uint32(body[4])
				frame, _ := encodeFrame(frameResult, id, Json{
					"protocol": 1, "version": "test", "os": "linux", "arch": "x86_64",
					"home": "/home/u", "tmpdir": "/tmp", "separator": "/", "cwd": "/work", "pid": 1,
				}, nil)
				events.Data(frame)
			}
			events.Data([]byte("PI-ENV " + token + "\n"))
			return ft, nil
		},
	})
	t.Cleanup(connection.Close)

	if _, err := connection.Info(context.Background()); err != nil {
		t.Fatalf("Info: %v", err)
	}
	events := <-eventsCh
	// End the ready transport asynchronously so its teardown starts closing it, then call Close while onClose is still running.
	go events.End(errors.New("dropped"))
	<-closingStarted

	connection.Close()

	if !closed.Load() {
		t.Fatal("Transport.Close had not completed when Connection.Close returned")
	}
}

// Upstream d1e8cced2: closing an SSH connection while it starts stops detection's ssh and returns once it exited.
func TestSshConnectionCloseStopsDetectionAndWaitsForSshExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("scripted ssh is a POSIX shell script")
	}
	directory := t.TempDir()
	ready := filepath.Join(directory, "ready")
	exited := filepath.Join(directory, "exited")
	program := filepath.Join(directory, "ssh")
	// An ssh that never answers and takes a moment to exit when stopped.
	script := "#!/bin/sh\ntrap 'sleep 0.3; touch " + exited + "; kill $! 2>/dev/null; exit 143' TERM\nsleep 30 &\ntouch " + ready + "\nwait\n"
	writeProgram(t, program, script)

	connected := SshConnection(SshConnectOptions{
		SshTarget: SshTarget{
			Host:           "example.invalid",
			KnownHostsFile: filepath.Join(directory, "known_hosts"),
			HostKeyAlias:   "pi-env-stop",
			Ssh:            &program,
		},
	})
	connection := connected.Connection
	t.Cleanup(connection.Close)

	starting := make(chan error, 1)
	go func() {
		_, err := connection.Info(context.Background())
		starting <- err
	}()
	waitForFile(t, ready, 5*time.Second)

	connection.Close()

	if _, err := os.Stat(exited); err != nil {
		t.Fatalf("detection ssh had not exited when Connection.Close returned: %v", err)
	}
	err := <-starting
	if err == nil || err.Error() != "Connection closed" {
		t.Fatalf("Info err = %v, want message %q", err, "Connection closed")
	}
}

// Upstream d1e8cced2: runSsh stops on ctx cancellation and settles only once ssh exited with SshError("ssh <host> was stopped").
func TestRunSshStopsOnCancelAndWaitsForSshExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("scripted ssh is a POSIX shell script")
	}
	directory := t.TempDir()
	ready := filepath.Join(directory, "ready")
	exited := filepath.Join(directory, "exited")
	program := filepath.Join(directory, "ssh")
	script := "#!/bin/sh\necho partial >&2\ntrap 'sleep 0.25; touch " + exited + "; kill $! 2>/dev/null; exit 143' TERM\nsleep 30 &\ntouch " + ready + "\nwait\n"
	writeProgram(t, program, script)

	target := SshTarget{Host: "h", Ssh: &program}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() {
		waitForFile(t, ready, 5*time.Second)
		cancel()
	}()

	_, err := runSsh(ctx, target, "true", sshRun{args: []string{}, timeout: 10 * time.Second})
	if _, statErr := os.Stat(exited); statErr != nil {
		t.Fatalf("ssh had not exited when runSsh returned after cancel: %v", statErr)
	}
	sshErr, ok := errors.AsType[*SshError](err)
	if !ok {
		t.Fatalf("err = %v, want *SshError", err)
	}
	if sshErr.Message != "ssh h was stopped" || sshErr.ExitCode != nil || !strings.Contains(sshErr.Stderr, "partial") {
		t.Fatalf("SshError = %+v", sshErr)
	}
}

// Upstream d1e8cced2: runSsh with an already-cancelled context returns SshError("ssh <host> was stopped") without spawning.
func TestRunSshAlreadyCancelledReturnsStoppedError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	target := SshTarget{Host: "h", Ssh: new("/nonexistent/ssh-binary")}
	_, err := runSsh(ctx, target, "true", sshRun{args: []string{}})
	sshErr, ok := errors.AsType[*SshError](err)
	if !ok {
		t.Fatalf("err = %v, want *SshError", err)
	}
	if sshErr.Message != "ssh h was stopped" || sshErr.ExitCode != nil || sshErr.Stderr != "" {
		t.Fatalf("SshError = %+v", sshErr)
	}
}
