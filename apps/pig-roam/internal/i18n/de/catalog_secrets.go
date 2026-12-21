package de

import "github.com/Pi-in-Go/PiG/chord/next/surfaces"

// catalogSecrets is the German translation catalog for pi.secrets (upstream catalogs/secrets.ts).
var catalogSecrets = surfaces.Translation{
	Namespace: "pi.secrets",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"itemMissing":    "Der gespeicherte Wert ist nicht mehr verfügbar.",
		"itemUnreadable": "Der gespeicherte Wert kann nicht mehr gelesen werden.",
		"keyMissing":     "Der gespeicherte Wert kann nicht mehr entschlüsselt werden.",
		"accessDenied":   "Du hast keinen Zugriff auf diesen gespeicherten Wert.",
		"vaultFailed":    "Auf den gespeicherten Wert konnte nicht zugegriffen werden. Versuche es erneut.",
	},
}
