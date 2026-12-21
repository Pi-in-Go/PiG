package transcript

import (
	"slices"
	"testing"
)

func TestKnownMentionsUpdateAndIdentity(t *testing.T) {
	km := NewKnownMentions(MentionWhere{Workspace: "w1", Session: "s1", Conversation: "c1"})
	if km.Labels() != NoKnownMentionLabels {
		t.Fatalf("expected initial Labels() == NoKnownMentionLabels")
	}

	calls := 0
	unsub := km.Subscribe(func() { calls++ })

	// Empty update keeps NoKnownMentionLabels and notifies nobody.
	km.Update(nil, nil)
	if calls != 0 || km.Labels() != NoKnownMentionLabels {
		t.Fatalf("empty update changed labels or notified: calls=%d", calls)
	}

	people := []KnownMentionPerson{{Person: "p1", Name: "Anna"}, {Person: "p2", Name: "Anna Lee"}}
	mentions := []KnownMentionItem{{Type: "pi.files.file", Subject: "/a/deploy.md", Label: "deploy.md"}}
	km.Update(people, mentions)
	if calls != 1 {
		t.Fatalf("expected 1 notification, got %d", calls)
	}

	first := km.Labels()
	if !slices.Equal(first.Labels, []string{"deploy.md", "Anna Lee", "Anna"}) {
		t.Fatalf("expected longest-first labels, got %v", first.Labels)
	}

	// Same values keep the exact same pointer and do not notify.
	km.Update(
		[]KnownMentionPerson{{Person: "p1", Name: "Anna"}, {Person: "p2", Name: "Anna Lee"}},
		[]KnownMentionItem{{Type: "pi.files.file", Subject: "/a/deploy.md", Label: "deploy.md"}},
	)
	if calls != 1 || km.Labels() != first {
		t.Fatalf("identical update should preserve pointer and not notify")
	}

	// Input mention overrides person with the same label (newest wins).
	km.Update(people, []KnownMentionItem{{Type: "custom", Subject: "override", Label: "Anna"}})
	if calls != 2 {
		t.Fatalf("expected 2 notifications, got %d", calls)
	}
	if got := km.Labels().ByLabel["Anna"]; got.Type != "custom" || got.Subject != "override" {
		t.Fatalf("expected newest mention to override person, got %+v", got)
	}

	unsub()
	km.Update(nil, nil)
	if calls != 2 || km.Labels() != NoKnownMentionLabels {
		t.Fatalf("expected unsubscribed listener not to fire and empty update to restore NoKnownMentionLabels")
	}
}

func TestContractWebHelpers(t *testing.T) {
	kept, dups := CollectFirstByKey([]PluginContribution[EntryRendererEntry]{
		{Plugin: "z.plugin", Value: EntryRendererEntry{Kind: "k1", Name: "z"}},
		{Plugin: "a.plugin", Value: EntryRendererEntry{Kind: "k1", Name: "a"}},
		{Plugin: "b.plugin", Value: EntryRendererEntry{Kind: "k2", Name: "b"}},
	}, func(e EntryRendererEntry) string { return e.Kind })
	if len(kept) != 2 || kept[0].Plugin != "a.plugin" || kept[1].Plugin != "b.plugin" {
		t.Fatalf("unexpected kept contributions: %+v", kept)
	}
	if len(dups) != 1 || dups[0].Winner != "a.plugin" || dups[0].DuplicateBy != "z.plugin" || dups[0].Key != "k1" {
		t.Fatalf("unexpected duplicates: %+v", dups)
	}

	if !(SideOpenOptions{}).FocusOrDefault() {
		t.Fatalf("expected default FocusOrDefault == true")
	}
	f := false
	if (SideOpenOptions{Focus: &f}).FocusOrDefault() {
		t.Fatalf("expected explicit Focus=false")
	}
}
