package ssh

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func findStep(run TestRun, name TestStepName) TestStep {
	for _, s := range run.Steps {
		if s.Step == name {
			return s
		}
	}
	return TestStep{}
}

func TestRunTestPipelineAndFindings(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	mk, err := MakeManagedKey("p4-test")
	if err != nil {
		t.Fatalf("MakeManagedKey: %v", err)
	}
	hostKey := publicKeyBlob(mk.PublicKey)
	otherKeyObj, _ := MakeManagedKey("other")
	otherKey := publicKeyBlob(otherKeyObj.PublicKey)

	fakeOKSSH := ""
	if runtime.GOOS != "windows" {
		fakeOKSSH = writeStandInSSH(t, dir, `case "$1" in -O) exit 0;; esac; `+makeSocketShell+`; exit 0`)
	}

	baseTools := func() TestTools {
		return TestTools{
			Dir:    dir,
			SSHBin: fakeOKSSH,
			RouteOf: func(context.Context, SSHAddress) (Route, error) {
				return Route{Hostname: "127.0.0.1", Port: 2222, User: "anna"}, nil
			},
			LookupHost: func(context.Context, string) (string, error) { return "127.0.0.1", nil },
			DialTCP:    func(context.Context, string) error { return nil },
			ScanHostKey: func(context.Context, PiEnvTarget) (ScanHostKeyResult, error) {
				return ScanHostKeyResult{
					Lines:        []string{testHostKeyAlias + " " + hostKey},
					Fingerprints: []string{FingerprintOf(hostKey).Fingerprint},
				}, nil
			},
			KnownHostsPath: filepath.Join(dir, "empty_known_hosts"),
			Daemons: func() PiEnvDaemons {
				return DaemonsFunc{Lookup: func(RemotePlatform) (string, bool) { return "/bin/pi-env", true }}
			},
			SSHConnection: func(SSHConnectOptions) SSHConnectionResult {
				return SSHConnectionResult{
					Connection: &stubConnection{info: ConnectionInfo{OS: "linux", Arch: "x64", Home: "/home/anna"}},
					Remote:     func() *RemotePlatform { return &RemotePlatform{Platform: "linux", Arch: "x64", Home: "/home/anna"} },
				}
			},
			RemoteEnv: func(_ Connection, id, cwd string) ExecutionEnv { return &stubEnv{id: id, cwd: cwd} },
		}
	}

	// 1. Full 4-step pass (system sign-in with fake ok ssh).
	if runtime.GOOS != "windows" {
		var reports int
		run := RunTest(ctx, "run-1", TestPlan{
			Address:  SSHAddress{Host: "box", Port: 2222, User: "anna"},
			HostKeys: []string{hostKey},
			SignIn:   &TestSignIn{Kind: SignInSystem},
		}, baseTools(), func(TestRun) { reports++ })
		if run.Status != RunPassed {
			t.Fatalf("expected passed, got %+v", run)
		}
		if reports == 0 {
			t.Fatalf("expected progress reports")
		}
		piStep := findStep(run, StepPi)
		if piStep.Status != StepPassed || len(piStep.Facts) != 3 {
			t.Fatalf("unexpected pi step: %+v", piStep)
		}
		if piStep.Facts[0].Value != "linux x64" || piStep.Facts[1].Value != "/home/anna" {
			t.Fatalf("unexpected pi facts: %+v", piStep.Facts)
		}
	}

	// 2. Reach failures: noSuchHost, refused, timedOut, needsJump (non-system), throughProxy (system).
	t.Run("reach_no_such_host", func(t *testing.T) {
		tools := baseTools()
		tools.LookupHost = func(context.Context, string) (string, error) { return "", errors.New("no such host") }
		run := RunTest(ctx, "r-dns", TestPlan{Address: SSHAddress{Host: "nope.invalid"}}, tools, nil)
		s := findStep(run, StepReach)
		if run.Status != RunFailed || s.Status != StepFailed || s.Message == nil || s.Message.Key != "noSuchHost" {
			t.Fatalf("unexpected run: %+v", run)
		}
	})

	t.Run("reach_refused", func(t *testing.T) {
		tools := baseTools()
		tools.DialTCP = func(context.Context, string) error { return syscall.ECONNREFUSED }
		run := RunTest(ctx, "r-refused", TestPlan{Address: SSHAddress{Host: "box"}}, tools, nil)
		s := findStep(run, StepReach)
		if run.Status != RunFailed || s.Message == nil || s.Message.Key != "refused" {
			t.Fatalf("unexpected run: %+v", run)
		}
	})

	t.Run("reach_proxy_refused_for_non_system", func(t *testing.T) {
		tools := baseTools()
		tools.RouteOf = func(context.Context, SSHAddress) (Route, error) {
			return Route{Hostname: "box", Port: 22, Proxy: true}, nil
		}
		run := RunTest(ctx, "r-proxy", TestPlan{Address: SSHAddress{Host: "box"}}, tools, nil)
		s := findStep(run, StepReach)
		if run.Status != RunFailed || s.Message == nil || s.Message.Key != "needsJump" {
			t.Fatalf("unexpected run: %+v", run)
		}
	})

	t.Run("reach_proxy_skipped_for_system", func(t *testing.T) {
		tools := baseTools()
		tools.RouteOf = func(context.Context, SSHAddress) (Route, error) {
			return Route{Hostname: "box", Port: 22, Proxy: true}, nil
		}
		run := RunTest(ctx, "r-sys-proxy", TestPlan{
			Address:  SSHAddress{Host: "box"},
			HostKeys: nil,
			SignIn:   &TestSignIn{Kind: SignInSystem},
		}, tools, nil)
		s := findStep(run, StepReach)
		if s.Status != StepSkipped || s.Message == nil || s.Message.Key != "throughProxy" {
			t.Fatalf("expected reach skipped throughProxy, got %+v", s)
		}
	})

	// 3. Host key findings: new -> attention, known -> attention, changed -> failed with both fingerprints.
	t.Run("host_key_new", func(t *testing.T) {
		run := RunTest(ctx, "hk-new", TestPlan{Address: SSHAddress{Host: "box"}}, baseTools(), nil)
		hk := findStep(run, StepHostKey)
		if run.Status != RunAttention || hk.Status != StepAttention || run.HostKey == nil || run.HostKey.Match != HostKeyNew {
			t.Fatalf("expected HostKeyNew attention, got %+v", run)
		}
		if findStep(run, StepSignIn).Status != StepSkipped {
			t.Fatalf("expected signIn skipped")
		}
	})

	t.Run("host_key_known_from_synthetic_known_hosts", func(t *testing.T) {
		if _, err := exec.LookPath("ssh-keygen"); err != nil {
			t.Skip("ssh-keygen not available")
		}
		khPath := filepath.Join(dir, "synthetic_known_hosts")
		if err := os.WriteFile(khPath, []byte("[box]:2222 "+hostKey+"\n"), 0o600); err != nil {
			t.Fatalf("write known_hosts: %v", err)
		}
		tools := baseTools()
		tools.KnownHostsPath = khPath
		run := RunTest(ctx, "hk-known", TestPlan{Address: SSHAddress{Host: "box", Port: 2222}}, tools, nil)
		if run.Status != RunAttention || run.HostKey == nil || run.HostKey.Match != HostKeyKnown {
			t.Fatalf("expected HostKeyKnown attention, got %+v", run)
		}
	})

	t.Run("host_key_changed_names_both_fingerprints", func(t *testing.T) {
		run := RunTest(ctx, "hk-changed", TestPlan{
			Address:  SSHAddress{Host: "box"},
			HostKeys: []string{otherKey},
		}, baseTools(), nil)
		hk := findStep(run, StepHostKey)
		if run.Status != RunFailed || hk.Status != StepFailed || run.HostKey == nil || run.HostKey.Match != HostKeyChanged {
			t.Fatalf("expected HostKeyChanged failure, got %+v", run)
		}
		if hk.Message == nil || hk.Message.Key != "keyChanged" || len(hk.Message.Args) != 2 {
			t.Fatalf("expected keyChanged with 2 fingerprints, got %+v", hk.Message)
		}
		if hk.Message.Args[0] != FingerprintOf(otherKey).Fingerprint || hk.Message.Args[1] != FingerprintOf(hostKey).Fingerprint {
			t.Fatalf("fingerprint args mismatch: %+v", hk.Message.Args)
		}
	})

	// 4. Run without signIn stops after hostKey (passed).
	t.Run("without_signin_stops_after_hostkey", func(t *testing.T) {
		run := RunTest(ctx, "no-signin", TestPlan{
			Address:  SSHAddress{Host: "box"},
			HostKeys: []string{hostKey},
			SignIn:   nil,
		}, baseTools(), nil)
		if run.Status != RunPassed || findStep(run, StepHostKey).Status != StepPassed || findStep(run, StepSignIn).Status != StepSkipped {
			t.Fatalf("unexpected run: %+v", run)
		}
	})

	// 5. SignIn failure names offered methods; Pi failure names missing daemon.
	if runtime.GOOS != "windows" {
		t.Run("signin_refused_names_methods", func(t *testing.T) {
			tools := baseTools()
			tools.SSHBin = writeStandInSSH(t, t.TempDir(), `echo "anna@box: Permission denied (publickey,keyboard-interactive)." >&2; exit 255`)
			run := RunTest(ctx, "si-refused", TestPlan{
				Address:  SSHAddress{Host: "box", User: "anna"},
				HostKeys: []string{hostKey},
				SignIn:   &TestSignIn{Kind: SignInSystem},
			}, tools, nil)
			si := findStep(run, StepSignIn)
			if run.Status != RunFailed || si.Status != StepFailed || si.Message == nil || si.Message.Key != "signInRefused" {
				t.Fatalf("expected signInRefused, got %+v", run)
			}
			if len(si.Message.Args) != 1 || si.Message.Args[0] != "publickey, keyboard-interactive" {
				t.Fatalf("unexpected signInRefused args: %+v", si.Message.Args)
			}
		})

		t.Run("pi_missing_daemon", func(t *testing.T) {
			tools := baseTools()
			tools.SSHConnection = func(opts SSHConnectOptions) SSHConnectionResult {
				_, binErr := opts.Binary(RemotePlatform{Platform: "freebsd", Arch: "x64"})
				return SSHConnectionResult{Connection: &stubConnection{err: binErr}}
			}
			tools.Daemons = func() PiEnvDaemons {
				return DaemonsFunc{Lookup: func(RemotePlatform) (string, bool) { return "", false }}
			}
			run := RunTest(ctx, "pi-nodaemon", TestPlan{
				Address:  SSHAddress{Host: "box"},
				HostKeys: []string{hostKey},
				SignIn:   &TestSignIn{Kind: SignInSystem},
			}, tools, nil)
			pi := findStep(run, StepPi)
			if run.Status != RunFailed || pi.Status != StepFailed || pi.Message == nil || pi.Message.Key != "noDaemon" {
				t.Fatalf("expected noDaemon, got %+v", run)
			}
		})

		t.Run("deadline_cancels_and_reports_testTimedOut", func(t *testing.T) {
			tools := baseTools()
			tools.SSHBin = writeStandInSSH(t, t.TempDir(), "exec sleep 30")
			cctx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
			defer cancel()
			run := RunTest(cctx, "timeout", TestPlan{
				Address:  SSHAddress{Host: "box"},
				HostKeys: []string{hostKey},
				SignIn:   &TestSignIn{Kind: SignInSystem},
			}, tools, nil)
			si := findStep(run, StepSignIn)
			if run.Status != RunFailed || si.Status != StepFailed || si.Message == nil || si.Message.Key != "testTimedOut" {
				t.Fatalf("expected testTimedOut on signIn, got %+v", run)
			}
		})
	}

	// 6. InstallCommand quotes single quotes safely.
	cmd := InstallCommand("ssh-ed25519 AAAA user's key")
	if !strings.Contains(cmd, "'ssh-ed25519 AAAA user'\\''s key'") {
		t.Fatalf("InstallCommand did not safely quote key: %q", cmd)
	}
}
