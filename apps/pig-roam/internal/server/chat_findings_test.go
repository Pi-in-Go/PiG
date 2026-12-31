// SPDX-License-Identifier: MIT

package server

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/fleet"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

func (c *turns) open(method, path, bearer, body string) (*http.Response, context.CancelFunc) {
	c.t.Helper()
	ctx, leave := context.WithCancel(c.t.Context())
	req, err := http.NewRequestWithContext(ctx, method, c.ts.URL+path, strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := c.ts.Client().Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(func() { leave(); _ = resp.Body.Close() })
	return resp, leave
}

func followPath(run string) string { return "/api/chat/stream?runId=" + url.QueryEscape(run) }

// Every message the server took is said and answered once, however it falls between the start and the end of a run.
func TestEveryAcceptedMessageRunsOnce(t *testing.T) {
	c := startTurns(t)
	const n, writers = 12, 3
	var wg sync.WaitGroup
	for w := range writers {
		wg.Go(func() {
			for i := range n {
				text := fmt.Sprintf("m%dx%d", w, i)
				if run := c.srv.chatStateOf(conversationKey(c.id)).RunID; run != "" {
					resp, err := c.ts.Client().Post(c.ts.URL+"/api/chat/steer", "application/json", strings.NewReader(`{"runId":"`+run+`","text":"`+text+`","mode":"steer"}`))
					if err != nil {
						t.Error(err)
						return
					}
					_ = resp.Body.Close()
					if resp.StatusCode == http.StatusOK {
						time.Sleep(time.Duration(i*7) * time.Millisecond)
						continue
					}
				}
				resp, err := c.ts.Client().Post(c.ts.URL+"/api/chat/stream", "application/json", strings.NewReader(`{"harness":"pig","prompt":"`+text+`","durableConversationId":"`+c.id+`"}`))
				if err != nil {
					t.Error(err)
					return
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
			}
		})
	}
	wg.Wait()
	// They run one after another, so how long all of them take is the computer's. That the next one comes is not.
	over := func() bool { live := c.live(); return live.RunID == "" && len(live.Queued) == 0 }
	for said := range 2 * n * writers {
		c.until(fmt.Sprintf("message or answer %d", said+1), func() bool { return len(c.entries()) > said || over() })
	}
	c.until("end", over)
	seen := map[string]int{}
	for _, e := range c.entries() {
		seen[e.Role+" "+e.Text]++
	}
	for w := range writers {
		for i := range n {
			text := fmt.Sprintf("m%dx%d", w, i)
			if seen["user "+text] != 1 || seen["assistant re "+text] != 1 {
				t.Errorf("%s: said %d times, answered %d times", text, seen["user "+text], seen["assistant re "+text])
			}
		}
	}
}

// A run in a session file ends when nobody follows it, not when one of its pages leaves.
func TestAnotherPageLeavingDoesNotEndASessionFilesRun(t *testing.T) {
	c := startTurns(t)
	path := filepath.Join(c.logs, "own")
	start := func(prompt string) (*http.Response, context.CancelFunc, string) {
		resp, leave := c.open(http.MethodPost, "/api/chat/stream", "", `{"harness":"pig","prompt":"`+prompt+`","sessionPath":"`+path+`"}`)
		c.until("run", func() bool { return c.started(prompt) })
		return resp, leave, resp.Header.Get("X-Pig-Roam-Run-ID")
	}
	resp, _, run := start("held one")
	_, leave := c.open(http.MethodGet, followPath(run), "", "")
	leave()
	time.Sleep(200 * time.Millisecond)
	c.release("held one")
	raw, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(raw), "re held one") || strings.Contains(string(raw), "cancelled") {
		t.Fatalf("%s", raw)
	}
	_, leave, _ = start("held two")
	leave()
	c.until("end of a run nobody follows", func() bool { return c.srv.chatStateOf(sessionKey(path)).RunID == "" })
}

// atAnswer does something in the moment a stream starts to answer.
type atAnswer struct {
	http.ResponseWriter
	do func()
}

func (w atAnswer) WriteHeader(code int) {
	w.ResponseWriter.WriteHeader(code)
	w.do()
}

func (w atAnswer) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// The page a run answers counts from before it is answered: another page may leave right then.
func TestAPageLeavingAsAnotherIsAnsweredDoesNotEndTheRun(t *testing.T) {
	c := startTurns(t)
	first, _ := c.open(http.MethodPost, "/api/chat/stream", "", `{"harness":"pig","prompt":"held","sessionPath":"`+filepath.Join(c.logs, "own")+`"}`)
	c.until("run", func() bool { return c.started("held") })
	id := first.Header.Get("X-Pig-Roam-Run-ID")
	ch := c.srv.chats()
	_, run := ch.findRun(id)
	ch.mu.Unlock()
	var leaver *logReader
	c.until("the first page to follow", func() bool {
		run.log.mu.Lock()
		defer run.log.mu.Unlock()
		for leaver = range run.log.readers {
		}
		return leaver != nil
	})
	page := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, followPath(id), nil)
	req.RemoteAddr = "127.0.0.1:1"
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		c.srv.streamRun(atAnswer{page, func() {
			_ = first.Body.Close()
			c.until("the first page to leave", func() bool {
				run.log.mu.Lock()
				defer run.log.mu.Unlock()
				_, there := run.log.readers[leaver]
				return !there && (len(run.log.readers) > 0 || run.ctx.Err() != nil)
			})
			c.release("held")
		}}, req, run)
	}()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("still open")
	}
	if got := page.Body.String(); !strings.Contains(got, "re held") || strings.Contains(got, "cancelled") {
		t.Fatal(got)
	}
}

// An interrupt without words is a Stop: what waits behind the run does not start.
func TestAnInterruptStopsWhatWaits(t *testing.T) {
	c := startTurns(t)
	run, stream := c.hold("held")
	c.steer(run, "two", http.StatusOK)
	c.call(http.MethodPost, "/api/chat/steer", map[string]any{"runId": run, "text": "", "mode": "interrupt"}, http.StatusOK, nil)
	<-stream
	c.until("end", func() bool { return c.live().RunID == "" })
	if c.started("two") || c.live().Returned != 1 {
		t.Fatalf("%v, %+v", c.said(), c.live())
	}
	c.call(http.MethodPost, "/api/chat/steer", map[string]any{"runId": run, "text": "", "mode": "interrupt"}, http.StatusNotFound, nil)
}

// A page that reads as fast as the run writes is never cut off, however large its events are.
func TestAPageThatKeepsUpIsNotCutOff(t *testing.T) {
	l := newRunLog()
	reader := &logReader{cut: func() { t.Fatal("cut off") }}
	l.readers[reader] = struct{}{}
	picture := []any{map[string]any{"type": "image", "data": strings.Repeat("A", 1400<<10)}}
	for i := range 40 {
		l.add(harness.StreamEvent{Type: "tool_end", ToolID: fmt.Sprint(i), OutputParts: picture})
		if events, _ := l.next(reader); len(events) != 1 || !strings.Contains(string(events[0].payload), fmt.Sprintf(`"toolId":"%d"`, i)) {
			t.Fatalf("event %d: read %d", i, len(events))
		}
	}
	if l.size > 2*maxRunLog {
		t.Fatalf("%d bytes kept", l.size)
	}
}

// A session file's agent finishes also when its page falls behind and is cut off: the page opens the run again.
func TestAPageThatFallsBehindDoesNotEndItsRun(t *testing.T) {
	c := startTurns(t)
	script := `#!/bin/sh
x=$(head -c 1400000 /dev/zero | tr '\0' A)
for i in 1 2 3 4 5 6 7 8 9 10 11 12; do
printf '{"type":"tool_execution_start","toolCallId":"c%s","toolName":"read","args":{}}\n' $i
printf '{"type":"tool_execution_end","toolCallId":"c%s","toolName":"read","result":{"content":[{"type":"image","data":"%s"}]}}\n' $i "$x"
done
while [ ! -e ` + c.logs + `/go ]; do sleep 0.05; done
printf '{"type":"text_delta","delta":"ALLDONE"}\n{"type":"message_end","message":{"role":"assistant","stopReason":"stop"}}\n'
`
	if err := os.WriteFile(filepath.Join(c.srv.cfg.BinDirs[0], "pig"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(c.logs, "own")
	first, _ := c.open(http.MethodPost, "/api/chat/stream", "", `{"harness":"pig","prompt":"img","sessionPath":"`+path+`"}`)
	run := first.Header.Get("X-Pig-Roam-Run-ID")
	followers := func() int {
		ch := c.srv.chats()
		_, r := ch.findRun(run)
		ch.mu.Unlock()
		if r == nil {
			t.Fatal("the run ended with the page that fell behind")
		}
		r.log.mu.Lock()
		defer r.log.mu.Unlock()
		return len(r.log.readers)
	}
	c.until("page to be cut off", func() bool { return followers() == 0 })
	time.Sleep(200 * time.Millisecond)
	again, _ := c.open(http.MethodGet, followPath(run), "", "")
	if again.StatusCode != http.StatusOK {
		t.Fatal(again.StatusCode)
	}
	if err := os.WriteFile(filepath.Join(c.logs, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if raw, err := io.ReadAll(again.Body); err != nil || !strings.Contains(string(raw), "ALLDONE") {
		t.Fatalf("%v, %d bytes", err, len(raw))
	}
}

// Who follows a run stops getting it when their sign-in ends, though the run is another's and goes on.
func TestAFollowerThatSignsOutGetsNoMore(t *testing.T) {
	c := startTurns(t, func(o *runtime.Options) { o.DisableChord = false })
	if err := c.rt.SetListening(c.ts.Listener.Addr().(*net.TCPAddr), c.ts.URL); err != nil {
		t.Fatal(err)
	}
	link, err := c.rt.NewOwnerLink()
	if err != nil {
		t.Fatal(err)
	}
	_, secret, _ := strings.Cut(link, "#")
	_, body := call(t, c.ts, http.MethodPost, "/_p4/sign-in/owner/", "", `{"token":"`+secret+`"}`)
	bearer, _ := body["token"].(string)
	run, stream := c.hold("held")
	follower, _ := c.open(http.MethodGet, followPath(run), bearer, "")
	if code, _ := call(t, c.ts, http.MethodPost, "/_p4/sign-out", bearer, `{}`); code != http.StatusOK && code != http.StatusNoContent {
		t.Fatal("sign out:", code)
	}
	closed := make(chan string, 1)
	go func() { raw, _ := io.ReadAll(follower.Body); closed <- string(raw) }()
	select {
	case raw := <-closed:
		if strings.Contains(raw, "re held") {
			t.Fatal(raw)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("still open")
	}
	c.release("held")
	if raw := <-stream; !strings.Contains(raw, "re held") {
		t.Fatalf("the run ended with its follower: %s", raw)
	}
}

// signOutAsItAnswers ends a sign-in in the moment a stream starts to answer.
type signOutAsItAnswers struct {
	*httptest.ResponseRecorder
	signOut func()
}

func (w signOutAsItAnswers) WriteHeader(code int) {
	w.ResponseRecorder.WriteHeader(code)
	w.signOut()
}

func TestAFollowerThatSignsOutAsItsStreamStartsGetsNoMore(t *testing.T) {
	c := startTurns(t, func(o *runtime.Options) { o.DisableChord = false })
	if err := c.rt.SetListening(c.ts.Listener.Addr().(*net.TCPAddr), c.ts.URL); err != nil {
		t.Fatal(err)
	}
	link, err := c.rt.NewOwnerLink()
	if err != nil {
		t.Fatal(err)
	}
	_, secret, _ := strings.Cut(link, "#")
	_, body := call(t, c.ts, http.MethodPost, "/_p4/sign-in/owner/", "", `{"token":"`+secret+`"}`)
	bearer, _ := body["token"].(string)
	id, stream := c.hold("held")
	ch := c.srv.chats()
	_, run := ch.findRun(id)
	ch.mu.Unlock()
	req := httptest.NewRequest(http.MethodGet, followPath(id), nil)
	req.RemoteAddr = "127.0.0.1:1"
	req.Header.Set("Authorization", "Bearer "+bearer)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		c.srv.streamRun(signOutAsItAnswers{httptest.NewRecorder(), func() {
			call(t, c.ts, http.MethodPost, "/_p4/sign-out", bearer, `{}`)
		}}, req, run)
	}()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("still open")
	}
	c.release("held")
	<-stream
}

// What waited behind a stopped run goes to the page that stopped it. Another page that shows the chat is not offered it.
func TestStopGivesWhatWaitedToWhoStopped(t *testing.T) {
	c := startTurns(t)
	run, stream := c.hold("held")
	watcher, _ := c.open(http.MethodGet, followPath(run), "", "")
	c.steer(run, "important", http.StatusOK)
	var answer struct{ Taken []queuedMessage }
	c.call(http.MethodPost, "/api/chat/stop", map[string]any{"runId": run, "take": true}, http.StatusOK, &answer)
	if len(answer.Taken) != 1 || answer.Taken[0].Text != "important" {
		t.Fatalf("%+v", answer)
	}
	lines := bufio.NewScanner(watcher.Body)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		if strings.Contains(lines.Text(), `"returned":1`) {
			t.Fatal(lines.Text())
		}
	}
	<-stream
	if live := c.live(); live.Returned != 0 || len(live.Queued) != 0 {
		t.Fatalf("%+v", live)
	}
}

// An agent that never answers with its models does not keep a new session from being made.
func TestANewSessionDoesNotWaitForAnAgentThatHangs(t *testing.T) {
	c := startTurns(t)
	if err := os.WriteFile(filepath.Join(c.srv.cfg.BinDirs[0], "pig"), []byte("#!/bin/sh\nsleep 20\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	fleet.ResetModelCache()
	began := time.Now()
	c.call(http.MethodPost, "/api/durable/conversations", map[string]any{"title": "t"}, http.StatusCreated, nil)
	if took := time.Since(began); took > 8*time.Second {
		t.Fatal(took)
	}
}
