package roamthings

import (
	"context"
	"fmt"
)

// Making a thing through a held Workspace reference (`makeThrough`).
// Upstream: apps/p4/src/things/held-make.ts.

// MakeFields holds the name and input supplied to a make call.
type MakeFields[I any] struct {
	Name  string
	Input I
}

// WorkspaceMakeHandle is a held Workspace's makeThing capability (nil MakeThing means
// the internal `make` tick was not granted).
type WorkspaceMakeHandle struct {
	MakeThing func(ctx context.Context, kind, name string, input any) (string, error)
}

// MakeThrough calls workspace.MakeThing for kindName, refusing with CodeForbidden when
// the holder does not have the `make` tick (MakeThing == nil).
func MakeThrough[I any](ctx context.Context, workspace WorkspaceMakeHandle, kindName string, fields MakeFields[I]) (string, error) {
	if workspace.MakeThing == nil {
		return "", newForbidden(fmt.Sprintf("things: no Make for %s in this workspace", kindName))
	}
	return workspace.MakeThing(ctx, kindName, fields.Name, fields.Input)
}
