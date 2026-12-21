package home

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// The home plugin's texts people see (decision 65): the app's title, the
// first-login card, and the About Radius card.
//
// Upstream: apps/p4/plugins/home/messages.ts.

// Message keys in the pi.home catalog.
const (
	MsgPlugin          = "plugin"
	MsgApp             = "app"
	MsgApps            = "apps"
	MsgAboutRadius     = "aboutRadius"
	MsgAboutRadiusText = "aboutRadiusText"
)

// Messages is the home plugin's English message catalog, by key.
var Messages = mustDefineMessages()

func mustDefineMessages() *surfaces.Messages {
	m, err := surfaces.DefineMessages(
		PluginName,
		surfaces.LocaleCatalog{
			Locale: "en",
			Catalog: surfaces.Catalog{
				MsgPlugin:      "Home",
				MsgApp:         "Home",
				MsgApps:        "Apps",
				MsgAboutRadius: "About Radius",
				MsgAboutRadiusText: "Radius connects this PiG Roam to the internet: you reach it from anywhere, sign in with your account, " +
					"and share workspaces with others.",
			},
		},
	)
	if err != nil {
		panic(fmt.Sprintf("home: define messages: %v", err))
	}
	return m
}

// Message builds a contracts.MessageData in the pi.home namespace.
func Message(key string, params ...any) contracts.MessageData {
	if params == nil {
		params = []any{}
	}
	return contracts.MessageData{Namespace: PluginName, Key: key, Params: params}
}
