package de

import "github.com/Pi-in-Go/PiG/chord/next/surfaces"

// catalogEnvironments is the German translation catalog for pi.environments (upstream catalogs/environments.ts).
var catalogEnvironments = surfaces.Translation{
	Namespace: "pi.environments",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"plugin":       "Rechner",
		"tickRead":     "Ansehen",
		"tickUse":      "Verwenden",
		"tickWork":     "Hier arbeiten",
		"machines":     "Rechner",
		"thisDevice":   "Dieses Gerät",
		"notHere":      "Dieser Rechner ist hier nicht verfügbar.",
		"noUse":        "Du darfst diesen Rechner hier nicht verwenden.",
		"noWork":       "Agenten dürfen hier nicht auf diesem Rechner arbeiten.",
		"machinesLine": "Die Rechner, auf denen die Sitzungen hier arbeiten dürfen.",
	},
}
