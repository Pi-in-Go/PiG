package de

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// catalogMentions is the German translation catalog for pi.mentions (upstream catalogs/mentions.ts).
var catalogMentions = surfaces.Translation{
	Namespace: "pi.mentions",
	Locale:    "de",
	Messages: surfaces.Catalog{
		"plugin":          "Erwähnungen",
		"peopleAndAgents": "Personen und Agenten",
		"thingsHere":      "Dinge hier",
		"thingFrom": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 2 {
				return "", fmt.Errorf("pi.mentions.thingFrom: expected 2 args, got %d", len(args))
			}
			return fmt.Sprintf("%s · aus %s", argStr(args, 0), argStr(args, 1)), nil
		}),
		"partyPerson": "Person",
		"partyAgent":  "Agent",
		"mentionedPerson": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.mentions.mentionedPerson: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s · Person", argStr(args, 0)), nil
		}),
		"mentionedAgent": surfaces.MessageFunc(func(lang *surfaces.Language, args ...any) (string, error) {
			if len(args) < 1 {
				return "", fmt.Errorf("pi.mentions.mentionedAgent: expected 1 args, got %d", len(args))
			}
			return fmt.Sprintf("%s · Agent", argStr(args, 0)), nil
		}),
		"workspaces":       "Arbeitsbereiche",
		"workspaceMention": "Arbeitsbereich",
	},
}
