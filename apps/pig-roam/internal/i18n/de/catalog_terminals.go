package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogTerminals is the German translation catalog for pi.terminals (upstream catalogs/terminals.ts).
var catalogTerminals = surfaces.Translation{
	Namespace: "pi.terminals",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"title":   "Terminals",
		"loading": "Lädt…",
		"numbered": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.terminals.numbered: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s · %s", argStr(args, 0), argNumStr(args, 1)), nil
		}),
		"untitled": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.terminals.untitled: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Terminal %s", argNumStr(args, 0)), nil
		}),
		"byAgent":      "Vom Agenten geöffnet",
		"terminals":    "Terminals",
		"unseenOthers": "Ein anderes Terminal hat neue Ausgabe oder wurde beendet",
		"unseen":       "neue Ausgabe",
		"exitedShort": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.terminals.exitedShort: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("beendet %s", argNumStr(args, 0)), nil
		}),
		"endedShort":  "beendet",
		"newTerminal": "Neues Terminal",
		"resizeList":  "Größe der Terminalliste ändern",
		"newTerminalAt": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.terminals.newTerminalAt: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Neues Terminal: %s", argStr(args, 0)), nil
		}),
		"newTerminalOn": "Neues Terminal auf…",
		"opensAt": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.terminals.opensAt: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Öffnet auf %s", argStr(args, 0)), nil
		}),
		"newElsewhere": "Auf einem anderen Rechner…",
		"machineFolder": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.terminals.machineFolder: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s · %s", argStr(args, 0), argStr(args, 1)), nil
		}),
		"machineGone": "ein Rechner, den es nicht mehr gibt",
		"empty":       "In dieser Sitzung ist kein Terminal offen.",
		"nowhere":     "Diese Sitzung arbeitet nirgends, daher kann hier kein Terminal öffnen.",
		"kill": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.terminals.kill: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Terminal %s beenden", argNumStr(args, 0)), nil
		}),
		"remove": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.terminals.remove: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Terminal %s entfernen", argNumStr(args, 0)), nil
		}),
		"killTitle": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.terminals.killTitle: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Terminal %s beenden?", argNumStr(args, 0)), nil
		}),
		"killText": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.terminals.killText: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("In diesem Terminal läuft %s. Wird das Terminal beendet, endet auch das Programm.", argStr(args, 0)), nil
		}),
		"killUnknown": "In diesem Terminal läuft ein Programm. Wird das Terminal beendet, endet auch das Programm.",
		"killAct":     "Beenden",
		"exited": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.terminals.exited: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Mit Code %s beendet", argNumStr(args, 0)), nil
		}),
		"exitedUnknown":     "Beendet",
		"startAgain":        "Hier neu starten",
		"running":           "Läuft",
		"noKept":            "Auf diesem Rechner läuft kein Terminal dieses PiG Roam.",
		"keptInSessions":    "Terminals in Sitzungen",
		"keptLost":          "Terminals ohne Sitzung",
		"keptUnnamed":       "Ein Terminal",
		"keptHiddenSession": "eine Sitzung, die du nicht sehen kannst",
		"keptArchived": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.terminals.keptArchived: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s (archiviert)", argStr(args, 0)), nil
		}),
		"keptWhere": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.terminals.keptWhere: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s · %s", argStr(args, 0), argStr(args, 1)), nil
		}),
		"keptSince": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.terminals.keptSince: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("seit %s", argStr(args, 0)), nil
		}),
		"killKeptTitle": "Terminal beenden?",
		"killKeptText":  "Sein Programm wird beendet.",
		"killKeptSession": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.terminals.killKeptSession: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Sein Programm wird beendet, und es verlässt %s.", argStr(args, 0)), nil
		}),
		"connecting":  "Verbinde…",
		"unreachable": "Der Rechner ist gerade nicht erreichbar.",
		"input":       "Terminaleingabe",
		"keys":        "Zusätzliche Tasten",
		"ctrl":        "Strg",
		"alt":         "Alt",
		"esc":         "Esc",
		"tabKey":      "Tab",
		"up":          "Hoch",
		"down":        "Runter",
		"left":        "Links",
		"right":       "Rechts",
		"paste":       "Einfügen",
		"pasteTouch":  "Die Zwischenablage kann nicht gelesen werden. Halte das Terminal lange gedrückt, um einzufügen.",
		"pasteKey": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.terminals.pasteKey: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Die Zwischenablage kann nicht gelesen werden. Drücke %s im Terminal, um einzufügen.", argStr(args, 0)), nil
		}),
		"cardTerminal": "Terminal",
		"cardTerminals": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.terminals.cardTerminals: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "Ein Terminal verwendet" }, func() string { return fmt.Sprintf("Terminals %s-mal verwendet", argNumStr(args, 0)) }), nil
		}),
		"cardOpenTerminal": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.terminals.cardOpenTerminal: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Terminal %s öffnen", argNumStr(args, 0)), nil
		}),
		"restarting":      "Die Terminals starten neu. Versuche es gleich erneut.",
		"noKeptTerminals": "Dieser Rechner kann keine Terminals halten: Er braucht einen neueren pi-env-Daemon.",
		"noTerminal":      "Dieses Terminal gibt es nicht mehr.",
		"noSignIn":        "Terminals öffnen nur in einem angemeldeten Browser.",
		"notPresent":      "Du bist nicht in dieser Sitzung.",
		"tooManyTerminals": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.terminals.tooManyTerminals: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Die Agenten haben hier schon %s Terminals laufen: Schließe zuerst eines.", argNumStr(args, 0)), nil
		}),
		"notWorkedOn": "Keine Unterhaltung dieser Sitzung arbeitet auf diesem Rechner.",
		"windowEnded": "Das Programm in diesem Terminal ist beendet.",
		"unknownKey": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.terminals.unknownKey: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s ist kein Tastenname.", argStr(args, 0)), nil
		}),
		"badPattern": "Das Muster ist kein regulärer Ausdruck.",
		"noWindow": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.terminals.noWindow: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("In dieser Sitzung gibt es kein Terminal %s.", argStr(args, 0)), nil
		}),
		"interrupted": "Ein Neustart hat diesen Aufruf unterbrochen: Was er getan hat, ist unbekannt.",
	},
}
