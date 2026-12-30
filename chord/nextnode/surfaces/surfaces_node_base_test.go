package surfaces

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
	"github.com/Pi-in-Go/PiG/internal/testenv"
)

// Ports packages/chord/test/node/surfaces/node-base.test.ts.

func nodeBaseProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := memoTempRoot(t)
	memoWriteFiles(t, dir, files)
	return dir
}

func nodeBaseSortedKeys(m model.BaseInputs) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func TestNodeBaseInputsStaticGraph(t *testing.T) {
	t.Run("records entry and imports with conditions, installed packages left out, nothing written", func(t *testing.T) {
		dir := nodeBaseProject(t, map[string]string{
			"entry.ts":                            "import { from } from \"conditional\";\nimport { where } from \"installed\";\nimport \"./sub/more.ts\";\nconsole.log(from, where);\n",
			"sub/more.ts":                         "export {};\n",
			"workspace/conditional/package.json":  `{"name":"conditional","type":"module","exports":{".":{"source":"./source.js","default":"./index.js"}}}`,
			"workspace/conditional/source.js":     "export const from = \"source\";\n",
			"workspace/conditional/index.js":      "export const from = \"default\";\n",
			"node_modules/installed/package.json": `{"name":"installed","type":"module","exports":"./index.js"}`,
			"node_modules/installed/index.js":     "export const where = \"installed\";\n",
		})
		testenv.RequireDirectoryLink(t, filepath.Join(dir, "workspace", "conditional"), filepath.Join(dir, "node_modules", "conditional"))
		beforeEntries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		inputs, err := NodeBaseInputs(filepath.Join(dir, "entry.ts"), []string{"source"}, context.Background())
		if err != nil {
			t.Fatal(err)
		}
		wantKeys := []string{
			filepath.Join(dir, "entry.ts"),
			filepath.Join(dir, "sub", "more.ts"),
			filepath.Join(dir, "workspace", "conditional", "source.js"),
		}
		slices.Sort(wantKeys)
		if got := nodeBaseSortedKeys(inputs); !slices.Equal(got, wantKeys) {
			t.Fatalf("keys = %v, want %v", got, wantKeys)
		}
		entryBytes, err := os.ReadFile(filepath.Join(dir, "entry.ts"))
		if err != nil {
			t.Fatal(err)
		}
		if got, want := inputs[filepath.Join(dir, "entry.ts")], model.ContentHash(entryBytes); got != want {
			t.Fatalf("entry hash = %q, want %q", got, want)
		}
		afterEntries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(beforeEntries) != len(afterEntries) {
			t.Fatalf("directory modified: before=%d after=%d", len(beforeEntries), len(afterEntries))
		}
	})

	t.Run("best effort scan ignores unresolved imports and tsconfig paths", func(t *testing.T) {
		dir := nodeBaseProject(t, map[string]string{
			"entry.ts": strings.Join([]string{
				`import { where } from "pkg";`,
				`if (process.env.NEVER === "yes") await import("./missing.mjs");`,
				`if (process.env.NEVER === "yes") await import("virtual:loader-module");`,
				`if (process.env.NEVER === "yes") await import("./lazy.ts");`,
				`console.log(where);`,
			}, "\n"),
			"lazy.ts":                       "export {};\n",
			"alias.ts":                      `export const where = "alias";` + "\n",
			"tsconfig.json":                 `{"compilerOptions":{"baseUrl":".","paths":{"pkg":["./alias.ts"]}}}`,
			"node_modules/pkg/package.json": `{"name":"pkg","type":"module","exports":"./index.js"}`,
			"node_modules/pkg/index.js":     `export const where = "installed";` + "\n",
		})
		inputs, err := NodeBaseInputs(filepath.Join(dir, "entry.ts"), nil, context.Background())
		if err != nil {
			t.Fatal(err)
		}
		want := []string{filepath.Join(dir, "entry.ts"), filepath.Join(dir, "lazy.ts")}
		slices.Sort(want)
		if got := nodeBaseSortedKeys(inputs); !slices.Equal(got, want) {
			t.Fatalf("keys = %v, want %v", got, want)
		}
	})

	t.Run("records static import of missing file as Gone", func(t *testing.T) {
		dir := nodeBaseProject(t, map[string]string{
			"entry.ts": strings.Join([]string{
				`import "./present.ts";`,
				`import "./missing.ts";`,
				`export * from "./also-missing.ts";`,
				`import "not-installed";`,
				`if (process.env.NEVER === "yes") await import("./lazy-missing.ts");`,
			}, "\n"),
			"present.ts": "export {};\n",
		})
		inputs, err := NodeBaseInputs(filepath.Join(dir, "entry.ts"), nil, context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if inputs[filepath.Join(dir, "missing.ts")] != Gone {
			t.Fatalf("missing.ts = %q, want %q", inputs[filepath.Join(dir, "missing.ts")], Gone)
		}
		if inputs[filepath.Join(dir, "also-missing.ts")] != Gone {
			t.Fatalf("also-missing.ts = %q, want %q", inputs[filepath.Join(dir, "also-missing.ts")], Gone)
		}
		want := []string{
			filepath.Join(dir, "also-missing.ts"),
			filepath.Join(dir, "entry.ts"),
			filepath.Join(dir, "missing.ts"),
			filepath.Join(dir, "present.ts"),
		}
		slices.Sort(want)
		if got := nodeBaseSortedKeys(inputs); !slices.Equal(got, want) {
			t.Fatalf("keys = %v, want %v", got, want)
		}
	})

	t.Run("rejects with esbuild failure for unparseable file", func(t *testing.T) {
		dir := nodeBaseProject(t, map[string]string{"entry.ts": "export const broken = ;\n"})
		_, err := NodeBaseInputs(filepath.Join(dir, "entry.ts"), nil, context.Background())
		if err == nil || !strings.Contains(err.Error(), `Unexpected ";"`) {
			t.Fatalf("err = %v, want parse error", err)
		}
	})
}

func TestEditedSince(t *testing.T) {
	dir := nodeBaseProject(t, map[string]string{
		"old.ts":    "export {};\n",
		"new.ts":    "export {};\n",
		"future.ts": "export {};\n",
	})
	oldPath := filepath.Join(dir, "old.ts")
	newPath := filepath.Join(dir, "new.ts")
	futurePath := filepath.Join(dir, "future.ts")
	gonePath := filepath.Join(dir, "gone.ts")

	time.Sleep(20 * time.Millisecond)
	loaded := time.Now().UnixMilli()
	time.Sleep(20 * time.Millisecond)
	if err := os.WriteFile(newPath, []byte("export const v = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	futureTime := time.Now().Add(time.Hour)
	if err := os.Chtimes(futurePath, futureTime, futureTime); err != nil {
		t.Fatal(err)
	}

	oldBytes, _ := os.ReadFile(oldPath)
	oldHash := model.ContentHash(oldBytes)
	origNewHash := model.ContentHash([]byte("export {};\n"))
	futureHash := model.ContentHash([]byte("export {};\n"))
	inputs := model.BaseInputs{
		oldPath:    oldHash,
		newPath:    origNewHash,
		futurePath: futureHash,
		gonePath:   "a hash",
	}
	got := EditedSince(inputs, loaded)
	if got[oldPath] != oldHash {
		t.Fatalf("old.ts = %q, want %q", got[oldPath], oldHash)
	}
	if got[newPath] != Edited {
		t.Fatalf("new.ts = %q, want %q", got[newPath], Edited)
	}
	if got[gonePath] != "a hash" {
		t.Fatalf("gone.ts = %q, want %q", got[gonePath], "a hash")
	}
}
