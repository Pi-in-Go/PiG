package ssh

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeThings struct {
	mu      sync.RWMutex
	answers map[string]WorkspaceAnswers // key: workspace|callerKey
}

func newFakeThings() *fakeThings {
	return &fakeThings{answers: make(map[string]WorkspaceAnswers)}
}

func callerTag(c Caller) string {
	if c.Kind == CallerPerson {
		return "p:" + string(c.Person)
	}
	if c.Kind == CallerAgent {
		return "a:" + c.Agent
	}
	return "server"
}

func (f *fakeThings) set(ws WorkspaceID, c Caller, ans WorkspaceAnswers) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers[string(ws)+"|"+callerTag(c)] = ans
}

func (f *fakeThings) GivesTo(_ context.Context, ws WorkspaceID, c Caller) (WorkspaceAnswers, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.answers[string(ws)+"|"+callerTag(c)], nil
}

func (f *fakeThings) AnswerOf(_ context.Context, ws WorkspaceID, thing string, c Caller) (ThingAnswer, bool, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	m := f.answers[string(ws)+"|"+callerTag(c)]
	if m == nil {
		return ThingAnswer{}, false, nil
	}
	a, ok := m[thing]
	return a, ok, nil
}

type fakeLifecycle struct {
	mu         sync.Mutex
	reconnects []SSHHostID
	gone       []SSHHostID
	status     string
}

func (l *fakeLifecycle) MachineStatus(_ context.Context, _ SSHHostID) (string, error) {
	if l.status == "" {
		return "ready", nil
	}
	return l.status, nil
}

func (l *fakeLifecycle) ReconnectMachine(_ context.Context, m SSHHostID) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reconnects = append(l.reconnects, m)
	return nil
}

func (l *fakeLifecycle) MachineGone(_ context.Context, m SSHHostID) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.gone = append(l.gone, m)
	return nil
}

func newTestServerFacet(t *testing.T, owners map[PersonID]bool) (*ServerFacet, *MemoryVault, *fakeThings, *fakeLifecycle) {
	t.Helper()
	dir := t.TempDir()
	vault := NewMemoryVault()
	things := newFakeThings()
	lifecycle := &fakeLifecycle{}

	var fakeSSH string
	if runtime.GOOS != "windows" {
		fakeSSH = writeStandInSSH(t, dir, `case "$1" in -O) exit 0;; esac; `+makeSocketShell+`; exec sleep 30`)
	}

	facet, err := NewServerFacet(ServerFacetOptions{
		AccessOptions: AccessOptions{
			DataDir: dir,
			Vault:   vault,
			Owners: OwnerCheckerFunc(func(_ context.Context, p PersonID) (bool, error) {
				return owners[p], nil
			}),
			MastersSupported: func() bool { return true },
			RouteOf: func(_ context.Context, addr SSHAddress) (Route, error) {
				port := addr.Port
				if port == 0 {
					port = 22
				}
				return Route{Hostname: addr.Host, Port: port, User: addr.User}, nil
			},
			TestTools: TestTools{
				SSHBin:     fakeSSH,
				LookupHost: func(context.Context, string) (string, error) { return "127.0.0.1", nil },
				DialTCP:    func(context.Context, string) error { return nil },
				ScanHostKey: func(context.Context, PiEnvTarget) (ScanHostKeyResult, error) {
					mk, _ := MakeManagedKey("scan")
					return ScanHostKeyResult{Lines: []string{testHostKeyAlias + " " + publicKeyBlob(mk.PublicKey)}}, nil
				},
				KnownHostsPath: filepath.Join(dir, "empty_kh"),
			},
		},
		Things:    things,
		Lifecycle: lifecycle,
		Connector: ConnectorDeps{
			SSHConnection: func(SSHConnectOptions) SSHConnectionResult {
				return SSHConnectionResult{
					Connection: &stubConnection{info: ConnectionInfo{OS: "linux", Arch: "x64", Home: "/home/u"}},
					Remote:     func() *RemotePlatform { return &RemotePlatform{Platform: "linux", Arch: "x64", Home: "/home/u"} },
				}
			},
			PiEnvDaemons: func() PiEnvDaemons {
				return DaemonsFunc{Lookup: func(RemotePlatform) (string, bool) { return "/bin/pi-env", true }}
			},
			RemoteExecutionEnv: func(_ Connection, id, cwd string) ExecutionEnv { return &stubEnv{id: id, cwd: cwd} },
		},
	})
	if err != nil {
		t.Fatalf("NewServerFacet: %v", err)
	}
	t.Cleanup(func() { _ = facet.Close() })
	return facet, vault, things, lifecycle
}

func assertErrKey(t *testing.T, err error, wantKey string) {
	t.Helper()
	var domainErr *Error
	if !errors.As(err, &domainErr) || domainErr.Message == nil || domainErr.Message.Key != wantKey {
		t.Fatalf("got err = %v, want message key %q", err, wantKey)
	}
}

func TestServerFacetStagingRightsAndDestinationBinding(t *testing.T) {
	ctx := context.Background()
	owner := Caller{Kind: CallerPerson, Person: "owner-1"}
	editor := Caller{Kind: CallerPerson, Person: "editor-1"}
	guest := Caller{Kind: CallerPerson, Person: "guest-1"}
	agentCaller := Caller{Kind: CallerAgent, Agent: "agent-1"}
	ws := WorkspaceID("ws-1")
	box := SSHHostID("box-1")

	facet, vault, things, lifecycle := newTestServerFacet(t, map[PersonID]bool{"owner-1": true})

	things.set(ws, owner, WorkspaceAnswers{
		string(ws):  {Kind: "workspace", Makes: []string{HostKindName}},
		string(box): {Kind: HostKindName, Ticks: []string{"edit"}},
	})
	things.set(ws, editor, WorkspaceAnswers{
		string(ws):  {Kind: "workspace", Makes: []string{HostKindName}},
		string(box): {Kind: HostKindName, Ticks: []string{"edit"}},
	})
	things.set(ws, guest, WorkspaceAnswers{
		string(ws): {Kind: "workspace", Makes: nil},
	})
	things.set(ws, agentCaller, WorkspaceAnswers{
		string(box): {Kind: HostKindName, Ticks: []string{"work"}},
	})

	hk1Obj, _ := MakeManagedKey("hk1")
	hk2Obj, _ := MakeManagedKey("hk2")
	hk1 := publicKeyBlob(hk1Obj.PublicKey)
	hk2 := publicKeyBlob(hk2Obj.PublicKey)

	// 1. Guest & agent cannot draft; editor can stage up to MaxStaged (5), 6th fails with tooManyStaged.
	if _, err := facet.Draft.StagePassword(ctx, ws, guest, "pw"); err == nil {
		t.Fatalf("guest should be denied draft")
	} else {
		assertErrKey(t, err, "noMake")
	}
	if _, err := facet.Draft.StagePassword(ctx, ws, agentCaller, "pw"); err == nil {
		t.Fatalf("agent should be denied draft")
	}

	var handles []SecretHandle
	for i := 0; i < MaxStaged; i++ {
		h, err := facet.Draft.StagePassword(ctx, ws, editor, "secret-pw")
		if err != nil {
			t.Fatalf("stage %d: %v", i, err)
		}
		handles = append(handles, h)
	}
	if _, err := facet.Draft.StagePassword(ctx, ws, editor, "one-too-many"); err == nil {
		t.Fatalf("expected tooManyStaged")
	} else {
		assertErrKey(t, err, "tooManyStaged")
	}

	// 2. Owner cannot steal editor's handle.
	err := facet.Host.Making(ctx, box, SSHHostInput{
		Address:  SSHAddress{Host: "box.example", Port: 22},
		HostKeys: []string{hk1},
		SignIn:   SignInChoice{Kind: SignInPassword, Handle: handles[0]},
	}, owner)
	assertErrKey(t, err, "staleHandle")

	// 3. Duplicate host key types refused in Making.
	err = facet.Host.Making(ctx, box, SSHHostInput{
		Address:  SSHAddress{Host: "box.example", Port: 22},
		HostKeys: []string{hk1, hk2},
		SignIn:   SignInChoice{Kind: SignInPassword, Handle: handles[0]},
	}, editor)
	assertErrKey(t, err, "duplicateKeyType")

	// 4. Editor cannot create system sign-in host (owner only).
	err = facet.Host.Making(ctx, box, SSHHostInput{
		Address:  SSHAddress{Host: "box.example"},
		HostKeys: []string{hk1},
		SignIn:   SignInChoice{Kind: SignInSystem},
	}, editor)
	assertErrKey(t, err, "systemOwnerOnly")

	// 5. Editor creates password host with own handle; handle is consumed once.
	if err := facet.Host.Making(ctx, box, SSHHostInput{
		Address:  SSHAddress{Host: "box.example", Port: 22},
		HostKeys: []string{hk1},
		SignIn:   SignInChoice{Kind: SignInPassword, Handle: handles[0]},
	}, editor); err != nil {
		t.Fatalf("Making password host: %v", err)
	}
	if vault.Count(box) != 1 {
		t.Fatalf("expected 1 secret in vault, got %d", vault.Count(box))
	}
	// Reusing handle fails with staleHandle.
	err = facet.Host.SetSignIn(ctx, box, SignInChoice{Kind: SignInPassword, Handle: handles[0]}, editor)
	assertErrKey(t, err, "staleHandle")

	// ViewOf never leaks secrets or vault tokens.
	st, err := facet.Host.State(ctx, box)
	if err != nil {
		t.Fatalf("Host.State: %v", err)
	}
	if st.SignIn.Kind != SignInPassword || len(st.HostKey) != 1 || st.HostKey[0].Fingerprint != FingerprintOf(hk1).Fingerprint {
		t.Fatalf("unexpected HostState: %+v", st)
	}

	// 6. Destination binding: moving password host without hostKeys -> scanAgain;
	// moving with new hostKeys but no new signIn -> credentialsAgain;
	// changing hostKeys at same address without new signIn -> credentialsAgain!
	err = facet.Host.SetAddress(ctx, box, SSHAddress{Host: "other.example", Port: 22}, nil, nil, editor)
	assertErrKey(t, err, "scanAgain")

	err = facet.Host.SetAddress(ctx, box, SSHAddress{Host: "other.example", Port: 22}, []string{hk2}, nil, editor)
	assertErrKey(t, err, "credentialsAgain")

	err = facet.Host.SetAddress(ctx, box, SSHAddress{Host: "box.example", Port: 22}, []string{hk2}, nil, editor)
	assertErrKey(t, err, "credentialsAgain")

	// Testing saved password elsewhere -> savedElsewhere.
	_, err = facet.Draft.Test(ctx, ws, editor, TestArgs{
		Machine:  box,
		Address:  SSHAddress{Host: "other.example", Port: 22},
		HostKeys: []string{hk2},
		SignIn:   &TestSignInChoice{Kind: "saved"},
	})
	assertErrKey(t, err, "savedElsewhere")

	// Testing saved password with changed hostKeys -> savedElsewhere.
	_, err = facet.Draft.Test(ctx, ws, editor, TestArgs{
		Machine:  box,
		Address:  SSHAddress{Host: "box.example", Port: 22},
		HostKeys: []string{hk2},
		SignIn:   &TestSignInChoice{Kind: "saved"},
	})
	assertErrKey(t, err, "savedElsewhere")

	// 7. Replacing sign-in retires old vault token, bumps revision, and triggers reconnect.
	managed, err := facet.Draft.StageManagedKey(ctx, ws, editor)
	if err != nil {
		t.Fatalf("StageManagedKey: %v", err)
	}
	if err := facet.Host.SetSignIn(ctx, box, SignInChoice{Kind: SignInManaged, Handle: managed.Handle}, editor); err != nil {
		t.Fatalf("SetSignIn managed: %v", err)
	}
	stored, ok, _ := facet.Store.Get(ctx, box)
	if !ok || stored.Revision != 2 || stored.SignIn.Kind != SignInManaged {
		t.Fatalf("expected rev 2 managed, got %+v", stored)
	}
	if vault.Count(box) != 1 {
		t.Fatalf("expected old password token removed and 1 new key token kept, got %d", vault.Count(box))
	}
	if len(lifecycle.reconnects) != 1 || lifecycle.reconnects[0] != box {
		t.Fatalf("expected reconnect triggered, got %v", lifecycle.reconnects)
	}

	// Managed host can trust a changed host key at the same address without re-entering sign-in.
	if err := facet.Host.SetAddress(ctx, box, SSHAddress{Host: "box.example", Port: 22}, []string{hk2}, nil, editor); err != nil {
		t.Fatalf("SetAddress changed key on managed host: %v", err)
	}
	khRaw, _ := os.ReadFile(facet.Access.KnownHostsFile())
	if !strings.Contains(string(khRaw), HostKeyAlias(box)+" "+hk2) || strings.Contains(string(khRaw), hk1) {
		t.Fatalf("known_hosts pins not replaced atomically:\n%s", khRaw)
	}

	// 8. Owner-only system host: editor cannot move it or test its saved sign-in.
	sysBox := SSHHostID("sys-box")
	things.set(ws, editor, WorkspaceAnswers{
		string(ws):     {Kind: "workspace", Makes: []string{HostKindName}},
		string(box):    {Kind: HostKindName, Ticks: []string{"edit"}},
		string(sysBox): {Kind: HostKindName, Ticks: []string{"edit"}},
	})
	if err := facet.Host.Making(ctx, sysBox, SSHHostInput{
		Address:  SSHAddress{Host: "sys.example"},
		HostKeys: []string{hk1},
		SignIn:   SignInChoice{Kind: SignInSystem},
	}, owner); err != nil {
		t.Fatalf("Making system host as owner: %v", err)
	}
	err = facet.Host.SetAddress(ctx, sysBox, SSHAddress{Host: "sys2.example"}, []string{hk2}, nil, editor)
	assertErrKey(t, err, "systemOwnerOnly")

	_, err = facet.Draft.Test(ctx, ws, editor, TestArgs{
		Machine: sysBox,
		Address: SSHAddress{Host: "sys.example"},
		SignIn:  &TestSignInChoice{Kind: "saved"},
	})
	assertErrKey(t, err, "systemOwnerOnly")

	// 9. TargetsService: admits ONLY agent with work tick; denies people & agents without work.
	if _, err := facet.Targets.Target(ctx, ws, sysBox, owner); err == nil {
		t.Fatalf("person should not be admitted to SshTargets")
	} else {
		assertErrKey(t, err, "notAgent")
	}
	if _, err := facet.Targets.Target(ctx, ws, sysBox, agentCaller); err == nil {
		t.Fatalf("agent without work on sysBox should be denied")
	} else {
		assertErrKey(t, err, "notAgent")
	}
	things.set(ws, agentCaller, WorkspaceAnswers{
		string(sysBox): {Kind: HostKindName, Ticks: []string{"work"}},
	})
	target, err := facet.Targets.Target(ctx, ws, sysBox, agentCaller)
	if err != nil {
		t.Fatalf("agent Target(sysBox): %v", err)
	}
	if target.Host != "sys.example" || target.HostKeyAlias != HostKeyAlias(sysBox) {
		t.Fatalf("unexpected target: %+v", target)
	}

	// 10. Connector: connects & clears problem; reports problem on failure.
	connRes, err := facet.Connector.Connect(ctx, sysBox)
	if err != nil {
		t.Fatalf("Connector.Connect: %v", err)
	}
	if connRes.Host.Platform != "posix" || connRes.Host.Home != "/home/u" {
		t.Fatalf("unexpected MachineHost: %+v", connRes.Host)
	}
	_ = connRes.Close()
	if facet.Access.GetProblem(sysBox) != nil {
		t.Fatalf("expected nil problem after healthy connect")
	}
	if _, err := facet.Connector.Connect(ctx, "missing-host"); err == nil {
		t.Fatalf("expected error connecting missing host")
	}
	if facet.Access.GetProblem("missing-host") == nil {
		t.Fatalf("expected problem recorded after failed connect")
	}

	// 11. Deleted forgets pins, store, vault secrets, and notifies lifecycle.
	if err := facet.Host.Deleted(ctx, box); err != nil {
		t.Fatalf("Host.Deleted: %v", err)
	}
	if _, ok, _ := facet.Store.Get(ctx, box); ok {
		t.Fatalf("expected box removed from store")
	}
	if vault.Count(box) != 0 {
		t.Fatalf("expected box vault secrets cleaned, got %d", vault.Count(box))
	}
	khAfter, _ := os.ReadFile(facet.Access.KnownHostsFile())
	if strings.Contains(string(khAfter), HostKeyAlias(box)) {
		t.Fatalf("expected box pins forgotten, still in known_hosts:\n%s", khAfter)
	}
	if len(lifecycle.gone) != 1 || lifecycle.gone[0] != box {
		t.Fatalf("expected MachineGone(box), got %v", lifecycle.gone)
	}
}

func TestServerFacetConcurrentWritesSerialized(t *testing.T) {
	ctx := context.Background()
	owner := Caller{Kind: CallerPerson, Person: "owner-1"}
	facet, _, _, _ := newTestServerFacet(t, map[PersonID]bool{"owner-1": true})

	box := SSHHostID("conc-box")
	keys := make([]string, 6)
	for i := range keys {
		mk, _ := MakeManagedKey("k")
		keys[i] = publicKeyBlob(mk.PublicKey)
	}

	if err := facet.Host.Making(ctx, box, SSHHostInput{
		Address:  SSHAddress{Host: "conc.example"},
		HostKeys: []string{keys[0]},
		SignIn:   SignInChoice{Kind: SignInSystem},
	}, owner); err != nil {
		t.Fatalf("Making: %v", err)
	}

	var wg sync.WaitGroup
	for i := 1; i < len(keys); i++ {
		k := keys[i]
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = facet.Host.SetAddress(ctx, box, SSHAddress{Host: "conc.example"}, []string{k}, nil, owner)
		}()
	}
	wg.Wait()

	stored, ok, err := facet.Store.Get(ctx, box)
	if err != nil || !ok || len(stored.HostKeys) != 1 {
		t.Fatalf("unexpected final stored host: %+v (ok=%v err=%v)", stored, ok, err)
	}
	khRaw, _ := os.ReadFile(facet.Access.KnownHostsFile())
	wantLine := HostKeyAlias(box) + " " + stored.HostKeys[0]
	if !strings.Contains(string(khRaw), wantLine) {
		t.Fatalf("known_hosts does not match final store pin %q:\n%s", wantLine, khRaw)
	}
}

func TestConfigHostsOwnerOnlyAndSyntheticFile(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "ssh_config")
	cfg := strings.Join([]string{
		"Include ~/.ssh/should_not_follow/*",
		"Host *.wild !negated -badflag",
		"  User ignored",
		"Host prod staging",
		"  HostName 10.0.0.10",
		"  Port 2222",
		"  User deploy",
		"  IdentityFile /should/never/leak",
		"Host dev",
		"  HostName 10.0.0.20",
		"",
	}, "\n")
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatalf("write synthetic ssh_config: %v", err)
	}

	aliases := ParseConfigAliases(cfg)
	if strings.Join(aliases, ",") != "prod,staging,dev" {
		t.Fatalf("ParseConfigAliases = %v, want [prod staging dev]", aliases)
	}

	svc := &ConfigHostsService{
		Owners: OwnerCheckerFunc(func(_ context.Context, p PersonID) (bool, error) {
			return p == "owner", nil
		}),
		ConfigPath: cfgPath,
	}

	if _, err := svc.List(ctx, Caller{Kind: CallerPerson, Person: "non-owner"}); err == nil {
		t.Fatalf("non-owner should be denied ConfigHostsService.List")
	} else {
		assertErrKey(t, err, "systemOwnerOnly")
	}

	if _, err := exec.LookPath("ssh"); err == nil {
		hosts, err := svc.List(ctx, Caller{Kind: CallerPerson, Person: "owner"})
		if err != nil {
			t.Fatalf("ConfigHostsService.List: %v", err)
		}
		if len(hosts) != 3 || hosts[0].Alias != "prod" || hosts[0].Port != 2222 || hosts[0].User != "deploy" {
			t.Fatalf("unexpected config hosts: %+v", hosts)
		}
	}
}

func TestStagingTTLExpiryAndCheckKeyBadKey(t *testing.T) {
	s := NewStaging(40 * time.Millisecond)
	defer s.Close()

	h, err := s.Put("p1", Staged{Kind: StagedPassword, Password: []byte("temp-secret")})
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	if _, err := s.Peek("p1", h); err != nil {
		t.Fatalf("Peek before expiry: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if _, err := s.Peek("p1", h); err == nil {
		t.Fatalf("expected secret expired after TTL")
	} else {
		assertErrKey(t, err, "staleHandle")
	}

	if runtime.GOOS != "windows" {
		if _, err := exec.LookPath("ssh-agent"); err == nil {
			dir := t.TempDir()
			broker, err := StartAskpassBroker(dir)
			if err != nil {
				t.Fatalf("StartAskpassBroker: %v", err)
			}
			defer broker.Close()

			// Bad key fails with badKey.
			if _, err := CheckKey(context.Background(), []byte("not a valid key\n"), nil, broker, dir); err == nil {
				t.Fatalf("expected badKey error")
			} else {
				assertErrKey(t, err, "badKey")
			}

			// Valid generated key opens and returns its public key.
			mk, _ := MakeManagedKey("check-me")
			pub, err := CheckKey(context.Background(), mk.PrivateKey, nil, broker, dir)
			if err != nil {
				t.Fatalf("CheckKey valid: %v", err)
			}
			if publicKeyBlob(pub) != publicKeyBlob(mk.PublicKey) {
				t.Fatalf("CheckKey pub = %q, want blob %q", pub, publicKeyBlob(mk.PublicKey))
			}
		}
	}
}
