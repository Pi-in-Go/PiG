package roamauth

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// text1 is a message of one text argument (the provider's or a flow's name, a reason).
func text1(key string, render func(string) string) surfaces.MessageFunc {
	return func(_ *surfaces.Language, args ...any) (string, error) {
		if len(args) < 1 {
			return "", fmt.Errorf("%s.%s: expected 1 args, got %d", PluginName, key, len(args))
		}
		text, ok := args[0].(string)
		if !ok {
			return "", fmt.Errorf("%s.%s: argument 0 is %T, not a string", PluginName, key, args[0])
		}
		return render(text), nil
	}
}

// Messages is Auth's English catalog, by key: the sign-in form's texts and the refusals a person can cause.
// Upstream: apps/p4/plugins/auth/messages.ts.
var Messages = mustDefineMessages()

func mustDefineMessages() *surfaces.Messages {
	m, err := surfaces.DefineMessages(PluginName, surfaces.LocaleCatalog{
		Locale: "en",
		Catalog: surfaces.Catalog{
			// The sign-in form.
			"method":       "How to sign in",
			"openProvider": text1("openProvider", func(p string) string { return "Open " + p + " to sign in" }),
			"deviceCode":   "Your code",
			"copy":         "Copy",
			"copied":       "Copied",
			"submit":       "Continue",
			"show":         "Show",
			"hide":         "Hide",
			"working":      "Signing in…",
			"done":         "Signed in",
			"tryAgain":     "Try again",
			"otherWay":     "Sign in another way",
			"cancel":       "Cancel",
			"noSignIn":     "You can't sign in to this provider here.",
			// pi-ai's questions, choices and notes in the person's words (`pi-ai-texts.ts`).
			"chooseMethod":      "How do you want to sign in?",
			"withBrowser":       "Sign in with your browser",
			"pasteCode":         "Paste a code instead",
			"codeElsewhere":     "Use a code on another device",
			"enterpriseAddress": "Your GitHub Enterprise address. Leave it empty for github.com.",
			"pasteProviderCode": text1("pasteProviderCode", func(p string) string {
				return "Sign in there, then paste the code " + p + " shows."
			}),
			"pasteAddress":   "If your browser ends on a page that doesn't open, copy its address and paste it here.",
			"finishing":      "Finishing signing in…",
			"waitingForYou":  "Waiting for you to sign in…",
			"enablingModels": "Turning on your models…",
			"enablingAccess": text1("enablingAccess", func(p string) string {
				return "Turning on API access at " + p + "…"
			}),
			// Why signing in ended.
			"failed":   "Signing in failed.",
			"failedTo": text1("failedTo", func(p string) string { return "Signing in to " + p + " failed." }),
			// A flow's own words for why it failed (`failures: "own"`), as it wrote them.
			"failedWith": text1("failedWith", func(why string) string { return why }),
			// pi-ai's failure as far as the server passes it (`publicText`; "" for none of it): the form says it in the
			// person's words (`pi-ai-texts.ts`).
			"failedPiAi": text1("failedPiAi", func(why string) string { return why }),
			// pi-ai's failures in the person's words (`pi-ai-texts.ts`).
			"olderCode":    "That code is from an earlier attempt to sign in. Try again, then paste the new code.",
			"olderAddress": "That address is from an earlier attempt to sign in. Try again, then paste the address your browser ends on.",
			"noCode": text1("noCode", func(p string) string {
				return "There was no code in what you pasted. Paste the code " + p + " shows."
			}),
			"noCodeInAddress": text1("noCodeInAddress", func(p string) string {
				return "That address holds no code from " + p + ". Paste the whole address your browser ended on after signing in."
			}),
			"wholeAddress": "Paste the whole address your browser ended on.",
			"otherAddress": "That address is from another page. Paste the address your browser ended on after signing in.",
			"portTaken": text1("portTaken", func(p string) string {
				return "Another attempt to sign in to " + p + " is still waiting on this PiG Roam. Finish or cancel it, then try again."
			}),
			"notEnterprise": "That isn't a GitHub Enterprise address. Try again with an address like company.ghe.com, or leave it empty.",
			"codeRanOut":    "The code ran out before you signed in. Try again for a new code.",
			"clockDrift": text1("clockDrift", func(p string) string {
				return "The code ran out before " + p + " confirmed you signed in. Check this PiG Roam's clock, then try signing in again."
			}),
			"declined": text1("declined", func(p string) string {
				return "Signing in to " + p + " was declined. Try signing in again."
			}),
			"cancelled": "Signing in was cancelled.",
			"slowAnswer": text1("slowAnswer", func(p string) string {
				return p + " took too long to answer. Try signing in again."
			}),
			"noReturn": text1("noReturn", func(p string) string {
				return "PiG Roam didn't hear back from " + p + ". Try signing in again."
			}),
			"noCodeSignIn": text1("noCodeSignIn", func(p string) string {
				return p + " doesn't let you sign in with a code here. Sign in with your browser instead."
			}),
			"noApiKey": text1("noApiKey", func(p string) string {
				return p + " gave PiG Roam no API key. Finish setting up your account there, then try again."
			}),
			"notAccepted": text1("notAccepted", func(p string) string {
				return p + " didn't let you sign in. Try signing in again."
			}),
			"notCompleted": text1("notCompleted", func(p string) string {
				return "Signing in to " + p + " didn't finish. Try signing in again."
			}),
			"refused": text1("refused", func(p string) string { return p + " refused to sign you in." }),
			"notUnderstood": text1("notUnderstood", func(p string) string {
				return p + " answered in a way PiG Roam doesn't understand. Try again later."
			}),
			"unreachable": text1("unreachable", func(p string) string {
				return "PiG Roam couldn't reach " + p + ". Check this PiG Roam's connection, then try again."
			}),
			"expired":   "Signing in took too long.",
			"stopped":   "Signing in was interrupted. Try signing in again.",
			"noAttempt": "That attempt to sign in isn't yours, was used, or ran out. Try signing in again.",
		},
	})
	if err != nil {
		panic(fmt.Sprintf("roamauth: define messages: %v", err))
	}
	return m
}

// Message builds an Auth message as data (`{namespace: "pi.auth", key, params}`), for state, notices and errors.
// A key the catalog lacks, or a parameter that is no plain data, panics.
func Message(key string, params ...any) contracts.MessageData {
	return Messages.Message(key, params...)
}
