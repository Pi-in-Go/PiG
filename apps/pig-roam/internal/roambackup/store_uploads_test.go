package roambackup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/backup"
	chordsync "github.com/Pi-in-Go/PiG/chord/sync"
)

type testWatchValue[T any] struct {
	mu       sync.Mutex
	val      T
	nextID   int
	watchers map[int]func()
}

func newTestWatchValue[T any](initial T) *testWatchValue[T] {
	return &testWatchValue[T]{val: initial, watchers: make(map[int]func())}
}

func (w *testWatchValue[T]) Get() T {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.val
}

func (w *testWatchValue[T]) Set(v T) {
	w.mu.Lock()
	w.val = v
	cbs := make([]func(), 0, len(w.watchers))
	for _, cb := range w.watchers {
		cbs = append(cbs, cb)
	}
	w.mu.Unlock()
	for _, cb := range cbs {
		cb()
	}
}

func (w *testWatchValue[T]) Watch(_ context.Context, onChange func()) (func() error, error) {
	w.mu.Lock()
	id := w.nextID
	w.nextID++
	w.watchers[id] = onChange
	w.mu.Unlock()
	return func() error {
		w.mu.Lock()
		delete(w.watchers, id)
		w.mu.Unlock()
		return nil
	}, nil
}

type fakeStoreUploader struct {
	bookmarks string
	report    func(BackupStatus)
	committed atomic.Int64
	stopped   atomic.Bool
	closed    atomic.Bool
	closing   func()
}

func (f *fakeStoreUploader) Committed(bool) { f.committed.Add(1) }
func (f *fakeStoreUploader) Stop(context.Context) error {
	f.stopped.Store(true)
	return nil
}
func (f *fakeStoreUploader) Close(context.Context) error {
	if f.closing != nil {
		f.closing()
	}
	f.closed.Store(true)
	return nil
}

type recordedReport struct {
	status BackupStatus
	target BackupTargetID
}

type slowWriteFS struct {
	chordsync.SyncFileSystem
	onWrite func(ctx context.Context, path string, content []byte) error
}

func (s *slowWriteFS) WriteFile(ctx context.Context, path string, content []byte) error {
	if s.onWrite != nil {
		return s.onWrite(ctx, path, content)
	}
	return s.SyncFileSystem.WriteFile(ctx, path, content)
}

type storeUploadsWorld struct {
	t       *testing.T
	dir     string
	opened  *testStoreWithWriter
	on      *testWatchValue[bool]
	target  *testWatchValue[BackupTargetID]
	nudges  *testWatchValue[int]
	mu      sync.Mutex
	made    []*fakeStoreUploader
	reports []recordedReport
	end     func()
}

func runStoreUploadsTest(
	t *testing.T,
	wrapFS func(chordsync.SyncFileSystem) chordsync.SyncFileSystem,
	body func(*storeUploadsWorld),
) {
	t.Helper()
	dir := t.TempDir()
	opened := openStoreWithWriter(t)
	var files chordsync.SyncFileSystem = backup.LocalSyncFS{}
	if wrapFS != nil {
		files = wrapFS(files)
	}
	on := newTestWatchValue(false)
	target := newTestWatchValue(BackupTargetID(""))
	nudges := newTestWatchValue(0)
	w := &storeUploadsWorld{
		t:      t,
		dir:    dir,
		opened: opened,
		on:     on,
		target: target,
		nudges: nudges,
	}
	su := NewStoreUploads(StoreUploadsOptions{
		Store:  opened.store,
		Dir:    dir,
		Files:  files,
		On:     on.Get,
		Target: target.Get,
		Uploader: func(bookmarks string, report func(BackupStatus)) StoreUploader {
			f := &fakeStoreUploader{bookmarks: bookmarks, report: report}
			w.mu.Lock()
			w.made = append(w.made, f)
			w.mu.Unlock()
			return f
		},
		Report: func(status BackupStatus, tgt BackupTargetID) {
			w.mu.Lock()
			w.reports = append(w.reports, recordedReport{status: status, target: tgt})
			w.mu.Unlock()
		},
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- su.Run(ctx, on, target, nudges)
	}()
	var endOnce sync.Once
	w.end = func() {
		endOnce.Do(func() {
			cancel()
			<-done
		})
	}
	defer func() {
		w.end()
		opened.close()
	}()
	body(w)
}

func (w *storeUploadsWorld) madeCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.made)
}

func (w *storeUploadsWorld) madeAt(i int) *fakeStoreUploader {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.made[i]
}

func (w *storeUploadsWorld) hasPaused(reason string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, r := range w.reports {
		if r.status.State.Kind == "paused" && r.status.State.Reason == reason && r.target == "" {
			return true
		}
	}
	return false
}

func (w *storeUploadsWorld) lastReport() (recordedReport, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.reports) == 0 {
		return recordedReport{}, false
	}
	return w.reports[len(w.reports)-1], true
}

// Mirrors apps/p4/plugins/backup/test/store-uploads.test.ts.
func TestStoreUploads(t *testing.T) {
	const (
		t1 BackupTargetID = "t1"
		t2 BackupTargetID = "t2"
	)

	t.Run("makes an uploader for chosen target once backed up and anew for another", func(t *testing.T) {
		runStoreUploadsTest(t, nil, func(w *storeUploadsWorld) {
			w.on.Set(true)
			eventually(t, 2*time.Second, func() bool { return w.hasPaused("no_target") }, "paused no_target")
			if w.madeCount() != 0 {
				t.Fatalf("made = %d, want 0", w.madeCount())
			}
			w.target.Set(t1)
			eventually(t, 2*time.Second, func() bool { return w.madeCount() == 1 }, "first uploader")
			if got, want := w.madeAt(0).bookmarks, filepath.Join(w.dir, "backup", "t1"); got != want {
				t.Fatalf("bookmarks = %q, want %q", got, want)
			}
			// Same target followed again (settings edited): keeps same uploader; next one made is t2's.
			w.nudges.Set(1)
			w.target.Set(t2)
			eventually(t, 2*time.Second, func() bool { return w.madeCount() == 2 }, "second uploader")
			if !w.madeAt(0).stopped.Load() {
				t.Fatal("expected first uploader to be stopped")
			}
			if got, want := w.madeAt(1).bookmarks, filepath.Join(w.dir, "backup", "t2"); got != want {
				t.Fatalf("second bookmarks = %q, want %q", got, want)
			}
			w.madeAt(1).report(BackupStatus{State: BackupStatusState{Kind: "synced"}, ReportedAt: 1})
			last, ok := w.lastReport()
			if !ok || last.status.State.Kind != "synced" || last.target != t2 {
				t.Fatalf("last report = %+v, want synced for t2", last)
			}
		})
	})

	t.Run("pauses with off when turned off after uploads ran; reports none when never backed up", func(t *testing.T) {
		runStoreUploadsTest(t, nil, func(w *storeUploadsWorld) {
			w.target.Set(t1)
			w.on.Set(false)
			time.Sleep(30 * time.Millisecond)
			w.mu.Lock()
			initialReports := len(w.reports)
			w.mu.Unlock()
			if initialReports != 0 {
				t.Fatalf("expected 0 reports before backup turned on, got %d", initialReports)
			}
			w.on.Set(true)
			eventually(t, 2*time.Second, func() bool { return w.madeCount() == 1 }, "uploader created")
			w.on.Set(false)
			eventually(t, 2*time.Second, func() bool { return w.hasPaused("off") }, "paused off")
			if !w.madeAt(0).stopped.Load() {
				t.Fatal("expected uploader stopped on backup off")
			}
		})
	})

	t.Run("feeds each commit to the uploader and closes it when run ends", func(t *testing.T) {
		runStoreUploadsTest(t, nil, func(w *storeUploadsWorld) {
			w.target.Set(t1)
			w.on.Set(true)
			eventually(t, 2*time.Second, func() bool { return w.madeCount() == 1 }, "uploader created")
			w.opened.add(t, 1)
			w.opened.add(t, 2)
			eventually(t, 2*time.Second, func() bool { return w.madeAt(0).committed.Load() >= 1 }, "commit notified")
			w.end()
			if !w.madeAt(0).closed.Load() {
				t.Fatal("expected uploader closed on Run exit")
			}
		})
	})

	t.Run("pauses store when uploader stops and resumes with a new one", func(t *testing.T) {
		runStoreUploadsTest(t, nil, func(w *storeUploadsWorld) {
			pausedFile := filepath.Join(w.dir, "backup", "paused.json")
			w.target.Set(t1)
			w.on.Set(true)
			eventually(t, 2*time.Second, func() bool { return w.madeCount() == 1 }, "uploader created")
			w.madeAt(0).report(BackupStatus{
				State:      BackupStatusState{Kind: "stopped", Reason: "refused", Error: "no"},
				ReportedAt: 1,
			})
			eventually(t, 2*time.Second, func() bool {
				_, err := os.Stat(pausedFile)
				return err == nil
			}, "paused.json written")
			w.target.Set(t2)
			eventually(t, 2*time.Second, func() bool {
				_, err := os.Stat(pausedFile)
				return os.IsNotExist(err)
			}, "paused.json removed")
		})
	})

	t.Run("follows one change at a time: a slow pause write lands before the resume after it", func(t *testing.T) {
		entered := make(chan struct{})
		gate := make(chan struct{})
		written := make(chan struct{})
		var enterOnce, writeOnce sync.Once
		wrap := func(fs chordsync.SyncFileSystem) chordsync.SyncFileSystem {
			return &slowWriteFS{
				SyncFileSystem: fs,
				onWrite: func(ctx context.Context, path string, content []byte) error {
					enterOnce.Do(func() { close(entered) })
					<-gate
					err := fs.WriteFile(ctx, path, content)
					writeOnce.Do(func() { close(written) })
					return err
				},
			}
		}
		runStoreUploadsTest(t, wrap, func(w *storeUploadsWorld) {
			<-entered
			w.target.Set(t1)
			w.on.Set(true)
			close(gate)
			<-written
			eventually(t, 2*time.Second, func() bool { return w.madeCount() == 1 }, "uploader created")
			if _, err := os.Stat(filepath.Join(w.dir, "backup", "paused.json")); !os.IsNotExist(err) {
				t.Fatalf("expected paused.json removed after resume, stat err = %v", err)
			}
		})
	})

	t.Run("joins a pause queued by the final flush before Run returns", func(t *testing.T) {
		written := make(chan struct{})
		gate := make(chan struct{})
		var armed atomic.Bool
		var saved atomic.Bool
		var once sync.Once
		wrap := func(fs chordsync.SyncFileSystem) chordsync.SyncFileSystem {
			return &slowWriteFS{
				SyncFileSystem: fs,
				onWrite: func(ctx context.Context, path string, content []byte) error {
					if !armed.Load() || !strings.HasSuffix(path, "paused.json") {
						return fs.WriteFile(ctx, path, content)
					}
					once.Do(func() { close(written) })
					<-gate
					err := fs.WriteFile(ctx, path, content)
					saved.Store(true)
					return err
				},
			}
		}
		runStoreUploadsTest(t, wrap, func(w *storeUploadsWorld) {
			w.target.Set(t1)
			w.on.Set(true)
			eventually(t, 2*time.Second, func() bool { return w.madeCount() == 1 }, "uploader created")
			up := w.madeAt(0)
			up.closing = func() {
				up.report(BackupStatus{
					State:      BackupStatusState{Kind: "stopped", Reason: "invalid_target", Error: "x"},
					ReportedAt: 1,
				})
			}
			armed.Store(true)
			endedSaved := make(chan bool, 1)
			go func() {
				w.end()
				endedSaved <- saved.Load()
			}()
			<-written
			close(gate)
			if got := <-endedSaved; !got {
				t.Fatal("Run returned before pause queued by final flush was written")
			}
		})
	})
}
