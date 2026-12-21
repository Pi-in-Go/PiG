package prompt

import (
	"context"
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// Ported from apps/p4/plugins/prompt/store.ts.

// InstructionsValueSchema is the stored shape of one instructions thing's document (store.ts:10).
var InstructionsValueSchema = contracts.Obj(contracts.Prop("text", InstructionsTextSchema))

// InstructionsTextsDoc is the persisted keyed Chord document `pi.prompt.texts` v1 (store.ts:13-22).
var InstructionsTextsDoc = mustDefineDocument(PluginID("texts"), documents.DocumentOptions{
	Schema:  InstructionsValueSchema,
	Version: 1,
	Keyed:   true,
	Persist: true,
	Initial: func() *delta.JsonObject {
		return delta.JsonObjectOf("text", "")
	},
	CheckpointWhen: func(*delta.JsonObject, []delta.Op, documents.CheckpointInfo) bool {
		return true
	},
})

// PromptStore is the local Chord contract `pi.prompt.store` v1 (store.ts:25-39).
var PromptStore = mustLocalContract(PluginID("store"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("instructions", contracts.Keyed(InstructionsValueSchema)),
		contracts.Mem("set", contracts.NewMethod(contracts.Obj(
			contracts.Prop("thing", InstructionsIDSchema),
			contracts.Prop("text", InstructionsTextSchema),
		))),
		contracts.Mem("clear", contracts.NewMethod(contracts.Obj(
			contracts.Prop("thing", InstructionsIDSchema),
		))),
	},
})

// ServeStore serves PromptStore (`pi.prompt.store`) on h (store.ts:42-63).
func ServeStore(h host.FacetHost) error {
	return h.Serve(
		PromptStore,
		host.LocalFactory(func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			instructions := self.Document(InstructionsTextsDoc).(*documents.Keyed)
			return contracts.MembersImplementation{
				Keyed: map[string]contracts.KeyedWatchable[delta.JsonValue]{
					"instructions": host.ExposeKeyed(instructions),
				},
				Methods: map[string]contracts.MethodFunction{
					"set": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "prompt: set requires object arguments")
						}
						thing, ok := obj.Value("thing").(string)
						if !ok || thing == "" {
							return nil, data.Invalid("args", "prompt: set requires thing id")
						}
						text, ok := obj.Value("text").(string)
						if !ok {
							return nil, data.Invalid("args", "prompt: set requires string text")
						}
						_, err := instructions.Change(ctx, thing, func(draft *delta.Object) (any, error) {
							return nil, draft.Set("text", text)
						})
						return nil, err
					},
					"clear": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "prompt: clear requires object arguments")
						}
						thing, ok := obj.Value("thing").(string)
						if !ok || thing == "" {
							return nil, data.Invalid("args", "prompt: clear requires thing id")
						}
						return nil, instructions.Retire(ctx, thing)
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

// PromptStoreClient wraps a Chord *host.Reference to PromptStore with typed Go helpers.
type PromptStoreClient struct {
	ref *host.Reference
}

// NewPromptStoreClient wraps a *host.Reference obtained from host.Get(ctx, PromptStore, ...).
func NewPromptStoreClient(ref *host.Reference) *PromptStoreClient {
	return &PromptStoreClient{ref: ref}
}

// Ref returns the underlying Chord reference.
func (c *PromptStoreClient) Ref() *host.Reference { return c.ref }

// Release releases the underlying Chord reference.
func (c *PromptStoreClient) Release() {
	if c != nil && c.ref != nil {
		c.ref.Release()
	}
}

// Get reads the stored text for thing; returns ("", false, nil) until first written.
func (c *PromptStoreClient) Get(ctx context.Context, thing InstructionsID) (string, bool, error) {
	val, found, err := c.ref.Keyed("instructions").Get(ctx, string(thing))
	if err != nil || !found {
		return "", false, err
	}
	if obj, ok := val.(*delta.JsonObject); ok && obj != nil {
		if text, ok := obj.Value("text").(string); ok {
			return text, true, nil
		}
	}
	return "", true, nil
}

// Text reads the text for thing, defaulting to "" when absent (matching `at`).
func (c *PromptStoreClient) Text(ctx context.Context, thing InstructionsID) (string, error) {
	text, found, err := c.Get(ctx, thing)
	if err != nil {
		return "", err
	}
	if !found {
		return "", nil
	}
	return text, nil
}

// Set writes text for thing.
func (c *PromptStoreClient) Set(ctx context.Context, thing InstructionsID, text string) error {
	_, err := c.ref.Call("set", delta.JsonObjectOf(
		"thing", string(thing),
		"text", text,
	), ctx)
	return err
}

// Clear removes thing's stored text. Safe to repeat.
func (c *PromptStoreClient) Clear(ctx context.Context, thing InstructionsID) error {
	_, err := c.ref.Call("clear", delta.JsonObjectOf("thing", string(thing)), ctx)
	return err
}

func mustDefineDocument(name string, opts documents.DocumentOptions) *documents.DocumentDefinition {
	def, err := documents.DefineDocument(name, opts)
	if err != nil {
		panic(fmt.Sprintf("prompt: define document %s: %v", name, err))
	}
	return def
}
