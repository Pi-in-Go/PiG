package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogCoding is the German translation catalog for pi.coding (upstream catalogs/coding.ts).
var catalogCoding = surfaces.Translation{
	Namespace: "pi.coding",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"plugin":            "Programmieren",
		"app":               "Programmieren",
		"project":           "Projekt",
		"projectView":       "Projekt",
		"noMachine":         "Hier steht kein Rechner zum Arbeiten zur Verfügung: Wähle einen aus.",
		"pick":              "Wähle ein Projekt oder eine Sitzung",
		"whatToDo":          "Was möchtest du tun?",
		"startApp":          "Start-App",
		"startAppLine":      "Was alle zuerst auf der Startseite sehen.",
		"whereTitle":        "Wo die Sitzung erstellt wird",
		"findPlace":         "Ort suchen",
		"sessionName":       "Sitzung",
		"cantStartHere":     "Hier kann keine Sitzung gestartet werden.",
		"chooseModelFirst":  "Wähle zuerst ein Modell.",
		"notAvailable":      "Nicht verfügbar",
		"name":              "Name",
		"folder":            "Ordner",
		"chooseFolder":      "Wähle den Ordner.",
		"chooseFolderShort": "Auswählen",
		"plugins":           "Plugins",
		"model":             "Modell",
		"next":              "Weiter",
		"make":              "Erstellen",
		"rail":              "Projekte und Sitzungen",
		"openRail":          "Projekte und Sitzungen",
		"collapseRail":      "Seitenleiste einklappen",
		"expandRail":        "Seitenleiste ausklappen",
		"resizeRail":        "Größe der Seitenleiste ändern",
		"settings":          "Einstellungen",
		"settingsOf": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.coding.settingsOf: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Einstellungen von %s", argStr(args, 0)), nil
		}),
		"new":        "Neu",
		"railMenu":   "Mehr zur Seitenleiste",
		"showThings": "Dinge anzeigen",
		"hideThings": "Dinge ausblenden",
		"older": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.coding.older: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s ältere", argNumStr(args, 0)), nil
		}),
		"nothingArchived": "Nichts archiviert.",
		"moreArchived":    "Mehr",
		"restore": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.coding.restore: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s wiederherstellen", argStr(args, 0)), nil
		}),
		"archivedIn": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.coding.archivedIn: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("in %s", argStr(args, 0)), nil
		}),
		"deleteArchived": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.coding.deleteArchived: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s löschen", argStr(args, 0)), nil
		}),
		"hiddenCount": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.coding.hiddenCount: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s deaktiviert", argNumStr(args, 0)), nil
		}),
		"fromAboveCount": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.coding.fromAboveCount: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s geerbt", argNumStr(args, 0)), nil
		}),
		"loadingThings": "Wird geladen…",
		"thingsFailed":  "Die Dinge hier konnten nicht geladen werden.",
		"fixed":         "Fest: Gehört zu diesem Ort",
		"opensIn": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.coding.opensIn: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Wird in %s geöffnet", argStr(args, 0)), nil
		}),
		"openIn": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.coding.openIn: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("In %s öffnen", argStr(args, 0)), nil
		}),
		"expand": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.coding.expand: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Inhalt von %s anzeigen", argStr(args, 0)), nil
		}),
		"collapse": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.coding.collapse: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Inhalt von %s ausblenden", argStr(args, 0)), nil
		}),
		"actions": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.coding.actions: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Aktionen für %s", argStr(args, 0)), nil
		}),
		"newInPlace": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.coding.newInPlace: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Neu in %s", argStr(args, 0)), nil
		}),
		"open": "Öffnen",
		"newIn": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.coding.newIn: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Neu in %s…", argStr(args, 0)), nil
		}),
		"rename":       "Umbenennen",
		"copyLink":     "Link kopieren",
		"newThing":     "Neu…",
		"openSettings": "Einstellungen öffnen",
		"hide":         "Hier deaktivieren",
		"show":         "Hier aktivieren",
		"share":        "Teilen…",
		"move":         "Verschieben…",
		"archive":      "Archivieren",
		"remove":       "Löschen…",
		"cancel":       "Abbrechen",
		"removeTitle": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.coding.removeTitle: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("„%s“ löschen?", argStr(args, 0)), nil
		}),
		"removeWorkspace": "Alles darin wird mitgelöscht: die untergeordneten Orte und Sitzungen und alle dort liegenden Dinge, auch diejenigen, die du nicht sehen kannst. Das lässt sich nicht rückgängig machen.",
		"removeThing":     "Es wird für alle gelöscht, überall, wo es erscheint. Das lässt sich nicht rückgängig machen.",
		"notAllowed":      "Das darfst du hier nicht mehr tun.",
		"close":           "Schließen",
		"back":            "Zurück zu allen Einstellungen",
		"you":             "Du",
		"yourName":        "Dein Name",
		"fromAbove":       "Geerbt",
		"showsThings":     "Dinge erben",
		"people":          "Personen",
		"makeOneHere":     "Hier eines erstellen",
		"useAbove":        "Das geerbte wieder verwenden",
		"hiddenHere":      "Hier deaktiviert",
		"add":             "Hinzufügen",
		"removeHere":      "Löschen",
		"chat":            "Chat",
		"loading":         "Wird geladen…",
		"views":           "Ansichten",
		"closeView": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.coding.closeView: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s schließen", argStr(args, 0)), nil
		}),
		"unseen": "Neu",
		"sessionThings": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.coding.sessionThings: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Dinge · %s", argNumStr(args, 0)), nil
		}),
		"sessionThingsTitle": "Dinge dieser Sitzung",
		"hereNamed": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.coding.hereNamed: expected 2 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 1) == 1, func() string { return fmt.Sprintf("%s ist hier", argStr(args, 0)) }, func() string { return fmt.Sprintf("%s sind hier", argStr(args, 0)) }), nil
		}),
		"hereMore": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.coding.hereMore: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s weitere", argNumStr(args, 0)), nil
		}),
		"hereShare": "Teilen",
	},
}
