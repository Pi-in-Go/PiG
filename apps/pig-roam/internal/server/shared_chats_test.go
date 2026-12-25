// SPDX-License-Identifier: MIT

package server

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

// together is a chat of a shared project with an agent that works, its owner, and a member and a guest of the project.
type together struct {
	*turns
	people        *sharing
	project       runtime.CodingProject
	member, guest string // their sign-ins
	mia, gil      string // who they are
	secret        string // a chat of a project nobody was invited to
}

func startTogether(t *testing.T) *together {
	c := startTurns(t, func(o *runtime.Options) { o.DisableChord = false }) // signing in needs it
	s := &sharing{t: t, ts: c.ts, srv: c.srv, rt: c.rt}
	conv, err := c.rt.CreateDurableConversation(t.Context(), "Ours", s.folder("ours"))
	if err != nil {
		t.Fatal(err)
	}
	c.id = conv.ID
	secretDir := s.folder("secret")
	s.project("Secret", secretDir)
	both := &together{turns: c, people: s, project: s.project("Ours", conv.CWD), secret: s.chat("Secret plan", secretDir)}
	both.member, both.mia = s.invited(both.project.ID, "member", "Mia")
	both.guest, both.gil = s.invited(both.project.ID, "guest", "Gil")
	return both
}

func (b *together) as(token, method, path string, body any) (int, map[string]any) {
	b.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		b.t.Fatal(err)
	}
	return b.people.ask(method, path, token, string(raw))
}

func (b *together) message(prompt string) map[string]any {
	return map[string]any{"prompt": prompt, "durableConversationId": b.id}
}

func TestAMemberSendsAndEverybodySeesWhoWroteIt(t *testing.T) {
	b := startTogether(t)
	if got := <-b.send(b.id, "one"); !strings.Contains(got, "re one") {
		t.Fatalf("the owner's own message: %s", got)
	}
	code, _ := b.as(b.member, http.MethodPost, "/api/chat/stream", b.message("two"))
	if code != http.StatusOK || !slices.Equal(b.said(), []string{"user:one", "assistant:re one", "user:two", "assistant:re two"}) {
		t.Fatalf("a member sends: %d, the chat is %q", code, b.said())
	}
	ownerID := b.rt.ThingsWorld().MachineOwner()
	for _, reader := range []struct {
		name, token string
		one, two    string // who wrote each, as the reader is told
		canSend     bool
	}{{"the owner", "", "", b.mia, true}, {"the member", b.member, ownerID, "", true}, {"the guest", b.guest, ownerID, b.mia, false}} {
		var got map[string]any
		if reader.token == "" {
			b.call(http.MethodGet, entriesOf(b.id), nil, http.StatusOK, &got)
		} else {
			_, got = b.as(reader.token, http.MethodGet, entriesOf(b.id), nil)
		}
		if got["canSend"] != reader.canSend {
			t.Errorf("%s may send: %v", reader.name, got["canSend"])
		}
		entries, _ := got["entries"].([]any)
		if len(entries) != 4 {
			t.Fatalf("%s reads %v", reader.name, got)
		}
		for at, want := range map[int]string{0: reader.one, 2: reader.two} {
			sender, _ := entries[at].(map[string]any)["sender"].(map[string]any)
			who, _ := sender["person"].(string)
			if who != want || (want == b.mia && sender["name"] != "Mia") || (want != "" && sender["name"] == "") {
				t.Errorf("%s is told that message %d is from %v, want %q", reader.name, at, sender, want)
			}
		}
	}
}

// Where the agent runs, and with what, is the chat's: who is invited chooses neither.
func TestAMembersMessageRunsWhereTheChatIs(t *testing.T) {
	b := startTogether(t)
	elsewhere := b.people.folder("elsewhere")
	msg := b.message("two")
	msg["cwd"], msg["sessionPath"], msg["harness"] = elsewhere, filepath.Join(elsewhere, "s.jsonl"), "no-such-agent"
	msg["model"] = "their-model"
	if code, body := b.as(b.member, http.MethodPost, "/api/chat/stream", msg); code != http.StatusOK {
		t.Fatalf("a member sends: %d %v", code, body)
	}
	if left, _ := filepath.Glob(filepath.Join(elsewhere, "*")); len(left) != 0 {
		t.Errorf("the run left %q where the member pointed", left)
	}
	convs, err := b.rt.ListDurableConversations(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, conv := range convs {
		if conv.Model == "their-model" {
			t.Error("a member changed the chat's model")
		}
	}
	if !slices.Equal(b.said(), []string{"user:two", "assistant:re two"}) {
		t.Errorf("the chat is %q", b.said())
	}
}

func TestAMemberStopsAndQueuesInTheirChatOnly(t *testing.T) {
	b := startTogether(t)
	run, stream := b.hold("held")
	if code, got := b.as(b.member, http.MethodPost, "/api/chat/steer", map[string]any{"runId": run, "text": "two", "mode": "steer"}); code != http.StatusOK || got["mode"] != "queue" {
		t.Fatalf("a member's message waits: %d %v", code, got)
	}
	if got := texts(b.live().Queued); !slices.Equal(got, []string{"two"}) {
		t.Fatalf("the owner sees %q waiting", got)
	}
	// A guest sees the same, and changes none of it.
	if code, got := b.as(b.guest, http.MethodGet, "/api/chat/queue?conversationId="+b.id, nil); code != http.StatusOK || got["runId"] != run {
		t.Errorf("a guest sees %d %v", code, got)
	}
	for path, body := range map[string]map[string]any{
		"/api/chat/stream":  b.message("mine"),
		"/api/chat/stop":    {"runId": run},
		"/api/chat/steer":   {"runId": run, "text": "mine"},
		"/api/chat/queue":   {"conversationId": b.id, "take": "returned"},
		"/api/chat/respond": {"runId": run, "id": "x", "choice": "yes"},
	} {
		if code, got := b.as(b.guest, http.MethodPost, path, body); code != http.StatusForbidden {
			t.Errorf("a guest: POST %s = %d %v", path, code, got)
		}
	}
	// Every run at once is the owner's to stop.
	if code, _ := b.as(b.member, http.MethodPost, "/api/chat/stop", map[string]any{}); code != http.StatusForbidden || b.live().RunID != run {
		t.Errorf("a member stops everything: %d", code)
	}
	if code, _ := b.as(b.member, http.MethodGet, "/api/chat/pending", nil); code != http.StatusForbidden {
		t.Errorf("a member asks what every agent asks: %d", code)
	}
	if code, got := b.as(b.member, http.MethodPost, "/api/chat/stop", map[string]any{"runId": run}); code != http.StatusOK || got["stopped"] != 1.0 {
		t.Fatalf("a member stops the run: %d %v", code, got)
	}
	<-stream
	if b.started("two") {
		t.Error("the waiting message ran after Stop")
	}
}

func TestAPrivateChatIsClosedToEveryChatRequest(t *testing.T) {
	b := startTogether(t)
	ours := b.id
	b.id = b.secret
	run, stream := b.hold("held")
	defer func() { b.release("held"); <-stream }()
	before := len(b.entries())
	msg := b.message("theirs")
	for _, token := range []string{b.member, b.guest} {
		for _, ask := range []struct {
			method, path string
			body         any
		}{
			{http.MethodPost, "/api/chat/stream", msg},
			{http.MethodPost, "/api/chat/stream", map[string]any{"prompt": "no chat"}},
			{http.MethodPost, "/api/chat/stream", map[string]any{"prompt": "a file", "sessionPath": "/tmp/x.jsonl"}},
			{http.MethodGet, "/api/chat/stream?runId=" + run, nil},
			{http.MethodPost, "/api/chat/stop", map[string]any{"runId": run}},
			{http.MethodPost, "/api/chat/steer", map[string]any{"runId": run, "text": "theirs"}},
			{http.MethodGet, "/api/chat/queue?conversationId=" + b.secret, nil},
			{http.MethodGet, "/api/chat/queue?sessionPath=/tmp/x.jsonl", nil},
			{http.MethodPost, "/api/chat/queue", map[string]any{"conversationId": b.secret, "take": "returned"}},
			{http.MethodGet, "/api/chat/pending?runId=" + run, nil},
			{http.MethodPost, "/api/chat/respond", map[string]any{"runId": run, "id": "x"}},
			{http.MethodGet, "/api/durable/conversations/" + b.secret + "/live", nil},
		} {
			if code, got := b.as(token, ask.method, ask.path, ask.body); code != http.StatusNotFound {
				if named, _ := json.Marshal(ask.body); code == http.StatusForbidden && !strings.Contains(ask.path+string(named), `"`+b.secret) && !strings.Contains(ask.path, b.secret) {
					continue // it names a run, or no chat at all: a run that does not exist answers the same
				}
				t.Errorf("%s %s %v = %d %v", ask.method, ask.path, ask.body, code, got)
			}
		}
	}
	// Its run answers exactly as one that does not exist.
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		path, body := "/api/chat/stream?runId=", map[string]any(nil)
		if method == http.MethodPost {
			path, body = "/api/chat/stop?", map[string]any{"runId": run}
		}
		code, got := b.as(b.member, method, path+run, body)
		if body != nil {
			body["runId"] = "no-such-run"
		}
		if wantCode, want := b.as(b.member, method, path+"no-such-run", body); code != wantCode || fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s a private run: %d %v, and none: %d %v", method, code, got, wantCode, want)
		}
	}
	if b.live().RunID != run || len(b.entries()) != before {
		t.Error("something changed in the private chat")
	}
	for chat, want := range map[string]bool{ours: true, b.secret: false, "": false} {
		if _, got := b.as(b.member, http.MethodGet, "/api/session/permissions?conversationId="+chat, nil); got["canSend"] != want || got["isOwner"] != false {
			t.Errorf("a member in chat %q: %v", chat, got)
		}
	}
}

// events reads what a stream tells, event by event.
func (b *together) events(token, path string) (next func() string) {
	b.t.Helper()
	resp, cancel := b.open(http.MethodGet, path, token, "")
	b.t.Cleanup(func() { cancel(); _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		b.t.Fatalf("GET %s = %d", path, resp.StatusCode)
	}
	lines := bufio.NewScanner(resp.Body)
	lines.Buffer(nil, 1<<20)
	return func() string {
		for lines.Scan() {
			if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
				return data
			}
		}
		return ""
	}
}

func TestAReaderWatchesTheChatLive(t *testing.T) {
	b := startTogether(t)
	next := b.events(b.guest, "/api/durable/conversations/"+b.id+"/live")
	state := func() (got chatState) {
		t.Helper()
		if raw := next(); json.Unmarshal([]byte(raw), &got) != nil {
			t.Fatalf("the chat's state is %q", raw)
		}
		return got
	}
	if got := state(); got.RunID != "" || got.LastRunID != "" {
		t.Fatalf("a chat where nothing ran: %+v", got)
	}
	run, stream := b.hold("held")
	if got := state(); got.RunID != run {
		t.Fatalf("the owner sends, and the guest is told %+v", got)
	}
	follow := b.events(b.guest, "/api/chat/stream?runId="+run)
	b.release("held")
	<-stream
	var heard strings.Builder
	for event := follow(); event != ""; event = follow() {
		heard.WriteString(event)
	}
	if !strings.Contains(heard.String(), "re held") {
		t.Errorf("the guest follows the answer: %s", heard.String())
	}
	if got := state(); got.RunID != "" || got.LastRunID != run {
		t.Fatalf("the run is over, and the guest is told %+v", got)
	}
}

func TestWhatWaitsFromSomebodyTakenOutDoesNotRun(t *testing.T) {
	b := startTogether(t)
	// They stay in another project, so their sign-in goes on.
	other := b.people.project("Elsewhere", b.people.folder("elsewhere"))
	b.people.mustChange(http.MethodPost, "/api/things/people", fmt.Sprintf(`{"workspace":%q,"action":"putIn","party":{"kind":"person","person":%q}}`, other.ID, b.mia))
	run, stream := b.hold("held")
	if code, got := b.as(b.member, http.MethodPost, "/api/chat/steer", map[string]any{"runId": run, "text": "two"}); code != http.StatusOK {
		t.Fatalf("a member's message waits: %d %v", code, got)
	}
	b.people.takeOut(b.project.ID, b.mia)
	b.release("held")
	<-stream
	b.until("the run is over", func() bool { return b.live().RunID == "" })
	if b.started("two") || b.live().Returned != 1 {
		t.Errorf("after they were taken out: %+v", b.live())
	}
	if code, _ := b.as(b.member, http.MethodPost, "/api/chat/stream", b.message("three")); code != http.StatusNotFound || b.started("three") {
		t.Errorf("they still send: %d", code)
	}
}

func TestWhatIsOpenClosesWhenTheChatIsNoLongerShared(t *testing.T) {
	defer func(was time.Duration) { accessRecheck = was }(accessRecheck)
	accessRecheck = 20 * time.Millisecond
	b := startTogether(t)
	// They stay in another project, so their sign-in goes on.
	other := b.people.project("Elsewhere", b.people.folder("elsewhere"))
	b.people.mustChange(http.MethodPost, "/api/things/people", fmt.Sprintf(`{"workspace":%q,"action":"putIn","party":{"kind":"person","person":%q}}`, other.ID, b.mia))
	run, stream := b.hold("held")
	watch := b.events(b.member, "/api/durable/conversations/"+b.id+"/live")
	follow := b.events(b.member, "/api/chat/stream?runId="+run)
	if watch() == "" {
		t.Fatal("a member watches nothing")
	}
	time.Sleep(5 * accessRecheck) // it stays open while the chat is shared
	b.people.takeOut(b.project.ID, b.mia)
	for name, next := range map[string]func() string{"the chat": watch, "the run": follow} {
		closed := make(chan struct{})
		go func() {
			defer close(closed)
			for next() != "" {
			}
		}()
		select {
		case <-closed:
		case <-time.After(5 * time.Second):
			t.Errorf("%s is still open to them", name)
		}
	}
	if b.live().RunID != run {
		t.Error("the run ended with its reader")
	}
	b.release("held")
	<-stream
}

func TestOnlyWhoMaySendAddsFiles(t *testing.T) {
	b := startTogether(t)
	upload := "--x\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.txt\"\r\n\r\nhello\r\n--x--\r\n"
	for token, want := range map[string]int{b.member: http.StatusCreated, b.guest: http.StatusForbidden} {
		rec := b.people.record(http.MethodPost, "/api/attachments", token, upload, "multipart/form-data; boundary=x")
		if rec.Code != want || strings.Contains(rec.Body.String(), "attachments/") {
			t.Errorf("a file: %d %s, want %d", rec.Code, rec.Body, want)
		}
		if code, got := b.as(token, http.MethodGet, "/api/attachments", nil); code != http.StatusForbidden {
			t.Errorf("everybody's files: %d %v", code, got)
		}
	}
}

func TestAChatOfTwoProjectsIsSentToByMembersOfBoth(t *testing.T) {
	b := startTogether(t)
	other := b.people.project("Ours too", b.project.Folder)
	if code, _ := b.as(b.member, http.MethodPost, "/api/chat/stream", b.message("two")); code != http.StatusNotFound {
		t.Errorf("a member of one of the two sends: %d", code)
	}
	invite := fmt.Sprintf(`{"workspace":%q,"action":"putIn","party":{"kind":"person","person":%q}}`, other.ID, b.mia)
	b.people.mustChange(http.MethodPost, "/api/things/people", invite)
	if code, _ := b.as(b.member, http.MethodPost, "/api/chat/stream", b.message("two")); code != http.StatusOK {
		t.Errorf("a member of both sends: %d", code)
	}
}

func TestSharedMemberCWDOutsideRecentNeverFallsBackToOwnerCWD(t *testing.T) {
	b := startTogether(t)
	ownerActiveDir, err := filepath.EvalSymlinks(b.srv.currentCWD())
	if err != nil {
		t.Fatal(err)
	}
	convCWD, err := filepath.EvalSymlinks(b.rt.DurableConversationCWD(t.Context(), b.id))
	if err != nil {
		t.Fatal(err)
	}
	if convCWD == ownerActiveDir {
		t.Fatalf("expected distinct conversation CWD and owner active CWD, both %q", convCWD)
	}
	// Ensure conversation CWD is not in listRecentWorkspaces.
	_, _ = b.rt.RemoveRecentWorkspace(convCWD)
	for _, rec := range b.srv.listRecentWorkspaces(ownerActiveDir) {
		if rec.Path == convCWD {
			t.Fatalf("expected %q to be outside listRecentWorkspaces", convCWD)
		}
	}

	code, body := b.as(b.member, http.MethodPost, "/api/chat/stream", map[string]any{
		"prompt":                "outside-recent",
		"durableConversationId": b.id,
		"cwd":                   ownerActiveDir,
	})
	if code != http.StatusOK {
		t.Fatalf("member send = %d %v", code, body)
	}
	rawPWD, err := os.ReadFile(filepath.Join(b.logs, "outside-recent.pwd"))
	if err != nil {
		t.Fatalf("read pwd: %v", err)
	}
	gotPWD, err := filepath.EvalSymlinks(strings.TrimSpace(string(rawPWD)))
	if err != nil {
		t.Fatal(err)
	}
	if gotPWD == ownerActiveDir {
		t.Fatalf("member run fell back to owner active CWD %q", ownerActiveDir)
	}
	if gotPWD != convCWD {
		t.Fatalf("member run CWD = %q, want %q", gotPWD, convCWD)
	}
}

func TestSharedMemberMissingOrInvalidCWDRejected(t *testing.T) {
	b := startTogether(t)
	// Case 1: conversation's CWD directory no longer exists on disk.
	goneDir := b.people.folder("gone-project")
	goneConv, err := b.rt.CreateDurableConversation(t.Context(), "Gone", goneDir)
	if err != nil {
		t.Fatal(err)
	}
	proj := b.people.project("Gone", goneDir)
	invite := fmt.Sprintf(`{"workspace":%q,"action":"putIn","party":{"kind":"person","person":%q}}`, proj.ID, b.mia)
	b.people.mustChange(http.MethodPost, "/api/things/people", invite)
	if err := os.RemoveAll(goneDir); err != nil {
		t.Fatal(err)
	}

	code, body := b.as(b.member, http.MethodPost, "/api/chat/stream", map[string]any{
		"prompt":                "missing-cwd",
		"durableConversationId": goneConv.ID,
	})
	if code != http.StatusConflict && code != http.StatusForbidden {
		t.Fatalf("expected 409/403 when shared conversation CWD is missing, got %d %v", code, body)
	}
	if b.started("missing-cwd") {
		t.Fatalf("agent ran despite missing shared conversation CWD")
	}

	// Case 2: validateSharedTurnCWD rejects empty, relative, traversal, and missing paths.
	for _, bad := range []string{"", "relative/dir", filepath.Join(t.TempDir(), "..", "escape"), filepath.Join(t.TempDir(), "nonexistent")} {
		if _, err := validateSharedTurnCWD(bad); err == nil {
			t.Errorf("validateSharedTurnCWD(%q) succeeded, want error", bad)
		}
	}
}

func TestNonOwnerAttachmentOmitsHostPathAndRevokeCancelsActiveRun(t *testing.T) {
	b := startTogether(t)
	// Member stays in another project so takeOut does not revoke their sign-in, only this project.
	other := b.people.project("Elsewhere", b.people.folder("elsewhere"))
	b.people.mustChange(http.MethodPost, "/api/things/people", fmt.Sprintf(`{"workspace":%q,"action":"putIn","party":{"kind":"person","person":%q}}`, other.ID, b.mia))

	// Upload a real PNG as member (with spoofed non-image header to also verify sniffing).
	pngPayload := "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"
	upload := "--x\r\nContent-Disposition: form-data; name=\"file\"; filename=\"../../secret/snap.png\"\r\nContent-Type: text/plain\r\n\r\n" + pngPayload + "\r\n--x--\r\n"
	rec := b.people.record(http.MethodPost, "/api/attachments", b.member, upload, "multipart/form-data; boundary=x")
	if rec.Code != http.StatusCreated {
		t.Fatalf("member upload = %d %s", rec.Code, rec.Body.String())
	}
	var att AttachmentReceipt
	if err := json.Unmarshal(rec.Body.Bytes(), &att); err != nil {
		t.Fatal(err)
	}
	if att.Path != "" || att.Mime != "image/png" {
		t.Fatalf("member receipt leaked path or failed sniff: %+v", att)
	}

	code, body := b.as(b.member, http.MethodPost, "/api/chat/stream", map[string]any{
		"prompt":                "look-at-snap",
		"durableConversationId": b.id,
		"attachments":           []map[string]any{{"id": att.ID, "name": att.Name, "mime": att.Mime}},
	})
	if code != http.StatusOK {
		t.Fatalf("member send with attachment = %d %v", code, body)
	}
	entries := b.entries()
	if len(entries) == 0 || !strings.Contains(entries[0].Text, "[Attachment: snap.png]") || strings.Contains(entries[0].Text, "attachments/") {
		t.Fatalf("saved prompt leaked host path or omitted safe display name: %+v", entries)
	}
	argsFiles, err := filepath.Glob(filepath.Join(b.logs, "*.args"))
	if err != nil || len(argsFiles) == 0 {
		t.Fatalf("expected harness args log, err=%v files=%v", err, argsFiles)
	}
	foundImageArg := false
	var allArgs []string
	for _, f := range argsFiles {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		allArgs = append(allArgs, string(raw))
		if strings.Contains(string(raw), "@") && strings.Contains(string(raw), "snap.png") {
			foundImageArg = true
			break
		}
	}
	if !foundImageArg {
		t.Fatalf("harness did not receive internal image FileArg: %v", allArgs)
	}

	// Start a held run as the member, then take them out of this project: their active run must cancel immediately.
	resp, cancel := b.open(http.MethodPost, "/api/chat/stream", b.member, `{"prompt":"held-member","durableConversationId":`+fmt.Sprintf("%q", b.id)+`}`)
	defer func() { cancel(); _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("member held stream = %d", resp.StatusCode)
	}
	b.until("member held run started", func() bool { return b.started("held-member") })
	b.people.takeOut(b.project.ID, b.mia)
	b.until("revoked member active run cancelled", func() bool { return b.live().RunID == "" })
}
