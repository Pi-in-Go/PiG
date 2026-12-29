package roamcore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

func TestBaseCodeChanges(t *testing.T) {
	ctx := context.Background()

	t.Run("same_for_comment_whitespace_type_edit_and_changed_for_code_edit", func(t *testing.T) {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "code.ts")
		initial := "// Doubles.\nexport function double(value: number): number {\n\treturn value * 2;\n}\n"
		if err := os.WriteFile(file, []byte(initial), 0o644); err != nil {
			t.Fatal(err)
		}
		code := NewBaseCodeChanges()
		if err := code.Record(ctx, map[string]string{file: BytesHash([]byte(initial))}, nil); err != nil {
			t.Fatal(err)
		}
		commentTypeEdit := "/** Twice. */\nexport function double(value: unknown): number {\n\treturn value  *  2;\n}\n"
		if err := os.WriteFile(file, []byte(commentTypeEdit), 0o644); err != nil {
			t.Fatal(err)
		}
		changed, err := code.Changed(ctx, []string{file})
		if err != nil || len(changed) != 0 {
			t.Fatalf("expected no code change, got (%v, %v)", changed, err)
		}

		codeEdit := "export const double = (value: number) => value * 3;\n"
		if err := os.WriteFile(file, []byte(codeEdit), 0o644); err != nil {
			t.Fatal(err)
		}
		changed, err = code.Changed(ctx, []string{file})
		if err != nil || !slices.Equal(changed, []string{file}) {
			t.Fatalf("expected code change [%s], got (%v, %v)", file, changed, err)
		}
	})

	t.Run("import_to_type_import_is_a_code_change", func(t *testing.T) {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "mod.ts")
		initial := "import { helper } from \"./helper.ts\";\nexport const x = 1;\n"
		if err := os.WriteFile(file, []byte(initial), 0o644); err != nil {
			t.Fatal(err)
		}
		code := NewBaseCodeChanges()
		if err := code.Record(ctx, map[string]string{file: BytesHash([]byte(initial))}, nil); err != nil {
			t.Fatal(err)
		}
		typeOnly := strings.Replace(initial, "import {", "import type {", 1)
		if err := os.WriteFile(file, []byte(typeOnly), 0o644); err != nil {
			t.Fatal(err)
		}
		changed, err := code.Changed(ctx, []string{file})
		if err != nil || !slices.Equal(changed, []string{file}) {
			t.Fatalf("expected import -> import type to count as changed, got (%v, %v)", changed, err)
		}
	})

	t.Run("large_ts_json_css_and_fallbacks", func(t *testing.T) {
		var sb strings.Builder
		for i := 0; i < 2000; i++ {
			fmt.Fprintf(&sb, "export const v%d: number = %d;\n", i, i)
		}
		h, err := CodeOf(ctx, "big.ts", []byte(sb.String()))
		if err != nil || !strings.HasPrefix(h, "code:") {
			t.Fatalf("expected code: hash, got (%q, %v)", h, err)
		}
		hSyn, _ := CodeOf(ctx, "broken.ts", []byte("export const a = ;"))
		if !strings.HasPrefix(hSyn, "bytes:") {
			t.Fatalf("syntax error must fall back to bytes:, got %q", hSyn)
		}
		hBin, _ := CodeOf(ctx, "icon.png", []byte("PNG"))
		if !strings.HasPrefix(hBin, "bytes:") {
			t.Fatalf("unknown extension must fall back to bytes:, got %q", hBin)
		}
		j1, _ := CodeOf(ctx, "a.json", []byte("{\n  \"a\": 1\n}"))
		j2, _ := CodeOf(ctx, "a.json", []byte(`{"a":1}`))
		if !strings.HasPrefix(j1, "code:") || j1 != j2 {
			t.Fatalf("json whitespace must match: %q vs %q", j1, j2)
		}
		c1, _ := CodeOf(ctx, "a.css", []byte("/* comment */\nbody {  color: red; }\n"))
		c2, _ := CodeOf(ctx, "a.css", []byte("body { color: red; }"))
		if !strings.HasPrefix(c1, "code:") || c1 != c2 {
			t.Fatalf("css comment/whitespace must match: %q vs %q", c1, c2)
		}
	})

	t.Run("counts_file_changed_while_record_still_hashing", func(t *testing.T) {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "code.ts")
		data := []byte("export const a = 1;\n")
		if err := os.WriteFile(file, data, 0o644); err != nil {
			t.Fatal(err)
		}
		entered := make(chan struct{})
		release := make(chan struct{})
		var first sync.Once
		code := NewBaseCodeChanges(BaseCodeChangesOptions{
			CodeOf: func(ctx context.Context, path string, b []byte) (string, error) {
				first.Do(func() { close(entered) })
				<-release
				return CodeOf(ctx, path, b)
			},
		})
		var told atomic.Int32
		done := make(chan error, 1)
		go func() {
			done <- code.Record(ctx, map[string]string{file: BytesHash(data)}, func() { told.Add(1) })
		}()
		select {
		case <-entered:
		case err := <-done:
			t.Fatalf("record returned before hashing: %v", err)
		}
		// Comparison answers immediately with file while record is in flight.
		changed, err := code.Changed(ctx, []string{file})
		close(release)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if err != nil || !slices.Equal(changed, []string{file}) {
			t.Fatalf("expected file changed while hashing, got (%v, %v)", changed, err)
		}
		if told.Load() != 1 {
			t.Fatalf("expected onRecorded called once, got %d", told.Load())
		}
		changed, err = code.Changed(ctx, []string{file})
		if err != nil || len(changed) != 0 {
			t.Fatalf("expected unchanged after record finishes, got (%v, %v)", changed, err)
		}
	})

	t.Run("counts_file_changed_for_later_symlinked_record_with_other_bytes", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlink test skipped on windows")
		}
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		realDir := filepath.Join(dir, "real")
		linkDir := filepath.Join(dir, "link")
		if err := os.MkdirAll(realDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(realDir, linkDir); err != nil {
			t.Fatal(err)
		}
		realFile := filepath.Join(realDir, "code.ts")
		firstFile := filepath.Join(realDir, "first.ts")
		if err := os.WriteFile(realFile, []byte("export const a = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(firstFile, []byte("export const b = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		var hold atomic.Bool
		entered := make(chan struct{}, 2)
		release := make(chan struct{})
		code := NewBaseCodeChanges(BaseCodeChangesOptions{
			CodeOf: func(ctx context.Context, path string, b []byte) (string, error) {
				if hold.Load() {
					entered <- struct{}{}
					<-release
				}
				return CodeOf(ctx, path, b)
			},
		})
		hashOf := func(p string) string {
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			return BytesHash(b)
		}
		if err := code.Record(ctx, map[string]string{realFile: hashOf(realFile)}, nil); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(realFile, []byte("// Only a comment.\nexport const a = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if changed, _ := code.Changed(ctx, []string{realFile}); len(changed) != 0 {
			t.Fatalf("comment-only edit must not change: %v", changed)
		}

		hold.Store(true)
		done := make(chan struct{})
		go func() {
			_ = code.Record(ctx, map[string]string{
				filepath.Join(linkDir, "first.ts"): hashOf(firstFile),
				filepath.Join(linkDir, "code.ts"):  BytesHash([]byte("export const a = 2;\n")),
			}, nil)
			close(done)
		}()
		<-entered
		if changed, _ := code.Changed(ctx, []string{realFile}); !slices.Equal(changed, []string{realFile}) {
			t.Fatalf("expected changed while later symlinked record hashes, got %v", changed)
		}
		close(release)
		<-done
		if changed, _ := code.Changed(ctx, []string{realFile}); !slices.Equal(changed, []string{realFile}) {
			t.Fatalf("later base read different bytes so file must stay changed, got %v", changed)
		}
	})
}

// fakeBaseWatcher mimics Chord's Plugins.watchBase + changedBase for BaseRecords tests.
type fakeBaseWatcher struct {
	mu      sync.Mutex
	watched map[string]map[string]struct{} // file -> set of recorded hashes
	calls   int
	onWatch func(inputs map[string]string) error
}

func newFakeBaseWatcher() *fakeBaseWatcher {
	return &fakeBaseWatcher{watched: make(map[string]map[string]struct{})}
}

func (f *fakeBaseWatcher) WatchBase(_ context.Context, inputs map[string]string) error {
	f.mu.Lock()
	f.calls++
	hook := f.onWatch
	f.mu.Unlock()
	if hook != nil {
		if err := hook(inputs); err != nil {
			return err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for p, h := range inputs {
		real, err := filepath.EvalSymlinks(p)
		if err != nil {
			real = p
		}
		if f.watched[real] == nil {
			f.watched[real] = make(map[string]struct{})
		}
		f.watched[real][h] = struct{}{}
	}
	return nil
}

func (f *fakeBaseWatcher) recordedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeBaseWatcher) changedBase() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var changed []string
	for p, hashes := range f.watched {
		data, err := os.ReadFile(p)
		if err != nil {
			changed = append(changed, p)
			continue
		}
		cur := BytesHash(data)
		diff := false
		for h := range hashes {
			if h != cur {
				diff = true
				break
			}
		}
		if diff {
			changed = append(changed, p)
		}
	}
	sort.Strings(changed)
	return changed
}

// manualDeadlineController lets tests fire deadlines deterministically.
type manualDeadlineController struct {
	mu    sync.Mutex
	armed []manualDeadline
}

type manualDeadline struct {
	d      time.Duration
	cancel context.CancelCauseFunc
}

func (m *manualDeadlineController) factory(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	m.mu.Lock()
	m.armed = append(m.armed, manualDeadline{d: d, cancel: cancel})
	m.mu.Unlock()
	return ctx, func() { cancel(nil) }
}

func (m *manualDeadlineController) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.armed)
}

func (m *manualDeadlineController) passAll() {
	m.mu.Lock()
	list := slices.Clone(m.armed)
	m.mu.Unlock()
	for _, item := range list {
		item.cancel(context.DeadlineExceeded)
	}
}

func (m *manualDeadlineController) passAt(i int) {
	m.mu.Lock()
	item := m.armed[i]
	m.mu.Unlock()
	item.cancel(context.DeadlineExceeded)
}

func makeSyntheticBasesDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"server", "worker", "page"} {
		sub := filepath.Join(dir, name)
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sub, "entry.ts"), []byte("import { part } from \"./part.ts\";\nexport const value = part;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sub, "part.ts"), []byte("export const part = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(15 * time.Millisecond)
	return dir
}

func TestBaseRecords(t *testing.T) {
	ctx := context.Background()

	newRecords := func(dir string, watcher BaseWatcher, own context.Context, mod func(*BaseRecordsOptions)) (*BaseRecords, *[]base.ServerBase, *atomic.Int32) {
		var repMu sync.Mutex
		var reported []base.ServerBase
		var builds atomic.Int32
		opts := BaseRecordsOptions{
			Plugins:   watcher,
			PageEntry: filepath.Join(dir, "page", "entry.ts"),
			PageBuild: func(buildCtx context.Context) SurfaceBuilt {
				builds.Add(1)
				inputs, err := ScanNodeBaseInputs(buildCtx, filepath.Join(dir, "page", "entry.ts"), nil)
				if err != nil {
					return SurfaceBuilt{Kind: "failed", Error: err}
				}
				return SurfaceBuilt{Kind: "built", Base: "hash", Inputs: inputs}
			},
			Bootstrap: filepath.Join(dir, "server", "entry.ts"),
			Worker:    WorkerLaunchSpec{Entry: filepath.Join(dir, "worker", "entry.ts")},
			LoadedAt:  base.EpochNow(),
			Report: func(sb base.ServerBase, _ error) {
				repMu.Lock()
				reported = append(reported, sb)
				repMu.Unlock()
			},
		}
		if mod != nil {
			mod(&opts)
		}
		return NewBaseRecords(opts, own), &reported, &builds
	}

	t.Run("records_nothing_before_first_apply_then_all_three", func(t *testing.T) {
		dir := makeSyntheticBasesDir(t)
		watcher := newFakeBaseWatcher()
		own, cancel := context.WithCancel(ctx)
		defer cancel()
		rec, _, builds := newRecords(dir, watcher, own, nil)
		time.Sleep(20 * time.Millisecond)
		if builds.Load() != 0 {
			t.Fatalf("nothing should build before first apply")
		}
		comp, err := rec.Compared(ctx)
		if err != nil || comp.Kind != "compared" {
			t.Fatalf("Compared = (%+v, %v)", comp, err)
		}
		if len(watcher.changedBase()) != 0 {
			t.Fatalf("expected no changes initially: %v", watcher.changedBase())
		}
		for _, name := range []string{"server", "worker", "page"} {
			if err := os.WriteFile(filepath.Join(dir, name, "part.ts"), []byte("export const part = 2;\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want := []string{
			filepath.Join(dir, "page", "part.ts"),
			filepath.Join(dir, "server", "part.ts"),
			filepath.Join(dir, "worker", "part.ts"),
		}
		sort.Strings(want)
		if got := watcher.changedBase(); !slices.Equal(got, want) {
			t.Fatalf("changedBase = %v, want %v", got, want)
		}
	})

	t.Run("counts_file_edited_after_loadedAt_before_scan", func(t *testing.T) {
		dir := makeSyntheticBasesDir(t)
		loadedAt := base.EpochNow()
		time.Sleep(20 * time.Millisecond)
		workerPart := filepath.Join(dir, "worker", "part.ts")
		if err := os.WriteFile(workerPart, []byte("export const part = 2;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		watcher := newFakeBaseWatcher()
		own, cancel := context.WithCancel(ctx)
		defer cancel()
		rec, _, _ := newRecords(dir, watcher, own, func(o *BaseRecordsOptions) {
			o.LoadedAt = loadedAt
		})
		comp, err := rec.Compared(ctx)
		if err != nil || comp.Kind != "compared" {
			t.Fatalf("Compared = (%+v, %v)", comp, err)
		}
		if got := watcher.changedBase(); !slices.Equal(got, []string{workerPart}) {
			t.Fatalf("changedBase = %v, want [%s]", got, workerPart)
		}
	})

	t.Run("failed_scan_reported_and_retried_once_across_concurrent_applies", func(t *testing.T) {
		dir := makeSyntheticBasesDir(t)
		serverPart := filepath.Join(dir, "server", "part.ts")
		if err := os.WriteFile(serverPart, []byte("export const part = ;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		watcher := newFakeBaseWatcher()
		own, cancel := context.WithCancel(ctx)
		defer cancel()
		rec, reported, _ := newRecords(dir, watcher, own, nil)

		first, err := rec.Compared(ctx)
		if err != nil || first.Kind != "not_compared" || len(first.Failed) != 1 || first.Failed[0].Base != base.BaseServer {
			t.Fatalf("first Compared = (%+v, %v)", first, err)
		}
		if !slices.Equal(*reported, []base.ServerBase{base.BaseServer}) {
			t.Fatalf("reported = %v", *reported)
		}
		if watcher.recordedCount() != 2 {
			t.Fatalf("expected 2 recorded (page+worker), got %d", watcher.recordedCount())
		}

		// Fix syntax error and invoke two concurrent applies.
		if err := os.WriteFile(serverPart, []byte("export const part = 3;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		results := make([]base.BaseComparison, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				c, e := rec.Compared(ctx)
				if e != nil {
					t.Errorf("concurrent Compared %d: %v", idx, e)
				}
				results[idx] = c
			}(i)
		}
		wg.Wait()
		if results[0].Kind != "compared" || results[1].Kind != "compared" {
			t.Fatalf("expected both compared, got %+v", results)
		}
		if watcher.recordedCount() != 3 {
			t.Fatalf("expected server recorded once (total 3), got %d", watcher.recordedCount())
		}
	})

	t.Run("failed_page_build_records_not_built_sentinel", func(t *testing.T) {
		dir := makeSyntheticBasesDir(t)
		watcher := newFakeBaseWatcher()
		own, cancel := context.WithCancel(ctx)
		defer cancel()
		rec, reported, _ := newRecords(dir, watcher, own, func(o *BaseRecordsOptions) {
			o.PageBuild = func(context.Context) SurfaceBuilt {
				return SurfaceBuilt{Kind: "failed", Error: errors.New("no page")}
			}
		})
		comp, err := rec.Compared(ctx)
		if err != nil || comp.Kind != "compared" {
			t.Fatalf("Compared = (%+v, %v)", comp, err)
		}
		if !slices.Equal(watcher.changedBase(), []string{filepath.Join(dir, "page", "entry.ts")}) {
			t.Fatalf("expected page entry changed, got %v", watcher.changedBase())
		}
		if !slices.Equal(*reported, []base.ServerBase{base.BaseWeb}) {
			t.Fatalf("reported = %v", *reported)
		}
	})

	t.Run("caller_already_gone_starts_nothing_and_close_ends_wait", func(t *testing.T) {
		dir := makeSyntheticBasesDir(t)
		watcher := newFakeBaseWatcher()
		own, cancelOwn := context.WithCancel(ctx)
		defer cancelOwn()
		rec, _, builds := newRecords(dir, watcher, own, nil)

		gone, cancelGone := context.WithCancelCause(ctx)
		cancelGone(errors.New("the caller left"))
		if _, err := rec.Compared(gone); err == nil || !strings.Contains(err.Error(), "the caller left") {
			t.Fatalf("expected caller error, got %v", err)
		}
		if builds.Load() != 0 || watcher.recordedCount() != 0 {
			t.Fatalf("gone caller must start nothing")
		}
		if comp, err := rec.Compared(ctx); err != nil || comp.Kind != "compared" {
			t.Fatalf("next apply should succeed: (%+v, %v)", comp, err)
		}
	})

	t.Run("scan_past_deadline_and_recording_error_preserved", func(t *testing.T) {
		dir := makeSyntheticBasesDir(t)
		watcher := newFakeBaseWatcher()
		dc := &manualDeadlineController{}
		own, cancelOwn := context.WithCancel(ctx)
		defer cancelOwn()

		serverEntry := filepath.Join(dir, "server", "entry.ts")
		scanBlocked := make(chan struct{})
		rec, _, _ := newRecords(dir, watcher, own, func(o *BaseRecordsOptions) {
			o.NewDeadline = dc.factory
			o.ScanNode = func(sCtx context.Context, entry string, conds []string) (map[string]string, error) {
				if entry == serverEntry {
					close(scanBlocked)
					<-sCtx.Done()
					return nil, sCtx.Err()
				}
				return ScanNodeBaseInputs(sCtx, entry, conds)
			}
		})
		done := make(chan base.BaseComparison, 1)
		go func() {
			c, _ := rec.Compared(ctx)
			done <- c
		}()
		<-scanBlocked
		waitDeadline := time.Now().Add(2 * time.Second)
		for watcher.recordedCount() < 2 && time.Now().Before(waitDeadline) {
			time.Sleep(time.Millisecond)
		}
		dc.passAll()
		comp := <-done
		wantLate := "the scan took longer than 180 s"
		if comp.Kind != "not_compared" || len(comp.Failed) != 1 || comp.Failed[0].Base != base.BaseServer || comp.Failed[0].Error != wantLate {
			t.Fatalf("unexpected late scan result: %+v", comp)
		}

		// Recording failed after scan answered in time keeps recording's error even if deadline passed.
		dc2 := &manualDeadlineController{}
		watcher2 := newFakeBaseWatcher()
		recEntered := make(chan struct{})
		recRelease := make(chan error, 1)
		watcher2.onWatch = func(inputs map[string]string) error {
			if _, ok := inputs[serverEntry]; ok {
				close(recEntered)
				return <-recRelease
			}
			return nil
		}
		rec2, _, _ := newRecords(dir, watcher2, own, func(o *BaseRecordsOptions) {
			o.NewDeadline = dc2.factory
		})
		done2 := make(chan base.BaseComparison, 1)
		go func() {
			c, _ := rec2.Compared(ctx)
			done2 <- c
		}()
		<-recEntered
		waitDeadline2 := time.Now().Add(2 * time.Second)
		for watcher2.recordedCount() < 3 && time.Now().Before(waitDeadline2) {
			time.Sleep(time.Millisecond)
		}
		dc2.passAll()
		recRelease <- errors.New("recording failed")
		comp2 := <-done2
		if comp2.Kind != "not_compared" || len(comp2.Failed) != 1 || comp2.Failed[0].Error != "recording failed" {
			t.Fatalf("expected recording failed preserved, got %+v", comp2)
		}
	})

	t.Run("page_build_past_deadline_once_then_recovers", func(t *testing.T) {
		dir := makeSyntheticBasesDir(t)
		watcher := newFakeBaseWatcher()
		dc := &manualDeadlineController{}
		own, cancelOwn := context.WithCancel(ctx)
		defer cancelOwn()

		pageStarted := make(chan struct{})
		pageRelease := make(chan SurfaceBuilt, 1)
		var builds atomic.Int32
		rec, _, _ := newRecords(dir, watcher, own, func(o *BaseRecordsOptions) {
			o.NewDeadline = dc.factory
			o.PageBuild = func(context.Context) SurfaceBuilt {
				builds.Add(1)
				close(pageStarted)
				return <-pageRelease
			}
		})
		done := make(chan base.BaseComparison, 1)
		go func() {
			c, _ := rec.Compared(ctx)
			done <- c
		}()
		<-pageStarted
		for dc.count() < 1 {
			time.Sleep(time.Millisecond)
		}
		dc.passAt(0)
		comp := <-done
		wantLate := "the page's base build took longer than 180 s"
		if comp.Kind != "not_compared" || len(comp.Failed) != 1 || comp.Failed[0].Base != base.BaseWeb || comp.Failed[0].Error != wantLate {
			t.Fatalf("unexpected late page result: %+v", comp)
		}
		if why, late := rec.PageLate(); !late || why != wantLate {
			t.Fatalf("PageLate = (%q, %v)", why, late)
		}
		if watcher.recordedCount() != 2 {
			t.Fatalf("expected server+worker scans recorded behind page deadline, got %d", watcher.recordedCount())
		}
		// Second apply does not arm another deadline.
		armedBefore := dc.count()
		comp2, err := rec.Compared(ctx)
		if err != nil || comp2.Kind != "not_compared" || dc.count() != armedBefore {
			t.Fatalf("second apply mismatch: (%+v, %v), armed %d vs %d", comp2, err, dc.count(), armedBefore)
		}

		// Page build finishes: PageLate clears and Compared succeeds.
		inputs, _ := ScanNodeBaseInputs(ctx, filepath.Join(dir, "page", "entry.ts"), nil)
		pageRelease <- SurfaceBuilt{Kind: "built", Base: "hash", Inputs: inputs}
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if c, _ := rec.Compared(ctx); c.Kind == "compared" {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if _, late := rec.PageLate(); late {
			t.Fatalf("PageLate must clear after build finishes")
		}
		if builds.Load() != 1 {
			t.Fatalf("expected 1 page build, got %d", builds.Load())
		}
	})

	t.Run("record_without_wait_and_installed_bases", func(t *testing.T) {
		dir := makeSyntheticBasesDir(t)
		watcher := newFakeBaseWatcher()
		own, cancelOwn := context.WithCancel(ctx)
		defer cancelOwn()
		rec, _, builds := newRecords(dir, watcher, own, nil)
		rec.Record()
		rec.Record()
		deadline := time.Now().Add(2 * time.Second)
		for watcher.recordedCount() < 3 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if watcher.recordedCount() != 3 || builds.Load() != 1 {
			t.Fatalf("expected 3 recorded & 1 build, got %d / %d", watcher.recordedCount(), builds.Load())
		}
		if comp, err := rec.Compared(ctx); err != nil || comp.Kind != "compared" {
			t.Fatalf("Compared after Record = (%+v, %v)", comp, err)
		}

		InstalledBases.Record()
		if _, late := InstalledBases.PageLate(); late {
			t.Fatalf("InstalledBases must never be late")
		}
		if comp, err := InstalledBases.Compared(ctx); err != nil || comp.Kind != "compared" {
			t.Fatalf("InstalledBases.Compared = (%+v, %v)", comp, err)
		}
	})

	t.Run("a_closed_server_wins_over_work_it_ended", func(t *testing.T) {
		done := make(chan struct{})
		close(done)
		closed := errors.New("the server closed")
		own, cancelOwn := context.WithCancelCause(ctx)
		cancelOwn(closed)
		for i := range 100 {
			if err := waitChannelBounded(done, own, ctx); !errors.Is(err, closed) {
				t.Fatalf("wait %d of a closed server = %v", i, err)
			}
		}
	})

	t.Run("server_close_during_page_build_reports_nothing", func(t *testing.T) {
		dir := makeSyntheticBasesDir(t)
		watcher := newFakeBaseWatcher()
		own, cancelOwn := context.WithCancelCause(ctx)
		started := make(chan struct{})
		release := make(chan SurfaceBuilt, 1)
		rec, reported, _ := newRecords(dir, watcher, own, func(o *BaseRecordsOptions) {
			o.PageBuild = func(context.Context) SurfaceBuilt {
				close(started)
				return <-release
			}
		})
		errCh := make(chan error, 1)
		go func() {
			_, err := rec.Compared(ctx)
			errCh <- err
		}()
		<-started
		cancelOwn(errors.New("the server closed"))
		release <- SurfaceBuilt{Kind: "failed", Error: errors.New("surface closed")}
		if err := <-errCh; err == nil || !strings.Contains(err.Error(), "the server closed") {
			t.Fatalf("expected server closed error, got %v", err)
		}
		time.Sleep(20 * time.Millisecond)
		if len(*reported) != 0 {
			t.Fatalf("expected nothing reported on close, got %v", *reported)
		}
	})
}
