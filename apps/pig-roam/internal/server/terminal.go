package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/gorilla/websocket"
)

const (
	defaultMaxTerminals     = 8
	terminalTicketTTL       = 60 * time.Second
	maxTerminalWSReadBytes  = 1 << 20 // 1 MiB
	remoteTerminalDeniedMsg = "remote terminal access is disabled (start server with --allow-remote-terminal to enable)"
)

// TerminalInfo describes one open integrated terminal session.
type TerminalInfo struct {
	ID        string `json:"id"`
	CWD       string `json:"cwd"`
	Shell     string `json:"shell,omitempty"`
	Cols      int    `json:"cols"`
	Rows      int    `json:"rows"`
	CreatedAt string `json:"createdAt"`
}

type terminalTicket struct {
	token     string
	expiresAt time.Time
	used      bool
}

type terminalSession struct {
	info      TerminalInfo
	pty       *ptyHandle
	ticket    terminalTicket
	reapTimer *time.Timer
	signInID  base.SignInId
	dropLink  func()

	mu     sync.Mutex
	ws     *websocket.Conn
	closed bool
	cells  *cellStream
}
type terminalManager struct {
	mu        sync.Mutex
	maxOpen   int
	ticketTTL time.Duration
	sessions  map[string]*terminalSession
	closed    bool // closeAll ran: nothing opens after
	seq       uint64
}

func newTerminalManager(maxOpen int) *terminalManager {
	if maxOpen <= 0 {
		maxOpen = defaultMaxTerminals
	}
	return &terminalManager{
		maxOpen:   maxOpen,
		ticketTTL: terminalTicketTTL,
		sessions:  make(map[string]*terminalSession),
	}
}
func (m *terminalManager) list() []TerminalInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]TerminalInfo, 0, len(m.sessions))
	for _, ts := range m.sessions {
		ts.mu.Lock()
		out = append(out, ts.info)
		ts.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt < out[j].CreatedAt || (out[i].CreatedAt == out[j].CreatedAt && out[i].ID < out[j].ID)
	})
	return out
}

func (m *terminalManager) closeAll() {
	m.mu.Lock()
	m.closed = true
	all := make([]*terminalSession, 0, len(m.sessions))
	for id, ts := range m.sessions {
		all = append(all, ts)
		delete(m.sessions, id)
	}
	m.mu.Unlock()
	for _, ts := range all {
		ts.close()
	}
}

func (m *terminalManager) closeByID(id string) bool {
	m.mu.Lock()
	ts, ok := m.sessions[id]
	if ok {
		delete(m.sessions, id)
	}
	m.mu.Unlock()
	if !ok {
		return false
	}
	ts.close()
	return true
}

func (m *terminalManager) get(id string) (*terminalSession, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ts, ok := m.sessions[id]
	return ts, ok
}

func (ts *terminalSession) close() {
	ts.mu.Lock()
	if ts.closed {
		ts.mu.Unlock()
		return
	}
	ts.closed = true
	ws := ts.ws
	ts.ws = nil
	pty := ts.pty
	timer := ts.reapTimer
	ts.reapTimer = nil
	drop := ts.dropLink
	ts.dropLink = nil
	ts.mu.Unlock()

	if drop != nil {
		drop()
	}
	if timer != nil {
		timer.Stop()
	}
	if ws != nil {
		_ = ws.Close()
	}
	if pty != nil {
		_ = pty.Close()
	}
}
func (ts *terminalSession) consumeTicket(tok string) bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.closed || ts.ticket.used || tok == "" || tok != ts.ticket.token {
		return false
	}
	if time.Now().After(ts.ticket.expiresAt) {
		return false
	}
	ts.ticket.used = true
	if ts.reapTimer != nil {
		ts.reapTimer.Stop()
		ts.reapTimer = nil
	}
	return true
}

func randomTerminalToken() (string, error) {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// resolveTerminalCWD confines the requested terminal working directory to the
// active workspace root (currentCWD) and, when IsolatedRoot is set, also to IsolatedRoot
// (unless the workspace root itself is outside IsolatedRoot, in which case currentCWD is the ceiling).
func (s *Server) resolveTerminalCWD(requested string) (string, error) {
	baseRoot := s.currentCWD()
	if baseRoot == "" {
		return "", errors.New("workspace root is not configured")
	}
	absBase, err := filepath.Abs(baseRoot)
	if err != nil {
		return "", fmt.Errorf("resolve workspace root: %w", err)
	}
	absBase = filepath.Clean(absBase)
	resolvedBase := absBase
	if rb, err := filepath.EvalSymlinks(absBase); err == nil {
		resolvedBase = rb
	}

	var target string
	req := strings.TrimSpace(requested)
	if req == "" {
		target = absBase
	} else if filepath.IsAbs(req) {
		target = filepath.Clean(req)
	} else {
		target = filepath.Clean(filepath.Join(absBase, req))
	}

	resolvedTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", fmt.Errorf("terminal cwd unavailable: %w", err)
	}
	info, err := os.Stat(resolvedTarget)
	if err != nil || !info.IsDir() {
		return "", errors.New("terminal cwd is not an existing directory")
	}

	if !pathWithinDir(resolvedTarget, resolvedBase) && !s.cfg.Runtime.InScratch(resolvedTarget) {
		return "", errors.New("terminal cwd escapes workspace root")
	}

	if iso := strings.TrimSpace(s.cfg.IsolatedRoot); iso != "" {
		if absIso, err := filepath.Abs(iso); err == nil {
			resolvedIso := filepath.Clean(absIso)
			if ri, err := filepath.EvalSymlinks(resolvedIso); err == nil {
				resolvedIso = ri
			}
			// If the workspace itself lives inside IsolatedRoot, enforce IsolatedRoot too.
			if pathWithinDir(resolvedBase, resolvedIso) && !pathWithinDir(resolvedTarget, resolvedIso) {
				return "", errors.New("terminal cwd escapes isolated root")
			}
		}
	}

	return resolvedTarget, nil
}

func pathWithinDir(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

// buildTerminalEnv constructs a minimal environment matching what harnesses receive
// without leaking PiG Roam-internal worker/supervisor env vars.
func (s *Server) buildTerminalEnv() []string {
	allowedKeys := map[string]bool{
		"PATH":                 true,
		"PATHEXT":              true,
		"HOME":                 true,
		"USERPROFILE":          true,
		"HOMEDRIVE":            true,
		"HOMEPATH":             true,
		"APPDATA":              true,
		"LOCALAPPDATA":         true,
		"SYSTEMROOT":           true,
		"WINDIR":               true,
		"COMSPEC":              true,
		"TEMP":                 true,
		"TMP":                  true,
		"TMPDIR":               true,
		"USER":                 true,
		"USERNAME":             true,
		"LOGNAME":              true,
		"SHELL":                true,
		"LANG":                 true,
		"LC_ALL":               true,
		"LC_CTYPE":             true,
		"PIG_CODING_AGENT_DIR": true,
		"PI_CODING_AGENT_DIR":  true,
	}
	envMap := make(map[string]string)
	for _, kv := range os.Environ() {
		idx := strings.IndexByte(kv, '=')
		if idx <= 0 {
			continue
		}
		k := kv[:idx]
		if allowedKeys[strings.ToUpper(k)] {
			envMap[k] = kv[idx+1:]
		}
	}
	envMap["TERM"] = "xterm-256color"
	envMap["COLORTERM"] = "truecolor"
	if s.cfg.IsolatedRoot != "" && s.cfg.HomeDir != "" {
		envMap["HOME"] = s.cfg.HomeDir
		agentDir := filepath.Join(s.cfg.HomeDir, ".pig", "agent")
		envMap["PIG_CODING_AGENT_DIR"] = agentDir
		envMap["PI_CODING_AGENT_DIR"] = agentDir
	}
	out := make([]string, 0, len(envMap))
	for k, v := range envMap {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}

func (s *Server) requireTerminalLoopbackOrOptIn(w http.ResponseWriter, r *http.Request) bool {
	// Terminals are strictly owner-only: refuse any authenticated non-owner principal even on loopback
	// or when --allow-remote-terminal is enabled.
	if p := s.principalOf(r); p != nil && !s.isOwnerPrincipal(p) {
		writeJSONError(w, http.StatusForbidden, "owner access required")
		return false
	}
	if r.RemoteAddr != "" && !isLoopbackRemoteAddr(r.RemoteAddr) && !s.cfg.AllowRemoteTerminal {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"ok":        false,
			"supported": false,
			"reason":    remoteTerminalDeniedMsg,
			"error":     remoteTerminalDeniedMsg,
		})
		return false
	}
	return true
}

func (s *Server) handleTerminals(w http.ResponseWriter, r *http.Request) {
	if !s.requireTerminalLoopbackOrOptIn(w, r) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		list := s.terminals.list()
		resp := map[string]any{
			"supported": ptySupported,
			"terminals": list,
			"count":     len(list),
			"max":       s.terminals.maxOpen,
			"home":      resolvedFolder(s.cfg.HomeDir),
		}
		if !ptySupported {
			resp["reason"] = "integrated PTY terminal is unsupported on this platform"
		}
		writeJSON(w, http.StatusOK, resp)
	case http.MethodPost:
		if !s.requireMutationGuard(w, r) {
			return
		}
		s.terminals.mu.Lock()
		closed := s.terminals.closed
		s.terminals.mu.Unlock()
		if closed {
			writeJSONError(w, http.StatusServiceUnavailable, "server is stopping")
			return
		}
		if !ptySupported {
			writeJSONError(w, http.StatusNotImplemented, "integrated PTY terminal is unsupported on this platform")
			return
		}
		var req struct {
			CWD  string `json:"cwd"`
			Cols int    `json:"cols"`
			Rows int    `json:"rows"`
		}
		if r.Body != nil {
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
				writeDecodeError(w, err)
				return
			}
		}
		if req.Cols <= 0 {
			req.Cols = 80
		}
		if req.Rows <= 0 {
			req.Rows = 24
		}
		if req.Cols > 1000 || req.Rows > 500 {
			writeJSONError(w, http.StatusBadRequest, "invalid terminal dimensions")
			return
		}

		cwd, err := s.resolveTerminalCWD(req.CWD)
		if err != nil {
			status := http.StatusBadRequest
			if strings.Contains(err.Error(), "escapes") {
				status = http.StatusForbidden
			}
			s.writeError(w, status, err)
			return
		}

		s.terminals.mu.Lock()
		if s.terminals.closed {
			s.terminals.mu.Unlock()
			writeJSONError(w, http.StatusServiceUnavailable, "server is stopping")
			return
		}
		if len(s.terminals.sessions) >= s.terminals.maxOpen {
			s.terminals.mu.Unlock()
			writeJSONError(w, http.StatusTooManyRequests, fmt.Sprintf("maximum concurrent terminals (%d) reached", s.terminals.maxOpen))
			return
		}
		s.terminals.seq++
		id := fmt.Sprintf("term-%d", s.terminals.seq)
		ttl := s.terminals.ticketTTL
		if ttl <= 0 {
			ttl = terminalTicketTTL
		}
		s.terminals.mu.Unlock()

		ticket, err := randomTerminalToken()
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "generate terminal ticket: "+err.Error())
			return
		}

		pty, err := startPTY(cwd, s.buildTerminalEnv(), req.Cols, req.Rows)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		var signInID base.SignInId
		if p := s.principalOf(r); p != nil {
			signInID = p.SignIn
		}

		ts := &terminalSession{
			info: TerminalInfo{
				ID:        id,
				CWD:       cwd,
				Shell:     pty.shell,
				Cols:      req.Cols,
				Rows:      req.Rows,
				CreatedAt: time.Now().UTC().Format(time.RFC3339),
			},
			pty:      pty,
			signInID: signInID,
			ticket: terminalTicket{
				token:     ticket,
				expiresAt: time.Now().Add(ttl),
			},
		}

		s.terminals.mu.Lock()
		if s.terminals.closed {
			s.terminals.mu.Unlock()
			_ = pty.Close()
			writeJSONError(w, http.StatusServiceUnavailable, "server is stopping")
			return
		}
		if len(s.terminals.sessions) >= s.terminals.maxOpen {
			s.terminals.mu.Unlock()
			_ = pty.Close()
			writeJSONError(w, http.StatusTooManyRequests, fmt.Sprintf("maximum concurrent terminals (%d) reached", s.terminals.maxOpen))
			return
		}
		ts.reapTimer = time.AfterFunc(ttl, func() {
			ts.mu.Lock()
			unattached := !ts.ticket.used && !ts.closed
			ts.mu.Unlock()
			if unattached {
				s.terminals.closeByID(id)
			}
		})
		if signInID != "" && s.cfg.Runtime != nil {
			if links := s.cfg.Runtime.SignInLinks(); links != nil {
				ts.dropLink = links.Record(signInID, func() {
					s.terminals.closeByID(id)
				})
			}
		}
		info := ts.info
		s.terminals.sessions[id] = ts
		s.terminals.mu.Unlock()

		// Re-check sign-in after recording so a concurrent revoke cannot leave an orphaned terminal.
		if signInID != "" && s.cfg.Runtime != nil {
			if ctrl := s.cfg.Runtime.SignInController(); ctrl != nil && !ctrl.IsSignInActive(r.Context(), signInID) {
				s.terminals.closeByID(id)
				writeJSONError(w, http.StatusUnauthorized, "session revoked")
				return
			}
		}

		wsPath := fmt.Sprintf("/api/terminals/%s/ws?ticket=%s", id, ticket)
		writeJSON(w, http.StatusCreated, map[string]any{
			"id":       id,
			"terminal": info,
			"ticket":   ticket,
			"wsUrl":    wsPath,
		})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleTerminalSubroute(w http.ResponseWriter, r *http.Request) {
	if !s.requireTerminalLoopbackOrOptIn(w, r) {
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/terminals/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
		writeJSONError(w, http.StatusNotFound, "not found")
		return
	}
	id := strings.TrimSpace(parts[0])

	if len(parts) == 1 {
		if r.Method != http.MethodDelete {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if !s.requireMutationGuard(w, r) {
			return
		}
		if r.URL.Query().Get("ifIdle") == "1" {
			if ts, ok := s.terminals.get(id); ok && ts.pty.busy() {
				writeJSON(w, http.StatusConflict, map[string]string{"kind": "busy"})
				return
			}
		}
		if !s.terminals.closeByID(id) {
			writeJSONError(w, http.StatusNotFound, fmt.Sprintf("terminal %q not found", id))
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true,
			"id": id,
		})
		return
	}

	if len(parts) == 2 && parts[1] == "resize" {
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if !s.requireMutationGuard(w, r) {
			return
		}
		var req struct {
			Cols int `json:"cols"`
			Rows int `json:"rows"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeDecodeError(w, err)
			return
		}
		ts, ok := s.terminals.get(id)
		if !ok {
			writeJSONError(w, http.StatusNotFound, fmt.Sprintf("terminal %q not found", id))
			return
		}
		if err := ts.resize(req.Cols, req.Rows); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "cols": req.Cols, "rows": req.Rows})
		return
	}

	if len(parts) == 2 && parts[1] == "ws" {
		s.handleTerminalWS(w, r, id)
		return
	}

	writeJSONError(w, http.StatusNotFound, "not found")
}

// handleTerminalWS upgrades GET /api/terminals/<id>/ws?ticket=<one-time-token> to a WebSocket.
// Browsers do not enforce CORS on WebSocket upgrades, so this handler explicitly enforces:
//  1. Host guard (already enforced by wrapAPIHostGuard, re-verified here)
//  2. Mandatory Origin check when Origin is present (rejects cross-origin, null, non-http/https)
//  3. Loopback-only unless --allow-remote with valid authentication
//  4. Single-use, time-bounded ticket obtained via POST /api/terminals
func (s *Server) handleTerminalWS(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.requireMutationGuard(w, r) {
		return
	}
	ticket := strings.TrimSpace(r.URL.Query().Get("ticket"))
	if ticket == "" {
		writeJSONError(w, http.StatusUnauthorized, "terminal ticket is required")
		return
	}
	ts, ok := s.terminals.get(id)
	if !ok {
		// Return 401 rather than 404 so unauthenticated callers cannot probe which terminal IDs exist.
		writeJSONError(w, http.StatusUnauthorized, "invalid, expired, or already-used terminal ticket")
		return
	}
	if ts.signInID != "" && s.cfg.Runtime != nil {
		if ctrl := s.cfg.Runtime.SignInController(); ctrl != nil && !ctrl.IsSignInActive(r.Context(), ts.signInID) {
			s.terminals.closeByID(id)
			writeJSONError(w, http.StatusUnauthorized, "session revoked")
			return
		}
	}
	if !ts.consumeTicket(ticket) {
		writeJSONError(w, http.StatusUnauthorized, "invalid, expired, or already-used terminal ticket")
		return
	}
	upgrader := websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 4096,
		CheckOrigin: func(req *http.Request) bool {
			origin := strings.TrimSpace(req.Header.Get("Origin"))
			if origin == "" {
				return true
			}
			return sameOriginHost(origin, req.Host)
		},
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		s.terminals.closeByID(id)
		return
	}
	conn.SetReadLimit(maxTerminalWSReadBytes)

	ts.mu.Lock()
	if ts.closed {
		ts.mu.Unlock()
		_ = conn.Close()
		return
	}
	ts.ws = conn
	if r.URL.Query().Get("format") == "cells" {
		ts.cells = newCellStream(ts, conn)
	}
	ts.mu.Unlock()
	defer s.terminals.closeByID(id)
	if ts.cells != nil {
		ts.cells.run()
		return
	}

	var writeMu sync.Mutex
	// Pump PTY stdout -> WebSocket binary frames.
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 4096)
		for {
			n, rerr := ts.pty.Read(buf)
			if n > 0 {
				writeMu.Lock()
				werr := conn.WriteMessage(websocket.BinaryMessage, buf[:n])
				writeMu.Unlock()
				if werr != nil {
					return
				}
			}
			if rerr != nil {
				writeMu.Lock()
				_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "pty closed"), time.Now().Add(time.Second))
				writeMu.Unlock()
				return
			}
		}
	}()

	// Pump WebSocket frames -> PTY stdin (or JSON resize control messages on text frames).
	for {
		msgType, data, rerr := conn.ReadMessage()
		if rerr != nil {
			break
		}
		if msgType == websocket.TextMessage && len(data) > 0 && data[0] == '{' {
			var ctrl struct {
				Type string `json:"type"`
				Cols int    `json:"cols"`
				Rows int    `json:"rows"`
			}
			if json.Unmarshal(data, &ctrl) == nil && ctrl.Type == "resize" {
				_ = ts.resize(ctrl.Cols, ctrl.Rows)
				continue
			}
		}
		if len(data) > 0 {
			if _, werr := ts.pty.Write(data); werr != nil {
				break
			}
		}
	}

	ts.close()
	<-done
}
