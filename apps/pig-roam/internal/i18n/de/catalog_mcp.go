package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogMcp is the German translation catalog for pi.mcp (upstream catalogs/mcp.ts).
var catalogMcp = surfaces.Translation{
	Namespace: "pi.mcp",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"plugin":             "MCP-Server",
		"kindTitle":          "MCP-Server",
		"tickRead":           "Status und Werkzeuge ansehen",
		"tickUse":            "Seine Werkzeuge verwenden",
		"tickEdit":           "Ändern und neu verbinden",
		"connectsThrough":    "Verbindet über",
		"http":               "Webadresse",
		"stdio":              "Programm auf „Dieses Gerät“",
		"url":                "Adresse",
		"urlPlaceholder":     "https://example.com/mcp",
		"command":            "Befehl",
		"commandPlaceholder": "npx -y @modelcontextprotocol/server-everything",
		"folder":             "Ordner",
		"folderPlaceholder":  "Benutzerordner",
		"stdioLine":          "PiG Roam startet das Programm auf „Dieses Gerät“, unter dem Konto, unter dem PiG Roam läuft, und spricht über seine Ein- und Ausgabe mit ihm.",
		"missingUrl":         "Gib die Adresse des Servers ein (http:// oder https://).",
		"missingCommand":     "Gib den Befehl ein, der den Server startet.",
		"badFolder":          "Der Ordner ist ein vollständiger Pfad, der mit / beginnt.",
		"save":               "Speichern",
		"reconnect":          "Neu verbinden",
		"tools":              "Werkzeuge",
		"noTools":            "Der Server bietet keine Werkzeuge an.",
		"connecting":         "Verbinde…",
		"connected":          "Verbunden",
		"connectedTools": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.mcp.connectedTools: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "Verbunden · 1 Werkzeug" }, func() string { return fmt.Sprintf("Verbunden · %s Werkzeuge", argNumStr(args, 0)) }), nil
		}),
		"signIn":      "Du musst dich anmelden",
		"failed":      "Keine Verbindung möglich",
		"retrying":    "PiG Roam versucht es gleich erneut.",
		"details":     "Details",
		"copied":      "Kopiert",
		"unreachable": "Der Server ist nicht erreichbar. Prüfe die Adresse und ob der Server läuft.",
		"httpStatus": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.mcp.httpStatus: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Der Server antwortete mit HTTP %s. Prüfe die Adresse.", argNumStr(args, 0)), nil
		}),
		"notMcp":            "Der Server hat nicht wie ein MCP-Server geantwortet.",
		"serverError":       "Der Server hat mit einem Fehler geantwortet.",
		"noProgram":         "Das Programm wurde nicht gefunden. Prüfe den Befehl und, falls angegeben, den Ordner.",
		"exited":            "Das Programm hat sich beendet, bevor es geantwortet hat.",
		"closed":            "Der Server hat die Verbindung beendet.",
		"timedOut":          "Der Server hat nicht rechtzeitig geantwortet.",
		"connectFailed":     "PiG Roam konnte sich nicht mit dem Server verbinden.",
		"signInNeeded":      "Der Server verlangt, dass du dich anmeldest.",
		"signInAgainNeeded": "Der Server verlangt, dass du dich erneut anmeldest.",
		"signInBrowser":     "Im Browser anmelden",
		"signInLoopback":    "Stattdessen eine lokale Rücksprungadresse verwenden",
		"signInStartFailed": "PiG Roam konnte das Anmelden nicht starten. Versuche es erneut oder verwende eine lokale Rücksprungadresse.",
		"signInAction":      "Anmelden",
		"signInAgainAction": "Erneut anmelden",
		"signOut":           "Abmelden",
		"addressChanged":    "Die Adresse des Servers hat sich geändert, während du dich angemeldet hast. Melde dich erneut an.",
		"stdioNeedsDevice":  "Nur wer „Dieses Gerät“ verwenden darf, kann darauf ein Programm ausführen.",
		"notConnected":      "Der Server ist nicht verbunden.",
		"sourceFixed":       "Die Adresse dieses Servers und wie PiG Roam sich dort anmeldet, kommen aus einem anderen Teil von PiG Roam und können hier nicht geändert werden.",
		"sourceGoneLabel":   "ein Konto, das es nicht mehr gibt",
		"sourceGoneProblem": "Das Konto, mit dem sich PiG Roam bei diesem Server anmeldet, ist nicht mehr in PiG Roam.",
		"signedInThrough": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.mcp.signedInThrough: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Angemeldet über %s", argStr(args, 0)), nil
		}),
		"filesTitle":    "mcp.json",
		"filesTickRead": "Sehen, welche Dateien ihre Server starten",
		"filesTickEdit": "Ändern, welche Dateien ihre Server starten",
		"filesNote":     "Startet die MCP-Server aus mcp.json-Dateien dort, wo die Agenten arbeiten, als Programme auf dem Rechner der Sitzung.",
		"machineFile":   "Die Datei des Rechners (~/.pig-roam/mcp.json)",
		"projectFile":   "Die Datei des Projekts (.pi/mcp.json)",
		"filesHidden":   "Hier deaktiviert: Hier und darunter laufen keine mcp.json-Server.",
		"noMachine":     "Die Agenten dürfen hier nicht auf diesem Rechner arbeiten, daher kann sein Programm nicht starten.",
		"filesReading":  "Wird gelesen…",
		"filesStopped":  "Die Sitzung läuft nicht: Ihre mcp.json-Server starten mit ihr.",
		"filesNone":     "Hier laufen keine mcp.json-Server.",
		"filesOther":    "In dieser Sitzung gilt eine nähere mcp.json-Einstellung.",
		"notLoaded":     "Nicht geladen",
		"fileOff": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.mcp.fileOff: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s ist vorhanden, wird hier aber nicht gelesen: Sein Schalter ist aus.", argStr(args, 0)), nil
		}),
		"projectFileOff": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.mcp.projectFileOff: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s ist vorhanden, wird hier aber nicht gelesen: Schalte oben „Die Datei des Projekts“ ein (zuerst „Hier überschreiben“ im Projekt).", argStr(args, 0)), nil
		}),
		"filesNoMachine": "Die Agenten dürfen nicht auf dem Rechner der Sitzung arbeiten, daher laufen keine mcp.json-Server.",
	},
}
