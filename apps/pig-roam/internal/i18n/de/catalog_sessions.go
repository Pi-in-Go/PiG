package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogSessions is the German translation catalog for pi.sessions (upstream catalogs/sessions.ts).
var catalogSessions = surfaces.Translation{
	Namespace: "pi.sessions",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"plugin":          "Sitzungen",
		"agentTitle":      "Agent",
		"defaultsTitle":   "Sitzungsvorgaben",
		"defaultsHidden":  "Hier deaktiviert: Neue Sitzungen beginnen hier mit den eingebauten Vorgaben (kein Modell ausgewählt, dein Benutzerordner, geteilt).",
		"sessionTitle":    "Sitzung",
		"fixedLine":       "Teil dieser Sitzung: Kann nicht entfernt oder verschoben werden.",
		"tickRead":        "Lesen",
		"tickSend":        "Senden",
		"tickStop":        "Stoppen",
		"tickConfigure":   "Konfigurieren",
		"tickArchive":     "Subagenten archivieren",
		"tickEdit":        "Bearbeiten",
		"mainNotArchived": "Die Hauptunterhaltung kann nicht archiviert werden.",
		"subagentNotMain": "Ein Subagent kann nicht die Hauptunterhaltung sein.",
		"toolsAgentsOnly": "Nur der Hauptagent wählt die Werkzeuge eines Subagenten.",
		"spawnAgentsOnly": "Nur der Hauptagent startet Subagenten.",
		"agentNameTaken": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.sessions.agentNameTaken: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Ein Subagent namens %s existiert bereits.", argStr(args, 0)), nil
		}),
		"noConversation": "Diese Unterhaltung gehört nicht zu dieser Sitzung.",
		"tooManyMentions": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.sessions.tooManyMentions: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Eine Nachricht kann höchstens %s Personen und Dinge erwähnen.", argNumStr(args, 0)), nil
		}),
		"modelNotOffered":     "Dieses Modell wird für diese Sitzung nicht angeboten.",
		"modelNotOfferedHere": "Dies konnte nicht erstellt werden: Das Modell wird hier nicht mehr angeboten. Wähle ein anderes.",
		"notFullPath":         "Der Ordner muss ein vollständiger Pfad sein.",
		"workEnded":           "Die Arbeit dieser Sitzung ist beendet: Sie wurde archiviert oder entfernt.",
		"noRecent":            "Nur Personen haben zuletzt verwendete Ordner.",
		"noModelYet":          "Noch kein Modell: Melde dich bei einem Modellanbieter an, um eine Sitzung zu starten.",
		"noModelMember":       "Noch kein Modellanbieter: Der Eigentümer dieses PiG Roam meldet sich bei einem an.",
		"signIn":              "Anmelden",
		"loginTitle":          "Bei einem Anbieter anmelden",
		"waySignIn":           "Anmelden",
		"waySignInWhy":        "Mit einem Abo-Konto (ChatGPT, Claude, GitHub Copilot…) oder einem API-Schlüssel: Wähle den Anbieter, dann wie.",
		"save":                "Speichern",
		"noModel":             "Kein Modell",
		"defaultsNote":        "Womit neue Sitzungen hier beginnen.",
		"folderRow":           "Ordner",
		"whereItWorks":        "Wo die Sitzung arbeitet",
		"thisDevice":          "Dieses Gerät",
		"machineFolder": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.sessions.machineFolder: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s · %s", argStr(args, 0), argStr(args, 1)), nil
		}),
		"machineHeading": "Rechner",
		"folderOnMachine": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.sessions.folderOnMachine: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Ordner auf %s", argStr(args, 0)), nil
		}),
		"machineOffline": "offline",
		"machineGone":    "ein nicht mehr vorhandener Rechner",
		"home":           "Benutzerordner",
		"connecting":     "Verbindung wird hergestellt…",
		"browse":         "Durchsuchen…",
		"back":           "Zurück",
		"whereItRuns":    "Wo die Sitzung läuft",
		"fromNextRun":    "ab dem nächsten Durchlauf",
		"cardMoving":     "Wird verschoben nach",
		"cardMoved":      "Ab dem nächsten Durchlauf in",
		"cardEditing":    "Wird geändert",
		"cardEdited":     "Geändert",
		"cardEditedTimes": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.sessions.cardEditedTimes: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Sitzung %s-mal geändert", argNumStr(args, 0)), nil
		}),
		"modelAndWhere": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.sessions.modelAndWhere: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s · %s", argStr(args, 0), argStr(args, 1)), nil
		}),
		"shared":     "Mit Personen hier geteilt",
		"markFailed": "Fehlgeschlagen",
		"markFailedWhy": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.sessions.markFailedWhy: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Fehlgeschlagen: %s", argStr(args, 0)), nil
		}),
		"markUnread":     "Ungelesen",
		"markWorking":    "Arbeitet",
		"choiceLocation": "Ort",
		"choiceModel":    "Modell",
		"choiceDefaults": "Sitzungsvorgaben",
		"followFolder": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.sessions.followFolder: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("Im Ordner des neuen Ortes arbeiten (%s:%s)", argStr(args, 0), argStr(args, 1)), nil
		}),
		"mayNotConfigure":    "Du darfst die Agenten dieser Sitzung nicht konfigurieren.",
		"modelAndFolder":     "Modell und Ordner",
		"modelAndFolderLine": "Womit neue Sitzungen hier beginnen. Bereits laufende Sitzungen behalten ihre Einstellungen.",
	},
}
