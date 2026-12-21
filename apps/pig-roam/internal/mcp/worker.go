package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/durable"
	pigmcp "github.com/Pi-in-Go/PiG/mcp"
)

// MachineProcessesRegistry is the worker registry `p4.environments.processes` v1
// providing MachineProcessStarter on session workers.
// Upstream: @earendil-works/p4/v1/worker/environments (`MachineProcesses`).
var MachineProcessesRegistry = mustDefineWorkerRegistry[MachineProcessStarter, MachineProcessStarter](
	"p4.environments.processes", 1,
)

func mustDefineWorkerRegistry[C, V any](name string, version int) registries.Registry[C, V] {
	r, err := registries.DefineRegistry[C, V](name, registries.DefineRegistryOptions{Version: version})
	if err != nil {
		panic(fmt.Sprintf("mcp: define worker registry %s: %v", name, err))
	}
	return r
}

// McpThingView is the worker-side view of a held McpServerKind thing with Use access.
type McpThingView interface {
	harness.ThingRef
	Status() harness.NativeWatchable[McpStatus]
	Tools() harness.NativeWatchable[[]McpTool]
	InputSchemas() harness.NativeWatchable[map[string]json.RawMessage]
	OutputSchemas() harness.NativeWatchable[map[string]json.RawMessage]
	Instructions() harness.NativeWatchable[string]
	NameWatch() harness.NativeWatchable[string]
	Call(ctx context.Context, tool string, args map[string]any) (any, error)
}

// WorkerPartResult is the rich output of building the McpServerKind harness part,
// preserving all per-server CodeModeTools and PendingToolNamespaces.
// Upstream: apps/p4/plugins/mcp/worker.ts:108.
type WorkerPartResult struct {
	Tools      []CodeModeTool
	Namespaces []PendingToolNamespace
	Again      func(refresh func()) (stop func())
	Ready      func(ctx context.Context) error
}

// ToHarnessPart converts WorkerPartResult into a harness.HarnessPart.
func (r WorkerPartResult) ToHarnessPart() harness.HarnessPart {
	tools := make([]harness.HarnessTool, len(r.Tools))
	for i, t := range r.Tools {
		tools[i] = t.HarnessTool
	}
	var ns *durable.ToolNamespace
	if len(r.Namespaces) == 1 {
		cp := r.Namespaces[0].ToolNamespace
		ns = &cp
	} else {
		seen := make(map[string]bool)
		var single *durable.ToolNamespace
		for _, t := range r.Tools {
			if !seen[t.Namespace.Name] {
				seen[t.Namespace.Name] = true
				if len(seen) == 1 {
					cp := t.Namespace.ToolNamespace
					single = &cp
				} else {
					single = nil
					break
				}
			}
		}
		ns = single
	}
	return harness.HarnessPart{
		Namespace: ns,
		Tools:     tools,
		Again:     r.Again,
		Ready:     r.Ready,
	}
}

type heldMcpServer struct {
	held harness.HeldThing
	view McpThingView
	part string
}

// BuildMcpPart builds the code-mode tools, pending namespaces, Again watcher, and
// Ready barrier for held McpServerKind things together with FileServers.
// Upstream: apps/p4/plugins/mcp/worker.ts:68-109.
func BuildMcpPart(things []harness.HeldThing, files *FileServers) WorkerPartResult {
	servers := heldServersOf(things)
	taken := make(map[string]bool, len(servers))
	for _, s := range servers {
		taken[s.part] = true
	}

	var fromFiles FileTools
	if files != nil {
		fromFiles = ComputeFileTools(files, taken)
	}

	entries := make([]ToolEntry, 0, len(fromFiles.Entries))
	for _, s := range servers {
		entries = append(entries, thingToolEntries(s)...)
	}
	entries = append(entries, fromFiles.Entries...)

	plainOf := func(e ToolEntry) string {
		return pigmcp.CreateMcpToolName(e.Part, e.Tool, nil)
	}
	seen := make(map[string]bool, len(entries))
	shared := make(map[string]bool)
	for _, e := range entries {
		plain := plainOf(e)
		if seen[plain] {
			shared[plain] = true
		} else {
			seen[plain] = true
		}
	}

	tools := make([]CodeModeTool, len(entries))
	for i, e := range entries {
		plain := plainOf(e)
		finalName := plain
		if shared[plain] {
			finalName = pigmcp.CreateMcpToolName(e.Part, e.Tool, func(string) bool { return true })
		}
		tools[i] = e.Make(finalName)
	}

	var nameWatches []harness.NativeWatchable[string]
	var schemaWatches []harness.NativeWatchable[string]
	var instrWatches []harness.NativeWatchable[string]
	var statusWatches []harness.NativeWatchable[McpStatus]
	for _, s := range servers {
		if nw := s.view.NameWatch(); nw != nil {
			nameWatches = append(nameWatches, nw)
		}
		if sw := s.view.InputSchemas(); sw != nil {
			schemaWatches = append(schemaWatches, schemaDigestWatchable{inner: sw})
		}
		if iw := s.view.Instructions(); iw != nil {
			instrWatches = append(instrWatches, iw)
		}
		if stw := s.view.Status(); stw != nil {
			statusWatches = append(statusWatches, stw)
		}
	}

	againNamed := harness.AgainWhen(nameWatches, func(v string) string { return v })
	againSchemas := harness.AgainWhen(schemaWatches, func(v string) string { return v })
	againInstr := harness.AgainWhen(instrWatches, func(v string) string { return v })
	againStatus := harness.AgainWhen(statusWatches, func(st McpStatus) bool { return FirstConnect(st) })

	again := func(refresh func()) func() {
		var once sync.Once
		fire := func() {
			once.Do(refresh)
		}
		stops := []func(){
			againNamed(fire),
			againSchemas(fire),
			againInstr(fire),
			againStatus(fire),
		}
		if files != nil {
			stops = append(stops, files.OnTools(fire))
		}
		return func() {
			for _, stop := range stops {
				if stop != nil {
					stop()
				}
			}
		}
	}

	var namespaces []PendingToolNamespace
	for _, s := range servers {
		namespaces = append(namespaces, pendingThingNamespace(s)...)
	}
	namespaces = append(namespaces, fromFiles.Pending...)

	readyFn := func(ctx context.Context) error {
		if files == nil {
			return nil
		}
		return files.Ready(ctx)
	}

	return WorkerPartResult{
		Tools:      tools,
		Namespaces: namespaces,
		Again:      again,
		Ready:      readyFn,
	}
}

// McpServerPart returns the ThingHarness for McpServerKind (`pi.mcp.server`).
// Upstream: apps/p4/plugins/mcp/worker.ts:68-109.
func McpServerPart(files *FileServers) harness.ThingHarness {
	return harness.ThingHarness{
		Kind: base.KindName(McpServerKind.Name),
		Info: McpServerKind.Info,
		Part: func(things []harness.HeldThing, _ harness.HarnessSession) harness.HarnessPart {
			return BuildMcpPart(things, files).ToHarnessPart()
		},
	}
}

// McpFilesPart returns the ThingHarness for McpFilesKind (`pi.mcp.files`),
// forwarding the nearest held thing's switches to files.
// Upstream: apps/p4/plugins/mcp/worker.ts:110-117.
func McpFilesPart(files *FileServers) harness.ThingHarness {
	return harness.ThingHarness{
		Kind: base.KindName(McpFilesKind.Name),
		Info: McpFilesKind.Info,
		Part: func(things []harness.HeldThing, _ harness.HarnessSession) harness.HarnessPart {
			if len(things) == 0 {
				files.Want(nil)
				return harness.HarnessPart{}
			}
			nearest := things[len(things)-1]
			fv, ok := nearest.Ref.(McpFilesView)
			if !ok || fv == nil || !nearest.Granted["read"] {
				files.Want(nil)
				return harness.HarnessPart{}
			}
			sw := fv.Switches().Value()
			files.Want(&sw)
			return harness.HarnessPart{
				Again: harness.AgainWhen([]harness.NativeWatchable[McpFilesSwitches]{fv.Switches()}, func(v McpFilesSwitches) McpFilesSwitches {
					return v
				}),
			}
		},
	}
}

// McpFilesView is the worker-side view of a held McpFilesKind thing.
type McpFilesView interface {
	harness.ThingRef
	Switches() harness.NativeWatchable[McpFilesSwitches]
}

// WorkerFacet serves McpFileStatus and contributes McpServerPart, McpFilesPart,
// and the FileServers location/starter followers on a session worker host.
// Upstream: apps/p4/plugins/mcp/worker.ts:64-166.
func WorkerFacet(files *FileServers, harnessAdapter func(harness.OpenHarness) FileServersHarness) host.Facet {
	if files == nil {
		files = NewFileServers()
	}
	return host.DefineFacet(func(h host.FacetHost, self host.FacetSelf) error {
		if err := self.Contribute(base.EraseRegistry(harness.ThingHarnessPartsRegistry), []harness.ThingHarness{
			McpServerPart(files),
			McpFilesPart(files),
		}); err != nil {
			return err
		}
		if err := ServeFileStatus(h, files); err != nil {
			return err
		}

		// File starter follower (optional MachineProcessesRegistry).
		_ = h.Serve(
			mustDefineLocalContract(PluginID("file-starter-host"), contracts.LocalDeclaration{Version: 1, Params: contracts.Params{}}),
			host.LocalFactory(func(_ *delta.JsonObject, s host.Self) (contracts.MembersImplementation, error) {
				starterReg := s.Registry(base.EraseRegistry(MachineProcessesRegistry))
				s.OnLive(func(ctx host.Ctx) *host.Handled {
					return host.AwaitingCtx(ctx, func() error {
						files.AttachStarter(func() MachineProcessStarter {
							st, _ := starterReg.Value().(MachineProcessStarter)
							return st
						})
						<-ctx.Done()
						files.AttachStarter(nil)
						return nil
					})
				})
				return contracts.MembersImplementation{}, nil
			}),
			host.ServeOptions{},
		)

		return h.Serve(
			mustDefineLocalContract(PluginID("file-servers-host"), contracts.LocalDeclaration{Version: 1, Params: contracts.Params{}}),
			host.LocalFactory(func(_ *delta.JsonObject, s host.Self) (contracts.MembersImplementation, error) {
				harnessesReg := s.Registry(base.EraseRegistry(harness.SessionHarnessRegistry))
				heldReg := s.Registry(base.EraseRegistry(harness.HeldThingsRegistry))
				s.OnLive(func(ctx host.Ctx) *host.Handled {
					return host.AwaitingCtx(ctx, func() error {
						attachOpen := func() {
							oh, _ := harnessesReg.Value().(harness.OpenHarness)
							if oh == nil {
								files.Attach(nil)
								files.Sync(map[harness.ConversationKey]harness.Location{})
								return
							}
							if harnessAdapter != nil {
								files.Attach(harnessAdapter(oh))
							}
						}
						if wh, err := harnessesReg.Watch(ctx); err == nil && wh != nil {
							chord.StartUnlessEnded(func() {
								wh.Start(func(_ context.Context, _ chord.NativeWatchCall[any]) error {
									attachOpen()
									return nil
								})
							})
							defer func() { _, _ = wh.Stop() }()
						}
						if hw, err := heldReg.Watch(ctx); err == nil && hw != nil {
							chord.StartUnlessEnded(func() {
								hw.Start(func(_ context.Context, _ chord.NativeWatchCall[any]) error {
									files.Refresh()
									return nil
								})
							})
							defer func() { _, _ = hw.Stop() }()
						}
						attachOpen()
						<-ctx.Done()
						files.Close()
						return nil
					})
				})
				return contracts.MembersImplementation{}, nil
			}),
			host.ServeOptions{},
		)
	})
}

func heldServersOf(things []harness.HeldThing) []heldMcpServer {
	type rawServer struct {
		held  harness.HeldThing
		view  McpThingView
		plain string
	}
	var using []rawServer
	nearest := make(map[string]base.ThingId)
	taken := make(map[string]bool)
	for _, h := range things {
		if !h.Granted["use"] {
			continue
		}
		view, ok := h.Ref.(McpThingView)
		if !ok || view == nil {
			continue
		}
		plain := NamePart(view.Name())
		using = append(using, rawServer{held: h, view: view, plain: plain})
		nearest[plain] = h.Thing
		taken[plain] = true
	}

	out := make([]heldMcpServer, len(using))
	for i, item := range using {
		part := item.plain
		if nearest[item.plain] != item.held.Thing {
			part = HashedPart(item.plain, string(item.held.Thing), taken)
		}
		out[i] = heldMcpServer{held: item.held, view: item.view, part: part}
	}
	return out
}

func pendingThingNamespace(s heldMcpServer) []PendingToolNamespace {
	tools := s.view.Tools().Value()
	status := s.view.Status().Value()
	if len(tools) > 0 || !FirstConnect(status) {
		return nil
	}
	instr := s.view.Instructions().Value()
	return []PendingToolNamespace{{
		ToolNamespace: NamespaceOf(s.part, s.view.Name(), "", instr),
		Pending:       true,
	}}
}

func thingToolEntries(s heldMcpServer) []ToolEntry {
	name := s.view.Name()
	instr := s.view.Instructions().Value()
	ns := PendingToolNamespace{
		ToolNamespace: NamespaceOf(s.part, name, "", instr),
	}
	schemas := s.view.InputSchemas().Value()
	tools := s.view.Tools().Value()
	out := make([]ToolEntry, 0, len(tools))
	for _, tool := range tools {
		schemaRaw, ok := schemas[tool.Name]
		if !ok || !IsJSONObject(schemaRaw) {
			continue
		}
		tCopy := tool
		schemaCopy := schemaRaw
		out = append(out, ToolEntry{
			Part: s.part,
			Tool: tCopy.Name,
			Make: func(finalName string) CodeModeTool {
				outSchemas := s.view.OutputSchemas().Value()
				desc, params, resSchema := ToolShape(name, tCopy, schemaCopy, outSchemas[tCopy.Name])
				reg := &durable.ToolRegistration{
					ToolSchema: ai.ToolSchema{
						Name:        finalName,
						Description: desc,
						Parameters:  params,
					},
					StructuredOutputSchema: resSchema,
					Execute: func(ctx context.Context, args any, _ durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
						stateW := s.view.State()
						if stateW != nil && stateW.Value().Kind == harness.RefStateLoading {
							if err := waitRefSettled(ctx, stateW); err != nil {
								return durable.ToolExecutionResult{}, err
							}
						}
						if stateW == nil || stateW.Value().Kind != harness.RefStateLive || !s.view.Granted()["use"] {
							return durable.ToolExecutionResult{}, forbiddenError(
								fmt.Sprintf(`mcp: the tools of MCP server "%s" are no longer given here`, name),
							)
						}
						curSchemas := s.view.InputSchemas().Value()
						if _, listed := curSchemas[tCopy.Name]; !listed {
							return durable.ToolExecutionResult{}, forbiddenError(
								fmt.Sprintf(`mcp: MCP server "%s" no longer lists the tool %s`, name, tCopy.Name),
							)
						}
						callArgs, _ := args.(map[string]any)
						called, err := s.view.Call(ctx, tCopy.Name, callArgs)
						if err != nil {
							return durable.ToolExecutionResult{}, err
						}
						return AnswerOf(name, tCopy.Name, called)
					},
				}
				return CodeModeTool{
					HarnessTool: harness.HarnessTool{
						ToolRegistration: reg,
						Direct:           false,
					},
					Thing:     s.held.Thing,
					Namespace: ns,
				}
			},
		})
	}
	return out
}

func waitRefSettled(ctx context.Context, stateW harness.NativeWatchable[harness.RefState]) error {
	if stateW.Value().Kind != harness.RefStateLoading {
		return nil
	}
	done := make(chan struct{})
	var once sync.Once
	h, err := stateW.Watch(ctx, func(st harness.RefState) {
		if st.Kind != harness.RefStateLoading {
			once.Do(func() { close(done) })
		}
	})
	if err != nil {
		return ctx.Err()
	}
	defer func() {
		if h != nil {
			h.Stop()
		}
	}()
	if stateW.Value().Kind != harness.RefStateLoading {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type schemaDigestWatchable struct {
	inner harness.NativeWatchable[map[string]json.RawMessage]
}

func (w schemaDigestWatchable) Value() string {
	m := w.inner.Value()
	if len(m) == 0 {
		return ""
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return string(raw)
}

func (w schemaDigestWatchable) Watch(ctx context.Context, onChange func(string)) (harness.WatchHandle, error) {
	return w.inner.Watch(ctx, func(_ map[string]json.RawMessage) {
		onChange(w.Value())
	})
}
