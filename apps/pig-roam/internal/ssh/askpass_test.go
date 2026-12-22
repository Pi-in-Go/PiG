package ssh

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAskpassBrokerUsesAndRevoke(t *testing.T) {
	dir := t.TempDir()
	broker, err := StartAskpassBroker(dir)
	if err != nil {
		t.Fatalf("StartAskpassBroker: %v", err)
	}
	defer broker.Close()

	grant := broker.Grant([]byte("hunter2"), 2)
	envJSON, _ := json.Marshal(grant.Env)
	if strings.Contains(string(envJSON), "hunter2") {
		t.Fatalf("grant env leaked secret: %s", envJSON)
	}

	askDirect := func(env AskpassEnv) (string, error) {
		var buf bytes.Buffer
		err := RunAskpassHelper(&buf, func(k string) string { return env[k] })
		return buf.String(), err
	}

	if got, err := askDirect(grant.Env); err != nil || got != "hunter2\n" {
		t.Fatalf("ask 1 = (%q, %v), want hunter2\\n", got, err)
	}
	if got, err := askDirect(grant.Env); err != nil || got != "hunter2\n" {
		t.Fatalf("ask 2 = (%q, %v), want hunter2\\n", got, err)
	}
	if got, err := askDirect(grant.Env); err == nil {
		t.Fatalf("ask 3 after exhaustion succeeded with %q, want error", got)
	}

	// Revoked grant and unknown ID both fail.
	rev := broker.Grant([]byte("secret"), 1)
	rev.Revoke()
	if _, err := askDirect(rev.Env); err == nil {
		t.Fatalf("revoked grant succeeded, want error")
	}
	badEnv := AskpassEnv{
		"P4_SSH_ASKPASS_SOCKET": rev.Env["P4_SSH_ASKPASS_SOCKET"],
		"P4_SSH_ASKPASS_ID":     "made-up",
	}
	if _, err := askDirect(badEnv); err == nil {
		t.Fatalf("unknown id succeeded, want error")
	}

	// Also exercise the generated SSH_ASKPASS helper script end-to-end on Unix.
	if runtime.GOOS != "windows" {
		g2 := broker.Grant([]byte("s3cret-script"), 1)
		cmd := exec.Command(g2.Env["SSH_ASKPASS"], "Password:")
		cmd.Env = mergeEnv(nil, g2.Env)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("helper script failed: %v", err)
		}
		if string(out) != "s3cret-script\n" {
			t.Fatalf("helper script output = %q, want s3cret-script\\n", string(out))
		}
		// Second invocation after 1 use fails.
		cmd2 := exec.Command(g2.Env["SSH_ASKPASS"], "Password:")
		cmd2.Env = mergeEnv(nil, g2.Env)
		if err := cmd2.Run(); err == nil {
			t.Fatalf("second helper invocation succeeded after grant exhausted")
		}
	}
}

func TestAskpassHelperSpacedPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX spaced path symlink test")
	}
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not available for spaced NodePath test")
	}
	dir := t.TempDir()
	spaced := filepath.Join(dir, "Application Support")
	if err := os.Mkdir(spaced, 0o700); err != nil {
		t.Fatalf("mkdir spaced: %v", err)
	}
	nodeLink := filepath.Join(spaced, "node")
	if err := os.Symlink(nodePath, nodeLink); err != nil {
		t.Fatalf("symlink node: %v", err)
	}
	bdir := filepath.Join(dir, "b")
	if err := os.Mkdir(bdir, 0o700); err != nil {
		t.Fatalf("mkdir broker dir: %v", err)
	}
	broker, err := StartAskpassBroker(bdir, AskpassOptions{NodePath: nodeLink})
	if err != nil {
		t.Fatalf("StartAskpassBroker with spaced NodePath: %v", err)
	}
	defer broker.Close()

	grant := broker.Grant([]byte("s3cret"), 1)
	cmd := exec.Command(grant.Env["SSH_ASKPASS"], "Password:")
	cmd.Env = mergeEnv(nil, grant.Env)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("spaced helper failed: %v", err)
	}
	if string(out) != "s3cret\n" {
		t.Fatalf("spaced helper output = %q, want s3cret\\n", string(out))
	}
}
