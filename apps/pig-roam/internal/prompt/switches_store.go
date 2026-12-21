package prompt

import (
	"context"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// Ported from apps/p4/plugins/prompt/switches-store.ts.

type switchesStoreDef struct {
	doc   *documents.DocumentDefinition
	store *contracts.Contract
}

func defineSwitchesStore(
	short string,
	idSchema contracts.Schema,
	switchesSchema contracts.Schema,
	someSwitchesSchema contracts.Schema,
) switchesStoreDef {
	doc := mustDefineDocument(PluginID(short), documents.DocumentOptions{
		Schema:  switchesSchema,
		Version: 1,
		Keyed:   true,
		Persist: true,
		Initial: func() *delta.JsonObject {
			return delta.JsonObjectOf("user", true, "project", true)
		},
		CheckpointWhen: func(*delta.JsonObject, []delta.Op, documents.CheckpointInfo) bool {
			return true
		},
	})
	st := mustLocalContract(PluginID(short+"-store"), contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("switches", contracts.Keyed(switchesSchema)),
			contracts.Mem("set", contracts.NewMethod(contracts.Obj(
				contracts.Prop("thing", idSchema),
				contracts.Prop("switches", someSwitchesSchema),
			))),
			contracts.Mem("clear", contracts.NewMethod(contracts.Obj(
				contracts.Prop("thing", idSchema),
			))),
		},
	})
	return switchesStoreDef{doc: doc, store: st}
}

var (
	skillsStoreDef    = defineSwitchesStore("skills", SkillsIDSchema, SkillsSwitchesSchema, SomeSkillsSwitchesSchema)
	templatesStoreDef = defineSwitchesStore("templates", TemplatesIDSchema, TemplatesSwitchesSchema, SomeTemplatesSwitchesSchema)

	// SkillsDoc is the persisted keyed Chord document `pi.prompt.skills` v1.
	SkillsDoc = skillsStoreDef.doc
	// SkillsStore is the local Chord contract `pi.prompt.skills-store` v1 (switches-store.ts:75).
	SkillsStore = skillsStoreDef.store

	// TemplatesDoc is the persisted keyed Chord document `pi.prompt.templates` v1.
	TemplatesDoc = templatesStoreDef.doc
	// TemplatesStore is the local Chord contract `pi.prompt.templates-store` v1 (switches-store.ts:78).
	TemplatesStore = templatesStoreDef.store
)

// ServeSwitchesKinds serves both SkillsStore and TemplatesStore on h (switches-store.ts:81-84).
func ServeSwitchesKinds(h host.FacetHost) error {
	if err := serveOneSwitchesStore(h, skillsStoreDef); err != nil {
		return err
	}
	return serveOneSwitchesStore(h, templatesStoreDef)
}

func serveOneSwitchesStore(h host.FacetHost, def switchesStoreDef) error {
	return h.Serve(
		def.store,
		host.LocalFactory(func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			switches := self.Document(def.doc).(*documents.Keyed)
			return contracts.MembersImplementation{
				Keyed: map[string]contracts.KeyedWatchable[delta.JsonValue]{
					"switches": host.ExposeKeyed(switches),
				},
				Methods: map[string]contracts.MethodFunction{
					"set": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "prompt: switches set requires object arguments")
						}
						thing, ok := obj.Value("thing").(string)
						if !ok || thing == "" {
							return nil, data.Invalid("args", "prompt: switches set requires thing id")
						}
						given, ok := obj.Value("switches").(*delta.JsonObject)
						if !ok || given == nil {
							return nil, data.Invalid("args", "prompt: switches set requires switches object")
						}
						_, err := switches.Change(ctx, thing, func(draft *delta.Object) (any, error) {
							if v, exists := given.Get("user"); exists {
								b, ok := v.(bool)
								if !ok {
									return nil, data.Invalid("args", "prompt: user must be boolean")
								}
								if err := draft.Set("user", b); err != nil {
									return nil, err
								}
							}
							if v, exists := given.Get("project"); exists {
								b, ok := v.(bool)
								if !ok {
									return nil, data.Invalid("args", "prompt: project must be boolean")
								}
								if err := draft.Set("project", b); err != nil {
									return nil, err
								}
							}
							return nil, nil
						})
						return nil, err
					},
					"clear": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, ok := args.(*delta.JsonObject)
						if !ok || obj == nil {
							return nil, data.Invalid("args", "prompt: switches clear requires object arguments")
						}
						thing, ok := obj.Value("thing").(string)
						if !ok || thing == "" {
							return nil, data.Invalid("args", "prompt: switches clear requires thing id")
						}
						return nil, switches.Retire(ctx, thing)
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

// SwitchesStoreClient wraps a Chord *host.Reference to SkillsStore or TemplatesStore.
type SwitchesStoreClient struct {
	ref *host.Reference
}

// NewSwitchesStoreClient wraps a *host.Reference obtained from host.Get(ctx, SkillsStore|TemplatesStore, ...).
func NewSwitchesStoreClient(ref *host.Reference) *SwitchesStoreClient {
	return &SwitchesStoreClient{ref: ref}
}

// Ref returns the underlying Chord reference.
func (c *SwitchesStoreClient) Ref() *host.Reference { return c.ref }

// Release releases the underlying Chord reference.
func (c *SwitchesStoreClient) Release() {
	if c != nil && c.ref != nil {
		c.ref.Release()
	}
}

// Get reads the stored switches for thing; returns (zero, false, nil) until first written.
func (c *SwitchesStoreClient) Get(ctx context.Context, thing string) (Switches, bool, error) {
	val, found, err := c.ref.Keyed("switches").Get(ctx, thing)
	if err != nil || !found {
		return Switches{}, false, err
	}
	return decodeTwoSwitches(val), true, nil
}

// Switches reads the effective switches for thing, defaulting to {User: true, Project: true} when absent.
func (c *SwitchesStoreClient) Switches(ctx context.Context, thing string) (Switches, error) {
	sw, found, err := c.Get(ctx, thing)
	if err != nil {
		return Switches{}, err
	}
	if !found {
		return Switches{User: true, Project: true}, nil
	}
	return sw, nil
}

// Set updates the non-nil switches of thing; unspecified switches stay unchanged.
func (c *SwitchesStoreClient) Set(ctx context.Context, thing string, given SomeSwitches) error {
	swObj := delta.NewJsonObject(2)
	if given.User != nil {
		swObj.Set("user", *given.User)
	}
	if given.Project != nil {
		swObj.Set("project", *given.Project)
	}
	_, err := c.ref.Call("set", delta.JsonObjectOf(
		"thing", thing,
		"switches", swObj,
	), ctx)
	return err
}

// Clear removes thing's stored switches. Safe to repeat.
func (c *SwitchesStoreClient) Clear(ctx context.Context, thing string) error {
	_, err := c.ref.Call("clear", delta.JsonObjectOf("thing", thing), ctx)
	return err
}

func decodeTwoSwitches(v delta.JsonValue) Switches {
	sw := Switches{User: true, Project: true}
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		return sw
	}
	if b, ok := obj.Value("user").(bool); ok {
		sw.User = b
	}
	if b, ok := obj.Value("project").(bool); ok {
		sw.Project = b
	}
	return sw
}
