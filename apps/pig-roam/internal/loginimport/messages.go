package loginimport

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// Message keys in the p4.login-import catalog.
// Upstream: apps/p4/plugins/login-import/messages.ts:6-25.
const (
	MsgPlugin       = "plugin"
	MsgTitle        = "title"
	MsgWhy          = "why"
	MsgLook         = "look"
	MsgLooking      = "looking"
	MsgNothing      = "nothing"
	MsgAPIKey       = "apiKey"
	MsgFromVariable = "fromVariable"
	MsgFollows      = "follows"
	MsgCopy         = "copy"
	MsgFromPi       = "fromPi"
	MsgAlsoIn       = "alsoIn"
	MsgKeyEnding    = "keyEnding"
	MsgImport       = "import"
	MsgImported     = "imported"
	MsgGone         = "gone"
)

func mustDefineMessages() *surfaces.Messages {
	m, err := surfaces.DefineMessages(
		PluginName,
		surfaces.LocaleCatalog{
			Locale: "en",
			Catalog: surfaces.Catalog{
				MsgPlugin:  "Login import",
				MsgTitle:   "Import existing logins",
				MsgWhy:     "Import the API keys your existing Pi or PiG uses: from your shell's environment, followed as the variable changes, or copied from auth.json.",
				MsgLook:    "Look for logins",
				MsgLooking: "Looking…",
				MsgNothing: "No logins found.",
				MsgAPIKey:  "API key",
				MsgFromVariable: surfaces.MessageFunc(func(_ *surfaces.Language, args ...any) (string, error) {
					if len(args) < 1 {
						return "", fmt.Errorf("login-import: fromVariable requires 1 argument")
					}
					return fmt.Sprintf("From %v", args[0]), nil
				}),
				MsgFollows: "Follows the variable: a change in your shell's environment updates the login.",
				MsgCopy:    "A copy: a later change to auth.json doesn't change the login.",
				MsgFromPi:  "Pi / PiG auth.json",
				MsgAlsoIn: surfaces.MessageFunc(func(_ *surfaces.Language, args ...any) (string, error) {
					if len(args) < 1 {
						return "", fmt.Errorf("login-import: alsoIn requires 1 argument")
					}
					return fmt.Sprintf("Also in %v", args[0]), nil
				}),
				MsgKeyEnding: surfaces.MessageFunc(func(_ *surfaces.Language, args ...any) (string, error) {
					if len(args) < 1 {
						return "", fmt.Errorf("login-import: keyEnding requires 1 argument")
					}
					return fmt.Sprintf("…%v", args[0]), nil
				}),
				MsgImport: "Import selected",
				MsgImported: surfaces.MessageFunc(func(_ *surfaces.Language, args ...any) (string, error) {
					if len(args) < 1 {
						return "", fmt.Errorf("login-import: imported requires 1 argument")
					}
					count := toInt(args[0])
					noun := "logins"
					if count == 1 {
						noun = "login"
					}
					return fmt.Sprintf("%d %s imported.", count, noun), nil
				}),
				MsgGone: "What was found is used: look again.",
			},
		},
	)
	if err != nil {
		panic(fmt.Sprintf("loginimport: define messages: %v", err))
	}
	return m
}

func toInt(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	default:
		return 0
	}
}

// Message builds a contracts.MessageData in the p4.login-import namespace.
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
