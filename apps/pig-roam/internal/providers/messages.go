package providers

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// Messages holds the providers plugin's 45 English message strings.
// Upstream: apps/p4/plugins/providers/messages.ts:8-61.
var Messages = mustDefineMessages()

func mustDefineMessages() *surfaces.Messages {
	m, err := surfaces.DefineMessages(
		PluginName,
		surfaces.LocaleCatalog{
			Locale: "en",
			Catalog: surfaces.Catalog{
				"modelProviders": "Model providers",
				"tickUse":        "Use",
				"tickManage":     "Manage",
				"providerText": func(params ...any) string {
					if len(params) == 0 {
						return ""
					}
					return fmt.Sprint(params[0])
				},
				// Sign-in form.
				"method": "How to sign in",
				"openProvider": func(params ...any) string {
					if len(params) == 0 {
						return "Open to sign in"
					}
					return fmt.Sprintf("Open %v to sign in", params[0])
				},
				"deviceCode": "Your code",
				"copy":       "Copy",
				"copied":     "Copied",
				"submit":     "Continue",
				"show":       "Show",
				"hide":       "Hide",
				"working":    "Signing in…",
				"done":       "Signed in",
				"tryAgain":   "Try again",
				"cancel":     "Cancel",
				"noSignIn":   "This provider has no sign-in here.",
				// Why a sign-in ended.
				"failed":  "The sign-in failed.",
				"expired": "The sign-in took too long.",
				"stopped": "The sign-in was interrupted. Start it again.",
				// Settings part.
				"provider":    "Provider",
				"status":      "Status",
				"signedIn":    "Signed in",
				"signInAgain": "Sign in again",
				"models":      "Models",
				"noModels":    "No models for this account.",
				// Model picker.
				"model":         "Model",
				"loadingModels": "Loading models",
				"chooseModel":   "Choose a model",
				"noModel":       "No model chosen",
				"search":        "Search models",
				"noneFound":     "No model matches.",
				"notAvailable":  "Not available here",
				"noProviders":   "No models here: a model provider in this workspace or above gives them",
				"thinkingLevel": "Thinking level",
				"pickedModel": func(params ...any) string {
					if len(params) < 2 {
						return ""
					}
					return fmt.Sprintf("Model: %v (%v)", params[0], params[1])
				},
				"pickedLevel": func(params ...any) string {
					if len(params) == 0 {
						return ""
					}
					return fmt.Sprintf("Thinking level: %v", params[0])
				},
				// Refusals a person can cause.
				"noAttempt":      "That sign-in is not yours, was used, or ran out. Sign in again.",
				"otherFlow":      "That sign-in was for another provider.",
				"notInSession":   "Nothing of this session is given to you.",
				"notPresent":     "You are not in this workspace.",
				"notOffered":     "This model is not offered here.",
				"signInFirst":    "Sign in to this provider again.",
				"credentialBusy": "Another credential change is unresolved. Try again. If this persists, restart PiG Roam.",
			},
		},
	)
	if err != nil {
		panic(fmt.Sprintf("providers: define messages: %v", err))
	}
	return m
}

// Message returns a contracts.MessageData for key in the p4.providers namespace.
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
