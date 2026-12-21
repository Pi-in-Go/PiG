package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogTranscript is the German translation catalog for pi.transcript (upstream catalogs/transcript.ts).
var catalogTranscript = surfaces.Translation{
	Namespace: "pi.transcript",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"plugin":              "Gesprächsverlauf",
		"sessionView":         "Unterhaltung",
		"denied":              "Du kannst diese Unterhaltung nicht lesen.",
		"missing":             "Diese Unterhaltung ist hier nicht vorhanden.",
		"loading":             "Wird geladen…",
		"loadingConversation": "Unterhaltung wird geladen",
		"earlier":             "Frühere Nachrichten",
		"loadingEarlier":      "Frühere Nachrichten werden geladen…",
		"start":               "Beginn der Unterhaltung",
		"gap":                 "Mehr laden",
		"toEnd":               "Zum Ende scrollen",
		"copyAnswer":          "Antwort kopieren",
		"copied":              "Kopiert",
		"thought":             "Nachgedacht",
		"note":                "Notiz",
		"compacted":           "Kontext zusammengefasst",
		"handoff":             "Kontext übergeben",
		"reset":               "Neuer Kontext",
		"compacting":          "Kontext wird zusammengefasst…",
		"stopped":             "Angehalten",
		"answerFailed":        "Die Antwort ist fehlgeschlagen",
		"runFailed":           "Der Durchlauf endete ohne Antwort",
		"pickModel":           "Modell auswählen",
		"used": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.transcript.used: expected 2 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 1) == 1, func() string { return fmt.Sprintf("%s verwendet", argStr(args, 0)) }, func() string { return fmt.Sprintf("%s %s-mal verwendet", argStr(args, 0), argNumStr(args, 1)) }), nil
		}),
		"failures": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.failures: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s fehlgeschlagen", argNumStr(args, 0)), nil
		}),
		"working":  "Arbeitet…",
		"thinking": "Denkt nach…",
		"steps": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.steps: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "1 Schritt" }, func() string { return fmt.Sprintf("%s Schritte", argNumStr(args, 0)) }), nil
		}),
		"stepTime": surfaces.MessageFunc(customMsg_catalogTranscript_stepTime),
		"elapsed":  surfaces.MessageFunc(customMsg_catalogTranscript_elapsed),
		"joined":   surfaces.MessageFunc(customMsg_catalogTranscript_joined),
		"running": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.running: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s wird ausgeführt", argStr(args, 0)), nil
		}),
		"statusRunning":     "Läuft",
		"statusParked":      "Wartet",
		"statusError":       "Fehlgeschlagen",
		"statusInterrupted": "Unterbrochen",
		"statusCancelled":   "Abgebrochen",
		"arguments":         "Argumente",
		"ranScript":         "Ein Skript ausgeführt",
		"runningScript":     "Ein Skript wird ausgeführt",
		"ranScripts": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.ranScripts: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "Ein Skript ausgeführt" }, func() string { return fmt.Sprintf("%s Skripte ausgeführt", argNumStr(args, 0)) }), nil
		}),
		"scriptCalls": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.transcript.scriptCalls: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s%s", ternaryCount(argInt(args, 0) == 1, func() string { return "1 Aufruf" }, func() string { return fmt.Sprintf("%s Aufrufe", argNumStr(args, 0)) }), ternaryCount(argInt(args, 1) == 0, func() string { return "" }, func() string { return fmt.Sprintf(", %s fehlgeschlagen", argNumStr(args, 1)) })), nil
		}),
		"script":     "Skript",
		"output":     "Ausgabe",
		"stepsTitle": "Schritte",
		"stepsEmpty": "Wähle in der Unterhaltung eine Arbeitszeile des Agenten, um ihre Schritte zu sehen.",
		"detail":     "Detailgrad der Unterhaltung",
		"detailLevel": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.detailLevel: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "Nur Antworten" }, func() string {
				return ternaryCount(argInt(args, 0) == 2, func() string { return "Standard" }, func() string {
					return ternaryCount(argInt(args, 0) == 3, func() string { return "Mit Gedanken" }, func() string { return "Jeder Schritt" })
				})
			}), nil
		}),
		"input": "Eingabe",
		"error": "Fehler",
		"images": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.images: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "Bild" }, func() string { return "Bilder" }), nil
		}),
		"noOutput":      "Keine Ausgabe.",
		"outputNotKept": "Die Ausgabe dieses Aufrufs wird nach seinem Ende nicht aufbewahrt.",
		"runningNow":    "Läuft…",
		"copy":          "Kopieren",
		"message":       "Nachricht",
		"placeholder":   "Nachricht an den Agenten…",
		"placeholderTo": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.placeholderTo: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Nachricht an %s…", argStr(args, 0)), nil
		}),
		"restoresSubagent": "Senden stellt diesen Subagenten wieder her",
		"send":             "Senden",
		"steer":            "Steuern",
		"queue":            "Einreihen",
		"stop":             "Stoppen",
		"close":            "Schließen",
		"draftNotSaved":    "Dieser Entwurf kann auf diesem Gerät nicht gespeichert werden: Der Browserspeicher ist voll oder deaktiviert.",
		"suggestions":      "Vorschläge",
		"nothingFound":     "Nichts gefunden",
		"searching":        "Suche läuft…",
		"goInto":           "In diesen Ordner wechseln",
		"more":             "Mehr",
		"mentioned": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.transcript.mentioned: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s · %s", argStr(args, 0), argStr(args, 1)), nil
		}),
		"mentionOpens": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.transcript.mentionOpens: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("@%s, %s", argStr(args, 0), argStr(args, 1)), nil
		}),
		"mentionOpensWarned": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 3 {
				return "", fmt.Errorf("pi.transcript.mentionOpensWarned: expected 3 args, got %d", len(args))
			}
			return fmt.Sprintf("@%s, %s: %s", argStr(args, 0), argStr(args, 1), argStr(args, 2)), nil
		}),
		"unavailable": "PiG Roam kann dies nicht lesen",
		"notRead":     "PiG Roam konnte dies nicht lesen",
		"pasted":      "Eingefügt",
		"pastedText":  "eingefügter Text",
		"lines": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.lines: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "1 Zeile" }, func() string { return fmt.Sprintf("%s Zeilen", argNumStr(args, 0)) }), nil
		}),
		"quoted":         "Zitierte Antwort:",
		"quotedShort":    "Zitat:",
		"quotedResponse": "zitierte Antwort",
		"chipSelected": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 3 {
				return "", fmt.Errorf("pi.transcript.chipSelected: expected 3 args, got %d", len(args))
			}
			return fmt.Sprintf("%s, %s, ausgewählt. Drücke %s, um es zu entfernen", argStr(args, 0), argStr(args, 1), argStr(args, 2)), nil
		}),
		"chipRemoved": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.chipRemoved: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s entfernt", argStr(args, 0)), nil
		}),
		"quote":        "Zitieren",
		"upload":       "Upload",
		"uploadedFile": "Datei",
		"attach":       "Dateien anhängen",
		"uploading": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.uploading: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s wird hochgeladen", argStr(args, 0)), nil
		}),
		"uploadFailedTip": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.uploadFailedTip: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Upload fehlgeschlagen: %s", argStr(args, 0)), nil
		}),
		"didntUpload": surfaces.MessageFunc(customMsg_catalogTranscript_didntUpload),
		"retry":       "Erneut versuchen",
		"leftOut":     surfaces.MessageFunc(customMsg_catalogTranscript_leftOut),
		"dropFiles":   "Dateien zum Anhängen ablegen",
		"modelRefused": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.transcript.modelRefused: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s wurde nicht ausgewählt: %s", argStr(args, 0), argStr(args, 1)), nil
		}),
		"levelRefused": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.transcript.levelRefused: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("Denkstufe %s wurde nicht eingestellt: %s", argStr(args, 0), argStr(args, 1)), nil
		}),
		"sentToday": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.sentToday: expected 1 args, got %d", len(args))
			}
			return formatTimeOpt(lang, argFloat(args, 0), "CLOCK"), nil
		}),
		"sentYesterday": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.sentYesterday: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Gestern %s", formatTimeOpt(lang, argFloat(args, 0), "CLOCK")), nil
		}),
		"sentThisWeek": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.sentThisWeek: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s %s", formatTimeOpt(lang, argFloat(args, 0), "WEEKDAY"), formatTimeOpt(lang, argFloat(args, 0), "CLOCK")), nil
		}),
		"sentThisYear": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.sentThisYear: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s, %s", formatTimeOpt(lang, argFloat(args, 0), "DAY"), formatTimeOpt(lang, argFloat(args, 0), "CLOCK")), nil
		}),
		"sentBefore": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.sentBefore: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s, %s", formatTimeOpt(lang, argFloat(args, 0), "DAY_IN_YEAR"), formatTimeOpt(lang, argFloat(args, 0), "CLOCK")), nil
		}),
		"you":         "Du",
		"messageRole": "Nachricht",
		"someone":     "Jemand",
		"anAgent":     "Agent",
		"subagentFailed": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.subagentFailed: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s · fehlgeschlagen", argStr(args, 0)), nil
		}),
		"openSubagent": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.openSubagent: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s öffnen", argStr(args, 0)), nil
		}),
		"subagentStopped": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.subagentStopped: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s · gestoppt", argStr(args, 0)), nil
		}),
		"showMore": "Mehr anzeigen",
		"showLess": "Weniger anzeigen",
		"imageOf": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.transcript.imageOf: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("Bild %s von %s", argNumStr(args, 0), argNumStr(args, 1)), nil
		}),
		"morePictures": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.morePictures: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("+%s", formatNumberOpt(lang, argFloat(args, 0), "")), nil
		}),
		"pictureCount": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.transcript.pictureCount: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s von %s", formatNumberOpt(lang, argFloat(args, 0), ""), formatNumberOpt(lang, argFloat(args, 1), "")), nil
		}),
		"pictureActions":    "Aktionen",
		"pictureDownload":   "Herunterladen",
		"pictureClose":      "Schließen",
		"picturePrevious":   "Vorheriges Bild",
		"pictureNext":       "Nächstes Bild",
		"queuedSteer":       "Wartend (Steuerung)",
		"queuedFollowUp":    "Wartend (Folgenachricht)",
		"editQueued":        "Bearbeiten",
		"cancelQueued":      "Abbrechen",
		"queuedGone":        "Diese Nachricht wartete nicht mehr.",
		"contextSize":       surfaces.MessageFunc(customMsg_catalogTranscript_contextSize),
		"contextFigureName": surfaces.MessageFunc(customMsg_catalogTranscript_contextFigureName),
		"contextName":       "Kontext",
		"contextShare": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.contextShare: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s belegt", formatNumberOpt(lang, argFloat(args, 0), "PERCENT")), nil
		}),
		"contextUsed": "Belegt",
		"contextFree": "Frei",
		"contextOf": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.contextOf: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("von %s", formatNumberOpt(lang, argFloat(args, 0), "TOKENS")), nil
		}),
		"tokenCount": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.tokenCount: expected 1 args, got %d", len(args))
			}
			return formatNumberOpt(lang, argFloat(args, 0), "TOKENS"), nil
		}),
		"cacheFigure":       surfaces.MessageFunc(customMsg_catalogTranscript_cacheFigure),
		"cacheFigureName":   surfaces.MessageFunc(customMsg_catalogTranscript_cacheFigureName),
		"cacheName":         "Cache-Trefferquote",
		"cacheTitle":        "Cache-Trefferquote, letzte Anfrage",
		"cacheRead":         "Aus dem Cache",
		"cacheWritten":      "In den Cache geschrieben",
		"cacheMissed":       "Nicht im Cache",
		"cacheConversation": "Diese Unterhaltung",
		"share": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.transcript.share: expected 1 args, got %d", len(args))
			}
			return formatNumberOpt(lang, argFloat(args, 0), "PERCENT"), nil
		}),
		"costFigure":     surfaces.MessageFunc(customMsg_catalogTranscript_costFigure),
		"costFigureName": surfaces.MessageFunc(customMsg_catalogTranscript_costFigureName),
		"costName":       "Kosten",
		"costTitle":      "Kosten, diese Unterhaltung",
		"costInput":      "Eingabe",
		"costOutput":     "Ausgabe",
		"costCacheRead":  "Cache-Lesen",
		"costCacheWrite": "Cache-Schreiben",
		"costLast":       "Letzte Antwort",
		"money":          surfaces.MessageFunc(customMsg_catalogTranscript_money),
		"noFigure":       "–",
	},
}
