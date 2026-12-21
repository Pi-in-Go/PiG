package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogSignIn is the German translation catalog for pi.sign-in (upstream catalogs/sign-in.ts).
var catalogSignIn = surfaces.Translation{
	Namespace: "pi.sign-in",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"owner":     "Eigentümer-Link",
		"invite":    "Einladungslink",
		"signingIn": "Anmeldung läuft…",
		"linkUsed":  "Dieser Link ist aufgebraucht oder abgelaufen.",
		"stillSignedIn": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.sign-in.stillSignedIn: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Du bist bereits als %s angemeldet.", argStr(args, 0)), nil
		}),
		"nextTime": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.sign-in.nextTime: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Öffne PiG Roam beim nächsten Mal unter %s: Dieser Browser bleibt angemeldet.", argStr(args, 0)), nil
		}),
		"continueToPi":      "Weiter zu PiG Roam",
		"yourName":          "Dein Name",
		"yourNameHint":      "Der Name, den andere hier sehen.",
		"join":              "Beitreten",
		"refusedInvalid":    "Dieser Link ist aufgebraucht oder kein gültiger Einladungslink.",
		"refusedExpired":    "Dieser Link ist abgelaufen. Bitte die Person, die ihn gesendet hat, um einen neuen.",
		"refusedGone":       "Der Ort, zu dem dieser Link führt, existiert nicht mehr.",
		"refusedInviter":    "Die Person, die diesen Link erstellt hat, darf hier niemanden mehr einladen. Bitte jemanden dort um einen neuen Link.",
		"refusedGroupGone":  "Die Gruppe, der du über diesen Link beitreten würdest, existiert nicht mehr. Bitte die Person, die ihn gesendet hat, um einen neuen Link.",
		"linkFailed":        "Etwas ist schiefgegangen. Lade die Seite neu, um es erneut zu versuchen.",
		"ownerNotSignedOut": "Eigentümer können hier nicht abgemeldet werden.",
	},
}
