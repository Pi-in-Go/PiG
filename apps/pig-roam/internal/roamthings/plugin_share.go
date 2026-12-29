package roamthings

import (
	"context"
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Share's role choice writes, role text formatting, plugin role label union, and party target mapping.
// Upstream: apps/p4/plugins/things/share.ts.

// RoleChoice represents one action chosen from a party's role sheet in Share.
type RoleChoice struct {
	Kind string // "rung" | "extra" | "inherit" | "remove"
	Rung Rung   // Kind == "rung"
	Role string // Kind == "extra" (plugin role name to toggle)
}

// PluginRoles groups offered plugin roles by audience ("people" and "agents").
type PluginRoles struct {
	People []RoleValue
	Agents []RoleValue
}

// ShareWriter is the Share-tick write surface called by WriteRoleChoice.
type ShareWriter interface {
	SetRole(ctx context.Context, party things.Party, role Role, extras []string, thing *string) error
	UnsetRole(ctx context.Context, party things.Party, thing *string) error
}

// RoleText formats a row's rung word followed by its extra plugin roles' labels joined by ", ".
func RoleText(extras []string, roles []RoleValue, rungWord string, text func(contracts.MessageData) string) string {
	parts := make([]string, 0, 1+len(extras))
	parts = append(parts, rungWord)
	for _, name := range extras {
		label := name
		for _, rv := range roles {
			if rv.Name == name {
				if text != nil {
					label = text(rv.Label)
				}
				break
			}
		}
		parts = append(parts, label)
	}
	return strings.Join(parts, ", ")
}

// WriteRoleChoice applies choice to row (on optional thing) via share.
func WriteRoleChoice(ctx context.Context, share ShareWriter, row ShareRow, choice RoleChoice, thing *string) error {
	switch choice.Kind {
	case "rung":
		return share.SetRole(ctx, row.Party, Role(choice.Rung), slices.Clone(row.Extras), thing)
	case "extra":
		var next []string
		if slices.Contains(row.Extras, choice.Role) {
			for _, e := range row.Extras {
				if e != choice.Role {
					next = append(next, e)
				}
			}
		} else {
			next = append(slices.Clone(row.Extras), choice.Role)
		}
		return share.SetRole(ctx, row.Party, row.Role, next, thing)
	case "inherit":
		return share.UnsetRole(ctx, row.Party, thing)
	case "remove":
		return share.SetRole(ctx, row.Party, RoleNone, nil, thing)
	default:
		return newInvalid("things: unknown share role choice: " + choice.Kind)
	}
}

// LabelsOf concatenates people and agents plugin role labels.
func LabelsOf(roles PluginRoles) []RoleValue {
	out := make([]RoleValue, 0, len(roles.People)+len(roles.Agents))
	out = append(out, roles.People...)
	out = append(out, roles.Agents...)
	return out
}

// TargetOf returns the Target opened by clicking party's name in workspace (nil for agents).
func TargetOf(party things.Party, workspace string) *Target {
	switch party.Kind {
	case "person":
		return &Target{Kind: "person", Workspace: workspace, Person: party.Person}
	case "group":
		return &Target{Kind: "group", Workspace: workspace, Group: party.Group}
	default:
		return nil
	}
}
