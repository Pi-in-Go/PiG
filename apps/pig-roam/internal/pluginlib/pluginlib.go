// SPDX-License-Identifier: MIT

// Package pluginlib holds the page library that Pi Roam's own plugins need: upstream's /v1 modules and the React they
// draw with, built from the pinned upstream source by build.mjs. A page loads it only when such a plugin is on.
package pluginlib

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
)

//go:generate node build.mjs $PI_UPSTREAM dist

//go:embed dist/library.js.gz
var script []byte

//go:embed dist/style.css.gz
var style []byte

//go:embed dist/licenses.txt
var licenses []byte

//go:embed dist/imports.json
var importsJSON []byte

type file struct {
	kind string
	gz   []byte
	etag string
	body func() ([]byte, error)
}

func compressed(text []byte) []byte {
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	_, _ = w.Write(text) // A bytes.Buffer takes every write.
	_ = w.Close()
	return out.Bytes()
}

func newFile(kind string, gz []byte) file {
	sum := sha256.Sum256(gz)
	return file{kind: kind, gz: gz, etag: `"` + hex.EncodeToString(sum[:16]) + `"`, body: sync.OnceValues(func() ([]byte, error) {
		r, err := gzip.NewReader(bytes.NewReader(gz))
		if err != nil {
			return nil, err
		}
		return io.ReadAll(r)
	})}
}

var files = map[string]file{
	"library.js":   newFile("text/javascript; charset=utf-8", script),
	"style.css":    newFile("text/css; charset=utf-8", style),
	"licenses.txt": newFile("text/plain; charset=utf-8", compressed(licenses)),
}

// Imports is every name a plugin's page part may import and the library answers.
func Imports() []string {
	var names []string
	if err := json.Unmarshal(importsJSON, &names); err != nil {
		panic("pluginlib: dist/imports.json: " + err.Error())
	}
	return names
}

// Serve answers a request for one of the library's files, named by the last part of its path. A browser asks again each
// time and gets no body while it has the current one.
func Serve(w http.ResponseWriter, r *http.Request) {
	f, ok := files[path.Base(r.URL.Path)]
	if !ok {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", f.kind)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-cache")
	h.Set("Vary", "Accept-Encoding")
	h.Set("ETag", f.etag)
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		h.Set("Content-Encoding", "gzip")
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(f.gz))
		return
	}
	body, err := f.body()
	if err != nil {
		http.Error(w, "the plugin library is damaged", http.StatusInternalServerError)
		return
	}
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
}
