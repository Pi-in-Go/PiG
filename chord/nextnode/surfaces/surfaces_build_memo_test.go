package surfaces

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

// Ports packages/chord/test/node/surfaces/build-memo.test.ts.

func memoTempRoot(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

func memoWriteFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func memoReadingBuild(files ...string) (*BaseBundle, error) {
	texts := make([]string, 0, len(files))
	inputs := make(model.BaseInputs, len(files))
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		texts = append(texts, string(data))
		sum := sha256.Sum256(data)
		inputs[file] = hex.EncodeToString(sum[:])
	}
	script := strings.Join(texts, "\n")
	sum := sha256.Sum256([]byte(script))
	return &BaseBundle{
		Hash:   hex.EncodeToString(sum[:]),
		Script: script,
		Files:  map[string]ServedFile{},
		Inputs: inputs,
	}, nil
}

func memoRequestOf(entry string) BundleRequest {
	return BundleRequest{
		Entry:      entry,
		Platform:   PlatformBrowser,
		Prefix:     WebPrefix,
		Resolution: BaseResolution{Conditions: []string{}},
	}
}

type memoFixture struct {
	root    string
	memo    *BuildMemo
	request BundleRequest
	builds  atomic.Int32
	reads   []string
}

func memoOver(t *testing.T, files map[string]string, reads ...string) *memoFixture {
	t.Helper()
	root := memoTempRoot(t)
	memoWriteFiles(t, root, files)
	f := &memoFixture{
		root:    root,
		memo:    NewBuildMemo(BuildMemoOptions{Under: []string{root}}),
		request: memoRequestOf(filepath.Join(root, "page.ts")),
		reads:   reads,
	}
	return f
}

func (f *memoFixture) build() (*BaseBundle, error) {
	f.builds.Add(1)
	all := make([]string, 0, 1+len(f.reads))
	all = append(all, f.request.Entry)
	for _, r := range f.reads {
		all = append(all, filepath.Join(f.root, filepath.FromSlash(r)))
	}
	return memoReadingBuild(all...)
}

func (f *memoFixture) base(asked ...BundleRequest) (*BaseBundle, error) {
	req := f.request
	if len(asked) > 0 {
		req = asked[0]
	}
	return f.memo.Base(req, f.build, context.Background())
}

func TestBuildMemoKeepsBaseForRepeatedLookups(t *testing.T) {
	f := memoOver(t, map[string]string{"page.ts": "one"})
	first, err := f.base()
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.base()
	if err != nil {
		t.Fatal(err)
	}
	third, err := f.base()
	if err != nil {
		t.Fatal(err)
	}
	if second != first || third != first {
		t.Fatalf("expected identical kept *BaseBundle across lookups")
	}
	if got := f.builds.Load(); got != 1 {
		t.Fatalf("builds = %d, want 1", got)
	}
}

func TestBuildMemoBuildsEntryOutsideDirectoriesEveryTime(t *testing.T) {
	root := memoTempRoot(t)
	elsewhere := memoTempRoot(t)
	entry := filepath.Join(root, "page.ts")
	memoWriteFiles(t, root, map[string]string{"page.ts": "x"})
	memo := NewBuildMemo(BuildMemoOptions{Under: []string{elsewhere}})
	var builds atomic.Int32
	buildFn := func() (*BaseBundle, error) {
		builds.Add(1)
		return memoReadingBuild(entry)
	}
	if _, err := memo.Base(memoRequestOf(entry), buildFn, context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := memo.Base(memoRequestOf(entry), buildFn, context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := builds.Load(); got != 2 {
		t.Fatalf("builds = %d, want 2", got)
	}
}

func TestBuildMemoKeepsEntryUnderDotDotPrefixedDirectory(t *testing.T) {
	root := memoTempRoot(t)
	memoWriteFiles(t, root, map[string]string{"..generated/page.ts": "one"})
	memo := NewBuildMemo(BuildMemoOptions{Under: []string{root}})
	entry := filepath.Join(root, "..generated", "page.ts")
	var builds atomic.Int32
	buildFn := func() (*BaseBundle, error) {
		builds.Add(1)
		return memoReadingBuild(entry)
	}
	first, err := memo.Base(memoRequestOf(entry), buildFn, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	second, err := memo.Base(memoRequestOf(entry), buildFn, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if second != first {
		t.Fatalf("expected kept bundle for ..generated directory")
	}
	if got := builds.Load(); got != 1 {
		t.Fatalf("builds = %d, want 1", got)
	}
	if err := os.WriteFile(entry, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := memo.ChangedInputs(); !slices.Equal(got, []string{entry}) {
		t.Fatalf("ChangedInputs() = %v, want [%s]", got, entry)
	}
}

func TestBuildMemoBuildsDirectoryEntryWithTrailingSeparatorEveryTime(t *testing.T) {
	root := memoTempRoot(t)
	memoWriteFiles(t, root, map[string]string{"index.ts": `console.log("page");`})
	memo := NewBuildMemo(BuildMemoOptions{Under: []string{root}})
	req := memoRequestOf(root + string(os.PathSeparator))
	var builds atomic.Int32
	fresh := func() (*BaseBundle, error) {
		builds.Add(1)
		return BuildBase(req.Entry, req.Platform, req.Prefix, req.Resolution, context.Background())
	}
	first, err := memo.Base(req, fresh, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	second, err := memo.Base(req, fresh, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if second == first {
		t.Fatalf("directory entry should not be kept")
	}
	if got := builds.Load(); got != 2 {
		t.Fatalf("builds = %d, want 2", got)
	}
	if err := os.WriteFile(filepath.Join(root, "index.ts"), []byte(`console.log("edit");`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := memo.ChangedInputs(); len(got) != 0 {
		t.Fatalf("ChangedInputs() = %v, want empty", got)
	}
}

func TestBuildMemoBuildsSymlinkOutOfDirectoriesEveryTime(t *testing.T) {
	root := memoTempRoot(t)
	outside := memoTempRoot(t)
	memoWriteFiles(t, outside, map[string]string{"page.ts": "outside"})
	if err := os.Symlink(outside, filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	memo := NewBuildMemo(BuildMemoOptions{Under: []string{root}})
	entry := filepath.Join(root, "linked", "page.ts")
	var builds atomic.Int32
	buildFn := func() (*BaseBundle, error) {
		builds.Add(1)
		return memoReadingBuild(entry)
	}
	first, err := memo.Base(memoRequestOf(entry), buildFn, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	second, err := memo.Base(memoRequestOf(entry), buildFn, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if second == first || builds.Load() != 2 {
		t.Fatalf("symlink outside Under should be built every time: builds=%d", builds.Load())
	}
	if got := memo.ChangedInputs(); len(got) != 0 {
		t.Fatalf("ChangedInputs() = %v, want empty", got)
	}
}

func TestBuildMemoKeepsRequestPartsApart(t *testing.T) {
	f := memoOver(t, map[string]string{"page.ts": "one"})
	requests := []BundleRequest{
		f.request,
		{Entry: f.request.Entry, Platform: f.request.Platform, Prefix: "/elsewhere/", Resolution: f.request.Resolution},
		{Entry: f.request.Entry, Platform: PlatformSandbox, Prefix: f.request.Prefix, Resolution: f.request.Resolution},
		{Entry: f.request.Entry, Platform: f.request.Platform, Prefix: f.request.Prefix, Resolution: BaseResolution{Conditions: []string{"special"}}},
		{Entry: f.request.Entry, Platform: f.request.Platform, Prefix: f.request.Prefix, Resolution: BaseResolution{Conditions: []string{}, Tsconfig: filepath.Join(f.root, "tsconfig.json")}},
	}
	for _, req := range requests {
		if _, err := f.base(req); err != nil {
			t.Fatal(err)
		}
	}
	for _, req := range requests {
		if _, err := f.base(req); err != nil {
			t.Fatal(err)
		}
	}
	if got := int(f.builds.Load()); got != len(requests) {
		t.Fatalf("builds = %d, want %d", got, len(requests))
	}
}

func TestBuildMemoContractAndChangedInputs(t *testing.T) {
	t.Run("serves kept base after edit and ChangedInputs names edited file", func(t *testing.T) {
		root := memoTempRoot(t)
		memoWriteFiles(t, root, map[string]string{
			"page.ts": `import { v } from "./v.ts"; console.log(v);`,
			"v.ts":    `export const v = "one";`,
		})
		memo := NewBuildMemo(BuildMemoOptions{Under: []string{root}})
		req := memoRequestOf(filepath.Join(root, "page.ts"))
		fresh := func() (*BaseBundle, error) {
			return BuildBase(req.Entry, req.Platform, req.Prefix, req.Resolution, context.Background())
		}
		kept, err := memo.Base(req, fresh, context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if got := memo.ChangedInputs(); len(got) != 0 {
			t.Fatalf("ChangedInputs() before edit = %v, want empty", got)
		}
		vPath := filepath.Join(root, "v.ts")
		if err := os.WriteFile(vPath, []byte(`export const v = "two";`), 0o644); err != nil {
			t.Fatal(err)
		}
		rebuilt, err := fresh()
		if err != nil {
			t.Fatal(err)
		}
		if rebuilt.Hash == kept.Hash {
			t.Fatalf("fresh build hash should differ after edit")
		}
		reused, err := memo.Base(req, fresh, context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if reused != kept {
			t.Fatalf("expected kept bundle to be returned by design")
		}
		if got := memo.ChangedInputs(); !slices.Equal(got, []string{vPath}) {
			t.Fatalf("ChangedInputs() = %v, want [%s]", got, vPath)
		}
	})

	t.Run("names gone input as changed", func(t *testing.T) {
		f := memoOver(t, map[string]string{"page.ts": "one", "v.ts": "v"}, "v.ts")
		if _, err := f.base(); err != nil {
			t.Fatal(err)
		}
		vPath := filepath.Join(f.root, "v.ts")
		if err := os.Remove(vPath); err != nil {
			t.Fatal(err)
		}
		if got := f.memo.ChangedInputs(); !slices.Equal(got, []string{vPath}) {
			t.Fatalf("ChangedInputs() = %v, want [%s]", got, vPath)
		}
	})

	t.Run("names no input under node_modules", func(t *testing.T) {
		f := memoOver(t, map[string]string{"page.ts": "one", "node_modules/dep/index.js": "old"}, "node_modules/dep/index.js")
		if _, err := f.base(); err != nil {
			t.Fatal(err)
		}
		depPath := filepath.Join(f.root, "node_modules", "dep", "index.js")
		if err := os.WriteFile(depPath, []byte("new"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := f.memo.ChangedInputs(); len(got) != 0 {
			t.Fatalf("ChangedInputs() = %v, want empty", got)
		}
	})

	t.Run("names nothing of a build under way or one that failed", func(t *testing.T) {
		f := memoOver(t, map[string]string{"page.ts": "one"})
		if _, err := f.memo.Base(f.request, func() (*BaseBundle, error) {
			return nil, errors.New("failed")
		}, context.Background()); err == nil || !strings.Contains(err.Error(), "failed") {
			t.Fatalf("err = %v, want failed", err)
		}
		readDone := make(chan struct{})
		finish := make(chan struct{})
		done := make(chan error, 1)
		go func() {
			_, err := f.memo.Base(f.request, func() (*BaseBundle, error) {
				built, err := f.build()
				close(readDone)
				<-finish
				return built, err
			}, context.Background())
			done <- err
		}()
		<-readDone
		if err := os.WriteFile(f.request.Entry, []byte("two"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := f.memo.ChangedInputs(); len(got) != 0 {
			t.Fatalf("ChangedInputs() during build = %v, want empty", got)
		}
		close(finish)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if got := f.memo.ChangedInputs(); !slices.Equal(got, []string{f.request.Entry}) {
			t.Fatalf("ChangedInputs() after build = %v, want [%s]", got, f.request.Entry)
		}
	})
}

func TestBuildMemoConcurrentAndFailureHandling(t *testing.T) {
	t.Run("runs one build for three concurrent lookups", func(t *testing.T) {
		f := memoOver(t, map[string]string{"page.ts": "one"})
		gate := make(chan struct{})
		results := make([]*BaseBundle, 3)
		errs := make([]error, 3)
		var wg sync.WaitGroup
		for i := range 3 {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				<-gate
				results[idx], errs[idx] = f.base()
			}(i)
		}
		close(gate)
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("lookup %d: %v", i, err)
			}
			if results[i] != results[0] {
				t.Fatalf("lookup %d got different bundle", i)
			}
		}
		if got := f.builds.Load(); got != 1 {
			t.Fatalf("builds = %d, want 1", got)
		}
	})

	t.Run("runs one build for joiners of a failed build", func(t *testing.T) {
		f := memoOver(t, map[string]string{"page.ts": "one"})
		started := make(chan struct{})
		fail := make(chan struct{})
		ownerErr := make(chan error, 1)
		go func() {
			_, err := f.memo.Base(f.request, func() (*BaseBundle, error) {
				close(started)
				<-fail
				return nil, errors.New("owner context ended")
			}, context.Background())
			ownerErr <- err
		}()
		<-started

		results := make([]*BaseBundle, 3)
		errs := make([]error, 3)
		var wg sync.WaitGroup
		for i := range 3 {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				results[idx], errs[idx] = f.base()
			}(i)
		}
		close(fail)
		if err := <-ownerErr; err == nil || !strings.Contains(err.Error(), "owner context ended") {
			t.Fatalf("owner err = %v", err)
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("joiner %d: %v", i, err)
			}
			if results[i] != results[0] {
				t.Fatalf("joiner %d got different bundle", i)
			}
		}
		if got := f.builds.Load(); got != 1 {
			t.Fatalf("builds = %d, want 1", got)
		}
	})

	t.Run("keeps no base whose build failed", func(t *testing.T) {
		f := memoOver(t, map[string]string{"page.ts": "one"})
		var failBuilds atomic.Int32
		failing := func() (*BaseBundle, error) {
			failBuilds.Add(1)
			return nil, errors.New("broken")
		}
		if _, err := f.memo.Base(f.request, failing, context.Background()); err == nil {
			t.Fatal("expected error")
		}
		if _, err := f.memo.Base(f.request, failing, context.Background()); err == nil {
			t.Fatal("expected error")
		}
		if got := failBuilds.Load(); got != 2 {
			t.Fatalf("failBuilds = %d, want 2", got)
		}
		if _, err := f.base(); err != nil {
			t.Fatal(err)
		}
		if got := f.builds.Load(); got != 1 {
			t.Fatalf("builds = %d, want 1", got)
		}
	})

	t.Run("ends joiner wait with its own context while owner build is kept", func(t *testing.T) {
		f := memoOver(t, map[string]string{"page.ts": "one"})
		started := make(chan struct{})
		finish := make(chan struct{})
		type res struct {
			b   *BaseBundle
			err error
		}
		ownerCh := make(chan res, 1)
		go func() {
			b, err := f.memo.Base(f.request, func() (*BaseBundle, error) {
				close(started)
				<-finish
				return f.build()
			}, context.Background())
			ownerCh <- res{b, err}
		}()
		<-started

		joinCtx, cancel := context.WithCancelCause(context.Background())
		joinErr := errors.New("the joiner closed")
		cancel(joinErr)
		if _, err := f.memo.Base(f.request, f.build, joinCtx); !errors.Is(err, joinErr) {
			t.Fatalf("joiner err = %v, want %v", err, joinErr)
		}
		close(finish)
		ownerRes := <-ownerCh
		if ownerRes.err != nil {
			t.Fatal(ownerRes.err)
		}
		after, err := f.base()
		if err != nil {
			t.Fatal(err)
		}
		if after != ownerRes.b {
			t.Fatalf("expected kept owner bundle")
		}
		if got := f.builds.Load(); got != 1 {
			t.Fatalf("builds = %d, want 1", got)
		}
	})
}

func TestBuildMemoSpellingNotKept(t *testing.T) {
	t.Run("entry naming no file built every time", func(t *testing.T) {
		f := memoOver(t, map[string]string{"page.ts": "x", "dir/index.ts": "y"})
		buildFn := func() (*BaseBundle, error) { return memoReadingBuild(f.request.Entry) }
		entries := []string{
			filepath.Join(f.root, "dir"),
			filepath.Join(f.root, "dir") + string(os.PathSeparator),
			filepath.Join(f.root, "page"),
			"@test/app/page",
		}
		for _, entry := range entries {
			first, err := f.memo.Base(memoRequestOf(entry), buildFn, context.Background())
			if err != nil {
				t.Fatal(err)
			}
			second, err := f.memo.Base(memoRequestOf(entry), buildFn, context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if second == first {
				t.Fatalf("entry %q should not be kept", entry)
			}
		}
		if got := f.memo.ChangedInputs(); len(got) != 0 {
			t.Fatalf("ChangedInputs() = %v, want empty", got)
		}
	})

	t.Run("relative entry built every time", func(t *testing.T) {
		f := memoOver(t, map[string]string{"page.ts": "x"})
		wd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		rel, err := filepath.Rel(wd, f.request.Entry)
		if err != nil {
			t.Fatal(err)
		}
		req := memoRequestOf(rel)
		first, err := f.base(req)
		if err != nil {
			t.Fatal(err)
		}
		second, err := f.base(req)
		if err != nil {
			t.Fatal(err)
		}
		if second == first || f.builds.Load() != 2 {
			t.Fatalf("relative entry should be built every time: builds=%d", f.builds.Load())
		}
	})

	t.Run("unnormalized entry built every time", func(t *testing.T) {
		root := memoTempRoot(t)
		outside := memoTempRoot(t)
		if err := os.Mkdir(filepath.Join(root, "nested"), 0o755); err != nil {
			t.Fatal(err)
		}
		memoWriteFiles(t, root, map[string]string{"main.ts": "console.log(\"checkout\");\n"})
		memoWriteFiles(t, outside, map[string]string{"main.ts": "console.log(\"outside\");\n"})
		if err := os.Symlink(filepath.Join(root, "nested"), filepath.Join(outside, "linked")); err != nil {
			t.Fatal(err)
		}
		memo := NewBuildMemo(BuildMemoOptions{Under: []string{root}})
		sep := string(os.PathSeparator)
		linked := outside + sep + "linked" + sep + ".." + sep + "main.ts"
		page := func(entry string) (*BaseBundle, error) {
			return memo.Base(memoRequestOf(entry), func() (*BaseBundle, error) {
				return BuildBase(entry, PlatformBrowser, WebPrefix, BaseResolution{Conditions: []string{}}, context.Background())
			}, context.Background())
		}
		firstPage, err := page(linked)
		if err != nil {
			t.Fatal(err)
		}
		outsideMain := filepath.Join(outside, "main.ts")
		if _, ok := firstPage.Inputs[outsideMain]; !ok {
			t.Fatalf("expected outside main.ts in inputs, got %v", firstPage.Inputs)
		}
		editedText := []byte("console.log(\"outside, edited\");\n")
		if err := os.WriteFile(outsideMain, editedText, 0o644); err != nil {
			t.Fatal(err)
		}
		secondPage, err := page(linked)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := secondPage.Inputs[outsideMain], model.ContentHash(editedText); got != want {
			t.Fatalf("secondPage input hash = %q, want %q", got, want)
		}
		for _, entry := range []string{root + sep + "." + sep + "main.ts", root + sep + sep + "main.ts"} {
			a, err := page(entry)
			if err != nil {
				t.Fatal(err)
			}
			b, err := page(entry)
			if err != nil {
				t.Fatal(err)
			}
			if a == b {
				t.Fatalf("unnormalized entry %q should not be kept", entry)
			}
		}
		if got := memo.ChangedInputs(); len(got) != 0 {
			t.Fatalf("ChangedInputs() = %v, want empty", got)
		}
	})
}
