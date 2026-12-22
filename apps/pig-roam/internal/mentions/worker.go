package mentions

import (
	"context"
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

var (
	MentionExpanders = workerRegistry[[]MentionExpanderEntry, *MentionExpanderRegistry]("expanders")
	SlashRewrites    = workerRegistry[SlashRewrite, SlashRewrite]("slash-rewrites")
)

func workerRegistry[C, V any](name string) registries.Registry[C, V] {
	r, err := registries.DefineRegistry[C, V](PluginID(name), registries.DefineRegistryOptions{Version: 1})
	if err != nil {
		panic(err)
	}
	return r
}

// Chord delivers contributions in plugin-name order. Use the contributing
// facet's identity, never a plugin name supplied inside its entry.
func composeExpanders(table registries.RegistryTable[[]MentionExpanderEntry], ctx registries.ComposeContext) (*MentionExpanderRegistry, error) {
	reg := NewMentionExpanderRegistry()
	for _, row := range table {
		for _, e := range row.Value {
			reg.Register(row.Plugin, e.Type, e.Worker)
		}
	}
	for _, r := range reg.reports {
		ctx.Report(registries.RegistryConflict{Message: r.Message, Plugins: []string{r.Winner, r.Conflict}})
	}
	return reg, nil
}

func composeRewrites(table registries.RegistryTable[SlashRewrite], ctx registries.ComposeContext) (SlashRewrite, error) {
	if len(table) == 0 {
		return nil, nil
	}
	if len(table) > 1 {
		plugins := make([]string, len(table))
		for i, row := range table {
			plugins[i] = row.Plugin
		}
		ctx.Report(registries.RegistryConflict{Message: "only one plugin rewrites a send", Plugins: plugins})
	}
	return table[0].Value, nil
}

// WorkerBindings are scoped to the worker's agents, not the person composing
// the message. At resolves the current holding on every call (nil if not ready).
type WorkerBindings struct {
	Workspaces WorkspaceLookup
	At         func(context.Context, harness.ConversationKey) (*ExpandAt, error)
}

// WorkerFacet serves the local send path and the separately admitted composer.
func WorkerFacet(bind WorkerBindings) host.Facet {
	return host.DefineFacet(func(h host.FacetHost, self host.FacetSelf) error {
		if bind.Workspaces == nil || bind.At == nil {
			return fmt.Errorf("mentions: session bindings required")
		}
		ex := base.EraseRegistry(MentionExpanders)
		slash := base.EraseRegistry(SlashRewrites)
		if err := h.Serve(ex, registries.RegistryProvider[[]MentionExpanderEntry, *MentionExpanderRegistry]{Compose: composeExpanders}.Erase(), host.ServeOptions{}); err != nil {
			return err
		}
		if err := h.Serve(slash, registries.RegistryProvider[SlashRewrite, SlashRewrite]{Compose: composeRewrites}.Erase(), host.ServeOptions{}); err != nil {
			return err
		}
		if err := self.Contribute(ex, []MentionExpanderEntry{{Type: PartyMention, Worker: PartyExpander{}}, {Type: WorkspaceMention, Worker: WorkspaceExpander{Lookup: bind.Workspaces}}}); err != nil {
			return err
		}
		prompt := durableharness.Section("mentions", func(context.Context, durable.PromptInput) (*string, error) {
			text := MentionsPromptText
			return &text, nil
		})
		extension := &durable.Extension{Name: PluginID("mentions"), Sections: []*durable.PromptSection{prompt}}
		if err := self.Contribute(base.EraseRegistry(harness.HarnessPluginsRegistry), []harness.HarnessPluginExtension{{Extension: extension}}); err != nil {
			return err
		}
		if err := h.Serve(ExpansionContract, host.LocalFactory(func(_ *delta.JsonObject, s host.Self) (contracts.MembersImplementation, error) {
			entries, rewrites := s.Registry(ex), s.Registry(slash)
			expand := func(raw delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
				args, err := durable.FromJsonValue[struct {
					Conversation harness.ConversationKey
					Text         string
					Mentions     []PlacedMention
					Deadline     base.EpochMs
				}](raw)
				if err != nil {
					return nil, err
				}
				at, err := bind.At(ctx, args.Conversation)
				if err != nil {
					return nil, err
				}
				rewrite, _ := rewrites.Value().(SlashRewrite)
				svc := ExpansionService{Expanders: entries.Value().(*MentionExpanderRegistry), Rewrite: rewrite}
				result, err := svc.Expand(ctx, args.Text, args.Mentions, args.Deadline, at)
				if err != nil {
					return nil, err
				}
				return durable.ToJsonValue(result)
			}
			return contracts.MembersImplementation{Methods: map[string]contracts.MethodFunction{"expand": expand}}, nil
		}), host.ServeOptions{}); err != nil {
			return err
		}
		admit, err := base.AdmitBySessionAccess(MentionsContract)
		if err != nil {
			return err
		}
		return h.Serve(MentionsContract, host.AdmittedFactory(func(params *delta.JsonObject, principal data.Principal, _ host.AdmittedValue, s host.Self) (contracts.MembersImplementation, error) {
			who, _ := base.ParsePrincipal(principal)
			entries := s.Registry(ex)
			conversation := harness.ConversationKey(params.Value("conversation").(string))
			check := func(raw delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
				if who.Kind != "person" {
					return nil, data.Forbidden("mentions: only people have a composer", nil)
				}
				args, err := durable.FromJsonValue[struct{ Mentions []CheckedMention }](raw)
				if err != nil {
					return nil, err
				}
				at, err := bind.At(ctx, conversation)
				if err != nil {
					return nil, err
				}
				svc := ExpansionService{Expanders: entries.Value().(*MentionExpanderRegistry)}
				available, err := svc.Check(ctx, who, args.Mentions, at)
				if err != nil {
					return nil, err
				}
				return durable.ToJsonValue(available)
			}
			return contracts.MembersImplementation{Methods: map[string]contracts.MethodFunction{"check": check}}, nil
		}), host.ServeOptions{Admit: admit})
	})
}
