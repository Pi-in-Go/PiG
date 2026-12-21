package files

import (
	"path"
	"strings"
)

// File type, inert media MIME classification, and preview classification ported from
// apps/p4/plugins/files/file-type.ts and aligned with internal/server/files_download.go.

// MediaKind identifies a media element category.
type MediaKind string

const (
	MediaImage MediaKind = "image"
	MediaAudio MediaKind = "audio"
	MediaVideo MediaKind = "video"
)

// Media holds the element kind and inert MIME type for a media file (file-type.ts:9).
type Media struct {
	Kind MediaKind `json:"kind"`
	Type string    `json:"type"`
}

type mediaEntry struct {
	ext   string
	media Media
}

var orderedMedia = []mediaEntry{
	{"png", Media{Kind: MediaImage, Type: "image/png"}},
	{"jpg", Media{Kind: MediaImage, Type: "image/jpeg"}},
	{"jpeg", Media{Kind: MediaImage, Type: "image/jpeg"}},
	{"gif", Media{Kind: MediaImage, Type: "image/gif"}},
	{"webp", Media{Kind: MediaImage, Type: "image/webp"}},
	{"avif", Media{Kind: MediaImage, Type: "image/avif"}},
	{"bmp", Media{Kind: MediaImage, Type: "image/bmp"}},
	{"ico", Media{Kind: MediaImage, Type: "image/x-icon"}},
	{"mp3", Media{Kind: MediaAudio, Type: "audio/mpeg"}},
	{"m4a", Media{Kind: MediaAudio, Type: "audio/mp4"}},
	{"aac", Media{Kind: MediaAudio, Type: "audio/aac"}},
	{"wav", Media{Kind: MediaAudio, Type: "audio/wav"}},
	{"flac", Media{Kind: MediaAudio, Type: "audio/flac"}},
	{"ogg", Media{Kind: MediaAudio, Type: "audio/ogg"}},
	{"oga", Media{Kind: MediaAudio, Type: "audio/ogg"}},
	{"opus", Media{Kind: MediaAudio, Type: "audio/ogg"}},
	{"mp4", Media{Kind: MediaVideo, Type: "video/mp4"}},
	{"m4v", Media{Kind: MediaVideo, Type: "video/mp4"}},
	{"mov", Media{Kind: MediaVideo, Type: "video/quicktime"}},
	{"webm", Media{Kind: MediaVideo, Type: "video/webm"}},
	{"ogv", Media{Kind: MediaVideo, Type: "video/ogg"}},
}

var mediaMap = func() map[string]Media {
	m := make(map[string]Media, len(orderedMedia))
	for _, item := range orderedMedia {
		m[item.ext] = item.media
	}
	return m
}()

// PageExtensions lists HTML page extensions (file-type.ts:52).
var PageExtensions = []string{"html", "htm"}

// MarkdownExtensions lists Markdown extensions.
var MarkdownExtensions = []string{"md", "markdown", "mdx"}

// CodeExtensions lists common source/config text extensions.
var CodeExtensions = map[string]bool{
	"go": true, "ts": true, "tsx": true, "js": true, "jsx": true, "mjs": true, "cjs": true,
	"py": true, "rs": true, "rb": true, "java": true, "kt": true, "swift": true,
	"c": true, "h": true, "cc": true, "cpp": true, "hpp": true,
	"sh": true, "zsh": true, "bash": true, "sql": true, "css": true, "scss": true,
	"json": true, "yaml": true, "yml": true, "toml": true, "xml": true, "ini": true,
}

// ExtensionOf returns name's lower-case extension without its dot, or ("", false) if none.
// A leading-dot hidden name with no subsequent dot (e.g. ".png", ".env") has no extension
// (file-type.ts:61).
func ExtensionOf(name string) (string, bool) {
	base := path.Base(strings.ReplaceAll(name, "\\", "/"))
	dot := strings.LastIndexByte(base, '.')
	if dot <= 0 || dot+1 >= len(base) {
		return "", false
	}
	return strings.ToLower(base[dot+1:]), true
}

// MediaOf returns the inert Media type for file name, if it is a supported raster/audio/video format
// (file-type.ts:41). SVG is intentionally excluded.
func MediaOf(name string) (Media, bool) {
	ext, ok := ExtensionOf(name)
	if !ok {
		return Media{}, false
	}
	m, found := mediaMap[ext]
	return m, found
}

// MediaExtensions returns all extensions registered for kind (file-type.ts:47).
func MediaExtensions(kind MediaKind) []string {
	var out []string
	for _, entry := range orderedMedia {
		if entry.media.Kind == kind {
			out = append(out, entry.ext)
		}
	}
	return out
}

// IsPage reports whether name has an HTML page extension ("html" or "htm") (file-type.ts:55).
func IsPage(name string) bool {
	ext, ok := ExtensionOf(name)
	if !ok {
		return false
	}
	for _, pe := range PageExtensions {
		if ext == pe {
			return true
		}
	}
	return false
}

// InertDownloadMIME returns an inert raster/audio/video MIME type by extension, falling back
// to "application/octet-stream" for all other files (including HTML/SVG/JS).
// Matches internal/server/files_download.go:41.
func InertDownloadMIME(name string) string {
	if m, ok := MediaOf(name); ok {
		return m.Type
	}
	return "application/octet-stream"
}

// FileClassification categorizes a file by name for viewer selection.
type FileClassification struct {
	Kind      string `json:"kind"` // "image", "audio", "video", "pdf", "page", "markdown", "code", "text"
	MIME      string `json:"mime"`
	Extension string `json:"ext,omitempty"`
}

// ClassifyFile returns the viewer classification and MIME type for filePath based on its name.
func ClassifyFile(filePath string) FileClassification {
	clean := strings.TrimSpace(filePath)
	ext, ok := ExtensionOf(clean)
	if !ok {
		return FileClassification{Kind: "text", MIME: "text/plain"}
	}
	if ext == "pdf" {
		return FileClassification{Kind: "pdf", MIME: "application/pdf", Extension: ext}
	}
	if IsPage(clean) {
		return FileClassification{Kind: "page", MIME: "text/html", Extension: ext}
	}
	if m, mok := MediaOf(clean); mok {
		return FileClassification{Kind: string(m.Kind), MIME: m.Type, Extension: ext}
	}
	for _, md := range MarkdownExtensions {
		if ext == md {
			return FileClassification{Kind: "markdown", MIME: "text/markdown", Extension: ext}
		}
	}
	if CodeExtensions[ext] {
		return FileClassification{Kind: "code", MIME: "text/plain", Extension: ext}
	}
	return FileClassification{Kind: "text", MIME: "text/plain", Extension: ext}
}
