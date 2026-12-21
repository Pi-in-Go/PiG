package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogSubagents is the German translation catalog for pi.subagents (upstream catalogs/subagents.ts).
var catalogSubagents = surfaces.Translation{
	Namespace: "pi.subagents",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"plugin":     "Subagenten",
		"kindTitle":  "Subagenten",
		"hiddenLine": "Hier deaktiviert: Agenten hier und darunter starten keine Subagenten (schon gesendete Nachrichten kommen an).",
		"tickUse":    "Subagenten starten und ihnen schreiben",
		"moreSubagents": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.subagents.moreSubagents: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "1 weiterer Subagent" }, func() string { return fmt.Sprintf("%s weitere Subagenten", argNumStr(args, 0)) }), nil
		}),
		"listTitle":  "Subagenten",
		"filter":     "Nach Name filtern",
		"main":       "Haupt",
		"archived":   "Archiviert",
		"noArchived": "Keine archivierten Subagenten",
		"forked":     "Vom Hauptgespräch abgezweigt",
		"thinking":   "denkt",
		"compacting": "verdichtet",
		"working":    "arbeitet",
		"usingTools": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.subagents.usingTools: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s…", argStr(args, 0)), nil
		}),
		"idle":     "bereit",
		"starting": "startet",
		"answered": "geantwortet",
		"failedWhy": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.subagents.failedWhy: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("fehlgeschlagen: %s", argStr(args, 0)), nil
		}),
		"stopped": "gestoppt",
		"more": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.subagents.more: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Mehr zu %s", argStr(args, 0)), nil
		}),
		"archive":  "Archivieren",
		"restore":  "Wiederherstellen",
		"back":     "Zurück zum Hauptgespräch",
		"spawned":  "Subagent gestartet",
		"spawning": "Starte Subagent",
		"calls": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.subagents.calls: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "1 Subagenten-Aufruf" }, func() string { return fmt.Sprintf("%s Subagenten-Aufrufe", argNumStr(args, 0)) }), nil
		}),
		"messaged":      "Geschrieben an",
		"asked":         "Antwort gelesen von",
		"configured":    "Eingestellt",
		"stoppedAgent":  "Gestoppt",
		"archivedAgent": "Archiviert",
		"called":        "Subagenten-Aufruf",
		"listed":        "Subagenten aufgelistet",
		"openAgent": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.subagents.openAgent: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Verlauf von %s öffnen", argStr(args, 0)), nil
		}),
	},
}
