package sessions

import (
	"context"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// ServerOptions configures the sessions plugin's server facet and World registrations.
type ServerOptions struct {
	// World is the Things World on the server.
	World *things.World
	// WorkRoot overrides ServerRuntime.WorkRoot for session own folders (optional).
	WorkRoot func() string
	// CurrentWorker overrides ServerRuntime.CurrentWorker (optional).
	CurrentWorker func(session SessionID) (string, bool)
	// Runner overrides ServerRuntime.Runner (optional).
	Runner func(ctx context.Context) (base.WorkerRunner, error)
	// ModelChecker validates whether a model is offered to a session/workspace (optional).
	ModelChecker ModelOfferChecker
	// Now overrides base.EpochNow (optional, for deterministic tests).
	Now func() EpochMs
	// OnError receives non-fatal background errors from facts publishing and start pass.
	OnError func(msg string, err error)
}

// RegisterWorld registers the sessions plugin's kinds, workspace kind, and marks
// on `world`:
//   - AgentKind (`p4.sessions.agent`) with optional making/deleted hooks
//   - SessionDefaultsKind (`p4.sessions.defaults`) with optional making/deleted hooks
//   - SessionWorkspace (`p4.sessions.session`)
//   - ReadAtMark (`p4.sessions.read-at`)
func RegisterWorld(world *things.World, agentHooks, defaultsHooks *things.KindHookSet) {
	if world == nil {
		return
	}
	if agentHooks != nil {
		world.RegisterKind(AgentKind, agentHooks)
	} else {
		world.RegisterKind(AgentKind)
	}
	if defaultsHooks != nil {
		world.RegisterKind(SessionDefaultsKind, defaultsHooks)
	} else {
		world.RegisterKind(SessionDefaultsKind)
	}
	world.RegisterWorkspaceKind(SessionWorkspace)
	world.RegisterMark(ReadAtMark)
}

const hookCallTimeout = 10 * time.Second

// runUnlockedErr executes fn on a fresh unlocked goroutine so Chord host RPCs
// invoked from OS-thread-locked goroutines never mismatch coroutine thread locks.
func runUnlockedErr(fn func() error) error {
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		err = fn()
	}()
	<-done
	return err
}

// BindWorldHooks wires AgentKind and SessionDefaultsKind making/deleted hooks on
// `world` to a live Chord host serving AgentStore and DefaultsStore.
func BindWorldHooks(world *things.World, h host.Host) {
	if world == nil || h == nil {
		return
	}
	agentHooks := &things.KindHookSet{
		Making: func(thingID string, workspace string, input any) error {
			return runUnlockedErr(func() error {
				ctx, cancel := context.WithTimeout(context.Background(), hookCallTimeout)
				defer cancel()
				ref, err := h.Get(ctx, AgentStore, delta.NewJsonObject(0), host.GetOptions{})
				if err != nil {
					return err
				}
				defer ref.Release()
				var modelVal delta.JsonValue
				var locVal delta.JsonValue = StartLocation{Kind: "nowhere"}.toJSON()
				if obj, ok := input.(*delta.JsonObject); ok && obj != nil {
					modelVal = obj.Value("model")
					if lv, exists := obj.Get("location"); exists && lv != nil {
						locVal = lv
					}
				}
				_, err = ref.Call("insert", delta.JsonObjectOf(
					"agentThing", thingID,
					"session", workspace,
					"model", modelVal,
					"location", locVal,
				), ctx)
				return err
			})
		},
		Deleted: func(thingID string) error {
			return runUnlockedErr(func() error {
				ctx, cancel := context.WithTimeout(context.Background(), hookCallTimeout)
				defer cancel()
				ref, err := h.Get(ctx, AgentStore, delta.NewJsonObject(0), host.GetOptions{})
				if err != nil {
					return err
				}
				defer ref.Release()
				_, err = ref.Call("remove", delta.JsonObjectOf("agentThing", thingID), ctx)
				return err
			})
		},
	}
	defaultsHooks := &things.KindHookSet{
		Making: func(thingID string, _ string, input any) error {
			return runUnlockedErr(func() error {
				ctx, cancel := context.WithTimeout(context.Background(), hookCallTimeout)
				defer cancel()
				ref, err := h.Get(ctx, DefaultsStore, delta.NewJsonObject(0), host.GetOptions{})
				if err != nil {
					return err
				}
				defer ref.Release()
				var defVal delta.JsonValue = FirstDefaults.toJSON()
				if obj, ok := input.(*delta.JsonObject); ok && obj != nil {
					if dv, exists := obj.Get("defaults"); exists && dv != nil {
						defVal = dv
					}
				}
				_, err = ref.Call("set", delta.JsonObjectOf(
					"sessionDefaults", thingID,
					"defaults", defVal,
				), ctx)
				return err
			})
		},
		Deleted: func(thingID string) error {
			return runUnlockedErr(func() error {
				ctx, cancel := context.WithTimeout(context.Background(), hookCallTimeout)
				defer cancel()
				ref, err := h.Get(ctx, DefaultsStore, delta.NewJsonObject(0), host.GetOptions{})
				if err != nil {
					return err
				}
				defer ref.Release()
				_, err = ref.Call("remove", delta.JsonObjectOf("sessionDefaults", thingID), ctx)
				return err
			})
		},
	}
	RegisterWorld(world, agentHooks, defaultsHooks)
}

// ServerSetup returns the Go Chord server facet(s) and the SessionAccess checker
// function for `runtime.Options.ExtraFacets` and `runtime.Options.SessionAccess`.
// It also registers the sessions plugin's kinds, workspace kind, and ReadAt mark on opts.World.
//
// Upstream: apps/p4/plugins/sessions/server.ts:20-32.
func ServerSetup(opts ServerOptions) ([]host.HostFacet, func(principal data.Principal, session base.SessionId) bool) {
	RegisterWorld(opts.World, nil, nil)

	storeDeps := StoreDeps{
		WorkRoot:      opts.WorkRoot,
		CurrentWorker: opts.CurrentWorker,
		Runner:        opts.Runner,
		Now:           opts.Now,
	}
	if opts.World != nil {
		storeDeps.PiID = opts.World.Pi
	}

	facet := host.HostFacet{
		Name: PluginName,
		Facet: host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
			if err := ServeStore(fh, storeDeps); err != nil {
				return err
			}
			if err := ServeDefaultsStore(fh); err != nil {
				return err
			}
			if err := ServeAgentThing(fh, opts.World, opts.ModelChecker); err != nil {
				return err
			}
			if err := ServeSessionDefaultsThing(fh, opts.World); err != nil {
				return err
			}
			if err := ServeSessionAccess(fh, opts.World); err != nil {
				return err
			}
			if err := ServeFacts(fh, opts.World, opts.OnError); err != nil {
				return err
			}
			if err := ServeOwnAgent(fh, opts.World); err != nil {
				return err
			}
			return ServeAgentThings(fh, opts.World)
		}),
	}

	return []host.HostFacet{facet}, MakeSessionAccessChecker(opts.World)
}
