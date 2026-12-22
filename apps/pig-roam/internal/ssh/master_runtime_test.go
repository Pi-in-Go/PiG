package ssh

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeStandInSSH(t *testing.T, dir, script string) string {
	t.Helper()
	bin := filepath.Join(dir, "fake-ssh")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatalf("write stand-in ssh: %v", err)
	}
	return bin
}

const makeSocketShell = `for arg in "$@"; do case "$arg" in ControlPath=none) ;; ControlPath=*) p=${arg#ControlPath=}; p=${p#\"}; touch "${p%\"}";; esac; done`

func TestMasterOptionsForegroundWin(t *testing.T) {
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("ssh not available")
	}
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config")
	content := strings.Join([]string{
		"Host box",
		"  ControlPersist yes",
		"  ForkAfterAuthentication yes",
		"  StdinNull yes",
		"  SessionType default",
		"",
	}, "\n")
	if err := os.WriteFile(cfg, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	args, err := MasterArguments(PiEnvTarget{
		Host:           "box",
		ConfigFile:     cfg,
		KnownHostsFile: filepath.Join(dir, "known_hosts"),
		HostKeyAlias:   "p4-ssh-test",
	}, filepath.Join(dir, "m"))
	if err != nil {
		t.Fatalf("MasterArguments: %v", err)
	}
	eff := effectiveSSHOptions(t, args)
	checks := map[string]string{
		"controlpersist":           "no",
		"forkafterauthentication":  "no",
		"stdinnull":                "no",
		"sessiontype":              "none",
		"exitonforwardfailure":     "yes",
		"preferredauthentications": "keyboard-interactive,password",
	}
	for k, want := range checks {
		got := eff[k]
		if len(got) == 0 || got[0] != want {
			t.Fatalf("option %s = %v, want [%s]", k, got, want)
		}
	}
}

func TestStartMasterStates(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX stand-in shell script test")
	}
	ctx := context.Background()
	dir := t.TempDir()

	baseTarget := func(fakeSSH string) PiEnvTarget {
		return PiEnvTarget{
			Host:           "box",
			KnownHostsFile: filepath.Join(dir, "known_hosts"),
			HostKeyAlias:   "p4-ssh-test",
			SSH:            fakeSSH,
		}
	}

	// 1. Exits 0 before socket -> MasterBackgroundedError -> ProblemOf key "backgrounded".
	bgBin := writeStandInSSH(t, dir, "exit 0")
	_, err := StartMaster(ctx, baseTarget(bgBin), filepath.Join(dir, "m-bg"), nil, nil)
	var bgErr *MasterBackgroundedError
	if !errors.As(err, &bgErr) {
		t.Fatalf("expected MasterBackgroundedError, got %T: %v", err, err)
	}
	if prob := ProblemOf(err); prob.Message.Key != "backgrounded" {
		t.Fatalf("ProblemOf = %+v, want backgrounded", prob)
	}

	// 2. Socket created, but `-O check` returns 1 -> fails and kills child.
	noCheckBin := writeStandInSSH(t, dir, "case \"$1\" in -O) exit 1;; esac\n"+makeSocketShell+"\nexec sleep 30")
	var childPID int
	_, err = StartMaster(ctx, baseTarget(noCheckBin), filepath.Join(dir, "m-nocheck"), nil, func(pid int) error {
		childPID = pid
		return nil
	})
	if err == nil {
		t.Fatalf("expected failure when -O check fails")
	}
	if childPID == 0 || processAlive(childPID) {
		t.Fatalf("expected master child %d terminated on failed check", childPID)
	}

	// 3. own() registration fails -> kills child immediately.
	sleepBin := writeStandInSSH(t, dir, "exec sleep 30")
	childPID = 0
	_, err = StartMaster(ctx, baseTarget(sleepBin), filepath.Join(dir, "m-own"), nil, func(pid int) error {
		childPID = pid
		return errors.New("no room for its pid file")
	})
	if err == nil || !strings.Contains(err.Error(), "no room for its pid file") {
		t.Fatalf("expected own error, got %v", err)
	}
	if childPID == 0 || processAlive(childPID) {
		t.Fatalf("expected master child %d killed when own failed", childPID)
	}

	// 4. Healthy stand-in creates socket and passes `-O check` -> starts and closes cleanly.
	okBin := writeStandInSSH(t, dir, "case \"$1\" in -O) exit 0;; esac\n"+makeSocketShell+"\nexec sleep 30")
	m, err := StartMaster(ctx, baseTarget(okBin), filepath.Join(dir, "m-ok"), nil, nil)
	if err != nil {
		t.Fatalf("StartMaster healthy: %v", err)
	}
	if !m.Alive() {
		t.Fatalf("expected master Alive")
	}
	if err := m.Close(); err != nil {
		t.Fatalf("master.Close: %v", err)
	}
	if m.Alive() {
		t.Fatalf("expected master exited after Close")
	}
}

func TestHostRuntimeRefusedPasswordLockoutPrevention(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX stand-in shell script test")
	}
	ctx := context.Background()
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatalf("mkdir data: %v", err)
	}

	rt, err := StartHostRuntime(dataDir)
	if err != nil {
		t.Fatalf("StartHostRuntime: %v", err)
	}
	defer rt.Close()

	countFile := filepath.Join(dir, "attempts")
	refuseBin := writeStandInSSH(t, dir, `echo x >> `+posixQuote(countFile)+`
echo "anna@127.0.0.1: Permission denied (publickey,password)." >&2
exit 255`)

	target := PiEnvTarget{
		Host:           "127.0.0.1",
		Port:           2222,
		User:           "anna",
		KnownHostsFile: filepath.Join(dir, "known_hosts"),
		HostKeyAlias:   "p4-ssh-runtime",
		SSH:            refuseBin,
	}
	wrongPwd := func() ([]byte, error) { return []byte("wrong"), nil }

	// First attempt at rev 1 hits fake ssh and gets Permission denied.
	_, err = rt.Master(ctx, "box", 1, target, wrongPwd)
	if err == nil || !strings.Contains(err.Error(), "Permission denied") {
		t.Fatalf("attempt 1 = %v, want Permission denied", err)
	}
	attemptsAfter1, _ := os.ReadFile(countFile)
	if n := len(strings.Fields(string(attemptsAfter1))); n != 1 {
		t.Fatalf("attempts after 1 = %d, want 1", n)
	}

	// Second attempt at SAME revision 1 is refused locally without touching ssh!
	_, err = rt.Master(ctx, "box", 1, target, wrongPwd)
	var domainErr *Error
	if !errors.As(err, &domainErr) || domainErr.Message == nil || domainErr.Message.Key != "refusedBefore" {
		t.Fatalf("attempt 2 same rev = %v, want refusedBefore", err)
	}
	attemptsAfter2, _ := os.ReadFile(countFile)
	if n := len(strings.Fields(string(attemptsAfter2))); n != 1 {
		t.Fatalf("attempts after 2 = %d, want still 1 (no extra connection)", n)
	}

	// Revision 2 tries again.
	_, err = rt.Master(ctx, "box", 2, target, wrongPwd)
	if err == nil || !strings.Contains(err.Error(), "Permission denied") {
		t.Fatalf("attempt 3 rev 2 = %v, want Permission denied", err)
	}
	attemptsAfter3, _ := os.ReadFile(countFile)
	if n := len(strings.Fields(string(attemptsAfter3))); n != 2 {
		t.Fatalf("attempts after 3 = %d, want 2", n)
	}
}
