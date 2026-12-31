package listencounter

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	sdk "github.com/Pi-in-Go/PiG/extensions/sdk"
)

// moduleCalls is package-level state: one per Go process, so it counts calls across every session that shares the process.
var moduleCalls atomic.Int64

// moduleLoads is package-level state: one per Go process, so the load number an instance sees counts every generation loaded in that process. pig additive (D232, D671).
var moduleLoads atomic.Int64

// Extension is the Go twin of listen-counter.mjs: every tool answers what the Node one answers. Tool names carry the extension name so both register in one session. pig additive (D232).
func Extension() *sdk.Extension {
	const name = "go"
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	instance := hex.EncodeToString(buf)
	load := moduleLoads.Add(1)
	var calls atomic.Int64
	var mu sync.Mutex
	var heard []string
	text := func(value string) map[string]any { return map[string]any{"content": value} }

	ext := sdk.New("listen-counter-" + name)
	// A child session's extension process records its pid and the process's load number when its session starts, for the --listen child-cell tests. pig additive (D232, D671).
	ext.OnEvent(sdk.EventSessionStart, func(ctx sdk.Context, _ map[string]any) (any, error) {
		if depth, _ := ctx.ChildSessionDepth(); depth <= 0 {
			return nil, nil
		}
		base := os.Getenv("LISTEN_FIXTURE_LOG")
		if base == "" {
			fmt.Fprintln(os.Stderr, "listen-counter-go: LISTEN_FIXTURE_LOG is unset in a child session cell")
			return nil, nil
		}
		path := base + ".child-cells"
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			fmt.Fprintf(os.Stderr, "listen-counter-go: open %s: %v\n", path, err)
			return nil, nil
		}
		defer f.Close()
		if _, err := fmt.Fprintf(f, "%d:%d\n", os.Getpid(), load); err != nil {
			fmt.Fprintf(os.Stderr, "listen-counter-go: write %s: %v\n", path, err)
		}
		return nil, nil
	})
	_, _ = ext.Events().On("listen-counter", func(_ sdk.Context, data any) error {
		from, _ := data.(map[string]any)["from"].(string)
		mu.Lock()
		heard = append(heard, from)
		mu.Unlock()
		return nil
	})
	ext.Tool(name+"_counter", "this instance's call count", sdk.Schema{"type": "object"}, func(sdk.Context, map[string]any) (any, error) {
		return text(fmt.Sprint(calls.Add(1))), nil
	})
	ext.Tool(name+"_module_counter", "the call count kept in package-level state", sdk.Schema{"type": "object"}, func(sdk.Context, map[string]any) (any, error) {
		return text(fmt.Sprint(moduleCalls.Add(1))), nil
	})
	ext.Tool(name+"_ping", "emit on the event bus", sdk.Schema{"type": "object"}, func(ctx sdk.Context, _ map[string]any) (any, error) {
		if err := ctx.Events().Emit("listen-counter", map[string]any{"from": name}); err != nil {
			return nil, err
		}
		return text("pinged"), nil
	})
	ext.Tool(name+"_received", "what this instance heard", sdk.Schema{"type": "object"}, func(sdk.Context, map[string]any) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		return text("received=" + strings.Join(heard, ",")), nil
	})
	ext.Tool(name+"_slow", "wait until the host cancels the call", sdk.Schema{"type": "object"}, func(ctx sdk.Context, _ map[string]any) (any, error) {
		<-ctx.Done()
		return text("cancelled"), nil
	})
	ext.Tool(name+"_child", "create a child session that loads this extension", sdk.Schema{"type": "object"}, func(ctx sdk.Context, _ map[string]any) (any, error) {
		session, err := ctx.CreateAgentSession(sdk.CreateAgentSessionOptions{
			Model:     map[string]any{"provider": "test-faux", "id": "faux-1"},
			InMemory:  true,
			Settings:  map[string]any{"compaction": map[string]any{"enabled": false}},
			Resources: sdk.ResourceOptions{NoSkills: true, NoPromptTemplates: true, NoThemes: true, NoContextFiles: true},
		})
		if err != nil {
			return nil, err
		}
		defer session.Dispose()
		if err := session.BindExtensions(); err != nil {
			return nil, err
		}
		return text("created"), nil
	})
	ext.OnSessionShutdown(func(sdk.Context, map[string]any) (any, error) {
		f, err := os.OpenFile(os.Getenv("LISTEN_FIXTURE_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		_, err = fmt.Fprintf(f, "%s:%s\n", name, instance)
		return nil, err
	})
	return ext
}
