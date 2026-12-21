package de

import "github.com/Pi-in-Go/PiG/chord/next/surfaces"

// catalogHome is the German translation catalog for pi.home (upstream catalogs/home.ts).
var catalogHome = surfaces.Translation{
	Namespace: "pi.home",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"plugin":          "Startseite",
		"app":             "Startseite",
		"apps":            "Apps",
		"aboutRadius":     "Über Radius",
		"aboutRadiusText": "Radius verbindet dieses PiG Roam mit dem Internet: Du erreichst es von überall, meldest dich mit deinem Konto an und teilst Arbeitsbereiche mit anderen.",
	},
}
