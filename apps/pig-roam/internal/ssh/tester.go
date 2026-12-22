package ssh

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	testReachTimeout = 10 * time.Second
	testHostKeyAlias = "p4-ssh-test"
)

var testStepOrder = []TestStepName{StepReach, StepHostKey, StepSignIn, StepPi}

// TestSignIn describes how a Test connection signs in to the remote host.
// Upstream: apps/p4/plugins/ssh/tester.ts:45-53 (`TestSignIn`).
type TestSignIn struct {
	Kind         SignInKind
	Password     []byte
	PrivateKey   []byte
	Passphrase   []byte
	PublicKey    string
	IdentityFile string
}

// TestInstall requests installing Pi's public key with a password before checking key sign-in.
type TestInstall struct {
	PublicKey string
	Password  []byte
}

// TestPlan holds all inputs to RunTest.
// Upstream: apps/p4/plugins/ssh/tester.ts:59-65 (`TestPlan`).
type TestPlan struct {
	Address  SSHAddress
	HostKeys []string
	SignIn   *TestSignIn
	Install  *TestInstall
}

// TestTools supplies the server helpers and optional test hooks used by RunTest.
// Upstream: apps/p4/plugins/ssh/tester.ts:68-72 (`TestTools`).
type TestTools struct {
	Broker        *AskpassBroker
	Dir           string
	Daemons       func() PiEnvDaemons
	SSHConnection func(options SSHConnectOptions) SSHConnectionResult
	RemoteEnv     func(conn Connection, id string, cwd string) ExecutionEnv

	// Optional overrides for synthetic/offline testing (defaults use real OS / local tools).
	UserConfigPath string
	KnownHostsPath string
	SSHBin         string
	SSHKeygenBin   string
	AgentOptions   AgentOptions
	RouteOf        func(ctx context.Context, addr SSHAddress) (Route, error)
	LookupHost     func(ctx context.Context, host string) (string, error)
	DialTCP        func(ctx context.Context, addr string) error
	ScanHostKey    func(ctx context.Context, target PiEnvTarget) (ScanHostKeyResult, error)
}

type stepOutcome struct {
	status  TestStepStatus
	message *MessageData
	details string
	facts   []TestFact
}

// RunTest executes the four-step Test connection pipeline (reach -> hostKey -> signIn -> pi),
// reporting each state update via report, respecting ctx cancellation/deadline, and cleaning up
// every child process and temporary file before returning. RunTest never panics or leaks.
// Upstream: apps/p4/plugins/ssh/tester.ts:87-148 (`runTest`).
func RunTest(ctx context.Context, id string, plan TestPlan, tools TestTools, report func(TestRun)) TestRun {
	steps := make([]TestStep, len(testStepOrder))
	for i, name := range testStepOrder {
		steps[i] = TestStep{Step: name, Status: StepWaiting, Facts: []TestFact{}}
	}
	run := TestRun{
		Run:    id,
		Status: RunRunning,
		Steps:  steps,
	}
	finished := false
	emit := func(next TestRun) {
		if finished {
			return
		}
		run = next
		if report != nil {
			report(next.Clone())
		}
	}
	updateStep := func(name TestStepName, fn func(*TestStep)) {
		next := run.Clone()
		for i := range next.Steps {
			if next.Steps[i].Step == name {
				fn(&next.Steps[i])
				break
			}
		}
		emit(next)
	}
	end := func(status TestRunStatus) TestRun {
		next := run.Clone()
		next.Status = status
		for i := range next.Steps {
			if next.Steps[i].Status == StepWaiting {
				next.Steps[i].Status = StepSkipped
			}
		}
		emit(next)
		finished = true
		return run.Clone()
	}

	var randBuf [4]byte
	_, _ = rand.Read(randBuf[:])
	home := filepath.Join(tools.Dir, "t-"+hex.EncodeToString(randBuf[:]))

	var cleanups []func()
	defer func() {
		for i := len(cleanups) - 1; i >= 0; i-- {
			cleanups[i]()
		}
		_ = os.RemoveAll(home)
	}()

	failCurrent := func(err error) TestRun {
		var targetStep TestStepName
		for _, s := range run.Steps {
			if s.Status == StepRunning {
				targetStep = s.Step
				break
			}
		}
		if targetStep == "" {
			for _, s := range run.Steps {
				if s.Status == StepWaiting {
					targetStep = s.Step
					break
				}
			}
		}
		var prob Problem
		if ctx.Err() != nil {
			prob = Problem{Message: Message("testTimedOut"), Details: ""}
		} else {
			prob = ProblemOf(err)
		}
		if targetStep != "" {
			msg := prob.Message
			updateStep(targetStep, func(s *TestStep) {
				s.Status = StepFailed
				s.Message = &msg
				s.Details = prob.Details
			})
		}
		return end(RunFailed)
	}

	if err := os.Mkdir(home, 0o700); err != nil {
		return failCurrent(err)
	}

	err := runTestSteps(ctx, plan, tools, home, &cleanups, updateStep, func(f *HostKeyFinding) {
		next := run.Clone()
		next.HostKey = f
		emit(next)
	})
	if err != nil || ctx.Err() != nil {
		return failCurrent(err)
	}

	for _, s := range run.Steps {
		if s.Status == StepFailed {
			return end(RunFailed)
		}
	}
	for _, s := range run.Steps {
		if s.Status == StepAttention {
			return end(RunAttention)
		}
	}
	return end(RunPassed)
}

func runTestSteps(
	ctx context.Context,
	plan TestPlan,
	tools TestTools,
	home string,
	cleanups *[]func(),
	updateStep func(TestStepName, func(*TestStep)),
	setHostKey func(*HostKeyFinding),
) error {
	own := plan.SignIn != nil && plan.SignIn.Kind == SignInSystem

	// Step 1: Reach.
	updateStep(StepReach, func(s *TestStep) { s.Status = StepRunning })
	reached, err := testReach(ctx, plan.Address, own, tools)
	if err != nil {
		return err
	}
	updateStep(StepReach, func(s *TestStep) {
		s.Status = reached.status
		s.Message = reached.message
		s.Details = reached.details
		s.Facts = reached.facts
	})
	if reached.status == StepFailed {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	// Step 2: Host key.
	updateStep(StepHostKey, func(s *TestStep) { s.Status = StepRunning })
	auth := RouteAuthKey
	if plan.SignIn != nil && plan.SignIn.Kind == SignInPassword {
		auth = RouteAuthPassword
	}
	routePath := filepath.Join(home, "route")
	if !own {
		r, err := resolveTestRoute(ctx, plan.Address, tools)
		if err != nil {
			return err
		}
		if err := WriteResolvedRoute(routePath, plan.Address, r, auth); err != nil {
			return err
		}
	}

	target := PiEnvTarget{
		Host:           plan.Address.Host,
		User:           plan.Address.User,
		Port:           plan.Address.Port,
		KnownHostsFile: filepath.Join(home, "known_hosts"),
		HostKeyAlias:   testHostKeyAlias,
		SSH:            tools.SSHBin,
	}
	if !own {
		target.ConfigFile = routePath
	}

	scanTarget := target
	scanTarget.KnownHostsFile = filepath.Join(home, "scan")
	finding, prob := testHostKeyFinding(ctx, plan.Address, plan.HostKeys, scanTarget, tools)
	if prob != nil {
		msg := prob.Message
		updateStep(StepHostKey, func(s *TestStep) {
			s.Status = StepFailed
			s.Message = &msg
			s.Details = prob.Details
		})
		return nil
	}
	setHostKey(finding)
	if finding.Match != HostKeyTrusted {
		status := StepAttention
		if finding.Match == HostKeyChanged {
			status = StepFailed
		}
		msg := hostKeyMessage(*finding)
		updateStep(StepHostKey, func(s *TestStep) {
			s.Status = status
			s.Message = &msg
		})
		return nil
	}
	trustedMsg := Message("keyTrusted")
	updateStep(StepHostKey, func(s *TestStep) {
		s.Status = StepPassed
		s.Message = &trustedMsg
	})

	pinLines := make([]string, len(plan.HostKeys))
	for i, k := range plan.HostKeys {
		pinLines[i] = testHostKeyAlias + " " + k
	}
	if err := AcceptHostKey(target, pinLines); err != nil {
		return err
	}

	if plan.SignIn == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	// Step 3: Sign in.
	updateStep(StepSignIn, func(s *TestStep) { s.Status = StepRunning })
	signedTarget, signProb := testSignIn(ctx, plan, target, home, tools, cleanups)
	if signProb != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		msg := signProb.Message
		updateStep(StepSignIn, func(s *TestStep) {
			s.Status = StepFailed
			s.Message = &msg
			s.Details = signProb.Details
		})
		return nil
	}
	updateStep(StepSignIn, func(s *TestStep) { s.Status = StepPassed })
	if ctx.Err() != nil {
		return ctx.Err()
	}

	// Step 4: Pi on the host.
	updateStep(StepPi, func(s *TestStep) { s.Status = StepRunning })
	piOutcome := testPiOnHost(ctx, signedTarget, tools)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	updateStep(StepPi, func(s *TestStep) {
		s.Status = piOutcome.status
		s.Message = piOutcome.message
		s.Details = piOutcome.details
		s.Facts = piOutcome.facts
	})
	return nil
}

func resolveTestRoute(ctx context.Context, addr SSHAddress, tools TestTools) (Route, error) {
	if tools.RouteOf != nil {
		return tools.RouteOf(ctx, addr)
	}
	return routeOfWithSSH(ctx, tools.SSHBin, addr, tools.UserConfigPath)
}

func testReach(ctx context.Context, address SSHAddress, own bool, tools TestTools) (stepOutcome, error) {
	route, err := resolveTestRoute(ctx, address, tools)
	if err != nil {
		return stepOutcome{}, err
	}
	if route.Proxy {
		if own {
			msg := Message("throughProxy")
			return stepOutcome{status: StepSkipped, message: &msg, facts: []TestFact{}}, nil
		}
		msg := Message("needsJump")
		return stepOutcome{status: StepFailed, message: &msg, facts: []TestFact{}}, nil
	}

	var ip string
	if tools.LookupHost != nil {
		ip, err = tools.LookupHost(ctx, route.Hostname)
	} else {
		addrs, lookupErr := net.DefaultResolver.LookupHost(ctx, route.Hostname)
		if lookupErr != nil || len(addrs) == 0 {
			err = lookupErr
			if err == nil {
				err = errors.New("no addresses found")
			}
		} else {
			ip = addrs[0]
		}
	}
	if err != nil {
		msg := Message("noSuchHost")
		return stepOutcome{status: StepFailed, message: &msg, details: err.Error(), facts: []TestFact{}}, nil
	}

	facts := []TestFact{{
		Label: Message("factAddress"),
		Value: fmt.Sprintf("%s port %d", ip, route.Port),
	}}

	addrStr := net.JoinHostPort(ip, strconv.Itoa(route.Port))
	var dialErr error
	if tools.DialTCP != nil {
		dialErr = tools.DialTCP(ctx, addrStr)
	} else {
		dialer := net.Dialer{Timeout: testReachTimeout}
		conn, err := dialer.DialContext(ctx, "tcp", addrStr)
		if err != nil {
			dialErr = err
		} else {
			_ = conn.Close()
		}
	}

	if dialErr == nil {
		return stepOutcome{status: StepPassed, facts: facts}, nil
	}
	var msg MessageData
	var netErr net.Error
	switch {
	case errors.Is(dialErr, syscall.ECONNREFUSED) || strings.Contains(strings.ToLower(dialErr.Error()), "connection refused"):
		msg = Message("refused")
	case (errors.As(dialErr, &netErr) && netErr.Timeout()) || strings.Contains(strings.ToLower(dialErr.Error()), "timed out"):
		msg = Message("timedOut")
	default:
		msg = Message("unreachable")
	}
	return stepOutcome{
		status:  StepFailed,
		message: &msg,
		details: dialErr.Error(),
		facts:   facts,
	}, nil
}

func testHostKeyFinding(
	ctx context.Context,
	address SSHAddress,
	trusted []string,
	scan PiEnvTarget,
	tools TestTools,
) (*HostKeyFinding, *Problem) {
	var res ScanHostKeyResult
	var err error
	if tools.ScanHostKey != nil {
		res, err = tools.ScanHostKey(ctx, scan)
	} else {
		res, err = ScanHostKey(ctx, scan)
	}
	if err != nil {
		p := ProblemOf(err)
		return nil, &p
	}

	presented := make([]PresentedKey, 0, len(res.Lines))
	for _, line := range res.Lines {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 3 {
			continue
		}
		key := fields[1] + " " + fields[2]
		fp := FingerprintOf(key)
		presented = append(presented, PresentedKey{
			Key:         key,
			Type:        fp.Type,
			Fingerprint: fp.Fingerprint,
		})
	}
	trustedFacts := make([]KeyFacts, len(trusted))
	for i, k := range trusted {
		trustedFacts[i] = FingerprintOf(k)
	}

	makeFinding := func(match HostKeyMatch) (*HostKeyFinding, *Problem) {
		return &HostKeyFinding{
			Match:     match,
			Presented: presented,
			Trusted:   trustedFacts,
		}, nil
	}

	for _, p := range presented {
		if containsString(trusted, p.Key) {
			return makeFinding(HostKeyTrusted)
		}
	}
	if len(trusted) > 0 {
		return makeFinding(HostKeyChanged)
	}
	known := knownToUser(ctx, address, tools.KnownHostsPath, tools.SSHKeygenBin)
	for _, p := range presented {
		if containsString(known, p.Key) {
			return makeFinding(HostKeyKnown)
		}
	}
	return makeFinding(HostKeyNew)
}

func knownToUser(ctx context.Context, address SSHAddress, knownHostsPath, keygenBin string) []string {
	if knownHostsPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		knownHostsPath = filepath.Join(home, ".ssh", "known_hosts")
	}
	if _, err := os.Stat(knownHostsPath); err != nil {
		return nil
	}
	name := address.Host
	if address.Port != 0 && address.Port != 22 {
		name = fmt.Sprintf("[%s]:%d", address.Host, address.Port)
	}
	if keygenBin == "" {
		keygenBin = "ssh-keygen"
	}
	cmd := exec.CommandContext(ctx, keygenBin, "-F", name, "-f", knownHostsPath)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return nil
	}
	out := make([]string, 0)
	for _, line := range strings.Split(stdout.String(), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) >= 3 {
			out = append(out, fields[1]+" "+fields[2])
		}
	}
	return out
}

func hostKeyMessage(finding HostKeyFinding) MessageData {
	switch finding.Match {
	case HostKeyKnown:
		return Message("keyKnown")
	case HostKeyChanged:
		trustedFPs := make([]string, len(finding.Trusted))
		for i, k := range finding.Trusted {
			trustedFPs[i] = k.Fingerprint
		}
		presentedFPs := make([]string, len(finding.Presented))
		for i, k := range finding.Presented {
			presentedFPs[i] = k.Fingerprint
		}
		return Message("keyChanged", strings.Join(trustedFPs, ", "), strings.Join(presentedFPs, ", "))
	case HostKeyTrusted:
		return Message("keyTrusted")
	default:
		return Message("keyNew")
	}
}

func testSignIn(
	ctx context.Context,
	plan TestPlan,
	target PiEnvTarget,
	home string,
	tools TestTools,
	cleanups *[]func(),
) (PiEnvTarget, *Problem) {
	if plan.Install != nil {
		installTarget := target
		installTarget.ConfigFile = filepath.Join(home, "install-route")
		r, err := resolveTestRoute(ctx, plan.Address, tools)
		if err != nil {
			p := ProblemOf(err)
			return PiEnvTarget{}, &p
		}
		if err := WriteResolvedRoute(installTarget.ConfigFile, plan.Address, r, RouteAuthPassword); err != nil {
			p := ProblemOf(err)
			return PiEnvTarget{}, &p
		}
		master, err := startTestPasswordMaster(ctx, installTarget, plan.Install.Password, home, tools, cleanups)
		if err != nil {
			p := ProblemOf(err)
			return PiEnvTarget{}, &p
		}
		runTarget := installTarget
		runTarget.ControlPath = master.ControlPath
		if err := sshRun(ctx, runTarget, InstallCommand(plan.Install.PublicKey)); err != nil {
			_ = master.Close()
			p := ProblemOf(err)
			return PiEnvTarget{}, &p
		}
		_ = master.Close()
	}

	way := plan.SignIn
	switch way.Kind {
	case SignInPassword:
		master, err := startTestPasswordMaster(ctx, target, way.Password, home, tools, cleanups)
		if err != nil {
			p := ProblemOf(err)
			return PiEnvTarget{}, &p
		}
		out := target
		out.ControlPath = master.ControlPath
		return out, nil

	case SignInManaged, SignInPasted, SignInKind("key"):
		agentHome := filepath.Join(home, "a")
		agent := NewAgent(AgentPaths{
			Dir:     agentHome,
			PIDFile: filepath.Join(agentHome, "agent.pid"),
			Socket:  filepath.Join(agentHome, "agent.sock"),
		}, tools.AgentOptions)
		*cleanups = append(*cleanups, func() { _ = agent.Close() })

		var askEnv AskpassEnv
		if len(way.Passphrase) > 0 && tools.Broker != nil {
			grant := tools.Broker.Grant(way.Passphrase, 1)
			defer grant.Revoke()
			askEnv = grant.Env
		}
		if err := agent.Load(ctx, "", way.PublicKey, way.PrivateKey, askEnv); err != nil {
			p := ProblemOf(err)
			return PiEnvTarget{}, &p
		}
		pubFile := filepath.Join(home, "key.pub")
		if err := os.WriteFile(pubFile, []byte(way.PublicKey+"\n"), 0o600); err != nil {
			p := ProblemOf(err)
			return PiEnvTarget{}, &p
		}
		sock, err := agent.Socket(ctx)
		if err != nil {
			p := ProblemOf(err)
			return PiEnvTarget{}, &p
		}
		keyed := target
		keyed.IdentityFile = pubFile
		keyed.IdentityAgent = sock
		if err := sshRun(ctx, keyed, "exit 0"); err != nil {
			p := ProblemOf(err)
			return PiEnvTarget{}, &p
		}
		return keyed, nil

	case SignInSystem:
		own := target
		if way.IdentityFile != "" {
			own.IdentityFile = way.IdentityFile
		}
		if err := sshRun(ctx, own, "exit 0"); err != nil {
			p := ProblemOf(err)
			return PiEnvTarget{}, &p
		}
		return own, nil

	default:
		p := ProblemOf(fmt.Errorf("ssh: unsupported test sign-in kind %q", way.Kind))
		return PiEnvTarget{}, &p
	}
}

func startTestPasswordMaster(
	ctx context.Context,
	target PiEnvTarget,
	password []byte,
	home string,
	tools TestTools,
	cleanups *[]func(),
) (*Master, error) {
	if tools.Broker == nil {
		return nil, errors.New("ssh: askpass broker not configured")
	}
	grant := tools.Broker.Grant(password, PasswordAsks)
	defer grant.Revoke()

	var randBuf [3]byte
	_, _ = rand.Read(randBuf[:])
	sock := filepath.Join(home, "m-"+hex.EncodeToString(randBuf[:]))

	master, err := StartMaster(ctx, target, sock, grant.Env, func(pid int) error {
		*cleanups = append(*cleanups, func() { _ = terminateProcess(pid) })
		return nil
	})
	if err != nil {
		return nil, err
	}
	*cleanups = append(*cleanups, func() { _ = master.Close() })
	return master, nil
}

// InstallCommand builds the POSIX remote shell command that appends publicKey to
// ~/.ssh/authorized_keys once, safely single-quoted.
// Upstream: apps/p4/plugins/ssh/tester.ts:427-430 (`installCommand`).
func InstallCommand(publicKey string) string {
	quoted := posixQuote(strings.TrimSpace(publicKey))
	return fmt.Sprintf(
		"umask 077; mkdir -p ~/.ssh && touch ~/.ssh/authorized_keys && (grep -qxF %s ~/.ssh/authorized_keys || printf '%%s\\n' %s >> ~/.ssh/authorized_keys)",
		quoted,
		quoted,
	)
}

func sshRun(ctx context.Context, target PiEnvTarget, command string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	args, err := SSHArguments(target, true, target.KnownHostsFile)
	if err != nil {
		return err
	}
	sshBin := target.SSH
	if sshBin == "" {
		sshBin = "ssh"
	}
	cmd := exec.CommandContext(ctx, sshBin, append(args, command)...)
	cmd.WaitDelay = pipeGrace
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		diag := strings.TrimSpace(stderr.String())
		if diag != "" {
			return errors.New(diag)
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return fmt.Errorf("ssh exited %d", ee.ExitCode())
		}
		return err
	}
	return nil
}

func testPiOnHost(ctx context.Context, target PiEnvTarget, tools TestTools) stepOutcome {
	if tools.SSHConnection == nil {
		prob := ProblemOf(errors.New("ssh: sshConnection not configured"))
		return stepOutcome{status: StepFailed, message: &prob.Message, details: prob.Details, facts: []TestFact{}}
	}
	opened := ConnectTo(SSHTarget{
		Host:           target.Host,
		User:           target.User,
		Port:           target.Port,
		IdentityFile:   target.IdentityFile,
		IdentityAgent:  target.IdentityAgent,
		ConfigFile:     target.ConfigFile,
		ControlPath:    target.ControlPath,
		KnownHostsFile: target.KnownHostsFile,
		HostKeyAlias:   target.HostKeyAlias,
		Revision:       0,
	}, SSHConnecting{
		SSHConnection: tools.SSHConnection,
		PiEnvDaemons:  tools.Daemons,
	})
	defer func() {
		if opened.Connection != nil {
			_ = opened.Connection.Close()
		}
	}()

	info, err := opened.Connection.Info(ctx)
	if err != nil {
		prob := ProblemOf(err)
		return stepOutcome{status: StepFailed, message: &prob.Message, details: prob.Details, facts: []TestFact{}}
	}
	started := time.Now()
	if tools.RemoteEnv != nil {
		env := tools.RemoteEnv(opened.Connection, "pi.ssh:test", info.Home)
		if _, err := env.Exists(ctx, info.Home); err != nil {
			prob := ProblemOf(err)
			return stepOutcome{status: StepFailed, message: &prob.Message, details: prob.Details, facts: []TestFact{}}
		}
	}
	rtMs := time.Since(started).Milliseconds()
	if rtMs < 1 {
		rtMs = 1
	}
	return stepOutcome{
		status: StepPassed,
		facts: []TestFact{
			{Label: Message("factSystem"), Value: fmt.Sprintf("%s %s", info.OS, info.Arch)},
			{Label: Message("factHome"), Value: info.Home},
			{Label: Message("factRoundTrip"), Value: fmt.Sprintf("%d ms", rtMs)},
		},
	}
}
