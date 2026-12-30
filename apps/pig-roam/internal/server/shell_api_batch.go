package server

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

const (
	maxLogRingEntries   = 500
	maxBatchBodyBytes   = 256 * 1024
	maxSkillFileBytes   = 64 * 1024
	maxFeedbackEntries  = 1000
	maxScheduleCount    = 200
	maxFeedbackComments = 4000
)

// ServerLogEntry represents one structured server/harness/runtime log record.
type ServerLogEntry struct {
	ID        int64  `json:"id"`
	Timestamp string `json:"timestamp"`
	Level     string `json:"level"` // info, warn, error
	Source    string `json:"source"`
	Message   string `json:"message"`
}

// MCPServerInfo describes one configured MCP server (with env/auth secrets redacted).
type MCPServerInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Scope     string `json:"scope"`     // global, project
	Transport string `json:"transport"` // stdio, http, sse
	Command   string `json:"command,omitempty"`
	URL       string `json:"url,omitempty"`
	Enabled   bool   `json:"enabled"`
	Connected bool   `json:"connected"` // the last check found it so
	Source    string `json:"source"`
	// Status is one of the states in mcp_check.go, and Problem says why it is not connected.
	Status  string   `json:"status"`
	Problem string   `json:"problem,omitempty"`
	Tools   []string `json:"tools"`
}

// SkillInfo describes one discovered SKILL.md skill entry.
type SkillInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Scope       string `json:"scope"` // global, project
	Path        string `json:"path"`
}

// NotificationPrefs stores user notification and language preferences.
type NotificationPrefs struct {
	Desktop    bool   `json:"desktop"`
	Sound      bool   `json:"sound"`
	OnComplete bool   `json:"onComplete"`
	OnApproval bool   `json:"onApproval"`
	OnError    bool   `json:"onError"`
	Locale     string `json:"locale,omitempty"`
}

// FeedbackEntry stores one user feedback record on a transcript message.
type FeedbackEntry struct {
	ID             string `json:"id"`
	MessageID      string `json:"messageId"`
	ConversationID string `json:"conversationId,omitempty"`
	Rating         string `json:"rating"` // up, down, like, dislike
	Comment        string `json:"comment,omitempty"`
	CreatedAt      string `json:"createdAt"`
}

// ScheduleTask stores a persisted prompt schedule and its execution metadata.
type ScheduleTask struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Cron       string `json:"cron,omitempty"`
	Prompt     string `json:"prompt"`
	CWD        string `json:"cwd,omitempty"`
	Harness    string `json:"harness,omitempty"`
	Model      string `json:"model,omitempty"`
	Enabled    bool   `json:"enabled"`
	LastRunAt  string `json:"lastRunAt,omitempty"`
	LastRunID  string `json:"lastRunId,omitempty"`
	LastStatus string `json:"lastStatus,omitempty"`
	CreatedAt  string `json:"createdAt"`
	UpdatedAt  string `json:"updatedAt"`
}

type shellBatchState struct {
	mu           sync.Mutex
	logs         []ServerLogEntry
	nextLogID    int64
	logSubs      map[chan ServerLogEntry]struct{}
	prefsMu      sync.Mutex
	feedbackMu   sync.Mutex
	schedulesMu  sync.Mutex
	configMu     sync.Mutex
	mcpMu        sync.Mutex
	sshMu        sync.Mutex
	portsMu      sync.Mutex
	runCancelsMu sync.Mutex
	runCancels   map[string]runCancel
}

// runCancel ends a run, started or still waiting, of a saved conversation (or of none).
type runCancel struct {
	conversation string
	person       string
	cancel       context.CancelFunc
}

func (s *Server) ensureBatchState() *shellBatchState {
	s.batchOnce.Do(func() {
		s.batch = &shellBatchState{
			logSubs:    make(map[chan ServerLogEntry]struct{}),
			runCancels: make(map[string]runCancel),
		}
	})
	return s.batch
}

func (s *Server) registerRunCancel(runID, conversation string, cancel context.CancelFunc) {
	s.registerRunCancelForPerson(runID, conversation, "", cancel)
}

func (s *Server) registerRunCancelForPerson(runID, conversation, person string, cancel context.CancelFunc) {
	b := s.ensureBatchState()
	b.runCancelsMu.Lock()
	b.runCancels[runID] = runCancel{conversation: conversation, person: person, cancel: cancel}
	b.runCancelsMu.Unlock()
}

func (s *Server) unregisterRunCancel(runID string) {
	b := s.ensureBatchState()
	b.runCancelsMu.Lock()
	delete(b.runCancels, runID)
	b.runCancelsMu.Unlock()
}

// runConversation names the saved conversation of a run that is under way or waiting.
func (s *Server) runConversation(runID string) string {
	b := s.ensureBatchState()
	b.runCancelsMu.Lock()
	defer b.runCancelsMu.Unlock()
	return b.runCancels[runID].conversation
}

func (s *Server) cancelRun(runID string) bool {
	b := s.ensureBatchState()
	b.runCancelsMu.Lock()
	cancel := b.runCancels[runID].cancel
	b.runCancelsMu.Unlock()
	if cancel == nil {
		return false
	}
	cancel()
	return true
}

func (s *Server) cancelConversationRuns(conversation string) {
	b := s.ensureBatchState()
	b.runCancelsMu.Lock()
	defer b.runCancelsMu.Unlock()
	for _, run := range b.runCancels {
		if run.conversation == conversation {
			run.cancel()
		}
	}
}

// cancelRevokedRuns cancels active or waiting non-owner runs whose starter no longer has MaySend
// on that run's conversation. When persons is non-empty, only runs started by those persons are checked.
func (s *Server) cancelRevokedRuns(ctx context.Context, persons ...string) {
	if s.cfg.Runtime == nil {
		return
	}
	b := s.ensureBatchState()
	b.runCancelsMu.Lock()
	candidates := make([]runCancel, 0, len(b.runCancels))
	for _, run := range b.runCancels {
		if run.person == "" || run.conversation == "" {
			continue
		}
		if len(persons) > 0 && !slices.Contains(persons, run.person) {
			continue
		}
		candidates = append(candidates, run)
	}
	b.runCancelsMu.Unlock()
	for _, run := range candidates {
		_, access, err := s.cfg.Runtime.SharedConversation(ctx, things.PersonCaller(run.person), run.conversation)
		if err != nil || access < runtime.MaySend {
			run.cancel()
		}
	}
}

func (s *Server) cancelAllRuns() {
	b := s.ensureBatchState()
	b.runCancelsMu.Lock()
	cancels := make([]context.CancelFunc, 0, len(b.runCancels))
	for _, run := range b.runCancels {
		cancels = append(cancels, run.cancel)
	}
	b.runCancels = make(map[string]runCancel)
	b.runCancelsMu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

func (s *Server) recordLog(level, source, message string) {
	msg := strings.TrimSpace(message)
	if msg == "" {
		return
	}
	if len(msg) > 2000 {
		msg = msg[:2000] + "..."
	}
	b := s.ensureBatchState()
	b.mu.Lock()
	b.nextLogID++
	entry := ServerLogEntry{
		ID:        b.nextLogID,
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		Level:     level,
		Source:    source,
		Message:   msg,
	}
	b.logs = append(b.logs, entry)
	if len(b.logs) > maxLogRingEntries {
		b.logs = append([]ServerLogEntry(nil), b.logs[len(b.logs)-maxLogRingEntries:]...)
	}
	subs := make([]chan ServerLogEntry, 0, len(b.logSubs))
	for ch := range b.logSubs {
		subs = append(subs, ch)
	}
	b.mu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- entry:
		default:
		}
	}
}

func (s *Server) agentDir() string {
	if s.cfg.IsolatedRoot != "" && s.cfg.HomeDir != "" {
		return filepath.Join(s.cfg.HomeDir, ".pig", "agent")
	}
	if env := strings.TrimSpace(os.Getenv("PIG_CODING_AGENT_DIR")); env != "" {
		return env
	}
	if env := strings.TrimSpace(os.Getenv("PI_CODING_AGENT_DIR")); env != "" {
		return env
	}
	home := strings.TrimSpace(s.cfg.HomeDir)
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = h
		}
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".pig", "agent")
}

func writeJSONFileAtomic(path string, v any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func randomHexID(prefix string) string {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	return prefix + hex.EncodeToString(buf[:])
}

// ---------------------------------------------------------------------------
// 1. Logs: GET /api/logs, GET /api/logs/stream
// ---------------------------------------------------------------------------

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	limit := 200
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			if n > maxLogRingEntries {
				n = maxLogRingEntries
			}
			limit = n
		}
	}
	levelFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("level")))
	b := s.ensureBatchState()
	b.mu.Lock()
	filtered := make([]ServerLogEntry, 0, len(b.logs))
	for _, entry := range b.logs {
		if levelFilter != "" && !strings.EqualFold(entry.Level, levelFilter) {
			continue
		}
		filtered = append(filtered, entry)
	}
	b.mu.Unlock()
	if len(filtered) > limit {
		filtered = filtered[len(filtered)-limit:]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"logs":  filtered,
		"count": len(filtered),
	})
}

func (s *Server) handleLogsStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	ctx, cancel := s.untilSignedOut(r)
	defer cancel()
	b := s.ensureBatchState()
	ch := make(chan ServerLogEntry, 64)
	b.mu.Lock()
	snapshot := append([]ServerLogEntry(nil), b.logs...)
	b.logSubs[ch] = struct{}{}
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.logSubs, ch)
		b.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	if len(snapshot) > 50 {
		snapshot = snapshot[len(snapshot)-50:]
	}
	for _, entry := range snapshot {
		if raw, err := json.Marshal(entry); err == nil {
			_, _ = fmt.Fprintf(w, "event: log\ndata: %s\n\n", raw)
		}
	}
	flusher.Flush()

	keepAlive := time.NewTicker(20 * time.Second)
	defer keepAlive.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case entry := <-ch:
			if raw, err := json.Marshal(entry); err == nil {
				_, _ = fmt.Fprintf(w, "event: log\ndata: %s\n\n", raw)
				flusher.Flush()
			}
		case <-keepAlive.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

// ---------------------------------------------------------------------------
// 2. Runs & Backgrounding: GET /api/runs, POST /api/chat/background
// ---------------------------------------------------------------------------

func (s *Server) handleRuns(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	runs := s.runner.ListRuns()
	writeJSON(w, http.StatusOK, map[string]any{
		"runs":           runs,
		"backgroundJobs": runs,
		"activeCount":    s.runner.ActiveCount(),
	})
}

func (s *Server) handleChatBackground(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.requireStrictMutationHeaders(w, r, false) {
		return
	}
	var req struct {
		RunID string `json:"runId"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeDecodeError(w, err)
			return
		}
	}
	info, err := s.runner.Background(req.RunID)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	s.recordLog("info", "runs", fmt.Sprintf("moved run %s (%s) to background", info.ID, info.Harness))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":  true,
		"run": info,
	})
}

// ---------------------------------------------------------------------------
// 3. MCP Servers: GET /api/mcp/servers, POST /api/mcp/servers/<id>/toggle
// ---------------------------------------------------------------------------

type mcpConfigSource struct {
	scope string
	path  string
}

func (s *Server) mcpConfigSources(cwd string) []mcpConfigSource {
	var sources []mcpConfigSource
	if ad := s.agentDir(); ad != "" {
		sources = append(sources, mcpConfigSource{scope: "global", path: filepath.Join(ad, "mcp.json")})
	}
	if cwd != "" {
		sources = append(sources,
			mcpConfigSource{scope: "project", path: filepath.Join(cwd, ".pig", "mcp.json")},
			mcpConfigSource{scope: "project", path: filepath.Join(cwd, ".pi", "mcp.json")},
			mcpConfigSource{scope: "project", path: filepath.Join(cwd, ".mcp.json")},
		)
	}
	return sources
}

func sanitizeMCPURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func readMCPServersFromFile(src mcpConfigSource) []MCPServerInfo {
	raw, err := os.ReadFile(src.path)
	if err != nil {
		return nil
	}
	var parsed struct {
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.MCPServers) == 0 {
		return nil
	}
	names := make([]string, 0, len(parsed.MCPServers))
	for name := range parsed.MCPServers {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]MCPServerInfo, 0, len(names))
	for _, name := range names {
		cfg := parsed.MCPServers[name]
		if cfg == nil {
			continue
		}
		enabled := true
		if dis, ok := cfg["disabled"].(bool); ok && dis {
			enabled = false
		}
		if en, ok := cfg["enabled"].(bool); ok && !en {
			enabled = false
		}
		cmd, _ := cfg["command"].(string)
		rawURL, _ := cfg["url"].(string)
		transport := "stdio"
		if rawURL != "" {
			transport = "http"
			if t, ok := cfg["transport"].(string); ok && t != "" {
				transport = t
			}
		} else if t, ok := cfg["type"].(string); ok && t != "" {
			transport = t
		}
		out = append(out, MCPServerInfo{
			ID:        src.scope + ":" + name,
			Name:      name,
			Scope:     src.scope,
			Transport: transport,
			Command:   filepath.Base(strings.TrimSpace(cmd)),
			URL:       sanitizeMCPURL(rawURL),
			Enabled:   enabled,
			Source:    src.path,
		})
	}
	return out
}

func (s *Server) listMCPServers(cwd string) []MCPServerInfo {
	b := s.ensureBatchState()
	b.mcpMu.Lock()
	defer b.mcpMu.Unlock()
	out := []MCPServerInfo{}
	for _, src := range s.mcpConfigSources(cwd) {
		out = append(out, readMCPServersFromFile(src)...)
	}
	s.stateMCP(cwd, out)
	return out
}

func (s *Server) handleMCPServers(w http.ResponseWriter, r *http.Request) {
	cwd := s.resolveRequestCWD(r.URL.Query().Get("cwd"))
	if r.URL.Path == "/api/mcp/servers" {
		if r.Method != http.MethodGet {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		servers := s.listMCPServers(cwd)
		writeJSON(w, http.StatusOK, map[string]any{
			"servers": servers,
			"count":   len(servers),
		})
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/mcp/servers/")
	if rest == "check" {
		s.handleMCPCheck(w, r)
		return
	}
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) != 2 || parts[1] != "toggle" {
		writeJSONError(w, http.StatusNotFound, "not found")
		return
	}
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.requireStrictMutationHeaders(w, r, false) {
		return
	}
	targetID := strings.TrimSpace(parts[0])
	if unesc, err := url.PathUnescape(targetID); err == nil {
		targetID = unesc
	}
	var req struct {
		Enabled bool   `json:"enabled"`
		Scope   string `json:"scope"`
		CWD     string `json:"cwd"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if req.CWD != "" {
		strictCWD, ok := s.resolveStrictRequestCWD(req.CWD)
		if !ok {
			writeJSONError(w, http.StatusForbidden, "workspace is not accessible")
			return
		}
		cwd = strictCWD
	}
	wantScope, wantName := strings.TrimSpace(req.Scope), targetID
	if before, after, ok := strings.Cut(targetID, ":"); ok {
		if wantScope == "" {
			wantScope = before
		}
		wantName = after
	}
	if wantName == "" {
		writeJSONError(w, http.StatusBadRequest, "server id is required")
		return
	}

	b := s.ensureBatchState()
	b.mcpMu.Lock()
	defer b.mcpMu.Unlock()

	var updated bool
	for _, src := range s.mcpConfigSources(cwd) {
		if wantScope != "" && src.scope != wantScope {
			continue
		}
		raw, err := os.ReadFile(src.path)
		if err != nil {
			continue
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			continue
		}
		serversMap, _ := doc["mcpServers"].(map[string]any)
		if serversMap == nil {
			continue
		}
		entry, ok := serversMap[wantName].(map[string]any)
		if !ok || entry == nil {
			continue
		}
		if req.Enabled {
			delete(entry, "disabled")
			entry["enabled"] = true
		} else {
			entry["disabled"] = true
			entry["enabled"] = false
		}
		serversMap[wantName] = entry
		doc["mcpServers"] = serversMap
		if err := writeJSONFileAtomic(src.path, doc); err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		updated = true
		break
	}
	if !updated {
		writeJSONError(w, http.StatusNotFound, "mcp server not found")
		return
	}
	s.recordLog("info", "mcp", fmt.Sprintf("set mcp server %s enabled=%v", wantName, req.Enabled))
	out := []MCPServerInfo{}
	for _, src := range s.mcpConfigSources(cwd) {
		out = append(out, readMCPServersFromFile(src)...)
	}
	s.stateMCP(cwd, out)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"servers": out,
	})
}

// ---------------------------------------------------------------------------
// 4. Skills: GET /api/skills
// ---------------------------------------------------------------------------

type skillRoot struct {
	scope string
	dir   string
}

func (s *Server) skillRoots(cwd string) []skillRoot {
	var roots []skillRoot
	seen := map[string]bool{}
	add := func(scope, dir string) {
		if dir == "" {
			return
		}
		clean := filepath.Clean(dir)
		if seen[clean] {
			return
		}
		seen[clean] = true
		roots = append(roots, skillRoot{scope: scope, dir: clean})
	}
	if ad := s.agentDir(); ad != "" {
		add("global", filepath.Join(ad, "skills"))
	}
	if home := strings.TrimSpace(s.cfg.HomeDir); home != "" {
		add("global", filepath.Join(home, ".pig", "skills"))
		add("global", filepath.Join(home, ".pi", "skills"))
		add("global", filepath.Join(home, ".agents", "skills"))
	}
	if projectTrusted(s.agentDir(), cwd) { // else the agent loads none of them
		add("project", filepath.Join(cwd, ".pig", "skills"))
		add("project", filepath.Join(cwd, ".pi", "skills"))
		add("project", filepath.Join(cwd, ".agents", "skills"))
	}
	return roots
}

func parseSkillFrontmatter(data []byte, fallbackName string) (name, desc string) {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	name = fallbackName
	if !strings.HasPrefix(text, "---\n") {
		return name, ""
	}
	rest := text[4:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return name, ""
	}
	fm := rest[:end]
	for _, line := range strings.Split(fm, "\n") {
		line = strings.TrimSpace(line)
		if k, v, ok := strings.Cut(line, ":"); ok {
			key := strings.ToLower(strings.TrimSpace(k))
			val := strings.Trim(strings.TrimSpace(v), `"'`)
			switch key {
			case "name":
				if val != "" {
					name = val
				}
			case "description":
				desc = val
			}
		}
	}
	return name, desc
}

func (s *Server) listSkills(cwd string) []SkillInfo {
	out := []SkillInfo{}
	seenID := map[string]bool{}
	for _, root := range s.skillRoots(cwd) {
		info, err := os.Stat(root.dir)
		if err != nil || !info.IsDir() {
			continue
		}
		_ = filepath.WalkDir(root.dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d == nil {
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if d.IsDir() {
				return nil
			}
			if d.Name() != "SKILL.md" {
				return nil
			}
			f, ferr := os.Open(p)
			if ferr != nil {
				return nil
			}
			raw, rerr := io.ReadAll(io.LimitReader(f, maxSkillFileBytes))
			_ = f.Close()
			if rerr != nil {
				return nil
			}
			fallback := filepath.Base(filepath.Dir(p))
			name, desc := parseSkillFrontmatter(raw, fallback)
			id := root.scope + ":" + name
			if seenID[id] {
				return nil
			}
			seenID[id] = true
			out = append(out, SkillInfo{
				ID:          id,
				Name:        name,
				Description: desc,
				Scope:       root.scope,
				Path:        p,
			})
			return nil
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Scope != out[j].Scope {
			return out[i].Scope < out[j].Scope
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func (s *Server) handleSkills(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	cwd := s.resolveRequestCWD(r.URL.Query().Get("cwd"))
	skills := s.listSkills(cwd)
	writeJSON(w, http.StatusOK, map[string]any{
		"skills":         skills,
		"count":          len(skills),
		"projectTrusted": projectTrusted(s.agentDir(), cwd),
	})
}

// ---------------------------------------------------------------------------
// 5. Preferences: GET/PUT /api/prefs
// ---------------------------------------------------------------------------

func (s *Server) handlePrefs(w http.ResponseWriter, r *http.Request) {
	dataDir, err := s.skinDataDir()
	if err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	prefsPath := filepath.Join(dataDir, "prefs.json")
	b := s.ensureBatchState()
	b.prefsMu.Lock()
	defer b.prefsMu.Unlock()

	load := func() NotificationPrefs {
		out := NotificationPrefs{OnComplete: true, OnApproval: true, OnError: true}
		if raw, err := os.ReadFile(prefsPath); err == nil {
			_ = json.Unmarshal(raw, &out)
		}
		return out
	}

	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, load())
	case http.MethodPut, http.MethodPost:
		if !s.requireStrictMutationHeaders(w, r, false) {
			return
		}
		var req struct {
			Desktop    *bool   `json:"desktop"`
			Sound      *bool   `json:"sound"`
			OnComplete *bool   `json:"onComplete"`
			OnApproval *bool   `json:"onApproval"`
			OnError    *bool   `json:"onError"`
			Locale     *string `json:"locale"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&req); err != nil {
			writeDecodeError(w, err)
			return
		}
		cur := load()
		if req.Desktop != nil {
			cur.Desktop = *req.Desktop
		}
		if req.Sound != nil {
			cur.Sound = *req.Sound
		}
		if req.OnComplete != nil {
			cur.OnComplete = *req.OnComplete
		}
		if req.OnApproval != nil {
			cur.OnApproval = *req.OnApproval
		}
		if req.OnError != nil {
			cur.OnError = *req.OnError
		}
		if req.Locale != nil {
			loc := strings.TrimSpace(*req.Locale)
			if len(loc) > 32 {
				writeJSONError(w, http.StatusBadRequest, "locale is too long")
				return
			}
			cur.Locale = loc
		}
		if err := writeJSONFileAtomic(prefsPath, cur); err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, cur)
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// ---------------------------------------------------------------------------
// 6. Feedback: GET/POST /api/feedback
// ---------------------------------------------------------------------------

func (s *Server) handleFeedback(w http.ResponseWriter, r *http.Request) {
	dataDir, err := s.skinDataDir()
	if err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	fbPath := filepath.Join(dataDir, "feedback.jsonl")
	b := s.ensureBatchState()
	b.feedbackMu.Lock()
	defer b.feedbackMu.Unlock()

	switch r.Method {
	case http.MethodGet:
		convFilter := strings.TrimSpace(r.URL.Query().Get("conversationId"))
		out := []FeedbackEntry{}
		if f, err := os.Open(fbPath); err == nil {
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				var item FeedbackEntry
				if json.Unmarshal(sc.Bytes(), &item) == nil {
					if convFilter == "" || item.ConversationID == convFilter {
						out = append(out, item)
					}
				}
			}
			_ = f.Close()
		}
		if len(out) > maxFeedbackEntries {
			out = out[len(out)-maxFeedbackEntries:]
		}
		writeJSON(w, http.StatusOK, map[string]any{"feedback": out, "count": len(out)})
	case http.MethodPost:
		if !s.requireStrictMutationHeaders(w, r, false) {
			return
		}
		var req struct {
			MessageID      string `json:"messageId"`
			ConversationID string `json:"conversationId"`
			Rating         string `json:"rating"`
			Comment        string `json:"comment"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&req); err != nil {
			writeDecodeError(w, err)
			return
		}
		msgID := strings.TrimSpace(req.MessageID)
		if msgID == "" {
			writeJSONError(w, http.StatusBadRequest, "messageId is required")
			return
		}
		rating := strings.ToLower(strings.TrimSpace(req.Rating))
		switch rating {
		case "up", "down", "like", "dislike":
		default:
			writeJSONError(w, http.StatusBadRequest, "rating must be up, down, like, or dislike")
			return
		}
		comment := strings.TrimSpace(req.Comment)
		if len(comment) > maxFeedbackComments {
			writeJSONError(w, http.StatusBadRequest, "comment too long")
			return
		}
		entry := FeedbackEntry{
			ID:             randomHexID("fb-"),
			MessageID:      msgID,
			ConversationID: strings.TrimSpace(req.ConversationID),
			Rating:         rating,
			Comment:        comment,
			CreatedAt:      time.Now().UTC().Format(time.RFC3339),
		}
		if err := os.MkdirAll(dataDir, 0o700); err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		line, _ := json.Marshal(entry)
		f, err := os.OpenFile(fbPath, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		_, werr := f.Write(append(line, '\n'))
		cerr := f.Close()
		if werr != nil || cerr != nil {
			writeJSONError(w, http.StatusInternalServerError, "failed to record feedback")
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "entry": entry})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// ---------------------------------------------------------------------------
// 7. Schedules: GET/POST /api/schedules, DELETE /api/schedules/<id>, POST /api/schedules/<id>/run
// ---------------------------------------------------------------------------

func (s *Server) handleSchedules(w http.ResponseWriter, r *http.Request) {
	dataDir, err := s.skinDataDir()
	if err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	schedPath := filepath.Join(dataDir, "schedules.json")
	b := s.ensureBatchState()

	loadLocked := func() []ScheduleTask {
		var list []ScheduleTask
		if raw, err := os.ReadFile(schedPath); err == nil {
			_ = json.Unmarshal(raw, &list)
		}
		if list == nil {
			list = []ScheduleTask{}
		}
		return list
	}

	if r.URL.Path == "/api/schedules" {
		b.schedulesMu.Lock()
		defer b.schedulesMu.Unlock()
		switch r.Method {
		case http.MethodGet:
			list := loadLocked()
			writeJSON(w, http.StatusOK, map[string]any{"schedules": list, "count": len(list)})
		case http.MethodPost, http.MethodPut:
			if !s.requireStrictMutationHeaders(w, r, false) {
				return
			}
			var req struct {
				ID      string `json:"id"`
				Name    string `json:"name"`
				Cron    string `json:"cron"`
				Prompt  string `json:"prompt"`
				CWD     string `json:"cwd"`
				Harness string `json:"harness"`
				Model   string `json:"model"`
				Enabled *bool  `json:"enabled"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
				writeDecodeError(w, err)
				return
			}
			name := strings.TrimSpace(req.Name)
			prompt := strings.TrimSpace(req.Prompt)
			if name == "" || prompt == "" {
				writeJSONError(w, http.StatusBadRequest, "name and prompt are required")
				return
			}
			cwd := ""
			if strings.TrimSpace(req.CWD) != "" {
				resolved, ok := s.resolveStrictRequestCWD(req.CWD)
				if !ok {
					writeJSONError(w, http.StatusForbidden, "workspace is not accessible")
					return
				}
				cwd = resolved
			}
			list := loadLocked()
			now := time.Now().UTC().Format(time.RFC3339)
			enabled := true
			if req.Enabled != nil {
				enabled = *req.Enabled
			}
			id := strings.TrimSpace(req.ID)
			var saved ScheduleTask
			found := false
			if id != "" {
				for i := range list {
					if list[i].ID == id {
						list[i].Name = name
						list[i].Cron = strings.TrimSpace(req.Cron)
						list[i].Prompt = prompt
						list[i].CWD = cwd
						list[i].Harness = strings.TrimSpace(req.Harness)
						list[i].Model = strings.TrimSpace(req.Model)
						list[i].Enabled = enabled
						list[i].UpdatedAt = now
						saved = list[i]
						found = true
						break
					}
				}
			}
			if !found {
				if len(list) >= maxScheduleCount {
					writeJSONError(w, http.StatusBadRequest, "maximum schedule limit reached")
					return
				}
				if id == "" {
					id = randomHexID("sch-")
				}
				saved = ScheduleTask{
					ID:        id,
					Name:      name,
					Cron:      strings.TrimSpace(req.Cron),
					Prompt:    prompt,
					CWD:       cwd,
					Harness:   strings.TrimSpace(req.Harness),
					Model:     strings.TrimSpace(req.Model),
					Enabled:   enabled,
					CreatedAt: now,
					UpdatedAt: now,
				}
				list = append(list, saved)
			}
			if err := writeJSONFileAtomic(schedPath, list); err != nil {
				s.writeError(w, http.StatusInternalServerError, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "schedule": saved, "schedules": list})
		default:
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
		return
	}

	rest := strings.TrimPrefix(r.URL.Path, "/api/schedules/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeJSONError(w, http.StatusNotFound, "not found")
		return
	}
	id := parts[0]

	if len(parts) == 1 {
		if r.Method != http.MethodDelete {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if !s.requireStrictMutationHeaders(w, r, false) {
			return
		}
		b.schedulesMu.Lock()
		defer b.schedulesMu.Unlock()
		list := loadLocked()
		next := make([]ScheduleTask, 0, len(list))
		removed := false
		for _, item := range list {
			if item.ID == id {
				removed = true
				continue
			}
			next = append(next, item)
		}
		if !removed {
			writeJSONError(w, http.StatusNotFound, "schedule not found")
			return
		}
		if err := writeJSONFileAtomic(schedPath, next); err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "schedules": next})
		return
	}

	if len(parts) == 2 && parts[1] == "run" {
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if !s.requireStrictMutationHeaders(w, r, false) {
			return
		}
		b.schedulesMu.Lock()
		list := loadLocked()
		idx := -1
		for i := range list {
			if list[i].ID == id {
				idx = i
				break
			}
		}
		if idx < 0 {
			b.schedulesMu.Unlock()
			writeJSONError(w, http.StatusNotFound, "schedule not found")
			return
		}
		task := list[idx]
		b.schedulesMu.Unlock()

		harnesses := s.discoverHarnesses()
		if len(harnesses) == 0 {
			writeJSONError(w, http.StatusServiceUnavailable, "no harness available to run schedule")
			return
		}
		chosen := harnesses[0]
		if task.Harness != "" {
			if h, ok := s.resolveHarness(task.Harness); ok {
				chosen = h
			}
		}
		if !s.startRun() {
			writeJSONError(w, http.StatusServiceUnavailable, "server is stopping")
			return
		}
		runID := s.runner.NextRunID()
		cwd := s.resolveRequestCWD(task.CWD)
		now := time.Now().UTC().Format(time.RFC3339)

		b.schedulesMu.Lock()
		list = loadLocked()
		for i := range list {
			if list[i].ID == id {
				list[i].LastRunAt = now
				list[i].LastRunID = runID
				list[i].LastStatus = "running"
				list[i].UpdatedAt = now
				task = list[i]
				break
			}
		}
		_ = writeJSONFileAtomic(schedPath, list)
		b.schedulesMu.Unlock()

		runCtx, cancelRun := context.WithCancel(s.life)
		s.registerRunCancel(runID, "", cancelRun)
		go func() {
			defer s.bgRunsWg.Done()
			defer s.unregisterRunCancel(runID)
			defer cancelRun()
			promptArgs, promptDone, err := s.turnPrompt(runCtx, chosen.ID, chosen.BinaryPath, cwd)
			defer promptDone()
			if err == nil {
				err = s.runner.Run(runCtx, harness.RunRequest{
					RunID:       runID,
					HarnessID:   chosen.ID,
					BinaryPath:  chosen.BinaryPath,
					Prompt:      task.Prompt,
					CWD:         cwd,
					Model:       task.Model,
					ExtraArgs:   chosen.Args,
					Env:         s.agentKeys(),
					ToolsOff:               s.toolsOff(),
					PromptArgs:             promptArgs,
					Interactive:            false,
					AllowUserCLIExtensions: s.cfg.AllowUserCLIExtensions,
				}, func(harness.StreamEvent) {})
			}
			status := "done"
			if err != nil {
				status = "failed"
			}
			b.schedulesMu.Lock()
			cur := loadLocked()
			for i := range cur {
				if cur[i].ID == id && cur[i].LastRunID == runID {
					cur[i].LastStatus = status
					cur[i].UpdatedAt = time.Now().UTC().Format(time.RFC3339)
					break
				}
			}
			_ = writeJSONFileAtomic(schedPath, cur)
			b.schedulesMu.Unlock()
		}()
		s.recordLog("info", "schedules", fmt.Sprintf("started scheduled run %s for %s", runID, task.Name))
		writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "runId": runID, "schedule": task})
		return
	}

	writeJSONError(w, http.StatusNotFound, "not found")
}

// ---------------------------------------------------------------------------
// 8. System Resources: GET /api/system/resources
// ---------------------------------------------------------------------------

func (s *Server) handleSystemResources(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var ms goruntime.MemStats
	goruntime.ReadMemStats(&ms)
	cwd := s.currentCWD()
	diskFree, diskTotal, hasDisk := diskSpaceStats(cwd)
	resp := map[string]any{
		"goos":            goruntime.GOOS,
		"goarch":          goruntime.GOARCH,
		"numCPU":          goruntime.NumCPU(),
		"goroutines":      goruntime.NumGoroutine(),
		"memAllocBytes":   ms.Alloc,
		"memSysBytes":     ms.Sys,
		"uptimeMs":        time.Since(s.startedAt).Milliseconds(),
		"activeRuns":      s.runner.ActiveCount(),
		"activeTerminals": len(s.terminals.list()),
	}
	if hasDisk {
		resp["diskFreeBytes"] = diskFree
		resp["diskTotalBytes"] = diskTotal
	}
	writeJSON(w, http.StatusOK, resp)
}

// ---------------------------------------------------------------------------
// 9. Config File: GET/PUT /api/config, POST /api/config/open
// ---------------------------------------------------------------------------

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	ad := s.agentDir()
	if ad == "" {
		writeJSONError(w, http.StatusServiceUnavailable, "agent directory is not configured")
		return
	}
	cfgPath := filepath.Join(ad, "settings.json")
	b := s.ensureBatchState()
	b.configMu.Lock()
	defer b.configMu.Unlock()

	if r.URL.Path == "/api/config/open" {
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if !s.requireStrictMutationHeaders(w, r, false) {
			return
		}
		if _, err := os.Stat(cfgPath); errors.Is(err, os.ErrNotExist) {
			if err := os.MkdirAll(ad, 0o700); err != nil {
				s.writeError(w, http.StatusInternalServerError, err)
				return
			}
			if err := os.WriteFile(cfgPath, []byte("{}\n"), 0o600); err != nil {
				s.writeError(w, http.StatusInternalServerError, err)
				return
			}
		}
		raw, err := os.ReadFile(cfgPath)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"path":    cfgPath,
			"exists":  true,
			"content": string(raw),
		})
		return
	}

	switch r.Method {
	case http.MethodGet:
		raw, err := os.ReadFile(cfgPath)
		if errors.Is(err, os.ErrNotExist) {
			writeJSON(w, http.StatusOK, map[string]any{
				"path":    cfgPath,
				"exists":  false,
				"content": "{}\n",
				"parsed":  map[string]any{},
			})
			return
		}
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		var parsed map[string]any
		_ = json.Unmarshal(raw, &parsed)
		writeJSON(w, http.StatusOK, map[string]any{
			"path":    cfgPath,
			"exists":  true,
			"content": string(raw),
			"parsed":  parsed,
		})
	case http.MethodPut, http.MethodPost:
		if !s.requireStrictMutationHeaders(w, r, false) {
			return
		}
		var req struct {
			Content string         `json:"content"`
			Parsed  map[string]any `json:"parsed"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBatchBodyBytes)).Decode(&req); err != nil {
			writeDecodeError(w, err)
			return
		}
		var obj map[string]any
		if strings.TrimSpace(req.Content) != "" {
			if err := json.Unmarshal([]byte(req.Content), &obj); err != nil || obj == nil {
				writeJSONError(w, http.StatusBadRequest, "config content must be a valid JSON object")
				return
			}
		} else if req.Parsed != nil {
			obj = req.Parsed
		} else {
			writeJSONError(w, http.StatusBadRequest, "content or parsed config object is required")
			return
		}
		if err := writeJSONFileAtomic(cfgPath, obj); err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		raw, _ := os.ReadFile(cfgPath)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"path":    cfgPath,
			"exists":  true,
			"content": string(raw),
			"parsed":  obj,
		})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// ---------------------------------------------------------------------------
// 10. Durable In-Place Edit Rewind: POST /api/durable/conversations/<id>/rewind
// ---------------------------------------------------------------------------

func (s *Server) handleDurableConversationRewind(w http.ResponseWriter, r *http.Request, convID string) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.requireStrictMutationHeaders(w, r, false) {
		return
	}
	var req struct {
		EntryID string `json:"entryId"`
		Text    string `json:"text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if strings.TrimSpace(req.EntryID) == "" {
		writeJSONError(w, http.StatusBadRequest, "entryId is required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	conv, err := s.cfg.Runtime.RewindDurableConversation(ctx, convID, req.EntryID, req.Text)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		} else if strings.Contains(err.Error(), "invalid") {
			status = http.StatusBadRequest
		}
		s.writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"conversation": conv,
		"parentId":     conv.ParentID,
		"forkEntryId":  conv.ForkEntryID,
	})
}

// suppress unused import if runtime package is only referenced via types
var _ = runtime.DefaultInstanceName
