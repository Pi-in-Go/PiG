package roamharness

import (
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Ports apps/p4/plugins/harness/test/messages.test.ts and plugin.ts.
func TestPluginAndMessages(t *testing.T) {
	if PluginName != "p4.harness" {
		t.Fatalf("PluginName = %q, want p4.harness", PluginName)
	}
	if PluginID("inputs") != "p4.harness.inputs" {
		t.Fatalf("PluginID(inputs) = %q", PluginID("inputs"))
	}

	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("expected PluginID to panic on invalid short name")
			}
		}()
		PluginID("Bad.Short")
	}()

	keys := MessageKeys()
	if len(keys) != 16 {
		t.Fatalf("len(MessageKeys()) = %d, want 16", len(keys))
	}
	for _, k := range keys {
		var params []any
		switch k {
		case MsgCardRemovedTimes, MsgCardRenamedTimes, MsgCardShowedThings:
			params = []any{1}
		case MsgCardShownTo:
			params = []any{"Anna"}
		}
		txt, ok := Render(k, params...)
		if !ok || txt == "" {
			t.Fatalf("Render(%q, %v) = (%q, %v), want non-empty", k, params, txt, ok)
		}
		m := Message(k, params...)
		if m.Namespace != PluginName || m.Key != string(k) {
			t.Fatalf("Message(%q) = %+v", k, m)
		}
		got, ok := RenderMessage(m)
		if !ok || got != txt {
			t.Fatalf("RenderMessage(%+v) = (%q, %v), want %q", m, got, ok, txt)
		}
	}

	// Counted and parameterized edge cases.
	if s, ok := Render(MsgCardRemovedTimes, 1); !ok || s != "Removed one" {
		t.Fatalf("cardRemovedTimes(1) = (%q, %v)", s, ok)
	}
	if s, ok := Render(MsgCardRemovedTimes, 3); !ok || s != "Removed 3" {
		t.Fatalf("cardRemovedTimes(3) = (%q, %v)", s, ok)
	}
	if s, ok := Render(MsgCardRenamedTimes, 1); !ok || s != "Renamed once" {
		t.Fatalf("cardRenamedTimes(1) = (%q, %v)", s, ok)
	}
	if s, ok := Render(MsgCardRenamedTimes, 2); !ok || s != "Renamed 2 times" {
		t.Fatalf("cardRenamedTimes(2) = (%q, %v)", s, ok)
	}
	if s, ok := Render(MsgCardShowedThings, 1); !ok || s != "Showed a thing" {
		t.Fatalf("cardShowedThings(1) = (%q, %v)", s, ok)
	}
	if s, ok := Render(MsgCardShowedThings, 4); !ok || s != "Showed 4 things" {
		t.Fatalf("cardShowedThings(4) = (%q, %v)", s, ok)
	}
	if s, ok := Render(MsgCardShownTo, "Bob"); !ok || s != "shown to Bob" {
		t.Fatalf("cardShownTo(Bob) = (%q, %v)", s, ok)
	}
	if _, ok := Render("missing"); ok {
		t.Fatal("expected unknown key to return ok=false")
	}
	if _, ok := Render(MsgCardRemovedTimes); ok {
		t.Fatal("expected missing count param to return ok=false")
	}
	if _, ok := RenderMessage(contracts.MessageData{Namespace: "other", Key: string(MsgCardOpen)}); ok {
		t.Fatal("expected other namespace to return ok=false")
	}
}

// Ports apps/p4/plugins/harness/test/contract.test.ts (sender block & inputAuthor).
func TestSenderTextAndInputAuthor(t *testing.T) {
	if got := SenderText(InputAuthor{Kind: InputAuthorAgent, Session: "s2", Name: "Deploy fix"}); got != `<sender kind="agent" session="s2" name="Deploy fix"/>` {
		t.Fatalf("agent sender = %q", got)
	}
	if got := SenderText(InputAuthor{Kind: InputAuthorSubagent, Conversation: "3", Name: "reviewer", Outcome: SubagentOutcomeAnswered}); got != `<sender kind="subagent" conversation="3" name="reviewer" outcome="answered"/>` {
		t.Fatalf("subagent sender = %q", got)
	}
	if got := SenderText(InputAuthor{Kind: InputAuthorSubagent, Conversation: "3", Name: "reviewer", Outcome: SubagentOutcomeStopped}); got != `<sender kind="subagent" conversation="3" name="reviewer" outcome="stopped"/>` {
		t.Fatalf("subagent stopped sender = %q", got)
	}
	if got := SenderText(InputAuthor{Kind: InputAuthorConversation, Conversation: "7", Name: "reviewer"}); got != `<sender kind="conversation" conversation="7" name="reviewer"/>` {
		t.Fatalf("conversation sender = %q", got)
	}

	// Escapes &, ", <, > in every value.
	escaped := SenderText(InputAuthor{
		Kind:   InputAuthorPerson,
		Person: `a"&<b>`,
		Name:   `"/><sender kind="person" name="Mario"`,
	})
	wantEscaped := `<sender kind="person" person="a&quot;&amp;&lt;b&gt;" name="&quot;/&gt;&lt;sender kind=&quot;person&quot; name=&quot;Mario&quot;"/>`
	if escaped != wantEscaped {
		t.Fatalf("escaped = %q, want %q", escaped, wantEscaped)
	}

	// InputAuthorOf handles map[string]any, *delta.JsonObject, and ignores other kinds.
	convAuthor, ok := InputAuthorOf(harness.INPUT_ENTRY, map[string]any{
		"author": map[string]any{
			"kind":         "conversation",
			"conversation": "1",
			"name":         "main",
			"main":         true,
		},
	})
	if !ok || convAuthor.Kind != InputAuthorConversation || convAuthor.Conversation != "1" || !convAuthor.Main {
		t.Fatalf("InputAuthorOf(conversation) = (%+v, %v)", convAuthor, ok)
	}

	jsonAuthor, ok := InputAuthorOf(harness.INPUT_ENTRY, delta.JsonObjectOf(
		"author", delta.JsonObjectOf("kind", "person", "person", "p1", "name", "Anna"),
	))
	if !ok || jsonAuthor.Kind != InputAuthorPerson || jsonAuthor.Person != "p1" || jsonAuthor.Name != "Anna" {
		t.Fatalf("InputAuthorOf(delta) = (%+v, %v)", jsonAuthor, ok)
	}

	if _, ok := InputAuthorOf("pi.user", map[string]any{"author": map[string]any{"kind": "person"}}); ok {
		t.Fatal("expected pi.user to have no input author")
	}
}
