// SPDX-License-Identifier: MIT

// Package tracelog provides an opt-in, zero-overhead correlated JSONL trace log
// controlled by PIG_TRACE_LOG.
//
// When PIG_TRACE_LOG is unset at startup, Enabled returns false, WrapTransport
// returns the base http.RoundTripper unchanged, and all emit helpers return
// immediately with zero heap allocations.
//
// When PIG_TRACE_LOG is set, Init records PIG_TRACE_ID (generating one if
// unset), captures incoming PIG_TRACE_PARENT_ID as this process's parentId,
// generates a spanId for this process, and exports PIG_TRACE_LOG, PIG_TRACE_ID,
// and PIG_TRACE_PARENT_ID=<spanId> into the process environment so child pig,
// subagent, and extension processes inherit correlation into the same log.
//
// Events contain metadata only: prompts, message bodies, tool arguments or
// results, authorization headers, API keys, and URL query strings or userinfo
// are never logged.
package tracelog

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// EnvTraceLog enables correlated JSONL tracing to the named file path.
	EnvTraceLog = "PIG_TRACE_LOG"
	// EnvTraceID carries the correlation trace ID across parent and child processes.
	EnvTraceID = "PIG_TRACE_ID"
	// EnvTraceParentID carries the parent span ID to child processes.
	EnvTraceParentID = "PIG_TRACE_PARENT_ID"

	maxFieldLen = 256
	maxURLLen   = 512
	maxCauseLen = 512
)

var (
	enabled atomic.Bool

	stateMu sync.RWMutex
	state   traceState

	writeMu sync.Mutex
)

type traceState struct {
	path           string
	traceID        string
	spanID         string
	parentID       string
	startedAt      time.Time
	processEmitted bool
	exitEmitted    bool
	processMeta    ProcessInfo
}

func init() {
	Init()
}

// Init ensures trace correlation state and child environment variables are
// initialized when PIG_TRACE_LOG is set. When PIG_TRACE_LOG is unset, Init
// performs no allocations and returns immediately.
func Init() {
	if enabled.Load() {
		return
	}
	path := strings.TrimSpace(os.Getenv(EnvTraceLog))
	if path == "" {
		return
	}
	stateMu.Lock()
	if !enabled.Load() || state.path != path {
		configureFromEnvLocked(path)
	}
	stateMu.Unlock()
}

func configureFromEnvLocked(path string) {
	traceID := sanitizeBound(os.Getenv(EnvTraceID), maxFieldLen)
	if traceID == "" {
		traceID = randomHexID(16)
	}
	parentID := sanitizeBound(os.Getenv(EnvTraceParentID), maxFieldLen)
	spanID := randomHexID(8)

	state = traceState{
		path:      path,
		traceID:   traceID,
		spanID:    spanID,
		parentID:  parentID,
		startedAt: time.Now(),
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o700)
	}
	enabled.Store(true)

	_ = os.Setenv(EnvTraceLog, path)
	_ = os.Setenv(EnvTraceID, state.traceID)
	_ = os.Setenv(EnvTraceParentID, state.spanID)
}

// Enabled reports whether trace logging is active for this process.
func Enabled() bool {
	return enabled.Load()
}

// TraceID returns the active trace ID, or "" when disabled.
func TraceID() string {
	if !enabled.Load() {
		return ""
	}
	stateMu.RLock()
	defer stateMu.RUnlock()
	return state.traceID
}

// SpanID returns the active process span ID, or "" when disabled.
func SpanID() string {
	if !enabled.Load() {
		return ""
	}
	stateMu.RLock()
	defer stateMu.RUnlock()
	return state.spanID
}

// ParentID returns the incoming parent span ID, or "" when root or disabled.
func ParentID() string {
	if !enabled.Load() {
		return ""
	}
	stateMu.RLock()
	defer stateMu.RUnlock()
	return state.parentID
}

// ConfigureForTest enables trace logging to path for the duration of a test
// and returns a cleanup function that restores the previous state and env.
func ConfigureForTest(path string) func() {
	prevPath, hadPath := os.LookupEnv(EnvTraceLog)
	prevTraceID, hadTraceID := os.LookupEnv(EnvTraceID)
	prevParentID, hadParentID := os.LookupEnv(EnvTraceParentID)

	stateMu.Lock()
	prevEnabled := enabled.Load()
	prevState := traceState{
		path:        state.path,
		traceID:     state.traceID,
		spanID:      state.spanID,
		parentID:    state.parentID,
		startedAt:   state.startedAt,
		processMeta: state.processMeta,
	}
	if path == "" {
		enabled.Store(false)
		state = traceState{}
		_ = os.Unsetenv(EnvTraceLog)
		_ = os.Unsetenv(EnvTraceID)
		_ = os.Unsetenv(EnvTraceParentID)
	} else {
		_ = os.Setenv(EnvTraceLog, path)
		configureFromEnvLocked(path)
	}
	stateMu.Unlock()

	return func() {
		stateMu.Lock()
		enabled.Store(prevEnabled)
		state = prevState
		stateMu.Unlock()
		restoreEnv(EnvTraceLog, prevPath, hadPath)
		restoreEnv(EnvTraceID, prevTraceID, hadTraceID)
		restoreEnv(EnvTraceParentID, prevParentID, hadParentID)
	}
}

func restoreEnv(key, val string, had bool) {
	if had {
		_ = os.Setenv(key, val)
	} else {
		_ = os.Unsetenv(key)
	}
}

// ProcessInfo holds safe process-level metadata for process.start / process.exit.
type ProcessInfo struct {
	Mode       string
	Provider   string
	Model      string
	BaseURL    string
	ConfigRoot string
	UsePiDirs  bool
}

// HTTPEvent represents an http.request JSONL trace entry.
type HTTPEvent struct {
	Event      string `json:"event"`
	TS         string `json:"ts"`
	PID        int    `json:"pid"`
	TraceID    string `json:"traceId"`
	SpanID     string `json:"spanId"`
	ParentID   string `json:"parentId,omitempty"`
	Method     string `json:"method"`
	URL        string `json:"url"`
	TimeoutMs  *int   `json:"timeoutMs,omitempty"`
	Status     int    `json:"status"`
	DurationMs int64  `json:"durationMs"`
	DNSMs      *int64 `json:"dnsMs,omitempty"`
	DialMs     *int64 `json:"dialMs,omitempty"`
	TLSMs      *int64 `json:"tlsMs,omitempty"`
	TTFBMs     *int64 `json:"ttfbMs,omitempty"`
	ErrCode    string `json:"errCode,omitempty"`
	ErrCause   string `json:"errCause,omitempty"`
}

// RetryAttemptInfo holds metadata for a retry.attempt trace entry.
type RetryAttemptInfo struct {
	Provider    string
	Model       string
	Attempt     int
	MaxAttempts int
	DelayMs     int64
	Reason      string
}

// SetProcessInfo stores process metadata for deferred process.start / process.exit
// without immediately writing an event. Zero-alloc when disabled.
func SetProcessInfo(info ProcessInfo) {
	if !enabled.Load() {
		return
	}
	stateMu.Lock()
	setProcessInfoLocked(info)
	stateMu.Unlock()
}

// LogProcessStart emits a process.start event once for this process.
// When tracing is disabled it returns immediately with 0 allocations.
func LogProcessStart(info ProcessInfo) {
	if !enabled.Load() {
		return
	}
	stateMu.Lock()
	setProcessInfoLocked(info)
	emitStartLocked()
	stateMu.Unlock()
}

func setProcessInfoLocked(info ProcessInfo) {
	info.Mode = sanitizeBound(info.Mode, maxFieldLen)
	info.Provider = sanitizeBound(info.Provider, maxFieldLen)
	info.Model = sanitizeBound(info.Model, maxFieldLen)
	info.BaseURL = SanitizeURLString(info.BaseURL)
	info.ConfigRoot = sanitizeBound(info.ConfigRoot, maxURLLen)
	state.processMeta = info
}

type traceRecord struct {
	Event       string `json:"event"`
	TS          string `json:"ts"`
	PID         int    `json:"pid"`
	PPID        int    `json:"ppid,omitempty"`
	TraceID     string `json:"traceId"`
	SpanID      string `json:"spanId"`
	ParentID    string `json:"parentId,omitempty"`
	Mode        string `json:"mode,omitempty"`
	Provider    string `json:"provider,omitempty"`
	Model       string `json:"model,omitempty"`
	BaseURL     string `json:"baseUrl,omitempty"`
	ConfigRoot  string `json:"configRoot,omitempty"`
	UsePiDirs   *bool  `json:"usePiDirs,omitempty"`
	ExitCode    *int   `json:"exitCode,omitempty"`
	Method      string `json:"method,omitempty"`
	URL         string `json:"url,omitempty"`
	TimeoutMs   *int   `json:"timeoutMs,omitempty"`
	Status      *int   `json:"status,omitempty"`
	DurationMs  *int64 `json:"durationMs,omitempty"`
	ErrCode     string `json:"errCode,omitempty"`
	ErrCause    string `json:"errCause,omitempty"`
	Attempt     int    `json:"attempt,omitempty"`
	MaxAttempts int    `json:"maxAttempts,omitempty"`
	DelayMs     *int64 `json:"delayMs,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

func emitProcessLocked(event string, exitCode int, hasExit bool, durMs int64) {
	usePi := state.processMeta.UsePiDirs
	rec := traceRecord{
		Event:      event,
		PPID:       os.Getppid(),
		Mode:       state.processMeta.Mode,
		Provider:   state.processMeta.Provider,
		Model:      state.processMeta.Model,
		BaseURL:    state.processMeta.BaseURL,
		ConfigRoot: state.processMeta.ConfigRoot,
		UsePiDirs:  &usePi,
	}
	if hasExit {
		rec.ExitCode = &exitCode
		rec.DurationMs = &durMs
	}
	writeRecordLocked(state.path, state.traceID, state.spanID, state.parentID, &rec)
}

func emitStartLocked() {
	if state.processEmitted {
		return
	}
	state.processEmitted = true
	emitProcessLocked("process.start", 0, false, 0)
}

// LogProcessExit emits a process.exit event (ensuring process.start was emitted first)
// once for this process. When tracing is disabled it returns immediately with 0 allocations.
func LogProcessExit(exitCode int) {
	if !enabled.Load() {
		return
	}
	stateMu.Lock()
	emitStartLocked()
	if !state.exitEmitted {
		state.exitEmitted = true
		emitProcessLocked("process.exit", exitCode, true, time.Since(state.startedAt).Milliseconds())
	}
	stateMu.Unlock()
}

// LogHTTPRequest emits an http.request event. When tracing is disabled it
// returns immediately with 0 allocations.
func LogHTTPRequest(ev HTTPEvent) {
	if !enabled.Load() {
		return
	}
	logHTTPRequestSlow(ev)
}

//go:noinline
func logHTTPRequestSlow(ev HTTPEvent) {
	writeRecord(&traceRecord{
		Event:      "http.request",
		TS:         ev.TS,
		Method:     sanitizeBound(ev.Method, 32),
		URL:        SanitizeURLString(ev.URL),
		TimeoutMs:  ev.TimeoutMs,
		Status:     &ev.Status,
		DurationMs: &ev.DurationMs,
		ErrCode:    sanitizeBound(ev.ErrCode, 64),
		ErrCause:   sanitizeCause(ev.ErrCause),
	})
}

// LogRetryAttempt emits a retry.attempt event. When tracing is disabled it
// returns immediately with 0 allocations.
func LogRetryAttempt(info RetryAttemptInfo) {
	if !enabled.Load() {
		return
	}
	logRetryAttemptSlow(info)
}

//go:noinline
func logRetryAttemptSlow(info RetryAttemptInfo) {
	writeRecord(&traceRecord{
		Event:       "retry.attempt",
		Provider:    sanitizeBound(info.Provider, maxFieldLen),
		Model:       sanitizeBound(info.Model, maxFieldLen),
		Attempt:     info.Attempt,
		MaxAttempts: info.MaxAttempts,
		DelayMs:     &info.DelayMs,
		Reason:      sanitizeCause(info.Reason),
	})
}

// ReadRecentFailedHTTPRequests reads up to limit most recent failed
// http.request entries (status >= 400 or non-empty errCode/errCause) from path,
// returned in chronological order (newest last).
func ReadRecentFailedHTTPRequests(path string, limit int) ([]HTTPEvent, error) {
	if path == "" || limit <= 0 {
		return nil, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var failed []HTTPEvent
	for len(raw) > 0 {
		var line []byte
		line, raw, _ = bytes.Cut(raw, []byte{'\n'})
		if len(line) == 0 {
			continue
		}
		var ev HTTPEvent
		if json.Unmarshal(line, &ev) != nil || ev.Event != "http.request" {
			continue
		}
		if ev.Status >= 400 || ev.ErrCode != "" || ev.ErrCause != "" {
			failed = append(failed, ev)
		}
	}
	if len(failed) > limit {
		failed = failed[len(failed)-limit:]
	}
	return failed, nil
}

func writeRecord(rec *traceRecord) {
	stateMu.RLock()
	path, traceID, spanID, parentID := state.path, state.traceID, state.spanID, state.parentID
	stateMu.RUnlock()
	writeRecordLocked(path, traceID, spanID, parentID, rec)
}

func writeRecordLocked(path, traceID, spanID, parentID string, rec *traceRecord) {
	if path == "" {
		return
	}
	if rec.TS == "" {
		rec.TS = time.Now().UTC().Format(time.RFC3339Nano)
	}
	rec.PID = os.Getpid()
	rec.TraceID = traceID
	rec.SpanID = spanID
	rec.ParentID = parentID
	data, err := json.Marshal(rec)
	if err != nil {
		return
	}
	data = append(data, '\n')
	writeMu.Lock()
	if f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		_, _ = f.Write(data)
		_ = f.Close()
	}
	writeMu.Unlock()
}

// SanitizeURL returns scheme://host/path with userinfo, query, and fragment removed,
// bounded in length and stripped of control characters.
func SanitizeURL(u *url.URL) string {
	if u == nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	host := u.Host
	path := u.Path
	if path == "" {
		path = u.RawPath
	}
	if u.Opaque != "" {
		opaque := u.Opaque
		if host != "" {
			opaque = strings.TrimPrefix(opaque, "//"+host)
		}
		opaque, _, _ = strings.Cut(opaque, "?")
		opaque, _, _ = strings.Cut(opaque, "#")
		path = opaque
	}
	if scheme != "" {
		scheme += "://"
	}
	return sanitizeBound(scheme+host+path, maxURLLen)
}

// SanitizeURLString parses raw and returns scheme://host/path without query,
// fragment, or userinfo. Empty input returns "".
func SanitizeURLString(raw string) string {
	if raw = sanitizeBound(raw, 0); raw == "" {
		return ""
	}
	if u, err := url.Parse(raw); err == nil && (u.Scheme != "" || u.Host != "") {
		return SanitizeURL(u)
	}
	s, _, _ := strings.Cut(raw, "?")
	s, _, _ = strings.Cut(s, "#")
	return sanitizeBound(s, maxURLLen)
}

func sanitizeBound(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var buf []byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c == 0x7f {
			if buf == nil {
				buf = []byte(s)
			}
			buf[i] = ' '
		}
	}
	if buf != nil {
		s = strings.TrimSpace(string(buf))
	}
	if maxLen > 0 && len(s) > maxLen {
		return s[:maxLen]
	}
	return s
}

func sanitizeCause(s string) string {
	s = sanitizeBound(s, maxCauseLen)
	if s == "" {
		return ""
	}
	// Redact any embedded query string in error messages.
	if idx := strings.Index(s, "://"); idx >= 0 {
		if q := strings.IndexByte(s[idx:], '?'); q >= 0 {
			end := idx + q
			for end < len(s) && s[end] != ' ' && s[end] != '"' && s[end] != '\'' {
				end++
			}
			s = s[:idx+q] + s[end:]
		}
	}
	return s
}

func randomHexID(numBytes int) string {
	var buf [16]byte
	b := buf[:numBytes]
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
