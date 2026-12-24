// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/fleet"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

func foldersServer(t *testing.T) (*Server, *runtime.Runtime, string) {
	t.Helper()
	work := resolvedFolder(t.TempDir())
	t.Setenv("HOME", resolvedFolder(t.TempDir()))
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	isolated := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rt, err := runtime.Start(ctx, runtime.Options{Name: "folders", IsolatedRoot: isolated, CWD: work, URL: "http://127.0.0.1:18831"})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = rt.Close(ctx)
	})
	srv, err := New(Config{Host: "127.0.0.1", AllowRemote: true, CWD: work, IsolatedRoot: isolated, Runtime: rt})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	return srv, rt, work
}

// callFrom calls handler, as the machine at remote when it is given.
func callFrom(t *testing.T, handler http.HandlerFunc, method, path, body, remote string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, "http://127.0.0.1"+path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:50000"
	if remote != "" {
		req.RemoteAddr = remote
	}
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler(rec, req)
	out := map[string]any{}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s: %s", method, path, rec.Body)
	}
	return rec.Code, out
}

func folderNames(out map[string]any) []string {
	names := []string{}
	list, _ := out["folders"].([]any)
	for _, f := range list {
		names = append(names, filepath.Base(f.(string)))
	}
	return names
}

func TestWorkspaceFoldersListsAndMakes(t *testing.T) {
	srv, _, work := foldersServer(t)
	for _, name := range []string{"Beta", "alpha", "alpine/deep", ".hidden"} {
		if err := os.MkdirAll(filepath.Join(work, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(work, "alphabet.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	list := func(path string) (int, map[string]any) {
		return callFrom(t, srv.handleWorkspaceFolders, http.MethodGet, "/api/workspace/folders?path="+url.QueryEscape(path), "", "")
	}
	sep := string(filepath.Separator)
	for _, tc := range []struct {
		typed   string
		missing float64
		want    []string
	}{
		{work + sep, 0, []string{"alpha", "alpine", "Beta"}},
		{work + sep + "AL", 1, []string{"alpha", "alpine"}},
		{work + sep + "alpine", 0, []string{"alpine"}},
		{work + sep + ".h", 1, []string{".hidden"}},
		{work + sep + "new" + sep + "deep", 2, []string{}},
	} {
		code, out := list(tc.typed)
		if code != http.StatusOK || out["missing"] != tc.missing || !slices.Equal(folderNames(out), tc.want) {
			t.Errorf("%s: %d %v, want %v missing and %v", tc.typed, code, out, tc.missing, tc.want)
		}
	}
	if code, _ := list("alpha"); code != http.StatusBadRequest {
		t.Errorf("a relative path = %d, want 400", code)
	}
	if code, _ := list(filepath.Join(work, "alphabet.txt", "x")); code != http.StatusForbidden {
		t.Errorf("a path through a file = %d, want 403", code)
	}

	code, out := callFrom(t, srv.handleWorkspaceFolders, http.MethodGet, "/api/workspace/folders", "", "")
	if code != http.StatusOK || out["home"] != os.Getenv("HOME") || !slices.Contains(out["recent"].([]any), any(work)) {
		t.Errorf("nothing typed: %d %v", code, out)
	}

	body, _ := json.Marshal(map[string]string{"path": "~" + sep + "code" + sep + "demo"})
	code, out = callFrom(t, srv.handleWorkspaceFolders, http.MethodPost, "/api/workspace/folders", string(body), "")
	made := filepath.Join(os.Getenv("HOME"), "code", "demo")
	if info, err := os.Stat(made); code != http.StatusOK || out["folder"] != made || err != nil || !info.IsDir() {
		t.Errorf("make: %d %v, %v", code, out, err)
	}
}

func TestWorkspaceFoldersKeepsAnotherMachineInOpenedWorkspaces(t *testing.T) {
	srv, _, work := foldersServer(t)
	outside := resolvedFolder(t.TempDir())
	if err := os.MkdirAll(filepath.Join(outside, "secret"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(work, "link")); err != nil {
		t.Skip(err)
	}
	const peer = "10.0.0.99:54321"
	get := func(path string) (int, map[string]any) {
		return callFrom(t, srv.handleWorkspaceFolders, http.MethodGet, "/api/workspace/folders?path="+url.QueryEscape(path), "", peer)
	}
	if code, out := get(work + "/"); code != http.StatusOK || len(folderNames(out)) != 0 {
		t.Errorf("the opened workspace: %d %v, want it without the link that leads out", code, out)
	}
	for _, path := range []string{outside + "/", work + "/link/", work + "/link/secret", work + "/link/new", work + "/../"} {
		if code, out := get(path); code != http.StatusForbidden {
			t.Errorf("GET %s = %d %v, want 403", path, code, out)
		}
	}
	if _, out := callFrom(t, srv.handleWorkspaceFolders, http.MethodGet, "/api/workspace/folders", "", peer); out["home"] != "" {
		t.Errorf("home = %v, want none for a caller who may not use it", out["home"])
	}
	for _, path := range []string{outside + "/new", work + "/link/new"} {
		body, _ := json.Marshal(map[string]string{"path": path})
		if code, _ := callFrom(t, srv.handleWorkspaceFolders, http.MethodPost, "/api/workspace/folders", string(body), peer); code != http.StatusForbidden {
			t.Errorf("POST %s = %d, want 403", path, code)
		}
	}
	if _, err := os.Stat(filepath.Join(outside, "new")); !os.IsNotExist(err) {
		t.Errorf("a refused folder was made: %v", err)
	}
}

func TestCodingProjectPrivateModelAndSessionElsewhere(t *testing.T) {
	srv, rt, work := foldersServer(t)
	other := resolvedFolder(t.TempDir())
	make := func(name, folder string, private bool) runtime.CodingProject {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"name": name, "folder": folder, "model": "fake/two", "private": private})
		code, out := callFrom(t, srv.handleCodingProjects, http.MethodPost, "/api/coding/projects", string(body), "")
		if code != http.StatusCreated {
			t.Fatalf("create %s: %d %v", name, code, out)
		}
		raw, _ := json.Marshal(out["project"])
		var proj runtime.CodingProject
		_ = json.Unmarshal(raw, &proj)
		return proj
	}
	open, private := make("Open", other, false), make("Private", work, true)
	if open.Private || !private.Private {
		t.Fatalf("private marks: %+v %+v", open, private)
	}
	world := rt.ThingsWorld()
	member, err := world.CreatePerson("Mia", things.ManualSource(), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := world.PutIn(things.PersonCaller(world.MachineOwner()), open.Parent, things.PersonParty(member), things.ManualSource()); err != nil {
		t.Fatal(err)
	}
	children, err := world.WorkspaceChildren(things.PersonCaller(member), open.Parent)
	if err != nil {
		t.Fatal(err)
	}
	seen := []string{}
	for _, ch := range children {
		seen = append(seen, ch.Name)
	}
	if !slices.Contains(seen, "Open") || slices.Contains(seen, "Private") {
		t.Errorf("a person in Coding sees %v, want Open and not Private", seen)
	}
	tree, err := rt.ListCodingTree()
	if err != nil || len(tree.Projects) != 2 {
		t.Fatalf("the owner's projects: %+v, %v", tree, err)
	}

	// Its sessions start with its model, while it is offered.
	offered := []fleet.ModelOption{{ID: "fake/one"}, {ID: "fake/two"}}
	at := httptest.NewRequest(http.MethodGet, "/api/models?project="+url.QueryEscape(other), nil)
	if got := srv.defaultModelOf(at, offered); got != "fake/two" {
		t.Errorf("the project's model = %q, want fake/two", got)
	}
	if got := srv.defaultModelOf(at, offered[:1]); got != "fake/one" {
		t.Errorf("a model no longer offered = %q, want fake/one", got)
	}

	// A session of a project may work in another folder and stays that project's.
	body, _ := json.Marshal(map[string]any{"title": "t", "cwd": work, "project": other})
	code, out := callFrom(t, srv.handleDurableConversations, http.MethodPost, "/api/durable/conversations", string(body), "")
	conv, _ := out["conversation"].(map[string]any)
	if code != http.StatusCreated || conv["cwd"] != work || conv["project"] != other {
		t.Errorf("session elsewhere: %d %v", code, out)
	}
	code, _ = callFrom(t, srv.handleDurableConversations, http.MethodPost, "/api/durable/conversations", `{"title":"t","project":"/not/one"}`, "")
	if code != http.StatusNotFound {
		t.Errorf("a session of no project = %d, want 404", code)
	}
}

func TestCodingProjectRestore(t *testing.T) {
	srv, _, work := foldersServer(t)
	body, _ := json.Marshal(map[string]any{"name": "Demo", "folder": work, "model": "fake/two"})
	_, out := callFrom(t, srv.handleCodingProjects, http.MethodPost, "/api/coding/projects", string(body), "")
	id := out["project"].(map[string]any)["id"].(string)
	archived := func() []any {
		t.Helper()
		_, out := callFrom(t, srv.handleCodingProjects, http.MethodGet, "/api/coding/projects?archived=true", "", "")
		return out["projects"].([]any)
	}
	item := "/api/coding/projects/" + id
	if code, _ := callFrom(t, srv.handleCodingProjectItem, http.MethodPatch, item, `{"archived":false}`, ""); code != http.StatusNotFound {
		t.Errorf("restoring a live project = %d, want 404", code)
	}
	if code, _ := callFrom(t, srv.handleCodingProjectItem, http.MethodDelete, item, "", ""); code != http.StatusOK || len(archived()) != 1 {
		t.Fatalf("archive = %d, archived %v", code, archived())
	}
	code, out := callFrom(t, srv.handleCodingProjectItem, http.MethodPatch, item, `{"archived":false}`, "")
	proj, _ := out["project"].(map[string]any)
	if code != http.StatusOK || proj["name"] != "Demo" || proj["folder"] != work || proj["model"] != "fake/two" {
		t.Errorf("restore = %d %v", code, out)
	}
	if left := archived(); len(left) != 0 {
		t.Errorf("still archived: %v", left)
	}
}
