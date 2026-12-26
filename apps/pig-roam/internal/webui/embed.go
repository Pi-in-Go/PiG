package webui

import (
	"embed"
	"encoding/json"
	"fmt"
)

//go:embed dist/*
var DistFS embed.FS

// FileMeta describes a single built asset in dist/manifest.json.
type FileMeta struct {
	SHA256 string `json:"sha256"`
	Bytes  int    `json:"bytes"`
}

// Manifest describes the embedded PiG Roam v2 web bundle.
type Manifest struct {
	EntryScript    string              `json:"entryScript"`
	EntryStyle     string              `json:"entryStyle"`
	IndexHTML      string              `json:"indexHtml"`
	HostNamespaces []string            `json:"hostNamespaces"`
	Files          map[string]FileMeta `json:"files"`
}

// LoadManifest parses dist/manifest.json from the embedded bundle.
func LoadManifest() (Manifest, error) {
	raw, err := DistFS.ReadFile("dist/manifest.json")
	if err != nil {
		return Manifest{}, fmt.Errorf("read embedded webui manifest: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return Manifest{}, fmt.Errorf("parse embedded webui manifest: %w", err)
	}
	return m, nil
}
