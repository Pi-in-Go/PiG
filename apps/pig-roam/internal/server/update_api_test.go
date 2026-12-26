// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/update"
)

// updating is a server of its version whose newest release and installer are the test's.
func updating(t *testing.T, newest func(context.Context) (string, error), able error, install func(context.Context, string) error, relaunch func()) (*Server, func(method, path string) (int, updateAnswer)) {
	t.Helper()
	srv, err := New(Config{CWD: t.TempDir(), HomeDir: t.TempDir(), Relaunch: relaunch})
	if err != nil {
		t.Fatal(err)
	}
	srv.updates = &updates{newest: newest, able: func() error { return able }, install: install}
	return srv, func(method, path string) (int, updateAnswer) {
		t.Helper()
		req := httptest.NewRequest(method, "http://127.0.0.1"+path, nil)
		req.RemoteAddr = "127.0.0.1:9"
		req.Header.Set("Origin", "http://127.0.0.1")
		w := httptest.NewRecorder()
		if path == "/api/update" {
			srv.handleUpdate(w, req)
		} else {
			srv.handleUpdateRestart(w, req)
		}
		var answer updateAnswer
		if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil {
			t.Fatalf("%s %s: %v in %s", method, path, err, w.Body)
		}
		return w.Code, answer
	}
}

func TestAnUpdateIsFoundPutInPlaceAndStarted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		asked, installs, relaunched := 0, 0, 0
		finish := make(chan error)
		srv, call := updating(t, func(context.Context) (string, error) { asked++; return "99.0.0", nil }, nil,
			func(_ context.Context, version string) error {
				if version != "99.0.0" {
					t.Errorf("installs %q", version)
				}
				installs++
				return <-finish
			}, func() { relaunched++ })
		defer func() { _ = srv.Shutdown(context.Background()) }()

		if code, _ := call("POST", "/api/update/restart"); code != http.StatusConflict {
			t.Errorf("a restart with nothing installed answers %d", code)
		}
		for range 3 {
			if _, now := call("GET", "/api/update"); now.Newer != "99.0.0" || now.Current != Version || now.Page == "" || now.Running {
				t.Fatalf("%+v", now)
			}
		}
		if asked != 1 {
			t.Errorf("the releases were read %d times for one page", asked)
		}

		for range 2 { // a second press while it runs
			if code, now := call("POST", "/api/update"); code != http.StatusAccepted || !now.Running {
				t.Fatalf("%d %+v", code, now)
			}
		}
		finish <- errors.New("no space left")
		synctest.Wait()
		if _, now := call("GET", "/api/update"); now.Running || now.Failed != "no space left" || now.Newer == "" || now.Installed != "" {
			t.Fatalf("after a failure: %+v", now)
		}
		call("POST", "/api/update")
		finish <- nil
		synctest.Wait()
		if _, now := call("GET", "/api/update"); now.Installed != "99.0.0" || now.Newer != "" || now.Failed != "" || !now.Restarts {
			t.Fatalf("after an update: %+v", now)
		}
		if installs != 2 {
			t.Errorf("installed %d times, want 2", installs)
		}
		if code, _ := call("POST", "/api/update"); code != http.StatusConflict {
			t.Errorf("an update to what is installed answers %d", code)
		}
		if code, _ := call("POST", "/api/update/restart"); code != http.StatusOK {
			t.Errorf("a restart answers %d", code)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if relaunched != 1 {
			t.Errorf("started again %d times", relaunched)
		}
		time.Sleep(updateEvery)
		if call("GET", "/api/update"); asked != 2 {
			t.Errorf("an old answer was not asked again: %d", asked)
		}
	})
}

func TestNoUpdateIsOfferedWithoutAnswerOrRight(t *testing.T) {
	never := func(context.Context, string) error { t.Error("installed"); return nil }
	for name, c := range map[string]struct {
		newest string
		err    error
		able   error
		offers bool
	}{
		"offline":     {err: errors.New("no connection")},
		"same":        {newest: Version},
		"older":       {newest: "0.0.1"},
		"not by self": {newest: "99.0.0", able: errors.New("move it"), offers: true},
	} {
		t.Run(name, func(t *testing.T) {
			_, call := updating(t, func(context.Context) (string, error) { return c.newest, c.err }, c.able, never, nil)
			if code, now := call("GET", "/api/update"); code != http.StatusOK || (now.Newer != "") != c.offers || (now.Refused != "") != c.offers {
				t.Errorf("%d %+v", code, now)
			}
			if code, _ := call("POST", "/api/update"); code != http.StatusConflict {
				t.Errorf("an update answers %d", code)
			}
		})
	}
}

func TestABuildFromSourceAndATrialAskNoOne(t *testing.T) {
	if newUpdates(Config{}) != nil {
		t.Error("a build from source looks for releases")
	}
	was := Build
	Build = "abc"
	defer func() { Build = was }()
	for _, name := range []string{"PI_OFFLINE", "PIG_OFFLINE", "PI_SKIP_VERSION_CHECK"} {
		t.Setenv(name, "")
	}
	if newUpdates(Config{}) == nil {
		t.Error("a release does not look for newer ones")
	}
	if newUpdates(Config{IsolatedRoot: t.TempDir()}) != nil {
		t.Error("a trial looks for releases")
	}
	t.Setenv("PIG_OFFLINE", "1")
	if newUpdates(Config{}) != nil {
		t.Error("PIG_OFFLINE has no effect")
	}
}

func TestCachedCopyRetriesAfterTransientErrorAndCachesSuccess(t *testing.T) {
	var calls int
	failNext := true
	probe := cachedCopy(func() (update.Copy, error) {
		calls++
		if failNext {
			return update.Copy{}, syscall.ENOSPC
		}
		return update.Copy{}, nil
	})

	if _, err := probe(); !errors.Is(err, syscall.ENOSPC) {
		t.Fatalf("first probe err = %v, want ENOSPC", err)
	}
	failNext = false
	if _, err := probe(); err != nil {
		t.Fatalf("second probe err = %v, want nil after transient failure", err)
	}
	if _, err := probe(); err != nil {
		t.Fatalf("third probe err = %v", err)
	}
	if calls != 2 {
		t.Fatalf("probe called %d times, want 2 (retried after error, cached after success)", calls)
	}
}
