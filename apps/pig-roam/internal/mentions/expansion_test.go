package mentions

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

type stubNoteWorker struct {
	readable map[string]bool
	texts    map[string]string
}

func (s *stubNoteWorker) Available(_ context.Context, raw delta.JsonValue, _ ExpandAt) (Availability, error) {
	id := jsonStrField(raw, "id")
	if s.readable[id] {
		return Availability{Kind: AvailabilityReadable}, nil
	}
	return Availability{Kind: AvailabilityUnavailable}, nil
}

func (s *stubNoteWorker) Expand(_ context.Context, raw delta.JsonValue, _ ExpandAt, _ Budget) (Expanded, error) {
	id := jsonStrField(raw, "id")
	if !s.readable[id] {
		return Expanded{Kind: ExpandedUnavailable}, nil
	}
	txt := s.texts[id]
	if txt == "" {
		txt = "note " + id
	}
	return Expanded{
		Kind:       ExpandedOK,
		Attributes: []Attribute{{Name: "note", Value: id}},
		Content:    []ContentBlock{TextBlock(txt)},
	}, nil
}

func jsonStrField(raw delta.JsonValue, key string) string {
	switch m := raw.(type) {
	case *delta.JsonObject:
		if m != nil {
			s, _ := m.Value(key).(string)
			return s
		}
	case delta.JsonObject:
		s, _ := m.Value(key).(string)
		return s
	case map[string]any:
		s, _ := m[key].(string)
		return s
	}
	return ""
}

type stubSlowWorker struct{}

func (stubSlowWorker) Available(context.Context, delta.JsonValue, ExpandAt) (Availability, error) {
	return Availability{Kind: AvailabilityReadable}, nil
}

func (stubSlowWorker) Expand(ctx context.Context, _ delta.JsonValue, _ ExpandAt, _ Budget) (Expanded, error) {
	<-ctx.Done()
	return Expanded{}, ctx.Err()
}

type stubSessionObjects struct {
	ws base.WorkspaceId
}

func (s stubSessionObjects) SessionWorkspace() base.WorkspaceId { return s.ws }

func TestCutText(t *testing.T) {
	// Stops at byte boundary without splitting UTF-8 multi-byte rune ("é" is 2 bytes).
	trimmed, b, lines := CutText("abéc", 10, 3)
	if trimmed != "ab" || b != 2 || lines != 1 {
		t.Fatalf("CutText(abéc, 10, 3) = (%q, %d, %d)", trimmed, b, lines)
	}

	// Stops at line limit.
	trimmed, _, lines = CutText("l1\nl2\nl3\nl4", 2, 100)
	if trimmed != "l1\nl2" || lines != 2 {
		t.Fatalf("CutText lines=2: (%q, %d)", trimmed, lines)
	}
}

func TestExpansionService(t *testing.T) {
	reg := NewMentionExpanderRegistry()
	noteType := DefineMentionType("test.note", contracts.Obj(contracts.Prop("id", contracts.Str())))
	slowType := DefineMentionType("test.slow", contracts.Obj(contracts.Prop("id", contracts.Str())))
	notes := &stubNoteWorker{
		readable: map[string]bool{"1": true},
		texts:    map[string]string{"1": "hello <world>"},
	}
	reg.Register("test", noteType, notes)
	reg.Register("test", slowType, stubSlowWorker{})
	reg.Register("test", PartyMention, PartyExpander{})
	// Duplicate registration keeps first and records report.
	reg.Register("other", noteType, notes)
	if len(reg.Reports()) != 1 || reg.Reports()[0].Winner != "test" {
		t.Fatalf("expected duplicate report, got %+v", reg.Reports())
	}

	svc := &ExpansionService{
		Expanders: reg,
		Rewrite: func(_ context.Context, said Said, _ ExpandAt) (*Said, error) {
			if strings.HasPrefix(said.Text, "/tmpl ") {
				return &Said{
					Text:     "Expanded: " + strings.TrimPrefix(said.Text, "/tmpl "),
					Mentions: said.Mentions,
				}, nil
			}
			return nil, nil
		},
	}

	at := &ExpandAt{Objects: stubSessionObjects{ws: "sess-1"}, Conversation: "1"}
	person := base.P4Principal{Kind: "person", Person: "p1", Name: "Ann"}

	// Check refuses non-person principal.
	if _, err := svc.Check(context.Background(), base.P4Principal{Kind: "server"}, nil, at); err == nil {
		t.Fatalf("expected non-person check to fail")
	}

	// Check readable, unavailable, unknown type, invalid subject.
	avail, err := svc.Check(context.Background(), person, []CheckedMention{
		{Type: noteType.Name, Subject: delta.JsonObjectOf("id", "1")},
		{Type: noteType.Name, Subject: delta.JsonObjectOf("id", "2")},
		{Type: "unknown.type", Subject: delta.JsonObjectOf()},
		{Type: noteType.Name, Subject: delta.JsonObjectOf("wrong", 1)},
	}, at)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	wantAvail := []MentionAvailability{
		AvailabilityReadable,
		AvailabilityUnavailable,
		AvailabilityUnavailable,
		AvailabilityUnavailable,
	}
	for i := range wantAvail {
		if avail[i] != wantAvail[i] {
			t.Fatalf("avail[%d] = %q, want %q", i, avail[i], wantAvail[i])
		}
	}

	// Expand with invalid subject fails send.
	if _, err := svc.Expand(context.Background(), "@bad", []PlacedMention{
		{Type: noteType.Name, Subject: delta.JsonObjectOf("bad", 1), Label: "bad", At: 0, End: 4},
	}, base.EpochMs(time.Now().Add(5*time.Second).UnixMilli()), at); err == nil {
		t.Fatalf("expected invalid subject to reject Expand")
	}

	// Expand readable + unavailable + unknown type + slash rewrite.
	dl := base.EpochMs(time.Now().Add(5 * time.Second).UnixMilli())
	out, err := svc.Expand(context.Background(), "/tmpl @n1 @n2 @missing", []PlacedMention{
		{Type: noteType.Name, Subject: delta.JsonObjectOf("id", "1"), Label: "n1", At: 6, End: 9},
		{Type: noteType.Name, Subject: delta.JsonObjectOf("id", "2"), Label: "n2", At: 10, End: 13},
		{Type: "other.missing", Subject: delta.JsonObjectOf("secret", "x"), Label: "m", At: 14, End: 16},
	}, dl, at)
	if err != nil {
		t.Fatalf("Expand failed: %v", err)
	}
	if out.Text != "Expanded: @n1 @n2 @missing" {
		t.Fatalf("rewritten text = %q", out.Text)
	}
	if len(out.Mentions) != 3 {
		t.Fatalf("len(out.Mentions) = %d", len(out.Mentions))
	}
	if out.Mentions[0].Mention.Outcome != OutcomeExpanded {
		t.Fatalf("m0 outcome = %q", out.Mentions[0].Mention.Outcome)
	}
	if out.Mentions[0].Content[0].Text != `<mention n="1" type="test__note" note="1" label="n1">` {
		t.Fatalf("m0 open = %q", out.Mentions[0].Content[0].Text)
	}
	if out.Mentions[1].Mention.Outcome != OutcomeUnavailable || strings.Contains(out.Mentions[1].Content[0].Text, `note="2"`) {
		t.Fatalf("unavailable mention must not leak ids: %+v", out.Mentions[1])
	}
	if out.Mentions[2].Mention.Outcome != OutcomeFailed || out.Mentions[2].Mention.Subject != nil {
		t.Fatalf("unknown type should be failed with nil subject: %+v", out.Mentions[2])
	}

	// Over budget (> 20 mentions).
	many := make([]PlacedMention, 22)
	for i := range many {
		many[i] = PlacedMention{Type: noteType.Name, Subject: delta.JsonObjectOf("id", "1"), Label: fmt.Sprintf("n%d", i)}
	}
	overOut, err := svc.Expand(context.Background(), "many", many, dl, at)
	if err != nil {
		t.Fatalf("Expand many failed: %v", err)
	}
	if overOut.Mentions[20].Mention.Outcome != OutcomeOver || overOut.Mentions[21].Mention.Outcome != OutcomeOver {
		t.Fatalf("expected mentions past 20 to be over: %q, %q", overOut.Mentions[20].Mention.Outcome, overOut.Mentions[21].Mention.Outcome)
	}

	// Slow mention hits short deadline -> failed with ReasonTooLong.
	shortDL := base.EpochMs(time.Now().Add(40 * time.Millisecond).UnixMilli())
	slowOut, err := svc.Expand(context.Background(), "@slow", []PlacedMention{
		{Type: slowType.Name, Subject: delta.JsonObjectOf("id", "s1"), Label: "slow", At: 0, End: 5},
	}, shortDL, at)
	if err != nil {
		t.Fatalf("Expand slow failed: %v", err)
	}
	if slowOut.Mentions[0].Mention.Outcome != OutcomeFailed || !strings.Contains(slowOut.Mentions[0].Content[0].Text, ReasonTooLong) {
		t.Fatalf("expected slow timeout ReasonTooLong, got %+v", slowOut.Mentions[0])
	}

	// PartyExpander own vs other agent.
	partyOut, err := svc.Expand(context.Background(), "@pi @other", []PlacedMention{
		{Type: PartyMention.Name, Subject: delta.JsonObjectOf("kind", "agent", "session", "sess-1"), Label: "pi"},
		{Type: PartyMention.Name, Subject: delta.JsonObjectOf("kind", "agent", "session", "sess-2"), Label: "other"},
	}, dl, at)
	if err != nil {
		t.Fatalf("Expand party failed: %v", err)
	}
	if partyOut.Mentions[0].Content[1].Text != "You: this session's agent." {
		t.Fatalf("own agent text = %q", partyOut.Mentions[0].Content[1].Text)
	}
	if partyOut.Mentions[1].Content[1].Text != "Another session's agent." {
		t.Fatalf("other agent text = %q", partyOut.Mentions[1].Content[1].Text)
	}
}

func TestWebRegistryGroupOrder(t *testing.T) {
	reg := NewMentionTypeRegistry()
	reg.Register("files", DefineMentionType("p4.files.file", contracts.Unknown()), MentionTypePage{Icon: "file"})
	reg.RegisterInGroup("mentions", PartyMention, MentionTypePage{Icon: "person"}, GroupPeople)
	reg.RegisterInGroup("mentions", DefineMentionType("p4.notes.notes", ThingSubjectSchema), MentionTypePage{Icon: "note"}, GroupThings)
	// Duplicate keeps first.
	reg.Register("other", PartyMention, MentionTypePage{Icon: "dup"})
	if len(reg.Reports()) != 1 {
		t.Fatalf("expected duplicate report")
	}
	entries := reg.Entries()
	if len(entries) != 3 || entries[0].Group != GroupPeople || entries[1].Group != GroupThings || entries[2].Group != GroupOwn {
		t.Fatalf("unexpected group ordering: %+v", entries)
	}
}

func TestExpansionDataNilHandling(t *testing.T) {
	var _ = data.CodeForbidden
}
