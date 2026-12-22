package ssh

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RemotePlatform describes a remote host's OS, architecture, and home directory.
// Upstream: packages/env/src/ssh.ts (`RemotePlatform`).
type RemotePlatform struct {
	Platform string   `json:"platform"` // "linux" | "android" | "darwin" | "windows"
	Arch     string   `json:"arch"`     // "x64" | "arm64"
	Home     string   `json:"home"`
	DataHome string   `json:"dataHome,omitempty"`
	Shell    string   `json:"shell,omitempty"`
	Warnings []string `json:"warnings"`
}

// ConnectionInfo holds the remote daemon's hello response.
type ConnectionInfo struct {
	OS   string `json:"os"`
	Arch string `json:"arch"`
	Home string `json:"home"`
}

// PiEnvDaemons finds the packaged pi-env daemon binary for a detected remote system.
// Upstream: @earendil-works/p4/v1/worker (`PiEnvDaemons`).
type PiEnvDaemons interface {
	Local() string
	For(remote RemotePlatform) (string, bool)
}

// DaemonsFunc adapts a lookup function to PiEnvDaemons.
type DaemonsFunc struct {
	LocalPath string
	Lookup    func(remote RemotePlatform) (string, bool)
}

func (d DaemonsFunc) Local() string { return d.LocalPath }
func (d DaemonsFunc) For(remote RemotePlatform) (string, bool) {
	if d.Lookup == nil {
		return "", false
	}
	return d.Lookup(remote)
}

// pipeGrace is how long a finished or killed ssh waits for a ProxyCommand that still holds its output.
const pipeGrace = time.Second

// PiEnvTarget describes how to reach a machine with the system `ssh` binary.
// Upstream: packages/env/src/ssh.ts (`SshTarget`).
type PiEnvTarget struct {
	Host           string `json:"host"`
	User           string `json:"user,omitempty"`
	Port           int    `json:"port,omitempty"`
	IdentityFile   string `json:"identityFile,omitempty"`
	IdentityAgent  string `json:"identityAgent,omitempty"`
	KnownHostsFile string `json:"knownHostsFile"`
	HostKeyAlias   string `json:"hostKeyAlias"`
	SSH            string `json:"ssh,omitempty"`
	ConfigFile     string `json:"configFile,omitempty"`
	ControlPath    string `json:"controlPath,omitempty"`
}

// SSHConnectOptions is passed to SSHConnectionFunc to create a pi-env SSH connection.
type SSHConnectOptions struct {
	PiEnvTarget
	Binary func(remote RemotePlatform) (string, error)
}

// Connection is an active pi-env connection to a remote SSH host.
type Connection interface {
	Info(ctx context.Context) (ConnectionInfo, error)
	Close() error
}

// ExecutionEnv executes workspace operations on a remote host.
type ExecutionEnv interface {
	ID() string
	Cwd() string
	Exists(ctx context.Context, path string) (bool, error)
}

// MachineProcessOptions configures a program started on an SSH host.
type MachineProcessOptions struct {
	Argv []string
	Cwd  string
	Env  map[string]string
}

// MachineProcess is a process running on an SSH host.
type MachineProcess interface {
	Wait() error
	Kill() error
}

// HarnessLocation names a machine and folder on it.
type HarnessLocation struct {
	Machine SSHHostID
	Folder  string
}

// SSHConnectionResult is returned by SSHConnectionFunc: the connection and its detected remote platform.
type SSHConnectionResult struct {
	Connection Connection
	Remote     func() *RemotePlatform
}

// HostKeyUnknownError indicates the host key is not in knownHostsFile.
type HostKeyUnknownError struct{ Msg string }

func (e *HostKeyUnknownError) Error() string { return e.Msg }

// HostKeyChangedError indicates the host key differs from the pinned key in knownHostsFile.
type HostKeyChangedError struct{ Msg string }

func (e *HostKeyChangedError) Error() string { return e.Msg }

// SSHError records a failed ssh invocation with exit code and stderr.
type SSHError struct {
	Msg      string
	ExitCode int
	HasCode  bool
	Stderr   string
}

func (e *SSHError) Error() string { return e.Msg }

var (
	reValidKeyType = regexp.MustCompile(`^(ssh-[a-z0-9-]+|ecdsa-sha2-[a-z0-9-]+|sk-[a-z0-9@.-]+)$`)
	reValidKeyBlob = regexp.MustCompile(`^[A-Za-z0-9+/]+={0,2}$`)
)

// checkSSHField rejects empty values, leading `-`, whitespace, control chars, or option injection.
func checkSSHField(name, value string) error {
	if value == "" || strings.HasPrefix(value, "-") || !sshWordPattern.MatchString(value) {
		return fmt.Errorf("invalid %s: %q", name, value)
	}
	if strings.ContainsAny(value, `"'`+"`"+`;|&$<>()`) {
		return fmt.Errorf("invalid %s: %q", name, value)
	}
	if dangerousOptionPattern.MatchString(value) && strings.Contains(value, "=") {
		return fmt.Errorf("invalid %s: %q", name, value)
	}
	return nil
}

// checkSSHPath validates a path used inside an ssh -o Option="..." or -F flag.
// Rejects empty paths, leading `-`, quotes, control characters, and option-injection assignments.
func checkSSHPath(name, p string) error {
	if p == "" || strings.HasPrefix(p, "-") {
		return fmt.Errorf("invalid %s: %q", name, p)
	}
	for i := 0; i < len(p); i++ {
		b := p[i]
		if b == '"' || b < 0x20 || b == 0x7f {
			return fmt.Errorf("invalid %s: %q", name, p)
		}
	}
	if dangerousOptionPattern.MatchString(p) && strings.Contains(p, "=") {
		return fmt.Errorf("invalid %s: %q", name, p)
	}
	return nil
}

// quoteSSHConfigPath quotes a validated path for ssh options that expand `%` tokens.
// Upstream: packages/env/src/ssh.ts:87-90 (`configPath`).
func quoteSSHConfigPath(name, p string) (string, error) {
	if err := checkSSHPath(name, p); err != nil {
		return "", err
	}
	return `"` + strings.ReplaceAll(p, "%", "%%") + `"`, nil
}

// SSHArguments builds hardened argv for `ssh` up to `-- <host>`.
// Enforces: no leading `-` in fields/paths, `--` before host, PermitLocalCommand=no,
// RemoteCommand=none, ClearAllForwardings=yes, strict known_hosts isolation.
// Upstream: packages/env/src/ssh.ts:100-163 (`sshArguments`).
func SSHArguments(target PiEnvTarget, strictHostKeys bool, knownHostsFile string) ([]string, error) {
	if knownHostsFile == "" {
		knownHostsFile = target.KnownHostsFile
	}
	if err := checkSSHField("host", target.Host); err != nil {
		return nil, err
	}
	if err := checkSSHField("host key alias", target.HostKeyAlias); err != nil {
		return nil, err
	}
	if target.User != "" {
		if err := checkSSHField("user", target.User); err != nil {
			return nil, err
		}
	}
	if target.Port != 0 && (target.Port < MinPort || target.Port > MaxPort) {
		return nil, fmt.Errorf("invalid port: %d", target.Port)
	}
	quotedKnownHosts, err := quoteSSHConfigPath("known hosts file", knownHostsFile)
	if err != nil {
		return nil, err
	}

	args := make([]string, 0, 56)
	if target.ConfigFile != "" {
		if err := checkSSHPath("config file", target.ConfigFile); err != nil {
			return nil, err
		}
		args = append(args, "-F", target.ConfigFile)
	}

	controlPathVal := "none"
	if target.ControlPath != "" {
		q, err := quoteSSHConfigPath("control path", target.ControlPath)
		if err != nil {
			return nil, err
		}
		controlPathVal = q
	}

	strictVal := "accept-new"
	if strictHostKeys {
		strictVal = "yes"
	}

	args = append(args,
		"-T", "-a", "-x",
		"-o", "BatchMode=yes",
		"-o", "ClearAllForwardings=yes",
		"-o", "ForwardAgent=no",
		"-o", "ForwardX11=no",
		"-o", "ControlMaster=no",
		"-o", "ControlPath="+controlPathVal,
		"-o", "RemoteCommand=none",
		"-o", "PermitLocalCommand=no",
		"-o", "SendEnv=-*",
		"-o", "ConnectTimeout=15",
		"-o", "ServerAliveInterval=15",
		"-o", "StrictHostKeyChecking="+strictVal,
		"-o", "UserKnownHostsFile="+quotedKnownHosts,
		"-o", "GlobalKnownHostsFile=none",
		"-o", "IgnoreUnknown=KnownHostsCommand",
		"-o", "KnownHostsCommand=none",
		"-o", "VerifyHostKeyDNS=no",
		"-o", "UpdateHostKeys=no",
		"-o", "HashKnownHosts=no",
		"-o", "HostKeyAlias="+target.HostKeyAlias,
	)

	if target.User != "" {
		args = append(args, "-l", target.User)
	}
	if target.Port != 0 {
		args = append(args, "-p", strconv.Itoa(target.Port))
	}
	if target.IdentityFile != "" {
		q, err := quoteSSHConfigPath("identity file", target.IdentityFile)
		if err != nil {
			return nil, err
		}
		args = append(args,
			"-o", "IdentityFile="+q,
			"-o", "IdentitiesOnly=yes",
		)
	}
	if target.IdentityAgent != "" {
		q, err := quoteSSHConfigPath("identity agent", target.IdentityAgent)
		if err != nil {
			return nil, err
		}
		args = append(args,
			"-o", "IdentityAgent="+q,
			"-o", "PreferredAuthentications=publickey",
			"-o", "GSSAPIAuthentication=no",
			"-o", "HostbasedAuthentication=no",
			"-o", "PKCS11Provider=none",
			"-o", "AddKeysToAgent=no",
		)
	}
	args = append(args, "--", target.Host)
	return args, nil
}

// knownHostsLocks serializes atomic rewrites per known_hosts file path.
var knownHostsLocks sync.Map // map[string]*sync.Mutex

func lockKnownHostsFile(path string) func() {
	clean := filepath.Clean(path)
	v, _ := knownHostsLocks.LoadOrStore(clean, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func parseHostKeyLine(alias, line string) (keyType, keyBlob string, err error) {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) < 3 || fields[0] != alias || !reValidKeyType.MatchString(fields[1]) || !reValidKeyBlob.MatchString(fields[2]) {
		return "", "", fmt.Errorf("not a host key line for %s: %q", alias, line)
	}
	return fields[1], fields[2], nil
}

func changeKnownHosts(file string, fn func(existing []string) ([]string, error)) error {
	unlock := lockKnownHostsFile(file)
	defer unlock()

	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	var existing []string
	if raw, err := os.ReadFile(file); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if line != "" {
				existing = append(existing, line)
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	next, err := fn(existing)
	if err != nil {
		return err
	}

	var buf [6]byte
	_, _ = rand.Read(buf[:])
	tmp := file + "." + hex.EncodeToString(buf[:]) + ".tmp"
	content := ""
	if len(next) > 0 {
		content = strings.Join(next, "\n") + "\n"
	}
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(content); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, file); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// AcceptHostKey adds plain `<alias> <type> <key>` lines to target.KnownHostsFile atomically.
// Refuses with HostKeyChangedError if a different key of the same type is already trusted.
// Upstream: packages/env/src/ssh.ts:325-346 (`acceptHostKey`).
func AcceptHostKey(target PiEnvTarget, lines []string) error {
	alias := target.HostKeyAlias
	if err := checkSSHField("host key alias", alias); err != nil {
		return err
	}
	type parsed struct {
		line    string
		keyType string
		keyBlob string
	}
	accepted := make([]parsed, 0, len(lines))
	for _, line := range lines {
		kt, kb, err := parseHostKeyLine(alias, line)
		if err != nil {
			return err
		}
		accepted = append(accepted, parsed{line: strings.TrimSpace(line), keyType: kt, keyBlob: kb})
	}
	return changeKnownHosts(target.KnownHostsFile, func(existing []string) ([]string, error) {
		trusted := make(map[string]string)
		for _, line := range existing {
			fields := strings.Fields(strings.TrimSpace(line))
			if len(fields) >= 3 && fields[0] == alias {
				trusted[fields[1]] = fields[2]
			}
		}
		out := append([]string(nil), existing...)
		for _, item := range accepted {
			if known, ok := trusted[item.keyType]; ok {
				if known == item.keyBlob {
					continue
				}
				return nil, &HostKeyChangedError{
					Msg: fmt.Sprintf("The %s host key of %s changed; forget the old key first", item.keyType, target.Host),
				}
			}
			trusted[item.keyType] = item.keyBlob
			out = append(out, item.line)
		}
		return out, nil
	})
}

// ForgetHostKey removes every trusted key stored under target.HostKeyAlias atomically.
// Upstream: packages/env/src/ssh.ts:349-353 (`forgetHostKey`).
func ForgetHostKey(target PiEnvTarget) error {
	if target.HostKeyAlias == "" {
		return nil
	}
	return changeKnownHosts(target.KnownHostsFile, func(existing []string) ([]string, error) {
		out := make([]string, 0, len(existing))
		for _, line := range existing {
			fields := strings.Fields(strings.TrimSpace(line))
			if len(fields) > 0 && fields[0] == target.HostKeyAlias {
				continue
			}
			out = append(out, line)
		}
		return out, nil
	})
}

// ScanHostKeyResult holds the lines and fingerprints returned by ScanHostKey.
type ScanHostKeyResult struct {
	Lines        []string
	Fingerprints []string
}

// ScanHostKey connects once with StrictHostKeyChecking=accept-new into a temporary
// known_hosts file to capture the host keys presented by target.
// Upstream: packages/env/src/ssh.ts:249-274 (`scanHostKey`).
func ScanHostKey(ctx context.Context, target PiEnvTarget) (ScanHostKeyResult, error) {
	dir, err := os.MkdirTemp("", "pi-env-hostkey-*")
	if err != nil {
		return ScanHostKeyResult{}, err
	}
	defer os.RemoveAll(dir)

	scanned := filepath.Join(dir, "known_hosts")
	args, err := SSHArguments(target, false, scanned)
	if err != nil {
		return ScanHostKeyResult{}, err
	}
	sshBin := target.SSH
	if sshBin == "" {
		sshBin = "ssh"
	}

	runCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, sshBin, append(args, "exit 0")...)
	cmd.WaitDelay = pipeGrace
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	_ = cmd.Run() // Authentication may fail; the key is recorded before auth.

	raw, readErr := os.ReadFile(scanned)
	var lines []string
	if readErr == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.TrimSpace(line) != "" {
				lines = append(lines, line)
			}
		}
	}
	if len(lines) == 0 {
		diag := strings.TrimSpace(stderr.String())
		if diag != "" {
			return ScanHostKeyResult{}, fmt.Errorf("No host key received from %s: %s", target.Host, diag)
		}
		return ScanHostKeyResult{}, fmt.Errorf("No host key received from %s", target.Host)
	}
	fps := make([]string, 0, len(lines))
	for _, line := range lines {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 3 {
			fp := FingerprintOf(fields[1] + " " + fields[2])
			fps = append(fps, fp.Fingerprint)
		}
	}
	return ScanHostKeyResult{Lines: lines, Fingerprints: fps}, nil
}
