package surfaces

import (
	"bytes"
	"compress/gzip"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"weak"

	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/nextnode/http"
	"github.com/Pi-in-Go/PiG/internal/jsstring"
)

// Ports packages/chord/src/node/surfaces/served.ts. The files the surfaces serve (slice 11 §1, §4): base bundles, plugin
// scripts, stylesheets and assets, each named by its content and so cached by clients forever; their types; and their
// compressed copies for clients that accept them.

// ServedFile is a file the server serves: its type and bytes.
type ServedFile struct {
	Mime  string
	Bytes []byte
}

// Served is a served file's response, cached by the browser forever (its path names its content); 404 for none (nil).
// A text file (script, stylesheet, SVG, JSON) or WebAssembly of 1 KiB or more carries Vary: Accept-Encoding and goes
// compressed when accepts (the request's Accept-Encoding) allows it.
//
// Upstream uses Node's built-in Brotli (quality 5). Go's stdlib has no Brotli encoder and adding a third-party Brotli
// dependency is avoided here: acceptsBrotli and Vary: Accept-Encoding are implemented, and compression falls back
// cleanly to stdlib gzip when the client accepts gzip (all browsers sending "gzip, deflate, br").
func Served(found *ServedFile, accepts ...string) http.HttpResponse {
	if found == nil {
		return http.HttpResponse{Kind: http.KindError, Status: 404}
	}
	acceptHeader := ""
	if len(accepts) > 0 {
		acceptHeader = accepts[0]
	}
	compressible := compressibleMimes[found.Mime] && len(found.Bytes) >= compressFrom
	body := found.Bytes
	encoding := ""
	if compressible {
		// Brotli fallback note: upstream encodes with Brotli quality 5 when acceptsBrotli(acceptHeader);
		// without a third-party brotli module in go.mod, fall back cleanly to stdlib gzip when accepted.
		_ = acceptsBrotli(acceptHeader)
		if acceptsGzip(acceptHeader) {
			if compressed, err := gzipOf(found); err == nil {
				body = compressed
				encoding = "gzip"
			}
		}
	}
	size := int64(len(body))
	headers := []http.ResponseHeader{
		// Overrides the baseline's `no-store` for these files only.
		http.HeaderOf("Cache-Control", "private, max-age=31536000, immutable"),
	}
	if compressible {
		headers = append(headers, http.HeaderOf("Vary", "Accept-Encoding"))
	}
	if encoding != "" {
		headers = append(headers, http.HeaderOf("Content-Encoding", encoding))
	}
	return http.HttpResponse{
		Kind: http.KindBytes, Mime: found.Mime, Size: &size,
		Read: func(offset int64, length int, _ host.Ctx) ([]byte, error) {
			// `Uint8Array.subarray` clamps: a range past the end is empty.
			start := min(max(offset, 0), size)
			return body[start:min(start+int64(length), size)], nil
		},
		Headers: headers,
	}
}

// JavaScript is the type of a script.
const JavaScript = "text/javascript; charset=utf-8"

// CSS is the type of a stylesheet.
const CSS = "text/css; charset=utf-8"

// MimeOf is the type of a built asset, by extension.
func MimeOf(path string) string {
	if found, ok := assetTypes[strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))]; ok {
		return found
	}
	return "application/octet-stream"
}

// AssetExtensions are the extensions of the files a build collects as assets (fonts, images, WebAssembly): served under the
// prefix's `assets/`.
var AssetExtensions = []string{"svg", "png", "jpg", "jpeg", "gif", "webp", "woff", "woff2", "ttf", "wasm"}

// assetTypes are the types of the assets builds collect, by extension.
var assetTypes = map[string]string{
	"svg": "image/svg+xml", "png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg", "gif": "image/gif", "webp": "image/webp",
	"woff": "font/woff", "woff2": "font/woff2", "ttf": "font/ttf", "wasm": "application/wasm", "json": "application/json",
	"css": CSS, "js": JavaScript,
}

// compressibleMimes are the types worth compressing: text and WebAssembly (images and fonts are compressed already).
var compressibleMimes = map[string]bool{
	JavaScript:         true,
	CSS:                true,
	"image/svg+xml":    true,
	"application/json": true,
	"application/wasm": true,
}

// compressFrom is the minimum byte length worth compressing: below this the encoding saves less than it costs a client to undo.
const compressFrom = 1024

// refusedCoding matches a quality of 0 (`q=0`, `q=0.0`, `q=0.000`): the coding refused.
var refusedCoding = regexp.MustCompile(`^\s*[qQ]\s*=\s*0(?:\.0{0,3})?\s*$`)

// acceptsBrotli reports whether accepts (an Accept-Encoding header, wire input) names `br` without refusing it (`q=0`).
// `*` is not taken as Brotli: a client that wants it names it, as every browser does over HTTPS.
func acceptsBrotli(accepts string) bool { return acceptsCoding(accepts, "br") }

// acceptsGzip reports whether accepts names `gzip` without refusing it (`q=0`).
func acceptsGzip(accepts string) bool { return acceptsCoding(accepts, "gzip") }

func acceptsCoding(accepts, target string) bool {
	if accepts == "" {
		return false
	}
	for coding := range strings.SplitSeq(accepts, ",") {
		parts := strings.Split(coding, ";")
		if jsstring.ToLower(strings.TrimSpace(parts[0])) != target {
			continue
		}
		return !slices.ContainsFunc(parts[1:], refusedCoding.MatchString)
	}
	return false
}

// compressedCache keeps each ServedFile's compressed copy as long as the file is alive (WeakMap equivalent via weak.Pointer + cleanup).
var compressedCache sync.Map // weak.Pointer[ServedFile] -> *compressedEntry

type compressedEntry struct {
	once sync.Once
	data []byte
	err  error
}

func gzipOf(file *ServedFile) ([]byte, error) {
	key := weak.Make(file)
	raw, loaded := compressedCache.Load(key)
	if !loaded {
		entry := &compressedEntry{}
		var existed bool
		raw, existed = compressedCache.LoadOrStore(key, entry)
		if !existed {
			runtime.AddCleanup(file, func(k weak.Pointer[ServedFile]) {
				compressedCache.Delete(k)
			}, key)
		}
	}
	entry := raw.(*compressedEntry)
	entry.once.Do(func() {
		var buf bytes.Buffer
		w, err := gzip.NewWriterLevel(&buf, gzip.DefaultCompression)
		if err != nil {
			entry.err = err
			return
		}
		if _, err := w.Write(file.Bytes); err != nil {
			_ = w.Close()
			entry.err = err
			return
		}
		if err := w.Close(); err != nil {
			entry.err = err
			return
		}
		entry.data = buf.Bytes()
	})
	if entry.err != nil {
		compressedCache.CompareAndDelete(key, entry)
		return nil, entry.err
	}
	return entry.data, nil
}
