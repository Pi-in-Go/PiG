package files

import (
	"context"
	"errors"
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/durable/env"
)

// Machine path placement and refusal mapping ported from apps/p4/plugins/files/places.ts.

// MachineHost represents a reachable machine's ExecutionEnv and home directory.
type MachineHost struct {
	Env      env.ExecutionEnv
	Home     string
	Hidden   []string
	Platform string // "posix" or "windows"
}

// Joined joins name onto folder without double slashes at "/" (places.ts:57).
func Joined(folder, name string) string {
	if folder == "/" {
		return "/" + name
	}
	return folder + "/" + name
}

// Placed resolves path on at through symbolic links via CanonicalPath (places.ts:38).
func Placed(ctx context.Context, at MachineHost, path string) (string, error) {
	real, err := at.Env.CanonicalPath(ctx, path)
	if err != nil {
		return "", RefusalOf(err)
	}
	return real, nil
}

// PlacedIn resolves folder through links and joins name onto the resolved folder (places.ts:46).
func PlacedIn(ctx context.Context, at MachineHost, folder, name string) (resolvedFolder, fullPath string, err error) {
	real, err := Placed(ctx, at, folder)
	if err != nil {
		return "", "", err
	}
	return real, Joined(real, name), nil
}

// UnreachableError builds a Chord invalid/args refusal for an unreachable machine (places.ts:68).
func UnreachableError(machine base.ThingId, cause error) error {
	why := ""
	if cause != nil {
		why = ": " + cause.Error()
	}
	msg := Message(MsgUnreachable)
	return data.Invalid(
		data.ReasonArgs,
		fmt.Sprintf("files: machine %s can't be reached%s", machine, why),
		delta.JsonObjectOf("message", messageJSON(msg)),
	)
}

// RefusalOf maps an env.FileError (or generic error) into a localized Chord invalid/args refusal (places.ts:76).
func RefusalOf(err error) error {
	if err == nil {
		return nil
	}
	var ce *data.ChordError
	if errors.As(err, &ce) {
		return ce
	}
	var fe *env.FileError
	if !errors.As(err, &fe) {
		return data.Invalid(data.ReasonArgs, fmt.Sprintf("files: %v", err), nil)
	}
	var msg = messageForFileError(fe)
	return data.Invalid(
		data.ReasonArgs,
		fmt.Sprintf("files: %s", fe.Message),
		delta.JsonObjectOf("message", messageJSON(msg)),
	)
}

func messageForFileError(fe *env.FileError) (msgData any) {
	switch fe.Code {
	case env.FileErrorNotFound:
		return Message(MsgNotFound)
	case env.FileErrorNotDirectory:
		return Message(MsgNotFolder)
	case env.FileErrorIsDirectory:
		return Message(MsgNotFile)
	default:
		return Message(MsgFailed, fe.Message)
	}
}

func messageJSON(m any) delta.JsonValue {
	return m
}
