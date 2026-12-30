package harness

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// TokenUsage reports token counts on assistant turns when the harness stream provides them.
type TokenUsage struct {
	Input             int  `json:"input,omitempty"`
	Output            int  `json:"output,omitempty"`
	CacheRead         int  `json:"cacheRead,omitempty"`
	CacheWrite        int  `json:"cacheWrite,omitempty"`
	UncachedInput     *int `json:"uncachedInput,omitempty"`
	TotalPromptTokens *int `json:"totalPromptTokens,omitempty"`
	// Cost is the price of each kind of token, when the harness says it.
	Cost *TokenCost `json:"cost,omitempty"`
}

// TokenCost is what the tokens of a request cost in dollars. Total is what was billed, which a provider may say itself.
type TokenCost struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
	Total      float64 `json:"total"`
}

// TodoItem represents one structured task checklist entry projected from a session stream or tool call.
type TodoItem struct {
	ID       string `json:"id,omitempty"`
	Content  string `json:"content"`
	Status   string `json:"status"` // pending, in_progress, completed, cancelled
	Priority string `json:"priority,omitempty"`
}

// RetryInfo describes a retry/backoff event emitted by a harness.
type RetryInfo struct {
	Attempt     int    `json:"attempt"`
	MaxAttempts int    `json:"maxAttempts,omitempty"`
	NextAt      string `json:"nextAt,omitempty"`
	Message     string `json:"message,omitempty"`
}

// DiffStats summarizes added/removed line counts on file-modifying tool calls.
type DiffStats struct {
	Additions int `json:"additions"`
	Deletions int `json:"deletions"`
	Files     int `json:"files,omitempty"`
}

// ToolDetails is what a tool tells the page beside its result.
type ToolDetails struct {
	// Diff is what an edit changed in the file: its lines with their numbers, a sign before each.
	Diff string `json:"diff,omitempty"`
}

// ToolDetailsOf reads the details of a tool's result that worked, nil when they say nothing the page shows.
func ToolDetailsOf(result any) *ToolDetails {
	r, _ := result.(map[string]any)
	details, _ := r["details"].(map[string]any)
	diff := stringField(details, "diff")
	if diff == "" {
		return nil
	}
	if len(diff) > maxToolDiff {
		diff = strings.ToValidUTF8(diff[:maxToolDiff], "")
		diff = diff[:strings.LastIndexByte(diff, '\n')+1] + " ..."
	}
	return &ToolDetails{Diff: diff}
}

// Diagnostic describes a structured diagnostic (e.g. LSP error/warning) attached to a tool result.
type Diagnostic struct {
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	Message  string `json:"message"`
	Severity string `json:"severity,omitempty"`
}

// InteractiveOption is one choice in a question/clarify interactive request.
type InteractiveOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// PendingRequest represents a live mid-turn interactive prompt from a running harness:
// kind is "approval" (tool permission), "clarify" / "question" (choice prompt), or "form" / "elicitation".
type PendingRequest struct {
	ID          string              `json:"id"`
	RunID       string              `json:"runId"`
	Kind        string              `json:"kind"` // approval, clarify, question, form, elicitation
	Title       string              `json:"title,omitempty"`
	Prompt      string              `json:"prompt,omitempty"`
	ToolName    string              `json:"toolName,omitempty"`
	ToolArgs    string              `json:"toolArgs,omitempty"`
	Options     []InteractiveOption `json:"options,omitempty"`
	Schema      map[string]any      `json:"schema,omitempty"`
	AllowCustom bool                `json:"allowCustom,omitempty"`
	CreatedAt   string              `json:"createdAt,omitempty"`
}

// InteractiveResponse is written as a single NDJSON line to the harness stdin.
type InteractiveResponse struct {
	Type   string         `json:"type"` // interactive_response
	ID     string         `json:"id"`
	Choice string         `json:"choice,omitempty"` // once, session, always, deny, reject, cancel
	Reason string         `json:"reason,omitempty"`
	Answer any            `json:"answer,omitempty"`
	Values map[string]any `json:"values,omitempty"`
	Cancel bool           `json:"cancel,omitempty"`
}

// ContextUsage reports harness-measured context window usage when the harness stream emits it.
type ContextUsage struct {
	Used   int `json:"used"`
	Window int `json:"window"`
}

// StreamEvent is a normalized event streamed from a pig-* harness turn over SSE.
type StreamEvent struct {
	answered bool // a message_end of an answer that did not fail

	Type            string          `json:"type"` // start, text_delta, thinking_delta, tool_start, tool_end, message_end, context_usage, todos_update, retry, compaction_queued, compaction_start, compaction, notice, interactive_request, interactive_resolved, stderr, error, done
	RunID           string          `json:"runId,omitempty"`
	Harness         string          `json:"harness,omitempty"`
	EntryKind       string          `json:"entryKind,omitempty"` // user, assistant, shell, notice, compaction, error, retry
	CompactionState string          `json:"compactionState,omitempty"`
	Text            string          `json:"text,omitempty"`
	ToolID          string          `json:"toolId,omitempty"`
	ToolName        string          `json:"toolName,omitempty"`
	Args            string          `json:"args,omitempty"`
	InputParts      []any           `json:"inputParts,omitempty"`
	Result          string          `json:"result,omitempty"`
	OutputParts     []any           `json:"outputParts,omitempty"`
	Details         *ToolDetails    `json:"details,omitempty"`
	Metadata        map[string]any  `json:"metadata,omitempty"`
	DiffStats       *DiffStats      `json:"diffStats,omitempty"`
	Diagnostics     []Diagnostic    `json:"diagnostics,omitempty"`
	Todos           []TodoItem      `json:"todos,omitempty"`
	ChildSessionID  string          `json:"childSessionId,omitempty"`
	Tokens          *TokenUsage     `json:"tokens,omitempty"`
	Cost            *float64        `json:"cost,omitempty"`
	ContextUsage    *ContextUsage   `json:"contextUsage,omitempty"`
	DurationMs      *int64          `json:"durationMs,omitempty"`
	DecodeMs        *int64          `json:"decodeMs,omitempty"`
	TPS             *float64        `json:"tps,omitempty"`
	TimestampMs     int64           `json:"timestampMs,omitempty"`
	StartedAt       string          `json:"startedAt,omitempty"`
	EndedAt         string          `json:"endedAt,omitempty"`
	Retry           *RetryInfo      `json:"retry,omitempty"`
	Request         *PendingRequest `json:"request,omitempty"`
	RequestID       string          `json:"requestId,omitempty"`
	IsError         bool            `json:"isError,omitempty"`
	Error           string          `json:"error,omitempty"`
}

// RunRequest configures a single JSON-streaming turn against a pig* binary.
// MCPTools in RunRequest.ToolsOff turns MCP off.
const MCPTools = "mcp"

type RunRequest struct {
	RunID          string
	ConversationID string // validated durable destination, never a CLI argument
	HarnessID      string
	BinaryPath     string
	Prompt         string
	CWD            string
	SessionPath    string
	Model          string
	ThinkingLevel  string
	ExtraArgs      []string
	// Env is added to the server's own environment: the keys the server holds for the agent.
	Env         []string
	FileArgs    []string // validated local paths passed as @<path> after "--" for PiG multimodal/file args
	PromptArgs  []string // PiG flags for what the agent is told: context files, skills, templates
	ToolsOff    []string // tool names the agent must not have; MCPTools stands for every MCP server
	Interactive bool     // when true, keep stdin open for interactive_response and steer lines (omit --no-stdin)
	// AllowUserCLIExtensions permits external PiG CLI harnesses to load personal extensions from
	// ~/.pig/agent/extensions/. Defaults to false (--no-extensions) to match upstream apps/roam isolation.
	AllowUserCLIExtensions bool
	// InProcess runs the turn in-process via PiG's ai package instead of spawning an external CLI binary.
	InProcess bool
	// ResolveSecret looks up an encrypted vault secret by key (e.g. OAUTH_CRED_<PROVIDER> or provider API key env var).
	ResolveSecret func(key string) (value string, ok bool, err error)
	// SaveSecret persists an updated vault secret (e.g. refreshed OAuth credentials).
	SaveSecret func(key, value string) error
	// AgentDir is the optional agent state directory for in-process runs.
	AgentDir string
}

// CLIExtensionDiagnostics describes the active user CLI extension isolation state
// for external PiG CLI harness runs.
type CLIExtensionDiagnostics struct {
	AllowUserCLIExtensions bool     `json:"allowUserCliExtensions"`
	Isolated               bool     `json:"isolated"`
	ExtensionsDir          string   `json:"extensionsDir,omitempty"`
	ActiveExtensions       []string `json:"activeExtensions"`
}

// InspectUserCLIExtensions reports whether external PiG CLI harnesses isolate user extensions
// and lists active entries from <agentDir>/extensions when explicitly opted in.
func InspectUserCLIExtensions(agentDir string, allow bool) CLIExtensionDiagnostics {
	diag := CLIExtensionDiagnostics{
		AllowUserCLIExtensions: allow,
		Isolated:               !allow,
		ActiveExtensions:       []string{},
	}
	dir := strings.TrimSpace(agentDir)
	if dir != "" {
		diag.ExtensionsDir = filepath.Join(dir, "extensions")
	}
	if !allow || diag.ExtensionsDir == "" {
		return diag
	}
	entries, err := os.ReadDir(diag.ExtensionsDir)
	if err != nil {
		return diag
	}
	for _, entry := range entries {
		name := entry.Name()
		if name == "" || strings.HasPrefix(name, ".") {
			continue
		}
		diag.ActiveExtensions = append(diag.ActiveExtensions, name)
	}
	sort.Strings(diag.ActiveExtensions)
	return diag
}

// RunInfo describes an active, backgrounded, or recently completed harness run.
type RunInfo struct {
	ID             string `json:"id"`
	ConversationID string `json:"conversationId,omitempty"`
	Label          string `json:"label"`
	Kind           string `json:"kind"` // "agent"
	Harness        string `json:"harness"`
	CWD            string `json:"cwd,omitempty"`
	Status         string `json:"status"` // "running", "done", "failed", "cancelled"
	Backgrounded   bool   `json:"backgrounded"`
	StartedAt      string `json:"startedAt"`
	EndedAt        string `json:"endedAt,omitempty"`
}

type activeRun struct {
	info         RunInfo
	cancel       context.CancelFunc
	stdinMu      sync.Mutex
	stdin        io.WriteCloser
	pending      map[string]PendingRequest
	emit         func(StreamEvent)
	backgrounded atomic.Bool
}

func (ar *activeRun) writeLine(v any) error {
	if ar == nil {
		return errors.New("run is not active")
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	ar.stdinMu.Lock()
	defer ar.stdinMu.Unlock()
	if ar.stdin == nil {
		return ErrNoMidTurnInput
	}
	_, err = ar.stdin.Write(b)
	return err
}

// ErrNoMidTurnInput reports a run that reads nothing after its prompt.
var ErrNoMidTurnInput = errors.New("this agent can't take a message while it works; send it when the reply is done")

// takesMidTurnInput is false for stock PiG: its JSON mode reads piped input as part of the prompt, so it waits for the
// pipe to close before it starts and never reads interactive_response or steer lines.
func takesMidTurnInput(req RunRequest) bool {
	return req.Interactive && normalizedHarnessID(req) != "pig"
}

func normalizedHarnessID(req RunRequest) string {
	id := req.HarnessID
	if id == "" {
		id = strings.TrimSuffix(filepath.Base(req.BinaryPath), ".exe")
	}
	return strings.ToLower(strings.TrimSpace(id))
}

type pendingRun struct {
	info         RunInfo
	backgrounded bool
}

// Runner manages active harness turns and supports cancellation, steering, backgrounding, and interactive replies by run ID.
type Runner struct {
	mu      sync.Mutex
	pending map[string]*pendingRun
	active  map[string]*activeRun
	recent  []RunInfo
	counter atomic.Uint64
}

const maxRecentRuns = 64

// NewRunner creates a Runner for executing and cancelling harness turns.
func NewRunner() *Runner {
	return &Runner{
		pending: make(map[string]*pendingRun),
		active:  make(map[string]*activeRun),
	}
}

// RegisterPending records a run before its harness subprocess starts so early Background/ListRuns
// calls see it deterministically instead of racing with Run startup.
func (r *Runner) RegisterPending(info RunInfo) {
	id := strings.TrimSpace(info.ID)
	if id == "" {
		return
	}
	if info.Kind == "" {
		info.Kind = "agent"
	}
	if info.Status == "" {
		info.Status = "running"
	}
	if info.StartedAt == "" {
		info.StartedAt = time.Now().UTC().Format(time.RFC3339)
	}
	r.mu.Lock()
	if r.pending == nil {
		r.pending = make(map[string]*pendingRun)
	}
	if _, exists := r.active[id]; !exists {
		if _, dup := r.pending[id]; !dup {
			r.pending[id] = &pendingRun{info: info}
		}
	}
	r.mu.Unlock()
}

// DropPending removes a pending run entry if it never reached active execution.
func (r *Runner) DropPending(runID string) {
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return
	}
	r.mu.Lock()
	delete(r.pending, runID)
	r.mu.Unlock()
}

// NextRunID returns a unique run identifier.
func (r *Runner) NextRunID() string {
	return fmt.Sprintf("run-%d", r.counter.Add(1))
}

// Stop cancels an active run by ID. If runID is empty, all active runs are cancelled.
func (r *Runner) Stop(runID string) int {
	r.mu.Lock()
	defer r.mu.Unlock()

	if runID != "" {
		ar, ok := r.active[runID]
		if !ok {
			return 0
		}
		delete(r.active, runID)
		ar.cancel()
		return 1
	}

	n := len(r.active)
	for id, ar := range r.active {
		delete(r.active, id)
		ar.cancel()
	}
	return n
}

// ActiveCount returns the number of currently running or pending harness turns.
func (r *Runner) ActiveCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.active) + len(r.pending)
}

// Background marks an active or pending run as backgrounded so the caller may detach its
// foreground stream without terminating the underlying harness process.
func (r *Runner) Background(runID string) (RunInfo, error) {
	runID = strings.TrimSpace(runID)
	r.mu.Lock()
	defer r.mu.Unlock()
	if runID != "" {
		if target := r.active[runID]; target != nil {
			target.backgrounded.Store(true)
			target.info.Backgrounded = true
			return target.info, nil
		}
		if pending := r.pending[runID]; pending != nil {
			pending.backgrounded = true
			pending.info.Backgrounded = true
			return pending.info, nil
		}
		return RunInfo{}, fmt.Errorf("active run %q not found", runID)
	}
	for _, ar := range r.active {
		ar.backgrounded.Store(true)
		ar.info.Backgrounded = true
		return ar.info, nil
	}
	for _, p := range r.pending {
		p.backgrounded = true
		p.info.Backgrounded = true
		return p.info, nil
	}
	return RunInfo{}, fmt.Errorf("active run %q not found", runID)
}

// IsBackgrounded reports whether the given run has been moved to the background.
func (r *Runner) IsBackgrounded(runID string) bool {
	runID = strings.TrimSpace(runID)
	r.mu.Lock()
	defer r.mu.Unlock()
	if ar, ok := r.active[runID]; ok {
		return ar.backgrounded.Load()
	}
	if p, ok := r.pending[runID]; ok {
		return p.backgrounded
	}
	return false
}

// ListRuns returns active and pending runs followed by recently finished runs (newest-first).
func (r *Runner) ListRuns() []RunInfo {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]RunInfo, 0, len(r.active)+len(r.pending)+len(r.recent))
	for _, ar := range r.active {
		info := ar.info
		info.Backgrounded = ar.backgrounded.Load()
		out = append(out, info)
	}
	for id, p := range r.pending {
		if _, ok := r.active[id]; ok {
			continue
		}
		info := p.info
		info.Backgrounded = p.backgrounded
		out = append(out, info)
	}
	for i := len(r.recent) - 1; i >= 0; i-- {
		out = append(out, r.recent[i])
	}
	return out
}

func (r *Runner) finishRun(runID, status string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ar, ok := r.active[runID]
	if !ok {
		return
	}
	delete(r.active, runID)
	info := ar.info
	info.Backgrounded = ar.backgrounded.Load()
	info.Status = status
	info.EndedAt = time.Now().UTC().Format(time.RFC3339)
	r.recent = append(r.recent, info)
	if len(r.recent) > maxRecentRuns {
		r.recent = append([]RunInfo(nil), r.recent[len(r.recent)-maxRecentRuns:]...)
	}
}

// PendingRequests returns all currently open interactive requests across active runs
// (or for a specific runID when non-empty).
func (r *Runner) PendingRequests(runID string) []PendingRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []PendingRequest{}
	for id, ar := range r.active {
		if runID != "" && id != runID {
			continue
		}
		for _, req := range ar.pending {
			out = append(out, req)
		}
	}
	return out
}

// Respond delivers an interactive response to a pending request on an active run,
// writing the JSON line to the harness process stdin and clearing the pending entry.
func (r *Runner) Respond(runID, requestID string, resp InteractiveResponse) error {
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return errors.New("request id is required")
	}
	r.mu.Lock()
	var target *activeRun
	if runID != "" {
		if ar, ok := r.active[runID]; ok {
			if _, exists := ar.pending[requestID]; exists {
				target = ar
			}
		}
	} else {
		for _, ar := range r.active {
			if _, exists := ar.pending[requestID]; exists {
				target = ar
				break
			}
		}
	}
	if target == nil {
		r.mu.Unlock()
		return fmt.Errorf("pending request %q not found", requestID)
	}
	delete(target.pending, requestID)
	emit := target.emit
	r.mu.Unlock()

	resp.Type = "interactive_response"
	resp.ID = requestID
	if err := target.writeLine(resp); err != nil {
		return err
	}
	if emit != nil {
		emit(StreamEvent{
			Type:      "interactive_resolved",
			RequestID: requestID,
		})
	}
	return nil
}

// Steer sends a mid-turn steer, queue, or interrupt instruction to an active run's stdin.
func (r *Runner) Steer(runID, text, mode string) error {
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return errors.New("runId is required")
	}
	mode = strings.TrimSpace(mode)
	if mode == "" {
		mode = "steer"
	}
	switch mode {
	case "steer", "queue", "interrupt":
	default:
		return fmt.Errorf("unsupported steer mode %q", mode)
	}
	r.mu.Lock()
	ar, ok := r.active[runID]
	r.mu.Unlock()
	if !ok {
		return fmt.Errorf("active run %q not found", runID)
	}
	if mode == "interrupt" && strings.TrimSpace(text) == "" {
		r.Stop(runID)
		return nil
	}
	return ar.writeLine(map[string]any{
		"type": "steer",
		"mode": mode,
		"text": text,
	})
}

// defaultStopGrace is the grace period given to a cancelled harness process group after
// SIGTERM before escalating to SIGKILL (lets PiG print/JSON mode run disposeRuntime()). PiG waits 3 s for a tool that
// does not stop (coding/extension/host/subprocess ToolAbortGrace) before it kills its extension host, which is in a
// process group of its own: a PiG killed earlier leaves that host running.
const defaultStopGrace = 4 * time.Second

// SupportsFileArgs reports whether the harness CLI follows PiG's `@file` positional argument
// convention after `--` (which loads images into multimodal vision blocks and files into prompt context).
func SupportsFileArgs(harnessID, binaryPath string) bool {
	check := func(s string) bool {
		s = strings.ToLower(strings.TrimSpace(s))
		return s == "pig" || strings.HasPrefix(s, "pig-") || strings.HasPrefix(s, "oh-my-") && strings.Contains(s, "pig")
	}
	if check(harnessID) {
		return true
	}
	if binaryPath != "" {
		base := strings.TrimSuffix(filepath.Base(binaryPath), ".exe")
		return check(base)
	}
	return false
}

// Run executes the harness binary in `-p --mode json` mode and invokes emit for each normalized event.
func (r *Runner) Run(ctx context.Context, req RunRequest, emit func(StreamEvent)) error {
	if req.InProcess || (strings.EqualFold(strings.TrimSpace(req.HarnessID), "pig") && strings.TrimSpace(req.BinaryPath) == "") {
		return r.runInProcess(ctx, req, emit)
	}
	if strings.TrimSpace(req.BinaryPath) == "" {
		return errors.New("harness binary path is required")
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return errors.New("prompt is required")
	}

	runID := req.RunID
	if runID == "" {
		runID = r.NextRunID()
	}

	runCtx, cancel := context.WithCancel(ctx)
	args := make([]string, 0, len(req.ExtraArgs)+len(req.FileArgs)+10)
	args = append(args, req.ExtraArgs...)
	args = append(args, "-p", "--mode", "json")
	if !takesMidTurnInput(req) {
		args = append(args, "--no-stdin")
	}
	if req.SessionPath != "" {
		args = append(args, "--session", req.SessionPath)
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if lvl := strings.TrimSpace(req.ThinkingLevel); lvl != "" {
		args = append(args, "--thinking", lvl)
	}
	if SupportsFileArgs(req.HarnessID, req.BinaryPath) {
		if !req.AllowUserCLIExtensions && !slices.Contains(args, "--no-extensions") {
			args = append(args, "--no-extensions")
		}
		args = append(args, req.PromptArgs...)
		var tools []string
		for _, name := range req.ToolsOff {
			if name == MCPTools {
				args = append(args, "--no-mcp")
			} else {
				tools = append(tools, name)
			}
		}
		if len(tools) > 0 {
			args = append(args, "--exclude-tools", strings.Join(tools, ","))
		}
	}
	args = append(args, "--")
	if len(req.FileArgs) > 0 && SupportsFileArgs(req.HarnessID, req.BinaryPath) {
		for _, fp := range req.FileArgs {
			if clean := strings.TrimSpace(fp); clean != "" {
				args = append(args, "@"+clean)
			}
		}
	}
	args = append(args, req.Prompt)
	cmd := exec.CommandContext(runCtx, req.BinaryPath, args...)
	if len(req.Env) > 0 {
		cmd.Env = append(os.Environ(), req.Env...)
	}
	if req.CWD != "" {
		cmd.Dir = req.CWD
	}
	procGuard := configureHarnessProcessTree(cmd, defaultStopGrace)
	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return fmt.Errorf("stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdinPipe.Close()
		cancel()
		return fmt.Errorf("stdout pipe: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = stdinPipe.Close()
		cancel()
		return fmt.Errorf("stderr pipe: %w", err)
	}

	var emitMu sync.Mutex
	safeEmit := func(ev StreamEvent) {
		ev.RunID = runID
		ev.Harness = req.HarnessID
		emitMu.Lock()
		emit(ev)
		emitMu.Unlock()
	}

	label := req.HarnessID
	if label == "" {
		label = filepath.Base(req.BinaryPath)
	}
	ar := &activeRun{
		info: RunInfo{
			ID:             runID,
			ConversationID: req.ConversationID,
			Label:          label,
			Kind:           "agent",
			Harness:        req.HarnessID,
			CWD:            req.CWD,
			Status:         "running",
			StartedAt:      time.Now().UTC().Format(time.RFC3339),
		},
		cancel:  cancel,
		pending: make(map[string]PendingRequest),
		emit:    safeEmit,
	}
	if takesMidTurnInput(req) {
		ar.stdin = stdinPipe // set before the run can be found, so no line is taken that the agent never reads
	}

	r.mu.Lock()
	if p, ok := r.pending[runID]; ok {
		if p.backgrounded {
			ar.backgrounded.Store(true)
			ar.info.Backgrounded = true
		}
		delete(r.pending, runID)
	}
	r.active[runID] = ar
	r.mu.Unlock()
	finalStatus := "done"
	defer func() {
		r.finishRun(runID, finalStatus)
		ar.stdinMu.Lock()
		if ar.stdin != nil {
			_ = ar.stdin.Close()
			ar.stdin = nil
		}
		ar.stdinMu.Unlock()
		cancel()
	}()

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", req.HarnessID, err)
	}
	cleanupProc := procGuard.onStart(cmd)
	defer cleanupProc()

	if !takesMidTurnInput(req) {
		// Close stdin immediately for non-interactive runs so binaries waiting on EOF do not hang.
		_ = stdinPipe.Close()
	}

	turnStart := time.Now()
	var firstOutputAt time.Time
	safeEmit(StreamEvent{Type: "start", TimestampMs: turnStart.UnixMilli()})

	// Written by the readers below, read once both are done.
	var lastStderr, modelError string
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		scanStderr(stderr, func(ev StreamEvent) {
			if ev.Text != "" {
				lastStderr = ev.Text
			}
			safeEmit(ev)
		})
	}()

	scanDone := make(chan struct{})
	go func() {
		defer close(scanDone)
		scanNDJSON(stdout, func(ev StreamEvent) {
			now := time.Now()
			if ev.TimestampMs == 0 {
				ev.TimestampMs = now.UnixMilli()
			}
			switch ev.Type {
			case "text_delta", "thinking_delta":
				if ev.Text != "" && firstOutputAt.IsZero() {
					firstOutputAt = now
				}
			case "tool_start":
				if ev.StartedAt == "" {
					ev.StartedAt = now.UTC().Format(time.RFC3339Nano)
				}
			case "tool_end":
				if ev.EndedAt == "" {
					ev.EndedAt = now.UTC().Format(time.RFC3339Nano)
				}
			case "message_end":
				// An answer after a failed one is a retry that worked.
				if ev.Error != "" || ev.answered {
					modelError, ev.Error = ev.Error, ""
				}
				dur := now.Sub(turnStart).Milliseconds()
				if dur < 0 {
					dur = 0
				}
				ev.DurationMs = &dur
				if ev.DecodeMs == nil && !firstOutputAt.IsZero() {
					dm := now.Sub(firstOutputAt).Milliseconds()
					if dm < 0 {
						dm = 0
					}
					ev.DecodeMs = &dm
				}
				if ev.TPS == nil && ev.Tokens != nil && ev.Tokens.Output > 0 && ev.DecodeMs != nil && *ev.DecodeMs > 0 {
					tps := float64(ev.Tokens.Output) / (float64(*ev.DecodeMs) / 1000.0)
					ev.TPS = &tps
				}
				turnStart = now
				firstOutputAt = time.Time{}
			}
			if ev.Type == "interactive_request" && ev.Request != nil {
				ev.Request.RunID = runID
				if ev.Request.CreatedAt == "" {
					ev.Request.CreatedAt = now.UTC().Format(time.RFC3339)
				}
				r.mu.Lock()
				ar.pending[ev.Request.ID] = *ev.Request
				r.mu.Unlock()
			} else if ev.Type == "interactive_resolved" && ev.RequestID != "" {
				r.mu.Lock()
				delete(ar.pending, ev.RequestID)
				r.mu.Unlock()
			}
			safeEmit(ev)
		})
	}()

	// Wait for stdout/stderr readers to drain first (required by os/exec.StdoutPipe contract
	// on normal exits). If the context is cancelled and a descendant holds a pipe open past
	// the grace period, force-kill the process group/job and close the pipes so Wait returns.
	pipesDone := make(chan struct{})
	go func() {
		<-scanDone
		wg.Wait()
		close(pipesDone)
	}()
	select {
	case <-pipesDone:
	case <-runCtx.Done():
		select {
		case <-pipesDone:
		case <-time.After(defaultStopGrace + 250*time.Millisecond):
			procGuard.forceKillTree()
			_ = stdout.Close()
			_ = stderr.Close()
			<-pipesDone
		}
	}
	waitErr := cmd.Wait()
	// Always clean up any orphaned descendants in the process group / job after the parent exits
	// (covers both cancellation and a parent exiting while a background grandchild outlives it).
	procGuard.forceKillTree()
	if runCtx.Err() != nil {
		finalStatus = "cancelled"
		safeEmit(StreamEvent{Type: "done", Error: "cancelled"})
		return runCtx.Err()
	}
	if waitErr != nil {
		finalStatus = "failed"
		reason := waitErr.Error()
		if modelError != "" {
			reason = modelError
		} else if lastStderr != "" {
			reason = lastStderr + " (" + reason + ")"
		}
		safeEmit(StreamEvent{Type: "error", Error: reason})
		safeEmit(StreamEvent{Type: "done", Error: waitErr.Error()})
		return waitErr
	}
	// The agent exits normally when the model failed; only its last answer says so.
	if modelError != "" {
		finalStatus = "failed"
		safeEmit(StreamEvent{Type: "error", Error: modelError})
		safeEmit(StreamEvent{Type: "done", Error: "failed"})
		return errors.New(modelError)
	}

	safeEmit(StreamEvent{Type: "done"})
	return nil
}

const (
	maxStderrLine = 256 << 10
	maxEventLine  = 4 << 20
	// A call's arguments, and what an edit changed, are kept whole to these sizes: the page reads both.
	maxToolArgs = 512 << 10
	maxToolDiff = 512 << 10
)

// readLines calls line with every trimmed, non-empty line of r until it ends. A line longer than limit is skipped and
// reported, never a reason to stop: the harness would block writing to a pipe nobody reads.
func readLines(r io.Reader, limit int, line func([]byte), skipped func()) {
	reader := bufio.NewReaderSize(r, 16<<10)
	var held []byte
	tooLong := false
	for {
		part, err := reader.ReadSlice('\n')
		if !tooLong && len(held)+len(part) > limit {
			tooLong, held = true, nil
		}
		if !tooLong {
			held = append(held, part...)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if tooLong {
			skipped()
		} else if text := bytes.TrimSpace(held); len(text) > 0 {
			line(text)
		}
		held, tooLong = held[:0], false
		if err != nil {
			return
		}
	}
}

func scanStderr(r io.Reader, emit func(StreamEvent)) {
	readLines(r, maxStderrLine, func(line []byte) {
		emit(StreamEvent{Type: "stderr", Text: string(line)})
	}, func() {
		emit(StreamEvent{Type: "stderr", Text: "skipped an error line longer than 256 KiB"})
	})
}

func scanNDJSON(r io.Reader, emit func(StreamEvent)) {
	readLines(r, maxEventLine, func(line []byte) {
		if line[0] != '{' {
			emit(StreamEvent{Type: "text_delta", Text: string(line) + "\n"})
			return
		}
		if ev, ok := ParseNDJSONLine(line); ok {
			emit(ev)
		}
	}, func() {
		emit(StreamEvent{Type: "stderr", Text: "skipped an event larger than 4 MiB"})
	})
}

// ParseNDJSONLine normalizes a single PiG `--mode json` NDJSON line into a StreamEvent.
func ParseNDJSONLine(raw []byte) (StreamEvent, bool) {
	var top map[string]any
	if err := json.Unmarshal(raw, &top); err != nil {
		return StreamEvent{}, false
	}

	kind, _ := top["type"].(string)
	switch kind {
	case "message_update":
		sub, _ := top["assistantMessageEvent"].(map[string]any)
		if sub == nil {
			sub, _ = top["event"].(map[string]any)
		}
		if sub == nil {
			return StreamEvent{}, false
		}
		subType, _ := sub["type"].(string)
		switch subType {
		case "text_delta":
			if delta, _ := sub["delta"].(string); delta != "" {
				return StreamEvent{Type: "text_delta", Text: delta}, true
			}
		case "thinking_delta":
			if delta, _ := sub["delta"].(string); delta != "" {
				return StreamEvent{Type: "thinking_delta", Text: delta}, true
			}
		}
		return StreamEvent{}, false

	case "text_delta":
		if delta, _ := top["delta"].(string); delta != "" {
			return StreamEvent{Type: "text_delta", Text: delta}, true
		}
		if text, _ := top["text"].(string); text != "" {
			return StreamEvent{Type: "text_delta", Text: text}, true
		}
		return StreamEvent{}, false

	case "thinking_delta":
		if delta, _ := top["delta"].(string); delta != "" {
			return StreamEvent{Type: "thinking_delta", Text: delta}, true
		}
		return StreamEvent{}, false

	case "tool_execution_start":
		id := stringField(top, "toolCallId", "id")
		name := stringField(top, "toolName", "name")
		args := toolArgs(top["args"])
		ev := StreamEvent{
			Type:           "tool_start",
			ToolID:         id,
			ToolName:       name,
			Args:           args,
			ChildSessionID: stringField(top, "childSessionId", "child_session_id"),
		}
		if parts, ok := top["inputParts"].([]any); ok {
			ev.InputParts = parts
		}
		if meta, ok := top["metadata"].(map[string]any); ok {
			ev.Metadata = meta
		}
		if isTodoToolName(name) {
			ev.Todos = parseTodos(top["args"])
		}
		return ev, true

	case "tool_execution_end":
		id := stringField(top, "toolCallId", "id")
		name := stringField(top, "toolName", "name")
		isErr, _ := top["isError"].(bool)
		res := extractToolResult(top["result"])
		ev := StreamEvent{
			Type:           "tool_end",
			ToolID:         id,
			ToolName:       name,
			Result:         res,
			IsError:        isErr,
			ChildSessionID: stringField(top, "childSessionId", "child_session_id"),
			DiffStats:      parseDiffStats(top["diffStats"], top["result"]),
			Diagnostics:    parseDiagnostics(top["diagnostics"], top["result"]),
		}
		if !isErr {
			ev.Details = ToolDetailsOf(top["result"])
		}
		if parts := extractOutputParts(top["result"]); len(parts) > 0 {
			ev.OutputParts = parts
		}
		if meta, ok := top["metadata"].(map[string]any); ok {
			ev.Metadata = meta
		} else if rm, ok := top["result"].(map[string]any); ok {
			if m, ok := rm["metadata"].(map[string]any); ok {
				ev.Metadata = m
			}
			if ev.ChildSessionID == "" {
				ev.ChildSessionID = stringField(rm, "childSessionId", "child_session_id", "sessionId")
			}
		}
		if isTodoToolName(name) {
			if todos := parseTodos(top["metadata"], top["result"], ev.Metadata); len(todos) > 0 {
				ev.Todos = todos
			}
		}
		return ev, true

	case "message_end":
		ev := StreamEvent{
			Type:         "message_end",
			EntryKind:    stringField(top, "entryKind", "kind"),
			Tokens:       parseTokenUsage(top["usage"], top["tokens"], top["message"]),
			Cost:         parseCost(top["cost"], top["usage"], top["message"]),
			ContextUsage: parseContextUsage(top["contextUsage"]),
		}
		if msg, ok := top["message"].(map[string]any); ok && stringField(msg, "role") == "assistant" {
			if stringField(msg, "stopReason") == "error" {
				ev.Error = cmp.Or(stringField(msg, "errorMessage"), "The model failed without giving a reason.")
			} else {
				ev.answered = true
			}
		}
		if dm, ok := intFieldPresent(top, "decodeMs", "decode_ms"); ok && dm >= 0 {
			dm64 := int64(dm)
			ev.DecodeMs = &dm64
		}
		if tps, ok := floatField(top, "tps", "tokensPerSecond"); ok && tps >= 0 {
			ev.TPS = &tps
		}
		return ev, true

	case "context_usage":
		cu := parseContextUsage(top)
		if cu == nil {
			return StreamEvent{}, false
		}
		return StreamEvent{
			Type:         "context_usage",
			ContextUsage: cu,
		}, true

	case "todos_update", "todo_update", "todos":
		todos := parseTodos(top["todos"], top["items"], top["plan"])
		if todos == nil {
			todos = []TodoItem{}
		}
		return StreamEvent{
			Type:  "todos_update",
			Todos: todos,
		}, true
	case "auto_retry_start":
		// pig tries a failed answer again: the failed one stays above the next.
		msg := stringField(top, "errorMessage")
		retry := &RetryInfo{Attempt: intField(top, "attempt"), MaxAttempts: intField(top, "maxAttempts"), Message: msg}
		if wait, ok := intFieldPresent(top, "delayMs"); ok {
			retry.NextAt = time.Now().Add(time.Duration(wait) * time.Millisecond).UTC().Format(time.RFC3339Nano)
		}
		return StreamEvent{Type: "retry", EntryKind: "retry", Text: msg, Retry: retry}, true

	case "retry", "session_retry":
		attempt := intField(top, "attempt", "count")
		nextAt := stringField(top, "nextAt", "next_at", "retryAt")
		msg := stringField(top, "message", "error", "reason")
		return StreamEvent{
			Type:      "retry",
			EntryKind: "retry",
			Text:      msg,
			Retry: &RetryInfo{
				Attempt: attempt,
				NextAt:  nextAt,
				Message: msg,
			},
		}, true

	case "compaction_queued":
		return StreamEvent{
			Type:            "compaction_queued",
			EntryKind:       "compaction",
			CompactionState: "queued",
			Text:            stringField(top, "summary", "text", "message", "reason"),
		}, true

	case "compaction_start":
		return StreamEvent{
			Type:            "compaction_start",
			EntryKind:       "compaction",
			CompactionState: "running",
			Text:            stringField(top, "summary", "text", "message", "reason"),
		}, true

	case "compaction", "compaction_end":
		summary := stringField(top, "summary", "text", "message")
		if summary == "" {
			if res, ok := top["result"].(map[string]any); ok {
				summary = stringField(res, "summary", "text", "message")
			}
		}
		return StreamEvent{
			Type:            "compaction",
			EntryKind:       "compaction",
			CompactionState: "idle",
			Text:            summary,
		}, true

	case "notice", "system_notice":
		return StreamEvent{
			Type:      "notice",
			EntryKind: "notice",
			Text:      stringField(top, "text", "message"),
		}, true

	case "approval_request", "permission_request", "clarify_request", "question_request", "form_request", "elicitation_request", "interactive_request":
		req := parsePendingRequest(kind, top)
		if req.ID == "" {
			return StreamEvent{}, false
		}
		return StreamEvent{
			Type:      "interactive_request",
			Request:   &req,
			RequestID: req.ID,
		}, true

	case "interactive_resolved", "approval_resolved", "permission_resolved":
		return StreamEvent{
			Type:      "interactive_resolved",
			RequestID: stringField(top, "id", "requestId", "request_id"),
		}, true

	case "error":
		msg := stringField(top, "error", "message")
		if msg == "" {
			msg = string(raw)
		}
		return StreamEvent{Type: "error", EntryKind: "error", Error: msg}, true
	}

	return StreamEvent{}, false
}

func parsePendingRequest(eventType string, top map[string]any) PendingRequest {
	kind := stringField(top, "kind")
	if kind == "" {
		switch eventType {
		case "approval_request", "permission_request":
			kind = "approval"
		case "clarify_request":
			kind = "clarify"
		case "question_request":
			kind = "question"
		case "form_request":
			kind = "form"
		case "elicitation_request":
			kind = "elicitation"
		default:
			kind = "approval"
		}
	}
	req := PendingRequest{
		ID:       stringField(top, "id", "requestId", "request_id", "toolCallId"),
		Kind:     kind,
		Title:    stringField(top, "title", "label"),
		Prompt:   stringField(top, "prompt", "question", "message", "description"),
		ToolName: stringField(top, "toolName", "tool_name", "tool"),
		ToolArgs: compactJSON(top["toolArgs"]),
	}
	if req.ToolArgs == "" {
		req.ToolArgs = compactJSON(top["args"])
	}
	if ac, ok := top["allowCustom"].(bool); ok {
		req.AllowCustom = ac
	}
	if schema, ok := top["schema"].(map[string]any); ok {
		req.Schema = schema
	}
	if opts, ok := top["options"].([]any); ok {
		for i, rawOpt := range opts {
			switch o := rawOpt.(type) {
			case string:
				req.Options = append(req.Options, InteractiveOption{ID: o, Label: o})
			case map[string]any:
				oid := stringField(o, "id", "value")
				label := stringField(o, "label", "title", "text")
				if oid == "" {
					oid = label
				}
				if oid == "" {
					oid = fmt.Sprintf("opt-%d", i+1)
				}
				if label == "" {
					label = oid
				}
				req.Options = append(req.Options, InteractiveOption{
					ID:          oid,
					Label:       label,
					Description: stringField(o, "description", "detail"),
				})
			}
		}
	}
	return req
}

func intField(m map[string]any, keys ...string) int {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			switch n := v.(type) {
			case float64:
				return int(n)
			case int:
				return n
			case int64:
				return int(n)
			}
		}
	}
	return 0
}

func floatField(m map[string]any, keys ...string) (float64, bool) {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if n, ok := v.(float64); ok {
				return n, true
			}
		}
	}
	return 0, false
}

// parseTokenUsage extracts normalized token counts where Input is strictly uncached input tokens
// (matching PiG's ai.Usage definition).
// Accepted shapes:
//   - PiG / normalized: { input, output, cacheRead, cacheWrite } (input is already uncached)
//   - Anthropic: { input_tokens, output_tokens, cache_read_input_tokens, cache_creation_input_tokens } (input_tokens is already uncached)
//   - OpenAI: { prompt_tokens, completion_tokens, prompt_tokens_details: { cached_tokens } } (or cache_read/cacheRead):
//     normalized to uncached input = max(0, prompt_tokens - cached_tokens).
func parseTokenUsage(candidates ...any) *TokenUsage {
	for _, c := range candidates {
		m, ok := c.(map[string]any)
		if !ok {
			continue
		}
		if u, ok := m["usage"].(map[string]any); ok {
			m = u
		}
		out := intField(m, "output", "outputTokens", "output_tokens", "completion_tokens")
		cr := intField(m, "cacheRead", "cache_read", "cacheReadInputTokens", "cache_read_input_tokens")
		if cr == 0 {
			if details, ok := m["prompt_tokens_details"].(map[string]any); ok {
				cr = intField(details, "cached_tokens")
			}
		}
		cw := intField(m, "cacheWrite", "cache_write", "cacheCreationInputTokens", "cache_creation_input_tokens")

		var in int
		var hasIn bool
		var totalPrompt *int
		if v, has := intFieldPresent(m, "input", "inputTokens", "input_tokens"); has {
			in = v
			hasIn = true
			tot := in + cr + cw
			totalPrompt = &tot
		} else if tp, has := intFieldPresent(m, "prompt_tokens"); has {
			in = tp - cr
			if in < 0 {
				in = 0
			}
			hasIn = true
			tpCopy := tp
			totalPrompt = &tpCopy
		}
		if in > 0 || out > 0 || cr > 0 || cw > 0 {
			u := &TokenUsage{Input: in, Output: out, CacheRead: cr, CacheWrite: cw}
			if hasIn {
				inCopy := in
				u.UncachedInput = &inCopy
			}
			u.TotalPromptTokens = totalPrompt
			u.Cost = parseTokenCost(m["cost"])
			return u
		}
	}
	return nil
}

func parseTokenCost(v any) *TokenCost {
	m, _ := v.(map[string]any)
	in, hasIn := floatField(m, "input")
	out, hasOut := floatField(m, "output")
	if !hasIn && !hasOut {
		return nil
	}
	read, _ := floatField(m, "cacheRead")
	write, _ := floatField(m, "cacheWrite")
	total, hasTotal := floatField(m, "total")
	if !hasTotal {
		total = in + out + read + write
	}
	return &TokenCost{Input: in, Output: out, CacheRead: read, CacheWrite: write, Total: total}
}

func intFieldPresent(m map[string]any, keys ...string) (int, bool) {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			switch n := v.(type) {
			case float64:
				return int(n), true
			case int:
				return n, true
			case int64:
				return int(n), true
			}
		}
	}
	return 0, false
}

func parseCost(candidates ...any) *float64 {
	for _, c := range candidates {
		switch v := c.(type) {
		case float64:
			val := v
			return &val
		case map[string]any:
			if n, ok := floatField(v, "total", "totalCost", "total_cost", "cost"); ok {
				return &n
			}
			if cm, ok := v["cost"].(map[string]any); ok {
				if n, ok := floatField(cm, "total", "totalCost"); ok {
					return &n
				}
			}
			if u, ok := v["usage"].(map[string]any); ok {
				if cm, ok := u["cost"].(map[string]any); ok {
					if n, ok := floatField(cm, "total"); ok {
						return &n
					}
				} else if n, ok := floatField(u, "cost", "totalCost"); ok {
					return &n
				}
			}
		}
	}
	return nil
}

func parseDiffStats(candidates ...any) *DiffStats {
	for _, c := range candidates {
		m, ok := c.(map[string]any)
		if !ok {
			continue
		}
		if d, ok := m["diffStats"].(map[string]any); ok {
			m = d
		} else if d, ok := m["diff_stats"].(map[string]any); ok {
			m = d
		}
		add := intField(m, "additions", "added", "linesAdded")
		del := intField(m, "deletions", "removed", "linesRemoved")
		files := intField(m, "files", "filesChanged")
		if add > 0 || del > 0 || files > 0 {
			return &DiffStats{Additions: add, Deletions: del, Files: files}
		}
	}
	return nil
}

func parseDiagnostics(candidates ...any) []Diagnostic {
	for _, c := range candidates {
		var list []any
		switch v := c.(type) {
		case []any:
			list = v
		case map[string]any:
			if d, ok := v["diagnostics"].([]any); ok {
				list = d
			}
		}
		if len(list) == 0 {
			continue
		}
		out := make([]Diagnostic, 0, len(list))
		for _, item := range list {
			dm, ok := item.(map[string]any)
			if !ok {
				continue
			}
			msg := stringField(dm, "message", "text")
			if msg == "" {
				continue
			}
			out = append(out, Diagnostic{
				File:     stringField(dm, "file", "path"),
				Line:     intField(dm, "line", "startLine"),
				Message:  msg,
				Severity: stringField(dm, "severity", "level"),
			})
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

func extractOutputParts(v any) []any {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	if content, ok := m["content"].([]any); ok && len(content) > 0 {
		return content
	}
	if parts, ok := m["parts"].([]any); ok && len(parts) > 0 {
		return parts
	}
	return nil
}

func stringField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

func compactJSON(v any) string { return jsonWithin(v, 2048) }

// toolArgs is a call's arguments as JSON the page can read, cut only when they are very long.
func toolArgs(v any) string { return jsonWithin(v, maxToolArgs) }

func jsonWithin(v any, limit int) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	if len(b) > limit {
		return string(b[:limit]) + "..."
	}
	return string(b)
}

func extractToolResult(v any) string {
	switch r := v.(type) {
	case nil:
		return ""
	case string:
		return truncateResult(r)
	case map[string]any:
		if content, ok := r["content"].([]any); ok {
			var parts []string
			for _, item := range content {
				if cm, ok := item.(map[string]any); ok {
					if text, ok := cm["text"].(string); ok && text != "" {
						parts = append(parts, text)
					}
				}
			}
			if len(parts) > 0 {
				return truncateResult(strings.Join(parts, "\n"))
			}
		}
		return truncateResult(compactJSON(r))
	default:
		return truncateResult(compactJSON(r))
	}
}

func truncateResult(s string) string {
	if len(s) > 4096 {
		return s[:4096] + "\n... (truncated)"
	}
	return s
}

func isTodoToolName(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "todowrite", "todo_write", "todos_write", "write_todos", "update_plan":
		return true
	default:
		return false
	}
}

func parseTodos(candidates ...any) []TodoItem {
	for _, c := range candidates {
		var list []any
		switch v := c.(type) {
		case []any:
			list = v
		case map[string]any:
			for _, k := range []string{"todos", "items", "plan", "steps"} {
				if arr, ok := v[k].([]any); ok {
					list = arr
					break
				}
			}
			if list == nil {
				if details, ok := v["details"].(map[string]any); ok {
					for _, k := range []string{"todos", "items", "plan", "steps"} {
						if arr, ok := details[k].([]any); ok {
							list = arr
							break
						}
					}
				}
			}
		}
		if list == nil {
			continue
		}
		out := make([]TodoItem, 0, len(list))
		for _, raw := range list {
			m, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			content := stringField(m, "content", "step", "title", "text", "label")
			if content == "" {
				continue
			}
			status := strings.ToLower(stringField(m, "status", "state"))
			switch status {
			case "in_progress", "in-progress", "active", "running":
				status = "in_progress"
			case "completed", "done", "finished":
				status = "completed"
			case "cancelled", "canceled":
				status = "cancelled"
			default:
				status = "pending"
			}
			out = append(out, TodoItem{
				ID:       stringField(m, "id"),
				Content:  content,
				Status:   status,
				Priority: stringField(m, "priority"),
			})
		}
		return out
	}
	return nil
}

// parseContextUsage accepts strictly the documented shape: an object with numeric
// "used" >= 0 and "window" > 0 both explicitly present.
func parseContextUsage(v any) *ContextUsage {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	used, hasUsed := intFieldPresent(m, "used")
	win, hasWin := intFieldPresent(m, "window")
	if !hasUsed || !hasWin || used < 0 || win <= 0 {
		return nil
	}
	return &ContextUsage{Used: used, Window: win}
}
