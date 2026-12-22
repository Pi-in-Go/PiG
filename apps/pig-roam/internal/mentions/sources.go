package mentions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/google/uuid"
)

// Mention sources, worker expanders, and sent-value inversion ported from:
// - apps/p4/plugins/mentions/party.ts
// - apps/p4/plugins/mentions/workspace.ts
// - apps/p4/plugins/mentions/workspace-web.ts
// - apps/p4/plugins/mentions/things-type.ts
// - apps/p4/plugins/mentions/things-web.ts
// - apps/p4/plugins/mentions/sent-value.ts

// PartyExpander implements MentionTypeWorker for PartyMention (party.ts).
type PartyExpander struct{}

// Available always returns readable for PartyMention (party.ts:14).
func (PartyExpander) Available(_ context.Context, _ delta.JsonValue, _ ExpandAt) (Availability, error) {
	return Availability{Kind: AvailabilityReadable}, nil
}

// Expand expands a person or agent party mention (party.ts:15).
func (PartyExpander) Expand(_ context.Context, raw delta.JsonValue, at ExpandAt, _ Budget) (Expanded, error) {
	subj, err := decodePartySubject(raw)
	if err != nil {
		return Expanded{}, err
	}
	if subj.Kind == "person" {
		return Expanded{
			Kind:       ExpandedOK,
			Attributes: []Attribute{{Name: "person", Value: string(subj.Person)}},
		}, nil
	}
	own := at.Objects != nil && string(subj.Session) == string(at.Objects.SessionWorkspace())
	msg := "Another session's agent."
	if own {
		msg = "You: this session's agent."
	}
	return Expanded{
		Kind:       ExpandedOK,
		Attributes: []Attribute{{Name: "session", Value: string(subj.Session)}},
		Content:    []ContentBlock{TextBlock(msg)},
	}, nil
}

func decodePartySubject(raw delta.JsonValue) (PartySubject, error) {
	b, err := json.Marshal(raw)
	if err != nil {
		return PartySubject{}, err
	}
	var s PartySubject
	if err := json.Unmarshal(b, &s); err != nil {
		return PartySubject{}, err
	}
	return s, nil
}

// WorkspaceDefaults describes the session defaults in effect at a workspace for WorkspaceExpander.
type WorkspaceDefaults struct {
	Kind     string // "none", "unread", "read"
	Location *harness.Location
	Model    *harness.ModelChoice
}

// WorkspaceLookup provides agent-scoped workspace inspection to WorkspaceExpander.
type WorkspaceLookup interface {
	PathTo(ctx context.Context, workspace base.WorkspaceId) ([]things.PathRow, error)
	DefaultsAt(ctx context.Context, workspace base.WorkspaceId) (*WorkspaceDefaults, error)
	MachineName(ctx context.Context, workspace base.WorkspaceId, machine base.ThingId) (string, error)
}

// WorkspaceExpander implements MentionTypeWorker for WorkspaceMention (workspace.ts).
type WorkspaceExpander struct {
	Lookup WorkspaceLookup
}

const workspaceNoRoleReason = "this session's agents have no role in this workspace; a person can give them one"

// Available checks whether the agents have a role in the mentioned workspace (workspace.ts:43).
func (w WorkspaceExpander) Available(ctx context.Context, raw delta.JsonValue, _ ExpandAt) (Availability, error) {
	subj, err := decodeWorkspaceSubject(raw)
	if err != nil {
		return Availability{Kind: AvailabilityUnavailable}, err
	}
	path, err := w.Lookup.PathTo(ctx, subj.Workspace)
	if err != nil {
		var ce *data.ChordError
		if errors.As(err, &ce) && ce.Code == data.CodeForbidden {
			return Availability{Kind: AvailabilityUnavailable}, nil
		}
		return Availability{Kind: AvailabilityUnavailable}, err
	}
	if len(path) == 0 {
		return Availability{Kind: AvailabilityUnavailable}, nil
	}
	return Availability{Kind: AvailabilityReadable}, nil
}

// Expand expands a workspace mention with its path, defaults, and location move tool hint (workspace.ts:45).
func (w WorkspaceExpander) Expand(ctx context.Context, raw delta.JsonValue, _ ExpandAt, _ Budget) (Expanded, error) {
	subj, err := decodeWorkspaceSubject(raw)
	if err != nil {
		return Expanded{}, err
	}
	path, err := w.Lookup.PathTo(ctx, subj.Workspace)
	if err != nil {
		var ce *data.ChordError
		if errors.As(err, &ce) && ce.Code == data.CodeForbidden {
			return Expanded{Kind: ExpandedUnavailable, Reason: workspaceNoRoleReason}, nil
		}
		return Expanded{}, err
	}
	if len(path) == 0 {
		return Expanded{Kind: ExpandedUnavailable, Reason: workspaceNoRoleReason}, nil
	}
	place := path[len(path)-1]
	defaults, err := w.Lookup.DefaultsAt(ctx, subj.Workspace)
	if err != nil {
		var ce *data.ChordError
		if errors.As(err, &ce) && ce.Code == data.CodeForbidden {
			return Expanded{Kind: ExpandedUnavailable, Reason: workspaceNoRoleReason}, nil
		}
		return Expanded{}, err
	}
	if defaults == nil {
		return Expanded{Kind: ExpandedUnavailable, Reason: workspaceNoRoleReason}, nil
	}

	lines := []string{
		fmt.Sprintf("Workspace %q (%s), a %s.", place.Name, subj.Workspace, AgentKind(place.Kind)),
	}
	defLines, err := w.defaultsText(ctx, subj.Workspace, *defaults)
	if err != nil {
		return Expanded{}, err
	}
	lines = append(lines, defLines...)
	lines = append(lines, fmt.Sprintf(`Its things: %s({ workspace: %q }).`, AgentTool("p4.workspace", "things"), subj.Workspace))

	pathNames := make([]string, len(path))
	for i, row := range path {
		pathNames[i] = row.Name
	}
	return Expanded{
		Kind: ExpandedOK,
		Attributes: []Attribute{
			{Name: "workspace", Value: string(subj.Workspace)},
			{Name: "kind", Value: AgentKind(place.Kind)},
			{Name: "name", Value: place.Name},
			{Name: "path", Value: strings.Join(pathNames, " › ")},
		},
		Content: []ContentBlock{TextBlock(strings.Join(lines, "\n"))},
	}, nil
}

func (w WorkspaceExpander) defaultsText(ctx context.Context, workspace base.WorkspaceId, at WorkspaceDefaults) ([]string, error) {
	switch at.Kind {
	case "none", "":
		return []string{"No session defaults are in effect there: a session made there starts in This device's home folder."}, nil
	case "unread":
		return []string{"Its session defaults are not yours to read."}, nil
	}
	chosen := "no model set"
	if at.Model != nil {
		chosen = fmt.Sprintf("model %s (provider %s), thinking %s", at.Model.Model, at.Model.Provider, at.Model.Thinking)
	}
	if at.Location == nil {
		return []string{fmt.Sprintf("A session made there starts in This device's home folder, with %s (its session defaults).", chosen)}, nil
	}
	name, err := w.Lookup.MachineName(ctx, workspace, at.Location.Machine)
	if err != nil {
		var ce *data.ChordError
		if !errors.As(err, &ce) || ce.Code != data.CodeForbidden {
			return nil, err
		}
		name = ""
	}
	machineDesc := fmt.Sprintf("machine %s", at.Location.Machine)
	if name != "" {
		machineDesc = fmt.Sprintf("%q (machine %s)", name, at.Location.Machine)
	}
	return []string{
		fmt.Sprintf("A session made there starts in folder %s on %s, with %s (its session defaults).", at.Location.Folder, machineDesc, chosen),
		fmt.Sprintf(`To work in its folder: %s({ location: { machine: %q, folder: %q } }).`, AgentTool("p4.sessions.session", "edit"), at.Location.Machine, at.Location.Folder),
	}, nil
}

func decodeWorkspaceSubject(raw delta.JsonValue) (WorkspaceSubject, error) {
	b, err := json.Marshal(raw)
	if err != nil {
		return WorkspaceSubject{}, err
	}
	var s WorkspaceSubject
	if err := json.Unmarshal(b, &s); err != nil {
		return WorkspaceSubject{}, err
	}
	return s, nil
}

// ThingMentionOpener opens a thing as the session's agents (things-type.ts).
type ThingMentionOpener interface {
	OpenThing(ctx context.Context, kind string, thing base.ThingId) (grantedTicks []string, expand func(ctx context.Context, budget Budget) (Expanded, error), err error)
}

// NewThingMentionWorker creates a MentionTypeWorker for a thing kind (things-type.ts:54).
func NewThingMentionWorker(kindName string, opener ThingMentionOpener, customExpand func(ctx context.Context, thing base.ThingId, budget Budget) (Expanded, error)) MentionTypeWorker {
	return thingMentionWorker{
		kindName:     kindName,
		opener:       opener,
		customExpand: customExpand,
	}
}

type thingMentionWorker struct {
	kindName     string
	opener       ThingMentionOpener
	customExpand func(ctx context.Context, thing base.ThingId, budget Budget) (Expanded, error)
}

func (t thingMentionWorker) open(ctx context.Context, raw delta.JsonValue) (ThingSubject, bool, error) {
	b, err := json.Marshal(raw)
	if err != nil {
		return ThingSubject{}, false, err
	}
	var subj ThingSubject
	if err := json.Unmarshal(b, &subj); err != nil {
		return ThingSubject{}, false, err
	}
	ticks, _, err := t.opener.OpenThing(ctx, t.kindName, subj.Thing)
	if err != nil {
		var ce *data.ChordError
		if errors.As(err, &ce) && ce.Code == data.CodeForbidden {
			return subj, false, nil
		}
		return subj, false, err
	}
	return subj, len(ticks) > 0, nil
}

func (t thingMentionWorker) Available(ctx context.Context, raw delta.JsonValue, _ ExpandAt) (Availability, error) {
	_, ok, err := t.open(ctx, raw)
	if err != nil || !ok {
		return Availability{Kind: AvailabilityUnavailable}, err
	}
	return Availability{Kind: AvailabilityReadable}, nil
}

func (t thingMentionWorker) Expand(ctx context.Context, raw delta.JsonValue, _ ExpandAt, budget Budget) (Expanded, error) {
	subj, ok, err := t.open(ctx, raw)
	if err != nil {
		return Expanded{}, err
	}
	if !ok {
		return Expanded{Kind: ExpandedUnavailable}, nil
	}
	attrs := []Attribute{
		{Name: "kind", Value: AgentKind(t.kindName)},
		{Name: "thing", Value: string(subj.Thing)},
	}
	if t.customExpand == nil {
		return Expanded{
			Kind:       ExpandedOK,
			Attributes: attrs,
			Content:    []ContentBlock{TextBlock(fmt.Sprintf("A thing of kind %s, id %s.", AgentKind(t.kindName), subj.Thing))},
		}, nil
	}
	res, err := t.customExpand(ctx, subj.Thing, budget)
	if err != nil {
		return Expanded{}, err
	}
	if res.Kind == ExpandedUnavailable {
		return Expanded{Kind: ExpandedUnavailable}, nil
	}
	res.Attributes = attrs
	return res, nil
}

// RowsByKind splits thing list rows by kind, filtering to named, non-hidden rows the caller is let in on
// (apps/p4/plugins/mentions/things-web.ts:84).
func RowsByKind(rows []things.ThingListRow) map[string][]things.ThingListRow {
	split := make(map[string][]things.ThingListRow)
	for _, row := range rows {
		if len(row.Ticks) == 0 || row.Hidden || row.Name == "" {
			continue
		}
		split[row.Kind] = append(split[row.Kind], row)
	}
	return split
}

// RowsOfKind returns mentionable rows of kind from rows (things-web.ts:84).
func RowsOfKind(rows []things.ThingListRow, kind string) []things.ThingListRow {
	return RowsByKind(rows)[kind]
}

// Place is a workspace candidate offered by the workspace mention source (workspace-web.ts:46).
type Place struct {
	Workspace base.WorkspaceId
	Label     string
	Hint      string
	Icon      string
}

// RolePlaceRow describes a workspace row with its ancestry path from root down to itself.
type RolePlaceRow struct {
	Workspace base.WorkspaceId
	Kind      base.KindName
	Name      string
	Path      []things.PathRow
}

// PlacesOf maps RolePlaceRows to Places using placeName(kind, name) and iconOf(kind) (workspace-web.ts:97).
func PlacesOf(rows []RolePlaceRow, placeName func(kind base.KindName, name string) string, iconOf func(kind base.KindName) string) []Place {
	out := make([]Place, 0, len(rows))
	for _, row := range rows {
		var above []string
		if len(row.Path) > 2 {
			for _, step := range row.Path[1 : len(row.Path)-1] {
				above = append(above, step.Name)
			}
		}
		label := row.Name
		if placeName != nil {
			label = placeName(row.Kind, row.Name)
		}
		icon := ""
		if iconOf != nil {
			icon = iconOf(row.Kind)
		}
		out = append(out, Place{
			Workspace: row.Workspace,
			Label:     label,
			Hint:      strings.Join(above, " › "),
			Icon:      icon,
		})
	}
	return out
}

// WorkspaceMatchMin is the lowest rank score a typed workspace query lists (substring/word/prefix = 50+)
// (workspace-web.ts:118).
const WorkspaceMatchMin = 50

// MatchingPlaces filters and ranks places for query, excluding own (workspace-web.ts:124).
func MatchingPlaces(places []Place, query string, own base.WorkspaceId) []SourceItem {
	bare := strings.TrimSpace(query) == ""
	var items []SourceItem
	for _, p := range places {
		if p.Workspace == own {
			continue
		}
		score := RankLabel(query, p.Label)
		if !bare && score < WorkspaceMatchMin {
			continue
		}
		items = append(items, SourceItem{
			Key:     string(p.Workspace),
			Subject: delta.JsonObjectOf("workspace", string(p.Workspace)),
			Label:   p.Label,
			Hint:    p.Hint,
			Icon:    p.Icon,
			Score:   float64(score),
		})
	}
	return TopItems(items)
}

// ComposerSegment is either a plain string or a MentionChip in a composer value (sent-value.ts:13).
type ComposerSegment struct {
	Text string       `json:"text,omitempty"`
	Chip *MentionChip `json:"chip,omitempty"`
}

// SentValue converts a stored input's said text and SentMentions back into composer segments
// (sent-value.ts:13). Offsets in SentMention are UTF-16 code unit indices matching upstream.
func SentValue(entryKind, saidText string, mentions []SentMention) ([]ComposerSegment, bool) {
	if entryKind != harness.INPUT_ENTRY {
		return nil, false
	}
	var out []ComposerSegment
	from := 0
	for _, m := range mentions {
		startByte, ok1 := utf16OffsetToByte(saidText, m.At)
		endByte, ok2 := utf16OffsetToByte(saidText, m.End)
		if !ok1 || !ok2 || startByte < from || endByte < startByte || saidText[startByte:endByte] != "@"+m.Label {
			continue
		}
		if startByte > from {
			out = append(out, ComposerSegment{Text: saidText[from:startByte]})
		}
		out = append(out, ComposerSegment{
			Chip: &MentionChip{
				Kind:    "mention",
				ID:      uuid.NewString(),
				Label:   m.Label,
				Type:    m.Type,
				Subject: m.Subject,
			},
		})
		from = endByte
	}
	if from < len(saidText) {
		out = append(out, ComposerSegment{Text: saidText[from:]})
	}
	return out, true
}

func utf16OffsetToByte(s string, target int) (int, bool) {
	if target < 0 {
		return 0, false
	}
	if target == 0 {
		return 0, true
	}
	u16 := 0
	for i, r := range s {
		if u16 == target {
			return i, true
		}
		if u16 > target {
			return 0, false
		}
		if r >= 0x10000 {
			u16 += 2
		} else {
			u16++
		}
	}
	if u16 == target {
		return len(s), true
	}
	return 0, false
}
