package files

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/durable/env"
	envnode "github.com/Pi-in-Go/PiG/durable/env/node"
)

func TestFileExpander(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	e := envnode.NewNodeExecutionEnv(envnode.NodeExecutionEnvOptions{Cwd: dir})

	const m1 = base.ThingId("m1")
	const m2 = base.ThingId("m2")
	budget := mentions.Budget{Bytes: 50 * 1024, Lines: 2000, Images: 1}

	at := mentions.ExpandAt{
		Conversation: "1",
		Tools: func(context.Context) (*mentions.ToolsAt, error) {
			return &mentions.ToolsAt{
				Location: harness.Location{Machine: m1, Folder: base.FolderPath(dir)},
				Env:      e,
			}, nil
		},
		EnvAt: func(_ context.Context, loc harness.Location) (env.ExecutionEnv, error) {
			if loc.Machine == m1 {
				return e, nil
			}
			return nil, nil
		},
	}

	// Text file whole, line cut, UTF-8 boundary cut, binary NUL file, folder, PNG image, missing file.
	if err := os.WriteFile(filepath.Join(dir, "deploy.md"), []byte("# Deploy\nstep one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "accent.txt"), []byte("abéc"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "blob.bin"), []byte{1, 2, 0, 3}, 0o644); err != nil {
		t.Fatal(err)
	}
	pixelPNG, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==")
	if err := os.WriteFile(filepath.Join(dir, "shot.png"), pixelPNG, 0o644); err != nil {
		t.Fatal(err)
	}

	exp := FileExpander{}
	subj := func(m base.ThingId, p string) delta.JsonValue {
		return delta.JsonObjectOf("machine", string(m), "path", p)
	}

	if av, err := exp.Available(ctx, subj(m1, filepath.Join(dir, "deploy.md")), at); err != nil || av.Kind != mentions.AvailabilityReadable {
		t.Fatalf("m1 available = (%+v, %v)", av, err)
	}
	if av, err := exp.Available(ctx, subj(m2, filepath.Join(dir, "deploy.md")), at); err != nil || av.Kind != mentions.AvailabilityUnavailable {
		t.Fatalf("m2 available = (%+v, %v)", av, err)
	}

	resText, err := exp.Expand(ctx, subj(m1, filepath.Join(dir, "deploy.md")), at, budget)
	if err != nil || resText.Kind != mentions.ExpandedOK || resText.Content[0].Text != "# Deploy\nstep one\n" {
		t.Fatalf("text expand = (%+v, %v)", resText, err)
	}

	// "é" is 2 bytes; budget=3 cuts cleanly to "ab".
	resAccent, err := exp.Expand(ctx, subj(m1, filepath.Join(dir, "accent.txt")), at, mentions.Budget{Bytes: 3, Lines: 100, Images: 1})
	if err != nil || resAccent.Kind != mentions.ExpandedOK || resAccent.Content[0].Text != "ab" || resAccent.Cut == "" {
		t.Fatalf("accent expand = (%+v, %v)", resAccent, err)
	}

	resBin, err := exp.Expand(ctx, subj(m1, filepath.Join(dir, "blob.bin")), at, budget)
	if err != nil || resBin.Kind != mentions.ExpandedOK || len(resBin.Content) != 0 || resBin.Cut != "a binary file of 4 bytes; not shown" {
		t.Fatalf("binary expand = (%+v, %v)", resBin, err)
	}

	resImg, err := exp.Expand(ctx, subj(m1, filepath.Join(dir, "shot.png")), at, budget)
	if err != nil || resImg.Kind != mentions.ExpandedOK || len(resImg.Content) != 1 || resImg.Content[0].Type != "image" || resImg.Content[0].MimeType != "image/png" {
		t.Fatalf("image expand = (%+v, %v)", resImg, err)
	}

	resMissing, err := exp.Expand(ctx, subj(m1, filepath.Join(dir, "gone.txt")), at, budget)
	if err != nil || resMissing.Kind != mentions.ExpandedFailed || resMissing.Reason != "not found on the machine" {
		t.Fatalf("missing expand = (%+v, %v)", resMissing, err)
	}

	// Elsewhere machine adds note attribute; unavailable has NoWorkReason.
	atNoTools := at
	atNoTools.Tools = func(context.Context) (*mentions.ToolsAt, error) { return nil, nil }
	resElsewhere, err := exp.Expand(ctx, subj(m1, filepath.Join(dir, "deploy.md")), atNoTools, budget)
	if err != nil || resElsewhere.Kind != mentions.ExpandedOK || len(resElsewhere.Attributes) != 3 || resElsewhere.Attributes[2].Name != "note" {
		t.Fatalf("elsewhere expand = (%+v, %v)", resElsewhere, err)
	}
	resUnavail, err := exp.Expand(ctx, subj(m2, filepath.Join(dir, "deploy.md")), at, budget)
	if err != nil || resUnavail.Kind != mentions.ExpandedUnavailable || resUnavail.Reason != NoWorkReason {
		t.Fatalf("unavail expand = (%+v, %v)", resUnavail, err)
	}

	// Folder expansion truncates past FolderNamesMax.
	bigDir := filepath.Join(dir, "big")
	if err := os.MkdirAll(bigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < FolderNamesMax+5; i++ {
		if err := os.WriteFile(filepath.Join(bigDir, fmt.Sprintf("f%03d", i)), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	resBig, err := exp.Expand(ctx, subj(m1, bigDir), at, budget)
	if err != nil || resBig.Kind != mentions.ExpandedOK || !strings.HasPrefix(resBig.Cut, "5 more entries") {
		t.Fatalf("big folder expand = (%+v, %v)", resBig, err)
	}
}

func TestAttachmentsAndTransfersAndUploads(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	e := envnode.NewNodeExecutionEnv(envnode.NodeExecutionEnvOptions{Cwd: dir})
	host := MachineHost{Env: e, Home: dir, Platform: "posix"}

	// AttachedName truncation (attachments.test.ts:101).
	if got := AttachedName("crash.log", "3fa9c21b"); got != "3fa9c21b-crash.log" {
		t.Fatalf("AttachedName = %q", got)
	}
	long := strings.Repeat("ü", 200) + ".png"
	trimmed := AttachedName(long, "3fa9c21b")
	if len(trimmed) > 255 || !strings.HasPrefix(trimmed, "3fa9c21b-ü") || !strings.HasSuffix(trimmed, "ü.png") {
		t.Fatalf("long AttachedName = %q (len=%d)", trimmed, len(trimmed))
	}
	longExt := "a." + strings.Repeat("x", 300)
	if got := AttachedName(longExt, "3fa9c21b"); len(got) != 255 || !strings.HasPrefix(got, "3fa9c21b-a.xxx") {
		t.Fatalf("longExt AttachedName = %q (len=%d)", got, len(got))
	}

	// AttachTarget creates unique path under UploadsFolder.
	folder, p1, err := AttachTarget(ctx, host, "ws-1", "shot.png")
	if err != nil {
		t.Fatal(err)
	}
	_, p2, err := AttachTarget(ctx, host, "ws-1", "shot.png")
	if err != nil {
		t.Fatal(err)
	}
	if p1 == p2 || !strings.HasPrefix(folder, filepath.Join(dir, UploadsFolder, "ws-1")) {
		t.Fatalf("unexpected attach targets: folder=%q p1=%q p2=%q", folder, p1, p2)
	}

	// LandUpload success, size-cap enforcement with temp cleanup, and abort cleanup.
	target := filepath.Join(dir, "landed.txt")
	if err := LandUpload(ctx, host, dir, target, strings.NewReader("hello pig-roam"), 1024, nil); err != nil {
		t.Fatalf("LandUpload failed: %v", err)
	}
	raw, err := os.ReadFile(target)
	if err != nil || string(raw) != "hello pig-roam" {
		t.Fatalf("landed content = (%q, %v)", string(raw), err)
	}

	// Size cap exceeded removes temp file and leaves no partial file.
	overTarget := filepath.Join(dir, "too-big.txt")
	err = LandUpload(ctx, host, dir, overTarget, strings.NewReader("0123456789abcdef"), 8, nil)
	if !errors.Is(err, ErrUploadTooLarge) {
		t.Fatalf("expected ErrUploadTooLarge, got %v", err)
	}
	if _, statErr := os.Stat(overTarget); !os.IsNotExist(statErr) {
		t.Fatalf("expected oversized upload not to land")
	}
	entries, _ := os.ReadDir(dir)
	for _, ent := range entries {
		if strings.HasPrefix(ent.Name(), ".p4-upload-") {
			t.Fatalf("temp file %q was not cleaned up", ent.Name())
		}
	}

	// Hold lost during upload aborts and cleans up temp file.
	lostCtx, cancelLost := context.WithCancel(context.Background())
	cancelLost()
	err = LandUpload(ctx, host, dir, filepath.Join(dir, "lost.txt"), strings.NewReader("data"), 1024, lostCtx)
	if err == nil {
		t.Fatalf("expected canceled lostCtx to fail LandUpload")
	}
	entries, _ = os.ReadDir(dir)
	for _, ent := range entries {
		if strings.HasPrefix(ent.Name(), ".p4-upload-") {
			t.Fatalf("temp file %q leaked after abort", ent.Name())
		}
	}
}

type stubTransferHold struct {
	mu      sync.Mutex
	cancels []context.CancelFunc
}

func (h *stubTransferHold) WatchLoss(cancel context.CancelFunc) func() {
	h.mu.Lock()
	h.cancels = append(h.cancels, cancel)
	h.mu.Unlock()
	return func() {}
}

func (h *stubTransferHold) TriggerLoss() {
	h.mu.Lock()
	cs := append([]context.CancelFunc(nil), h.cancels...)
	h.mu.Unlock()
	for _, c := range cs {
		c()
	}
}

func (h *stubTransferHold) Release() {}

func TestStartTransferAndFoldersAndUploadManager(t *testing.T) {
	ctx := context.Background()

	// 400 on invalid path/machine.
	st, err := StartTransfer(ctx, "", "m1", "a.txt", nil, nil)
	if err != nil || st.Started || st.Status != http.StatusBadRequest {
		t.Fatalf("invalid workspace start = (%+v, %v)", st, err)
	}

	// 403 when hold lost while connecting (transfer.test.ts:70).
	hold := &stubTransferHold{}
	st, err = StartTransfer(ctx, "w1", "m1", "tmp/a.txt",
		func(context.Context, base.WorkspaceId, base.ThingId) (TransferHold, error) { return hold, nil },
		func(rctx context.Context, _ base.WorkspaceId, _ base.ThingId) (MachineHost, error) {
			hold.TriggerLoss()
			<-rctx.Done()
			return MachineHost{}, rctx.Err()
		},
	)
	if err != nil || st.Started || st.Status != http.StatusForbidden {
		t.Fatalf("lost hold start = (%+v, %v)", st, err)
	}

	// 404 when machine unreachable (transfer.test.ts:94).
	st, err = StartTransfer(ctx, "w1", "m1", "tmp/a.txt",
		func(context.Context, base.WorkspaceId, base.ThingId) (TransferHold, error) {
			return &stubTransferHold{}, nil
		},
		func(context.Context, base.WorkspaceId, base.ThingId) (MachineHost, error) {
			return MachineHost{}, data.Invalid(data.ReasonArgs, "unreachable", nil)
		},
	)
	if err != nil || st.Started || st.Status != http.StatusNotFound {
		t.Fatalf("unreachable start = (%+v, %v)", st, err)
	}

	// FoldersStore pagination.
	fs := NewFoldersStore(func(_ context.Context, _ string, after *FilesCursor) (FilesPage, error) {
		if after == nil {
			return FilesPage{
				Entries: []FileEntry{{Name: "a.txt", Path: "/d/a.txt", Kind: KindFile}},
				Next:    &FilesCursor{Folder: false, Name: "a.txt"},
			}, nil
		}
		return FilesPage{
			Entries: []FileEntry{{Name: "b.txt", Path: "/d/b.txt", Kind: KindFile}},
		}, nil
	})
	fs.Open(ctx, "/d")
	fs.Wait()
	fs.More(ctx, "/d")
	fs.Wait()
	listing, ok := fs.Get("/d")
	if !ok || listing.Kind != ListingListed || len(listing.Entries) != 2 {
		t.Fatalf("FoldersStore listing = (%+v, %v)", listing, ok)
	}
	fs.Close()

	// UploadManager: oversized file rejected immediately; valid file lands; existing asks then replaces.
	var landed []string
	var existing = map[string]bool{"exists.txt": true}
	um := NewUploadManager(&stubUploadClient{existing: existing}, func(folder string) {
		landed = append(landed, folder)
	})
	defer um.Close()

	ids := um.Start(ctx, []UploadInput{
		{Name: "huge.bin", Size: FilesUploadMax + 1},
		{Name: "fresh.txt", Size: 5, Open: func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader("hello")), nil }},
		{Name: "exists.txt", Size: 3, Open: func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader("new")), nil }},
	}, "/dir")
	um.Wait()

	recs := um.List()
	byID := map[int64]UploadRecord{}
	for _, r := range recs {
		byID[r.ID] = r
	}
	if byID[ids[0]].State.Kind != UploadFailed {
		t.Fatalf("expected huge.bin to fail, got %+v", byID[ids[0]])
	}
	if _, stillPresent := byID[ids[1]]; stillPresent {
		t.Fatalf("expected fresh.txt to complete and clear")
	}
	if byID[ids[2]].State.Kind != UploadAsking {
		t.Fatalf("expected exists.txt to ask before replace, got %+v", byID[ids[2]])
	}
	um.Replace(ctx, ids[2])
	um.Wait()
	if len(landed) != 2 {
		t.Fatalf("expected 2 landed uploads, got %d", len(landed))
	}
}

type stubUploadClient struct {
	existing map[string]bool
}

func (c *stubUploadClient) Entry(_ context.Context, _ string, name string) (FoundEntry, error) {
	if c.existing[name] {
		return FoundEntry{Kind: "present", Entry: &FileEntry{Name: name, Kind: KindFile}}, nil
	}
	return FoundEntry{Kind: "absent"}, nil
}

func (c *stubUploadClient) SendFile(_ context.Context, _ string, _ string, input UploadInput, onProgress func(sent int64)) error {
	if input.Open != nil {
		rc, err := input.Open()
		if err != nil {
			return err
		}
		_, _ = io.ReadAll(rc)
		_ = rc.Close()
	}
	if onProgress != nil {
		onProgress(input.Size)
	}
	return nil
}

func TestMachineFilePaths(t *testing.T) {
	snap, err := contracts.SnapshotSchema(FilePathSchema, "files.path")
	if err != nil {
		t.Fatal(err)
	}
	validator, err := data.ValidatorFor(snap, t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path string
		want bool
	}{
		{"/", true}, {"/home/user/file", true},
		{`C:\`, true}, {`C:\work dir\file.txt`, true}, {"d:/work/file.txt", true},
		{"", false}, {"relative/path", false}, {`C:relative`, false}, {`1:\work`, false},
		{`\work`, false}, {`\\server\share`, false}, {"//server/share", false},
		{`\\?\C:\work`, false}, {`\\.\device`, false},
		{"/tmp/\x00file", false}, {"C:\\work\x00file", false},
		{"C:/" + strings.Repeat("a", 4093), true},
		{"C:/" + strings.Repeat("a", 4094), false},
	} {
		if got := IsValidFilePath(tc.path); got != tc.want {
			t.Errorf("IsValidFilePath(%q) = %v, want %v", tc.path, got, tc.want)
		}
		if err := data.Check(validator, tc.path, data.ReasonArgs, t.Context()); (err == nil) != tc.want {
			t.Errorf("file path contract for %q: %v, want valid=%v", tc.path, err, tc.want)
		}
	}
}

func TestFilesServiceCore(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>Hi</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin.dat"), []byte{0, 1, 2}, 0o644); err != nil {
		t.Fatal(err)
	}
	e := envnode.NewNodeExecutionEnv(envnode.NodeExecutionEnvOptions{Cwd: dir})
	svc := NewFilesService("w1", "m1", func(context.Context, base.WorkspaceId, base.ThingId) (MachineHost, error) {
		return MachineHost{Env: e, Home: dir, Platform: "posix"}, nil
	}, nil, nil)
	defer svc.Close()

	ctx := context.Background()
	person := base.P4Principal{Kind: "person", Person: "p1", SignIn: "s1"}

	if h, err := svc.Home(ctx); err != nil || h != dir {
		t.Fatalf("Home = (%q, %v)", h, err)
	}
	if fc, err := svc.Read(ctx, filepath.Join(dir, "hello.txt")); err != nil || fc.Kind != "text" || fc.Text != "hi" {
		t.Fatalf("Read text = (%+v, %v)", fc, err)
	}
	if fc, err := svc.Read(ctx, filepath.Join(dir, "bin.dat")); err != nil || fc.Kind != "download" || fc.Size != 3 {
		t.Fatalf("Read binary = (%+v, %v)", fc, err)
	}
	if fe, err := svc.Entry(ctx, dir, "absent.txt"); err != nil || fe.Kind != "absent" {
		t.Fatalf("Entry absent = (%+v, %v)", fe, err)
	}
	if _, err := svc.Page(ctx, person, filepath.Join(dir, "hello.txt")); err == nil {
		t.Fatalf("expected Page on non-HTML to fail")
	}
	if u, err := svc.Page(ctx, person, filepath.Join(dir, "index.html")); err != nil || !strings.Contains(u, PageRoutePrefix) {
		t.Fatalf("Page HTML = (%q, %v)", u, err)
	}
	// Non-person principal cannot get signed transfer URLs.
	if _, err := svc.Download(ctx, base.P4Principal{Kind: "worker"}, filepath.Join(dir, "hello.txt"), LastsOnce); err == nil {
		t.Fatalf("expected worker Download to be forbidden")
	}
	_ = bytes.Equal
}
