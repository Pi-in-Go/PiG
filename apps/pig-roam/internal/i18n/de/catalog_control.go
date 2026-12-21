package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogControl is the German translation catalog for pi.control (upstream catalogs/control.ts).
var catalogControl = surfaces.Translation{
	Namespace: "pi.control",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"noWork":          "Zum Anwenden von Änderungen und Neustarten benötigen die Agenten dieser Sitzung das Recht, auf diesem Gerät zu arbeiten.",
		"cardApplying":    "Plugin-Änderungen werden angewendet",
		"cardApplied":     "Plugin-Änderungen angewendet",
		"cardApplyFailed": "Anwenden fehlgeschlagen",
		"cardApplies": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.control.cardApplies: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "Plugin-Änderungen angewendet" }, func() string { return fmt.Sprintf("Plugin-Änderungen %s-mal angewendet", argNumStr(args, 0)) }), nil
		}),
		"cardRestarting":    "Server wird neu gestartet",
		"cardRestarted":     "Server neu gestartet",
		"cardRestartFailed": "Neustart fehlgeschlagen",
		"cardRestarts": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.control.cardRestarts: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "Server neu gestartet" }, func() string { return fmt.Sprintf("Server %s-mal neu gestartet", argNumStr(args, 0)) }), nil
		}),
	},
}
