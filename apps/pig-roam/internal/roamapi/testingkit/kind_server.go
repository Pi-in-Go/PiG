package testingkit

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// KindServer: test server setup for a single ThingKind and its plugin
// (apps/p4/src/api/v1/testing/kind-server.ts).

// BY is the Source attribution used by kindServer setups.
var BY = things.PluginSource("test.maker")

// KindPlugin identifies the plugin under test for KindServer.
type KindPlugin struct {
	Name   string
	Root   string
	Server host.Facet
}

// HeldEntry holds one caller's reference and context in Holders.
type HeldEntry struct {
	Ref *host.Reference
	Ctx host.Ctx
}

// Holders represents several principals holding one thing simultaneously until Release.
type Holders struct {
	Held    []HeldEntry
	Release func() error
}

// KindServer bundles a ThingsHost, TestThings facade, and helpers for a ThingKind.
type KindServer struct {
	Host   host.Host
	World  *ThingsHost
	Things *TestThings
	Pi     roamapi.WorkspaceID
	kind   *things.ThingKind
	plugin KindPlugin
}

// EditorIn creates person name and sets their role to "editor" in workspace.
func EditorIn(store *TestThings, name string, workspace roamapi.WorkspaceID, ctx context.Context) (PagePerson, error) {
	pid, err := store.CreatePerson(name, BY, ctx)
	if err != nil {
		return PagePerson{}, err
	}
	if err := store.SetRole(workspace, "", things.PersonParty(string(pid)), "editor", BY, BY, ctx); err != nil {
		return PagePerson{}, err
	}
	return PagePerson{Kind: "person", Person: pid, Name: name}, nil
}

// NewKindServer starts plugin's server facet beside Places and beside on a recorded ThingsHost.
func NewKindServer(plugin KindPlugin, kind *things.ThingKind, ctx context.Context, beside ...host.HostFacet) (*KindServer, error) {
	return NewKindServerOn(plugin, kind, ctx, beside, RecordingRecorded)
}

// NewKindServerOn starts plugin's server facet with the specified telemetry recording mode.
func NewKindServerOn(
	plugin KindPlugin,
	kind *things.ThingKind,
	ctx context.Context,
	beside []host.HostFacet,
	recording Recording,
) (*KindServer, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var facets []host.HostFacet
	facets = append(facets, beside...)
	if plugin.Server != (host.Facet{}) {
		facets = append(facets, host.HostFacet{Name: plugin.Name, Facet: plugin.Server})
	}
	th, err := NewThingsHost(ctx, facets, ThingsHostOptions{Recording: recording})
	if err != nil {
		return nil, err
	}
	if kind != nil {
		th.World.RegisterKind(kind)
	}
	th.World.RegisterWorkspaceKind(Place)

	tt, err := NewThingsStore(th.Host, th.World)
	if err != nil {
		_ = th.Close(context.Background())
		return nil, err
	}
	return &KindServer{
		Host:   th.Host,
		World:  th,
		Things: tt,
		Pi:     tt.Pi,
		kind:   kind,
		plugin: plugin,
	}, nil
}

// Person creates person name as an Editor in workspace (defaulting to Pi).
func (ks *KindServer) Person(name string, workspace ...roamapi.WorkspaceID) (PagePerson, error) {
	ws := ks.Pi
	if len(workspace) > 0 && workspace[0] != "" {
		ws = workspace[0]
	}
	return EditorIn(ks.Things, name, ws, context.Background())
}

// Workspace creates a Place under Pi where session's agent is Editor.
func (ks *KindServer) Workspace(session roamapi.SessionID, ctx context.Context) (roamapi.WorkspaceID, error) {
	id, err := ks.Things.MakeWorkspace(Place.Name, ks.Pi, string(session), map[string]any{}, BY, ctx)
	if err != nil {
		return "", err
	}
	if err := ks.Things.SetRole(id, "", things.AgentParty(string(session)), "editor", BY, BY, ctx); err != nil {
		return "", err
	}
	return id, nil
}

// ThingIn creates a thing of ks.kind in where.
func (ks *KindServer) ThingIn(where roamapi.WorkspaceID, name string, input any, ctx context.Context) (roamapi.ThingID, error) {
	if ks.kind == nil {
		return "", errors.New("kindServer: nil kind")
	}
	if name == "" {
		name = "Thing"
	}
	if input == nil {
		input = map[string]any{}
	}
	return ks.Things.Make(ks.kind.Name, name, where, input, BY, ctx)
}

// Role sets or unsets party's role at where (or on thing when thing != where).
func (ks *KindServer) Role(where roamapi.WorkspaceID, thing roamapi.ThingOrWorkspaceID, party things.Party, role string, unset bool, ctx context.Context) error {
	var targetThing roamapi.ThingID
	if string(thing) != string(where) {
		targetThing = roamapi.ThingID(thing)
	}
	if unset {
		return ks.Things.UnsetRole(where, targetThing, party, role, ctx)
	}
	return ks.Things.SetRole(where, targetThing, party, role, BY, BY, ctx)
}

// Holding runs fn with thing held in where as principal.
func (ks *KindServer) Holding(
	ctx context.Context,
	principal roamapi.P4Principal,
	where roamapi.WorkspaceID,
	thing roamapi.ThingID,
	fn func(ref *host.Reference, c host.Ctx) error,
) error {
	if ks.kind == nil || ks.kind.Contract == nil {
		return errors.New("kindServer: kind has no contract")
	}
	_, err := ks.Host.Root(func(c host.Ctx) (any, error) {
		ref, err := c.Get(ks.kind.Contract, delta.JsonObjectOf(
			"workspace", string(where),
			"thing", string(thing),
		), host.GetOptions{FollowAll: true})
		if err != nil {
			return nil, err
		}
		return nil, fn(ref, c)
	}, ctx, host.RootOptions{Principal: principalToChord(principal)})
	return err
}

// Granted returns sorted granted ticks/members for principal on thing in where.
func (ks *KindServer) Granted(ctx context.Context, principal roamapi.P4Principal, where roamapi.WorkspaceID, thing roamapi.ThingID) ([]string, error) {
	var sorted []string
	err := ks.Holding(ctx, principal, where, thing, func(ref *host.Reference, _ host.Ctx) error {
		granted, err := ref.Granted()
		if err != nil {
			return err
		}
		for k, v := range granted {
			if v {
				sorted = append(sorted, k)
			}
		}
		sort.Strings(sorted)
		return nil
	})
	return sorted, err
}

// Holders holds thing in where simultaneously for every principal in principals until Release is called.
func (ks *KindServer) Holders(ctx context.Context, principals []roamapi.P4Principal, where roamapi.WorkspaceID, thing roamapi.ThingID) (*Holders, error) {
	if ks.kind == nil || ks.kind.Contract == nil {
		return nil, errors.New("kindServer: kind has no contract")
	}
	releaseCh := make(chan struct{})
	var releaseOnce sync.Once
	held := make([]HeldEntry, 0, len(principals))
	var wg sync.WaitGroup
	var holdMu sync.Mutex
	var firstErr error

	for _, p := range principals {
		ready := make(chan error, 1)
		wg.Add(1)
		go func(pr roamapi.P4Principal) {
			defer wg.Done()
			_, err := ks.Host.Root(func(c host.Ctx) (any, error) {
				ref, err := c.Get(ks.kind.Contract, delta.JsonObjectOf(
					"workspace", string(where),
					"thing", string(thing),
				), host.GetOptions{FollowAll: true})
				if err != nil {
					ready <- err
					return nil, err
				}
				holdMu.Lock()
				held = append(held, HeldEntry{Ref: ref, Ctx: c})
				holdMu.Unlock()
				ready <- nil
				<-releaseCh
				return nil, nil
			}, ctx, host.RootOptions{Principal: principalToChord(pr)})
			if err != nil {
				select {
				case ready <- err:
				default:
				}
			}
		}(p)

		if err := <-ready; err != nil {
			firstErr = err
			break
		}
	}

	release := func() error {
		releaseOnce.Do(func() {
			close(releaseCh)
		})
		wg.Wait()
		return firstErr
	}
	if firstErr != nil {
		_ = release()
		return nil, firstErr
	}
	return &Holders{Held: held, Release: release}, nil
}

// Count returns the recorded telemetry counter total for metric name.
func (ks *KindServer) Count(name string) (float64, error) {
	return ks.World.Count(name)
}

// Reload reloads the plugin's server facet on the underlying ThingsHost.
func (ks *KindServer) Reload(ctx context.Context) error {
	return ks.World.Reload(ks.plugin.Name, ctx)
}

// Close closes the KindServer and its underlying ThingsHost.
func (ks *KindServer) Close(ctx context.Context) error {
	return ks.World.Close(ctx)
}

// Refused asserts that err is a ChordError with code (default "forbidden") and optional message key.
func Refused(err error, code data.ChordErrorCode, key ...string) error {
	if code == "" {
		code = data.CodeForbidden
	}
	ce, ok := data.IsChordError(err)
	if !ok {
		return fmt.Errorf("expected ChordError(%s), got %T: %v", code, err, err)
	}
	if ce.Code != code {
		return fmt.Errorf("expected ChordError code %q, got %q (%s)", code, ce.Code, ce.Message)
	}
	if len(key) > 0 && key[0] != "" {
		got := MessageKey(ce)
		if got != key[0] {
			return fmt.Errorf("expected message key %q, got %q", key[0], got)
		}
	}
	return nil
}

// MessageKey extracts details.message.key from a ChordError.
func MessageKey(ce *data.ChordError) string {
	if ce == nil || ce.Details == nil {
		return ""
	}
	var msgAny any
	switch det := ce.Details.(type) {
	case *delta.JsonObject:
		if det == nil {
			return ""
		}
		msgAny = det.Value("message")
	case map[string]any:
		msgAny = det["message"]
	default:
		return ""
	}
	switch msg := msgAny.(type) {
	case *delta.JsonObject:
		if msg == nil {
			return ""
		}
		k, _ := msg.Value("key").(string)
		return k
	case map[string]any:
		k, _ := msg["key"].(string)
		return k
	default:
		return ""
	}
}

// RunTool executes tool name on part with args and returns its joined text output.
func RunTool(part harness.HarnessPart, name string, args map[string]any, ctx context.Context) (string, error) {
	for _, tool := range part.Tools {
		if tool.Name == name {
			if tool.Execute == nil {
				return "", fmt.Errorf("tool %s has nil Execute", name)
			}
			res, err := tool.Execute(ctx, args, nil)
			if err != nil {
				return "", err
			}
			return fmt.Sprint(res), nil
		}
	}
	return "", fmt.Errorf("no tool %s", name)
}

// ToolNames returns the sorted tool names on part.
func ToolNames(part harness.HarnessPart) []string {
	names := make([]string, len(part.Tools))
	for i, t := range part.Tools {
		names[i] = t.Name
	}
	sort.Strings(names)
	return names
}

// WorkerObjects constructs a minimal SessionObjects/HarnessSession adapter for the
// kind-server tier (where no agent thing or harness exists).
type WorkerObjects struct {
	Workspace base.WorkspaceId
	Ctx       host.Ctx
}

// Agent returns an error matching upstream kind-server.ts:355.
func (w WorkerObjects) Agent() error {
	return errors.New("kind-server: this tier serves no agent thing (testHarness has one)")
}

// Given returns an error matching upstream kind-server.ts:358.
func (w WorkerObjects) Given() error {
	return errors.New("kind-server: this tier has no harness to give a part (testHarness has one)")
}

// ContractsOf returns contract helper metadata if needed.
var _ = (*contracts.Contract)(nil)
