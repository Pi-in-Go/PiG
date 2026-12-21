package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogLayout is the German translation catalog for pi.layout (upstream catalogs/layout.ts).
var catalogLayout = surfaces.Translation{
	Namespace: "pi.layout",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"plugin": "Bereichslayout",
		"resize": "Größe ändern",
		"close": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.layout.close: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s schließen", argStr(args, 0)), nil
		}),
		"closeTab":    "Schließen",
		"closeOthers": "Andere schließen",
		"closeRight":  "Rechts davon schließen",
		"closeAll":    "Alle schließen",
		"hiddenTabs": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.layout.hiddenTabs: expected 1 args, got %d", len(args))
			}
			return ternaryCount(argInt(args, 0) == 1, func() string { return "1 weiterer Tab" }, func() string { return fmt.Sprintf("%s weitere Tabs", argNumStr(args, 0)) }), nil
		}),
		"unseen":    "Neu",
		"tabs":      "Tabs",
		"groupMenu": "Tab-Aktionen",
	},
}
