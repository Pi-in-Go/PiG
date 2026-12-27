package plugins

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

// Ports packages/chord/src/node/plugins/code-cache.ts. A code cache for facet scripts (decision "A facet's compiled
// code kept on disk"): V8's compiled code of each facet script, kept in a directory of the app's by the plugin, the
// facet's kind and the script's digest, so the next evaluation of the same script (the next start, another worker)
// compiles from it instead of from the source. Each write removes the facet's other digests' files (an older build of
// it); its own file system failures are misses, never errors.

// CachedScript is a facet script compiled for one evaluation, and whether its code came from the cache.
type CachedScript struct {
	Script   string
	Filename string
	Data     []byte
	Cached   bool
}

// CodeCache is the code cache of an app's facet scripts in dir.
type CodeCache struct {
	dir string
	seq atomic.Uint64
}

// NewCodeCache creates a CodeCache backed by dir.
func NewCodeCache(dir string) *CodeCache {
	return &CodeCache{dir: dir}
}

// Dir returns the directory backing this code cache (passed to the Node subprocess's V8 CodeCache).
func (c *CodeCache) Dir() string {
	if c == nil {
		return ""
	}
	return c.dir
}

// Compile compiles source (plugin's facet of facet, its digest) under filename, reading its kept code when present.
func (c *CodeCache) Compile(source, filename, plugin, facet, digest string) CachedScript {
	kept := readKeptCode(filepath.Join(c.folder(plugin, facet), digest))
	return CachedScript{
		Script:   source,
		Filename: filename,
		Data:     kept,
		Cached:   kept != nil,
	}
}

// Keep keeps compiled's code (plugin's facet of facet, digest) once its script ran, unless it came from the cache:
// written atomically, the facet's other digests removed. File system failures are ignored.
func (c *CodeCache) Keep(compiled CachedScript, plugin, facet, digest string) {
	if compiled.Cached {
		return
	}
	data := compiled.Data
	if len(data) == 0 {
		data = []byte(compiled.Script)
	}
	c.write(c.folder(plugin, facet), digest, data)
}

func (c *CodeCache) folder(plugin, facet string) string {
	sum := sha256.Sum256([]byte(plugin + "\x00" + facet))
	//portlint:allow utf16units hex.EncodeToString produces ASCII hex characters
	return filepath.Join(c.dir, hex.EncodeToString(sum[:])[:16])
}

func (c *CodeCache) write(folder, digest string, data []byte) {
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return
	}
	tmp := filepath.Join(folder, fmt.Sprintf(".%s.%d.%d", digest, os.Getpid(), c.seq.Add(1)))
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return
	}
	if err := os.Rename(tmp, filepath.Join(folder, digest)); err != nil {
		_ = os.Remove(tmp)
		return
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if name != digest && !strings.HasPrefix(name, ".") {
			_ = os.Remove(filepath.Join(folder, name))
		}
	}
}

func readKeptCode(path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return data
}
