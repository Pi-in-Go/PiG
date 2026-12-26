// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/update"
)

const (
	// updateEvery is how long an answer about the newest release holds, and updateRetry how long a failure to get one does.
	updateEvery = 6 * time.Hour
	updateRetry = time.Hour
)

// updates is what the server knows of newer versions of itself, and the one update that runs at a time.
type updates struct {
	newest  func(context.Context) (string, error)
	install func(context.Context, string) error
	// able says why this copy cannot replace itself, if it cannot.
	able func() error

	asking    sync.Mutex // one question at a time; the others wait for its answer
	mu        sync.Mutex
	known     string
	next      time.Time
	running   bool
	installed string
	failed    string
}

type updateAnswer struct {
	Current string `json:"current"`
	// Newer is the version to go to, empty when there is none.
	Newer string `json:"newer,omitempty"`
	Page  string `json:"page,omitempty"`
	// Refused says why the person has to update PiG Roam themselves.
	Refused   string `json:"refused,omitempty"`
	Running   bool   `json:"running,omitempty"`
	Installed string `json:"installed,omitempty"`
	Failed    string `json:"failed,omitempty"`
	// Restarts says whether PiG Roam can start itself again.
	Restarts bool `json:"restarts,omitempty"`
}

// newUpdates is nil where nothing is looked up: in a build from source, a trial of its own root, and where the person asked
// for no such questions.
func newUpdates(cfg Config) *updates {
	if Build == "dev" || cfg.IsolatedRoot != "" || update.Quiet() {
		return nil
	}
	update.Tidy()
	u := &updates{newest: func(ctx context.Context) (string, error) { return update.Newest(ctx, Version) }}
	here := cachedCopy(func() (update.Copy, error) { return update.This(Build) })
	u.able = func() error { _, err := here(); return err }
	u.install = func(ctx context.Context, version string) error {
		c, err := here()
		if err != nil {
			return err
		}
		return c.Install(ctx, version, io.Discard)
	}
	return u
}

// cachedCopy caches update.This(Build) once it succeeds, while retrying after transient errors such as ENOSPC.
func cachedCopy(probe func() (update.Copy, error)) func() (update.Copy, error) {
	var (
		mu   sync.Mutex
		ok   bool
		copy update.Copy
	)
	return func() (update.Copy, error) {
		mu.Lock()
		defer mu.Unlock()
		if ok {
			return copy, nil
		}
		c, err := probe()
		if err != nil {
			return update.Copy{}, err
		}
		copy = c
		ok = true
		return copy, nil
	}
}

// look asks for the newest release when the last answer is old.
func (u *updates) look(ctx context.Context) {
	u.asking.Lock()
	defer u.asking.Unlock()
	u.mu.Lock()
	fresh := time.Now().Before(u.next)
	u.mu.Unlock()
	if fresh {
		return
	}
	version, err := u.newest(ctx)
	u.mu.Lock()
	defer u.mu.Unlock()
	if err != nil { // a computer without a connection is no news to its owner
		u.next = time.Now().Add(updateRetry)
		return
	}
	u.known, u.next = version, time.Now().Add(updateEvery)
}

func (s *Server) updateAnswer() updateAnswer {
	answer := updateAnswer{Current: Version}
	u := s.updates
	if u == nil {
		return answer
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	answer.Installed, answer.Running, answer.Failed = u.installed, u.running, u.failed
	answer.Restarts = s.cfg.Relaunch != nil
	// The program that runs stays what it was when a newer one took its place.
	has := Version
	if u.installed != "" {
		has = u.installed
	}
	if u.known != "" && update.Newer(u.known, has) {
		answer.Newer, answer.Page = u.known, update.Page(u.known)
		if err := u.able(); err != nil {
			answer.Refused = err.Error()
		}
	}
	return answer
}

// handleUpdate serves /api/update: GET tells whether there is a newer PiG Roam, POST puts it in the place of this one. An
// update goes on when the page that asked for it is gone.
func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		if s.updates != nil {
			s.updates.look(r.Context())
		}
		writeJSON(w, http.StatusOK, s.updateAnswer())
	case http.MethodPost:
		if now := s.updateAnswer(); now.Newer == "" || now.Refused != "" {
			writeJSON(w, http.StatusConflict, now)
			return
		}
		s.startUpdate()
		writeJSON(w, http.StatusAccepted, s.updateAnswer())
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) startUpdate() {
	u := s.updates
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.running || !s.startRun() {
		return
	}
	version := u.known
	u.running, u.failed = true, ""
	go func() {
		defer s.bgRunsWg.Done()
		err := u.install(s.life, version)
		u.mu.Lock()
		defer u.mu.Unlock()
		u.running = false
		if err != nil {
			log.Printf("update to %s: %v", version, err)
			u.failed = err.Error()
			return
		}
		u.installed = version
	}()
}

// handleUpdateRestart serves POST /api/update/restart: the app starts again as the version that was installed.
func (s *Server) handleUpdateRestart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if now := s.updateAnswer(); now.Installed == "" || !now.Restarts {
		writeJSON(w, http.StatusConflict, now)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	time.AfterFunc(100*time.Millisecond, s.cfg.Relaunch)
}
