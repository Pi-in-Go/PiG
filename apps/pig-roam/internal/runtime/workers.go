package runtime

import (
	"context"
	"fmt"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/files"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness/environments"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness/tools"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/terminals"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	chordhost "github.com/Pi-in-Go/PiG/chord/next/host"
	chordapp "github.com/Pi-in-Go/PiG/chord/nextnode/app"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
	"github.com/Pi-in-Go/PiG/chord/nextnode/workers"
	"os"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	// WorkerEnvVar signals that this pig-roam process was spawned as a Chord worker.
	WorkerEnvVar = "PIG_ROAM_CHORD_WORKER"
	// WorkerAPIEnvVar passes the server's @pig-roam/app/v1 module path to spawned workers.
	WorkerAPIEnvVar = "PIG_ROAM_CHORD_API_MODULE"
	// WorkerWebAPIEnvVar passes the server's @pig-roam/app/v1/web module path to spawned workers.
	WorkerWebAPIEnvVar = "PIG_ROAM_CHORD_WEB_API_MODULE"
	// SessionHostFacet is the plugin part a session's worker loads.
	SessionHostFacet = "worker"
	// DefaultWorkerIdleTimeout is the idle shutdown duration for Chord session workers.
	DefaultWorkerIdleTimeout = 5 * time.Minute
)

// SessionHostKind is PiG Roam's per-session Chord worker host kind (`session`, param `session`).
var SessionHostKind = base.SessionHostKind

// WorkerStatus describes the runtime's Chord worker configuration and live worker count.
type WorkerStatus struct {
	Enabled       bool     `json:"enabled"`
	Kinds         []string `json:"kinds"`
	ActiveWorkers int      `json:"activeWorkers"`
	IdleMs        int64    `json:"idleMs"`
}

// SessionAccessChecker evaluates whether a principal may reach a session worker.
// When non-nil, it backs AppWorkerKind.Authorize alongside the Chord route admission
// (base.AdmitRoute / base.SessionAccess).
type SessionAccessChecker func(principal data.Principal, session base.SessionId) bool

func buildWorkerKinds(apiModulePath, webAPIModulePath string, checkAccess SessionAccessChecker) []chordapp.AppWorkerKind {
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		return nil
	}
	env := map[string]string{
		WorkerEnvVar:       "1",
		WorkerAPIEnvVar:    apiModulePath,
		WorkerWebAPIEnvVar: webAPIModulePath,
	}
	return []chordapp.AppWorkerKind{
		{
			Kind:     SessionHostKind,
			Entry:    exe,
			ExecArgv: []string{"_worker"},
			Env:      env,
			Facet:    SessionHostFacet,
			Start: func(address contracts.Address, _ context.Context) (delta.JsonValue, error) {
				sess, _ := address.Params.Value("session").(string)
				return delta.JsonObjectOf(
					"kind", address.Kind,
					"key", address.Key,
					"session", sess,
				), nil
			},
			Authorize: func(principal data.Principal, address contracts.Address) bool {
				parsed, ok := base.ParsePrincipal(principal)
				if !ok {
					return false
				}
				switch parsed.Kind {
				case "server":
					return true
				case "worker":
					// A worker never reaches another session's worker (apps/p4/src/server.ts:658).
					return false
				case "person":
					if checkAccess == nil {
						// Until a sessions plugin serves SessionAccess, no person reaches a worker.
						return false
					}
					sess, _ := address.Params.Value("session").(string)
					return checkAccess(principal, base.SessionId(sess))
				default:
					return false
				}
			},
			IdleMs: func() time.Duration { return DefaultWorkerIdleTimeout },
		},
	}
}

// BuildWorkerFacets returns the Go Chord worker host facets for a session worker:
// harness registries, Things harness-parts registries, environments worker facet,
// terminal tools, and the CodingTools harness part contribution.
func BuildWorkerFacets(rt *base.WorkerRuntime, bindings mentions.WorkerBindings, envsGetter func() map[base.KindName]environments.MachineEnvironment) []chordhost.HostFacet {
	if envsGetter == nil {
		envsGetter = func() map[base.KindName]environments.MachineEnvironment {
			return map[base.KindName]environments.MachineEnvironment{
				base.KindName(environments.ThisDevice.Name): environments.ThisDeviceWorkerEnv(),
			}
		}
	}
	return []chordhost.HostFacet{
		{Name: "p4.worker", Facet: base.WorkerCoreFacet(rt)},
		{Name: "p4.harness", Facet: harness.HarnessWorkerFacet()},
		{Name: "p4.things.harness", Facet: harness.ThingsHarnessRegistriesFacet()},
		{Name: "p4.environments.worker", Facet: environments.WorkerFacet(envsGetter)},
		{Name: mentions.PluginName, Facet: mentions.WorkerFacet(bindings)},
		{Name: files.PluginName, Facet: files.WorkerFacet()},
		{Name: terminals.PluginName, Facet: terminals.WorkerFacet()},
		{
			Name: "p4.tools.worker",
			Facet: chordhost.DefineFacet(func(_ chordhost.FacetHost, self chordhost.FacetSelf) error {
				return self.Contribute(
					base.EraseRegistry(harness.ThingHarnessPartsRegistry),
					[]harness.ThingHarness{tools.CodingPart(nil)},
				)
			}),
		},
		{
			Name: "p4.providers.worker",
			Facet: chordhost.DefineFacet(func(h chordhost.FacetHost, self chordhost.FacetSelf) error {
				return providers.ServeWorkerFacet(h, self)
			}),
		},
	}
}

// RunWorkerProcess runs the current process as a Chord worker host.
// It resolves the API module path from args (`--api-module PATH`) or PIG_ROAM_CHORD_API_MODULE,
// then hands off to chordapp.StartWorker.
func RunWorkerProcess(args []string) int {
	apiModulePath := strings.TrimSpace(os.Getenv(WorkerAPIEnvVar))
	webAPIModulePath := strings.TrimSpace(os.Getenv(WorkerWebAPIEnvVar))

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--api-module":
			if i+1 < len(args) {
				apiModulePath = args[i+1]
				i++
			}
		case "--web-api-module":
			if i+1 < len(args) {
				webAPIModulePath = args[i+1]
				i++
			}
		}
	}

	if apiModulePath == "" {
		tmpDir, err := os.MkdirTemp("", "pig-roam-worker-api-*")
		if err != nil {
			fmt.Fprintf(os.Stderr, "pig-roam worker: create api temp dir: %v\n", err)
			return 1
		}
		defer os.RemoveAll(tmpDir)
		apiModulePath = tmpDir + string(os.PathSeparator) + "v1.mjs"
		if err := os.WriteFile(apiModulePath, []byte(roamAPIv1MJS), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "pig-roam worker: write fallback api module: %v\n", err)
			return 1
		}
	}

	modules := plugins.HostPackages{
		"@pig-roam/app/v1": apiModulePath,
	}
	if webAPIModulePath != "" {
		modules["@pig-roam/app/v1/web"] = webAPIModulePath
	}

	chordapp.StartWorker(chordapp.WorkerOptions{
		API: chordapp.AppAPI{
			Name:     "@pig-roam/app",
			Versions: []string{"v1"},
			Modules:  modules,
		},
		Kinds: []chordapp.AppKindEntry{
			{Name: "server", Kind: chordapp.AppKind{Platform: model.PlatformNode}},
			{Name: "worker", Kind: chordapp.AppKind{Platform: model.PlatformNode}},
		},
		WorkerKinds: []*contracts.HostKind{SessionHostKind},
		OnError: func(err any) {
			if appErr, ok := err.(chordapp.AppError); ok {
				fmt.Fprintf(os.Stderr, "pig-roam worker error: %s\n", chordErrorText(appErr))
				return
			}
			fmt.Fprintf(os.Stderr, "pig-roam worker error: %s\n", chordErrorText(chordapp.AppError{Kind: chordapp.AppErrorHost, Error: err}))
		},
	})
	return 0
}

// A stop asks for the current child PIDs, including processes still starting or stopping. Failed records have no child.
func (r *Runtime) workerPIDs() []int {
	r.mu.Lock()
	local, app := r.localRunner, r.chordApp
	r.mu.Unlock()
	pids := []int{}
	if local != nil {
		if live := local.PIDs(); len(live) != 0 {
			pids = live
		}
	}
	if app != nil {
		for _, component := range app.Workers {
			visitWorkerStates(component, func(entry *delta.JsonObject) {
				if pid, ok := entry.Value("pid").(float64); ok && pid > 0 {
					pids = append(pids, int(pid))
				}
			})
		}
	}
	slices.Sort(pids)
	return slices.Compact(pids)
}

func visitWorkerStates(component *workers.Workers, visit func(*delta.JsonObject)) {
	if component == nil {
		return
	}
	state, _ := component.State().Value().(*delta.JsonObject)
	if state == nil {
		return
	}
	for _, key := range state.Keys() {
		if entry, ok := state.Value(key).(*delta.JsonObject); ok {
			visit(entry)
		}
	}
}

// WorkerStatus returns the runtime's Chord worker status snapshot.
func (r *Runtime) WorkerStatus() WorkerStatus {
	r.mu.Lock()
	chordApp := r.chordApp
	chordActive := r.chordActive
	r.mu.Unlock()

	status := WorkerStatus{
		Enabled:       false,
		Kinds:         []string{},
		ActiveWorkers: 0,
		IdleMs:        DefaultWorkerIdleTimeout.Milliseconds(),
	}
	if !chordActive || chordApp == nil || len(chordApp.Workers) == 0 {
		return status
	}

	status.Enabled = true
	for kindName, component := range chordApp.Workers {
		status.Kinds = append(status.Kinds, kindName)
		visitWorkerStates(component, func(entry *delta.JsonObject) {
			if entry.Value("status") == string(workers.WorkerRunning) {
				status.ActiveWorkers++
			}
		})
	}
	sort.Strings(status.Kinds)
	return status
}
