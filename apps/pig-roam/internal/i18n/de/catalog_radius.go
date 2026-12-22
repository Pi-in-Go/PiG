package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogRadius is the German translation catalog for pi.radius (upstream catalogs/radius.ts).
var catalogRadius = surfaces.Translation{
	Namespace: "pi.radius",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"plugin":                    "Radius",
		"accountTitle":              "Radius",
		"radiusMachine":             "Radius-Rechner",
		"modelProviderTitle":        "Radius (Konto dieses PiG Roam)",
		"modelProviderConnected":    "Angemeldet · über das Radius-Konto dieses PiG Roam",
		"modelProviderNotConnected": "Nicht angemeldet: Melde dich zuerst bei Radius an",
		"modelProviderModels":       "Modelle",
		"modelProviderSearch":       "Modelle suchen",
		"modelProviderNoneFound":    "Kein passendes Modell.",
		"modelProviderOpenSignIn":   "Radius-Konto dieses PiG Roam öffnen",
		"tickManage":                "Verwalten",
		"tickEdit":                  "Bearbeiten",
		"signedOut":                 "Dieses PiG Roam ist nicht bei Radius angemeldet. Melde dich einmal an: Radius-Rechner, Radius-Modelle und Fernzugriff verwenden dieses Konto und werden deiner Organisation berechnet.",
		"signIn":                    "Bei Radius anmelden",
		"code":                      "Code",
		"approveAt":                 "Bestätigen unter",
		"openRadius":                "Radius öffnen",
		"codeHint": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.radius.codeHint: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Gib den Code bei Radius ein, um dieses PiG Roam anzumelden. Er ist bis %s gültig; diese Seite fährt fort, sobald du ihn bestätigst.", argStr(args, 0)), nil
		}),
		"ownerSigningIn": "Ein Eigentümer meldet dieses PiG Roam bei Radius an.",
		"cancel":         "Abbrechen",
		"signInHeading":  "Konto",
		"signedInAs":     "Angemeldet als",
		"userIn": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.radius.userIn: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s in %s", argStr(args, 0), argStr(args, 1)), nil
		}),
		"gateway":           "Radius",
		"signInAgainLine":   "Radius lässt dieses PiG Roam nicht mehr herein: Melde dich erneut an.",
		"signInAgain":       "Erneut anmelden",
		"signOut":           "Von Radius abmelden",
		"signOutTitle":      "Dieses PiG Roam von Radius abmelden?",
		"signOutHint":       "Radius-Rechner werden getrennt und Radius-Modelle antworten nicht mehr, bis dieses PiG Roam erneut angemeldet wird. Die Dinge in PiG Roam bleiben erhalten.",
		"signOutConfirm":    "Abmelden",
		"details":           "Details",
		"copied":            "Kopiert",
		"copyCode":          "Code kopieren",
		"copy":              "Kopieren",
		"copyCommand":       "Befehl kopieren",
		"ownerOnly":         "Nur ein Eigentümer darf dieses PiG Roam bei Radius anmelden: Das Radius-Konto gehört dem Eigentümer.",
		"ownerOnlyMachines": "Nur ein Eigentümer darf ändern, welche Radius-Rechner in PiG Roam sind: Sie verbinden sich über das Radius-Konto des Eigentümers.",
		"ownerOnlyModels":   "Nur ein Eigentümer darf ändern, ob Radius-Modelle in PiG Roam sind: Sie werden der Organisation des Eigentümers berechnet.",
		"ownerOnlyProvider": "Nur ein Eigentümer darf den Radius-Modellanbieter hinzufügen: Er verwendet das Radius-Konto des Eigentümers.",
		"notSignedIn":       "Dieses PiG Roam ist nicht bei Radius angemeldet: Ein Eigentümer meldet es über Radius in PiG Roams Dingen an.",
		"signInRefused":     "Radius lässt dieses PiG Roam nicht mehr herein: Ein Eigentümer meldet es über Radius in PiG Roams Dingen erneut an.",
		"denied":            "Das Anmelden wurde bei Radius abgelehnt.",
		"expired":           "Der Code ist vor der Bestätigung abgelaufen: Melde dich erneut an.",
		"unreachable":       "Radius ist von diesem Rechner nicht erreichbar: Prüfe das Netzwerk.",
		"radiusFailed":      "Radius konnte dies momentan nicht ausführen: Die Antwort steht in den Details.",
		"noSignInAgain":     "Dieser Modellanbieter verwendet das Radius-Konto dieses PiG Roam: Ein Eigentümer meldet sich über Radius in PiG Roams Dingen an.",
		"machines":          "Deine Rechner bei Radius",
		"syncSwitch":        "Meine Radius-Rechner zu PiG Roam hinzufügen",
		"syncHint":          "Jeder Rechner erscheint automatisch in PiG Roam und verschwindet, wenn er Radius verlässt. Ein in PiG Roam gelöschter Rechner bleibt entfernt, bis du ihn hier wieder hinzufügst.",
		"models":            "Radius-Modelle",
		"modelsSwitch":      "Radius-Modelle zu PiG Roam hinzufügen",
		"modelsHint":        "Ein Radius-Modellanbieter erscheint in PiG Roam, solange dieses PiG Roam angemeldet ist. Wenn du ihn in PiG Roam löschst, wird dies ausgeschaltet; wenn du dies ausschaltest, wird er gelöscht.",
		"tools":             "Radius-Werkzeuge",
		"toolsSwitch":       "Radius-Werkzeuge zu PiG Roam hinzufügen",
		"toolsHint":         "Ein MCP-Server namens radius erscheint in PiG Roam, solange dieses PiG Roam angemeldet ist, damit Agenten die Werkzeuge von Radius mit diesem Konto verwenden können. Wenn du ihn in PiG Roam löschst, wird dies ausgeschaltet; wenn du dies ausschaltest, wird er gelöscht.",
		"ownerOnlyTools":    "Nur ein Eigentümer darf ändern, ob Radius-Werkzeuge in PiG Roam sind: Sie handeln mit dem Radius-Konto des Eigentümers.",
		"mcpSource":         "das Radius-Konto dieses PiG Roam",
		"mcpSignedOut":      "Dieses PiG Roam ist nicht bei Radius angemeldet: Melde es über Radius in PiG Roams Dingen an.",
		"noMachines":        "Noch keine Rechner bei Radius: Füge oben einen hinzu.",
		"listing":           "Rechner werden bei Radius abgefragt…",
		"online":            "Online",
		"offline":           "Offline",
		"unknown":           "Unbekannt",
		"lastSeen": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.radius.lastSeen: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Zuletzt gesehen: %s", argStr(args, 0)), nil
		}),
		"inPi":          "In PiG Roam",
		"deletedByHand": "In PiG Roam gelöscht",
		"notInPi":       "Noch nicht in PiG Roam",
		"addBack":       "Wieder hinzufügen",
		"addToPi":       "Zu PiG Roam hinzufügen",
		"addMachine":    "Rechner hinzufügen",
		"addHint":       "Führe einen dieser Befehle auf dem Rechner aus, den du hinzufügen möchtest. Er installiert den Radius-Agenten (pi-env), der den Rechner mit Radius verbindet. Danach erscheint er hier in deinen Rechnern und automatisch in PiG Roam, solange der Schalter eingeschaltet ist.",
		"asking":        "Code wird bei Radius angefragt…",
		"expires": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.radius.expires: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Der Code ist einmalig bis %s gültig.", argStr(args, 0)), nil
		}),
		"shell":              "macOS und Linux",
		"powershell":         "Windows (PowerShell)",
		"newCode":            "Neuer Code",
		"machine":            "Rechner",
		"machineId":          "Radius-ID",
		"atRadius":           "Bei Radius",
		"gone":               "Nicht mehr bei Radius aufgeführt",
		"ready":              "Bereit",
		"unavailable":        "Nicht verfügbar",
		"remove":             "Von Radius entfernen",
		"removeTitle":        "Diesen Rechner von Radius entfernen?",
		"removeHint":         "Radius vergisst den Rechner und trennt seinen Agenten: Kein PiG Roam erreicht ihn, bis er erneut hinzugefügt wird. Ist der Schalter eingeschaltet, wird er auch aus PiG Roam entfernt.",
		"removeConfirm":      "Entfernen",
		"removed":            "Von Radius entfernt.",
		"notListed":          "Dieser Rechner gehört momentan nicht zu deinen Rechnern bei Radius.",
		"notAgent":           "Nur der Agent einer Sitzung, der auf diesem Rechner arbeitet, darf sich mit ihm verbinden.",
		"staleTarget":        "Diese Verbindung zum Rechner ist nicht mehr gültig: Frage den Rechner erneut an.",
		"machineOffline":     "Der Rechner ist nicht mit Radius verbunden: Er ist ausgeschaltet, im Ruhezustand oder sein pi-env-Agent läuft nicht. Starte ihn und versuche es erneut.",
		"machineRemoved":     "Der Rechner wurde von Radius entfernt: Registriere ihn erneut oder lösche dieses Ding.",
		"connectFailed":      "Die Verbindung zum Rechner über Radius ist fehlgeschlagen: Die Details enthalten die Ursache.",
		"remote":             "Fernzugriff",
		"remoteSwitch":       "Dieses PiG Roam bei Radius registrieren",
		"remoteHint":         "Dieses PiG Roam erscheint in deinen PiG Roams bei Radius, und du öffnest es dort von überall, angemeldet als du. Nur du: Niemand sonst kommt über Radius hinein.",
		"remoteStatus":       "Verbindung",
		"remoteOff":          "Aus",
		"remoteConnecting":   "Verbindet…",
		"remoteConnected":    "Verbunden",
		"remoteRetrying":     "Neuer Versuch",
		"remoteOpen":         "Bei Radius öffnen",
		"ownerOnlyRemote":    "Nur ein Eigentümer darf dieses PiG Roam bei Radius registrieren: Es öffnet das PiG Roam für das Radius-Konto des Eigentümers.",
		"remoteFailed":       "Radius hat die Verbindung dieses PiG Roam abgelehnt: Die Details enthalten die Antwort.",
		"remoteNotEnabled":   "Radius hat PiG Roams für dieses Konto noch nicht freigeschaltet. Frage deine Radius-Administration; dieses PiG Roam versucht es weiter.",
		"remoteTaken":        "Ein anderes PiG Roam mit dieser Registrierung ist mit Radius verbunden (eine Kopie der Daten dieses PiG Roam?). Dieses PiG Roam verbindet sich, sobald es geht.",
		"remoteRateLimited":  "Dieses PiG Roam hat sich zu oft mit Radius verbunden. Es versucht es in einer Minute erneut.",
		"remoteLost":         "Die Verbindung zu Radius ist abgebrochen. Dieses PiG Roam verbindet sich erneut.",
		"remoteSignIn":       "Radius",
		"remoteSigningIn":    "Anmeldung…",
		"remoteSignInFailed": "Radius konnte dich nicht bei diesem PiG Roam anmelden. Lade die Seite neu, um es erneut zu versuchen.",
		"forwardsSignedOut":  "Dieses PiG Roam ist nicht bei Radius angemeldet: Ein Eigentümer meldet es in den Einstellungen des Radius-Dings in Global an, um Ports weiterzuleiten.",
		"forwardsRemoteOff":  "Der Fernzugriff ist aus: Ein Eigentümer schaltet unter Fernzugriff in den Einstellungen des Radius-Dings „Dieses PiG Roam bei Radius registrieren“ ein, um Ports dieses Geräts weiterzuleiten.",
		"noForward":          "Diese Portweiterleitung gibt es nicht mehr.",
		"tooManyForwards": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.radius.tooManyForwards: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Dieses Gerät hat schon %s Portweiterleitungen: Schließe zuerst eine.", argNumStr(args, 0)), nil
		}),
		"ownPort": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.radius.ownPort: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Port %s gehört diesem PiG Roam selbst: Er wird nie weitergeleitet.", argNumStr(args, 0)), nil
		}),
		"forwardsFailed":    "Die Portweiterleitungen des Rechners waren nicht erreichbar: Die Details sagen, was schiefging.",
		"machineNoForwards": "Der Radius-Agent (pi-env) dieses Rechners ist zu alt, um Ports weiterzuleiten: Aktualisiere ihn auf dem Rechner.",
	},
}
