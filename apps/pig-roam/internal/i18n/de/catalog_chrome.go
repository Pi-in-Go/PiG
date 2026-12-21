package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogChrome is the German translation catalog for pi.chrome (upstream catalogs/chrome.ts).
var catalogChrome = surfaces.Translation{
	Namespace: "pi.chrome",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"plugin":   "Seitenrahmen",
		"home":     "Startseite",
		"apps":     "Apps",
		"more":     "Mehr",
		"view":     "Ansicht",
		"settings": "Einstellungen",
		"settingsOf": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.chrome.settingsOf: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Einstellungen von %s", argStr(args, 0)), nil
		}),
		"thisTab": "Dieser Tab",
		"pluginsChanged": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.chrome.pluginsChanged: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "1 Plugin geändert" }, func() string { return fmt.Sprintf("%s Plugins geändert", argNumStr(args, 0)) }), nil
		}),
		"applyFailed":   "Anwenden fehlgeschlagen",
		"restartNeeded": "Neustart erforderlich",
		"restartShort":  "Neustart",
		"plugins":       "Plugins",
		"pluginsFailed": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.chrome.pluginsFailed: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "1 Plugin fehlgeschlagen" }, func() string { return fmt.Sprintf("%s Plugins fehlgeschlagen", argNumStr(args, 0)) }), nil
		}),
		"restartWhy": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.chrome.restartWhy: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Neustart erforderlich: %s geändert", argStr(args, 0)), nil
		}),
		"changesToApply": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.chrome.changesToApply: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "1 ausstehende Änderung" }, func() string { return fmt.Sprintf("%s ausstehende Änderungen", argNumStr(args, 0)) }), nil
		}),
		"allRunning": "Alle Plugins laufen",
		"applyChanges": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.chrome.applyChanges: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "1 Änderung anwenden" }, func() string { return fmt.Sprintf("%s Änderungen anwenden", argNumStr(args, 0)) }), nil
		}),
		"applying":     "Wird angewendet…",
		"restartFiles": "Basisdateien wurden seit dem Serverstart geändert; ein Neustart übernimmt sie:",
		"restart":      "Neu starten",
		"restarting":   "Wird neu gestartet…",
		"restartAsk":   "Server neu starten?",
		"restartWhat":  "Er hält an und startet sofort mit den geänderten Dateien neu. Laufende Sitzungen pausieren und werden fortgesetzt; offene Seiten werden neu geladen.",
		"restartFileCount": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.chrome.restartFileCount: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "1 Datei" }, func() string { return fmt.Sprintf("%s Dateien", argNumStr(args, 0)) }), nil
		}),
		"problems": "Nicht geladene Plugins",
		"lastApply": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.chrome.lastApply: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Letztes Anwenden Nr. %s", argNumStr(args, 0)), nil
		}),
		"stoppedAt": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.chrome.stoppedAt: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Angehalten bei %s", argStr(args, 0)), nil
		}),
		"notCompared":        "Nicht alle Basen wurden verglichen",
		"stateFailed":        "fehlgeschlagen",
		"stateFailedChanged": "fehlgeschlagen · inzwischen geändert",
		"stateChanged":       "geändert",
		"stateInstall":       "zu installieren",
		"stateRunning":       "läuft",
		"pluginState":        "Status",
		"pluginFolder":       "Ordner",
		"pluginRuns":         "Läuft auf",
		"failsOn": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.chrome.failsOn: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Fehler auf %s", argStr(args, 0)), nil
		}),
		"hostServer":       "dem Server",
		"hostPage":         "der Seite",
		"hostSession":      "einer Sitzung",
		"hostReloaded":     "neu geladen",
		"hostStopped":      "angehalten",
		"hostFailed":       "fehlgeschlagen",
		"applyFailedShort": "Fehlgeschlagen",
		"changesShort": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.chrome.changesShort: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "1 Änderung" }, func() string { return fmt.Sprintf("%s Änderungen", argNumStr(args, 0)) }), nil
		}),
		"connected":  "Verbunden",
		"connecting": "Verbindung wird hergestellt…",
		"offline":    "Offline",
		"account":    "Konto",
		"signedInAs": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.chrome.signedInAs: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Angemeldet als %s", argStr(args, 0)), nil
		}),
		"me":              "Deine Seite",
		"signOut":         "Abmelden",
		"signOutFailed":   "Abmelden hat nicht funktioniert. Prüfe die Verbindung und versuche es erneut.",
		"signOutRefused":  "Diese Anmeldung kann hier nicht beendet werden: Ein anderer Anmeldedienst hat sie erstellt.",
		"menu":            "Menü",
		"nothingToShow":   "Hier gibt es noch nichts anzuzeigen.",
		"notFound":        "Unter dieser Adresse gibt es nichts.",
		"stopped":         "Diese Ansicht wurde wegen eines Fehlers angehalten.",
		"details":         "Details",
		"meHint":          "Nur du siehst diese Seite.",
		"preferences":     "Persönliche Einstellungen",
		"theme":           "Farbschema",
		"system":          "System",
		"light":           "Hell",
		"dark":            "Dunkel",
		"language":        "Sprache",
		"browserLanguage": "Browsersprache",
		"unavailableLanguage": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.chrome.unavailableLanguage: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s (nicht verfügbar)", argStr(args, 0)), nil
		}),
		"owner":         "Eigentümer",
		"signIns":       "Deine Anmeldungen",
		"signInsHint":   "Alle Browser und Geräte, auf denen du angemeldet bist. Beende Anmeldungen, die du nicht mehr verwendest.",
		"thisBrowser":   "Dieser Browser",
		"aBrowser":      "Ein Browser",
		"end":           "Beenden",
		"via":           "Angemeldet mit",
		"sinceLabel":    "Seit",
		"lastUsedLabel": "Zuletzt verwendet",
		"when": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.chrome.when: expected 1 args, got %d", len(args))
			}
			return formatTimeOpt(lang, argFloat(args, 0), "WHEN"), nil
		}),
		"whenShort": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.chrome.whenShort: expected 1 args, got %d", len(args))
			}
			return formatTimeOpt(lang, argFloat(args, 0), "SHORT"), nil
		}),
	},
}
