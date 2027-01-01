// SPDX-License-Identifier: MIT

package runtime

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"

	chordapp "github.com/Pi-in-Go/PiG/chord/nextnode/app"
)

// Stage all worker payloads before changing the destination. On a different
// computer the Chord application can have another instance name. Accept only
// this bundle's original app and exact address. Rewrite the app name, never
// the key or the data. Chord still validates and imports each worker itself.
func stageBackupWorker(ctx context.Context, item BackupChordArchive, source, target, path string) error {
	if item.Kind != SessionHostKind.Kind || strings.TrimSpace(item.Key) == "" {
		return errors.New("invalid session address")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	var readErr error
	var manifest, worker, server bool
	writeErr := chordapp.WriteTar(f, func(yield func(chordapp.TarEntry) bool) {
		raw := base64.NewDecoder(base64.StdEncoding.Strict(), strings.NewReader(item.Archive64))
		readErr = chordapp.ReadTar(raw, func(e chordapp.TarRead) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if e.Kind == chordapp.TarDirectory {
				return nil
			}
			if !manifest && e.Path != "manifest.json" {
				return errors.New("missing worker manifest")
			}
			switch e.Path {
			case "manifest.json":
				if manifest || e.Size > 64<<10 {
					return errors.New("invalid worker manifest")
				}
				body, err := io.ReadAll(e.Data)
				if err != nil {
					return err
				}
				var m chordapp.ArchiveManifest
				if err := json.Unmarshal(body, &m); err != nil {
					return err
				}
				if m.Format != chordapp.ArchiveFormat || m.App != "pig-roam-"+source || m.Address.Kind != item.Kind || m.Address.Key != item.Key {
					return errors.New("worker manifest does not match the backup")
				}
				m.App = "pig-roam-" + target
				body, err = json.Marshal(m)
				if err != nil {
					return err
				}
				e.Size = int64(len(body))
				e.Data = bytes.NewReader(body)
				manifest = true
			case "store.archive":
				if worker {
					return errors.New("duplicate worker store")
				}
				worker = true
			case "server.archive":
				if server {
					return errors.New("duplicate server data")
				}
				server = true
			default:
				if !strings.HasPrefix(e.Path, "files/") {
					return errors.New("unexpected worker archive entry")
				}
			}
			if !yield(chordapp.TarEntry{Path: e.Path, Size: e.Size, Data: e.Data}) {
				return io.ErrClosedPipe
			}
			return nil
		})
		if readErr == nil {
			_, readErr = io.Copy(io.Discard, raw)
		}
	})
	if err := errors.Join(writeErr, readErr, f.Close()); err != nil {
		return err
	}
	if !worker || !server {
		return errors.New("incomplete worker archive")
	}
	return nil
}
