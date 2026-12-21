package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogNotes is the German translation catalog for pi.notes (upstream catalogs/notes.ts).
var catalogNotes = surfaces.Translation{
	Namespace: "pi.notes",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"plugin":       "Notizen",
		"kindTitle":    "Notizbuch",
		"view":         "Notizen",
		"tickRead":     "Lesen",
		"tickWrite":    "Schreiben",
		"newest":       "Neueste zuerst",
		"oldest":       "Älteste zuerst",
		"order":        "Reihenfolge",
		"loading":      "Wird geladen…",
		"empty":        "Noch keine Notizen.",
		"more":         "Weitere Notizen",
		"newNote":      "Eine neue Notiz",
		"add":          "Hinzufügen",
		"edit":         "Bearbeiten",
		"remove":       "Löschen",
		"save":         "Speichern",
		"cancel":       "Abbrechen",
		"byPi":         "PiG Roam",
		"noNote":       "Diese Notiz ist nicht mehr vorhanden.",
		"orderChanged": "Die Reihenfolge im Notizbuch hat sich geändert; lies es erneut von Anfang an.",
		"written": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.notes.written: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s · %s", argStr(args, 0), formatTimeOpt(lang, argFloat(args, 1), "WRITTEN")), nil
		}),
	},
}
