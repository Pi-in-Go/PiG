package roamsignin

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

func msgFunc1(key string, fn func(string) string) surfaces.MessageFunc {
	return func(_ *surfaces.Language, args ...any) (string, error) {
		if len(args) < 1 {
			return "", fmt.Errorf("%s.%s: expected 1 arg, got %d", PluginName, key, len(args))
		}
		return fn(fmt.Sprint(args[0])), nil
	}
}

// Messages holds the pi.sign-in English message catalog (all 17 keys).
// Upstream: apps/p4/plugins/sign-in/messages.ts:7-27.
var Messages = mustDefineMessages()

func mustDefineMessages() *surfaces.Messages {
	m, err := surfaces.DefineMessages(
		PluginName,
		surfaces.LocaleCatalog{
			Locale: "en",
			Catalog: surfaces.Catalog{
				"owner":         "Owner link",
				"invite":        "Invite link",
				"signingIn":     "Signing in…",
				"linkUsed":      "This link is used up or expired.",
				"stillSignedIn": msgFunc1("stillSignedIn", func(name string) string { return fmt.Sprintf("You're already signed in as %s.", name) }),
				"nextTime": msgFunc1("nextTime", func(address string) string {
					return fmt.Sprintf("Next time, open PiG Roam at %s: this browser stays signed in.", address)
				}),
				"continueToPi":      "Continue to PiG Roam",
				"yourName":          "Your name",
				"yourNameHint":      "The name the others here see.",
				"join":              "Join",
				"refusedInvalid":    "This link is used up or isn't a valid invite link.",
				"refusedExpired":    "This link has expired. Ask whoever sent it for a new one.",
				"refusedGone":       "The place this link leads to is gone.",
				"refusedInviter":    "Whoever made this link can no longer invite people here. Ask someone there for a new link.",
				"refusedGroupGone":  "The group this link adds you to is gone. Ask whoever sent it for a new link.",
				"linkFailed":        "Something went wrong. Reload the page to try again.",
				"ownerNotSignedOut": "Owners can't be signed out here.",
			},
		},
	)
	if err != nil {
		panic(fmt.Sprintf("roamsignin: define messages: %v", err))
	}
	return m
}

// Message returns a contracts.MessageData in the pi.sign-in namespace.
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
	copy(params, msg.Params)
	return delta.JsonObjectOf(
		"namespace", msg.Namespace,
		"key", msg.Key,
		"params", params,
	)
}
