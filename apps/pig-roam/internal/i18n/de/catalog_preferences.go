package de

import "github.com/Pi-in-Go/PiG/chord/next/surfaces"

// catalogPreferences is the German translation catalog for pi.preferences (upstream catalogs/preferences.ts).
var catalogPreferences = surfaces.Translation{
	Namespace: "pi.preferences",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"saveFailed": "Deine Einstellung konnte nicht gespeichert werden. Versuche es erneut.",
	},
}
