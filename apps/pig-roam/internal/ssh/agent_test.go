package ssh

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"
)

func TestAgentLifecycleStaleStopAndConfirmedRemove(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ssh-agent Unix socket lifecycle test")
	}
	if _, err := exec.LookPath("ssh-agent"); err != nil {
		t.Skip("ssh-agent not available")
	}
	if _, err := exec.LookPath("ssh-add"); err != nil {
		t.Skip("ssh-add not available")
	}

	ctx := context.Background()
	dataDir := t.TempDir()
	paths := GetAgentPaths(dataDir)
	t.Cleanup(func() {
		_ = os.RemoveAll(paths.Dir)
	})

	// 1. Simulate a stale ssh-agent left behind by a crashed server.
	if err := os.MkdirAll(paths.Dir, 0o700); err != nil {
		t.Fatalf("mkdir stale dir: %v", err)
	}
	staleCmd := exec.Command("ssh-agent", "-D", "-a", paths.Socket)
	if err := staleCmd.Start(); err != nil {
		t.Fatalf("start stale ssh-agent: %v", err)
	}
	staleDone := make(chan struct{})
	go func() {
		_ = staleCmd.Wait()
		close(staleDone)
	}()
	t.Cleanup(func() {
		if staleCmd.Process != nil {
			_ = staleCmd.Process.Kill()
		}
		<-staleDone
	})

	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := os.Stat(paths.Socket); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("stale ssh-agent did not create socket")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := os.MkdirAll(filepath.Dir(paths.PIDFile), 0o700); err != nil {
		t.Fatalf("mkdir pid dir: %v", err)
	}
	if err := os.WriteFile(paths.PIDFile, []byte(strconv.Itoa(staleCmd.Process.Pid)+"\n"), 0o600); err != nil {
		t.Fatalf("write stale pid: %v", err)
	}

	agent := NewAgent(paths)
	defer agent.Close()

	sock, err := agent.Socket(ctx)
	if err != nil {
		t.Fatalf("agent.Socket: %v", err)
	}
	if sock != paths.Socket {
		t.Fatalf("socket = %q, want %q", sock, paths.Socket)
	}
	// Stale agent must be stopped.
	select {
	case <-staleDone:
	case <-time.After(3 * time.Second):
		t.Fatalf("stale ssh-agent was not terminated")
	}
	newPID, ok := ReadPID(paths.PIDFile)
	if !ok || newPID == staleCmd.Process.Pid || !processAlive(newPID) {
		t.Fatalf("expected live new agent pid != %d, got (%d, %v)", staleCmd.Process.Pid, newPID, ok)
	}

	// 2. Load a managed key, verify via PublicKeys & Holds, remove confirmed.
	mk, err := MakeManagedKey("p4-ssh-agent-test")
	if err != nil {
		t.Fatalf("MakeManagedKey: %v", err)
	}
	if err := agent.Load(ctx, "box", mk.PublicKey, mk.PrivateKey, nil); err != nil {
		t.Fatalf("agent.Load: %v", err)
	}
	holds, err := agent.Holds(ctx, "box", mk.PublicKey)
	if err != nil || !holds {
		t.Fatalf("Holds = (%v, %v), want true", holds, err)
	}
	listed, err := agent.PublicKeys(ctx)
	if err != nil || len(listed) != 1 || publicKeyBlob(listed[0]) != publicKeyBlob(mk.PublicKey) {
		t.Fatalf("PublicKeys = (%v, %v)", listed, err)
	}

	if err := agent.Remove(ctx, mk.PublicKey); err != nil {
		t.Fatalf("agent.Remove: %v", err)
	}
	listed, err = agent.PublicKeys(ctx)
	if err != nil || len(listed) != 0 {
		t.Fatalf("expected 0 keys after confirmed Remove, got %v (err=%v)", listed, err)
	}

	// 3. Unconfirmed removal (socket deleted) stops the entire agent; next Socket starts a fresh one.
	if err := agent.Load(ctx, "box", mk.PublicKey, mk.PrivateKey, nil); err != nil {
		t.Fatalf("agent.Load 2: %v", err)
	}
	pidBefore, _ := ReadPID(paths.PIDFile)
	if err := os.Remove(paths.Socket); err != nil {
		t.Fatalf("remove socket: %v", err)
	}
	if err := agent.Remove(ctx, mk.PublicKey); err != nil {
		t.Fatalf("unconfirmed Remove: %v", err)
	}
	if processAlive(pidBefore) {
		t.Fatalf("expected agent %d stopped after unconfirmed removal", pidBefore)
	}
	if _, err := agent.Socket(ctx); err != nil {
		t.Fatalf("agent.Socket restart: %v", err)
	}
	pidAfter, _ := ReadPID(paths.PIDFile)
	if pidAfter == pidBefore || pidAfter == 0 {
		t.Fatalf("expected fresh agent pid != %d, got %d", pidBefore, pidAfter)
	}
	listed, err = agent.PublicKeys(ctx)
	if err != nil || len(listed) != 0 {
		t.Fatalf("expected fresh agent to hold 0 keys, got %v (err=%v)", listed, err)
	}

	// 4. Close stops agent and removes folder & pid file.
	if err := agent.Close(); err != nil {
		t.Fatalf("agent.Close: %v", err)
	}
	if processAlive(pidAfter) {
		t.Fatalf("agent still alive after Close")
	}
	if _, err := os.Stat(paths.Dir); !os.IsNotExist(err) {
		t.Fatalf("agent dir still exists after Close")
	}
	if _, err := os.Stat(paths.PIDFile); !os.IsNotExist(err) {
		t.Fatalf("agent pid file still exists after Close")
	}
}
