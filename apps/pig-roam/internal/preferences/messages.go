package preferences

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// Message keys in the p4.preferences catalog.
const (
	MsgSaveFailed = "saveFailed"
)

// Messages holds the preferences plugin's English message catalog.
// Upstream: apps/p4/plugins/preferences/messages.ts:6-8.
var Messages = mustDefineMessages()

func mustDefineMessages() *surfaces.Messages {
	m, err := surfaces.DefineMessages(
		PluginName,
		surfaces.LocaleCatalog{
			Locale: "en",
			Catalog: surfaces.Catalog{
				MsgSaveFailed: "Could not save your preference. Try again.",
			},
		},
	)
	if err != nil {
		panic(fmt.Sprintf("preferences: define messages: %v", err))
	}
	return m
}

// Message builds a contracts.MessageData in the p4.preferences namespace.
func Message(key string, params ...any) contracts.MessageData {
	if params == nil {
		params = []any{}
	}
	return contracts.MessageData{
		Namespace: PluginName,
		Key:       key,
		Params:    params,
	}
}

func messageDataToJSON(msg contracts.MessageData) *delta.JsonObject {
	params := make([]any, len(msg.Params))
	for i, p := range msg.Params {
		params[i] = p
	}
	return delta.JsonObjectOf(
		"namespace", msg.Namespace,
		"key", msg.Key,
		"params", params,
	)
}

func invalidArgsWithMessage(text string, msg contracts.MessageData) *data.ChordError {
	return data.Invalid(
		data.ReasonArgs,
		text,
		delta.JsonObjectOf("message", messageDataToJSON(msg)),
	)
}
