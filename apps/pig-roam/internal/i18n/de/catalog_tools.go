package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogTools is the German translation catalog for pi.tools (upstream catalogs/tools.ts).
var catalogTools = surfaces.Translation{
	Namespace: "pi.tools",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"plugin":        "Programmierwerkzeuge",
		"kindTitle":     "Programmierwerkzeuge",
		"hiddenLine":    "Hier deaktiviert: Agenten hier und darunter erhalten keine Programmierwerkzeuge.",
		"tickRead":      "Ansehen, welche Werkzeuge aktiv sind",
		"tickUse":       "Aktive Werkzeuge verwenden",
		"tickEdit":      "Werkzeuge ein- und ausschalten",
		"toolsNote":     "Welche Werkzeuge die Agenten hier verwenden dürfen.",
		"toolRead":      "Dateien lesen",
		"toolWrite":     "Dateien schreiben",
		"toolEdit":      "Dateien bearbeiten",
		"toolBash":      "Befehle ausführen",
		"toolBashLine":  "Kann auch Dateien ändern.",
		"toolsSection":  "Werkzeuge",
		"toolsLine":     "Die Werkzeuge, mit denen die Agenten der Sitzungen hier arbeiten.",
		"cardRunning":   "Wird ausgeführt",
		"cardRan":       "Ausgeführt",
		"cardSearching": "Wird gesucht",
		"cardSearched":  "Gesucht",
		"cardReading":   "Wird gelesen",
		"cardRead":      "Gelesen",
		"cardWriting":   "Wird geschrieben",
		"cardWrote":     "Geschrieben",
		"cardEditing":   "Wird bearbeitet",
		"cardEdited":    "Bearbeitet",
		"ranCommands": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.tools.ranCommands: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "Einen Befehl ausgeführt" }, func() string { return fmt.Sprintf("%s Befehle ausgeführt", argNumStr(args, 0)) }), nil
		}),
		"readFiles": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.tools.readFiles: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "Eine Datei gelesen" }, func() string { return fmt.Sprintf("%s Dateien gelesen", argNumStr(args, 0)) }), nil
		}),
		"wroteFiles": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.tools.wroteFiles: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "Eine Datei geschrieben" }, func() string { return fmt.Sprintf("%s Dateien geschrieben", argNumStr(args, 0)) }), nil
		}),
		"editedFiles": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.tools.editedFiles: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "Eine Datei bearbeitet" }, func() string { return fmt.Sprintf("%s Dateien bearbeitet", argNumStr(args, 0)) }), nil
		}),
		"readLines": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.tools.readLines: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("Zeilen %s–%s", argNumStr(args, 0), argNumStr(args, 1)), nil
		}),
		"readFrom": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.tools.readFrom: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Ab Zeile %s", argNumStr(args, 0)), nil
		}),
		"exitCode": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.tools.exitCode: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Exit-Code %s", argNumStr(args, 0)), nil
		}),
		"timedOut":    "Zeit abgelaufen",
		"cardAborted": "abgebrochen",
		"terminal":    "Terminal",
		"changes":     "Änderungen",
		"content":     "Inhalt",
		"error":       "Fehler",
		"copy":        "Kopieren",
		"showAllLines": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.tools.showAllLines: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "Alles anzeigen" }, func() string { return fmt.Sprintf("Alle %s Zeilen anzeigen", argNumStr(args, 0)) }), nil
		}),
		"showFirstLines": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.tools.showFirstLines: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Die ersten %s Zeilen anzeigen", argNumStr(args, 0)), nil
		}),
		"showLastLines": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.tools.showLastLines: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Die letzten %s Zeilen anzeigen", argNumStr(args, 0)), nil
		}),
		"fullOutput": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.tools.fullOutput: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Die ganze Ausgabe steht in %s", argStr(args, 0)), nil
		}),
		"noSuchFile": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.tools.noSuchFile: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Datei nicht gefunden: %s", argStr(args, 0)), nil
		}),
		"noPermission": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.tools.noPermission: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Keine Berechtigung: %s", argStr(args, 0)), nil
		}),
		"isFolder": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.tools.isFolder: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Ein Ordner, keine Datei: %s", argStr(args, 0)), nil
		}),
	},
}
