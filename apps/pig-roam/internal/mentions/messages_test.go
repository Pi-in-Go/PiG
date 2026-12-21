package mentions

import (
	"testing"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

func TestMessagesCatalog(t *testing.T) {
	keys := []MessageKey{
		MsgPlugin,
		MsgPeopleAndAgents,
		MsgThingsHere,
		MsgThingFrom,
		MsgPartyPerson,
		MsgPartyAgent,
		MsgMentionedPerson,
		MsgMentionedAgent,
		MsgWorkspaces,
		MsgWorkspaceMention,
	}
	for _, k := range keys {
		msg := Message(k, "A", "B")
		if msg.Namespace != PluginName {
			t.Fatalf("namespace = %q, want %q", msg.Namespace, PluginName)
		}
		rendered := RenderMessage(msg)
		if rendered == "" || rendered == string(k) {
			t.Fatalf("key %q rendered unexpectedly: %q", k, rendered)
		}
	}

	override := map[MessageKey]func(...any) string{
		MsgWorkspaces: func(...any) string { return "Arbeitsbereiche" },
	}
	if got := RenderMessage(contracts.MessageData{Namespace: PluginName, Key: string(MsgWorkspaces)}, override); got != "Arbeitsbereiche" {
		t.Fatalf("override = %q, want Arbeitsbereiche", got)
	}
}
