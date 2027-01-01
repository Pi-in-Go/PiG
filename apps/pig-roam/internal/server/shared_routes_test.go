// SPDX-License-Identifier: MIT

package server

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
)

// sharing is a PiG Roam with two projects and people in different places. The roles an invite gives here are "member"
// and "guest"; both read what is shared with them, and a member also sends to its agents (shared_chats_test.go).
type sharing struct {
	t                    *testing.T
	ts                   *httptest.Server
	srv                  *Server
	rt                   *runtime.Runtime
	shared, private      runtime.CodingProject
	sharedDir, secretDir string
	inShared, inPrivate  string // chats
	inScratch, archived  string
}

func newSharing(t *testing.T) *sharing {
	t.Helper()
	ts, srv, _, _ := setupSkinExtrasTestServer(t, false)
	if _, ok := srv.cfg.Runtime.SignInProviders().Get(signin.InviteProvider); !ok {
		live := srv.cfg.Runtime.Liveness()
		t.Fatalf("invite sign-in provider not registered (chordActive=%v chordError=%q needsNode=%v)", live.ChordActive, live.ChordError, srv.cfg.Runtime.NeedsNode())
	}
	s := &sharing{t: t, ts: ts, srv: srv, rt: srv.cfg.Runtime}
	s.sharedDir, s.secretDir = s.folder("shared"), s.folder("secret")
	s.shared, s.private = s.project("Shared", s.sharedDir), s.project("Private", s.secretDir)
	s.inShared, s.inPrivate = s.chat("Fix the parser", s.sharedDir), s.chat("Secret plan", s.secretDir)
	s.inScratch, s.archived = s.chat("Scratch chat", ""), s.chat("Old work", s.sharedDir)
	if _, err := s.rt.ArchiveDurableConversation(t.Context(), s.archived, true); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s *sharing) folder(name string) string {
	s.t.Helper()
	dir, err := filepath.EvalSymlinks(s.t.TempDir())
	if err != nil {
		s.t.Fatal(err)
	}
	dir = filepath.Join(dir, name)
	if err := os.Mkdir(dir, 0o755); err != nil {
		s.t.Fatal(err)
	}
	return dir
}

func (s *sharing) project(name, folder string) runtime.CodingProject {
	s.t.Helper()
	project, err := s.rt.CreateCodingProject(name, folder, "", "")
	if err != nil {
		s.t.Fatal(err)
	}
	return project
}

func (s *sharing) chat(title, cwd string) string {
	s.t.Helper()
	conv, err := s.rt.CreateDurableConversation(s.t.Context(), title, cwd)
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.rt.AppendDurableMessage(s.t.Context(), conv.ID, "user", "words of "+title); err != nil {
		s.t.Fatal(err)
	}
	return conv.ID
}

// invited is somebody who used an invite to workspace.
func (s *sharing) invited(workspace, role, name string) (token, person string) {
	s.t.Helper()
	code, made := call(s.t, s.ts, http.MethodPost, "/api/things/invites", "", fmt.Sprintf(`{"workspace":%q,"role":%q,"uses":"one"}`, workspace, role))
	link, _ := made["url"].(string)
	if code != http.StatusCreated || link == "" {
		s.t.Fatalf("invite to %s as %s: %d %v", workspace, role, code, made)
	}
	_, link, _ = strings.Cut(link, "#")
	code, redeemed := s.ask(http.MethodPost, signin.InvitePath, "", fmt.Sprintf(`{"token":%q,"name":%q}`, link, name))
	token, _ = redeemed["token"].(string)
	if code != http.StatusOK || token == "" {
		s.t.Fatalf("%s uses the invite: %d %v", name, code, redeemed)
	}
	return token, s.personOf(token)
}

func (s *sharing) personOf(token string) string {
	s.t.Helper()
	_, mine := s.ask(http.MethodGet, "/api/me/sign-ins", token, "")
	me, _ := mine["me"].(map[string]any)
	person, _ := me["person"].(string)
	if person == "" {
		s.t.Fatalf("who the sign-in is: %v", mine)
	}
	return person
}

// ask sends a request from another computer.
func (s *sharing) ask(method, path, token, body string) (int, map[string]any) {
	s.t.Helper()
	rec := s.record(method, path, token, body)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (s *sharing) record(method, path, token, body string, contentType ...string) *httptest.ResponseRecorder {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(s.t.Context(), 10*time.Second)
	defer cancel()
	host := strings.TrimPrefix(s.ts.URL, "http://")
	req := httptest.NewRequest(method, s.ts.URL+path, strings.NewReader(body)).WithContext(ctx)
	req.RemoteAddr = "10.9.8.7:54321"
	req.Host = host
	req.Header.Set("Origin", s.ts.URL)
	req.Header.Set("Content-Type", cmp.Or(strings.Join(contentType, ""), "application/json"))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	s.srv.Handler().ServeHTTP(rec, req)
	return rec
}

func (s *sharing) mustChange(method, path, body string) {
	s.t.Helper()
	if code, out := call(s.t, s.ts, method, path, "", body); code >= 300 {
		s.t.Fatalf("%s %s %s: %d %v", method, path, body, code, out)
	}
}

func (s *sharing) takeOut(workspace, person string) {
	s.t.Helper()
	s.mustChange(http.MethodPost, "/api/things/people", fmt.Sprintf(`{"workspace":%q,"action":"takeOut","party":{"kind":"person","person":%q}}`, workspace, person))
}

func (s *sharing) hidePeople(workspace string) {
	s.t.Helper()
	s.mustChange(http.MethodPatch, "/api/things/people", fmt.Sprintf(`{"workspace":%q,"showsPeople":false}`, workspace))
}

func ids(t *testing.T, body map[string]any, list string) []string {
	t.Helper()
	rows, ok := body[list].([]any)
	if !ok {
		t.Fatalf("no %s in %v", list, body)
	}
	out := []string{}
	for _, row := range rows {
		id, _ := row.(map[string]any)["id"].(string)
		out = append(out, id)
	}
	return out
}

func (s *sharing) reads(token string, projects, chats []string) {
	s.t.Helper()
	code, body := s.ask(http.MethodGet, "/api/coding/projects", token, "")
	if got := ids(s.t, body, "projects"); code != http.StatusOK || fmt.Sprint(got) != fmt.Sprint(projects) {
		s.t.Errorf("projects: %d %v, want %v", code, got, projects)
	}
	code, body = s.ask(http.MethodGet, "/api/durable/conversations", token, "")
	if got := ids(s.t, body, "conversations"); code != http.StatusOK || fmt.Sprint(got) != fmt.Sprint(chats) {
		s.t.Errorf("chats: %d %v, want %v", code, got, chats)
	}
}

func entriesOf(chat string) string { return "/api/durable/conversations/" + chat + "/entries" }

// openToPeople names every route that somebody who is not an owner gets an answer from, and why they may. A route
// that is not here is the owner's: a new one fails until somebody has decided about it.
var openToPeople = map[string]string{
	"/":                                       "public: the page",
	"/classic":                                "public: the page",
	"/classic.css":                            "public: the page",
	"/classic.js":                             "public: the page",
	"/terminal-input.js":                      "public: the page",
	"/terminal-screen.js":                     "public: the page",
	"/terminal-pane.js":                       "public: the page",
	"/p4":                                     "public: the page",
	"/p4/":                                    "public: the page",
	"/w/":                                     "public: the page",
	"/_chord/web/":                            "public: the page",
	"/tokens.css":                             "public: the page",
	"/fonts/inter/":                           "public: the page",
	"/logo.png":                               "public: the page",
	"/fonts/":                                 "public: the page",
	"/plugins/":                               "public: the page",
	"/api/health":                             "public: that PiG Roam is there, and no more",
	"/api/signin":                             "public: whether the caller is signed in",
	"/_pig-roam/signed-in":                    "public: whether the caller is signed in",
	"/_pig-roam/sign-in/":                     "public: signing in",
	"/_pig-roam/sign-out":                     "public: signing out",
	"/_pig-roam/invite/":                      "public: joining by invite",
	"/_pi-roam/signed-in":                     "public: whether the caller is signed in",
	"/_pi-roam/sign-in/":                      "public: signing in",
	"/_pi-roam/sign-out":                      "public: signing out",
	"/_pi-roam/invite/":                       "public: joining by invite",
	"/_p4/plugin-library/":                    "public: the program text plugins import, which a page loads without a sign-in",
	"/_p4/signed-in":                          "public: whether the caller is signed in",
	"/_p4/sign-in/":                           "public: signing in",
	"/_p4/sign-out":                           "public: signing out",
	"/_p4/invite/":                            "public: joining by invite",
	"/api/me/sign-ins":                        "own: their sign-ins",
	"/api/me/sign-ins/":                       "own: one of them",
	"/api/preferences":                        "own: their preferences",
	"/api/things/locate":                      "world: decides for the caller",
	"/api/things/who-may":                     "world: decides for the caller",
	"/api/things/people":                      "world: decides for the caller",
	"/api/things/persons/":                    "world: decides for the caller",
	"/api/things/groups":                      "world: decides for the caller",
	"/api/things/groups/":                     "world: decides for the caller",
	"/api/things/invites":                     "world: decides for the caller",
	"/api/things/invites/":                    "world: decides for the caller",
	"/api/things/picker":                      "world: decides for the caller",
	"/api/things/workspaces":                  "world: decides for the caller",
	"/api/things/workspaces/":                 "world: decides for the caller",
	"/api/things/workspaces/follow-folder":    "world: decides for the caller",
	"/api/things/managed":                     "world: decides for the caller",
	"/api/sessions/defaults":                  "world: decides for the caller",
	"/api/notes/notebooks":                    "world: decides for the caller",
	"/api/notes":                              "world: decides for the caller",
	"/api/notes/order":                        "world: decides for the caller",
	"/api/backup/settings":                    "world: decides for the caller",
	"/api/backup/sessions":                    "world: decides for the caller",
	"/api/v2/transport/status":                "constant: active transport lane and public addresses",
	"/api/preferences/views":                  "constant: the same for everybody",
	"/api/i18n/de":                            "constant: the texts of the page",
	"/api/i18n/languages":                     "constant: the texts of the page",
	"/api/i18n/resolve":                       "constant: the texts of the page",
	"/api/i18n/page":                          "constant: the texts of the page",
	"/api/i18n/ja":                            "constant: the texts of the page",
	"/api/i18n/zh-Hans":                       "constant: the texts of the page",
	"/api/i18n/zh-Hant":                       "constant: the texts of the page",
	"/api/i18n/ko":                            "constant: the texts of the page",
	"/api/i18n/es":                            "constant: the texts of the page",
	"/api/i18n/fr":                            "constant: the texts of the page",
	"/api/i18n/zh-CN":                         "constant: the texts of the page",
	"/api/i18n/zh-TW":                         "constant: the texts of the page",
	"/api/i18n/zh-HK":                         "constant: the texts of the page",
	"/api/i18n/zh-SG":                         "constant: the texts of the page",
	"/api/session/permissions":                "own: what the caller may do",
	"/api/code/colors":                        "constant: colors for the code it is sent",
	"/api/p4/chrome/state":                    "own: who the caller is",
	"/api/p4/auth/texts":                      "constant: the texts of the page",
	"/api/p4/things/summary":                  "constant: the same for everybody",
	"/api/p4/api-v1/info":                     "constant: the same for everybody",
	"/api/p4/host-bridge/spec":                "constant: the same for everybody",
	"/api/p4/sign-in/summary":                 "constant: the same for everybody",
	"/api/coding/projects":                    "shared: the projects the reader is present in",
	"/api/coding/projects/":                   "shared: one of them",
	"/api/durable/conversations":              "shared: the chats of those projects",
	"/api/durable/conversations/{id}/entries": "shared: the transcript of one of them",
	"/api/durable/conversations/{id}/live":    "shared: what runs and waits in one of them",
	"/api/chat/stream":                        "chat: a member sends to its agent, and a reader follows it",
	"/api/chat/stop":                          "chat: a member stops its agent",
	"/api/chat/queue":                         "chat: what waits there",
	"/api/chat/steer":                         "chat: a member adds a message to its agent's work",
	"/api/chat/pending":                       "chat: what its agent asks",
	"/api/chat/respond":                       "chat: a member answers it",
	"/api/attachments":                        "chat: the files of a member's message",
}

func TestEveryRouteIsTheOwnersUnlessListed(t *testing.T) {
	s := newSharing(t)
	seen := map[string]bool{}
	for _, route := range s.srv.RegisteredRoutes() {
		seen[route.Pattern] = true
		if route.Audience == AudienceOwner {
			continue
		}
		if openToPeople[route.Pattern] == "" {
			t.Errorf("%s is open to %s, and nothing says why", route.Pattern, route.Audience)
		}
		want := AudienceSignedIn
		switch why, _, _ := strings.Cut(openToPeople[route.Pattern], ":"); why {
		case "public":
			want = AudiencePublic
		case "shared":
			want = AudienceShared
		case "chat":
			want = AudienceChat
		}
		if route.Audience != want {
			t.Errorf("%s is open to %s: %s", route.Pattern, route.Audience, openToPeople[route.Pattern])
		}
	}
	for pattern := range openToPeople {
		if !seen[pattern] {
			t.Errorf("%s is no route", pattern)
		}
	}
}

func TestEachRoleOnEveryRoute(t *testing.T) {
	s := newSharing(t)
	pi := s.rt.ThingsWorld().Pi()
	elsewhere := s.project("Elsewhere", s.folder("elsewhere"))
	guest, _ := s.invited(s.shared.ID, "guest", "Gil")
	member, _ := s.invited(s.shared.ID, "member", "Mia")
	everywhere, _ := s.invited(pi, "member", "Eve")
	other, _ := s.invited(elsewhere.ID, "member", "Oda")
	gone, goneID := s.invited(s.shared.ID, "member", "Rex")
	s.takeOut(s.shared.ID, goneID)
	ownerID := s.rt.ThingsWorld().MachineOwner()
	methods := []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}
	// What guessing would ask for: things that exist, and that nobody here was given.
	guesses := map[string][]string{
		"/api/coding/projects/":                   {s.private.ID, "nothing"},
		"/api/durable/conversations/":             {s.inShared, s.inShared + "/export", s.inShared + "/fork", s.inPrivate + "/export", s.inPrivate + "/archive"},
		"/api/durable/conversations/{id}/entries": {s.inPrivate, s.inScratch, "999", "0", "x"},
		"/api/durable/conversations/{id}/live":    {s.inPrivate, s.inScratch, "999", "0", "x"},
	}
	for _, role := range []struct {
		name, token string
		signedIn    bool
	}{
		{"nobody", "", false}, {"made up", "made-up.token", false}, {"removed", gone, false},
		{"guest", guest, true}, {"member", member, true}, {"member of Pi", everywhere, true}, {"member elsewhere", other, true},
	} {
		for _, route := range s.srv.RegisteredRoutes() {
			if route.Audience == AudiencePublic {
				continue
			}
			paths := []string{strings.ReplaceAll(route.Pattern, "{id}", "x")}
			if strings.HasSuffix(route.Pattern, "/") {
				paths[0] += "x"
			}
			body := "{}"
			if route.Audience == AudienceSignedIn {
				paths = append(paths, paths[0]+"?workspace="+s.private.ID+"&person="+ownerID+"&notebook="+s.private.ID+"&to="+s.shared.ID)
				if strings.HasSuffix(route.Pattern, "/") {
					paths = append(paths, route.Pattern+s.private.ID, route.Pattern+ownerID)
				}
				body = fmt.Sprintf(`{"workspace":%q,"name":"Taken over","to":%q,"showsPeople":true,"action":"putIn","party":{"kind":"person","person":%q}}`, s.private.ID, s.shared.ID, ownerID)
			}
			for _, id := range guesses[route.Pattern] {
				if strings.Contains(route.Pattern, "{id}") {
					paths = append(paths, strings.ReplaceAll(route.Pattern, "{id}", id))
				} else {
					paths = append(paths, route.Pattern+id)
				}
			}
			for _, path := range paths {
				for _, method := range methods {
					reading := method == http.MethodGet || method == http.MethodHead
					rec := s.record(method, path, role.token, body)
					code := rec.Code
					switch {
					case !role.signedIn:
						if code != http.StatusUnauthorized {
							t.Errorf("%s: %s %s = %d, want 401", role.name, method, path, code)
						}
					case route.Audience == AudienceOwner, route.Audience == AudienceShared && !reading:
						if code != http.StatusForbidden {
							t.Errorf("%s: %s %s = %d, want 403", role.name, method, path, code)
						}
					case route.Audience == AudienceChat: // none of these names a chat
						if code < 400 {
							t.Errorf("%s: %s %s = %d, want a refusal", role.name, method, path, code)
						}
					case route.Audience == AudienceShared && path != route.Pattern && role.name != "member of Pi":
						if code < 400 {
							t.Errorf("%s: %s %s = %d, want a refusal", role.name, method, path, code)
						}
					}
					if role.name == "member of Pi" {
						continue
					}
					for _, secret := range []string{s.private.ID, s.secretDir, "Secret plan", "Scratch chat"} {
						if strings.Contains(rec.Body.String(), secret) {
							t.Errorf("%s: %s %s tells %q", role.name, method, path, secret)
						}
					}
				}
			}
		}
	}
	project, err := s.rt.GetCodingProject(s.private.ID)
	if err != nil || project != s.private {
		t.Errorf("the private project after all this: %+v %v", project, err)
	}
	s.reads(member, []string{s.shared.ID}, []string{s.inShared})
}

func TestAnInvitedPersonReadsWhatIsSharedWithThem(t *testing.T) {
	for _, role := range []string{"guest", "member"} {
		t.Run(role, func(t *testing.T) {
			s := newSharing(t)
			token, _ := s.invited(s.shared.ID, role, "Gil")
			s.reads(token, []string{s.shared.ID}, []string{s.inShared})
			if code, body := s.ask(http.MethodGet, "/api/coding/projects/"+s.shared.ID, token, ""); code != http.StatusOK {
				t.Errorf("the project: %d %v", code, body)
			}
			code, body := s.ask(http.MethodGet, entriesOf(s.inShared), token, "")
			if raw, _ := json.Marshal(body); code != http.StatusOK || !strings.Contains(string(raw), "words of Fix the parser") {
				t.Errorf("the transcript: %d %s", code, raw)
			}
			// What is not shared answers exactly as what does not exist.
			wantCode, want := s.ask(http.MethodGet, entriesOf("999"), token, "")
			for _, chat := range []string{s.inPrivate, s.inScratch, s.archived, "x", "0", "-1"} {
				if code, body := s.ask(http.MethodGet, entriesOf(chat), token, ""); code != http.StatusNotFound || code != wantCode || fmt.Sprint(body) != fmt.Sprint(want) {
					t.Errorf("chat %s: %d %v, want %d %v", chat, code, body, wantCode, want)
				}
			}
			wantCode, want = s.ask(http.MethodGet, "/api/coding/projects/nothing", token, "")
			if code, body := s.ask(http.MethodGet, "/api/coding/projects/"+s.private.ID, token, ""); code != http.StatusNotFound || code != wantCode || fmt.Sprint(body) != fmt.Sprint(want) {
				t.Errorf("the private project: %d %v, want %d %v", code, body, wantCode, want)
			}
		})
	}
}

func TestTheOwnerStillReadsEverything(t *testing.T) {
	s := newSharing(t)
	for _, chat := range []string{s.inShared, s.inPrivate, s.inScratch, s.archived} {
		if code, body := call(t, s.ts, http.MethodGet, entriesOf(chat), "", ""); code != http.StatusOK {
			t.Errorf("chat %s: %d %v", chat, code, body)
		}
	}
	_, body := call(t, s.ts, http.MethodGet, "/api/durable/conversations", "", "")
	if got := ids(t, body, "conversations"); len(got) != 4 {
		t.Errorf("chats: %v", got)
	}
	_, body = call(t, s.ts, http.MethodGet, "/api/coding/projects", "", "")
	if got := ids(t, body, "projects"); len(got) != 2 {
		t.Errorf("projects: %v", got)
	}
}

func TestSharingEndsWithTheNextRequest(t *testing.T) {
	s := newSharing(t)
	token, person := s.invited(s.shared.ID, "member", "Mia")
	// Present in a second place too, so that being taken out of the first does not end the sign-in.
	s.mustChange(http.MethodPost, "/api/things/people", fmt.Sprintf(`{"workspace":%q,"action":"putIn","party":{"kind":"person","person":%q}}`, s.private.ID, person))
	s.reads(token, []string{s.private.ID, s.shared.ID}, []string{s.inPrivate, s.inShared})
	s.takeOut(s.shared.ID, person)
	s.reads(token, []string{s.private.ID}, []string{s.inPrivate})
	if code, _ := s.ask(http.MethodGet, entriesOf(s.inShared), token, ""); code != http.StatusNotFound {
		t.Errorf("the transcript after being taken out: %d", code)
	}
	s.mustChange(http.MethodDelete, "/api/coding/projects/"+s.private.ID, "")
	s.reads(token, []string{}, []string{})
	if code, _ := s.ask(http.MethodGet, entriesOf(s.inPrivate), token, ""); code != http.StatusNotFound {
		t.Errorf("the transcript of an archived project: %d", code)
	}
}

func TestAPrivatePlaceIsClosedToThoseFromAbove(t *testing.T) {
	s := newSharing(t)
	token, _ := s.invited(s.rt.ThingsWorld().Pi(), "member", "Eve")
	s.reads(token, []string{s.private.ID, s.shared.ID}, []string{s.inPrivate, s.inShared})
	s.hidePeople(s.private.ID)
	s.reads(token, []string{s.shared.ID}, []string{s.inShared})
	if code, _ := s.ask(http.MethodGet, entriesOf(s.inPrivate), token, ""); code != http.StatusNotFound {
		t.Errorf("the private place's transcript: %d", code)
	}
}

func TestAFolderOfTwoProjectsIsReadByThoseInBoth(t *testing.T) {
	for _, name := range []string{"A twin", "Twin"} { // before and after Shared in the list
		s := newSharing(t)
		token, _ := s.invited(s.shared.ID, "member", "Mia")
		twin := s.project(name, s.sharedDir)
		s.reads(token, []string{s.shared.ID}, []string{})
		if code, _ := s.ask(http.MethodGet, entriesOf(s.inShared), token, ""); code != http.StatusNotFound {
			t.Errorf("a chat that may be %s's: %d", name, code)
		}
		s.mustChange(http.MethodDelete, "/api/coding/projects/"+twin.ID, "")
		s.reads(token, []string{s.shared.ID}, []string{s.inShared})
	}
}

func TestAForkSaysNothingOfAChatThatIsNotShared(t *testing.T) {
	s := newSharing(t)
	token, _ := s.invited(s.shared.ID, "member", "Mia")
	said, err := s.rt.AppendDurableMessage(t.Context(), s.inShared, "user", "more")
	if err != nil {
		t.Fatal(err)
	}
	fork, err := s.rt.ForkDurableConversation(t.Context(), s.inShared, said.ID)
	if err != nil {
		t.Fatal(err)
	}
	s.reads(token, []string{s.shared.ID}, []string{fork.ID, s.inShared})
	if _, err := s.rt.ArchiveDurableConversation(t.Context(), s.inShared, true); err != nil {
		t.Fatal(err)
	}
	_, body := s.ask(http.MethodGet, "/api/durable/conversations", token, "")
	for _, row := range body["conversations"].([]any) {
		if parent := row.(map[string]any)["parentId"]; parent != nil {
			t.Errorf("a chat names its unshared parent %v", parent)
		}
	}
	if got := ids(t, body, "conversations"); len(got) != 1 {
		t.Errorf("chats: %v", got)
	}
}

// The page asks before it draws anything, and is told whether to leave out what only an owner gets.
func TestTheSignedInProbeTellsAReaderFromAnOwner(t *testing.T) {
	s := newSharing(t)
	reader, _ := s.invited(s.shared.ID, "guest", "Gil")
	if got := s.record(http.MethodGet, "/_p4/signed-in", reader, ""); got.Code != http.StatusOK || got.Header().Get("X-Pig-Roam-Access") != "shared" {
		t.Errorf("a reader: %d %v", got.Code, got.Header())
	}
	link, err := s.rt.NewOwnerLink()
	if err != nil {
		t.Fatal(err)
	}
	_, secret, _ := strings.Cut(link, "#")
	_, body := call(t, s.ts, http.MethodPost, "/_p4/sign-in/owner/", "", `{"token":"`+secret+`"}`)
	owner, _ := body["token"].(string)
	if got := s.record(http.MethodGet, "/_p4/signed-in", owner, ""); got.Code != http.StatusOK || got.Header().Get("X-Pig-Roam-Access") != "" {
		t.Errorf("the owner: %d %v", got.Code, got.Header())
	}
}

// A chat belongs to its project, wherever it works.
func TestAPrivateProjectsChatInASharedFolderStaysPrivate(t *testing.T) {
	s := newSharing(t)
	token, _ := s.invited(s.shared.ID, "member", "Mia")
	conv, err := s.rt.CreateDurableConversationIn(t.Context(), "Private work in a shared folder", s.sharedDir, s.secretDir)
	if err != nil {
		t.Fatal(err)
	}
	s.reads(token, []string{s.shared.ID}, []string{s.inShared})
	if code, _ := s.ask(http.MethodGet, entriesOf(conv.ID), token, ""); code != http.StatusNotFound {
		t.Errorf("its transcript: %d", code)
	}
}

func TestAMessageFromAChatThatIsNotSharedDoesNotNameIt(t *testing.T) {
	s := newSharing(t)
	token, _ := s.invited(s.shared.ID, "member", "Mia")
	from := runtime.DurableSender{Session: s.inPrivate, Name: "Secret plan"}
	if _, err := s.rt.AppendDurableAgentMessage(t.Context(), s.inShared, from, "please look"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{entriesOf(s.inShared), "/api/durable/conversations"} {
		_, body := s.ask(http.MethodGet, path, token, "")
		if said := fmt.Sprint(body); strings.Contains(said, "Secret plan") {
			t.Errorf("%s names the chat it came from: %s", path, said)
		}
	}
}

// Upstream's reader sees the queued messages too: the tick `read` gives the agent's view, which holds its `pi.inbox`
// (apps/p4/plugins/sessions/contract.ts, AgentConversation).
func TestWhoReadsAChatIsToldWhatWaitsInIt(t *testing.T) {
	s := newSharing(t)
	token, _ := s.invited(s.shared.ID, "guest", "Ada")
	if code, shown := s.ask(http.MethodGet, entriesOf(s.inShared), token, ""); code != http.StatusOK || shown["live"] == nil {
		t.Errorf("somebody invited is told: %d %v", code, shown)
	}
	if code, shown := call(t, s.ts, http.MethodGet, entriesOf(s.inShared), "", ""); code != http.StatusOK || shown["live"] == nil {
		t.Errorf("the owner is told: %d %v", code, shown)
	}
}
