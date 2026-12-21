package environments

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// Messages is the environments plugin's English catalog, by key:
// the plugin title, the machine interface's tick labels, the add-dialog group heading,
// This device's title, and the texts shown when a machine is refused.
// Upstream: apps/p4/plugins/environments/messages.ts.
var Messages = mustDefineMessages()

func mustDefineMessages() *surfaces.Messages {
	m, err := surfaces.DefineMessages(PluginName, surfaces.LocaleCatalog{
		Locale: "en",
		Catalog: surfaces.Catalog{
			// The plugin's title (its `pluginTitle`: the Plugins page, the add sheet's rows).
			"plugin":       "Machines",
			"tickRead":     "See",
			"tickUse":      "Use",
			"tickWork":     "Work here",
			"machines":     "Machines",
			"thisDevice":   "This device",
			"notHere":      "This machine is not available here.",
			"noUse":        "You may not use this machine here.",
			"noWork":       "Agents may not work on this machine here.",
			"machinesLine": "The machines the sessions here may work on.",
		},
	})
	if err != nil {
		panic(fmt.Sprintf("environments: define messages: %v", err))
	}
	return m
}

// Message builds an environments message as data (`{namespace: "pi.environments", key, params}`).
// A key absent from the catalog panics, matching upstream `messages.message(key)`.
func Message(key string, params ...any) contracts.MessageData {
	return Messages.Message(key, params...)
}

func messagePtr(key string) *contracts.MessageData {
	m := Message(key)
	return &m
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
