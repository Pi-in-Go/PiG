// SPDX-License-Identifier: MIT

package runtime

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os/exec"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	chordhost "github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/link"
)

const (
	pluginMaxFrameBytes      = 64 * 1024 * 1024
	pluginDefaultKillTimeout = 5 * time.Second
)

var (
	pluginHostKindOnce sync.Once
	pluginHostKind     *contracts.HostKind

	pluginWebAssetsOnce     sync.Once
	pluginWebAssetsContract *contracts.Contract
)

// GoPluginHostKind returns the Chord HostKind ("go-plugin", param "name": str)
// used to route remote contracts to standalone native plugin processes.
func GoPluginHostKind() *contracts.HostKind {
	pluginHostKindOnce.Do(func() {
		kind, err := contracts.NewHostKind("go-plugin", contracts.Prop("name", contracts.Str()))
		if err != nil {
			panic("runtime: declare go-plugin host kind: " + err.Error())
		}
		pluginHostKind = kind
	})
	return pluginHostKind
}

// GoPluginAddress returns the Chord Address for a named native plugin.
func GoPluginAddress(name string) contracts.Address {
	params := delta.NewJsonObject(1)
	params.Set("name", name)
	return GoPluginHostKind().Address(params)
}

// GoPluginPrincipal returns the default Chord Principal for a named native plugin.
func GoPluginPrincipal(name string) data.Principal {
	p := delta.NewJsonObject(2)
	p.Set("kind", "go-plugin")
	p.Set("name", name)
	return p
}

// GoPluginHostPrincipal returns the default Chord Principal for the parent Roam host.
func GoPluginHostPrincipal() data.Principal {
	p := delta.NewJsonObject(1)
	p.Set("kind", "roam-host")
	return p
}

// GoPluginWebAssetsContract returns the built-in remote Chord contract used to fetch
// embedded WebFS assets from a running native plugin process over protocol v6.
func GoPluginWebAssetsContract() *contracts.Contract {
	pluginWebAssetsOnce.Do(func() {
		c, err := contracts.Remote("roam.go-plugin.assets", contracts.RemoteDeclaration{
			Version: 1,
			Params:  contracts.Params{contracts.Prop("plugin", contracts.Str())},
			HostAddress: func(params *delta.JsonObject) (contracts.Address, error) {
				name, _ := params.Value("plugin").(string)
				return GoPluginAddress(name), nil
			},
			State: []contracts.RemoteStateEntry{
				contracts.StateEntry("name", contracts.Str()),
				contracts.StateEntry("version", contracts.Str()),
			},
			Methods: []contracts.RemoteMethodEntry{
				contracts.Meth("readFile", contracts.NewMethod(
					contracts.Obj(contracts.Prop("path", contracts.Str())),
					contracts.Obj(
						contracts.Prop("found", contracts.Bool()),
						contracts.Prop("contentType", contracts.Str()),
						contracts.Prop("bodyBase64", contracts.Str()),
					),
				)),
			},
		})
		if err != nil {
			panic("runtime: declare web assets contract: " + err.Error())
		}
		pluginWebAssetsContract = c
	})
	return pluginWebAssetsContract
}

// pluginStreamLink implements chord/next/link.Link over stdin/stdout pipes using
// 4-byte big-endian length-prefixed framing.
type pluginStreamLink struct {
	writeMu sync.Mutex
	writer  io.WriteCloser
	closer  io.Closer

	mu            sync.Mutex
	closed        bool
	ending        bool
	draining      bool
	listener      func([]byte)
	queued        [][]byte
	closeListener func()
	done          chan struct{}
}

var _ link.Link = (*pluginStreamLink)(nil)

func newPluginStreamLink(r io.Reader, w io.WriteCloser) *pluginStreamLink {
	var rc io.Closer
	if c, ok := r.(io.Closer); ok {
		rc = c
	}
	sl := &pluginStreamLink{
		writer: w,
		closer: rc,
		done:   make(chan struct{}),
	}
	go sl.readLoop(r)
	return sl
}

func (s *pluginStreamLink) Done() <-chan struct{} {
	return s.done
}

func (s *pluginStreamLink) Send(message []byte) {
	if len(message) > pluginMaxFrameBytes {
		s.Close()
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()

	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(message)))

	s.writeMu.Lock()
	if s.writer == nil {
		s.writeMu.Unlock()
		return
	}
	_, err := s.writer.Write(hdr[:])
	if err == nil && len(message) > 0 {
		_, err = s.writer.Write(message)
	}
	s.writeMu.Unlock()
	if err != nil {
		s.Close()
	}
}

func (s *pluginStreamLink) OnMessage(listener func(message []byte)) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.listener = listener
	if s.draining {
		s.mu.Unlock()
		return
	}
	s.draining = true
	handedOver := false
	defer func() {
		if !handedOver {
			s.mu.Lock()
			s.draining = false
			s.queued = nil
			var onClose func()
			if s.ending {
				onClose = s.closeLocked()
			}
			s.mu.Unlock()
			if onClose != nil {
				onClose()
			}
		}
	}()
	for {
		if s.closed || s.listener == nil || len(s.queued) == 0 {
			if len(s.queued) == 0 {
				s.queued = nil
			}
			s.draining = false
			var onClose func()
			if s.ending {
				onClose = s.closeLocked()
			}
			s.mu.Unlock()
			handedOver = true
			if onClose != nil {
				onClose()
			}
			return
		}
		msg, current := s.queued[0], s.listener
		s.queued[0] = nil
		s.queued = s.queued[1:]
		s.mu.Unlock()
		current(msg)
		s.mu.Lock()
	}
}

func (s *pluginStreamLink) OnClose(listener func()) {
	if listener == nil {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		listener()
		return
	}
	s.closeListener = listener
	s.mu.Unlock()
}

func (s *pluginStreamLink) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	onClose := s.closeLocked()
	s.mu.Unlock()

	s.closeStreams()
	if onClose != nil {
		onClose()
	}
}

func (s *pluginStreamLink) closeStreams() {
	s.writeMu.Lock()
	w := s.writer
	s.writer = nil
	s.writeMu.Unlock()
	if w != nil {
		_ = w.Close()
	}
	if s.closer != nil {
		_ = s.closer.Close()
	}
}

func (s *pluginStreamLink) closeLocked() func() {
	if !s.closed {
		close(s.done)
	}
	s.closed = true
	s.ending = false
	onClose := s.closeListener
	s.listener = nil
	s.closeListener = nil
	s.queued = nil
	return onClose
}

func (s *pluginStreamLink) deliver(msg []byte) {
	s.mu.Lock()
	if s.closed || s.ending {
		s.mu.Unlock()
		return
	}
	listener := s.listener
	if listener == nil || s.draining {
		s.queued = append(s.queued, msg)
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	listener(msg)
}

func (s *pluginStreamLink) ended() {
	s.mu.Lock()
	if s.closed || s.ending {
		s.mu.Unlock()
		return
	}
	if s.draining {
		s.ending = true
		s.mu.Unlock()
		return
	}
	onClose := s.closeLocked()
	s.mu.Unlock()

	s.closeStreams()
	if onClose != nil {
		onClose()
	}
}

func (s *pluginStreamLink) readLoop(r io.Reader) {
	br := bufio.NewReaderSize(r, 64*1024)
	var hdr [4]byte
	for {
		if _, err := io.ReadFull(br, hdr[:]); err != nil {
			s.ended()
			return
		}
		n := binary.BigEndian.Uint32(hdr[:])
		if n > pluginMaxFrameBytes {
			s.ended()
			return
		}
		payload := make([]byte, n)
		if n > 0 {
			if _, err := io.ReadFull(br, payload); err != nil {
				s.ended()
				return
			}
		}
		s.deliver(payload)
	}
}

// RemotePlugin represents a live spawned native Roam plugin subprocess connected
// over a chord/next/link protocol v6 stdio link.
type RemotePlugin struct {
	cmd         *exec.Cmd
	procTree    *goPluginProcessTree
	streamLink  *pluginStreamLink
	killTimeout time.Duration
	principal   data.Principal
	trusted     bool
	codec       link.Codec

	exited    chan struct{}
	exitMu    sync.Mutex
	exitErr   error
	closeOnce sync.Once
	closeErr  error
}

type dialPluginOptions struct {
	Dir         string
	Env         []string
	Stderr      io.Writer
	Principal   data.Principal
	Untrusted   bool
	Codec       link.Codec
	KillTimeout time.Duration
}

func dialPluginProcess(ctx context.Context, binaryPath string, args []string, opts dialPluginOptions) (*RemotePlugin, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if binaryPath == "" {
		return nil, errors.New("native plugin binaryPath is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	killTimeout := opts.KillTimeout
	if killTimeout <= 0 {
		killTimeout = pluginDefaultKillTimeout
	}
	waitDelay := min(killTimeout, 250*time.Millisecond)

	cmd := exec.Command(binaryPath, args...)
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
		return nil, fmt.Errorf("stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("stdout pipe: %w", err)
	}

	procTree, err := startGoPluginProcess(cmd, waitDelay)
	if err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, fmt.Errorf("start %s: %w", binaryPath, err)
	}

	codec := opts.Codec
	if codec == nil {
		codec = link.BinaryCodec
	}
	principal := opts.Principal
	if principal == nil {
		principal = GoPluginPrincipal(binaryPath)
	}

	sl := newPluginStreamLink(stdout, stdin)
	rp := &RemotePlugin{
		cmd:         cmd,
		procTree:    procTree,
		streamLink:  sl,
		killTimeout: killTimeout,
		principal:   principal,
		trusted:     !opts.Untrusted,
		codec:       codec,
		exited:      make(chan struct{}),
	}

	go func() {
		waitErr := procTree.WaitAndCleanup(cmd)
		rp.exitMu.Lock()
		rp.exitErr = waitErr
		rp.exitMu.Unlock()
		sl.Close()
		close(rp.exited)
	}()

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

// ExitErr returns the error returned by cmd.Wait once Exited is closed.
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

// ResolvedLink returns a chordhost.ResolvedLink suitable for host.RouteOptions.Resolve.
func (p *RemotePlugin) ResolvedLink(principal data.Principal) chordhost.ResolvedLink {
	if principal == nil {
		principal = p.principal
	}
	return chordhost.ResolvedLink{
		Link:      p.streamLink,
		Principal: principal,
		Trusted:   p.trusted,
		Codec:     p.codec,
	}
}

// Close closes the stdio link to signal graceful shutdown to the plugin process,
// waits up to KillTimeout for it to exit, and kills its process tree if it does not exit in time.
func (p *RemotePlugin) Close() error {
	p.closeOnce.Do(func() {
		p.streamLink.Close()

		select {
		case <-p.exited:
			return
		default:
		}

		timer := time.NewTimer(p.killTimeout)
		defer timer.Stop()

		select {
		case <-p.exited:
		case <-timer.C:
			select {
			case <-p.exited:
			default:
				if p.procTree != nil {
					_ = p.procTree.Kill()
				}
				<-p.exited
				p.closeErr = errors.New("native plugin did not exit cleanly; killed")
			}
		}
	})
	return p.closeErr
}

func remotePluginAssetsHandler(h chordhost.Host, pluginName string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if h == nil || strings.TrimSpace(pluginName) == "" {
			http.NotFound(w, r)
			return
		}
		rel, ok := cleanPluginAssetPath(r.URL.Path)
		if !ok {
			http.Error(w, "invalid path", http.StatusBadRequest)
			return
		}

		params := delta.NewJsonObject(1)
		params.Set("plugin", pluginName)
		ref, err := h.Get(r.Context(), GoPluginWebAssetsContract(), params, chordhost.GetOptions{})
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer ref.Release()

		args := delta.NewJsonObject(1)
		args.Set("path", rel)
		res, err := ref.Call("readFile", args, r.Context())
		if err != nil {
			http.Error(w, "plugin asset read failed", http.StatusBadGateway)
			return
		}
		obj, ok := res.(*delta.JsonObject)
		if !ok {
			http.NotFound(w, r)
			return
		}
		found, _ := obj.Value("found").(bool)
		if !found {
			http.NotFound(w, r)
			return
		}
		ct, _ := obj.Value("contentType").(string)
		b64, _ := obj.Value("bodyBase64").(string)
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			http.Error(w, "corrupt plugin asset payload", http.StatusBadGateway)
			return
		}
		if ct == "" {
			ct = http.DetectContentType(raw)
		}
		w.Header().Set("Content-Type", ct)
		http.ServeContent(w, r, path.Base(rel), time.Time{}, bytes.NewReader(raw))
	})
}

func cleanPluginAssetPath(urlPath string) (string, bool) {
	if strings.ContainsRune(urlPath, 0) || strings.ContainsRune(urlPath, '\\') {
		return "", false
	}
	for seg := range strings.SplitSeq(urlPath, "/") {
		if seg == ".." {
			return "", false
		}
	}
	cleaned := path.Clean("/" + urlPath)
	rel := strings.TrimPrefix(cleaned, "/")
	if rel == "" || rel == "." {
		return "index.html", true
	}
	if !fs.ValidPath(rel) {
		return "", false
	}
	return rel, true
}

func readPluginAssetFromFS(fsys fs.FS, rel string) ([]byte, string, bool) {
	if rel == "" {
		rel = "index.html"
	}
	info, err := fs.Stat(fsys, rel)
	if err != nil {
		return nil, "", false
	}
	if info.IsDir() {
		rel = path.Join(rel, "index.html")
		info, err = fs.Stat(fsys, rel)
		if err != nil || info.IsDir() {
			return nil, "", false
		}
	}
	raw, err := fs.ReadFile(fsys, rel)
	if err != nil {
		return nil, "", false
	}
	ct := mime.TypeByExtension(path.Ext(rel))
	if ct == "" {
		ct = http.DetectContentType(raw)
	}
	return raw, ct, true
}
