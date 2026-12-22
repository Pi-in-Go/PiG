package harness

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/durable"
	durablecodemode "github.com/Pi-in-Go/PiG/durable/codemode"
	"github.com/Pi-in-Go/PiG/durable/env"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
	"github.com/Pi-in-Go/PiG/durable/images/fit"
	durablestorage "github.com/Pi-in-Go/PiG/durable/storage"
	durablestore "github.com/Pi-in-Go/PiG/durable/storage/store"
	durabletools "github.com/Pi-in-Go/PiG/durable/tools"
)

// READY_MS is the liveness bound (10s) for readiness before resume or submit proceeds
// (apps/p4/plugins/harness/runtime.ts:69).
const READY_MS = 10_000 * time.Millisecond

// StorageOwner is the owner name of Durable's tables/documents in the session's Chord store
// (apps/p4/plugins/harness/runtime.ts:81).
const StorageOwner = "p4.harness.durable"

var (
	errWorkEnded    = errors.New("harness: the session's work ended")
	errWorkerEnding = errors.New("harness: the worker is ending")
)

// RuntimeOptions configures a WorkerHarnessRuntime instance.
type RuntimeOptions struct {
	WorkerRuntime *base.WorkerRuntime
	// Images is the image processor for the trailing fit-images extension (nil uses a no-op processor).
	Images durabletools.ImageProcessor
	// MakeSandbox optionally overrides the codemode sandbox factory (defaults to WorkerSandbox).
	MakeSandbox func() (durablecodemode.Sandbox, error)
	// ReadyTimeout overrides READY_MS for tests; zero uses READY_MS.
	ReadyTimeout time.Duration
	// OnReport receives background harness error reports.
	OnReport func(label string, err error)
	// OnBusyChange is called whenever the computed WorkerBusy value (0 or 1) changes.
	OnBusyChange func(busy int)
	// UseMemoryStorage opens Durable on an in-memory storage when WorkerRuntime.Store is nil (for unit tests).
	UseMemoryStorage bool
}

// WorkerHarnessRuntime implements the per-session worker harness runtime
// (apps/p4/plugins/harness/runtime.ts:97).
type WorkerHarnessRuntime struct {
	opts       RuntimeOptions
	readyBound time.Duration

	mu       sync.Mutex
	holding  HeldThingsState
	held     *Holding
	settings SessionSettingsState
	run      RunSettings
	partsMap PartsMap
	ifaceMap InterfacePartsMap
	plugins  PluginsMap

	active   *Writable[bool]
	deadline *Writable[Deadline]
	busyVal  *Writable[int]
	wakeups  *Wakeups

	opened     *openedHarness
	openDone   *Completion
	openErr    error
	closeOnce  sync.Once
	closeDone  chan struct{}
	closeErr   error
	unregister func()

	holdingReady *Completion
	endedCh      chan struct{}
	endedOnce    sync.Once
	followMu     sync.Mutex
	closed       bool
}

type openedHarness struct {
	durable  durableharness.Harness
	storage  durable.Storage
	parts    *AgentParts
	session  OpenSession
	settings *ConversationSettings
	cancel   context.CancelFunc
}

// OpenWorkerHarness opens a per-session Durable Harness on WorkerRuntime.Store (owner p4.harness.durable)
// with root conversation creation, Wakeups, AgentParts, ConversationSettings, and AtEnd close registration
// (apps/p4/plugins/harness/runtime.ts:136-376).
func OpenWorkerHarness(ctx context.Context, opts RuntimeOptions) (*WorkerHarnessRuntime, error) {
	if opts.WorkerRuntime == nil {
		return nil, errors.New("harness: WorkerRuntime is required")
	}
	if opts.WorkerRuntime.Ending != nil && opts.WorkerRuntime.Ending() {
		return nil, errWorkerEnding
	}
	bound := opts.ReadyTimeout
	if bound <= 0 {
		bound = READY_MS
	}

	wh := &WorkerHarnessRuntime{
		opts:         opts,
		readyBound:   bound,
		partsMap:     make(PartsMap),
		ifaceMap:     make(InterfacePartsMap),
		plugins:      make(PluginsMap),
		active:       NewWritable(false),
		deadline:     NewWritable(Deadline{}),
		busyVal:      NewWritable(0),
		openDone:     NewCompletion(),
		closeDone:    make(chan struct{}),
		holdingReady: NewCompletion(),
		endedCh:      make(chan struct{}),
	}

	// Wire busy reporting (1 while Durable active or sleep deadline armed, else 0).
	updateBusy := func() {
		b := 0
		if wh.active.Value() || wh.deadline.Value().WakeAt != nil {
			b = 1
		}
		if wh.busyVal.Value() != b {
			wh.busyVal.Set(b)
			if opts.OnBusyChange != nil {
				opts.OnBusyChange(b)
			}
		}
	}
	_, _ = wh.active.Watch(context.Background(), func(bool) { updateBusy() })
	_, _ = wh.deadline.Watch(context.Background(), func(Deadline) { updateBusy() })

	wh.wakeups = NewWakeups(wh.active, wh.deadline, func() {
		wh.mu.Lock()
		op := wh.opened
		over := wh.overLocked()
		wh.mu.Unlock()
		if op != nil && !over {
			op.durable.Resume()
		}
	})

	// Register end step before open starts (apps/p4/plugins/harness/runtime.ts:153).
	if opts.WorkerRuntime.AtEnd != nil {
		wh.unregister = opts.WorkerRuntime.AtEnd(func(endCtx context.Context) error {
			return wh.Close(endCtx)
		})
	}

	opened, err := wh.openDurable(ctx)
	if err != nil {
		if wh.unregister != nil {
			wh.unregister()
		}
		wh.openErr = err
		wh.openDone.Complete()
		return nil, err
	}

	wh.mu.Lock()
	wh.opened = opened
	endingNow := wh.closingLocked()
	wh.mu.Unlock()
	wh.openDone.Complete()

	if endingNow {
		_ = wh.Close(ctx)
		return nil, errWorkerEnding
	}

	return wh, nil
}

func (wh *WorkerHarnessRuntime) openDurable(ctx context.Context) (*openedHarness, error) {
	baseCtx, cancel := context.WithCancel(context.Background())
	registry := durableharness.CreateRegistry()

	var parts *AgentParts
	var d durableharness.Harness

	convSettings := NewConversationSettings(SettingsSources{
		Settings: func() SessionSettingsState {
			wh.mu.Lock()
			s := wh.settings
			wh.mu.Unlock()
			return s
		},
		Models: func() durable.Models {
			if parts == nil {
				return nil
			}
			return parts.Models()
		},
		Durable: func() durableharness.Harness {
			return d
		},
	})

	var storage durable.Storage
	var err error
	if wh.opts.WorkerRuntime.Store != nil {
		storage, err = durablestore.Open(ctx, wh.opts.WorkerRuntime.Store, StorageOwner)
		if err != nil {
			cancel()
			return nil, fmt.Errorf("harness: open StoreStorage: %w", err)
		}
	} else if wh.opts.UseMemoryStorage {
		storage = durablestorage.NewMemoryStorage()
	} else {
		cancel()
		return nil, errors.New("harness: WorkerRuntime.Store is nil")
	}

	cleanupStorage := func() {
		_ = storage.Close(context.Background())
		cancel()
	}

	d, err = durableharness.OpenHarness(ctx, storage, durableharness.HarnessOptions{
		ModelsFunc: func() durable.Models {
			if parts == nil {
				return nil
			}
			return parts.Models()
		},
		Registry: registry,
		Settings: func() *durableharness.HarnessSettings {
			wh.mu.Lock()
			rs := wh.run
			wh.mu.Unlock()
			return rs.ToDurable()
		},
		Env: func(envCtx context.Context, target durableharness.EnvTarget) (env.ExecutionEnv, error) {
			at, locErr := convSettings.Location(envCtx, target.ConversationId)
			if locErr != nil || at == nil {
				return nil, locErr
			}
			if parts == nil {
				return nil, nil
			}
			return parts.Env(envCtx, *at)
		},
		ConversationCreated: convSettings.Created,
		OnWake:              wh.wakeups.Woken,
		OnReport: func(report durable.Report) {
			if wh.opts.OnReport != nil {
				wh.opts.OnReport(fmt.Sprintf("p4 harness: %s", wh.opts.WorkerRuntime.Session), report.Error)
			}
		},
	})
	if err != nil {
		cleanupStorage()
		return nil, fmt.Errorf("harness: open Durable: %w", err)
	}

	session := NewOpenSession(
		wh.opts.WorkerRuntime,
		func() *Holding {
			wh.mu.Lock()
			h := wh.held
			wh.mu.Unlock()
			return h
		},
		convSettings.Location,
	)

	codemodeExt := SessionCodemode(wh.opts.MakeSandbox)
	own := OwnExtensions{
		Before: []*durable.Extension{codemodeExt, SendersExtension()},
		After:  []*durable.Extension{fit.CreateFitImagesExtension(wh.opts.Images)},
	}

	wh.mu.Lock()
	initialPlugins := wh.plugins
	wh.mu.Unlock()

	parts = NewAgentParts(
		registry,
		session.Session,
		own,
		initialPlugins,
		EffectsOf(d),
		func() {
			go wh.reconcileSettings(context.Background())
		},
		baseCtx,
		func(key, why string, repErr error) {
			if wh.opts.OnReport != nil {
				wh.opts.OnReport(fmt.Sprintf("p4 harness: session %s: %s (%s)", wh.opts.WorkerRuntime.Session, key, why), repErr)
			}
		},
	)

	// Ensure the root conversation exists from the first open on (apps/p4/plugins/harness/runtime.ts:370).
	if _, err := d.Root(ctx, nil); err != nil {
		_ = d.Close(context.Background())
		session.Release()
		cancel()
		return nil, fmt.Errorf("harness: create root conversation: %w", err)
	}

	return &openedHarness{
		durable:  d,
		storage:  storage,
		parts:    parts,
		session:  session,
		settings: convSettings,
		cancel:   cancel,
	}, nil
}

// Durable returns the underlying Durable Harness (OpenHarness).
func (wh *WorkerHarnessRuntime) Durable() durableharness.Harness {
	wh.mu.Lock()
	op := wh.opened
	wh.mu.Unlock()
	if op == nil {
		return nil
	}
	return op.durable
}

// Closing reports whether the worker is ending / harness is closing (OpenHarness).
func (wh *WorkerHarnessRuntime) Closing() bool {
	wh.mu.Lock()
	c := wh.closingLocked()
	wh.mu.Unlock()
	return c
}

// Deadline returns the live Deadline watchable (OpenHarness).
func (wh *WorkerHarnessRuntime) Deadline() NativeWatchable[Deadline] {
	return wh.deadline
}

// Busy returns the live WorkerBusy watchable (0 or 1).
func (wh *WorkerHarnessRuntime) Busy() NativeWatchable[int] {
	return wh.busyVal
}

// Location returns the resolved working location for conversation (OpenHarness).
func (wh *WorkerHarnessRuntime) Location(ctx context.Context, conversation ConversationKey) (*Location, error) {
	id, err := ConversationIDOf(conversation)
	if err != nil {
		return nil, data.Invalid(data.ReasonArgs, err.Error())
	}
	wh.mu.Lock()
	op := wh.opened
	wh.mu.Unlock()
	if op == nil {
		return nil, errors.New("harness: not open")
	}
	return op.settings.Location(ctx, id)
}

// UpdateHolding updates HeldThings and applies parts synchronously (apps/p4/plugins/harness/runtime.ts:182).
func (wh *WorkerHarnessRuntime) UpdateHolding(state HeldThingsState) {
	wh.mu.Lock()
	wh.holding = state
	if state.Ready || state.Withdrawn {
		wh.holdingReady.Complete()
	}
	wh.applyLocked()
	wh.mu.Unlock()
}

// UpdateParts updates ThingHarnessParts and applies them.
func (wh *WorkerHarnessRuntime) UpdateParts(parts PartsMap) {
	wh.mu.Lock()
	wh.partsMap = parts
	wh.applyLocked()
	wh.mu.Unlock()
}

// UpdateInterfaceParts updates InterfaceHarnessParts and applies them.
func (wh *WorkerHarnessRuntime) UpdateInterfaceParts(interfaces InterfacePartsMap) {
	wh.mu.Lock()
	wh.ifaceMap = interfaces
	wh.applyLocked()
	wh.mu.Unlock()
}

// UpdatePlugins updates HarnessPlugins extensions.
func (wh *WorkerHarnessRuntime) UpdatePlugins(plugins PluginsMap) {
	wh.mu.Lock()
	wh.plugins = plugins
	op := wh.opened
	over := wh.overLocked()
	wh.mu.Unlock()
	if op != nil && !over {
		op.parts.Plugins(plugins)
	}
}

// UpdateRunSettings updates HarnessSettings.
func (wh *WorkerHarnessRuntime) UpdateRunSettings(rs RunSettings) {
	wh.mu.Lock()
	wh.run = rs
	wh.mu.Unlock()
}

// UpdateSessionSettings updates SessionSettings, triggers ended freeze if Ended==true,
// and reconciles conversation settings into Durable (apps/p4/plugins/harness/runtime.ts:247-261).
func (wh *WorkerHarnessRuntime) UpdateSessionSettings(ctx context.Context, state SessionSettingsState) {
	wh.mu.Lock()
	wh.settings = state
	isEnded := state.Ready && state.Value != nil && state.Value.Ended
	wh.mu.Unlock()

	if isEnded {
		wh.endedOnce.Do(func() { close(wh.endedCh) })
		if wh.opts.WorkerRuntime.End != nil {
			wh.opts.WorkerRuntime.End()
		}
		return
	}
	wh.reconcileSettings(ctx)
}

func (wh *WorkerHarnessRuntime) reconcileSettings(ctx context.Context) {
	wh.followMu.Lock()
	defer wh.followMu.Unlock()
	wh.mu.Lock()
	op := wh.opened
	over := wh.overLocked()
	wh.mu.Unlock()
	if op == nil || over {
		return
	}
	if err := op.settings.Follow(ctx); err != nil && ctx.Err() == nil && wh.opts.OnReport != nil {
		wh.opts.OnReport(fmt.Sprintf("p4 harness: %s: settings follow", wh.opts.WorkerRuntime.Session), err)
	}
}

func (wh *WorkerHarnessRuntime) applyLocked() {
	if wh.overLocked() || wh.opened == nil {
		return
	}
	if wh.holding.Withdrawn {
		if wh.held != nil {
			wh.held = &Holding{Workspace: wh.held.Workspace, Things: map[string][]HeldThing{}}
		}
		wh.opened.parts.Withdraw()
		return
	}
	if wh.holding.Ready && wh.holding.Value != nil {
		wh.held = wh.holding.Value
		wh.opened.parts.Apply(wh.holding.Value, wh.partsMap, wh.ifaceMap)
	}
}

// ReadyBarrier waits up to READY_MS for holding, parts readiness/effects, and settings applied
// (apps/p4/plugins/harness/runtime.ts:204).
func (wh *WorkerHarnessRuntime) ReadyBarrier(ctx context.Context) error {
	if wh.isOver() {
		return nil
	}
	boundCtx, cancel := context.WithTimeout(ctx, wh.readyBound)
	defer cancel()

	// Cancel boundCtx early if session ends.
	stopEndWatch := make(chan struct{})
	defer close(stopEndWatch)
	go func() {
		select {
		case <-wh.endedCh:
			cancel()
		case <-stopEndWatch:
		case <-boundCtx.Done():
		}
	}()

	waiting := "the holding"
	err := func() error {
		if err := wh.holdingReady.Wait(boundCtx); err != nil {
			return err
		}
		wh.mu.Lock()
		wh.applyLocked()
		op := wh.opened
		wh.mu.Unlock()
		if op == nil {
			return nil
		}

		for {
			gen := op.parts.Generation()
			wh.mu.Lock()
			chosen := wh.settings
			wh.mu.Unlock()

			waiting = "the parts"
			if err := op.parts.Ready(boundCtx, func() any {
				wh.mu.Lock()
				s := wh.settings
				wh.mu.Unlock()
				return s
			}); err != nil {
				return err
			}

			waiting = "the settings"
			if err := op.settings.Applied(boundCtx); err != nil {
				return err
			}

			wh.mu.Lock()
			sameSettings := wh.settings == chosen
			wh.mu.Unlock()
			if op.parts.Generation() == gen && sameSettings {
				return nil
			}
		}
	}()

	if err != nil {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if wh.isOver() {
			return nil
		}
		why := "failed"
		if boundCtx.Err() != nil {
			why = fmt.Sprintf("not ready in %d ms", wh.readyBound.Milliseconds())
		}
		if wh.opts.OnReport != nil {
			wh.opts.OnReport(fmt.Sprintf("p4 harness: %s: %s %s", wh.opts.WorkerRuntime.Session, waiting, why), err)
		}
	}
	return nil
}

// StartLive runs the readiness barrier and resumes Durable wakeups if not ended
// (apps/p4/plugins/harness/runtime.ts:252).
func (wh *WorkerHarnessRuntime) StartLive(ctx context.Context) error {
	if err := wh.ReadyBarrier(ctx); err != nil {
		return err
	}
	if !wh.isOver() {
		wh.wakeups.Resumed()
	}
	return nil
}

// Submit awaits readiness, checks not ended, resolves root or target conversation,
// and submits InputDraft with requestId (apps/p4/plugins/harness/runtime.ts:275).
func (wh *WorkerHarnessRuntime) Submit(
	ctx context.Context,
	conversation *ConversationKey,
	input SubmitInput,
) (durable.SubmissionId, error) {
	if err := wh.ReadyBarrier(ctx); err != nil {
		return 0, err
	}
	if err := wh.refuseEnded(); err != nil {
		return 0, err
	}
	wh.mu.Lock()
	op := wh.opened
	wh.mu.Unlock()
	if op == nil {
		return 0, errors.New("harness: not open")
	}

	var target durableharness.Conversation
	var err error
	if conversation == nil {
		target, err = op.durable.Root(ctx, nil)
	} else {
		id, parseErr := ConversationIDOf(*conversation)
		if parseErr != nil {
			return 0, data.Invalid(data.ReasonArgs, fmt.Sprintf("harness: no conversation %s", *conversation))
		}
		target, err = op.durable.Conversation(ctx, id)
	}
	if err != nil {
		return 0, err
	}
	if target == nil {
		convStr := ""
		if conversation != nil {
			convStr = string(*conversation)
		}
		return 0, data.Invalid(data.ReasonArgs, fmt.Sprintf("harness: no conversation %s", convStr))
	}

	// Re-check ended right before write (apps/p4/plugins/harness/runtime.ts:286).
	if err := wh.refuseEnded(); err != nil {
		return 0, err
	}

	draft := InputDraft(input.Author, input.Text)
	if input.RequestId != "" {
		reqID := input.RequestId
		draft.RequestId = &reqID
	}
	sub, err := target.Submit(ctx, draft)
	if err != nil {
		return 0, err
	}
	return sub.Id(), nil
}

// Close shuts down wakeups, parts, Durable, session holds, and cancels the harness context once
// (apps/p4/plugins/harness/runtime.ts:129-152).
func (wh *WorkerHarnessRuntime) Close(ctx context.Context) error {
	wh.closeOnce.Do(func() {
		defer close(wh.closeDone)
		wh.mu.Lock()
		wh.closed = true
		op := wh.opened
		wh.mu.Unlock()

		wh.endedOnce.Do(func() { close(wh.endedCh) })

		if op != nil {
			wh.wakeups.Close()
			op.parts.Close()
			wh.closeErr = op.durable.Close(context.Background())
			op.session.Release()
			op.cancel()
		}
		if wh.unregister != nil {
			wh.unregister()
		}
	})
	select {
	case <-wh.closeDone:
		return wh.closeErr
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

func (wh *WorkerHarnessRuntime) refuseEnded() error {
	if wh.isOver() {
		return data.Forbidden("harness: this session's work ended", delta.JsonObjectOf("message", MsgWorkEndedText))
	}
	return nil
}

func (wh *WorkerHarnessRuntime) closingLocked() bool {
	if wh.closed {
		return true
	}
	return wh.opts.WorkerRuntime.Ending != nil && wh.opts.WorkerRuntime.Ending()
}

func (wh *WorkerHarnessRuntime) overLocked() bool {
	return wh.closingLocked() || (wh.settings.Ready && wh.settings.Value != nil && wh.settings.Value.Ended)
}

func (wh *WorkerHarnessRuntime) isOver() bool {
	wh.mu.Lock()
	o := wh.overLocked()
	wh.mu.Unlock()
	return o
}

// HarnessWorkerFacet constructs the p4.harness worker Chord facet serving the 5 harness registries
// (apps/p4/plugins/harness/worker.ts:17).
func HarnessWorkerFacet() host.Facet {
	return host.DefineFacet(func(h host.FacetHost, _ host.FacetSelf) error {
		if err := h.Serve(
			base.EraseRegistry(HarnessPluginsRegistry),
			registries.RegistryProvider[[]HarnessPluginExtension, map[string]registries.TableItem[HarnessPluginExtension]]{
				Compose: PluginsByName,
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		if err := h.Serve(
			base.EraseRegistry(HarnessSettingsRegistry),
			registries.RegistryProvider[RunSettings, RunSettings]{
				Compose: ComposeRunSettings,
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		if err := h.Serve(
			base.EraseRegistry(HeldThingsRegistry),
			registries.RegistryProvider[*Holding, HeldThingsState]{
				Compose: ComposeHeldThings,
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		if err := h.Serve(
			base.EraseRegistry(SessionSettingsRegistry),
			registries.RegistryProvider[*SessionSettings, SessionSettingsState]{
				Compose: ComposeSessionSettings,
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		if err := h.Serve(
			base.EraseRegistry(SessionHarnessRegistry),
			registries.RegistryProvider[OpenHarness, OpenHarness]{
				Compose: func(table registries.RegistryTable[OpenHarness], _ registries.ComposeContext) (OpenHarness, error) {
					if len(table) == 0 {
						return nil, nil
					}
					return table[0].Value, nil
				},
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		return nil
	})
}

// ThingsHarnessRegistriesFacet serves p4.things.harness-parts and p4.things.interface-harness-parts on a worker host.
func ThingsHarnessRegistriesFacet() host.Facet {
	return host.DefineFacet(func(h host.FacetHost, _ host.FacetSelf) error {
		if err := h.Serve(
			base.EraseRegistry(ThingHarnessPartsRegistry),
			registries.RegistryProvider[[]ThingHarness, map[string]registries.TableItem[ThingHarness]]{
				Compose: ComposeThingHarnessParts,
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		if err := h.Serve(
			base.EraseRegistry(InterfaceHarnessPartsRegistry),
			registries.RegistryProvider[[]InterfaceHarness, map[string][]registries.TableItem[InterfaceHarness]]{
				Compose: ComposeInterfaceHarnessParts,
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		return nil
	})
}
