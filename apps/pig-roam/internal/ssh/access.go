package ssh

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const defaultTestTimeout = 120 * time.Second

// CallerKind distinguishes human people, session agents, and internal server callers.
type CallerKind string

const (
	CallerPerson CallerKind = "person"
	CallerAgent  CallerKind = "agent"
	CallerServer CallerKind = "server"
)

// Caller identifies the principal invoking an SSH host operation.
type Caller struct {
	Kind   CallerKind
	Person PersonID
	Agent  string
}

// OwnerChecker reports whether a person holds owner privileges on this server.
// Upstream: OwnerAccess in apps/p4/plugins/ssh/access.ts:281-288.
type OwnerChecker interface {
	IsOwner(ctx context.Context, person PersonID) (bool, error)
}

// OwnerCheckerFunc adapts a function to OwnerChecker.
type OwnerCheckerFunc func(ctx context.Context, person PersonID) (bool, error)

func (f OwnerCheckerFunc) IsOwner(ctx context.Context, person PersonID) (bool, error) {
	return f(ctx, person)
}

// SecretVault abstracts the server's encrypted secrets vault (`p4.secrets.secrets`).
// Upstream: Secrets / withSecret in apps/p4/plugins/ssh/access.ts.
type SecretVault interface {
	Put(ctx context.Context, thing SSHHostID, value []byte) (token string, err error)
	Get(ctx context.Context, thing SSHHostID, token string) ([]byte, error)
	Remove(ctx context.Context, thing SSHHostID, token string) error
}

// MemoryVault is an in-memory SecretVault for standalone use and unit tests.
type MemoryVault struct {
	mu      sync.Mutex
	secrets map[SSHHostID]map[string][]byte
}

// NewMemoryVault creates an empty MemoryVault.
func NewMemoryVault() *MemoryVault {
	return &MemoryVault{secrets: make(map[SSHHostID]map[string][]byte)}
}

func (v *MemoryVault) Put(_ context.Context, thing SSHHostID, value []byte) (string, error) {
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	token := "tok_" + hex.EncodeToString(raw[:])
	cp := make([]byte, len(value))
	copy(cp, value)
	v.mu.Lock()
	if v.secrets[thing] == nil {
		v.secrets[thing] = make(map[string][]byte)
	}
	v.secrets[thing][token] = cp
	v.mu.Unlock()
	return token, nil
}

func (v *MemoryVault) Get(_ context.Context, thing SSHHostID, token string) ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	m := v.secrets[thing]
	if m == nil {
		return nil, notFoundErr("ssh: secret not found")
	}
	val, ok := m[token]
	if !ok {
		return nil, notFoundErr("ssh: secret not found")
	}
	cp := make([]byte, len(val))
	copy(cp, val)
	return cp, nil
}

func (v *MemoryVault) Remove(_ context.Context, thing SSHHostID, token string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if m := v.secrets[thing]; m != nil {
		if val, ok := m[token]; ok {
			zeroBytes(val)
			delete(m, token)
		}
	}
	return nil
}

// Count returns the number of stored secrets for thing (useful for verifying cleanup in tests).
func (v *MemoryVault) Count(thing SSHHostID) int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return len(v.secrets[thing])
}

// HostKeyAlias returns the per-host known_hosts alias (`p4-ssh-<machine>`).
// Upstream: apps/p4/plugins/ssh/access.ts:122-124 (`hostKeyAlias`).
func HostKeyAlias(machine SSHHostID) string {
	return "p4-ssh-" + string(machine)
}

// AccessOptions configures SshAccess.
type AccessOptions struct {
	DataDir          string
	Store            Store
	Vault            SecretVault
	Owners           OwnerChecker
	Agent            *Agent
	Runtime          *HostRuntime
	Staging          *Staging
	TestTools        TestTools
	TestTimeout      time.Duration
	MastersSupported func() bool
	RouteOf          func(ctx context.Context, addr SSHAddress) (Route, error)
}

type runningTest struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// Access is the SSH hosts' single serialized writer and runtime coordinator on the server.
// Every create, change, changeSignIn, prepare, and forget is serialized per host.
// Upstream: apps/p4/plugins/ssh/access.ts (`SshAccess`, `serveAccess`).
type Access struct {
	dataDir          string
	store            Store
	vault            SecretVault
	owners           OwnerChecker
	agent            *Agent
	runtime          *HostRuntime
	staging          *Staging
	testTools        TestTools
	testTimeout      time.Duration
	mastersSupported func() bool
	routeOf          func(ctx context.Context, addr SSHAddress) (Route, error)

	// Per-host serialization locks.
	hostLocks sync.Map // map[SSHHostID]*sync.Mutex

	// Protected by stateMu.
	stateMu  sync.RWMutex
	trusted  map[SSHHostID][]string
	routed   map[SSHHostID]SSHAddress
	runs     map[PersonID]*TestRun
	problems map[SSHHostID]*Problem
	tests    map[PersonID]*runningTest
	closed   bool
}

// NewAccess initializes Access (starting HostRuntime and Agent if not supplied).
func NewAccess(opts AccessOptions) (*Access, error) {
	if opts.DataDir == "" {
		return nil, invalidErr("ssh: dataDir is required", nil)
	}
	store := opts.Store
	if store == nil {
		store = NewMemoryStore()
	}
	vault := opts.Vault
	if vault == nil {
		vault = NewMemoryVault()
	}
	agent := opts.Agent
	if agent == nil {
		agent = NewAgent(GetAgentPaths(opts.DataDir))
	}
	rt := opts.Runtime
	if rt == nil {
		var err error
		rt, err = StartHostRuntime(opts.DataDir)
		if err != nil {
			return nil, err
		}
	}
	staging := opts.Staging
	if staging == nil {
		staging = NewStaging()
	}
	timeout := opts.TestTimeout
	if timeout <= 0 {
		timeout = defaultTestTimeout
	}
	mastersFn := opts.MastersSupported
	if mastersFn == nil {
		mastersFn = MastersSupported
	}
	routeFn := opts.RouteOf
	if routeFn == nil {
		routeFn = func(ctx context.Context, addr SSHAddress) (Route, error) {
			return RouteOf(ctx, addr, opts.TestTools.UserConfigPath)
		}
	}

	return &Access{
		dataDir:          opts.DataDir,
		store:            store,
		vault:            vault,
		owners:           opts.Owners,
		agent:            agent,
		runtime:          rt,
		staging:          staging,
		testTools:        opts.TestTools,
		testTimeout:      timeout,
		mastersSupported: mastersFn,
		routeOf:          routeFn,
		trusted:          make(map[SSHHostID][]string),
		routed:           make(map[SSHHostID]SSHAddress),
		runs:             make(map[PersonID]*TestRun),
		problems:         make(map[SSHHostID]*Problem),
		tests:            make(map[PersonID]*runningTest),
	}, nil
}

func (a *Access) lockHost(machine SSHHostID) func() {
	v, _ := a.hostLocks.LoadOrStore(machine, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func (a *Access) knownHostsFile() string {
	return filepath.Join(a.dataDir, "ssh", "known_hosts")
}

func (a *Access) keysDir() string {
	return filepath.Join(a.dataDir, "ssh", "keys")
}

func (a *Access) publicKeyFile(machine SSHHostID) string {
	return filepath.Join(a.keysDir(), string(machine)+".pub")
}

func (a *Access) routeFile(machine SSHHostID) string {
	return filepath.Join(a.dataDir, "ssh", "routes", string(machine))
}

// KnownHostsFile returns the path to Pi's managed known_hosts file.
func (a *Access) KnownHostsFile() string {
	return a.knownHostsFile()
}

// GetRun returns person's latest TestRun (or nil if none).
func (a *Access) GetRun(person PersonID) *TestRun {
	a.stateMu.RLock()
	defer a.stateMu.RUnlock()
	r := a.runs[person]
	if r == nil {
		return nil
	}
	cp := r.Clone()
	return &cp
}

// WaitTest waits for person's currently running test (if any) to complete.
func (a *Access) WaitTest(person PersonID) {
	a.stateMu.RLock()
	rt := a.tests[person]
	a.stateMu.RUnlock()
	if rt != nil {
		<-rt.done
	}
}

// GetProblem returns machine's last recorded connection Problem (or nil if healthy).
func (a *Access) GetProblem(machine SSHHostID) *Problem {
	a.stateMu.RLock()
	defer a.stateMu.RUnlock()
	p := a.problems[machine]
	if p == nil {
		return nil
	}
	cp := *p
	return &cp
}

// Report records machine's last connection problem (nil clears it).
// Upstream: apps/p4/plugins/ssh/access.ts:414-423 (`report`).
func (a *Access) Report(machine SSHHostID, problem *Problem) {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	if problem == nil {
		delete(a.problems, machine)
		return
	}
	cp := *problem
	a.problems[machine] = &cp
}

// Create stores a new SSH host, pinning its trusted host keys and vaulting any staged secret.
// Upstream: apps/p4/plugins/ssh/access.ts:299-311 (`create`).
func (a *Access) Create(
	ctx context.Context,
	machine SSHHostID,
	address SSHAddress,
	hostKeys []string,
	signIn SignInChoice,
	person *PersonID,
) error {
	if err := ValidateHostID(machine); err != nil {
		return err
	}
	if err := ValidateAddress(address); err != nil {
		return err
	}
	if err := ValidateHostKeys(hostKeys); err != nil {
		return err
	}
	if err := ValidateSignInChoice(signIn); err != nil {
		return err
	}

	unlock := a.lockHost(machine)
	defer unlock()

	if signIn.Kind == SignInSystem && person != nil {
		if err := a.ownerOnly(ctx, *person); err != nil {
			return err
		}
	}
	storedSignIn, err := a.signInOf(ctx, machine, signIn, person)
	if err != nil {
		return err
	}
	if len(hostKeys) > 0 {
		if err := a.trust(machine, address, hostKeys); err != nil {
			return err
		}
	}
	return a.store.Set(ctx, machine, StoredHost{
		Address:  address,
		HostKeys: append([]string(nil), hostKeys...),
		SignIn:   storedSignIn,
		Revision: 1,
		Retired:  []RetiredSecret{},
	})
}

// Change updates machine's address and/or trusted host keys, optionally changing sign-in.
// Enforces: moving host/port requires newly trusted host keys; saved password/pasted key
// cannot travel to a new destination or new host keys without re-entering credentials.
// Upstream: apps/p4/plugins/ssh/access.ts:312-348 (`change`).
func (a *Access) Change(
	ctx context.Context,
	machine SSHHostID,
	address SSHAddress,
	hostKeys []string,
	signIn *SignInChoice,
	person *PersonID,
) error {
	if err := ValidateHostID(machine); err != nil {
		return err
	}
	if err := ValidateAddress(address); err != nil {
		return err
	}
	if err := ValidateHostKeys(hostKeys); err != nil {
		return err
	}
	if signIn != nil {
		if err := ValidateSignInChoice(*signIn); err != nil {
			return err
		}
	}

	unlock := a.lockHost(machine)
	defer unlock()

	old, exists, err := a.store.Get(ctx, machine)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}

	moved := old.Address.Host != address.Host || old.Address.Port != address.Port
	if moved && len(hostKeys) == 0 {
		msg := Message("scanAgain")
		return invalidErr(fmt.Sprintf("ssh: %s moved to %s without trusted host keys", machine, address.Host), &msg)
	}

	effectiveKind := old.SignIn.Kind
	if signIn != nil {
		effectiveKind = signIn.Kind
	}
	if effectiveKind == SignInSystem && person != nil {
		if err := a.ownerOnly(ctx, *person); err != nil {
			return err
		}
	}

	secretBound := old.SignIn.Kind == SignInPassword || old.SignIn.Kind == SignInPasted
	if secretBound && (moved || len(hostKeys) > 0) && signIn == nil {
		msg := Message("credentialsAgain")
		return invalidErr(fmt.Sprintf("ssh: %s's saved secret would go to a new destination", machine), &msg)
	}

	storedSignIn := old.SignIn
	if signIn != nil {
		storedSignIn, err = a.signInOf(ctx, machine, *signIn, person)
		if err != nil {
			return err
		}
	}
	if len(hostKeys) > 0 {
		if err := a.trust(machine, address, hostKeys); err != nil {
			return err
		}
	}

	nextKeys := old.HostKeys
	if len(hostKeys) > 0 {
		nextKeys = append([]string(nil), hostKeys...)
	}
	retired := append([]RetiredSecret(nil), old.Retired...)
	if signIn != nil {
		retired = append(retired, RetiredOf(old.SignIn)...)
	}
	next := StoredHost{
		Address:  address,
		HostKeys: nextKeys,
		SignIn:   storedSignIn,
		Revision: old.Revision + 1,
		Retired:  retired,
	}
	if err := a.store.Set(ctx, machine, next); err != nil {
		return err
	}
	_ = a.runtime.Drop(machine)
	_, err = a.cleanUp(ctx, machine, next)
	return err
}

// ChangeSignIn replaces machine's sign-in method, retires old tokens, and increments revision.
// Upstream: apps/p4/plugins/ssh/access.ts:349-365 (`changeSignIn`).
func (a *Access) ChangeSignIn(
	ctx context.Context,
	machine SSHHostID,
	signIn SignInChoice,
	person *PersonID,
) error {
	if err := ValidateHostID(machine); err != nil {
		return err
	}
	if err := ValidateSignInChoice(signIn); err != nil {
		return err
	}

	unlock := a.lockHost(machine)
	defer unlock()

	old, exists, err := a.store.Get(ctx, machine)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	if signIn.Kind == SignInSystem && person != nil {
		if err := a.ownerOnly(ctx, *person); err != nil {
			return err
		}
	}
	storedSignIn, err := a.signInOf(ctx, machine, signIn, person)
	if err != nil {
		return err
	}
	next := StoredHost{
		Address:  old.Address,
		HostKeys: old.HostKeys,
		SignIn:   storedSignIn,
		Revision: old.Revision + 1,
		Retired:  append(append([]RetiredSecret(nil), old.Retired...), RetiredOf(old.SignIn)...),
	}
	if err := a.store.Set(ctx, machine, next); err != nil {
		return err
	}
	_ = a.runtime.Drop(machine)
	_, err = a.cleanUp(ctx, machine, next)
	return err
}

// Prepare readies machine for a connection (pins known_hosts, loads key into agent or starts
// password master, writes isolated route) and returns its SSHTarget (never returning secrets).
// Upstream: apps/p4/plugins/ssh/access.ts:366-413 (`prepare`).
func (a *Access) Prepare(ctx context.Context, machine SSHHostID) (SSHTarget, error) {
	if err := ValidateHostID(machine); err != nil {
		return SSHTarget{}, err
	}

	unlock := a.lockHost(machine)
	defer unlock()

	found, exists, err := a.store.Get(ctx, machine)
	if err != nil {
		return SSHTarget{}, err
	}
	if !exists {
		return SSHTarget{}, notFoundErr(fmt.Sprintf("ssh: no SSH host %s", machine))
	}
	stored, err := a.cleanUp(ctx, machine, found)
	if err != nil {
		return SSHTarget{}, err
	}

	a.stateMu.RLock()
	pinned := a.trusted[machine]
	a.stateMu.RUnlock()
	if !sameStringSlices(pinned, stored.HostKeys) {
		if err := a.trust(machine, stored.Address, stored.HostKeys); err != nil {
			return SSHTarget{}, err
		}
	}

	base := SSHTarget{
		Host:           stored.Address.Host,
		User:           stored.Address.User,
		Port:           stored.Address.Port,
		KnownHostsFile: a.knownHostsFile(),
		HostKeyAlias:   HostKeyAlias(machine),
		Revision:       stored.Revision,
	}

	switch stored.SignIn.Kind {
	case SignInSystem:
		base.IdentityFile = stored.SignIn.IdentityFile
		return base, nil

	case SignInPassword:
		if !a.mastersSupported() {
			return SSHTarget{}, noPasswordHereErr()
		}
		routedPath, err := a.ensureRoute(ctx, machine, stored.Address, RouteAuthPassword)
		if err != nil {
			return SSHTarget{}, err
		}
		base.ConfigFile = routedPath
		piTarget := base.PiEnvTarget()
		piTarget.SSH = a.testTools.SSHBin
		master, err := a.runtime.Master(ctx, machine, stored.Revision, piTarget, func() ([]byte, error) {
			return a.vault.Get(ctx, machine, stored.SignIn.Token)
		})
		if err != nil {
			return SSHTarget{}, err
		}
		base.ControlPath = master.ControlPath
		return base, nil

	case SignInManaged, SignInPasted:
		sock, err := a.agent.Socket(ctx)
		if err != nil {
			return SSHTarget{}, err
		}
		holds, err := a.agent.Holds(ctx, machine, stored.SignIn.PublicKey)
		if err != nil {
			return SSHTarget{}, err
		}
		if !holds {
			if err := os.MkdirAll(a.keysDir(), 0o700); err != nil {
				return SSHTarget{}, err
			}
			if err := os.WriteFile(a.publicKeyFile(machine), []byte(stored.SignIn.PublicKey+"\n"), 0o600); err != nil {
				return SSHTarget{}, err
			}
			if err := a.loadKey(ctx, machine, stored.SignIn); err != nil {
				return SSHTarget{}, err
			}
		}
		routedPath, err := a.ensureRoute(ctx, machine, stored.Address, RouteAuthKey)
		if err != nil {
			return SSHTarget{}, err
		}
		base.IdentityFile = a.publicKeyFile(machine)
		base.IdentityAgent = sock
		base.ConfigFile = routedPath
		return base, nil

	default:
		return SSHTarget{}, fmt.Errorf("ssh: unsupported sign-in kind %q", stored.SignIn.Kind)
	}
}

// Forget cleans up every artifact for a deleted SSH host (agent keys, master, pins,
// public key file, route file, problem state, store entry). Safe to repeat.
// Upstream: apps/p4/plugins/ssh/access.ts:424-443 (`forget`).
func (a *Access) Forget(ctx context.Context, machine SSHHostID) error {
	if err := ValidateHostID(machine); err != nil {
		return err
	}

	unlock := a.lockHost(machine)
	defer unlock()

	stored, exists, err := a.store.Get(ctx, machine)
	if err != nil {
		return err
	}
	if exists {
		keys := append([]RetiredSecret(nil), stored.Retired...)
		keys = append(keys, RetiredOf(stored.SignIn)...)
		for _, item := range keys {
			if item.PublicKey != "" {
				_ = a.agent.Remove(ctx, item.PublicKey)
			}
			if item.Token != "" {
				_ = a.vault.Remove(ctx, machine, item.Token)
			}
		}
	}

	_ = a.runtime.Drop(machine)

	a.stateMu.Lock()
	delete(a.trusted, machine)
	delete(a.routed, machine)
	delete(a.problems, machine)
	a.stateMu.Unlock()

	alias := HostKeyAlias(machine)
	_ = ForgetHostKey(PiEnvTarget{
		Host:           alias,
		KnownHostsFile: a.knownHostsFile(),
		HostKeyAlias:   alias,
	})
	_ = os.Remove(a.publicKeyFile(machine))
	_ = os.Remove(a.routeFile(machine))
	return a.store.Clear(ctx, machine)
}

// StagePassword stages a password for person and returns its one-time handle.
// Upstream: apps/p4/plugins/ssh/access.ts:444-447 (`stagePassword`).
func (a *Access) StagePassword(person PersonID, password string) (SecretHandle, error) {
	if !a.mastersSupported() {
		return "", noPasswordHereErr()
	}
	if len(password) < 1 || len(password) > MaxPasswordLen {
		return "", invalidErr("ssh: invalid password length", nil)
	}
	return a.staging.Put(person, Staged{
		Kind:     StagedPassword,
		Password: []byte(password),
	})
}

// StageKey validates a pasted private key (with optional passphrase) via a throwaway ssh-agent
// and stages it for person, returning handle and public key facts.
// Upstream: apps/p4/plugins/ssh/access.ts:448-461 (`stageKey`).
func (a *Access) StageKey(ctx context.Context, person PersonID, pasted PastedKey) (StagedKey, error) {
	if len(pasted.Key) < 1 || len(pasted.Key) > MaxPastedKeyLen {
		return StagedKey{}, invalidErr("ssh: invalid private key length", nil)
	}
	if len(pasted.Passphrase) > MaxPassphraseLen {
		return StagedKey{}, invalidErr("ssh: invalid passphrase length", nil)
	}
	if err := a.staging.Room(person); err != nil {
		return StagedKey{}, err
	}
	normalized := strings.TrimSpace(strings.ReplaceAll(pasted.Key, "\r\n", "\n")) + "\n"
	priv := []byte(normalized)
	var phrase []byte
	if pasted.Passphrase != "" {
		phrase = []byte(pasted.Passphrase)
	}

	pubKey, err := CheckKey(ctx, priv, phrase, a.runtime.Broker, a.runtime.Dir, a.testTools.AgentOptions)
	if err != nil {
		zeroBytes(priv)
		zeroBytes(phrase)
		return StagedKey{}, err
	}

	handle, err := a.staging.Put(person, Staged{
		Kind:       StagedKeyKind,
		Managed:    false,
		PrivateKey: priv,
		Passphrase: phrase,
		PublicKey:  pubKey,
	})
	if err != nil {
		zeroBytes(priv)
		zeroBytes(phrase)
		return StagedKey{}, err
	}
	fp := FingerprintOf(pubKey)
	return StagedKey{
		Handle:      handle,
		PublicKey:   pubKey,
		Type:        fp.Type,
		Fingerprint: fp.Fingerprint,
	}, nil
}

// StageManagedKey generates a new ed25519 key pair in memory and stages it for person.
// Upstream: apps/p4/plugins/ssh/access.ts:462-473 (`stageManagedKey`).
func (a *Access) StageManagedKey(person PersonID) (StagedKey, error) {
	if err := a.staging.Room(person); err != nil {
		return StagedKey{}, err
	}
	mk, err := MakeManagedKey("p4-ssh")
	if err != nil {
		return StagedKey{}, err
	}
	priv := make([]byte, len(mk.PrivateKey))
	copy(priv, mk.PrivateKey)
	zeroBytes(mk.PrivateKey)

	handle, err := a.staging.Put(person, Staged{
		Kind:       StagedKeyKind,
		Managed:    true,
		PrivateKey: priv,
		PublicKey:  mk.PublicKey,
	})
	if err != nil {
		zeroBytes(priv)
		return StagedKey{}, err
	}
	fp := FingerprintOf(mk.PublicKey)
	return StagedKey{
		Handle:      handle,
		PublicKey:   mk.PublicKey,
		Type:        fp.Type,
		Fingerprint: fp.Fingerprint,
	}, nil
}

// Test starts an asynchronous Test connection for person (canceling any earlier run of theirs)
// and returns the new run ID. Progress is stored in Runs (`GetRun(person)`).
// Upstream: apps/p4/plugins/ssh/access.ts:474-514 (`test`).
func (a *Access) Test(ctx context.Context, person PersonID, args TestArgs) (string, error) {
	if err := ValidateAddress(args.Address); err != nil {
		return "", err
	}
	if err := ValidateHostKeys(args.HostKeys); err != nil {
		return "", err
	}
	if args.Machine != "" {
		if err := ValidateHostID(args.Machine); err != nil {
			return "", err
		}
	}

	var signIn *TestSignIn
	if args.SignIn != nil {
		var err error
		signIn, err = a.resolveTestSignIn(ctx, *args.SignIn, args, person)
		if err != nil {
			return "", err
		}
	}

	hostKeys := append([]string(nil), args.HostKeys...)
	if len(hostKeys) == 0 {
		hostKeys = a.ownPins(ctx, args)
	}

	var install *TestInstall
	if args.Install != nil {
		installKey, err := a.staging.Peek(person, args.Install.Key)
		if err != nil {
			clearTestSignIn(signIn)
			return "", err
		}
		installPwd, err := a.staging.Peek(person, args.Install.Password)
		if err != nil {
			clearTestSignIn(signIn)
			return "", err
		}
		if installKey.Kind == StagedKeyKind && installPwd.Kind == StagedPassword {
			pwdCopy := make([]byte, len(installPwd.Password))
			copy(pwdCopy, installPwd.Password)
			install = &TestInstall{
				PublicKey: installKey.PublicKey,
				Password:  pwdCopy,
			}
		}
	}

	var idBytes [8]byte
	_, _ = rand.Read(idBytes[:])
	id := hex.EncodeToString(idBytes[:])

	runCtx, cancel := context.WithTimeout(context.Background(), a.testTimeout)
	done := make(chan struct{})
	entry := &runningTest{cancel: cancel, done: done}

	a.stateMu.Lock()
	if a.closed {
		a.stateMu.Unlock()
		cancel()
		clearTestSignIn(signIn)
		if install != nil {
			zeroBytes(install.Password)
		}
		return "", invalidErr("ssh: access closed", nil)
	}
	if prev := a.tests[person]; prev != nil {
		prev.cancel()
	}
	a.tests[person] = entry
	a.stateMu.Unlock()

	plan := TestPlan{
		Address:  args.Address,
		HostKeys: hostKeys,
		SignIn:   signIn,
		Install:  install,
	}
	tools := a.testTools
	tools.Broker = a.runtime.Broker
	tools.Dir = a.runtime.Dir
	if tools.RouteOf == nil {
		tools.RouteOf = a.routeOf
	}

	go func() {
		defer func() {
			cancel()
			clearTestSignIn(signIn)
			if install != nil {
				zeroBytes(install.Password)
			}
			a.stateMu.Lock()
			if a.tests[person] == entry {
				delete(a.tests, person)
			}
			a.stateMu.Unlock()
			close(done)
		}()

		RunTest(runCtx, id, plan, tools, func(r TestRun) {
			if runCtx.Err() != nil && r.Status == RunRunning {
				return
			}
			cp := r.Clone()
			a.stateMu.Lock()
			// Only write if this test is still the person's latest run.
			if a.tests[person] == entry {
				a.runs[person] = &cp
			}
			a.stateMu.Unlock()
		})
	}()

	return id, nil
}

// Close cancels all active tests, clears staged secrets, and closes runtime and agent.
func (a *Access) Close() error {
	a.stateMu.Lock()
	a.closed = true
	active := make([]*runningTest, 0, len(a.tests))
	for _, rt := range a.tests {
		rt.cancel()
		active = append(active, rt)
	}
	a.stateMu.Unlock()

	a.staging.Close()
	for _, rt := range active {
		<-rt.done
	}
	err1 := a.runtime.Close()
	err2 := a.agent.Close()
	if err1 != nil {
		return err1
	}
	return err2
}

func (a *Access) ownerOnly(ctx context.Context, person PersonID) error {
	if a.owners != nil {
		ok, err := a.owners.IsOwner(ctx, person)
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
	}
	msg := Message("systemOwnerOnly")
	return forbiddenErr("ssh: only an owner may use this machine's SSH setup", &msg)
}

func (a *Access) trust(machine SSHHostID, address SSHAddress, hostKeys []string) error {
	alias := HostKeyAlias(machine)
	target := PiEnvTarget{
		Host:           address.Host,
		User:           address.User,
		Port:           address.Port,
		KnownHostsFile: a.knownHostsFile(),
		HostKeyAlias:   alias,
	}
	if err := ForgetHostKey(target); err != nil {
		return err
	}
	if len(hostKeys) > 0 {
		lines := make([]string, len(hostKeys))
		for i, k := range hostKeys {
			lines[i] = alias + " " + k
		}
		if err := AcceptHostKey(target, lines); err != nil {
			return err
		}
	}
	a.stateMu.Lock()
	a.trusted[machine] = append([]string(nil), hostKeys...)
	a.stateMu.Unlock()
	return nil
}

func (a *Access) ensureRoute(ctx context.Context, machine SSHHostID, address SSHAddress, auth RouteAuth) (string, error) {
	path := a.routeFile(machine)
	a.stateMu.RLock()
	prev, hasRouted := a.routed[machine]
	a.stateMu.RUnlock()

	if !hasRouted || !prev.Equal(address) {
		r, err := a.routeOf(ctx, address)
		if err != nil {
			return "", err
		}
		if err := WriteResolvedRoute(path, address, r, auth); err != nil {
			return "", err
		}
		a.stateMu.Lock()
		a.routed[machine] = address
		a.stateMu.Unlock()
	}
	return path, nil
}

func (a *Access) cleanUp(ctx context.Context, machine SSHHostID, stored StoredHost) (StoredHost, error) {
	if len(stored.Retired) == 0 {
		return stored, nil
	}
	for _, item := range stored.Retired {
		if item.PublicKey != "" {
			if err := a.agent.Remove(ctx, item.PublicKey); err != nil {
				return stored, err
			}
		}
		if item.Token != "" {
			if err := a.vault.Remove(ctx, machine, item.Token); err != nil {
				return stored, err
			}
		}
	}
	cleaned := stored.Clone()
	cleaned.Retired = []RetiredSecret{}
	if err := a.store.Set(ctx, machine, cleaned); err != nil {
		return stored, err
	}
	return cleaned, nil
}

func (a *Access) signInOf(
	ctx context.Context,
	machine SSHHostID,
	choice SignInChoice,
	person *PersonID,
) (StoredSignIn, error) {
	if choice.Kind == SignInSystem {
		return StoredSignIn{Kind: SignInSystem, IdentityFile: choice.IdentityFile}, nil
	}
	if choice.Kind == SignInPassword && !a.mastersSupported() {
		return StoredSignIn{}, noPasswordHereErr()
	}
	if person == nil {
		return StoredSignIn{}, staleHandleErr()
	}
	staged, err := a.staging.Take(*person, choice.Handle)
	if err != nil {
		return StoredSignIn{}, err
	}
	defer ClearStaged(&staged)

	return a.vaulted(ctx, machine, choice.Kind, staged)
}

func (a *Access) vaulted(ctx context.Context, machine SSHHostID, kind SignInKind, staged Staged) (StoredSignIn, error) {
	if kind == SignInPassword {
		if staged.Kind != StagedPassword {
			return StoredSignIn{}, staleHandleErr()
		}
		tok, err := a.vault.Put(ctx, machine, staged.Password)
		if err != nil {
			return StoredSignIn{}, err
		}
		return StoredSignIn{Kind: SignInPassword, Token: tok}, nil
	}
	if staged.Kind != StagedKeyKind || staged.Managed != (kind == SignInManaged) {
		return StoredSignIn{}, staleHandleErr()
	}
	tok, err := a.vault.Put(ctx, machine, staged.PrivateKey)
	if err != nil {
		return StoredSignIn{}, err
	}
	if kind == SignInManaged {
		return StoredSignIn{Kind: SignInManaged, Token: tok, PublicKey: staged.PublicKey}, nil
	}
	passTok := ""
	if len(staged.Passphrase) > 0 {
		passTok, err = a.vault.Put(ctx, machine, staged.Passphrase)
		if err != nil {
			return StoredSignIn{}, err
		}
	}
	return StoredSignIn{
		Kind:       SignInPasted,
		Token:      tok,
		PublicKey:  staged.PublicKey,
		Passphrase: passTok,
	}, nil
}

func (a *Access) loadKey(ctx context.Context, machine SSHHostID, signIn StoredSignIn) error {
	var grant *AskpassGrant
	if signIn.Kind == SignInPasted && signIn.Passphrase != "" {
		passBytes, err := a.vault.Get(ctx, machine, signIn.Passphrase)
		if err != nil {
			return err
		}
		g := a.runtime.Broker.Grant(passBytes, 1)
		zeroBytes(passBytes)
		grant = &g
		defer grant.Revoke()
	}

	keyBytes, err := a.vault.Get(ctx, machine, signIn.Token)
	if err != nil {
		return err
	}
	defer zeroBytes(keyBytes)

	var askEnv AskpassEnv
	if grant != nil {
		askEnv = grant.Env
	}
	return a.agent.Load(ctx, machine, signIn.PublicKey, keyBytes, askEnv)
}

func (a *Access) resolveTestSignIn(
	ctx context.Context,
	choice TestSignInChoice,
	args TestArgs,
	person PersonID,
) (*TestSignIn, error) {
	switch choice.Kind {
	case string(SignInSystem):
		if err := ValidateIdentityFile(choice.IdentityFile); err != nil {
			return nil, err
		}
		if err := a.ownerOnly(ctx, person); err != nil {
			return nil, err
		}
		return &TestSignIn{Kind: SignInSystem, IdentityFile: choice.IdentityFile}, nil

	case string(SignInPassword), string(SignInManaged), string(SignInPasted):
		staged, err := a.staging.Peek(person, choice.Handle)
		if err != nil {
			return nil, err
		}
		return copyStagedForTest(staged), nil

	case "saved":
		if args.Machine == "" {
			return nil, staleHandleErr()
		}
		stored, exists, err := a.store.Get(ctx, args.Machine)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, staleHandleErr()
		}
		if stored.SignIn.Kind == SignInSystem {
			if err := a.ownerOnly(ctx, person); err != nil {
				return nil, err
			}
		}
		elsewhere := stored.Address.Host != args.Address.Host ||
			stored.Address.Port != args.Address.Port ||
			((stored.SignIn.Kind == SignInPassword || stored.SignIn.Kind == SignInPasted) &&
				len(args.HostKeys) > 0 &&
				!sameStringSlices(args.HostKeys, stored.HostKeys))
		if elsewhere {
			msg := Message("savedElsewhere")
			return nil, invalidErr(fmt.Sprintf("ssh: %s's saved sign-in tested elsewhere", args.Machine), &msg)
		}
		return a.savedSignInForTest(ctx, args.Machine, stored.SignIn)

	default:
		return nil, invalidErr(fmt.Sprintf("ssh: unknown test sign-in kind %q", choice.Kind), nil)
	}
}

func (a *Access) savedSignInForTest(ctx context.Context, machine SSHHostID, signIn StoredSignIn) (*TestSignIn, error) {
	switch signIn.Kind {
	case SignInSystem:
		return &TestSignIn{Kind: SignInSystem, IdentityFile: signIn.IdentityFile}, nil
	case SignInPassword:
		pwd, err := a.vault.Get(ctx, machine, signIn.Token)
		if err != nil {
			return nil, err
		}
		return &TestSignIn{Kind: SignInPassword, Password: pwd}, nil
	case SignInManaged:
		priv, err := a.vault.Get(ctx, machine, signIn.Token)
		if err != nil {
			return nil, err
		}
		return &TestSignIn{Kind: SignInKind("key"), PrivateKey: priv, PublicKey: signIn.PublicKey}, nil
	case SignInPasted:
		priv, err := a.vault.Get(ctx, machine, signIn.Token)
		if err != nil {
			return nil, err
		}
		var pass []byte
		if signIn.Passphrase != "" {
			pass, err = a.vault.Get(ctx, machine, signIn.Passphrase)
			if err != nil {
				zeroBytes(priv)
				return nil, err
			}
		}
		return &TestSignIn{Kind: SignInKind("key"), PrivateKey: priv, Passphrase: pass, PublicKey: signIn.PublicKey}, nil
	default:
		return nil, fmt.Errorf("ssh: unknown stored sign-in kind %q", signIn.Kind)
	}
}

func (a *Access) ownPins(ctx context.Context, args TestArgs) []string {
	if args.Machine == "" {
		return nil
	}
	stored, exists, err := a.store.Get(ctx, args.Machine)
	if err != nil || !exists {
		return nil
	}
	if stored.Address.Host == args.Address.Host && stored.Address.Port == args.Address.Port {
		return append([]string(nil), stored.HostKeys...)
	}
	return nil
}

// RetiredOf returns the vault tokens and public keys that a replaced StoredSignIn leaves to clean up.
// Upstream: apps/p4/plugins/ssh/access.ts:632-646 (`retiredOf`).
func RetiredOf(signIn StoredSignIn) []RetiredSecret {
	switch signIn.Kind {
	case SignInSystem:
		return nil
	case SignInPassword:
		return []RetiredSecret{{Token: signIn.Token}}
	case SignInManaged:
		return []RetiredSecret{{Token: signIn.Token, PublicKey: signIn.PublicKey}}
	case SignInPasted:
		out := []RetiredSecret{{Token: signIn.Token, PublicKey: signIn.PublicKey}}
		if signIn.Passphrase != "" {
			out = append(out, RetiredSecret{Token: signIn.Passphrase})
		}
		return out
	default:
		return nil
	}
}

func copyStagedForTest(staged Staged) *TestSignIn {
	if staged.Kind == StagedPassword {
		cp := make([]byte, len(staged.Password))
		copy(cp, staged.Password)
		return &TestSignIn{Kind: SignInPassword, Password: cp}
	}
	priv := make([]byte, len(staged.PrivateKey))
	copy(priv, staged.PrivateKey)
	var pass []byte
	if len(staged.Passphrase) > 0 {
		pass = make([]byte, len(staged.Passphrase))
		copy(pass, staged.Passphrase)
	}
	return &TestSignIn{
		Kind:       SignInKind("key"),
		PrivateKey: priv,
		Passphrase: pass,
		PublicKey:  staged.PublicKey,
	}
}

func clearTestSignIn(s *TestSignIn) {
	if s == nil {
		return
	}
	zeroBytes(s.Password)
	zeroBytes(s.PrivateKey)
	zeroBytes(s.Passphrase)
}

func noPasswordHereErr() error {
	msg := Message("noPasswordHere")
	return invalidErr("ssh: no password sign-in on this server", &msg)
}

func sameStringSlices(a, b []string) bool {
	if a == nil || len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
