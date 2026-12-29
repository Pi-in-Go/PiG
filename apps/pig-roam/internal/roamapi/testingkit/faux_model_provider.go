package testingkit

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// FauxModelProvider test plugin: contract, server, and worker facets
// (apps/p4/src/api/v1/testing/faux-model-provider/{contract,server,worker}.ts).

const (
	// FauxProviderID is the pi-ai provider id of FauxModelProvider's models.
	FauxProviderID = "faux"
	// ScriptEnv is the environment variable name carrying the JSON script array.
	ScriptEnv = "FAUX_SCRIPT"
	// CallPrefix marks a scripted answer that invokes a tool rather than returning text.
	CallPrefix = "\x01call "
)

// FauxPlugin is the name maker for pi.test-model-provider.
var FauxPlugin = roamapi.MustPlugin("pi.test-model-provider")

// FauxModelProvider is the test model provider thing kind.
var FauxModelProvider = mustFauxModelProviderKind()

func mustFauxModelProviderKind() *things.ThingKind {
	input := contracts.Obj(
		contracts.Prop("script", contracts.Opt(contracts.Arr(contracts.Str(contracts.Max(10_000))))),
	)
	k, err := FauxPlugin.Thing("faux", things.ThingDeclaration{
		Version: 1,
		Makers:  things.MakersPeople,
		Input:   &input,
	})
	if err != nil {
		panic(err)
	}
	return k
}

// FauxModels lists the two faux model definitions provided by FauxModelProvider:
// "faux-1" (plain) and "faux-thinking" (reasoning).
var FauxModels = []ai.FauxModelDefinition{
	makeFauxModel("faux-1", false),
	makeFauxModel("faux-thinking", true),
}

func makeFauxModel(id string, reasoning bool) ai.FauxModelDefinition {
	return ai.FauxModelDefinition{
		ID:            id,
		Name:          id,
		Reasoning:     reasoning,
		Input:         []string{"text", "image"},
		Cost:          &ai.ModelCost{Input: 0, Output: 0, CacheRead: 0, CacheWrite: 0},
		ContextWindow: 128_000,
		MaxTokens:     16_384,
	}
}

// CallAnswer builds a scripted answer that produces a tool call for tool with args.
func CallAnswer(tool string, args map[string]any) string {
	b, err := json.Marshal(args)
	if err != nil {
		return CallPrefix + tool + " {}"
	}
	return CallPrefix + tool + " " + string(b)
}

// FauxScriptStore stores per-thing scripts for FauxModelProvider.
type FauxScriptStore struct {
	mu      sync.RWMutex
	scripts map[roamapi.ThingID][]string
}

// NewFauxScriptStore creates an in-memory FauxScriptStore.
func NewFauxScriptStore() *FauxScriptStore {
	return &FauxScriptStore{scripts: make(map[roamapi.ThingID][]string)}
}

// Put stores script for thing (defaulting to ["ok"] if empty).
func (s *FauxScriptStore) Put(thing roamapi.ThingID, script []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(script) == 0 {
		s.scripts[thing] = []string{"ok"}
		return
	}
	cp := make([]string, len(script))
	copy(cp, script)
	s.scripts[thing] = cp
}

// Get returns the script for thing (or ["ok"] if absent).
func (s *FauxScriptStore) Get(thing roamapi.ThingID) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sc := s.scripts[thing]
	if len(sc) == 0 {
		return []string{"ok"}
	}
	cp := make([]string, len(sc))
	copy(cp, sc)
	return cp
}

// Remove deletes the script for thing.
func (s *FauxScriptStore) Remove(thing roamapi.ThingID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.scripts, thing)
}

// FauxServerFacet creates a server facet registering FauxModelProvider on world
// and maintaining its scripts in store.
func FauxServerFacet(world *things.World, store *FauxScriptStore) host.Facet {
	if store == nil {
		store = NewFauxScriptStore()
	}
	return roamapi.DefineFacet(func(_ host.FacetHost, _ host.FacetSelf) error {
		if world != nil {
			world.RegisterKind(FauxModelProvider, &things.KindHookSet{
				Making: func(thingID string, _ string, input any) error {
					var script []string
					if m, ok := input.(map[string]any); ok {
						if raw, ok := m["script"].([]any); ok {
							for _, item := range raw {
								if s, ok := item.(string); ok {
									script = append(script, s)
								}
							}
						}
					}
					store.Put(roamapi.ThingID(thingID), script)
					return nil
				},
				Deleted: func(thingID string) error {
					store.Remove(roamapi.ThingID(thingID))
					return nil
				},
			})
		}
		return nil
	})
}

// FauxAuthorize returns the simulated ModelProviderV1.authorize payload carrying ScriptEnv.
func FauxAuthorize(store *FauxScriptStore, thing roamapi.ThingID) (map[string]string, error) {
	script := store.Get(thing)
	raw, err := json.Marshal(script)
	if err != nil {
		return nil, err
	}
	return map[string]string{ScriptEnv: string(raw)}, nil
}

// FauxSignInAgain always returns an invalid/args ChordError matching upstream.
func FauxSignInAgain() error {
	return data.Invalid(data.ReasonArgs, "pi.test-model-provider: nothing to sign in to")
}

// Scripted creates an ai.FauxProviderHandle answering each request from the ScriptEnv
// JSON array (repeating the last entry once exhausted).
func Scripted(env map[string]string) *ai.FauxProviderHandle {
	faux := ai.NewFauxProvider(ai.FauxConfig{
		ProviderID: FauxProviderID,
		Models:     FauxModels,
	})
	rawScript := `["ok"]`
	if env != nil && env[ScriptEnv] != "" {
		rawScript = env[ScriptEnv]
	}
	var script []string
	if err := json.Unmarshal([]byte(rawScript), &script); err != nil || len(script) == 0 {
		script = []string{"ok"}
	}
	steps := make([]ai.FauxResponseStep, 0, len(script)+1)
	for _, ans := range script {
		steps = append(steps, ai.FauxStaticStep(ResponseOf(ans)))
	}
	last := AnswerOf(script[len(script)-1])
	steps = append(steps, ai.FauxFactoryStep(func(_ ai.TranscriptContext, _ ai.StreamOptions, _ *ai.FauxProviderState, _ *ai.Model) (ai.AssistantMessage, error) {
		return last, nil
	}))
	faux.SetResponses(steps)
	return faux
}

// ResponseOf converts a scripted response string into an ai.FauxResponse.
func ResponseOf(answer string) ai.FauxResponse {
	if !strings.HasPrefix(answer, CallPrefix) {
		return ai.FauxResponse{
			Content: []ai.FauxContentBlock{ai.FauxText(answer)},
		}
	}
	rest := answer[len(CallPrefix):]
	space := strings.IndexByte(rest, ' ')
	if space < 0 {
		return ai.FauxResponse{
			Content:    []ai.FauxContentBlock{ai.FauxToolCall(rest, map[string]any{}, nil)},
			StopReason: string(ai.StopReasonToolUse),
		}
	}
	toolName := rest[:space]
	var args map[string]any
	if err := json.Unmarshal([]byte(rest[space+1:]), &args); err != nil || args == nil {
		args = map[string]any{}
	}
	return ai.FauxResponse{
		Content:    []ai.FauxContentBlock{ai.FauxToolCall(toolName, args, nil)},
		StopReason: string(ai.StopReasonToolUse),
	}
}

// AnswerOf converts a scripted response string into an ai.AssistantMessage.
func AnswerOf(answer string) ai.AssistantMessage {
	return ResponseOf(answer).AssistantMessage()
}

// ScriptedStream invokes Scripted for a single turn with context.Context.
func ScriptedStream(ctx context.Context, env map[string]string, model *ai.Model, transcript ai.TranscriptContext) (*ai.AssistantMessageEventStream, error) {
	if model == nil {
		return nil, fmt.Errorf("scripted: nil model")
	}
	h := Scripted(env)
	defer h.Unregister()
	return h.Stream(ctx, transcript, ai.StreamOptions{})
}
