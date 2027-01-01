//go:build ignore

// Command pack-chord-node packs the plugin host and its vendored Pi sources for go:embed.
package main

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"log"
	"os"
)

func main() {
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	// Walk in name order and omit local timestamps, permissions and the module boundary.
	source := os.DirFS(".")
	err := fs.WalkDir(source, "node", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || path == "node/go.mod" {
			return err
		}
		if !entry.Type().IsRegular() {
			return &fs.PathError{Op: "pack", Path: path, Err: fs.ErrInvalid}
		}
		data, err := fs.ReadFile(source, path)
		if err != nil {
			return err
		}
		w, err := archive.Create(path)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	})
	if err != nil {
		log.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("node.zip", buf.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
}
