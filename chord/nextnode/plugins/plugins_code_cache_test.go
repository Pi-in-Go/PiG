package plugins

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCodeCacheCompileAndKeep(t *testing.T) {
	dir := t.TempDir()
	cache := NewCodeCache(dir)

	first := cache.Compile("console.log(1);", "a.js", "@acme/notes", "server", "digest-1")
	if first.Cached {
		t.Fatalf("first Compile should be a miss")
	}
	first.Data = []byte("v8-bytecode-1")
	cache.Keep(first, "@acme/notes", "server", "digest-1")

	second := cache.Compile("console.log(1);", "a.js", "@acme/notes", "server", "digest-1")
	if !second.Cached || string(second.Data) != "v8-bytecode-1" {
		t.Fatalf("second Compile = %+v, want cached v8-bytecode-1", second)
	}

	// Keep on an already-cached script is a no-op.
	second.Data = []byte("should-not-overwrite")
	cache.Keep(second, "@acme/notes", "server", "digest-1")
	third := cache.Compile("console.log(1);", "a.js", "@acme/notes", "server", "digest-1")
	if string(third.Data) != "v8-bytecode-1" {
		t.Fatalf("Keep overwrote cached script: got %q", string(third.Data))
	}

	// A new digest evicts the older digest in the same plugin+facet folder.
	next := cache.Compile("console.log(2);", "a.js", "@acme/notes", "server", "digest-2")
	if next.Cached {
		t.Fatalf("new digest should be a miss")
	}
	next.Data = []byte("v8-bytecode-2")
	cache.Keep(next, "@acme/notes", "server", "digest-2")

	old := cache.Compile("console.log(1);", "a.js", "@acme/notes", "server", "digest-1")
	if old.Cached {
		t.Fatalf("old digest should have been evicted")
	}
	gotNext := cache.Compile("console.log(2);", "a.js", "@acme/notes", "server", "digest-2")
	if !gotNext.Cached || string(gotNext.Data) != "v8-bytecode-2" {
		t.Fatalf("new digest Compile = %+v, want cached v8-bytecode-2", gotNext)
	}
}

func TestCodeCacheUnwritableDirIsMissNotError(t *testing.T) {
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	cache := NewCodeCache(file)
	compiled := cache.Compile("x", "a.js", "p", "server", "d1")
	if compiled.Cached {
		t.Fatal("expected miss")
	}
	cache.Keep(compiled, "p", "server", "d1")
	if cache.Compile("x", "a.js", "p", "server", "d1").Cached {
		t.Fatal("expected miss after failed write")
	}
}
