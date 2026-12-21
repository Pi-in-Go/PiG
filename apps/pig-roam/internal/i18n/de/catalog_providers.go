package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogProviders is the German translation catalog for pi.providers (upstream catalogs/providers.ts).
var catalogProviders = surfaces.Translation{
	Namespace: "pi.providers",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"plugin":         "Modellanbieter",
		"modelProviders": "Modellanbieter",
		"modelProvider":  "Modellanbieter",
		"tickRead":       "Ansehen",
		"tickUse":        "Verwenden",
		"tickManage":     "Verwalten",
		"providerText": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.providers.providerText: expected 1 args, got %d", len(args))
			}
			return argStr(args, 0), nil
		}),
		"provider": "Anbieter",
		"status":   "Status",
		"signedIn": "Angemeldet",
		"signedInHow": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.providers.signedInHow: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Angemeldet · %s", argStr(args, 0)), nil
		}),
		"methodSubscription": "Abonnement",
		"methodApiKey":       "API-Schlüssel",
		"fromVariable": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.providers.fromVariable: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Aus Umgebungsvariable %s", argStr(args, 0)), nil
		}),
		"fromVariableNotFollowed": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.providers.fromVariableNotFollowed: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Aus Umgebungsvariable %s · Änderungen werden erst nach einem Neustart von PiG Roam übernommen", argStr(args, 0)), nil
		}),
		"signInAgain":   "Erneut anmelden",
		"finishSignIn":  "Schließe zuerst die Anmeldung ab.",
		"models":        "Modelle",
		"noModels":      "Keine Modelle für dieses Konto.",
		"model":         "Modell",
		"modelSkeleton": "Modellname",
		"chooseModel":   "Modell auswählen",
		"noModel":       "Kein Modell ausgewählt",
		"noModelRow":    "Kein Modell",
		"search":        "Modelle suchen",
		"noneFound":     "Keine Modelle gefunden.",
		"notAvailable":  "Hier nicht verfügbar",
		"noProviders":   "Hier gibt es keine Modelle: Ein Modellanbieter in diesem Arbeitsbereich oder darüber stellt sie bereit",
		"noModelsHere":  "Hier gibt es keine Modelle: Ein Modellanbieter an diesem Ort oder darüber stellt sie bereit.",
		"addProvider":   "Modellanbieter hinzufügen",
		"noModelsNotice": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.providers.noModelsNotice: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s. Nachrichten erhalten keine Antwort, bis ein Anbieter Modelle bereitstellt.", argStr(args, 0)), nil
		}),
		"modelGone": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.providers.modelGone: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s wird hier nicht mehr angeboten: Nachrichten erhalten keine Antwort, bis ein anderes Modell ausgewählt ist.", argStr(args, 0)), nil
		}),
		"thinkingLevel": "Denkstufe",
		"thinking":      "Denken",
		"pickedModel": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.providers.pickedModel: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("Modell: %s (%s)", argStr(args, 0), argStr(args, 1)), nil
		}),
		"pickedLevel": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.providers.pickedLevel: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Denkstufe: %s", argStr(args, 0)), nil
		}),
		"modelsTitle":     "Modelle",
		"modelMention":    "Modell",
		"thinkingTitle":   "Denkstufen",
		"thinkingMention": "Denkstufe",
		"noAttempt":       "Dieser Versuch, dich anzumelden, gehört dir nicht, wurde bereits verwendet oder ist abgelaufen. Melde dich erneut an.",
		"notInSession":    "Du hast keinen Zugriff auf diese Sitzung.",
		"notPresent":      "Du bist nicht in diesem Arbeitsbereich.",
		"notOffered":      "Dieses Modell wird hier nicht angeboten.",
		"signInFirst":     "Melde dich erneut bei diesem Anbieter an.",
		"providersLine":   "Die Modellanbieter, bei denen sich die Sitzungen hier für Modelle anmelden.",
	},
}
