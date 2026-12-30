// SPDX-License-Identifier: MIT

package sdk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/link"
)

const defaultKillTimeout = 5 * time.Second

// DialOptions configures spawning a standalone Go Roam plugin binary via DialProcess.
type DialOptions struct {
	// Dir is the working directory for the plugin process (optional).
	Dir string
	// Env specifies additional or overriding environment variables for the plugin process.
	// When nil, the child inherits the current process environment.
	Env []string
	// Stderr receives the plugin process's stderr output. Defaults to io.Discard.
	Stderr io.Writer
	// Principal is the Chord principal stamped on the plugin's link (optional).
	Principal data.Principal
	// Untrusted marks the link as untrusted (by default local compiled Go plugin
	// links are trusted).
	Untrusted bool
	// Codec overrides the Chord wire codec (defaults to link.BinaryCodec, protocol v6).
	Codec link.Codec
	// KillTimeout is how long Close waits for graceful exit after closing stdin
	// before killing the child process. Defaults to 5s.
	KillTimeout time.Duration
}

// RemotePlugin represents a live spawned Go Roam plugin subprocess connected
// over a chord/next/link protocol v6 stdio link.
type RemotePlugin struct {
	cmd         *exec.Cmd
	streamLink  *StreamLink
	killTimeout time.Duration
	principal   data.Principal
	trusted     bool
	codec       link.Codec

	exited   chan struct{}
	exitMu   sync.Mutex
	exitErr  error
	closeMu  sync.Mutex
	closing  bool
	closed   bool
	closeErr error
}

// DialProcess spawns binaryPath with args, connects a framed chord/next/link
// protocol v6 link over its stdin/stdout pipes, and returns a live RemotePlugin.
func DialProcess(ctx context.Context, binaryPath string, args []string, opts DialOptions) (*RemotePlugin, error) {
	if ctx == nil {
		//portlint:allow ctxmapping nil-context fallback for callers that omit ctx
		ctx = context.Background()
	}
	if binaryPath == "" {
		return nil, errors.New("chord/sdk: binaryPath is required")
	}

	//portlint:allow ctxmapping plugin subprocess lifetime is managed by RemotePlugin.Close(), not the dial context
	cmd := exec.Command(binaryPath, args...) //nolint:gosec // G204: DialProcess intentionally launches the caller-configured plugin binary
	configureSubprocess(cmd)
	if opts.Dir != "" {
		cmd.Dir = opts.Dir
	}
	if opts.Env != nil {
		cmd.Env = opts.Env
	}
	if opts.Stderr != nil {
		cmd.Stderr = opts.Stderr
	} else {
		cmd.Stderr = io.Discard
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("chord/sdk: stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("chord/sdk: stdout pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, fmt.Errorf("chord/sdk: start %s: %w", binaryPath, err)
	}

	killTimeout := opts.KillTimeout
	if killTimeout <= 0 {
		killTimeout = defaultKillTimeout
	}
	codec := opts.Codec
	if codec == nil {
		codec = link.BinaryCodec
	}
	principal := opts.Principal
	if principal == nil {
		principal = GoPluginPrincipal(binaryPath)
	}

	sl := NewStreamLink(stdout, stdin)
	rp := &RemotePlugin{
		cmd:         cmd,
		streamLink:  sl,
		killTimeout: killTimeout,
		principal:   principal,
		trusted:     !opts.Untrusted,
		codec:       codec,
		exited:      make(chan struct{}),
	}

	go func() {
		waitErr := cmd.Wait()
		rp.exitMu.Lock()
		rp.exitErr = waitErr
		rp.exitMu.Unlock()
		sl.Close()
		close(rp.exited)
	}()

	// If ctx is already cancelled before returning, tear down cleanly.
	if err := ctx.Err(); err != nil {
		_ = rp.Close()
		return nil, err
	}

	return rp, nil
}

// Link returns the chord/next/link.Link connected to the plugin's stdio.
func (p *RemotePlugin) Link() link.Link {
	return p.streamLink
}

// Exited returns a channel that is closed when the plugin subprocess exits.
func (p *RemotePlugin) Exited() <-chan struct{} {
	return p.exited
}

// ExitErr returns the error returned by cmd.Wait once Exited is closed (nil before exit).
func (p *RemotePlugin) ExitErr() error {
	p.exitMu.Lock()
	defer p.exitMu.Unlock()
	return p.exitErr
}

// PID returns the OS process ID of the spawned plugin subprocess.
func (p *RemotePlugin) PID() int {
	if p.cmd != nil && p.cmd.Process != nil {
		return p.cmd.Process.Pid
	}
	return 0
}

// ResolvedLink returns a host.ResolvedLink suitable for returning from host.RouteOptions.Resolve.
func (p *RemotePlugin) ResolvedLink(principal data.Principal) host.ResolvedLink {
	if principal == nil {
		principal = p.principal
	}
	return host.ResolvedLink{
		Link:      p.streamLink,
		Principal: principal,
		Trusted:   p.trusted,
		Codec:     p.codec,
	}
}

// AttachHost connects the plugin's link to h as a parent link via h.Connect.
// Useful when h is a standalone client host talking directly to a single plugin.
func (p *RemotePlugin) AttachHost(ctx context.Context, h host.Host, opts host.LinkOptions) error {
	if opts.Principal == nil {
		opts.Principal = p.principal
	}
	if opts.Codec == nil {
		opts.Codec = p.codec
	}
	if !opts.Trusted {
		opts.Trusted = p.trusted
	}
	return h.Connect(p.streamLink, opts, ctx)
}

// Close closes the stdio link to signal graceful shutdown to the plugin process,
// waits up to KillTimeout for it to exit, and kills it if it does not exit in time.
func (p *RemotePlugin) Close() error {
	p.closeMu.Lock()
	if p.closed {
		err := p.closeErr
		p.closeMu.Unlock()
		return err
	}
	p.closing = true
	p.closeMu.Unlock()

	p.streamLink.Close()

	timer := time.NewTimer(p.killTimeout)
	defer timer.Stop()

	var err error
	select {
	case <-p.exited:
	case <-timer.C:
		if p.cmd != nil && p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
		<-p.exited
		err = errors.New("chord/sdk: plugin did not exit cleanly; killed")
	}

	p.closeMu.Lock()
	p.closed = true
	p.closeErr = err
	p.closeMu.Unlock()
	return err
}
