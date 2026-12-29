// This file ports upstream apps/p4/src/web/messages.ts: the base page's own
// English message catalog ("pi.page") shown when signed out or in a browser
// too old for Pi.
package roamcore

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// PagePluginName is the namespace of the base page's messages.
const PagePluginName = "pi.page"

// PageMessageKeys lists all message keys in pi.page in upstream order.
var PageMessageKeys = []string{
	"signedOut",
	"signInHere",
	"ownerLink",
	"tooOld",
	"updateBrowser",
}

var pageMessages = mustDefineMessages(PagePluginName, surfaces.LocaleCatalog{
	Locale: "en",
	Catalog: surfaces.Catalog{
		"signedOut":     "Signed out",
		"signInHere":    "Open a sign-in link to use PiG Roam here.",
		"ownerLink":     "On the computer PiG Roam runs on, the pig-roam command prints the owner's sign-in link.",
		"tooOld":        "This browser is too old for PiG Roam",
		"updateBrowser": "Open PiG Roam in a current Chrome, Safari or Firefox, or update this browser.",
	},
})

// PageMessages returns the base page's message catalog ("pi.page").
func PageMessages() *surfaces.Messages {
	return pageMessages
}

func mustDefineMessages(namespace string, catalogs ...surfaces.LocaleCatalog) *surfaces.Messages {
	m, err := surfaces.DefineMessages(namespace, catalogs...)
	if err != nil {
		panic(fmt.Sprintf("roamcore: define messages %q: %v", namespace, err))
	}
	return m
}
