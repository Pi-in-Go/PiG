package prompt

import (
	"context"
	"regexp"
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/durable/env"
)

// Ported from apps/p4/plugins/prompt/template-fill.ts.

// reTemplateCommand matches a said text starting with `/name` and optional arguments (template-fill.ts:31).
var reTemplateCommand = regexp.MustCompile(`^/(\S+)(?:\s+([\s\S]*))?$`)

// TemplateListLookup fetches the first-settled TemplatesList outcome for (workspace, location)
// for a single send, releasing the list when the call finishes (template-fill.ts:66-75).
type TemplateListLookup func(ctx context.Context, workspace base.WorkspaceId, loc harness.Location) (Looked[FoundTemplatesResult], error)

// TemplateRewrite returns the mentions.SlashRewrite that expands `/<template> ...` sends
// according to the nearest held TemplatesKind thing (template-fill.ts:34-48).
func TemplateRewrite(
	held harness.NativeWatchable[*harness.Holding],
	lookup TemplateListLookup,
) mentions.SlashRewrite {
	return func(ctx context.Context, said mentions.Said, at mentions.ExpandAt) (*mentions.Said, error) {
		m := reTemplateCommand.FindStringSubmatch(said.Text)
		if m == nil {
			return nil, nil
		}
		name := m[1]
		args := m[2]
		argsAt := utf16Len(said.Text) - utf16Len(args)
		// A chip in the template name itself cannot match any file name.
		for _, mention := range said.Mentions {
			if mention.At < argsAt {
				return nil, nil
			}
		}
		tmplPath, workEnv, err := templateAt(ctx, name, held, at, lookup)
		if err != nil || tmplPath == "" || workEnv == nil {
			return nil, err
		}
		text, err := workEnv.ReadTextFile(ctx, tmplPath)
		if err != nil {
			return nil, nil
		}
		rewritten := fillSaidMentions(ParseTemplateFile(text).Body, args, argsAt, said.Mentions)
		return &rewritten, nil
	}
}

func templateAt(
	ctx context.Context,
	name string,
	held harness.NativeWatchable[*harness.Holding],
	at mentions.ExpandAt,
	lookup TemplateListLookup,
) (string, env.ExecutionEnv, error) {
	switches := HeldSwitchesFromWatchable(held, TemplatesKindName)
	if switches == nil || at.Tools == nil || lookup == nil {
		return "", nil, nil
	}
	tools, err := at.Tools(ctx)
	if err != nil || tools == nil {
		return "", nil, err
	}
	var workspace base.WorkspaceId
	if at.Objects != nil {
		workspace = at.Objects.SessionWorkspace()
	}
	found, err := lookup(ctx, workspace, tools.Location)
	if err != nil {
		// No Work on the machine: no templates there for the agents.
		if ce, ok := data.IsChordError(err); ok && ce.Code == data.CodeForbidden {
			return "", nil, nil
		}
		return "", nil, err
	}
	if found.Kind != LookedFound || found.Value == nil {
		return "", nil, nil
	}
	for _, tmpl := range Offered(found.Value.Templates, *switches).Offered {
		if tmpl.Name == name {
			return tmpl.Path, tools.Env, nil
		}
	}
	return "", nil, nil
}

func fillSaidMentions(body, args string, argsAt int, placed []mentions.PlacedMention) mentions.Said {
	spans := make([]Span, len(placed))
	for i, m := range placed {
		spans[i] = Span{At: m.At - argsAt, End: m.End - argsAt}
	}
	fill := FillTemplate(body, args, spans)
	moved := make([]mentions.PlacedMention, len(placed))
	for i, m := range placed {
		at := fill.Spans[i]
		mCopy := m
		mCopy.At = at
		mCopy.End = at + (m.End - m.At)
		moved[i] = mCopy
	}
	slices.SortStableFunc(moved, func(a, b mentions.PlacedMention) int {
		if a.At < b.At {
			return -1
		}
		if a.At > b.At {
			return 1
		}
		return 0
	})
	return mentions.Said{
		Text:     fill.Text,
		Mentions: moved,
	}
}
