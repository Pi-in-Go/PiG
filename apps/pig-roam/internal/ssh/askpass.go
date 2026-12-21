package ssh

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
)

// AskpassEnv holds non-secret environment variables given to ssh / ssh-add so SSH_ASKPASS
// can fetch the granted secret from AskpassBroker.
// Upstream: apps/p4/plugins/ssh/askpass.ts (`AskpassEnv`).
type AskpassEnv map[string]string

// AskpassGrant holds the environment for one secret grant and a Revoke function that zeroes it.
// Upstream: apps/p4/plugins/ssh/askpass.ts (`AskpassGrant`).
type AskpassGrant struct {
	Env    AskpassEnv
	Revoke func()
}

// AskpassOptions configures an AskpassBroker.
type AskpassOptions struct {
	// NodePath overrides the Node binary used by the helper script (e.g. testing paths with spaces).
	NodePath string
	// HelperExec overrides the helper executable command directly (advanced/testing).
	HelperExec string
}

type askpassEntry struct {
	secret []byte
	uses   int
}

// AskpassBroker serves one-time / bounded-use secrets over a private local socket so secrets
// never appear on command lines, in process environments, or on disk.
// Upstream: apps/p4/plugins/ssh/askpass.ts (`AskpassBroker`).
type AskpassBroker struct {
	listener   net.Listener
	network    string
	address    string
	helper     string
	cleanupDir string

	mu     sync.Mutex
	grants map[string]*askpassEntry
	closed bool
	wg     sync.WaitGroup
}

// StartAskpassBroker starts an AskpassBroker in dir (a private folder owned by the server).
// Upstream: apps/p4/plugins/ssh/askpass.ts:52-90 (`AskpassBroker.start`).
func StartAskpassBroker(dir string, opts ...AskpassOptions) (*AskpassBroker, error) {
	var opt AskpassOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	listener, network, address, cleanupDir, err := listenAskpassSocket(dir)
	if err != nil {
		return nil, fmt.Errorf("ssh: start askpass listener: %w", err)
	}
	helper, err := writeAskpassHelper(dir, network, opt)
	if err != nil {
		_ = listener.Close()
		if cleanupDir != "" {
			_ = os.RemoveAll(cleanupDir)
		}
		return nil, fmt.Errorf("ssh: write askpass helper: %w", err)
	}
	b := &AskpassBroker{
		listener:   listener,
		network:    network,
		address:    address,
		helper:     helper,
		cleanupDir: cleanupDir,
		grants:     make(map[string]*askpassEntry),
	}
	b.wg.Add(1)
	go b.serve()
	return b, nil
}

func (b *AskpassBroker) serve() {
	defer b.wg.Done()
	for {
		conn, err := b.listener.Accept()
		if err != nil {
			return
		}
		b.wg.Add(1)
		go func(c net.Conn) {
			defer b.wg.Done()
			defer c.Close()
			b.handleConn(c)
		}(conn)
	}
}

func (b *AskpassBroker) handleConn(conn net.Conn) {
	reader := bufio.NewReader(io.LimitReader(conn, 256))
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return
	}
	id := strings.TrimRight(line, "\r\n")
	if id == "" {
		return
	}

	b.mu.Lock()
	entry, ok := b.grants[id]
	if !ok {
		b.mu.Unlock()
		return
	}
	payload := make([]byte, len(entry.secret))
	copy(payload, entry.secret)
	entry.uses--
	if entry.uses <= 0 {
		delete(b.grants, id)
		zeroBytes(entry.secret)
	}
	b.mu.Unlock()

	defer zeroBytes(payload)
	_, _ = conn.Write(payload)
}

// Grant copies secret (caller should zero its own copy) and returns an AskpassGrant valid for
// uses asks (defaults to 1 if uses <= 0).
// Upstream: apps/p4/plugins/ssh/askpass.ts:95-112 (`grant`).
func (b *AskpassBroker) Grant(secret []byte, uses int) AskpassGrant {
	if uses <= 0 {
		uses = 1
	}
	var idBytes [16]byte
	_, _ = rand.Read(idBytes[:])
	id := hex.EncodeToString(idBytes[:])

	kept := make([]byte, len(secret))
	copy(kept, secret)
	entry := &askpassEntry{secret: kept, uses: uses}

	b.mu.Lock()
	if !b.closed {
		b.grants[id] = entry
	} else {
		zeroBytes(kept)
	}
	b.mu.Unlock()

	return AskpassGrant{
		Env: AskpassEnv{
			"SSH_ASKPASS":           b.helper,
			"SSH_ASKPASS_REQUIRE":   "force",
			"P4_SSH_ASKPASS_SOCKET": b.address,
			"P4_SSH_ASKPASS_ID":     id,
		},
		Revoke: func() {
			b.mu.Lock()
			if cur, ok := b.grants[id]; ok && cur == entry {
				delete(b.grants, id)
				zeroBytes(cur.secret)
			}
			b.mu.Unlock()
		},
	}
}

// SocketAddress returns the broker's socket path (Unix) or loopback TCP address (Windows).
func (b *AskpassBroker) SocketAddress() string {
	return b.address
}

// HelperPath returns the path to the generated SSH_ASKPASS helper executable.
func (b *AskpassBroker) HelperPath() string {
	return b.helper
}

// Close revokes and zeroes every pending grant, closes the listener, and waits for handlers.
// Upstream: apps/p4/plugins/ssh/askpass.ts:115-119 (`close`).
func (b *AskpassBroker) Close() error {
	b.mu.Lock()
	b.closed = true
	for id, entry := range b.grants {
		zeroBytes(entry.secret)
		delete(b.grants, id)
	}
	b.mu.Unlock()

	err := b.listener.Close()
	b.wg.Wait()
	if b.cleanupDir != "" {
		_ = os.RemoveAll(b.cleanupDir)
	}
	return err
}

// AskpassFetch fetches a granted secret from an AskpassBroker socket directly in Go.
func AskpassFetch(socketAddr, id string) ([]byte, error) {
	network := "unix"
	if strings.HasPrefix(socketAddr, "127.0.0.1:") || strings.HasPrefix(socketAddr, "[::1]:") {
		network = "tcp"
	}
	conn, err := net.Dial(network, socketAddr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if _, err := io.WriteString(conn, id+"\n"); err != nil {
		return nil, err
	}
	if cw, ok := conn.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
	answer, err := io.ReadAll(io.LimitReader(conn, 64*1024))
	if err != nil {
		return nil, err
	}
	if len(answer) == 0 {
		return nil, errors.New("ssh: askpass grant rejected or exhausted")
	}
	return answer, nil
}

// RunAskpassHelper implements the SSH_ASKPASS client protocol in pure Go, writing `<secret>\n`
// to stdout from P4_SSH_ASKPASS_SOCKET and P4_SSH_ASKPASS_ID.
func RunAskpassHelper(stdout io.Writer, getenv func(string) string) error {
	if getenv == nil {
		getenv = os.Getenv
	}
	secret, err := AskpassFetch(getenv("P4_SSH_ASKPASS_SOCKET"), getenv("P4_SSH_ASKPASS_ID"))
	if err != nil {
		return err
	}
	defer zeroBytes(secret)
	if _, err := stdout.Write(secret); err != nil {
		return err
	}
	_, err = stdout.Write([]byte{'\n'})
	return err
}

// posixQuote formats text as a single POSIX shell word.
// Upstream: apps/p4/plugins/ssh/askpass.ts:123-125 (`quoted`).
func posixQuote(text string) string {
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}

// mergeEnv overlays extra environment variables onto base (or os.Environ() if base is nil).
func mergeEnv(base []string, extra map[string]string) []string {
	if base == nil {
		base = os.Environ()
	}
	if len(extra) == 0 {
		return base
	}
	out := make([]string, 0, len(base)+len(extra))
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if _, replaced := extra[k]; replaced {
			continue
		}
		out = append(out, kv)
	}
	for k, v := range extra {
		out = append(out, k+"="+v)
	}
	return out
}
