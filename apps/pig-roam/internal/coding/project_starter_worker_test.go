package coding

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeProjectDeps struct {
	above       SessionDefaults
	device      string
	checkErr    error
	machineTick string
	checked     bool
}

func (d *fakeProjectDeps) NearestDefaults(_ context.Context, _ string) (SessionDefaults, error) {
	return d.above, nil
}
func (d *fakeProjectDeps) ThisDevice(_ context.Context) (string, error) {
	return d.device, nil
}
func (d *fakeProjectDeps) CheckMachine(_ context.Context, _, _ string, _ Caller) error {
	d.checked = true
	return d.checkErr
}
func (d *fakeProjectDeps) MachineTick(caller Caller) string {
	if caller.Kind == CallerServer {
		return ""
	}
	return d.machineTick
}

// Mirrors upstream apps/p4/plugins/coding/test/project.test.ts.
func TestMakeProject(t *testing.T) {
	ctx := context.Background()

	t.Run("comes with one fixed Defaults: folder, this device, model; rest from nearest defaults", func(t *testing.T) {
		model := ModelChoice{Provider: "prov-1", Model: "faux-1", Thinking: "medium"}
		view := "pi.transcript.session"
		deps := &fakeProjectDeps{
			above: SessionDefaults{
				Model:     &model,
				Shared:    false,
				OpensWith: &view,
			},
			device:      "m-this-device",
			machineTick: "use",
		}

		// Explicit model & folder; machine omitted -> uses this device.
		customModel := ModelChoice{Provider: "prov-2", Model: "faux-2", Thinking: "high"}
		res, err := MakeProject(ctx, deps, ProjectMakingRequest{
			Parent: "pi",
			Input: ProjectInput{
				Folder: "/work/p3-things",
				Model:  OptionalModelChoice{Set: true, Value: &customModel},
			},
			Caller: Caller{Kind: CallerServer},
		})
		if err != nil {
			t.Fatalf("MakeProject error: %v", err)
		}
		if res.Private {
			t.Fatalf("expected private=false by default")
		}
		if len(res.Things) != 1 {
			t.Fatalf("expected 1 fixed thing, got %d", len(res.Things))
		}
		th := res.Things[0]
		if th.Kind != SessionDefaultsKind || th.Name != SessionDefaultsName || !th.Fixed {
			t.Fatalf("unexpected fixed thing metadata: %+v", th)
		}
		if th.Input.Location == nil || th.Input.Location.Machine != "m-this-device" || th.Input.Location.Folder != "/work/p3-things" {
			t.Fatalf("unexpected location: %+v", th.Input.Location)
		}
		if th.Input.Model == nil || *th.Input.Model != customModel {
			t.Fatalf("unexpected model: %+v", th.Input.Model)
		}
		if th.Input.Shared != false || th.Input.OpensWith == nil || *th.Input.OpensWith != view {
			t.Fatalf("expected shared and opensWith inherited from above: %+v", th.Input)
		}
		if deps.checked {
			t.Fatalf("server caller should bypass checkMachine")
		}
		if len(res.Requires) != 1 || res.Requires[0].Kind != RequirementModelOffered {
			t.Fatalf("expected only model-offered requirement for server caller, got %+v", res.Requires)
		}

		// Model omitted -> inherits model from nearest defaults above.
		resInherited, err := MakeProject(ctx, deps, ProjectMakingRequest{
			Parent: "pi",
			Input:  ProjectInput{Folder: "/bare"},
			Caller: Caller{Kind: CallerPerson, Person: "ann"},
		})
		if err != nil {
			t.Fatalf("MakeProject inherited error: %v", err)
		}
		if !deps.checked {
			t.Fatalf("person caller should run checkMachine")
		}
		if resInherited.Things[0].Input.Model == nil || *resInherited.Things[0].Input.Model != model {
			t.Fatalf("expected inherited model %+v, got %+v", model, resInherited.Things[0].Input.Model)
		}
		if len(resInherited.Requires) != 2 || resInherited.Requires[0].Kind != RequirementAnswer || resInherited.Requires[1].Kind != RequirementModelOffered {
			t.Fatalf("expected answer + model-offered requirements, got %+v", resInherited.Requires)
		}

		// Explicit null model -> no model-offered requirement.
		resNullModel, err := MakeProject(ctx, deps, ProjectMakingRequest{
			Parent: "pi",
			Input: ProjectInput{
				Folder: "/nomodel",
				Model:  OptionalModelChoice{Set: true, Value: nil},
			},
			Caller: Caller{Kind: CallerServer},
		})
		if err != nil {
			t.Fatalf("MakeProject null model error: %v", err)
		}
		if resNullModel.Things[0].Input.Model != nil || len(resNullModel.Requires) != 0 {
			t.Fatalf("expected nil model and 0 requires, got model=%+v reqs=%+v", resNullModel.Things[0].Input.Model, resNullModel.Requires)
		}
	})

	t.Run("private flag flows into commit result; refuses missing machine and unauthorized caller", func(t *testing.T) {
		priv := true
		deps := &fakeProjectDeps{device: "m1"}
		res, err := MakeProject(ctx, deps, ProjectMakingRequest{
			Parent: "pi",
			Input:  ProjectInput{Folder: "/secret", Private: &priv},
			Caller: Caller{Kind: CallerServer},
		})
		if err != nil || !res.Private {
			t.Fatalf("expected private=true, got (%v, %v)", res.Private, err)
		}

		// No machine available on this device -> ErrNoMachine.
		noDev := &fakeProjectDeps{device: ""}
		_, err = MakeProject(ctx, noDev, ProjectMakingRequest{
			Parent: "pi",
			Input:  ProjectInput{Folder: "/p3"},
			Caller: Caller{Kind: CallerServer},
		})
		if !IsForbiddenNoMachine(err) {
			t.Fatalf("expected ErrNoMachine, got %v", err)
		}

		// Unauthorized person refused at once.
		deniedErr := errors.New("forbidden: notHere")
		refusing := &fakeProjectDeps{device: "m1", checkErr: deniedErr}
		_, err = MakeProject(ctx, refusing, ProjectMakingRequest{
			Parent: "team",
			Input:  ProjectInput{Folder: "/p3"},
			Caller: Caller{Kind: CallerPerson, Person: "ann"},
		})
		if !errors.Is(err, deniedErr) {
			t.Fatalf("expected checkMachine error, got %v", err)
		}

		// Invalid folder path refused.
		if _, err := MakeProject(ctx, deps, ProjectMakingRequest{
			Parent: "pi",
			Input:  ProjectInput{Folder: "relative/path"},
			Caller: Caller{Kind: CallerServer},
		}); err == nil {
			t.Fatalf("expected relative folder rejected")
		}
	})
}

type fakeWorkspaceRef struct {
	opensWith *OpensWith
	released  bool
	setCalls  int
}

func (r *fakeWorkspaceRef) OpensWith() *OpensWith { return r.opensWith }
func (r *fakeWorkspaceRef) SetOpensWith(_ context.Context, ow *OpensWith) error {
	r.setCalls++
	r.opensWith = ow
	return nil
}
func (r *fakeWorkspaceRef) Release() { r.released = true }

type fakeStarterDeps struct {
	pi    string
	store StarterStore
	ref   *fakeWorkspaceRef
}

func (d *fakeStarterDeps) Pi(_ context.Context) (string, error) { return d.pi, nil }
func (d *fakeStarterDeps) Store() StarterStore                  { return d.store }
func (d *fakeStarterDeps) HoldWorkspace(_ context.Context, _ string) (StarterWorkspaceRef, error) {
	return d.ref, nil
}

// Mirrors upstream apps/p4/plugins/coding/test/starter.test.ts (using t.TempDir() for FileStarterStore).
func TestStarterPass(t *testing.T) {
	ctx := context.Background()

	t.Run("sets Pi opensWith once on fresh Pi and preserves later owner changes across restarts", func(t *testing.T) {
		dir := t.TempDir()
		store := NewFileStarterStore(dir)
		ref := &fakeWorkspaceRef{opensWith: nil}
		deps := &fakeStarterDeps{pi: "pi-1", store: store, ref: ref}

		if err := StarterPass(ctx, deps); err != nil {
			t.Fatalf("first StarterPass: %v", err)
		}
		if !ref.released {
			t.Fatalf("expected workspace ref released")
		}
		if ref.opensWith == nil || ref.opensWith.Kind != OpensWithApp || ref.opensWith.App != CodingApp {
			t.Fatalf("expected OpensWith coding app, got %+v", ref.opensWith)
		}
		if decided, err := store.IsDecided(ctx, "pi-1"); err != nil || !decided {
			t.Fatalf("expected decided=true, got (%v, %v)", decided, err)
		}

		// Owner changes Pi's OpensWith back to nil; restart reloads FileStarterStore from disk and changes nothing.
		ref.opensWith = nil
		ref.released = false
		reloaded := &fakeStarterDeps{pi: "pi-1", store: NewFileStarterStore(dir), ref: ref}
		if err := StarterPass(ctx, reloaded); err != nil {
			t.Fatalf("second StarterPass: %v", err)
		}
		if ref.opensWith != nil || ref.setCalls != 1 {
			t.Fatalf("owner's change should be preserved: opensWith=%+v setCalls=%d", ref.opensWith, ref.setCalls)
		}
	})

	t.Run("keeps existing view or app OpensWith on a Pi in use while still recording decided", func(t *testing.T) {
		cases := []*OpensWith{
			{Kind: OpensWithView, View: "pi.notes.notes"},
			{Kind: OpensWithApp, App: "acme.board.app"},
		}
		for _, mine := range cases {
			store := NewMemoryStarterStore()
			ref := &fakeWorkspaceRef{opensWith: mine}
			deps := &fakeStarterDeps{pi: "pi-existing", store: store, ref: ref}
			if err := StarterPass(ctx, deps); err != nil {
				t.Fatalf("StarterPass: %v", err)
			}
			if ref.opensWith != mine || ref.setCalls != 0 {
				t.Fatalf("expected existing OpensWith kept unchanged, got %+v (setCalls=%d)", ref.opensWith, ref.setCalls)
			}
			if decided, _ := store.IsDecided(ctx, "pi-existing"); !decided {
				t.Fatalf("expected decided recorded even when existing OpensWith kept")
			}
		}
	})
}

type fakeServerHost struct {
	servedKinds []WorkspaceKindSpec
	storeName   string
	contribID   string
	onLive      func(context.Context) error
	projectDeps ProjectMakingDeps
	starterDeps StarterDeps
}

func (h *fakeServerHost) ServeWorkspaceKind(spec WorkspaceKindSpec, _ WorkspaceKindHandler) {
	h.servedKinds = append(h.servedKinds, spec)
}
func (h *fakeServerHost) ProjectMakingDeps() ProjectMakingDeps { return h.projectDeps }
func (h *fakeServerHost) ServeStarterStore(name string, _ StarterStore) {
	h.storeName = name
}
func (h *fakeServerHost) ContributeOnLive(id string, pass func(context.Context) error) {
	h.contribID = id
	h.onLive = pass
}
func (h *fakeServerHost) StarterDeps() StarterDeps { return h.starterDeps }

// Mirrors upstream apps/p4/plugins/coding/test/server.test.ts.
func TestServeCoding(t *testing.T) {
	ref := &fakeWorkspaceRef{}
	host := &fakeServerHost{
		projectDeps: &fakeProjectDeps{device: "m1"},
		starterDeps: &fakeStarterDeps{pi: "pi-root", store: NewMemoryStarterStore(), ref: ref},
	}
	ServeCoding(host)

	// Serves ONLY pi.coding.project (never pi.coding.coding).
	if len(host.servedKinds) != 1 || host.servedKinds[0].Name != ProjectKind {
		t.Fatalf("expected only %s served, got %+v", ProjectKind, host.servedKinds)
	}
	if host.storeName != StarterStoreName || host.contribID != StarterContributionName || host.onLive == nil {
		t.Fatalf("starter not wired properly: store=%q contrib=%q", host.storeName, host.contribID)
	}
	if err := host.onLive(context.Background()); err != nil {
		t.Fatalf("onLive starter pass error: %v", err)
	}
	if ref.opensWith == nil || ref.opensWith.App != CodingApp {
		t.Fatalf("expected starter pass to set CodingApp, got %+v", ref.opensWith)
	}
}

type fakeAgentMaker struct {
	allowed map[string]bool
	lastIn  ProjectInput
	lastPar string
}

func (m *fakeAgentMaker) MakeWorkspaceAsAgents(_ context.Context, parent, kind, name string, input ProjectInput) (string, error) {
	if !m.allowed[parent] {
		return "", errors.New(parent + " is no place you have a role in (pi__things__workspace__workspaces lists them)")
	}
	m.lastPar = parent
	m.lastIn = input
	return "ws-" + name, nil
}

// Mirrors upstream apps/p4/plugins/coding/test/worker.test.ts.
func TestWorkerProjectMake(t *testing.T) {
	ctx := context.Background()
	maker := &fakeAgentMaker{allowed: map[string]bool{"mine": true}}

	spec := MakeProjectToolSpec("workspace ids from workspaces", "You become Admin of what you make.")
	if spec.QualifiedName != "pi__coding__project__make" || !strings.Contains(spec.Description, "pi__environments__machine") {
		t.Fatalf("unexpected tool spec: %+v", spec)
	}

	res, err := ExecuteProjectMake(ctx, maker, ProjectMakeParams{
		Workspace: "mine",
		Name:      "webshop",
		Folder:    "/tmp/webshop",
	})
	if err != nil || res.Workspace != "ws-webshop" || maker.lastPar != "mine" {
		t.Fatalf("make below allowed place: res=%+v err=%v", res, err)
	}

	// Refused below place without role.
	if _, err := ExecuteProjectMake(ctx, maker, ProjectMakeParams{
		Workspace: "none",
		Name:      "x",
		Folder:    "/tmp/x",
	}); err == nil || !strings.Contains(err.Error(), "none is no place you have a role in") {
		t.Fatalf("expected role refusal, got %v", err)
	}

	// Private flag passed through.
	priv := true
	resPriv, err := ExecuteProjectMake(ctx, maker, ProjectMakeParams{
		Workspace: "mine",
		Name:      "secret",
		Folder:    "/tmp/secret",
		Private:   &priv,
	})
	if err != nil || resPriv.Workspace != "ws-secret" || maker.lastIn.Private == nil || !*maker.lastIn.Private {
		t.Fatalf("private make failed: res=%+v err=%v in=%+v", resPriv, err, maker.lastIn)
	}
}
