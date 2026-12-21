package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogThings is the German translation catalog for pi.things (upstream catalogs/things.ts).
var catalogThings = surfaces.Translation{
	Namespace: "pi.things",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"notGiven":              "Du hast hier keinen Zugriff darauf.",
		"notAvailable":          "Nicht verfügbar",
		"noView":                "Hier gibt es noch keine Ansicht dafür.",
		"selectionUnknown":      "Diese Liste ist nicht verfügbar.",
		"selectionOwners":       "Nur Eigentümer dürfen diese Liste sehen.",
		"catchingUp":            "Dies wurde gerade aktualisiert. Versuche es gleich noch einmal.",
		"notReachable":          "Dies ist von hier aus nicht erreichbar.",
		"tickPresent":           "Anwesend",
		"tickMake":              "Erstellen",
		"tickMove":              "Verschieben",
		"tickHide":              "Deaktivieren",
		"tickRename":            "Umbenennen",
		"tickShare":             "Teilen",
		"tickSetHome":           "Startseite für alle festlegen",
		"tickChange":            "Gruppe verwalten",
		"notOffered":            "Diese Person kann hier nicht hinzugefügt werden: Weise ihr zuerst eine Rolle an einem gemeinsamen Ort zu oder lade sie ein.",
		"markBelow":             "Hier wurde bereits ein neuerer Wert gespeichert.",
		"groupNotManaged":       "Die Mitglieder dieser Gruppe werden von ihrer Verwaltung geändert, nicht hier.",
		"ownersOnly":            "Nur Eigentümer können das tun.",
		"ownerNotRemoved":       "Eigentümer können hier nicht entfernt werden.",
		"fromAboveOnly":         "Nur geerbte Dinge können hier deaktiviert oder aktiviert werden.",
		"staysPrivate":          "Dies bleibt privat, solange seine Agenten außerhalb davon eine Rolle haben.",
		"ownerRow":              "Die Rolle des Eigentümers in PiG Roam ergibt sich aus seinem Eigentümerstatus: Sie kann hier nicht geändert werden.",
		"leafHoldsNoWorkspaces": "Dies kann keine Arbeitsbereiche enthalten.",
		"mayNotMake":            "Du darfst dies hier nicht erstellen.",
		"makePeopleOnly":        "Nur Personen erstellen dies: Bitte eine Person darum.",
		"makeAgentsNoUse":       "Agenten können diesen Typ nicht verwenden und erstellen ihn daher nicht.",
		"makeOneHere":           "Dieser Ort hat bereits eines: Bearbeite es.",
		"makeNeedsViewer":       "Dafür ist hier die Rolle Betrachter erforderlich.",
		"makeNeedsParticipant":  "Dafür ist hier die Rolle Teilnehmer erforderlich.",
		"makeNeedsEditor":       "Dafür ist hier die Rolle Bearbeiter erforderlich.",
		"makeNeedsAdmin":        "Dafür ist hier die Rolle Admin erforderlich.",
		"oneHere":               "Dieser Ort hat bereits eines: Bearbeite es.",
		"notWorkspaceBelow":     "Dies ist kein untergeordneter Arbeitsbereich.",
		"stillMaking":           "Dies wird noch eingerichtet. Versuche es gleich noch einmal.",
		"restoreFromNearest":    "Stelle dies vom nächsten übergeordneten Arbeitsbereich wieder her, der nicht archiviert ist.",
		"mayNotMove":            "Zum Verschieben benötigst du das Recht Verschieben hier und am bisherigen Ort.",
		"mayNotMoveWorkspace":   "Zum Verschieben benötigst du das Recht Verschieben am bisherigen und am neuen Ort.",
		"notMovedHere":          "Dieser Typ von Arbeitsbereich kann nicht hierher verschoben werden.",
		"moveIntoItself":        "Ein Arbeitsbereich kann nicht in sich selbst oder in einen untergeordneten Arbeitsbereich verschoben werden.",
		"makeRefused":           "Dies konnte nicht erstellt werden: Inzwischen hat sich etwas geändert. Versuche es erneut.",
		"keptArchived":          "Dies ist archiviert. Stelle es wieder her, um es erneut zu verwenden.",
		"fixedStays":            "Dies gehört zu seinem Arbeitsbereich: Es kann nicht entfernt oder verschoben werden.",
		"requirementLost":       "Dies konnte nicht erstellt werden: Eine Voraussetzung steht dir nicht mehr zur Verfügung. Versuche es erneut.",
		"aThing":                "Ein Ding",
		"workspaces":            "Arbeitsbereiche",
		"root":                  "Global",
		"anAgent":               "ein Agent",
		"groupOutsideSubtree":   "Diese Gruppe gehört zu einem anderen Arbeitsbereich: Sie kann nur dort und darunter verwendet werden.",
		"notHere":               "Dies ist nicht hier.",
		"close":                 "Schließen",
		"renameFailed": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.things.renameFailed: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Das hat nicht funktioniert: %s", argStr(args, 0)), nil
		}),
	},
}
