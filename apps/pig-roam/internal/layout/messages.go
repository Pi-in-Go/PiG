package layout

import (
	"fmt"
	"strconv"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// Message keys in the pi.layout catalog.
// Upstream: apps/p4/plugins/layout/messages.ts:7-20.
const (
	MsgPlugin      = "plugin"
	MsgResize      = "resize"
	MsgClose       = "close"
	MsgCloseTab    = "closeTab"
	MsgCloseOthers = "closeOthers"
	MsgCloseRight  = "closeRight"
	MsgCloseAll    = "closeAll"
	MsgHiddenTabs  = "hiddenTabs"
	MsgUnseen      = "unseen"
	MsgTabs        = "tabs"
	MsgGroupMenu   = "groupMenu"
)

// Messages is the layout plugin's English message catalog.
// Upstream: apps/p4/plugins/layout/messages.ts:7-22.
var Messages = mustDefineMessages()

func mustDefineMessages() *surfaces.Messages {
	m, err := surfaces.DefineMessages(
		PluginName,
		surfaces.LocaleCatalog{
			Locale: "en",
			Catalog: surfaces.Catalog{
				MsgPlugin: "Pane layout",
				MsgResize: "Resize",
				MsgClose: surfaces.MessageFunc(func(_ *surfaces.Language, args ...any) (string, error) {
					if len(args) < 1 {
						return "", fmt.Errorf("pi.layout.close: expected 1 args, got %d", len(args))
					}
					return "Close " + argText(args[0]), nil
				}),
				MsgCloseTab:    "Close",
				MsgCloseOthers: "Close others",
				MsgCloseRight:  "Close to the right",
				MsgCloseAll:    "Close all",
				MsgHiddenTabs: surfaces.MessageFunc(func(_ *surfaces.Language, args ...any) (string, error) {
					if len(args) < 1 {
						return "", fmt.Errorf("pi.layout.hiddenTabs: expected 1 args, got %d", len(args))
					}
					return argText(args[0]) + " more tabs", nil
				}),
				MsgUnseen: "New",
				MsgTabs:   "Tabs",
				// The ⋯ at a group's band's end: the close menu of the tab in use.
				MsgGroupMenu: "Tab actions",
			},
		},
	)
	if err != nil {
		panic(fmt.Sprintf("layout: define messages: %v", err))
	}
	return m
}

// argText renders a message argument the way a JavaScript template literal does.
func argText(arg any) string {
	switch v := arg.(type) {
	case nil:
		return "null"
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(v), 'f', -1, 32)
	default:
		return fmt.Sprint(v)
	}
}
