package surfaces

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

// Ports packages/chord/src/node/surfaces/build-memo.ts. A build memo for a test harness (ERNDL-1586; decision "A build
// memo for test harnesses"): a surface's base bundles kept for the life of the process, by their request, for absolute,
// normalized entries naming a file whose real path lies under the directories the harness names (any other entry is built
// every time). Its contract, not a check: those directories (a checkout) do not change while the process runs. Tests edit
// copies, never the checkout. An edit made there during a run (a developer's) reaches the processes started after it, and
// fails, at their end, the processes then running whose kept base read the file (their results may come from the old
// base): ChangedInputs names it to their harness, which fails loudly; rerun them. It detects changed recorded inputs only,
// not a changed resolution: the contract covers the checkout's dependencies and resolution metadata too. The memo checks
// nothing before a reuse. Production passes none: a server builds its bases once per start. One build per request at a
// time; failures never kept.

// BuildMemoOptions is what a build memo serves: entries naming a file whose real path lies under these directories (real
// paths), which the process never changes.
type BuildMemoOptions struct {
	Under []string
}

// BundleRequest is a base bundle's request as BuildBase takes it, its conditions resolved (the surface's, or its
// process's): what a kept base is kept for.
type BundleRequest struct {
	Entry      string
	Platform   BasePlatform
	Prefix     string
	Resolution BaseResolution
}

// keptBase is a request's kept base, or its build under way (done closed once it settled, however).
type keptBase struct {
	building bool
	done     chan struct{}
	result   *BaseBundle
}

// BuildMemo keeps base bundles for the life of the process: a test harness's (WebSurfaceOptions.Memo).
type BuildMemo struct {
	under []string

	mu    sync.Mutex
	bases map[string]*keptBase
}

// NewBuildMemo creates a BuildMemo keeping base bundles for entries under options.Under.
func NewBuildMemo(options BuildMemoOptions) *BuildMemo {
	return &BuildMemo{
		under: slices.Clone(options.Under),
		bases: make(map[string]*keptBase),
	}
}

// Base returns the base kept for request, or build()'s, kept from then on; waits no longer than ctx for a build another
// caller started. A request the memo does not keep (keeps) is built every time.
func (m *BuildMemo) Base(request BundleRequest, build func() (*BaseBundle, error), ctx context.Context) (*BaseBundle, error) {
	if !m.keeps(request.Entry) {
		return build()
	}
	conditions := request.Resolution.Conditions
	if conditions == nil {
		conditions = []string{}
	}
	var tsconfig any
	if request.Resolution.Tsconfig != "" {
		tsconfig = request.Resolution.Tsconfig
	}
	//portlint:allow jsonescape internal map key only, never sent over wire or compared with JSON.stringify
	rawKey, err := json.Marshal([]any{
		request.Entry,
		request.Platform,
		request.Prefix,
		conditions,
		tsconfig,
	})
	if err != nil {
		return nil, err
	}
	key := string(rawKey)
	for {
		m.mu.Lock()
		found := m.bases[key]
		if found != nil && !found.building {
			result := found.result
			m.mu.Unlock()
			return result, nil
		}
		if found == nil {
			entry := &keptBase{building: true, done: make(chan struct{})}
			m.bases[key] = entry
			m.mu.Unlock()
			return m.keptBuild(key, entry, build)
		}
		done := found.done
		m.mu.Unlock()
		// Another caller's build: waited for (bounded by this caller), then looked at again (a failed one is gone).
		if ctx == nil {
			<-done
			continue
		}
		select {
		case <-done:
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		}
	}
}

// keptBuild builds key, its entry building meanwhile; keeps the result, or forgets the key when the build fails.
func (m *BuildMemo) keptBuild(key string, entry *keptBase, build func() (*BaseBundle, error)) (*BaseBundle, error) {
	settled := false
	defer func() {
		if !settled {
			m.mu.Lock()
			delete(m.bases, key)
			m.mu.Unlock()
			close(entry.done)
		}
	}()
	result, err := build()
	m.mu.Lock()
	if err != nil {
		delete(m.bases, key)
	} else {
		m.bases[key] = &keptBase{building: false, result: result}
	}
	settled = true
	m.mu.Unlock()
	close(entry.done)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ChangedInputs returns the inputs of the kept bases (node_modules aside: packages change by an install, not an edit)
// whose bytes differ from what their build read, or that are gone: an edit the contract rules out, for the harness to
// report when its process ends. A tripwire, not a validation.
func (m *BuildMemo) ChangedInputs() []string {
	m.mu.Lock()
	built := make([]*BaseBundle, 0, len(m.bases))
	for _, found := range m.bases {
		if !found.building && found.result != nil {
			built = append(built, found.result)
		}
	}
	m.mu.Unlock()

	changed := []string{}
	nm := string(os.PathSeparator) + "node_modules" + string(os.PathSeparator)
	for _, bundle := range built {
		for file, hash := range bundle.Inputs {
			if strings.Contains(file, nm) {
				continue
			}
			data, err := os.ReadFile(file)
			if err != nil || model.ContentHash(data) != hash {
				changed = append(changed, file)
			}
		}
	}
	return changed
}

// keeps reports whether the memo keeps a request for entry: an absolute, normalized path naming a file whose real path
// lies under the memo's directories, so a link out of them is no way in. Any other entry is built every time: a relative
// one, one not normalized, a package specifier, a directory, a path missing its extension. Synchronous: a lookup takes or
// joins its build in the turn it was asked, and a bypassed build starts at once.
func (m *BuildMemo) keeps(entry string) bool {
	if !filepath.IsAbs(entry) || filepath.Clean(entry) != entry {
		return false
	}
	info, err := os.Stat(entry)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	realPath, err := filepath.EvalSymlinks(entry)
	if err != nil {
		return false
	}
	for _, dir := range m.under {
		if model.Within(dir, realPath) {
			return true
		}
	}
	return false
}
