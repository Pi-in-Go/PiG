package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogAuth is the German translation catalog for pi.auth (upstream catalogs/auth.ts).
var catalogAuth = surfaces.Translation{
	Namespace: "pi.auth",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"method": "Anmeldemethode",
		"openProvider": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.auth.openProvider: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s zur Anmeldung öffnen", argStr(args, 0)), nil
		}),
		"deviceCode":        "Dein Code",
		"copy":              "Kopieren",
		"copied":            "Kopiert",
		"submit":            "Weiter",
		"show":              "Anzeigen",
		"hide":              "Ausblenden",
		"working":           "Anmeldung läuft…",
		"done":              "Angemeldet",
		"tryAgain":          "Erneut versuchen",
		"otherWay":          "Auf andere Weise anmelden",
		"cancel":            "Abbrechen",
		"noSignIn":          "Bei diesem Anbieter kannst du dich hier nicht anmelden.",
		"chooseMethod":      "Wie möchtest du dich anmelden?",
		"withBrowser":       "Mit dem Browser anmelden",
		"pasteCode":         "Stattdessen einen Code einfügen",
		"codeElsewhere":     "Einen Code auf einem anderen Gerät verwenden",
		"enterpriseAddress": "Deine GitHub-Enterprise-Adresse. Leer lassen für github.com.",
		"pasteProviderCode": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.auth.pasteProviderCode: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Melde dich dort an und füge dann den Code ein, den %s zeigt.", argStr(args, 0)), nil
		}),
		"pasteAddress":   "Wenn dein Browser auf einer Seite landet, die sich nicht öffnet, kopiere ihre Adresse und füge sie hier ein.",
		"finishing":      "Anmelden wird abgeschlossen…",
		"waitingForYou":  "Warte auf deine Anmeldung…",
		"enablingModels": "Deine Modelle werden freigeschaltet…",
		"enablingAccess": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.auth.enablingAccess: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("API-Zugang bei %s wird freigeschaltet…", argStr(args, 0)), nil
		}),
		"failed": "Anmelden ist fehlgeschlagen.",
		"failedTo": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.auth.failedTo: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Anmelden bei %s ist fehlgeschlagen.", argStr(args, 0)), nil
		}),
		"failedWith": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.auth.failedWith: expected 1 args, got %d", len(args))
			}
			return argStr(args, 0), nil
		}),
		"failedPiAi": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.auth.failedPiAi: expected 1 args, got %d", len(args))
			}
			return argStr(args, 0), nil
		}),
		"olderCode":    "Dieser Code stammt von einem früheren Versuch, dich anzumelden. Versuche es erneut und füge dann den neuen Code ein.",
		"olderAddress": "Diese Adresse stammt von einem früheren Versuch, dich anzumelden. Versuche es erneut und füge dann die Adresse ein, auf der dein Browser landet.",
		"noCode": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.auth.noCode: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Im Eingefügten war kein Code. Füge den Code ein, den %s zeigt.", argStr(args, 0)), nil
		}),
		"noCodeInAddress": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.auth.noCodeInAddress: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Diese Adresse enthält keinen Code von %s. Füge die ganze Adresse ein, auf der dein Browser nach der Anmeldung gelandet ist.", argStr(args, 0)), nil
		}),
		"wholeAddress": "Füge die ganze Adresse ein, auf der dein Browser gelandet ist.",
		"otherAddress": "Diese Adresse gehört zu einer anderen Seite. Füge die Adresse ein, auf der dein Browser nach der Anmeldung gelandet ist.",
		"portTaken": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.auth.portTaken: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Ein anderer Versuch, dich bei %s anzumelden, wartet auf diesem PiG Roam noch. Schließe ihn ab oder brich ihn ab und versuche es dann erneut.", argStr(args, 0)), nil
		}),
		"notEnterprise": "Das ist keine GitHub-Enterprise-Adresse. Versuche es erneut mit einer Adresse wie company.ghe.com oder lass das Feld leer.",
		"codeRanOut":    "Der Code ist abgelaufen, bevor du dich angemeldet hast. Versuche es erneut, um einen neuen Code zu bekommen.",
		"clockDrift": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.auth.clockDrift: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Der Code ist abgelaufen, bevor %s bestätigt hat, dass du dich angemeldet hast. Prüfe die Uhr dieses PiG Roam und melde dich dann erneut an.", argStr(args, 0)), nil
		}),
		"declined": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.auth.declined: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Anmelden bei %s wurde abgelehnt. Melde dich erneut an.", argStr(args, 0)), nil
		}),
		"cancelled": "Anmelden wurde abgebrochen.",
		"slowAnswer": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.auth.slowAnswer: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s hat zu lange nicht geantwortet. Melde dich erneut an.", argStr(args, 0)), nil
		}),
		"noReturn": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.auth.noReturn: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("PiG Roam hat von %s nichts zurückbekommen. Melde dich erneut an.", argStr(args, 0)), nil
		}),
		"noCodeSignIn": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.auth.noCodeSignIn: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Bei %s kannst du dich hier nicht mit einem Code anmelden. Melde dich stattdessen mit dem Browser an.", argStr(args, 0)), nil
		}),
		"noApiKey": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.auth.noApiKey: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s hat PiG Roam keinen API-Schlüssel gegeben. Schließe die Einrichtung deines Kontos dort ab und versuche es dann erneut.", argStr(args, 0)), nil
		}),
		"notAccepted": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.auth.notAccepted: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s hat dich nicht angemeldet. Melde dich erneut an.", argStr(args, 0)), nil
		}),
		"notCompleted": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.auth.notCompleted: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Anmelden bei %s wurde nicht abgeschlossen. Melde dich erneut an.", argStr(args, 0)), nil
		}),
		"refused": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.auth.refused: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s hat abgelehnt, dich anzumelden.", argStr(args, 0)), nil
		}),
		"notUnderstood": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.auth.notUnderstood: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s hat so geantwortet, dass PiG Roam es nicht versteht. Versuche es später erneut.", argStr(args, 0)), nil
		}),
		"unreachable": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.auth.unreachable: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("PiG Roam hat %s nicht erreicht. Prüfe die Verbindung dieses PiG Roam und versuche es dann erneut.", argStr(args, 0)), nil
		}),
		"expired":   "Anmelden hat zu lange gedauert.",
		"stopped":   "Anmelden wurde unterbrochen. Melde dich erneut an.",
		"noAttempt": "Dieser Versuch, dich anzumelden, gehört dir nicht, wurde bereits verwendet oder ist abgelaufen. Melde dich erneut an.",
	},
}
