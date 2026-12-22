package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogBackup is the German translation catalog for pi.backup (upstream catalogs/backup.ts).
var catalogBackup = surfaces.Translation{
	Namespace: "pi.backup",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"plugin":       "Sicherung",
		"kindTitle":    "Sicherung",
		"tickManage":   "Verwalten",
		"enabled":      "Dieses PiG Roam sichern",
		"where":        "Speicherort der Sicherungen",
		"newPlace":     "Ein anderer Ordner oder Rechner ist eine neue Sicherung: Jede Sitzung wird vollständig dorthin hochgeladen.",
		"chooseTarget": "Auswählen",
		"otherTarget": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.backup.otherTarget: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Ein Ziel vom Typ %s", argStr(args, 0)), nil
		}),
		"clear":       "Entfernen",
		"serverStore": "Die Daten dieses PiG Roam",
		"notYet":      "Noch nicht gesichert",
		"sessions":    "Sitzungen",
		"synced":      "Gesichert",
		"retrying":    "Erneuter Versuch",
		"paused":      "Pausiert",
		"stopped":     "Angehalten",
		"uploading":   "Wird hochgeladen",
		"retryingWhy": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.backup.retryingWhy: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Erneuter Versuch: %s", argStr(args, 0)), nil
		}),
		"pausedOff":      "Pausiert: Sicherung ist ausgeschaltet",
		"pausedNoTarget": "Pausiert: Kein Speicherort gewählt",
		"stoppedWhy": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.backup.stoppedWhy: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Angehalten: %s", argStr(args, 0)), nil
		}),
		"since": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.backup.since: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Seit %s", formatTimeOpt(lang, argFloat(args, 0), "WHEN")), nil
		}),
		"more":          "Weitere Sitzungen",
		"aSession":      "Eine Sitzung",
		"noSession":     "Diese Sitzung existiert nicht mehr.",
		"folder":        "Ein Ordner",
		"radius":        "Dein Radius-Konto",
		"useRadius":     "In deinem Radius-Konto sichern",
		"restoreTitle":  "Aus einer Sicherung wiederherstellen",
		"restoreWhy":    "Dieses PiG Roam ist neu: Es kann aus seiner Sicherung zu einem deiner PiG Roams werden. Wo liegt die Sicherung?",
		"restoreFolder": "Ein Ordner",
		"restoreWhose":  "Wessen Sicherung?",
		"restoreNone":   "Dort liegt keine Sicherung eines PiG Roam.",
		"restoreDevice": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.backup.restoreDevice: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s · %s", argStr(args, 0), argStr(args, 1)), nil
		}),
		"restoreUnnamed":          "Ein PiG Roam",
		"restoreBack":             "Zurück",
		"restoreDone":             "Dein PiG Roam wird wiederhergestellt… Diese Seite lädt neu, sobald es bereit ist.",
		"radiusSignedOut":         "Dieses PiG Roam ist derzeit nicht bei Radius angemeldet.",
		"radiusOtherOrganization": "Dieses PiG Roam ist bei einer anderen Radius-Organisation angemeldet als der, in der seine Sicherungen liegen.",
		"noTargetType": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.backup.noTargetType: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Hier gibt es kein Sicherungsziel vom Typ %s.", argStr(args, 0)), nil
		}),
		"badTargetSettings": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.backup.badTargetSettings: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Diese Einstellungen passen nicht zum Sicherungsziel: %s", argStr(args, 0)), nil
		}),
		"machineUnavailable": "Der Rechner dieses Ordners ist momentan nicht erreichbar.",
		"folderMissing": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.backup.folderMissing: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Der Ordner %s ist derzeit nicht vorhanden (Laufwerk oder Freigabe nicht verbunden?).", argStr(args, 0)), nil
		}),
		"notAFolder": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.backup.notAFolder: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s ist kein Ordner.", argStr(args, 0)), nil
		}),
		"noAccess": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.backup.noAccess: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("PiG Roam darf nicht in %s schreiben.", argStr(args, 0)), nil
		}),
		"notAbsolute": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.backup.notAbsolute: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s ist kein vollständiger Pfad: Beginne an der Wurzel des Dateisystems.", argStr(args, 0)), nil
		}),
		"insidePiData": "Eine Sicherung darf nicht in PiG Roams eigenem Datenordner liegen.",
		"noTarget":     "Wähle zuerst einen Speicherort für Sicherungen.",
		"notNewPi":     "Dieses PiG Roam ist nicht neu: Eine Wiederherstellung würde seine Daten ersetzen.",
		"noBackupThere": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.backup.noBackupThere: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Hier liegt keine Sicherung von %s.", argStr(args, 0)), nil
		}),
		"restoring": "Eine Wiederherstellung läuft bereits.",
	},
}
