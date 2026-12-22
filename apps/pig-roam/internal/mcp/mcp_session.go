package mcp

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	pigmcp "github.com/Pi-in-Go/PiG/mcp"
)

// Backoff and check timings for MCP server connections.
// Upstream: apps/p4/plugins/mcp/mcp-session.ts:31-41.
const (
	FirstPauseMs  = 1_000 * time.Millisecond
	LastPauseMs   = 60_000 * time.Millisecond
	SteadyMs      = 60_000 * time.Millisecond
	CheckMs       = 10_000 * time.Millisecond
	ListenPauseMs = 5_000 * time.Millisecond
)

// ListedTool is a tool listed by an MCP server with its full input/output schemas.
// Upstream: apps/p4/plugins/mcp/mcp-session.ts:15.
type ListedTool struct {
	McpTool
	InputSchema  json.RawMessage `json:"inputSchema"`
	OutputSchema json.RawMessage `json:"outputSchema,omitempty"`
}

// Listing is one snapshot of a connected server's tools, instructions, and health check.
// Upstream: apps/p4/plugins/mcp/mcp-session.ts:21-25.
type Listing struct {
	Tools        []ListedTool
	Instructions string
	Check        func()
}

type sessionOutcome struct {
	ended  bool
	failed error
}

// FollowTools lists client's tools while connected and re-lists whenever the server
// emits `notifications/tools/list_changed` (or over a `subscriptions/listen` stream
// on the stateless protocol revision), invoking listed for each snapshot.
// Resolves nil when the server closes the connection or ctx ends; returns an error
// when listing or ping check fails.
// Upstream: apps/p4/plugins/mcp/mcp-session.ts:48-107.
func FollowTools(
	ctx context.Context,
	client *pigmcp.Client,
	statelessVersion string,
	listed func(Listing),
) error {
	if ctx == nil {
		ctx = context.Background()
	}

	var (
		mu       sync.Mutex
		changed  bool
		end      *sessionOutcome
		checking bool
		wake     = make(chan struct{}, 1)
	)
	signalWake := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	stop := func(out sessionOutcome) {
		mu.Lock()
		if end == nil {
			end = &out
		}
		mu.Unlock()
		signalWake()
	}
	check := func() {
		mu.Lock()
		if checking || end != nil {
			mu.Unlock()
			return
		}
		checking = true
		mu.Unlock()
		go func() {
			err := client.Ping(ctx, pigmcp.RequestOptions{TimeoutMs: int(CheckMs.Milliseconds())})
			if err != nil {
				stop(sessionOutcome{failed: err})
				return
			}
			mu.Lock()
			checking = false
			mu.Unlock()
		}()
	}
	ended := func() {
		stop(sessionOutcome{ended: true})
	}
	announce := func(_ json.RawMessage) {
		mu.Lock()
		changed = true
		mu.Unlock()
		signalWake()
	}

	offs := []func(){
		client.OnClose(ended),
		client.OnError(func(_ error) { check() }),
		client.OnNotification("notifications/tools/list_changed", announce),
	}
	defer func() {
		for _, off := range offs {
			off()
		}
	}()

	caps := client.ServerCapabilities()
	var toolsCap *pigmcp.ListChangedCapability
	if caps != nil {
		toolsCap = caps.Tools
	}

	subCtx, cancelSub := context.WithCancel(ctx)
	defer cancelSub()
	if client.ProtocolVersion() == statelessVersion && toolsCap != nil && toolsCap.ListChanged != nil && *toolsCap.ListChanged {
		go subscribeToolsChanged(subCtx, client, func() { announce(nil) })
	}

	instructions := ""
	if ptr := client.Instructions(); ptr != nil {
		instructions = trimWhitespace(*ptr)
	}

	for {
		mu.Lock()
		changed = false
		curEnd := end
		mu.Unlock()
		if curEnd != nil || ctx.Err() != nil {
			break
		}

		var tools []pigmcp.Tool
		if toolsCap != nil {
			var err error
			tools, err = client.ListTools(ctx, pigmcp.RequestOptions{})
			if err != nil {
				return err
			}
		}

		out := make([]ListedTool, len(tools))
		for i, tool := range tools {
			out[i] = listedToolOf(tool)
		}
		listed(Listing{
			Tools:        out,
			Instructions: instructions,
			Check:        check,
		})

		for {
			mu.Lock()
			isChanged := changed
			curEnd = end
			mu.Unlock()
			if isChanged || curEnd != nil {
				break
			}
			select {
			case <-wake:
			case <-ctx.Done():
				ended()
			}
		}
		mu.Lock()
		curEnd = end
		mu.Unlock()
		if curEnd != nil {
			break
		}
	}

	mu.Lock()
	finalEnd := end
	mu.Unlock()
	if finalEnd != nil && finalEnd.failed != nil {
		return finalEnd.failed
	}
	return nil
}

// PauseAfter sleeps for the backoff duration after an attempt that lasted `lasted`,
// returning the next pause duration (or FirstPauseMs when ctx cancels early).
// Upstream: apps/p4/plugins/mcp/mcp-session.ts:114-122.
func PauseAfter(ctx context.Context, lasted, pause time.Duration) time.Duration {
	if pause <= 0 {
		pause = FirstPauseMs
	}
	wait := pause
	if lasted >= SteadyMs {
		wait = FirstPauseMs
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C:
		next := wait * 2
		if next > LastPauseMs {
			next = LastPauseMs
		}
		return next
	case <-ctx.Done():
		return FirstPauseMs
	}
}

func subscribeToolsChanged(ctx context.Context, client *pigmcp.Client, changed func()) {
	yes := true
	for opened := 0; ctx.Err() == nil; opened++ {
		sub, err := client.Listen(ctx, pigmcp.SubscriptionFilter{ToolsListChanged: &yes})
		if err == nil {
			if sub.Notifications.ToolsListChanged == nil || !*sub.Notifications.ToolsListChanged {
				sub.Close()
				return
			}
			if opened > 0 {
				changed()
			}
			_ = sub.Wait()
		}
		timer := time.NewTimer(ListenPauseMs)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return
		}
	}
}

func listedToolOf(tool pigmcp.Tool) ListedTool {
	return ListedTool{
		McpTool: McpTool{
			Name:        tool.Name,
			Title:       tool.Title,
			Description: tool.Description,
		},
		InputSchema:  tool.InputSchema,
		OutputSchema: tool.OutputSchema,
	}
}

func trimWhitespace(s string) string {
	// Trim leading/trailing spaces/newlines consistently with JS String.prototype.trim.
	start := 0
	for start < len(s) && isJSSpaceByte(s[start]) {
		start++
	}
	end := len(s)
	for end > start && isJSSpaceByte(s[end-1]) {
		end--
	}
	if start == 0 && end == len(s) {
		return s
	}
	return s[start:end]
}

func isJSSpaceByte(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f'
}
