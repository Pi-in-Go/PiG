package mentions

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Message catalog ported from apps/p4/plugins/mentions/messages.ts:7-20.

// MessageKey identifies a message in the mentions plugin's message catalog.
type MessageKey string

const (
	MsgPlugin           MessageKey = "plugin"
	MsgPeopleAndAgents  MessageKey = "peopleAndAgents"
	MsgThingsHere       MessageKey = "thingsHere"
	MsgThingFrom        MessageKey = "thingFrom"
	MsgPartyPerson      MessageKey = "partyPerson"
	MsgPartyAgent       MessageKey = "partyAgent"
	MsgMentionedPerson  MessageKey = "mentionedPerson"
	MsgMentionedAgent   MessageKey = "mentionedAgent"
	MsgWorkspaces       MessageKey = "workspaces"
	MsgWorkspaceMention MessageKey = "workspaceMention"
)

// Message builds a contracts.MessageData in the p4.mentions namespace.
func Message(key MessageKey, params ...any) contracts.MessageData {
	if params == nil {
		params = []any{}
	}
	return contracts.MessageData{
		Namespace: PluginName,
		Key:       string(key),
		Params:    params,
	}
}

func staticMsg(s string) func(...any) string {
	return func(...any) string { return s }
}

// EnglishCatalog renders every key in the p4.mentions message catalog in English.
var EnglishCatalog = map[MessageKey]func(params ...any) string{
	MsgPlugin:          staticMsg("Mentions"),
	MsgPeopleAndAgents: staticMsg("People and agents"),
	MsgThingsHere:      staticMsg("Things here"),
	MsgThingFrom: func(params ...any) string {
		var kind, place any
		if len(params) > 0 {
			kind = params[0]
		}
		if len(params) > 1 {
			place = params[1]
		}
		return fmt.Sprintf("%v · from %v", kind, place)
	},
	MsgPartyPerson: staticMsg("person"),
	MsgPartyAgent:  staticMsg("agent"),
	MsgMentionedPerson: func(params ...any) string {
		var name any
		if len(params) > 0 {
			name = params[0]
		}
		return fmt.Sprintf("%v · person", name)
	},
	MsgMentionedAgent: func(params ...any) string {
		var name any
		if len(params) > 0 {
			name = params[0]
		}
		return fmt.Sprintf("%v · agent", name)
	},
	MsgWorkspaces:       staticMsg("Workspaces"),
	MsgWorkspaceMention: staticMsg("workspace"),
}

// RenderMessage renders msg using EnglishCatalog (or an override catalog if provided).
func RenderMessage(msg contracts.MessageData, override ...map[MessageKey]func(...any) string) string {
	key := MessageKey(msg.Key)
	for _, cat := range override {
		if fn, ok := cat[key]; ok {
			return fn(msg.Params...)
		}
	}
	if fn, ok := EnglishCatalog[key]; ok {
		return fn(msg.Params...)
	}
	return msg.Key
}
