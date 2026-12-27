package env

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestSshArgumentsControlPathAndIdentityAgent(t *testing.T) {
	t.Parallel()
	base := SshTarget{
		Host:           "gpu-box",
		KnownHostsFile: "/data/ssh/known_hosts",
		HostKeyAlias:   "pi-env-gpu",
	}

	t.Run("controlPath quotes path and escapes percent", func(t *testing.T) {
		target := base
		target.ControlPath = new("/tmp/pi%ssh/master.sock")
		args, err := SshArguments(target)
		if err != nil {
			t.Fatalf("SshArguments: %v", err)
		}
		if !slices.Contains(args, `ControlPath="/tmp/pi%%ssh/master.sock"`) {
			t.Fatalf("expected quoted ControlPath in %v", args)
		}
		if slices.Contains(args, "ControlPath=none") {
			t.Fatalf("unexpected ControlPath=none when ControlPath is set: %v", args)
		}
	})

	t.Run("invalid controlPath is rejected", func(t *testing.T) {
		target := base
		target.ControlPath = new("")
		if _, err := SshArguments(target); err == nil || !strings.Contains(err.Error(), "Invalid control path:") {
			t.Fatalf("err = %v, want Invalid control path", err)
		}
	})

	t.Run("identityAgent adds agent and publickey-only options", func(t *testing.T) {
		target := base
		target.IdentityAgent = new("/run/user/1000/agent%1.sock")
		args, err := SshArguments(target)
		if err != nil {
			t.Fatalf("SshArguments: %v", err)
		}
		wantSeq := []string{
			"-o", `IdentityAgent="/run/user/1000/agent%%1.sock"`,
			"-o", "PreferredAuthentications=publickey",
			"-o", "GSSAPIAuthentication=no",
			"-o", "HostbasedAuthentication=no",
			"-o", "PKCS11Provider=none",
			"-o", "AddKeysToAgent=no",
			"--", "gpu-box",
		}
		if len(args) < len(wantSeq) || !slices.Equal(args[len(args)-len(wantSeq):], wantSeq) {
			t.Fatalf("tail of args = %v, want %v", args[max(0, len(args)-len(wantSeq)):], wantSeq)
		}
	})

	t.Run("invalid identityAgent is rejected", func(t *testing.T) {
		target := base
		target.IdentityAgent = new(`bad"path`)
		if _, err := SshArguments(target); err == nil || !strings.Contains(err.Error(), "Invalid identity agent:") {
			t.Fatalf("err = %v, want Invalid identity agent", err)
		}
	})
}

func TestSshConnectOptionsBinaryFuncAndEmbeddedFields(t *testing.T) {
	target, _ := fakeHost(t, fakeRule{Match: probeCommand, Stdout: posixAnswer("Linux", "x86_64", "GNU/Linux", "/home/me", "-", "-")})
	target.ControlPath = new("/tmp/master.sock")
	target.IdentityAgent = new("/tmp/agent.sock")
	var seenPlatform RemotePlatform
	_, _, err := ConnectSsh(context.Background(), SshConnectOptions{
		SshTarget: target,
		BinaryFunc: func(remote RemotePlatform) string {
			seenPlatform = remote
			return "/nonexistent/custom-pi-env"
		},
	})
	if seenPlatform.Platform != "linux" || seenPlatform.Arch != "x64" {
		t.Fatalf("BinaryFunc saw %+v, want linux/x64", seenPlatform)
	}
	if err == nil || !strings.Contains(err.Error(), "/nonexistent/custom-pi-env") {
		t.Fatalf("ConnectSsh err = %v, want error referencing /nonexistent/custom-pi-env", err)
	}
}

func TestRunDaemonOptionalOptions(t *testing.T) {
	_, err := RunDaemon(
		context.Background(),
		SshConnectOptions{SshTarget: SshTarget{Host: "example"}},
		RemotePlatform{Platform: "windows", Shell: "cmd"},
		`C:\pi-env.exe`,
		[]string{"bad arg"},
	)
	if err == nil || !strings.Contains(err.Error(), "Arguments must be plain words on Windows") {
		t.Fatalf("RunDaemon without options err = %v, want Windows plain words error", err)
	}
}
