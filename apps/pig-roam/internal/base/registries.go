package base

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/link"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordhttp "github.com/Pi-in-Go/PiG/chord/nextnode/http"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins"
)

// DefaultWorkerIdleTimeout is the default idle timeout for session workers (apps/p4/src/server.ts:162).
const DefaultWorkerIdleTimeout = 5 * time.Minute

// MachineInfo identifies the OS user and hostname the server runs on (apps/p4/src/api/v1/server.ts:172).
type MachineInfo struct {
	User     string `json:"user"`
	Hostname string `json:"hostname"`
}

// WorkerLaunchConfig describes how a session's worker process starts (apps/p4/src/api/v1/server.ts:183).
type WorkerLaunchConfig struct {
	Entry    string
	ExecArgv []string
}

// FailedPlugin is one plugin's failure on one host (apps/p4/plugins/control/contract.ts:31).
type FailedPlugin struct {
	Plugin PluginPath `json:"plugin"`
	Lines  []string   `json:"lines"`
}

// AppliedHost is one host's outcome in an apply step (apps/p4/plugins/control/contract.ts:37).
type AppliedHost struct {
	Kind   string         `json:"kind"` // "reloaded" | "stopped" | "failed"
	Host   string         `json:"host"`
	Failed []FailedPlugin `json:"failed,omitempty"`
	Lines  []string       `json:"lines,omitempty"`
}

// ServerBase names one of p4's base code units (apps/p4/plugins/control/contract.ts:47).
type ServerBase string

const (
	BaseWeb    ServerBase = "web"
	BaseServer ServerBase = "server"
	BaseWorker ServerBase = "worker"
)

// BaseComparisonFailure records a single base whose scan failed.
type BaseComparisonFailure struct {
	Base  ServerBase `json:"base"`
	Error string     `json:"error"`
}

// BaseComparison records whether an apply compared every base (apps/p4/plugins/control/contract.ts:56).
type BaseComparison struct {
	Kind   string                  `json:"kind"` // "compared" | "not_compared"
	Failed []BaseComparisonFailure `json:"failed,omitempty"`
}

// ApplyStepRecord is one step in an ApplyRecord.
type ApplyStepRecord struct {
	Name  string        `json:"name"`
	Hosts []AppliedHost `json:"hosts"`
}

// ApplyStopped records the step that stopped an apply.
type ApplyStopped struct {
	Step  string   `json:"step"`
	Lines []string `json:"lines"`
}

// ApplyRecord is one settled apply persisted to server/last-apply.json (apps/p4/plugins/control/contract.ts:69).
type ApplyRecord struct {
	Seq           int               `json:"seq"`
	AppliedAt     EpochMs           `json:"appliedAt"`
	Steps         []ApplyStepRecord `json:"steps"`
	Stopped       *ApplyStopped     `json:"stopped"`
	RestartNeeded []string          `json:"restartNeeded"`
	Comparison    BaseComparison    `json:"comparison"`
}

// ApplyAnswer is the control plugin's answer to the `apply` server command (apps/p4/src/api/v1/server.ts:425).
type ApplyAnswer struct {
	ApplyRecord
	Lines []string `json:"lines"`
}

// RunningHost identifies a running host (apps/p4/plugins/control/contract.ts:85).
type RunningHost struct {
	Kind    string    `json:"kind"` // "server" | "web" | "session"
	Session SessionId `json:"session,omitempty"`
}

// HostFailures lists current failing plugins on a running host (apps/p4/plugins/control/contract.ts:99).
type HostFailures struct {
	Host   RunningHost    `json:"host"`
	Failed []FailedPlugin `json:"failed"`
}

// PluginRow describes one discovered plugin (apps/p4/plugins/control/contract.ts:105).
type PluginRow struct {
	Plugin PluginPath `json:"plugin"`
	Root   string     `json:"root"`
	Facets []string   `json:"facets"`
}

// ProblemRow describes one discovery problem (apps/p4/plugins/control/contract.ts:111).
type ProblemRow struct {
	Path  string `json:"path"`
	Root  string `json:"root"`
	Error string `json:"error"`
}

// DiscoveryRows is the last discovery snapshot (apps/p4/src/api/v1/server.ts:263).
type DiscoveryRows struct {
	Plugins  []PluginRow  `json:"plugins"`
	Problems []ProblemRow `json:"problems"`
}

// PluginMarks holds the plugin dirty/install/set/base marks (apps/p4/plugins/control/contract.ts:117).
type PluginMarks struct {
	Dirty   []PluginPath `json:"dirty"`
	Install []PluginPath `json:"install"`
	Set     bool         `json:"set"`
	Base    []string     `json:"base"`
}

// WorkerIncarnation is a monotonic counter taken on the server when a worker starts (apps/p4/src/api/v1/server.ts:275).
type WorkerIncarnation int64

// WorkerPluginsReport is what a runner reports for a session worker (apps/p4/src/api/v1/server.ts:282).
type WorkerPluginsReport struct {
	Kind        string // "ready" | "reloaded" | "runs" | "exited"
	Incarnation WorkerIncarnation
	Failed      []host.PluginFailure
}

// PluginsView is the base's live view of plugins on ServerRuntime (apps/p4/src/api/v1/server.ts:235).
type PluginsView struct {
	Marks       *FollowedValue[PluginMarks]
	Discovery   *FollowedValue[DiscoveryRows]
	Failures    *FollowedValue[[]HostFailures]
	LastApply   *FollowedValue[*ApplyRecord]
	RecordBases func()
}

// ApplyResult is the return value of ServerRuntime.Apply (apps/p4/src/api/v1/server.ts:256).
type ApplyResult struct {
	RestartNeeded []string
	Comparison    BaseComparison
	Record        ApplyRecord
}

// StartedWorker is returned by WorkerRunner.Start (apps/p4/src/api/v1/server.ts:298).
type StartedWorker struct {
	Link    link.Link
	Refused func()
}

// WorkerState is a session worker's state as reported by its runner (apps/p4/src/api/v1/server.ts:346).
type WorkerState struct {
	Status  string `json:"status"` // "starting" | "running" | "stopping" | "failed"
	PID     int    `json:"pid,omitempty"`
	Waiting string `json:"waiting,omitempty"` // "lock"
	Reason  string `json:"reason,omitempty"`
}

// WorkerReloadResult is returned by WorkerRunner.Reload (apps/p4/src/api/v1/server.ts:339).
type WorkerReloadResult struct {
	Hosts []AppliedHost
}

// WorkerRunner manages session worker processes (apps/p4/src/api/v1/server.ts:304).
type WorkerRunner interface {
	Start(address contracts.Address, ctx context.Context) (StartedWorker, error)
	Stop(session SessionId) error
	Retry(session SessionId)
	Remove(session SessionId, ctx context.Context) error
	Stored(ctx context.Context) ([]SessionId, error)
	State() map[SessionId]WorkerState
	PIDs() []int
	Reload(ctx context.Context) (WorkerReloadResult, error)
}

// WorkerRunnerWrap wraps a WorkerRunner (apps/p4/src/api/v1/server.ts:370).
type WorkerRunnerWrap func(inner WorkerRunner) WorkerRunner

// LinkOpenedHook runs when a /chord link is accepted (apps/p4/src/api/v1/server.ts:386).
type LinkOpenedHook func(request chordhttp.HttpRequest, closeLink func()) (dispose func())

// SignedOutPageScript is an inline head script run when localStorage p4.sign-in is null (apps/p4/src/api/v1/server.ts:398).
type SignedOutPageScript struct {
	Source string
}

// ServerCommand is a plugin command dispatched over server.sock (apps/p4/src/api/v1/server.ts:414).
type ServerCommand struct {
	Name string
	Run  func(ctx context.Context) (delta.JsonValue, error)
}

// ServerRuntime holds the server's process values served via p4.server-runtime (apps/p4/src/api/v1/server.ts:160).
type ServerRuntime struct {
	DataDir        string
	WorkRoot       string
	Machine        MachineInfo
	Host           host.Host
	Store          store.Store
	Sessions       host.RouteHandle
	Worker         WorkerLaunchConfig
	WorkerIdleMs   int64
	WorkerScripts  func(ctx context.Context) ([]plugins.PluginScript, error)
	Listening      func() *chordhttp.ListenAddress
	Apply          func(ctx context.Context) (ApplyResult, error)
	Plugins        PluginsView
	WorkerReported func(session SessionId, report WorkerPluginsReport)
	CurrentWorker  func(session SessionId) (string, bool)
	Runner         func(ctx context.Context) (WorkerRunner, error)
	Stop           func()
	CloseLinks     func(signIn SignInId)
}

// WorkerRuntime holds a session worker's process values served via p4.worker-runtime (apps/p4/src/api/v1/worker.ts:137).
type WorkerRuntime struct {
	Session SessionId
	Host    host.Host
	Store   store.Store
	Dir     string
	IdleMs  int64
	Close   func()
	End     func()
	AtEnd   func(step func(ctx context.Context) error) (unregister func())
	Ending  func() bool
}

// Web registry placeholder types for Go-side token registration (apps/p4/src/api/v1/web.ts:335-391).
type (
	PageRootComponent any
	ConnectionState   string
	ComponentEntry    struct {
		Name      string
		Component any
	}
)

// The 11 base Chord registries (exact upstream names and version 1).
var (
	// Server registries (6)
	ServerRuntimeRegistry        = mustRegistry[struct{}, *ServerRuntime]("p4.server-runtime", 1)
	WorkerRunnersRegistry        = mustRegistry[WorkerRunner, WorkerRunner]("p4.worker-runners", 1)
	WorkerRunnerWrapsRegistry    = mustRegistry[WorkerRunnerWrap, []WorkerRunnerWrap]("p4.worker-runner-wraps", 1)
	LinkOpenedRegistry           = mustRegistry[LinkOpenedHook, LinkOpenedHook]("p4.link-opened", 1)
	SignedOutPageScriptsRegistry = mustRegistry[SignedOutPageScript, string]("p4.signed-out-page-scripts", 1)
	ServerCommandsRegistry       = mustRegistry[ServerCommand, map[string]ServerCommand]("p4.server-commands", 1)

	// Web registries (3)
	PageRootRegistry       = mustRegistry[PageRootComponent, PageRootComponent]("p4.page-root", 1)
	PageConnectionRegistry = mustRegistry[ConnectionState, ConnectionState]("p4.page-connection", 1)
	ComponentsRegistry     = mustRegistry[[]ComponentEntry, map[string]registries.TableItem[ComponentEntry]]("p4.components", 1)

	// Worker registries (2)
	WorkerRuntimeRegistry = mustRegistry[struct{}, *WorkerRuntime]("p4.worker-runtime", 1)
	WorkerBusyRegistry    = mustRegistry[int, int]("p4.worker-busy", 1)
)

func mustRegistry[C, V any](name string, version int) registries.Registry[C, V] {
	r, err := registries.DefineRegistry[C, V](name, registries.DefineRegistryOptions{Version: version})
	if err != nil {
		panic(fmt.Sprintf("pig-roam base: define registry %q: %v", name, err))
	}
	return r
}

// EraseRegistry converts a typed registry token to registries.Registry[any, any] for host.Serve/Contribute/Registry.
func EraseRegistry[C, V any](r registries.Registry[C, V]) registries.Registry[any, any] {
	return registries.Registry[any, any](r)
}

// SignedOutHead composes SignedOutPageScripts into the inline head script body
// that runs only when localStorage.getItem("p4.sign-in") === null, escaping '<'
// as '\u003c' so the HTML parser never sees a tag inside the string literal
// (apps/p4/src/server.ts:698).
func SignedOutHead(scripts []SignedOutPageScript) string {
	texts := make([]string, len(scripts))
	for i, s := range scripts {
		var buf strings.Builder
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(s.Source)
		raw := strings.TrimSuffix(buf.String(), "\n")
		texts[i] = strings.ReplaceAll(raw, "<", `\u003c`)
	}
	storageLit, _ := json.Marshal(SignInStorage)
	attrLit, _ := json.Marshal(HeadSignedOut)
	return strings.Join([]string{
		fmt.Sprintf("if (localStorage.getItem(%s) === null) {", string(storageLit)),
		fmt.Sprintf(`document.documentElement.setAttribute(%s, "");`, string(attrLit)),
		"const nonce = document.currentScript.nonce;",
		fmt.Sprintf("for (const text of [%s]) {", strings.Join(texts, ", ")),
		`const script = document.createElement("script");`,
		"script.nonce = nonce;",
		"script.text = text;",
		"document.head.append(script);",
		"}",
		"}",
	}, "\n")
}

// ComposeWorkerRunner composes wraps over inner in plugin order (first innermost)
// (apps/p4/src/api/v1/server.ts:376).
func ComposeWorkerRunner(inner WorkerRunner, wraps []WorkerRunnerWrap) WorkerRunner {
	if inner == nil {
		return nil
	}
	cur := inner
	for _, wrap := range wraps {
		if wrap != nil {
			cur = wrap(cur)
		}
	}
	return cur
}

// ServerCoreFacet constructs the p4.server core Chord facet that serves the 6 server
// base registries with upstream conflict reporting and composition semantics
// (apps/p4/src/server.ts:583).
func ServerCoreFacet(rt *ServerRuntime, onLinkHookError func(plugin PluginPath, err any)) host.Facet {
	return host.DefineFacet(func(h host.FacetHost, _ host.FacetSelf) error {
		if err := h.Serve(
			EraseRegistry(ServerRuntimeRegistry),
			registries.RegistryProvider[struct{}, *ServerRuntime]{
				Compose: func(_ registries.RegistryTable[struct{}], _ registries.ComposeContext) (*ServerRuntime, error) {
					return rt, nil
				},
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}

		if err := h.Serve(
			EraseRegistry(WorkerRunnersRegistry),
			registries.RegistryProvider[WorkerRunner, WorkerRunner]{
				Compose: func(table registries.RegistryTable[WorkerRunner], ctx registries.ComposeContext) (WorkerRunner, error) {
					if len(table) == 0 {
						return nil, nil
					}
					first := table[0]
					for _, other := range table[1:] {
						ctx.Report(registries.RegistryConflict{
							Message: "a second runner is contributed: contribute a wrap (WorkerRunnerWraps) instead",
							Plugins: []string{first.Plugin, other.Plugin},
						})
					}
					return first.Value, nil
				},
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}

		if err := h.Serve(
			EraseRegistry(WorkerRunnerWrapsRegistry),
			registries.RegistryProvider[WorkerRunnerWrap, []WorkerRunnerWrap]{
				Compose: func(table registries.RegistryTable[WorkerRunnerWrap], _ registries.ComposeContext) ([]WorkerRunnerWrap, error) {
					out := make([]WorkerRunnerWrap, len(table))
					for i, item := range table {
						out[i] = item.Value
					}
					return out, nil
				},
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}

		if err := h.Serve(
			EraseRegistry(LinkOpenedRegistry),
			registries.RegistryProvider[LinkOpenedHook, LinkOpenedHook]{
				Compose: func(table registries.RegistryTable[LinkOpenedHook], _ registries.ComposeContext) (LinkOpenedHook, error) {
					snapshot := append(registries.RegistryTable[LinkOpenedHook](nil), table...)
					return func(request chordhttp.HttpRequest, closeLink func()) func() {
						return dispatchLinkOpened(snapshot, request, closeLink, onLinkHookError)
					}, nil
				},
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}

		if err := h.Serve(
			EraseRegistry(SignedOutPageScriptsRegistry),
			registries.RegistryProvider[SignedOutPageScript, string]{
				Compose: func(table registries.RegistryTable[SignedOutPageScript], _ registries.ComposeContext) (string, error) {
					scripts := make([]SignedOutPageScript, len(table))
					for i, item := range table {
						scripts[i] = item.Value
					}
					return SignedOutHead(scripts), nil
				},
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}

		if err := h.Serve(
			EraseRegistry(ServerCommandsRegistry),
			registries.RegistryProvider[ServerCommand, map[string]ServerCommand]{
				Compose: func(table registries.RegistryTable[ServerCommand], ctx registries.ComposeContext) (map[string]ServerCommand, error) {
					keyed := registries.KeyedEntries(table, func(cmd ServerCommand) []registries.RecordEntry[ServerCommand] {
						return []registries.RecordEntry[ServerCommand]{{Key: cmd.Name, Value: cmd}}
					}, ctx.Report)
					out := make(map[string]ServerCommand, keyed.Len())
					for k, item := range keyed.All() {
						out[k] = item.Value
					}
					return out, nil
				},
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}

		return nil
	})
}

type linkDisposer struct {
	plugin PluginPath
	end    func()
}

func dispatchLinkOpened(
	table registries.RegistryTable[LinkOpenedHook],
	request chordhttp.HttpRequest,
	closeLink func(),
	onError func(plugin PluginPath, err any),
) func() {
	var ends []linkDisposer
	for _, item := range table {
		plugin := PluginPath(item.Plugin)
		end := callIsolated(plugin, func() func() {
			if item.Value == nil {
				return nil
			}
			return item.Value(request, closeLink)
		}, onError)
		if end != nil {
			ends = append(ends, linkDisposer{plugin: plugin, end: end})
		}
	}
	if len(ends) == 0 {
		return nil
	}
	// Separate disposer closure so request is not retained for link lifetime (apps/p4/src/server.ts:633).
	return disposerOf(ends, onError)
}

func disposerOf(ends []linkDisposer, onError func(plugin PluginPath, err any)) func() {
	return func() {
		for _, d := range ends {
			callIsolated(d.plugin, func() func() {
				d.end()
				return nil
			}, onError)
		}
	}
}

func callIsolated(plugin PluginPath, fn func() func(), onError func(plugin PluginPath, err any)) (res func()) {
	defer func() {
		if r := recover(); r != nil {
			if onError != nil {
				onError(plugin, r)
			}
			res = nil
		}
	}()
	return fn()
}

// WorkerCoreFacet constructs the p4.worker core Chord facet serving WorkerRuntime and WorkerBusy
// (apps/p4/src/worker.ts).
func WorkerCoreFacet(rt *WorkerRuntime) host.Facet {
	return host.DefineFacet(func(h host.FacetHost, _ host.FacetSelf) error {
		if err := h.Serve(
			EraseRegistry(WorkerRuntimeRegistry),
			registries.RegistryProvider[struct{}, *WorkerRuntime]{
				Compose: func(_ registries.RegistryTable[struct{}], _ registries.ComposeContext) (*WorkerRuntime, error) {
					return rt, nil
				},
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		if err := h.Serve(
			EraseRegistry(WorkerBusyRegistry),
			registries.RegistryProvider[int, int]{
				Compose: func(table registries.RegistryTable[int], _ registries.ComposeContext) (int, error) {
					sum := 0
					for _, item := range table {
						sum += item.Value
					}
					return sum, nil
				},
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		return nil
	})
}

// SignedInFacet constructs the p4.signed-in core facet exposing GET /_p4/signed-in
// (apps/p4/src/server.ts:571). A request without a valid principal receives Chord's 401.
func SignedInFacet() host.Facet {
	return host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
		return self.Contribute(
			registries.Registry[any, any](chordhttp.Http),
			chordhttp.HttpContribution{
				Routes: []chordhttp.HttpRouteEntry{
					chordhttp.RouteFunc("GET "+SignedInPath, func(_ chordhttp.HttpRequest, _ host.Ctx) (chordhttp.HttpResponse, error) {
						return chordhttp.HttpResponse{Kind: chordhttp.KindJSON, Value: nil}, nil
					}),
				},
			},
		)
	})
}
