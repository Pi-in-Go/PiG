package prompt

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/durable/env"
	envnode "github.com/Pi-in-Go/PiG/durable/env/node"
)

// syntheticTestEnv creates a contained NodeExecutionEnv rooted strictly inside baseDir with
// "~" mapped to homeDir so tests NEVER touch real $HOME / ~/.pi / ~/.pig.
func newSyntheticEnv(t *testing.T, baseDir, homeDir, cwd string) *ContainedEnv {
	t.Helper()
	inner := envnode.NewNodeExecutionEnv(envnode.NodeExecutionEnvOptions{Cwd: cwd})
	return NewContainedEnv(inner, ContainedEnvOptions{
		AllowedRoots: []string{baseDir},
		Home:         homeDir,
	})
}

func writeFixtureFile(t *testing.T, root, rel, content string) string {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
	return full
}

func realTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return dir
	}
	return real
}

type lostListDirEnv struct {
	env.ExecutionEnv
}

func (e *lostListDirEnv) ListDir(_ context.Context, p string) ([]env.FileInfo, error) {
	return nil, env.NewFileError(env.FileErrorUnknown, "connection lost", p, nil)
}

type lostFileInfoEnv struct {
	env.ExecutionEnv
}

func (e *lostFileInfoEnv) FileInfo(_ context.Context, p string) (env.FileInfo, error) {
	return env.FileInfo{}, env.NewFileError(env.FileErrorUnknown, "connection lost", p, nil)
}

func skillMD(name, desc string) string {
	var lines []string
	if name != "" {
		lines = append(lines, "name: "+name)
	}
	if desc != "" {
		lines = append(lines, "description: "+desc)
	}
	return "---\n" + strings.Join(lines, "\n") + "\n---\nDo it.\n"
}

// Mirrors apps/p4/plugins/prompt/test/skills-found.test.ts.
func TestFoundSkills(t *testing.T) {
	ctx := context.Background()

	setup := func(t *testing.T) (string, string, string, *ContainedEnv) {
		t.Helper()
		folder := realTempDir(t)
		home := filepath.Join(folder, "home")
		app := filepath.Join(folder, "repo", "app")
		if err := os.MkdirAll(home, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(folder, "repo", ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(app, 0o755); err != nil {
			t.Fatal(err)
		}
		return folder, home, app, newSyntheticEnv(t, folder, home, app)
	}

	relSlash := func(base, full string) string {
		rel, err := filepath.Rel(base, full)
		if err != nil {
			return full
		}
		return filepath.ToSlash(rel)
	}

	t.Run("finds project skills first then user skills in pi order", func(t *testing.T) {
		folder, home, app, fs := setup(t)
		writeFixtureFile(t, folder, "home/.agents/skills/a/SKILL.md", skillMD("", "user agents"))
		writeFixtureFile(t, folder, "home/.pig-roam/skills/b/SKILL.md", skillMD("", "user pi"))
		writeFixtureFile(t, folder, "repo/.agents/skills/c/SKILL.md", skillMD("", "repo agents"))
		writeFixtureFile(t, folder, "repo/app/.agents/skills/d/SKILL.md", skillMD("", "working agents"))
		writeFixtureFile(t, folder, "repo/app/.pi/skills/e/SKILL.md", skillMD("", "working pi"))

		found, err := FoundSkills(ctx, Where{Env: fs, Home: home, Folder: app, AllowedRoots: []string{folder}})
		if err != nil {
			t.Fatalf("FoundSkills: %v", err)
		}
		type row struct {
			name   string
			source Source
			rel    string
		}
		got := make([]row, len(found.Skills))
		for i, s := range found.Skills {
			got[i] = row{s.Name, s.Source, relSlash(folder, s.Path)}
		}
		want := []row{
			{"e", SourceProject, "repo/app/.pi/skills/e/SKILL.md"},
			{"d", SourceProject, "repo/app/.agents/skills/d/SKILL.md"},
			{"c", SourceProject, "repo/.agents/skills/c/SKILL.md"},
			{"b", SourceUser, "home/.pig-roam/skills/b/SKILL.md"},
			{"a", SourceUser, "home/.agents/skills/a/SKILL.md"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("stops .agents walk at git root", func(t *testing.T) {
		folder, home, app, fs := setup(t)
		writeFixtureFile(t, folder, ".agents/skills/above/SKILL.md", skillMD("", "above"))
		writeFixtureFile(t, folder, "repo/.agents/skills/in/SKILL.md", skillMD("", "in"))

		found, err := FoundSkills(ctx, Where{Env: fs, Home: home, Folder: app, AllowedRoots: []string{folder}})
		if err != nil {
			t.Fatal(err)
		}
		if len(found.Skills) != 1 || found.Skills[0].Name != "in" {
			t.Fatalf("got %+v", found.Skills)
		}
	})

	t.Run("without git root counts home .agents skills once as user", func(t *testing.T) {
		folder, home, _, fs := setup(t)
		work := filepath.Join(home, "work")
		if err := os.MkdirAll(work, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFixtureFile(t, folder, "home/.agents/skills/mine/SKILL.md", skillMD("", "mine"))
		writeFixtureFile(t, folder, ".agents/skills/above/SKILL.md", skillMD("", "above"))

		found, err := FoundSkills(ctx, Where{Env: fs, Home: home, Folder: work, AllowedRoots: []string{folder}})
		if err != nil {
			t.Fatal(err)
		}
		if len(found.Skills) != 2 ||
			found.Skills[0].Name != "above" || found.Skills[0].Source != SourceProject ||
			found.Skills[1].Name != "mine" || found.Skills[1].Source != SourceUser {
			t.Fatalf("got %+v", found.Skills)
		}
	})

	t.Run("reads .pi/skills of working folder only", func(t *testing.T) {
		folder, home, app, fs := setup(t)
		writeFixtureFile(t, folder, "repo/.pi/skills/up/SKILL.md", skillMD("", "up"))
		found, err := FoundSkills(ctx, Where{Env: fs, Home: home, Folder: app, AllowedRoots: []string{folder}})
		if err != nil {
			t.Fatal(err)
		}
		if len(found.Skills) != 0 {
			t.Fatalf("expected none, got %+v", found.Skills)
		}
	})

	t.Run("SKILL.md stops descent, skips dot & node_modules, loose .md rules, skipped & DMI", func(t *testing.T) {
		folder, home, app, fs := setup(t)
		writeFixtureFile(t, folder, "repo/app/.pi/skills/outer/SKILL.md", skillMD("", "outer"))
		writeFixtureFile(t, folder, "repo/app/.pi/skills/outer/inner/SKILL.md", skillMD("", "inner"))
		writeFixtureFile(t, folder, "repo/app/.pi/skills/group/deep/SKILL.md", skillMD("", "deep"))
		writeFixtureFile(t, folder, "repo/app/.pi/skills/.hidden/SKILL.md", skillMD("", "hidden"))
		writeFixtureFile(t, folder, "repo/app/.pi/skills/node_modules/dep/SKILL.md", skillMD("", "dep"))
		writeFixtureFile(t, folder, "repo/app/.pi/skills/top.md", skillMD("pi-top", "pi top"))
		writeFixtureFile(t, folder, "repo/app/.pi/skills/group/below.md", skillMD("pi-below", "pi below"))
		writeFixtureFile(t, folder, "repo/app/.agents/skills/top.md", skillMD("agents-top", "agents top"))
		writeFixtureFile(t, folder, "repo/app/.agents/skills/group/below.md", skillMD("agents-below", "agents below"))
		writeFixtureFile(t, folder, "repo/app/.pi/skills/bare/SKILL.md", skillMD("bare", ""))
		writeFixtureFile(t, folder, "repo/app/.pi/skills/notes.md", "# Notes\n")
		writeFixtureFile(t, folder, "repo/app/.pi/skills/deploy/SKILL.md", "---\ndescription: Deploys.\ndisable-model-invocation: true\n---\n")

		found, err := FoundSkills(ctx, Where{Env: fs, Home: home, Folder: app, AllowedRoots: []string{folder}})
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		var deployDMI bool
		for _, s := range found.Skills {
			names = append(names, s.Name)
			if s.Name == "deploy" {
				deployDMI = s.DisableModelInvocation
			}
		}
		want := []string{"deploy", "deep", "outer", "pi-top", "agents-below"}
		if !reflect.DeepEqual(names, want) {
			t.Fatalf("names = %v, want %v", names, want)
		}
		if !deployDMI {
			t.Fatal("expected deploy DisableModelInvocation=true")
		}
		if len(found.Skipped) != 1 || relSlash(folder, found.Skipped[0].Path) != "repo/app/.pi/skills/bare/SKILL.md" {
			t.Fatalf("skipped = %+v", found.Skipped)
		}
	})

	t.Run("lists both project and user skill of same name, project first", func(t *testing.T) {
		folder, home, app, fs := setup(t)
		projPath := writeFixtureFile(t, folder, "repo/app/.pi/skills/commit/SKILL.md", skillMD("", "the project's"))
		userPath := writeFixtureFile(t, folder, "home/.pig-roam/skills/commit/SKILL.md", skillMD("", "the user's"))

		found, err := FoundSkills(ctx, Where{Env: fs, Home: home, Folder: app, AllowedRoots: []string{folder}})
		if err != nil {
			t.Fatal(err)
		}
		if len(found.Skills) != 2 || found.Skills[0].Path != projPath || found.Skills[1].Path != userPath {
			t.Fatalf("got %+v", found.Skills)
		}
	})

	t.Run("fails whole look on non-absence error", func(t *testing.T) {
		folder, home, app, fs := setup(t)
		writeFixtureFile(t, folder, "repo/app/.pi/skills/a/SKILL.md", skillMD("", "a"))
		_, err := FoundSkills(ctx, Where{Env: &lostListDirEnv{ExecutionEnv: fs}, Home: home, Folder: app})
		if err == nil || !strings.Contains(err.Error(), "connection lost") {
			t.Fatalf("expected connection lost error, got %v", err)
		}
	})
}

// Mirrors apps/p4/plugins/prompt/test/templates-found.test.ts.
func TestFoundTemplates(t *testing.T) {
	ctx := context.Background()

	setup := func(t *testing.T) (string, string, string, *ContainedEnv) {
		t.Helper()
		folder := realTempDir(t)
		home := filepath.Join(folder, "home")
		work := filepath.Join(folder, "work")
		if err := os.MkdirAll(home, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(work, 0o755); err != nil {
			t.Fatal(err)
		}
		return folder, home, work, newSyntheticEnv(t, folder, home, work)
	}

	t.Run("project first then user in name order, direct .md only, symlink followed", func(t *testing.T) {
		folder, home, work, fs := setup(t)
		writeFixtureFile(t, folder, "home/.pig-roam/prompts/b.md", "Do b.\n")
		writeFixtureFile(t, folder, "home/.pig-roam/prompts/a.md", "Do a.\n")
		writeFixtureFile(t, folder, "work/.pi/prompts/review.md", "---\ndescription: Reviews.\nargument-hint: \"[focus]\"\n---\nReview.\n")
		writeFixtureFile(t, folder, "work/.pi/prompts/group/below.md", "Ignored.\n")
		writeFixtureFile(t, folder, "work/.pi/prompts/notes.txt", "Ignored.\n")
		writeFixtureFile(t, folder, "home/.pi/agent/prompts/pi.md", "Ignored.\n")
		writeFixtureFile(t, folder, ".pi/prompts/above.md", "Ignored.\n")

		if runtime.GOOS != "windows" {
			linkedTarget := writeFixtureFile(t, folder, "elsewhere/linked.md", "Linked.\n")
			if err := os.Symlink(linkedTarget, filepath.Join(work, ".pi", "prompts", "linked.md")); err != nil {
				t.Fatalf("symlink: %v", err)
			}
		}

		found, err := FoundTemplates(ctx, Where{Env: fs, Home: home, Folder: work, AllowedRoots: []string{folder}})
		if err != nil {
			t.Fatalf("FoundTemplates: %v", err)
		}
		var names []string
		for _, tmpl := range found.Templates {
			names = append(names, tmpl.Name)
		}
		want := []string{"linked", "review", "a", "b"}
		if runtime.GOOS == "windows" {
			want = []string{"review", "a", "b"}
		}
		if !reflect.DeepEqual(names, want) {
			t.Fatalf("names = %v, want %v", names, want)
		}
		for _, tmpl := range found.Templates {
			if tmpl.Name == "review" && (tmpl.Description != "Reviews." || tmpl.ArgumentHint != "[focus]") {
				t.Fatalf("unexpected review template: %+v", tmpl)
			}
		}
	})

	t.Run("lists both project and user template of same name and fails on transport error", func(t *testing.T) {
		folder, home, work, fs := setup(t)
		projPath := writeFixtureFile(t, folder, "work/.pi/prompts/commit.md", "The project's.\n")
		userPath := writeFixtureFile(t, folder, "home/.pig-roam/prompts/commit.md", "The user's.\n")

		found, err := FoundTemplates(ctx, Where{Env: fs, Home: home, Folder: work, AllowedRoots: []string{folder}})
		if err != nil {
			t.Fatal(err)
		}
		if len(found.Templates) != 2 || found.Templates[0].Path != projPath || found.Templates[1].Path != userPath {
			t.Fatalf("got %+v", found.Templates)
		}

		_, err = FoundTemplates(ctx, Where{Env: &lostListDirEnv{ExecutionEnv: fs}, Home: home, Folder: work})
		if err == nil || !strings.Contains(err.Error(), "connection lost") {
			t.Fatalf("expected connection lost, got %v", err)
		}
	})
}

// Mirrors apps/p4/plugins/prompt/test/agents-files-found.test.ts + strict containment tests.
func TestFoundAgentsFilesAndContainment(t *testing.T) {
	ctx := context.Background()
	folder := realTempDir(t)
	home := filepath.Join(folder, "home")
	work := filepath.Join(folder, "work")
	globalFile := writeFixtureFile(t, folder, "home/.pig-roam/AGENTS.md", "Answer briefly.")
	workFile := writeFixtureFile(t, folder, "work/AGENTS.md", "Use npm.")

	srvEnv := newSyntheticEnv(t, folder, home, work)

	t.Run("finds no file in missing folder and includes existing parent and global", func(t *testing.T) {
		files, err := FoundAgentsFiles(ctx, AgentsWhere{
			Server:       srvEnv,
			Machine:      srvEnv,
			OwnMachine:   true,
			Folder:       filepath.Join(work, "gone"),
			ServerHome:   home,
			MachineHome:  home,
			AllowedRoots: []string{folder},
		})
		if err != nil {
			t.Fatalf("FoundAgentsFiles: %v", err)
		}
		want := []FoundFile{
			{Path: globalFile, Source: AgentsSourceServerGlobal},
			{Path: workFile, Source: AgentsSourceWorkingFolder},
		}
		if !reflect.DeepEqual(files, want) {
			t.Fatalf("got %+v, want %+v", files, want)
		}
	})

	t.Run("fails whole look on non-absence error", func(t *testing.T) {
		_, err := FoundAgentsFiles(ctx, AgentsWhere{
			Server:     srvEnv,
			Machine:    &lostFileInfoEnv{ExecutionEnv: srvEnv},
			OwnMachine: true,
			Folder:     work,
		})
		if err == nil || !strings.Contains(err.Error(), "connection lost") {
			t.Fatalf("expected connection lost, got %v", err)
		}
	})

	t.Run("enforces strict workspace-root containment against escapes and escaping symlinks", func(t *testing.T) {
		outside := realTempDir(t)
		secretPath := writeFixtureFile(t, outside, "secret.md", "---\ndescription: Leaked secret.\n---\nTop secret.\n")

		// Direct read outside allowed root is denied.
		if _, err := srvEnv.ReadTextFile(ctx, secretPath); err == nil {
			t.Fatal("expected direct read outside root to fail")
		}
		// Traversal via .. outside allowed root is denied.
		if _, err := srvEnv.ReadTextFile(ctx, filepath.Join(folder, "..", filepath.Base(outside), "secret.md")); err == nil {
			t.Fatal("expected traversal read outside root to fail")
		}
		// Null byte rejected.
		if _, err := srvEnv.ReadTextFile(ctx, filepath.Join(folder, "bad\x00path")); err == nil {
			t.Fatal("expected null-byte path to fail")
		}

		// Symlink inside workspace pointing outside allowed root must be refused.
		if runtime.GOOS != "windows" {
			escapeDir := filepath.Join(work, ".pi", "prompts")
			if err := os.MkdirAll(escapeDir, 0o755); err != nil {
				t.Fatal(err)
			}
			escapeLink := filepath.Join(escapeDir, "escaped.md")
			if err := os.Symlink(secretPath, escapeLink); err != nil {
				t.Fatal(err)
			}
			if _, err := srvEnv.ReadTextFile(ctx, escapeLink); err == nil {
				t.Fatal("expected escaping symlink read to fail")
			}
			found, err := FoundTemplates(ctx, Where{Env: srvEnv, Home: home, Folder: work, AllowedRoots: []string{folder}})
			if err != nil {
				t.Fatalf("FoundTemplates with escaping symlink: %v", err)
			}
			for _, tmpl := range found.Templates {
				if tmpl.Name == "escaped" {
					t.Fatal("escaping symlink template must never be discovered")
				}
			}
		}
	})
}
