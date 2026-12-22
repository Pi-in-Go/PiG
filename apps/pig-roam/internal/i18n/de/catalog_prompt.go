package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogPrompt is the German translation catalog for pi.prompt (upstream catalogs/prompt.ts).
var catalogPrompt = surfaces.Translation{
	Namespace: "pi.prompt",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"plugin":              "Prompt",
		"kindTitle":           "Anweisungen",
		"agentsFilesHidden":   "Hier deaktiviert: Hier und darunter werden keine AGENTS.md-Dateien gelesen.",
		"tickRead":            "Lesen",
		"tickEdit":            "Bearbeiten",
		"text":                "Anweisungen für die Agenten hier",
		"empty":               "Noch keine Anweisungen.",
		"saving":              "Wird gespeichert…",
		"saved":               "Gespeichert",
		"agentsFilesTitle":    "AGENTS.md-Dateien",
		"agentsFilesNote":     "Fügt AGENTS.md-Dateien zum Prompt des Agenten hinzu.",
		"agentsFilesReading":  "Wird gelesen…",
		"agentsFilesNone":     "Hier gelten keine AGENTS.md-Dateien.",
		"agentsFilesFailed":   "Die AGENTS.md-Dateien konnten nicht gelesen werden.",
		"agentsFilesOther":    "Hier gilt eine nähere AGENTS.md-Einstellung.",
		"agentsFilesDenied":   "Die AGENTS.md-Dateien auf diesem Rechner können nicht angezeigt werden.",
		"agentsFilesNowhere":  "Diese Sitzung arbeitet auf keinem Rechner.",
		"agentsFilesSession":  "Der Agent dieser Sitzung bekommt:",
		"agentsFilesNew":      "Neue Sitzungen hier bekommen:",
		"serverGlobal":        "Der Rechner dieses PiG Roam (global)",
		"machineGlobal":       "Der Rechner der Sitzung (global)",
		"workingFolder":       "Vom Arbeitsordner aufwärts",
		"instructionsSection": "Anweisungen",
		"instructionsLine":    "Was den Agenten hier mitgeteilt wird, die geerbten Anweisungen zuerst.",
		"agentsFilesSection":  "AGENTS.md-Dateien",
		"agentsFilesLine":     "Welche AGENTS.md-Dateien die Agenten hier lesen.",
		"skillsTitle":         "Skills",
		"skillsHidden":        "Hier deaktiviert: Hier und darunter werden keine Skills angeboten.",
		"skillsNote":          "Bietet dem Agenten die Skills auf dem Rechner der Sitzung an.",
		"user":                "Skills des Benutzers",
		"project":             "Skills des Projekts",
		"skillsReading":       "Wird gelesen…",
		"skillsNone":          "Hier gelten keine Skills.",
		"skillsFailed":        "Die Skills konnten nicht gelesen werden.",
		"skillsOther":         "Hier gilt eine nähere Skills-Einstellung.",
		"skillsDenied":        "Die Skills auf diesem Rechner können nicht angezeigt werden.",
		"skillsNowhere":       "Diese Sitzung arbeitet auf keinem Rechner.",
		"skillsSession":       "Der Agent dieser Sitzung bekommt:",
		"skillsNew":           "Neue Sitzungen hier bekommen:",
		"skillsSkipped":       "Ausgelassen:",
		"noDescription":       "Keine Beschreibung.",
		"nameTaken": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.prompt.nameTaken: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Der Name ist schon vergeben an %s.", argStr(args, 0)), nil
		}),
		"skillMention":     "Skill",
		"templatesTitle":   "Prompt-Vorlagen",
		"templatesHidden":  "Hier deaktiviert: Hier und darunter werden keine Prompt-Vorlagen angeboten.",
		"templatesNote":    "Bietet die Prompt-Vorlagen auf dem Rechner der Sitzung zur Auswahl mit / am Anfang einer Nachricht an.",
		"templatesUser":    "Vorlagen des Benutzers",
		"templatesProject": "Vorlagen des Projekts",
		"templatesReading": "Wird gelesen…",
		"templatesNone":    "Hier gelten keine Prompt-Vorlagen.",
		"templatesFailed":  "Die Prompt-Vorlagen konnten nicht gelesen werden.",
		"templatesOther":   "Hier gilt eine nähere Einstellung für Prompt-Vorlagen.",
		"templatesDenied":  "Die Prompt-Vorlagen auf diesem Rechner können nicht angezeigt werden.",
		"templatesNowhere": "Diese Sitzung arbeitet auf keinem Rechner.",
		"templatesSession": "Diese Sitzung bietet an:",
		"templatesNew":     "Neue Sitzungen hier bieten an:",
		"templatesSkipped": "Ausgelassen:",
		"argumentHint": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.prompt.argumentHint: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Argumente: %s", argStr(args, 0)), nil
		}),
	},
}
