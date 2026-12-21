package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogLoginImport is the German translation catalog for pi.login-import (upstream catalogs/login-import.ts).
var catalogLoginImport = surfaces.Translation{
	Namespace: "pi.login-import",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"plugin":  "Anmeldungen importieren",
		"title":   "Bestehende Anmeldungen importieren",
		"why":     "Importiere die API-Schlüssel, die dein bestehendes Pi oder PiG verwendet: aus der Umgebung deiner Shell, wo die Anmeldung der Variable folgt, oder als Kopie aus auth.json.",
		"look":    "Nach Anmeldungen suchen",
		"looking": "Suche läuft…",
		"nothing": "Keine Anmeldungen gefunden.",
		"apiKey":  "API-Schlüssel",
		"fromVariable": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.login-import.fromVariable: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Aus %s", argStr(args, 0)), nil
		}),
		"follows": "Folgt der Variable: Eine Änderung in der Umgebung deiner Shell aktualisiert die Anmeldung.",
		"copy":    "Eine Kopie: Eine spätere Änderung an auth.json ändert die Anmeldung nicht.",
		"fromPi":  "Pi-/PiG-auth.json",
		"alsoIn": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.login-import.alsoIn: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Auch in %s", argStr(args, 0)), nil
		}),
		"keyEnding": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.login-import.keyEnding: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("…%s", argStr(args, 0)), nil
		}),
		"import": "Ausgewählte importieren",
		"imported": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.login-import.imported: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s %s importiert.", argNumStr(args, 0), ternaryCount(argInt(args, 0) == 1, func() string { return "Anmeldung" }, func() string { return "Anmeldungen" })), nil
		}),
		"gone": "Die gefundenen Anmeldungen wurden verwendet: Suche erneut.",
	},
}
