package files

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// ViewedFile exposes only the viewer operations on one resolved entry. Its
// identity, not just its path, changes when the reader or the entry changes.
type ViewedFile struct {
	Name string
	Path string
	Size int64
	Text func(context.Context) (*string, error)
	URL  func(context.Context, DownloadLasts) (string, error)
	Page func(context.Context) (string, error)
}

// NewViewedFile binds each operation to the reader's Files reference. A nil
// text result means download-only, distinct from an empty text file.
func NewViewedFile(files *host.Reference, entry FileEntry) *ViewedFile {
	address := func(ctx context.Context, method string, args *delta.JsonObject) (string, error) {
		v, err := files.Call(method, args, ctx)
		if err != nil {
			return "", err
		}
		return v.(*delta.JsonObject).Value("url").(string), nil
	}
	return &ViewedFile{
		Name: entry.Name, Path: entry.Path, Size: entry.Size,
		Text: func(ctx context.Context) (*string, error) {
			v, err := files.Call("read", delta.JsonObjectOf("path", entry.Path), ctx)
			if err != nil {
				return nil, err
			}
			content := v.(*delta.JsonObject)
			if content.Value("kind") != "text" {
				return nil, nil
			}
			text := content.Value("text").(string)
			return &text, nil
		},
		URL: func(ctx context.Context, lasts DownloadLasts) (string, error) {
			return address(ctx, "download", delta.JsonObjectOf("path", entry.Path, "lasts", string(lasts)))
		},
		Page: func(ctx context.Context) (string, error) {
			return address(ctx, "page", delta.JsonObjectOf("path", entry.Path))
		},
	}
}

// Loaded owns its value until the viewer leaves or switches files.
type Loaded[T any] struct {
	Value   T
	Release func()
}

type viewerRequest[T any] struct {
	file   *ViewedFile
	ctx    context.Context
	cancel context.CancelFunc
	stop   func() bool
	done   chan struct{}
	loaded *Loaded[T]
}

// dispose runs outside the lock, after this request is no longer current.
func (r *viewerRequest[T]) dispose() {
	r.stop()
	r.cancel()
	if r.loaded != nil && r.loaded.Release != nil {
		r.loaded.Release()
	}
}

// ViewerLoad keeps one request per viewer. The loader owns no UI state:
// failures go to the card, while the viewer decides when it has shown a value.
type ViewerLoad[T any] struct {
	mu        sync.Mutex
	current   *viewerRequest[T]
	load      func(context.Context, *ViewedFile) (Loaded[T], error)
	onStatus  func(*ViewedFile, ViewerStatus)
	errorText func(error) string
}

// NewViewerLoad scopes status notifications to the file identity, never the
// viewer's current slot: a callback can itself switch files or close the view.
func NewViewerLoad[T any](load func(context.Context, *ViewedFile) (Loaded[T], error), onStatus func(*ViewedFile, ViewerStatus), errorText func(error) string) *ViewerLoad[T] {
	if errorText == nil {
		errorText = error.Error
	}
	return &ViewerLoad[T]{load: load, onStatus: onStatus, errorText: errorText}
}

// Show starts loading file once, returning a signal closed when its loader
// settles. Replacing even a still-loading file cancels its context immediately.
func (v *ViewerLoad[T]) Show(ctx context.Context, file *ViewedFile) <-chan struct{} {
	v.mu.Lock()
	old := v.current
	if old != nil && old.file == file && old.ctx.Err() == nil {
		v.mu.Unlock()
		return old.done
	}
	working, cancel := context.WithCancel(ctx)
	r := &viewerRequest[T]{file: file, ctx: working, cancel: cancel, done: make(chan struct{})}
	v.current = r
	r.stop = context.AfterFunc(ctx, func() { v.remove(r) })
	v.mu.Unlock()
	if old != nil {
		old.dispose()
	}
	go v.run(r)
	return r.done
}

func (v *ViewerLoad[T]) run(r *viewerRequest[T]) {
	defer close(r.done)
	if r.ctx.Err() != nil {
		return
	}
	loaded, err := v.load(r.ctx, r.file)
	if err == nil {
		v.mu.Lock()
		if v.current == r && r.ctx.Err() == nil {
			r.loaded = &loaded
			v.mu.Unlock()
			return
		}
		v.mu.Unlock()
	}
	if loaded.Release != nil {
		loaded.Release()
	}
	if err != nil && r.ctx.Err() == nil {
		failure := ViewerStatus{Kind: "failed", Text: v.errorText(err)}
		v.mu.Lock()
		current := v.current == r && r.ctx.Err() == nil
		v.mu.Unlock()
		if current {
			v.onStatus(r.file, failure)
		}
	}
}

// Value returns false while loading, after failure, and for every other file.
func (v *ViewerLoad[T]) Value(file *ViewedFile) (T, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if r := v.current; r != nil && r.file == file && r.loaded != nil && r.ctx.Err() == nil {
		return r.loaded.Value, true
	}
	var zero T
	return zero, false
}

// Close cancels a pending load and releases any value already displayed.
func (v *ViewerLoad[T]) Close() { v.remove(nil) }

func (v *ViewerLoad[T]) remove(only *viewerRequest[T]) {
	v.mu.Lock()
	r := v.current
	if r == nil || (only != nil && r != only) {
		v.mu.Unlock()
		return
	}
	v.current = nil
	v.mu.Unlock()
	r.dispose()
}

// FileBlob retains the type assigned by the download route, not a sniffed type.
type FileBlob struct {
	Bytes []byte
	Type  string
}

// BytesOf asks for a single-use address and performs one GET. The page supplies
// its trusted origin and transport. Never follow redirects or send the signed
// address to another origin. A non-success response means no blob, not an error.
func BytesOf(ctx context.Context, file *ViewedFile, origin *url.URL, transport http.RoundTripper) (*FileBlob, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	raw, err := file.URL(ctx, LastsOnce)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	address, err := url.Parse(raw)
	if err != nil || origin.Host == "" || (origin.Scheme != "http" && origin.Scheme != "https") ||
		address.User != nil || address.Opaque != "" || address.Fragment != "" ||
		!strings.HasPrefix(address.Path, DownloadRoutePrefix+"/") || path.Clean(address.Path) != address.Path {
		return nil, errors.New("files: invalid download address")
	}
	if address.Scheme == "" && address.Host == "" {
		address.Scheme, address.Host = origin.Scheme, origin.Host
	}
	if address.Scheme != origin.Scheme || !strings.EqualFold(address.Host, origin.Host) {
		return nil, errors.New("files: foreign download address")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), nil)
	if err != nil {
		return nil, errors.New("files: invalid download request")
	}
	res, err := transport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, nil
	}
	// A single-use URL can outlive the original stat. Never buffer a
	// growing file, or trust Content-Length on a streamed response.
	const maxPreviewBytes = 64 << 20
	limit := min(file.Size, int64(maxPreviewBytes))
	if limit < 0 || res.ContentLength > limit {
		return nil, errors.New("files: download exceeds preview size")
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if int64(len(b)) > limit {
		return nil, errors.New("files: download exceeds preview size")
	}
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &FileBlob{Bytes: b, Type: res.Header.Get("Content-Type")}, nil
}
