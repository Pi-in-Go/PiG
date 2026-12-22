package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

func runEatTest(args []string, stdin string, interactive bool) (int, string, string) {
	var out, errBuf bytes.Buffer
	code := runEat(args, strings.NewReader(stdin), &out, &errBuf, interactive)
	return code, out.String(), errBuf.String()
}

func seedSourceTree(t *testing.T, root string) {
	t.Helper()
	files := map[string]string{
		"AGENTS.md":                "Global instructions.\n",
		"mcp.json":                 `{"mcpServers":{"docs":{"command":"echo"}}}`,
		"auth.json":                `{"anthropic":{"apiKey":"sk-secret"}}`,
		"prompts/review.md":        "Review this diff.\n",
		"prompts/ignore.txt":       "not a markdown prompt",
		"skills/helper/SKILL.md":   "---\ndescription: Helper\n---\nHelp.\n",
		"uploads/ws-1/note.txt":    "uploaded text\n",
		"plugins/custom/index.js":  "console.log('do not import');\n",
		"default/pi.json":          `{"port":8799}`,
		"default/store.sqlite":     "sqlite-bytes",
		"default/store.sqlite-wal": "wal-bytes",
		"default/secrets.json":     `{"token":"abc"}`,
		"default/worker.sock":      "sock-placeholder",
		"default/server.pid":       "1234",
	}
	for rel, content := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if runtime.GOOS != "windows" {
		target := filepath.Join(root, "AGENTS.md")
		if err := os.Symlink(target, filepath.Join(root, "linked-agents.md")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(root, "skills", "linked.md")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRunEatMigrationFlows(t *testing.T) {
	home := shortHome(t)

	p4Root := filepath.Join(home, ".pi", "p4")
	seedSourceTree(t, p4Root)

	legacyPiggyRoot := filepath.Join(home, ".piggy")
	seedSourceTree(t, legacyPiggyRoot)

	legacyRoot := filepath.Join(home, ".pig", "piggy")
	seedSourceTree(t, legacyRoot)

	t.Run("help exits 0 and documents usage", func(t *testing.T) {
		code, out, errOut := runEatTest([]string{"--help"}, "", false)
		if code != 0 || !strings.Contains(out, "pig-roam eat") || errOut != "" {
			t.Fatalf("help = (%d, %q, %q)", code, out, errOut)
		}
	})

	t.Run("piggy and pi-roam aliases dry-run cleanly", func(t *testing.T) {
		code, out, errOut := runEatTest([]string{"piggy", "--dry-run", "--json"}, "", false)
		if code != 0 || errOut != "" {
			t.Fatalf("piggy dry-run failed: (%d, %q, %q)", code, out, errOut)
		}
		var plan eatPlan
		if err := json.Unmarshal([]byte(out), &plan); err != nil {
			t.Fatalf("json decode: %v\n%s", err, out)
		}
		wantPiggyDest := filepath.Join(home, ".pig-roam", "imports", "piggy")
		if plan.Status != "preview" || plan.Files != 6 || plan.Destination != wantPiggyDest {
			t.Fatalf("unexpected piggy dry-run plan: %+v (want dest %q)", plan, wantPiggyDest)
		}

		code2, out2, errOut2 := runEatTest([]string{"pi-roam", "--dry-run", "--json"}, "", false)
		if code2 != 0 || errOut2 != "" {
			t.Fatalf("pi-roam dry-run failed: (%d, %q, %q)", code2, out2, errOut2)
		}
		var plan2 eatPlan
		if err := json.Unmarshal([]byte(out2), &plan2); err != nil {
			t.Fatalf("json decode: %v\n%s", err, out2)
		}
		wantPiRoamDest := filepath.Join(home, ".pig-roam", "imports", "pi-roam")
		if plan2.Status != "preview" || plan2.Files != 6 || plan2.Destination != wantPiRoamDest {
			t.Fatalf("unexpected pi-roam dry-run plan: %+v (want dest %q)", plan2, wantPiRoamDest)
		}
	})

	t.Run("dry-run JSON previews copies and skips without writing", func(t *testing.T) {
		code, out, errOut := runEatTest([]string{"p4", "--dry-run", "--json"}, "", false)
		if code != 0 || errOut != "" {
			t.Fatalf("dry-run failed: (%d, %q, %q)", code, out, errOut)
		}
		var plan eatPlan
		if err := json.Unmarshal([]byte(out), &plan); err != nil {
			t.Fatalf("json decode: %v\n%s", err, out)
		}
		if plan.Status != "preview" || plan.Files != 6 || plan.Skipped == 0 {
			t.Fatalf("unexpected dry-run plan: %+v", plan)
		}
		wantDest := filepath.Join(home, ".pig-roam", "imports", "p4")
		if plan.Destination != wantDest {
			t.Fatalf("destination = %q, want %q", plan.Destination, wantDest)
		}
		if _, err := os.Stat(wantDest); !os.IsNotExist(err) {
			t.Fatalf("dry-run should not write destination, stat err = %v", err)
		}
	})

	t.Run("non-interactive without --yes fails with exit 2", func(t *testing.T) {
		code, _, errOut := runEatTest([]string{"p4"}, "", false)
		if code != 2 || !strings.Contains(errOut, "--yes") {
			t.Fatalf("non-interactive without --yes = (%d, %q)", code, errOut)
		}
	})

	t.Run("interactive cancel writes nothing; yes imports cleanly", func(t *testing.T) {
		dest := filepath.Join(home, ".pig-roam", "imports", "interactive-check")
		code, out, _ := runEatTest([]string{"p4", "--name", "interactive-check"}, "n\n", true)
		if code != 0 || !strings.Contains(out, "Cancelled") {
			t.Fatalf("cancel = (%d, %q)", code, out)
		}
		if _, err := os.Stat(dest); !os.IsNotExist(err) {
			t.Fatalf("cancelled run wrote %s", dest)
		}

		code, out, errOut := runEatTest([]string{"p4", "--name", "interactive-check"}, "y\n", true)
		if code != 0 || errOut != "" || !strings.Contains(out, "imported:") {
			t.Fatalf("interactive yes = (%d, %q, %q)", code, out, errOut)
		}
		if _, err := os.Stat(filepath.Join(dest, "AGENTS.md")); err != nil {
			t.Fatalf("expected AGENTS.md in %s: %v", dest, err)
		}
	})

	t.Run("p4 import copies portable files, skips secrets/data/plugins/sockets, supports idempotency and conflicts", func(t *testing.T) {
		code, out, errOut := runEatTest([]string{"p4", "--yes", "--json"}, "", false)
		if code != 0 || errOut != "" {
			t.Fatalf("p4 yes import failed: (%d, %q, %q)", code, out, errOut)
		}
		var plan eatPlan
		if err := json.Unmarshal([]byte(out), &plan); err != nil {
			t.Fatalf("json: %v", err)
		}
		if plan.Status != "imported" || plan.Files != 6 {
			t.Fatalf("unexpected import plan: %+v", plan)
		}
		dest := plan.Destination

		// Copied files exist and match source.
		for _, rel := range []string{
			"AGENTS.md",
			"mcp.json",
			"prompts/review.md",
			"skills/helper/SKILL.md",
			"uploads/ws-1/note.txt",
			"default/pi.json",
		} {
			got, err := os.ReadFile(filepath.Join(dest, filepath.FromSlash(rel)))
			if err != nil {
				t.Fatalf("missing copied file %s: %v", rel, err)
			}
			want, _ := os.ReadFile(filepath.Join(p4Root, filepath.FromSlash(rel)))
			if !bytes.Equal(got, want) {
				t.Fatalf("content mismatch for %s", rel)
			}
		}

		// Excluded files must NOT be copied.
		for _, excluded := range []string{
			"auth.json",
			"prompts/ignore.txt",
			"plugins/custom/index.js",
			"default/store.sqlite",
			"default/store.sqlite-wal",
			"default/secrets.json",
			"default/worker.sock",
			"default/server.pid",
			"linked-agents.md",
			"skills/linked.md",
		} {
			if _, err := os.Lstat(filepath.Join(dest, filepath.FromSlash(excluded))); !os.IsNotExist(err) {
				t.Fatalf("excluded entry %s should not exist in %s", excluded, dest)
			}
		}

		// Source auth.json remains intact.
		if _, err := os.Stat(filepath.Join(p4Root, "auth.json")); err != nil {
			t.Fatalf("source auth.json should remain untouched: %v", err)
		}

		// Second identical run is unchanged (idempotent).
		code2, out2, _ := runEatTest([]string{"p4", "--yes", "--json"}, "", false)
		if code2 != 0 {
			t.Fatalf("second run = %d: %s", code2, out2)
		}
		var plan2 eatPlan
		if err := json.Unmarshal([]byte(out2), &plan2); err != nil || plan2.Status != "unchanged" {
			t.Fatalf("second run plan = %+v (err=%v)", plan2, err)
		}

		// Modifying destination causes conflict without overwriting.
		if err := os.WriteFile(filepath.Join(dest, "extra.txt"), []byte("user edit"), 0o600); err != nil {
			t.Fatal(err)
		}
		code3, out3, _ := runEatTest([]string{"p4", "--yes", "--json"}, "", false)
		if code3 != 1 {
			t.Fatalf("conflict run expected exit 1, got %d: %s", code3, out3)
		}
		var plan3 eatPlan
		if err := json.Unmarshal([]byte(out3), &plan3); err != nil || plan3.Status != "error" || !strings.Contains(plan3.Error, "differs") {
			t.Fatalf("conflict run plan = %+v (err=%v)", plan3, err)
		}
	})

	t.Run("legacy migrate shorthand, --include-auth and --include-data work when stopped", func(t *testing.T) {
		dest := filepath.Join(home, ".pig-roam", "imports", "legacy-full")
		code, out, errOut := runEatTest([]string{
			"legacy", "--to", dest, "--include-auth", "--include-data", "--yes", "--json",
		}, "", false)
		if code != 0 || errOut != "" {
			t.Fatalf("legacy full import = (%d, %q, %q)", code, out, errOut)
		}
		for _, rel := range []string{
			"auth.json",
			"default/secrets.json",
			"default/store.sqlite",
			"default/store.sqlite-wal",
			"default/pi.json",
		} {
			p := filepath.Join(dest, filepath.FromSlash(rel))
			info, err := os.Stat(p)
			if err != nil {
				t.Fatalf("expected %s: %v", rel, err)
			}
			if runtime.GOOS != "windows" && (rel == "auth.json" || rel == "default/secrets.json") && info.Mode().Perm() != 0o600 {
				t.Fatalf("%s perm = %o, want 0600", rel, info.Mode().Perm())
			}
		}

		// Running instance refuses --include-data.
		if runtime.GOOS != "windows" {
			taken, err := base.TakeSocket(base.ServerSocketPath(filepath.Join(legacyRoot, "default")), context.Background(), func(any) (any, error) {
				return map[string]any{
					"kind": "running", "pid": os.Getpid(), "workers": []int{}, "port": 8799, "version": "test", "startedAt": 0,
				}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			defer taken.Socket.Release()

			codeLive, _, errLive := runEatTest([]string{
				"legacy", "--to", filepath.Join(home, ".pig-roam", "imports", "legacy-live"), "--include-data", "--yes",
			}, "", false)
			if codeLive != 1 || !strings.Contains(errLive, "active") {
				t.Fatalf("expected running instance to refuse --include-data, got (%d, %q)", codeLive, errLive)
			}
		}
	})

	t.Run("refuses destination inside source and supports pig-roam migrate alias", func(t *testing.T) {
		inside := filepath.Join(p4Root, "inside-dest")
		code, _, errOut := runEatTest([]string{"p4", "--to", inside, "--yes"}, "", false)
		if code != 1 || !strings.Contains(errOut, "source") {
			t.Fatalf("expected destination inside source refused, got (%d, %q)", code, errOut)
		}

		codeMig, outMig := captureOutput(t, func() int { return Run([]string{"migrate", "--help"}, nil) })
		if codeMig != 0 || !strings.Contains(outMig, "pig-roam eat") {
			t.Fatalf("migrate alias --help = (%d, %q)", codeMig, outMig)
		}
	})
}
