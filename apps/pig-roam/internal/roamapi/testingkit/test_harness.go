package testingkit

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// TestHarness: in-process session worker host linked to a TestServer with a
// recording faux model provider (apps/p4/src/api/v1/testing/test-harness.ts).

// ToolResultText summarizes a tool result message received by the model.
type ToolResultText struct {
	Tool    string `json:"tool"`
	IsError bool   `json:"isError"`
	Text    string `json:"text"`
}

// TestHarnessOptions configures NewTestHarness.
type TestHarnessOptions struct {
	WorkerFacets []host.HostFacet
	Settings     string // "fixture" (default) | "agent thing"
	Location     any
}

// TestHarness drives a session's worker linked to a TestServer on a faux model.
type TestHarness struct {
	Session   roamapi.SessionID
	Workspace roamapi.WorkspaceID
	Host      host.Host
	Errors    []host.HostError
	server    *TestServer
	dir       string
	faux      *ai.FauxProviderHandle
	mu        sync.Mutex
	lastMsgs  []ai.RoleMessage
	closed    bool
	opts      TestHarnessOptions
}

// NewTestHarness creates a session workspace on server, starts an in-process
// worker host linked to server, and wires a faux recording model provider.
func NewTestHarness(server *TestServer, opts TestHarnessOptions, ctx context.Context) (*TestHarness, error) {
	if server == nil || server.World == nil {
		return nil, errors.New("testHarness: nil server")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	by, err := Owner(server.Things, ctx)
	if err != nil {
		return nil, err
	}
	wsID, err := server.Things.MakeWorkspace(Place.Name, server.Things.Pi, "Agent", map[string]any{}, things.PersonSource(string(by.Person)), ctx)
	if err != nil {
		return nil, err
	}
	session := roamapi.SessionID(wsID)
	if err := server.Things.SetRole(wsID, "", things.AgentParty(string(session)), "editor", BY, BY, ctx); err != nil {
		return nil, err
	}

	dir, err := os.MkdirTemp("", "p4-test-harness-*")
	if err != nil {
		return nil, err
	}

	faux := ai.NewFauxProvider(ai.FauxConfig{
		ProviderID: "faux-harness",
		Models:     FauxModels,
	})

	th := &TestHarness{
		Session:   session,
		Workspace: wsID,
		server:    server,
		dir:       dir,
		faux:      faux,
		opts:      opts,
	}
	if err := th.startWorker(ctx); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	return th, nil
}

func (th *TestHarness) startWorker(ctx context.Context) error {
	sessAddr := roamapi.SessionAddress(th.Session)
	h, err := host.CreateHost(host.HostOptions{
		Address:      &sessAddr,
		Principal:    roamapi.WorkerPrincipal(th.Session),
		PrincipalKey: base.PrincipalKeyFunc,
		OnError: func(he host.HostError) {
			th.mu.Lock()
			th.Errors = append(th.Errors, he)
			th.mu.Unlock()
		},
	})
	if err != nil {
		return err
	}
	rt := &roamapi.WorkerRuntime{
		Session: th.Session,
		Host:    h,
		Dir:     th.dir,
		IdleMs:  DefaultTestIdleMs,
		Close:   func() { _ = h.Close(context.Background()) },
		End:     func() {},
		AtEnd:   func(func(context.Context) error) func() { return func() {} },
		Ending:  func() bool { return false },
	}
	facets := []host.HostFacet{
		{
			Name: "pi.worker",
			Facet: roamapi.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
				return fh.Serve(base.EraseRegistry(roamapi.WorkerRuntimeRegistry), registries.RegistryProvider[any, any]{
					Compose: func(_ registries.RegistryTable[any], _ registries.ComposeContext) (any, error) {
						return rt, nil
					},
				}, host.ServeOptions{})
			}),
		},
	}
	facets = append(facets, th.opts.WorkerFacets...)
	report, err := h.Load(facets, ctx)
	if err != nil {
		_ = h.Close(context.Background())
		return err
	}
	if len(report.Failed) > 0 {
		_ = h.Close(context.Background())
		return errors.New("testHarness: the worker's load failed: " + report.Failed[0].Plugin)
	}
	th.Host = h
	return nil
}

// Respond sets the faux model's next response steps.
func (th *TestHarness) Respond(steps ...ai.FauxResponseStep) {
	th.faux.SetResponses(steps)
}

// RecordRequest records the latest transcript messages sent to the model.
func (th *TestHarness) RecordRequest(messages []ai.RoleMessage) {
	th.mu.Lock()
	defer th.mu.Unlock()
	th.lastMsgs = append([]ai.RoleMessage(nil), messages...)
}

// Results extracts the tool results from the latest recorded model request.
func (th *TestHarness) Results() []ToolResultText {
	th.mu.Lock()
	msgs := th.lastMsgs
	th.mu.Unlock()
	return ToolResultsFromMessages(msgs)
}

// Sections extracts active prompt sections from the latest recorded model request.
func (th *TestHarness) Sections() map[string]string {
	th.mu.Lock()
	msgs := th.lastMsgs
	th.mu.Unlock()
	return PromptSectionsFromMessages(msgs)
}

// Restart stops the current worker host and starts a new one on the same dir.
func (th *TestHarness) Restart(ctx context.Context) error {
	th.mu.Lock()
	if th.closed {
		th.mu.Unlock()
		return errors.New("testHarness: restarted after its close")
	}
	oldHost := th.Host
	th.mu.Unlock()

	if oldHost != nil {
		if err := oldHost.Close(ctx); err != nil {
			return err
		}
	}
	return th.startWorker(ctx)
}

// Close stops the worker and removes its temporary directory.
func (th *TestHarness) Close(ctx context.Context) error {
	th.mu.Lock()
	if th.closed {
		th.mu.Unlock()
		return nil
	}
	th.closed = true
	h := th.Host
	th.mu.Unlock()

	var closeErr error
	if h != nil {
		closeErr = h.Close(ctx)
	}
	rmErr := os.RemoveAll(th.dir)
	return errors.Join(closeErr, rmErr)
}

// ToolResultsFromMessages extracts ordered ToolResultText entries from transcript messages.
func ToolResultsFromMessages(messages []ai.RoleMessage) []ToolResultText {
	var out []ToolResultText
	for _, msg := range messages {
		tr, ok := msg.(ai.ToolResultMessage)
		if !ok {
			continue
		}
		var text string
		for _, part := range tr.Content {
			if tc, ok := part.(ai.TextContent); ok {
				text += tc.Text
			}
		}
		out = append(out, ToolResultText{
			Tool:    tr.ToolName,
			IsError: tr.IsError,
			Text:    text,
		})
	}
	return out
}

// PromptSectionsFromMessages replays system message sections (deleting nil entries).
func PromptSectionsFromMessages(messages []ai.RoleMessage) map[string]string {
	shown := make(map[string]string)
	for _, msg := range messages {
		sys, ok := msg.(*ai.SystemMessage)
		if !ok || sys == nil || len(sys.Sections) == 0 {
			continue
		}
		for _, sec := range sys.Sections {
			if sec.Value == nil {
				delete(shown, sec.Name)
			} else {
				shown[sec.Name] = *sec.Value
			}
		}
	}
	return shown
}

// EncodeToolResultJSON marshals any value cleanly for harness tool tests.
func EncodeToolResultJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

var _ = (*harness.HeldThing)(nil)
