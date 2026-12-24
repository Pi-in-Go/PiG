package fleet

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// DefaultMaxSessionMessages is the default cap on messages returned by ReadSessionMessages.
const DefaultMaxSessionMessages = 200

const (
	maxSessionScanLineBytes = 4 * 1024 * 1024
	maxToolFieldLen         = 4000
	// A call's arguments and an edit's changes are read as JSON and as a diff, so a cut would lose them whole.
	maxToolReadLen = 512 << 10
)

// ErrPathOutsideSessionRoots is returned when a requested session path is not inside
// any of the known user session directories.
var ErrPathOutsideSessionRoots = errors.New("session path is outside allowed session roots")

// SessionTokens holds token usage recorded on a session transcript message.
type SessionTokens struct {
	Input      int `json:"input,omitempty"`
	Output     int `json:"output,omitempty"`
	CacheRead  int `json:"cacheRead,omitempty"`
	CacheWrite int `json:"cacheWrite,omitempty"`
	// Cost is the price of each kind of token in dollars; Total is what was billed.
	Cost *SessionCost `json:"cost,omitempty"`
}

// SessionCost is what a transcript message's request cost.
type SessionCost struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
	Total      float64 `json:"total"`
}

// SessionTool describes a tool invocation and its optional result inside a SessionMessage.
type SessionTool struct {
	ID             string         `json:"id,omitempty"`
	Name           string         `json:"name"`
	Args           string         `json:"args,omitempty"`
	Result         string         `json:"result,omitempty"`
	Status         string         `json:"status"` // done, error, pending
	Metadata       map[string]any `json:"metadata,omitempty"`
	ChildSessionID string         `json:"childSessionId,omitempty"`
	// Details is what the tool tells the page beside its result.
	Details *SessionToolDetails `json:"details,omitempty"`
}

// SessionToolDetails holds what an edit changed in its file: the lines with their numbers, a sign before each.
type SessionToolDetails struct {
	Diff string `json:"diff"`
}

// SessionMessage is a normalized message extracted from a PiG, Codex, DSH, or generic JSONL session.
type SessionMessage struct {
	ID        string         `json:"id"`
	Kind      string         `json:"kind,omitempty"` // user, assistant, shell, notice, compaction, error, retry
	Role      string         `json:"role"`           // user, assistant, system
	Text      string         `json:"text"`
	Thinking  string         `json:"thinking,omitempty"`
	Tools     []SessionTool  `json:"tools,omitempty"`
	Tokens    *SessionTokens `json:"tokens,omitempty"`
	Cost      *float64       `json:"cost,omitempty"`
	Timestamp string         `json:"timestamp,omitempty"`
}

// SessionRoots returns the allowed session root directories for a given home directory.
// If homeDir is empty, os.UserHomeDir() is used.
func SessionRoots(homeDir string) ([]string, error) {
	home := strings.TrimSpace(homeDir)
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil || home == "" {
			return nil, errors.New("unable to determine user home directory")
		}
	}
	absHome, err := filepath.Abs(home)
	if err != nil {
		return nil, err
	}
	if resolved, err := filepath.EvalSymlinks(absHome); err == nil {
		absHome = resolved
	}
	return []string{
		filepath.Join(absHome, ".pig", "agent", "sessions"),
		filepath.Join(absHome, ".codex", "sessions"),
		filepath.Join(absHome, ".dsh", "sessions"),
		filepath.Join(absHome, ".codewhale", "sessions"),
		filepath.Join(absHome, ".local", "share", "opencode"),
	}, nil
}

// ValidateSessionPath checks that path is contained inside one of the known session roots
// for the user's home directory, preventing traversal and symlink escapes.
func ValidateSessionPath(path string, homeDir string) (string, error) {
	raw := strings.TrimSpace(path)
	if raw == "" {
		return "", ErrPathOutsideSessionRoots
	}
	roots, err := SessionRoots(homeDir)
	if err != nil {
		return "", ErrPathOutsideSessionRoots
	}

	absPath, err := filepath.Abs(raw)
	if err != nil {
		return "", ErrPathOutsideSessionRoots
	}
	cleanPath := filepath.Clean(absPath)

	// First check lexical containment against roots (and their resolved forms) before stat,
	// and also resolve symlinks if the file exists so symlink escapes are blocked.
	resolvedPath := cleanPath
	if r, rerr := filepath.EvalSymlinks(cleanPath); rerr == nil {
		resolvedPath = r
	} else if !os.IsNotExist(rerr) {
		// Try resolving parent dir for non-existent leaf or permission error.
		if pr, perr := filepath.EvalSymlinks(filepath.Dir(cleanPath)); perr == nil {
			resolvedPath = filepath.Join(pr, filepath.Base(cleanPath))
		}
	}

	for _, root := range roots {
		cleanRoot := filepath.Clean(root)
		resolvedRoot := cleanRoot
		if r, rerr := filepath.EvalSymlinks(cleanRoot); rerr == nil {
			resolvedRoot = r
		}
		if isPathWithinRoot(resolvedPath, resolvedRoot) {
			return resolvedPath, nil
		}
	}
	return "", ErrPathOutsideSessionRoots
}

func isPathWithinRoot(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

// ReadSessionMessages reads and normalizes messages from a session file inside the current user's
// known session roots. At most maxMessages most-recent messages are returned (default 200).
func ReadSessionMessages(path string, maxMessages int) ([]SessionMessage, error) {
	return ReadSessionMessagesInHome(path, "", maxMessages)
}

// ReadSessionMessagesInHome is like ReadSessionMessages but validates paths against the given homeDir.
func ReadSessionMessagesInHome(path string, homeDir string, maxMessages int) ([]SessionMessage, error) {
	if maxMessages <= 0 {
		maxMessages = DefaultMaxSessionMessages
	}

	safePath, err := ValidateSessionPath(path, homeDir)
	if err != nil {
		return nil, err
	}

	f, err := os.Open(safePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("session path is a directory")
	}

	// For very large session logs (e.g. 100+ MiB), seek to the last 8 MiB and skip the
	// first partial line so loading the recent conversation stays fast (<50ms).
	const maxTailBytes = 8 * 1024 * 1024
	var reader io.Reader = f
	if info.Size() > maxTailBytes {
		if _, serr := f.Seek(info.Size()-maxTailBytes, io.SeekStart); serr == nil {
			br := bufio.NewReaderSize(f, 64*1024)
			_, _ = br.ReadBytes('\n') // discard partial leading line
			reader = br
		}
	}

	return parseSessionReader(reader, maxMessages)
}

func parseSessionReader(r io.Reader, maxMessages int) ([]SessionMessage, error) {
	br := bufio.NewReaderSize(r, 64*1024)

	var messages []SessionMessage
	// Map toolCallId -> (message index, tool index) so subsequent toolResult entries attach cleanly.
	type toolRef struct {
		msgIdx  int
		toolIdx int
	}
	toolIndex := make(map[string]toolRef)
	seq := 0

	nextID := func(id string) string {
		seq++
		if id != "" {
			return id
		}
		return fmt.Sprintf("msg-%d", seq)
	}

	for {
		rawLine, err := br.ReadBytes('\n')
		if len(rawLine) == 0 && err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, err
		}
		// Skip pathologically huge single lines (>maxSessionScanLineBytes) rather than aborting.
		if len(rawLine) > maxSessionScanLineBytes {
			if errors.Is(err, io.EOF) {
				break
			}
			continue
		}
		line := strings.TrimSpace(string(rawLine))
		if line == "" || line[0] != '{' {
			if errors.Is(err, io.EOF) {
				break
			}
			continue
		}
		var env struct {
			Type      string          `json:"type"`
			ID        string          `json:"id"`
			Timestamp string          `json:"timestamp"`
			Message   json.RawMessage `json:"message"`
			Payload   json.RawMessage `json:"payload"`
			Data      json.RawMessage `json:"data"`
			Role      string          `json:"role"`
			Content   any             `json:"content"`
		}
		if err := json.Unmarshal([]byte(line), &env); err != nil {
			continue
		}

		switch env.Type {
		case "message":
			// PiG v3 format
			if len(env.Message) == 0 {
				continue
			}
			var pm struct {
				Role       string          `json:"role"`
				Content    json.RawMessage `json:"content"`
				ToolCallID string          `json:"toolCallId"`
				ToolName   string          `json:"toolName"`
				IsError    bool            `json:"isError"`
				Details    json.RawMessage `json:"details"`
				Usage      struct {
					Input      int         `json:"input"`
					Output     int         `json:"output"`
					CacheRead  int         `json:"cacheRead"`
					CacheWrite int         `json:"cacheWrite"`
					Cost       SessionCost `json:"cost"`
				} `json:"usage"`
			}
			if err := json.Unmarshal(env.Message, &pm); err != nil {
				continue
			}

			switch pm.Role {
			case "toolResult":
				resText := truncateField(extractContentText(pm.Content), maxToolFieldLen)
				status := "done"
				if pm.IsError {
					status = "error"
				}
				if pm.ToolCallID != "" {
					if ref, ok := toolIndex[pm.ToolCallID]; ok && ref.msgIdx < len(messages) && ref.toolIdx < len(messages[ref.msgIdx].Tools) {
						tool := &messages[ref.msgIdx].Tools[ref.toolIdx]
						tool.Result, tool.Status = resText, status
						var details SessionToolDetails
						if !pm.IsError && json.Unmarshal(pm.Details, &details) == nil && details.Diff != "" && len(details.Diff) <= maxToolReadLen {
							tool.Details = &details
						}
						continue
					}
				}
				// Fallback: attach to the last assistant message's matching pending tool by name.
				if attached := attachFallbackToolResult(messages, pm.ToolName, resText, status); attached {
					continue
				}
			case "user", "assistant":
				text, thinking, tools := parsePiGContent(pm.Content)
				if text == "" && thinking == "" && len(tools) == 0 {
					continue
				}
				var toks *SessionTokens
				if pm.Usage.Input > 0 || pm.Usage.Output > 0 || pm.Usage.CacheRead > 0 || pm.Usage.CacheWrite > 0 {
					toks = &SessionTokens{
						Input:      pm.Usage.Input,
						Output:     pm.Usage.Output,
						CacheRead:  pm.Usage.CacheRead,
						CacheWrite: pm.Usage.CacheWrite,
					}
				}
				var costPtr *float64
				if cost := pm.Usage.Cost; cost.Total > 0 {
					costPtr = &cost.Total
					if toks != nil {
						toks.Cost = &cost
					}
				}
				msg := SessionMessage{
					ID:        nextID(env.ID),
					Kind:      pm.Role,
					Role:      pm.Role,
					Text:      text,
					Thinking:  thinking,
					Tools:     tools,
					Tokens:    toks,
					Cost:      costPtr,
					Timestamp: env.Timestamp,
				}
				msgIdx := len(messages)
				messages = append(messages, msg)
				for ti, t := range tools {
					if t.ID != "" {
						toolIndex[t.ID] = toolRef{msgIdx: msgIdx, toolIdx: ti}
					}
				}
			case "system":
				// Skip verbose PiG internal system prompts that aren't user-visible conversation.
				continue
			}

		case "compaction":
			var comp struct {
				Summary string `json:"summary"`
			}
			_ = json.Unmarshal([]byte(line), &comp)
			messages = append(messages, SessionMessage{
				ID:        nextID(env.ID),
				Kind:      "compaction",
				Role:      "system",
				Text:      comp.Summary,
				Timestamp: env.Timestamp,
			})

		case "response_item":
			// Codex rollout format
			if len(env.Payload) == 0 {
				continue
			}
			var payload struct {
				Type      string          `json:"type"`
				ID        string          `json:"id"`
				Role      string          `json:"role"`
				Content   json.RawMessage `json:"content"`
				Name      string          `json:"name"`
				CallID    string          `json:"call_id"`
				Arguments string          `json:"arguments"`
				Output    string          `json:"output"`
			}
			if err := json.Unmarshal(env.Payload, &payload); err != nil {
				continue
			}
			switch payload.Type {
			case "message":
				role := payload.Role
				if role != "user" && role != "assistant" {
					continue
				}
				text := extractContentText(payload.Content)
				if text == "" {
					continue
				}
				id := payload.ID
				if id == "" {
					id = env.ID
				}
				messages = append(messages, SessionMessage{
					ID:        nextID(id),
					Role:      role,
					Text:      text,
					Timestamp: env.Timestamp,
				})
			case "function_call":
				if payload.Name == "" {
					continue
				}
				tool := SessionTool{
					ID:     payload.CallID,
					Name:   payload.Name,
					Args:   truncateField(payload.Arguments, maxToolFieldLen),
					Status: "pending",
				}
				// Attach to last assistant message if present, else create one.
				if len(messages) > 0 && messages[len(messages)-1].Role == "assistant" {
					msgIdx := len(messages) - 1
					messages[msgIdx].Tools = append(messages[msgIdx].Tools, tool)
					if tool.ID != "" {
						toolIndex[tool.ID] = toolRef{msgIdx: msgIdx, toolIdx: len(messages[msgIdx].Tools) - 1}
					}
				} else {
					msgIdx := len(messages)
					messages = append(messages, SessionMessage{
						ID:        nextID(payload.ID),
						Role:      "assistant",
						Tools:     []SessionTool{tool},
						Timestamp: env.Timestamp,
					})
					if tool.ID != "" {
						toolIndex[tool.ID] = toolRef{msgIdx: msgIdx, toolIdx: 0}
					}
				}
			case "function_call_output":
				if payload.CallID != "" {
					if ref, ok := toolIndex[payload.CallID]; ok && ref.msgIdx < len(messages) && ref.toolIdx < len(messages[ref.msgIdx].Tools) {
						messages[ref.msgIdx].Tools[ref.toolIdx].Result = truncateField(payload.Output, maxToolFieldLen)
						messages[ref.msgIdx].Tools[ref.toolIdx].Status = "done"
					}
				}
			}

		case "user/message", "assistant/message":
			// DSH v4 format
			role := "user"
			if env.Type == "assistant/message" {
				role = "assistant"
			}
			text, thinking, tools := parseDSHData(env.Data)
			if text == "" && thinking == "" && len(tools) == 0 {
				continue
			}
			msg := SessionMessage{
				ID:        nextID(env.ID),
				Role:      role,
				Text:      text,
				Thinking:  thinking,
				Tools:     tools,
				Timestamp: env.Timestamp,
			}
			msgIdx := len(messages)
			messages = append(messages, msg)
			for ti, t := range tools {
				if t.ID != "" {
					toolIndex[t.ID] = toolRef{msgIdx: msgIdx, toolIdx: ti}
				}
			}

		default:
			// Generic JSONL fallback: top-level role + content
			if (env.Role == "user" || env.Role == "assistant") && env.Content != nil {
				text := extractTextContent(env.Content)
				if text != "" {
					messages = append(messages, SessionMessage{
						ID:        nextID(env.ID),
						Role:      env.Role,
						Text:      text,
						Timestamp: env.Timestamp,
					})
				}
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
	}
	if len(messages) > maxMessages {
		messages = messages[len(messages)-maxMessages:]
	}
	if messages == nil {
		messages = []SessionMessage{}
	}
	return messages, nil
}

func attachFallbackToolResult(messages []SessionMessage, toolName, resText, status string) bool {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role != "assistant" {
			continue
		}
		for j := len(messages[i].Tools) - 1; j >= 0; j-- {
			t := &messages[i].Tools[j]
			if t.Status == "pending" && (toolName == "" || t.Name == toolName) {
				t.Result = resText
				t.Status = status
				return true
			}
		}
		break
	}
	return false
}

func parsePiGContent(raw json.RawMessage) (text string, thinking string, tools []SessionTool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return "", "", nil
	}
	if trimmed[0] == '"' {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return strings.TrimSpace(s), "", nil
		}
		return "", "", nil
	}
	if trimmed[0] != '[' {
		return "", "", nil
	}

	var blocks []struct {
		Type      string          `json:"type"`
		Text      string          `json:"text"`
		Thinking  string          `json:"thinking"`
		ID        string          `json:"id"`
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
		Input     json.RawMessage `json:"input"`
	}
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return "", "", nil
	}

	var textParts []string
	var thinkParts []string
	for _, b := range blocks {
		switch b.Type {
		case "text", "input_text", "output_text":
			if t := strings.TrimSpace(b.Text); t != "" {
				textParts = append(textParts, t)
			}
		case "thinking", "reasoning":
			val := b.Thinking
			if val == "" {
				val = b.Text
			}
			if t := strings.TrimSpace(val); t != "" {
				thinkParts = append(thinkParts, t)
			}
		case "toolCall", "tool_use":
			argsRaw := b.Arguments
			if len(argsRaw) == 0 {
				argsRaw = b.Input
			}
			args := formatArgs(argsRaw)
			tools = append(tools, SessionTool{
				ID:     b.ID,
				Name:   b.Name,
				Args:   truncateField(args, maxToolReadLen),
				Status: "pending",
			})
		}
	}
	return strings.Join(textParts, "\n"), strings.Join(thinkParts, "\n"), tools
}

func parseDSHData(raw json.RawMessage) (text string, thinking string, tools []SessionTool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return "", "", nil
	}
	if trimmed[0] == '"' {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return strings.TrimSpace(s), "", nil
		}
		return "", "", nil
	}
	var obj struct {
		Text     string          `json:"text"`
		Content  json.RawMessage `json:"content"`
		Thinking string          `json:"thinking"`
		Message  json.RawMessage `json:"message"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return "", "", nil
	}
	if len(obj.Content) > 0 {
		text, thinking, tools = parsePiGContent(obj.Content)
	}
	if text == "" && obj.Text != "" {
		text = strings.TrimSpace(obj.Text)
	}
	if thinking == "" && obj.Thinking != "" {
		thinking = strings.TrimSpace(obj.Thinking)
	}
	if text == "" && len(obj.Message) > 0 {
		t2, th2, tl2 := parsePiGContent(obj.Message)
		if t2 != "" {
			text = t2
		}
		if thinking == "" && th2 != "" {
			thinking = th2
		}
		if len(tools) == 0 && len(tl2) > 0 {
			tools = tl2
		}
	}
	return text, thinking, tools
}

func extractContentText(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	if trimmed[0] == '"' {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return strings.TrimSpace(s)
		}
		return ""
	}
	if trimmed[0] != '[' {
		return ""
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "" || b.Type == "text" || b.Type == "input_text" || b.Type == "output_text" {
			if t := strings.TrimSpace(b.Text); t != "" {
				parts = append(parts, t)
			}
		}
	}
	return strings.Join(parts, "\n")
}

func formatArgs(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" || s == "{}" {
		return ""
	}
	if s[0] == '"' {
		var unquoted string
		if json.Unmarshal(raw, &unquoted) == nil {
			return unquoted
		}
	}
	return s
}

func truncateField(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
