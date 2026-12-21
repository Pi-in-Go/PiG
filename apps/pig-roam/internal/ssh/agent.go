package ssh

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	noAgentMessage    = "ssh: ssh-agent is not available on this machine, and a key PiG Roam makes needs it; use this machine's SSH setup instead"
	agentStartTimeout = 5 * time.Second
)

// AgentPaths holds the pid file, private temp folder, and socket path for Pi's private ssh-agent.
// Upstream: apps/p4/plugins/ssh/agent.ts (`AgentPaths`).
type AgentPaths struct {
	PIDFile string
	Dir     string
	Socket  string
}

// GetAgentPaths returns deterministic agent paths derived from dataDir.
// Upstream: apps/p4/plugins/ssh/agent.ts:23-26 (`agentPaths`).
func GetAgentPaths(dataDir string) AgentPaths {
	sum := sha256.Sum256([]byte(dataDir))
	dir := filepath.Join(os.TempDir(), "p4-ssh-"+hex.EncodeToString(sum[:])[:16])
	return AgentPaths{
		PIDFile: filepath.Join(dataDir, "ssh", "agent.pid"),
		Dir:     dir,
		Socket:  filepath.Join(dir, "agent.sock"),
	}
}

// AgentOptions allows overriding binary paths for deterministic tests.
type AgentOptions struct {
	SSHAgentBin string
	SSHAddBin   string
}

type runningAgent struct {
	cmd    *exec.Cmd
	pid    int
	socket string
	exited chan struct{}

	mu     sync.Mutex
	loaded map[SSHHostID]string
}

// Agent manages Pi's private ssh-agent process tied to the server lifecycle.
// Upstream: apps/p4/plugins/ssh/agent.ts (`Agent`).
type Agent struct {
	paths    AgentPaths
	agentBin string
	addBin   string

	mu       sync.Mutex
	running  *runningAgent
	starting chan struct{}
	closed   bool
}

// NewAgent creates an Agent for paths.
func NewAgent(paths AgentPaths, opts ...AgentOptions) *Agent {
	agentBin := "ssh-agent"
	addBin := "ssh-add"
	if len(opts) > 0 {
		if opts[0].SSHAgentBin != "" {
			agentBin = opts[0].SSHAgentBin
		}
		if opts[0].SSHAddBin != "" {
			addBin = opts[0].SSHAddBin
		}
	}
	return &Agent{
		paths:    paths,
		agentBin: agentBin,
		addBin:   addBin,
	}
}

// Socket returns the running agent's socket path, starting the agent if needed.
// Upstream: apps/p4/plugins/ssh/agent.ts:54-56 (`socket`).
func (a *Agent) Socket(ctx context.Context) (string, error) {
	r, err := a.ensureRunning(ctx)
	if err != nil {
		return "", err
	}
	return r.socket, nil
}

// Holds reports whether machine's key with publicKey is currently loaded in the running agent.
// Upstream: apps/p4/plugins/ssh/agent.ts:59-61 (`holds`).
func (a *Agent) Holds(ctx context.Context, machine SSHHostID, publicKey string) (bool, error) {
	r, err := a.ensureRunning(ctx)
	if err != nil {
		return false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.loaded[machine] == publicKey, nil
}

// Load adds machine's private key to the agent over ssh-add's stdin, supplying any passphrase
// via askpass (never on a command line).
// Upstream: apps/p4/plugins/ssh/agent.ts:67-71 (`load`).
func (a *Agent) Load(ctx context.Context, machine SSHHostID, publicKey string, key []byte, askpass AskpassEnv) error {
	r, err := a.ensureRunning(ctx)
	if err != nil {
		return err
	}
	if err := a.sshAdd(ctx, r.socket, []string{"-q", "-"}, key, askpass); err != nil {
		return err
	}
	r.mu.Lock()
	r.loaded[machine] = publicKey
	r.mu.Unlock()
	return nil
}

// PublicKeys returns the public keys currently held by the agent as authorized_keys lines.
// Upstream: apps/p4/plugins/ssh/agent.ts:74-76 (`publicKeys`).
func (a *Agent) PublicKeys(ctx context.Context) ([]string, error) {
	r, err := a.ensureRunning(ctx)
	if err != nil {
		return nil, err
	}
	return a.listLines(ctx, r.socket)
}

// Remove removes publicKey from the agent and confirms removal against `ssh-add -L`.
// If removal cannot be confirmed, the entire agent is stopped so no key remains loaded.
// Upstream: apps/p4/plugins/ssh/agent.ts:82-94 (`remove`).
func (a *Agent) Remove(ctx context.Context, publicKey string) error {
	a.mu.Lock()
	r := a.running
	a.mu.Unlock()
	if r == nil {
		return nil
	}
	_ = a.sshAdd(ctx, r.socket, []string{"-q", "-d", "-"}, []byte(publicKey+"\n"), nil)
	listed, err := a.listKeys(ctx, r.socket)
	if err == nil && !containsString(listed, publicKeyBlob(publicKey)) {
		r.mu.Lock()
		for host, loaded := range r.loaded {
			if loaded == publicKey {
				delete(r.loaded, host)
			}
		}
		r.mu.Unlock()
		return nil
	}
	return a.stopRunning(r)
}

// Close stops the agent (if running) and waits for its process exit and cleanup.
// Upstream: apps/p4/plugins/ssh/agent.ts:97-101 (`close`).
func (a *Agent) Close() error {
	a.mu.Lock()
	a.closed = true
	for a.starting != nil {
		wait := a.starting
		a.mu.Unlock()
		<-wait
		a.mu.Lock()
	}
	r := a.running
	a.running = nil
	a.mu.Unlock()

	if r != nil {
		return a.stopRunning(r)
	}
	return nil
}

func (a *Agent) ensureRunning(ctx context.Context) (*runningAgent, error) {
	for {
		a.mu.Lock()
		if a.closed {
			a.mu.Unlock()
			return nil, errors.New("ssh: PiG Roam's agent closed")
		}
		if a.running != nil {
			r := a.running
			select {
			case <-r.exited:
				a.running = nil
			default:
				a.mu.Unlock()
				return r, nil
			}
		}
		if a.starting != nil {
			wait := a.starting
			a.mu.Unlock()
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		done := make(chan struct{})
		a.starting = done
		a.mu.Unlock()

		r, err := a.startAgent()

		a.mu.Lock()
		a.starting = nil
		close(done)
		if err != nil {
			a.mu.Unlock()
			return nil, err
		}
		if a.closed {
			a.mu.Unlock()
			_ = a.stopRunning(r)
			return nil, errors.New("ssh: PiG Roam's agent closed")
		}
		a.running = r
		a.mu.Unlock()

		go func(ra *runningAgent) {
			<-ra.exited
			a.mu.Lock()
			if a.running == ra {
				a.running = nil
			}
			a.mu.Unlock()
		}(r)
		return r, nil
	}
}

func (a *Agent) startAgent() (*runningAgent, error) {
	if err := StopStale(a.paths.PIDFile, "ssh-agent"); err != nil {
		return nil, err
	}
	if err := os.RemoveAll(a.paths.Dir); err != nil {
		return nil, err
	}
	// Single Mkdir (not MkdirAll): folder must be newly created and private by this process.
	if err := os.Mkdir(a.paths.Dir, 0o700); err != nil {
		return nil, err
	}

	cmd := exec.Command(a.agentBin, "-D", "-a", a.paths.Socket)
	var stderrBuf lockedBuffer
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(a.paths.Dir)
		return nil, fmt.Errorf("%s: %w", noAgentMessage, err)
	}

	pid := cmd.Process.Pid
	exited := make(chan struct{})
	var exitErr error
	go func() {
		exitErr = cmd.Wait()
		_ = os.RemoveAll(a.paths.Dir)
		if storedPID, ok := ReadPID(a.paths.PIDFile); ok && storedPID == pid {
			_ = os.Remove(a.paths.PIDFile)
		}
		close(exited)
	}()

	deadline := time.Now().Add(agentStartTimeout)
	for {
		select {
		case <-exited:
			diag := strings.TrimSpace(stderrBuf.String())
			if diag == "" && exitErr != nil {
				diag = exitErr.Error()
			}
			return nil, fmt.Errorf("%s (it exited: %s)", noAgentMessage, diag)
		default:
		}
		if _, err := os.Stat(a.paths.Socket); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			<-exited
			return nil, fmt.Errorf("ssh: ssh-agent made no socket within %.0f s: %s", agentStartTimeout.Seconds(), strings.TrimSpace(stderrBuf.String()))
		}
		time.Sleep(10 * time.Millisecond)
	}

	if err := os.MkdirAll(filepath.Dir(a.paths.PIDFile), 0o700); err != nil {
		_ = cmd.Process.Kill()
		<-exited
		return nil, err
	}
	if err := os.WriteFile(a.paths.PIDFile, []byte(strconv.Itoa(pid)+"\n"), 0o600); err != nil {
		_ = cmd.Process.Kill()
		<-exited
		return nil, err
	}

	return &runningAgent{
		cmd:    cmd,
		pid:    pid,
		socket: a.paths.Socket,
		exited: exited,
		loaded: make(map[SSHHostID]string),
	}, nil
}

func (a *Agent) stopRunning(r *runningAgent) error {
	if r == nil {
		return nil
	}
	_ = terminateProcess(r.pid)
	select {
	case <-r.exited:
	case <-time.After(2 * time.Second):
		if r.cmd.Process != nil {
			_ = r.cmd.Process.Kill()
		}
		<-r.exited
	}
	a.mu.Lock()
	if a.running == r {
		a.running = nil
	}
	a.mu.Unlock()
	return nil
}

func (a *Agent) listLines(ctx context.Context, socket string) ([]string, error) {
	code, stdout, stderr, err := a.runAdd(ctx, []string{"-L"}, socket, nil, nil)
	if err != nil {
		return nil, err
	}
	if code == 1 && strings.Contains(strings.ToLower(stdout+stderr), "no identities") {
		return []string{}, nil
	}
	if code != 0 {
		return nil, fmt.Errorf("ssh: ssh-add -L failed (%d)", code)
	}
	lines := make([]string, 0)
	for _, line := range strings.Split(stdout, "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines, nil
}

func (a *Agent) listKeys(ctx context.Context, socket string) ([]string, error) {
	lines, err := a.listLines(ctx, socket)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		out = append(out, publicKeyBlob(strings.TrimSpace(line)))
	}
	return out, nil
}

func (a *Agent) sshAdd(ctx context.Context, socket string, args []string, input []byte, askpass AskpassEnv) error {
	code, _, stderr, err := a.runAdd(ctx, args, socket, input, askpass)
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("ssh: ssh-add failed (%d): %s", code, strings.TrimSpace(stderr))
	}
	return nil
}

func (a *Agent) runAdd(ctx context.Context, args []string, socket string, input []byte, askpass AskpassEnv) (int, string, string, error) {
	cmd := exec.CommandContext(ctx, a.addBin, args...)
	extra := make(map[string]string, len(askpass)+1)
	for k, v := range askpass {
		extra[k] = v
	}
	extra["SSH_AUTH_SOCK"] = socket
	cmd.Env = mergeEnv(nil, extra)
	cmd.Stdin = bytes.NewReader(input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return 0, stdout.String(), stderr.String(), nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), stdout.String(), stderr.String(), nil
	}
	return -1, stdout.String(), stderr.String(), err
}

func publicKeyBlob(publicKey string) string {
	fields := strings.Fields(publicKey)
	if len(fields) >= 2 {
		return fields[0] + " " + fields[1]
	}
	return strings.TrimSpace(publicKey)
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
