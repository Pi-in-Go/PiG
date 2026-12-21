package prompt

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness/environments"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/durable/env"
)

type stubKeep struct {
	reach func(ctx context.Context, machine base.ThingId, kind base.KindName) (*MachineHost, error)
}

func (s stubKeep) Reach(ctx context.Context, machine base.ThingId, kind base.KindName) (*MachineHost, error) {
	return s.reach(ctx, machine, kind)
}

// Mirrors apps/p4/plugins/prompt/test/{agents-files,skills,templates}-object.test.ts.
func TestLocationObjectsLiveAndAdmission(t *testing.T) {
	ctx := context.Background()

	t.Run("AgentsFilesAt reacts to file create, remove, empty, and HomeFolder default", func(t *testing.T) {
		root := realTempDir(t)
		home := filepath.Join(root, "home")
		work := filepath.Join(root, "work")
		if err := os.MkdirAll(home, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(work, 0o755); err != nil {
			t.Fatal(err)
		}
		gFile := writeFixtureFile(t, root, "home/.pig-roam/AGENTS.md", "Global.")

		srvEnv := &countingEnv{ExecutionEnv: newSyntheticEnv(t, root, home, home), id: "node:local"}
		machEnv := &countingEnv{ExecutionEnv: newSyntheticEnv(t, root, home, work), id: "node:local"}
		hostVal := &MachineHost{Env: machEnv, Home: home, AllowedRoots: []string{root}}
		keep := NewSimpleWatchable[MachineKeep](stubKeep{
			reach: func(_ context.Context, _ base.ThingId, _ base.KindName) (*MachineHost, error) {
				return hostVal, nil
			},
		})

		look := FilesLook(srvEnv, base.KindName(environments.ThisDevice.Name), AgentsFilesLookOptions{
			ServerHome:   home,
			AllowedRoots: []string{root},
		})
		live := StartLiveLocation(ctx, "this-device", base.KindName(environments.ThisDevice.Name), work, keep, look)
		defer live.Close()

		waitCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		first, err := live.WaitFirstLook(waitCtx)
		if err != nil || first.Kind != LookedFound || len(first.Value.Files) != 1 || first.Value.Files[0].Path != gFile {
			t.Fatalf("first = %+v err=%v", first, err)
		}

		// Create work/CLAUDE.md and trigger watch.
		claudeFile := writeFixtureFile(t, root, "work/CLAUDE.md", "Work.")
		machEnv.fireWatch(env.FileChangePaths{Paths: []string{claudeFile}})
		updated, err := live.WaitUntil(waitCtx, func(v Looked[FoundFilesResult]) bool {
			return v.Kind == LookedFound && len(v.Value.Files) == 2
		})
		if err != nil || updated.Value.Files[1].Path != claudeFile {
			t.Fatalf("after create = %+v err=%v", updated, err)
		}

		// Empty work/CLAUDE.md -> dropped.
		writeFixtureFile(t, root, "work/CLAUDE.md", "")
		machEnv.fireWatch(env.FileChangePaths{Paths: []string{claudeFile}})
		emptied, err := live.WaitUntil(waitCtx, func(v Looked[FoundFilesResult]) bool {
			return v.Kind == LookedFound && len(v.Value.Files) == 1
		})
		if err != nil || len(emptied.Value.Files) != 1 {
			t.Fatalf("after empty = %+v err=%v", emptied, err)
		}

		// HomeFolder ("") resolves to host.Home.
		homeLive := StartLiveLocation(ctx, "this-device", base.KindName(environments.ThisDevice.Name), HomeFolder, keep, look)
		defer homeLive.Close()
		homeFound, err := homeLive.WaitFirstLook(waitCtx)
		if err != nil || homeFound.Kind != LookedFound || len(homeFound.Value.Files) != 1 || homeFound.Value.Files[0].Path != gFile {
			t.Fatalf("homeFound = %+v err=%v", homeFound, err)
		}
	})

	t.Run("SkillsAt and TemplatesAt follow live create, edit, delete, and unreachable host", func(t *testing.T) {
		root := realTempDir(t)
		home := filepath.Join(root, "home")
		work := filepath.Join(root, "work")
		if err := os.MkdirAll(home, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(work, 0o755); err != nil {
			t.Fatal(err)
		}
		machEnv := &countingEnv{ExecutionEnv: newSyntheticEnv(t, root, home, work), id: "node:local"}
		var reachable atomic.Bool
		reachable.Store(true)
		hostVal := &MachineHost{Env: machEnv, Home: home, AllowedRoots: []string{root}}
		keep := NewSimpleWatchable[MachineKeep](stubKeep{
			reach: func(_ context.Context, _ base.ThingId, _ base.KindName) (*MachineHost, error) {
				if !reachable.Load() {
					return nil, nil
				}
				return hostVal, nil
			},
		})

		waitCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()

		skillsLive := StartLiveLocation(ctx, "this-device", base.KindName(environments.ThisDevice.Name), work, keep, SkillsLook)
		defer skillsLive.Close()
		s0, err := skillsLive.WaitFirstLook(waitCtx)
		if err != nil || s0.Kind != LookedFound || len(s0.Value.Skills) != 0 {
			t.Fatalf("s0 = %+v err=%v", s0, err)
		}
		skPath := writeFixtureFile(t, root, "work/.pi/skills/review/SKILL.md", "---\ndescription: Reviews.\n---\nBody.\n")
		machEnv.fireWatch(env.FileChangePaths{Paths: []string{skPath}})
		s1, err := skillsLive.WaitUntil(waitCtx, func(v Looked[FoundSkillsResult]) bool {
			return v.Kind == LookedFound && len(v.Value.Skills) == 1
		})
		if err != nil || s1.Value.Skills[0].Name != "review" {
			t.Fatalf("s1 = %+v err=%v", s1, err)
		}

		tmplLive := StartLiveLocation(ctx, "this-device", base.KindName(environments.ThisDevice.Name), work, keep, TemplatesLook)
		defer tmplLive.Close()
		t0, err := tmplLive.WaitFirstLook(waitCtx)
		if err != nil || t0.Kind != LookedFound || len(t0.Value.Templates) != 0 {
			t.Fatalf("t0 = %+v err=%v", t0, err)
		}
		tPath := writeFixtureFile(t, root, "work/.pi/prompts/check.md", "---\ndescription: Checks.\n---\nCheck $1.\n")
		machEnv.fireWatch(env.FileChangePaths{Paths: []string{tPath}})
		t1, err := tmplLive.WaitUntil(waitCtx, func(v Looked[FoundTemplatesResult]) bool {
			return v.Kind == LookedFound && len(v.Value.Templates) == 1
		})
		if err != nil || t1.Value.Templates[0].Description != "Checks." {
			t.Fatalf("t1 = %+v err=%v", t1, err)
		}

		// Drop host -> keeper change transitions to LookedFailed.
		reachable.Store(false)
		keep.Set(keep.Value())
		failed, err := tmplLive.WaitUntil(waitCtx, func(v Looked[FoundTemplatesResult]) bool {
			return v.Kind == LookedFailed
		})
		if err != nil || failed.Kind != LookedFailed {
			t.Fatalf("expected LookedFailed, got %+v err=%v", failed, err)
		}
	})

	t.Run("machine rule admission for AgentsFilesList, SkillsList, TemplatesList", func(t *testing.T) {
		world, err := things.OpenWorld(filepath.Join(t.TempDir(), "things.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		defer world.Close()

		world.RegisterKind(environments.ThisDevice)
		piWS := base.WorkspaceId(world.Pi())
		owner := things.PersonCaller(world.MachineOwner())
		outsider := things.PersonCaller("outsider")
		agent := things.AgentCaller("sess-1")

		machID, err := world.MakeThing(things.ServerCaller(), string(piWS), environments.ThisDevice.Name, "This device", map[string]any{}, things.Without{}, false)
		if err != nil {
			t.Fatalf("MakeThing ThisDevice: %v", err)
		}

		// Owner has Use on machine -> admitted for all three lists.
		adm, err := AdmitAgentsFilesList(world, piWS, base.ThingId(machID), owner)
		if err != nil || string(adm.Kind) != environments.ThisDevice.Name {
			t.Fatalf("owner AgentsFilesList: adm=%+v err=%v", adm, err)
		}
		if _, err := AdmitSkillsList(world, piWS, base.ThingId(machID), owner); err != nil {
			t.Fatalf("owner SkillsList: %v", err)
		}
		if _, err := AdmitTemplatesList(world, piWS, base.ThingId(machID), owner); err != nil {
			t.Fatalf("owner TemplatesList: %v", err)
		}

		// Outsider denied on all three.
		if _, err := AdmitAgentsFilesList(world, piWS, base.ThingId(machID), outsider); err == nil {
			t.Fatal("expected outsider denied on AgentsFilesList")
		}
		if _, err := AdmitSkillsList(world, piWS, base.ThingId(machID), outsider); err == nil {
			t.Fatal("expected outsider denied on SkillsList")
		}
		if _, err := AdmitTemplatesList(world, piWS, base.ThingId(machID), outsider); err == nil {
			t.Fatal("expected outsider denied on TemplatesList")
		}

		// Agents denied on AgentsFilesList (people only), admitted on SkillsList & TemplatesList if they have Work.
		if _, err := AdmitAgentsFilesList(world, piWS, base.ThingId(machID), agent); err == nil {
			t.Fatal("expected agent denied on AgentsFilesList")
		}
		if _, err := AdmitSkillsList(world, piWS, base.ThingId(machID), things.ServerCaller()); err == nil {
			t.Fatal("expected server denied on SkillsList")
		}
		if _, err := AdmitTemplatesList(world, piWS, base.ThingId(machID), things.ServerCaller()); err == nil {
			t.Fatal("expected server denied on TemplatesList")
		}
	})
}
