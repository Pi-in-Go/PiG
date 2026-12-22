package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogFiles is the German translation catalog for pi.files (upstream catalogs/files.ts).
var catalogFiles = surfaces.Translation{
	Namespace: "pi.files",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"title":        "Dateien",
		"fileTitle":    "Datei",
		"noFile":       "Keine Datei geöffnet.",
		"isFolder":     "Dies ist ein Ordner.",
		"openFolder":   "In Dateien öffnen",
		"loading":      "Wird geladen…",
		"empty":        "Dieser Ordner ist leer.",
		"more":         "Mehr",
		"download":     "Herunterladen",
		"folder":       "Ordner",
		"replaceShort": "Bereits vorhanden",
		"replaceYes":   "Ersetzen",
		"sentOf": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.files.sentOf: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s von %s", argStr(args, 0), argStr(args, 1)), nil
		}),
		"uploadProgress": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.files.uploadProgress: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s wird hochgeladen", argStr(args, 0)), nil
		}),
		"cancelUpload": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.files.cancelUpload: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Upload von %s abbrechen", argStr(args, 0)), nil
		}),
		"dismissUpload": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.files.dismissUpload: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Upload von %s ausblenden", argStr(args, 0)), nil
		}),
		"retryUpload": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.files.retryUpload: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Upload von %s erneut versuchen", argStr(args, 0)), nil
		}),
		"uploadHere": "Hier hochladen…",
		"folderMenu": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.files.folderMenu: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Mehr zu %s", argStr(args, 0)), nil
		}),
		"downloadFile": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.files.downloadFile: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s herunterladen", argStr(args, 0)), nil
		}),
		"showMore": "Mehr anzeigen",
		"showLess": "Weniger anzeigen",
		"failedRetry": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.files.failedRetry: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s · Erneut versuchen", argStr(args, 0)), nil
		}),
		"uploadRefused": "Du darfst hier nichts hochladen.",
		"uploadFailed":  "Upload fehlgeschlagen.",
		"attachRefused": "du darfst auf diese Maschine nichts hochladen",
		"attachLost":    "Verbindung verloren",
		"attachAnswered": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.files.attachAnswered: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("die Maschine antwortete %s", argNumStr(args, 0)), nil
		}),
		"tooLarge":      "Diese Datei kann hier nicht angezeigt werden.",
		"imageFailed":   "Dieses Bild kann nicht angezeigt werden.",
		"loadFailed":    "Diese Datei kann nicht geladen werden.",
		"mediaFailed":   "Diese Datei kann hier nicht abgespielt werden.",
		"noPdfViewer":   "Dieser Browser kann PDFs hier nicht anzeigen. Lade die Datei herunter, um sie zu lesen.",
		"viewerText":    "Text",
		"viewerPicture": "Bild",
		"viewerSound":   "Ton",
		"viewerVideo":   "Video",
		"viewerPdf":     "PDF",
		"viewerPage":    "Seite",
		"viewers":       "Anzeigen als",
		"open":          "Datei öffnen",
		"notFound":      "Diese Datei oder dieser Ordner ist hier nicht vorhanden.",
		"notFolder":     "Dies ist kein Ordner.",
		"notFile":       "Dies ist keine Datei.",
		"notPage":       "Dies ist keine HTML-Seite.",
		"noSignIn":      "Melde dich für den Download erneut an.",
		"noMachine":     "Hier steht dir kein Rechner zur Verfügung.",
		"unreachable":   "Dieser Rechner ist momentan nicht erreichbar.",
		"failed": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.files.failed: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Der Rechner meldet: %s", argStr(args, 0)), nil
		}),
		"pickFolder": "Ordner auswählen",
		"pickFile":   "Datei auswählen",
		"useFolder": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.files.useFolder: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s verwenden", argStr(args, 0)), nil
		}),
		"filter":        "Filtern",
		"retry":         "Erneut versuchen",
		"noFolders":     "Hier gibt es keine Ordner.",
		"browse":        "Durchsuchen",
		"fileMention":   "Datei",
		"mentionFolder": "Diesen Ordner erwähnen",
	},
}
