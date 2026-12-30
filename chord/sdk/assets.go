// SPDX-License-Identifier: MIT

package sdk

import (
	"bytes"
	"context"
	"encoding/base64"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// StaticAssetsHandler returns an http.Handler that serves static web UI assets
// from fsys (such as an embed.FS).
//
// It is path-traversal safe, rejects non-GET/HEAD methods, serves index.html
// for "/" and subdirectories containing an index.html, and never produces
// directory listings.
func StaticAssetsHandler(fsys fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if fsys == nil {
			http.NotFound(w, r)
			return
		}
		rel, ok := cleanAssetPath(r.URL.Path)
		if !ok {
			http.Error(w, "invalid path", http.StatusBadRequest)
			return
		}
		content, contentType, found := readAssetFromFS(fsys, rel)
		if !found {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", contentType)
		http.ServeContent(w, r, path.Base(rel), time.Time{}, bytes.NewReader(content))
	})
}

// RemoteAssetsHandler returns an http.Handler that serves a running Go plugin's
// embedded Manifest.WebFS over Chord protocol v6 via WebAssetsContract.
func RemoteAssetsHandler(h host.Host, pluginName string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if h == nil || strings.TrimSpace(pluginName) == "" {
			http.NotFound(w, r)
			return
		}
		rel, ok := cleanAssetPath(r.URL.Path)
		if !ok {
			http.Error(w, "invalid path", http.StatusBadRequest)
			return
		}

		params := delta.NewJsonObject(1)
		params.Set("plugin", pluginName)
		ref, err := h.Get(r.Context(), WebAssetsContract(), params, host.GetOptions{})
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer ref.Release()

		args := delta.NewJsonObject(1)
		args.Set("path", rel)
		res, err := ref.Call("readFile", args, r.Context())
		if err != nil {
			http.Error(w, "plugin asset read failed", http.StatusBadGateway)
			return
		}
		obj, ok := res.(*delta.JsonObject)
		if !ok {
			http.NotFound(w, r)
			return
		}
		found, _ := obj.Value("found").(bool)
		if !found {
			http.NotFound(w, r)
			return
		}
		ct, _ := obj.Value("contentType").(string)
		b64, _ := obj.Value("bodyBase64").(string)
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			http.Error(w, "corrupt plugin asset payload", http.StatusBadGateway)
			return
		}
		if ct == "" {
			ct = http.DetectContentType(raw)
		}
		w.Header().Set("Content-Type", ct)
		http.ServeContent(w, r, path.Base(rel), time.Time{}, bytes.NewReader(raw))
	})
}

// cleanAssetPath normalizes a URL path to a safe relative fs.FS path.
// Returns ("index.html", true) for root "/", or ("", false) on traversal attempts.
func cleanAssetPath(urlPath string) (string, bool) {
	if strings.ContainsRune(urlPath, 0) || strings.ContainsRune(urlPath, '\\') {
		return "", false
	}
	// Reject explicit ".." segments before cleaning so "/../secret" is never silently rewritten to "/secret".
	for seg := range strings.SplitSeq(urlPath, "/") {
		if seg == ".." {
			return "", false
		}
	}
	cleaned := path.Clean("/" + urlPath)
	rel := strings.TrimPrefix(cleaned, "/")
	if rel == "" || rel == "." {
		return "index.html", true
	}
	if !fs.ValidPath(rel) {
		return "", false
	}
	return rel, true
}

func readAssetFromFS(fsys fs.FS, rel string) ([]byte, string, bool) {
	if rel == "" {
		rel = "index.html"
	}
	info, err := fs.Stat(fsys, rel)
	if err != nil {
		return nil, "", false
	}
	if info.IsDir() {
		rel = path.Join(rel, "index.html")
		info, err = fs.Stat(fsys, rel)
		if err != nil || info.IsDir() {
			return nil, "", false
		}
	}
	raw, err := fs.ReadFile(fsys, rel)
	if err != nil {
		return nil, "", false
	}
	ct := mime.TypeByExtension(path.Ext(rel))
	if ct == "" {
		ct = http.DetectContentType(raw)
	}
	return raw, ct, true
}

// webAssetsFacet creates the internal facet that serves Manifest.WebFS over WebAssetsContract.
func webAssetsFacet(manifest Manifest) Facet {
	return DefineFacet(func(h FacetHost, _ FacetSelf) error {
		return h.Serve(WebAssetsContract(), func(_ *delta.JsonObject, _ data.Principal, _ Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"name":    Constant(manifest.Name),
					"version": Constant(manifest.Version),
				},
				Methods: map[string]contracts.MethodFunction{
					"readFile": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						out := delta.NewJsonObject(3)
						out.Set("found", false)
						out.Set("contentType", "")
						out.Set("bodyBase64", "")

						argObj, ok := args.(*delta.JsonObject)
						if !ok {
							return out, nil
						}
						reqPath, _ := argObj.Value("path").(string)
						rel, valid := cleanAssetPath(reqPath)
						if !valid {
							return out, nil
						}
						raw, ct, found := readAssetFromFS(manifest.WebFS, rel)
						if !found {
							return out, nil
						}
						out.Set("found", true)
						out.Set("contentType", ct)
						out.Set("bodyBase64", base64.StdEncoding.EncodeToString(raw))
						return out, nil
					},
				},
			}, nil
		}, ServeOptions{})
	})
}
