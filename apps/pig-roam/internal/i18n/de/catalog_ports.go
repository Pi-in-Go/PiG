package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogPorts is the German translation catalog for pi.ports (upstream catalogs/ports.ts).
var catalogPorts = surfaces.Translation{
	Namespace: "pi.ports",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"plugin":          "Portweiterleitungen",
		"kindTitle":       "Portweiterleitungen",
		"hiddenLine":      "Hier deaktiviert: Niemand hier und darunter sieht Portweiterleitungen, und Agenten hier können keine Ports weiterleiten.",
		"tickRead":        "Portweiterleitungen sehen",
		"tickUse":         "Ports weiterleiten",
		"tickManage":      "Portweiterleitungen öffnen und schließen",
		"settingsNote":    "Programme, die an einem Port eines Rechners lauschen, unter einer eigenen Adresse erreichbar.",
		"sessionNote":     "Die Ports, die die Agenten dieser Sitzung weitergeleitet haben.",
		"noForwards":      "Keine Ports weitergeleitet.",
		"forwardPort":     "Port weiterleiten",
		"port":            "Port",
		"name":            "Name",
		"namePlaceholder": "Optional",
		"portOf": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.ports.portOf: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("Port %s", argNumStr(args, 0)), nil
		}),
		"publicLabel":     "Alle mit dem Link",
		"publicHint":      "Alle dürfen sie ohne Anmeldung öffnen. Aus: nur der Eigentümer, angemeldet.",
		"openedByPerson":  "Geöffnet von",
		"openedByAgents":  "Geöffnet von den Agenten von",
		"openedElsewhere": "Nicht von diesem PiG Roam geöffnet",
		"aSession":        "einer Sitzung",
		"aPerson":         "jemandem",
		"publicShort":     "Öffentlich",
		"address":         "Adresse",
		"publicAddress":   "Öffentliche Adresse",
		"noAddress":       "Noch nicht bekannt",
		"open":            "Öffnen",
		"copyLink":        "Link kopieren",
		"copyPublicLink":  "Öffentlichen Link kopieren",
		"copied":          "Kopiert",
		"closeForward":    "Weiterleitung schließen",
		"forward":         "Weiterleiten",
		"badPort":         "Ein Port ist eine Zahl von 1 bis 65535.",
		"cardForwarding":  "Leitet weiter",
		"cardForwarded":   "Weitergeleitet",
		"cardListing":     "Listet",
		"cardListed":      "Gelistet",
		"cardClosing":     "Schließt",
		"cardClosed":      "Geschlossen",
		"cardRuns": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.ports.cardRuns: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "Einen Port weitergeleitet" }, func() string { return fmt.Sprintf("%s Ports weitergeleitet", argNumStr(args, 0)) }), nil
		}),
		"forwardClosed": "Geschlossen",
		"noCarrier":     "Dieser Rechner kann keine Ports weiterleiten.",
		"ownerOnly":     "Nur ein Eigentümer öffnet, ändert und schließt Portweiterleitungen: Sie laufen über das Konto des Eigentümers.",
		"notLetIn":      "Du darfst die Portweiterleitungen dieses Rechners hier nicht sehen.",
		"noMachine":     "Diese Unterhaltung arbeitet auf keinem Rechner und hat daher keine Ports zum Weiterleiten.",
	},
}
