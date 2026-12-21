package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogHarness is the German translation catalog for pi.harness (upstream catalogs/harness.ts).
var catalogHarness = surfaces.Translation{
	Namespace: "pi.harness",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"notAvailable":     "Nicht verfügbar",
		"workEnded":        "Die Arbeit dieser Sitzung ist beendet: Sie wurde archiviert oder entfernt.",
		"cardOpen":         "Öffnen",
		"cardRemovedPlace": "Einen Ort entfernt",
		"cardRemovedThing": "Ein Ding entfernt",
		"cardRemovedTimes": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.harness.cardRemovedTimes: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "Eines entfernt" }, func() string { return fmt.Sprintf("%s entfernt", argNumStr(args, 0)) }), nil
		}),
		"cardRemoving": "Wird entfernt",
		"cardRenamed":  "Umbenannt in",
		"cardRenamedTimes": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.harness.cardRenamedTimes: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "Einmal umbenannt" }, func() string { return fmt.Sprintf("%s-mal umbenannt", argNumStr(args, 0)) }), nil
		}),
		"cardRenaming":        "Wird umbenannt in",
		"cardShowed":          "Ein Ding angezeigt",
		"cardShowedSomething": "Etwas angezeigt",
		"cardShowedThings": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.harness.cardShowedThings: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "Ein Ding angezeigt" }, func() string { return fmt.Sprintf("%s Dinge angezeigt", argNumStr(args, 0)) }), nil
		}),
		"cardShowing": "Ein Ding wird angezeigt",
		"cardShown":   "angezeigt",
		"cardShownTo": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.harness.cardShownTo: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("angezeigt für %s", argStr(args, 0)), nil
		}),
	},
}
