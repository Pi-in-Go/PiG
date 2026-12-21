package transcript

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

type ulFakeDraftStore struct {
	mu     sync.Mutex
	draft  ComposerDraft
	nextID uint64
	subs   map[uint64]func()
}

func newULFakeDraftStore() *ulFakeDraftStore {
	return &ulFakeDraftStore{subs: make(map[uint64]func())}
}

func (s *ulFakeDraftStore) Read() ComposerDraft {
	s.mu.Lock()
	defer s.mu.Unlock()
	return ComposerDraft{
		Value:   slices.Clone(s.draft.Value),
		Unsaved: s.draft.Unsaved,
		Failure: s.draft.Failure,
	}
}

func (s *ulFakeDraftStore) Subscribe(changed func()) func() {
	s.mu.Lock()
	s.nextID++
	id := s.nextID
	s.subs[id] = changed
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		delete(s.subs, id)
		s.mu.Unlock()
	}
}

func (s *ulFakeDraftStore) Edit(value ComposerMessage) {
	s.mu.Lock()
	s.draft.Value = slices.Clone(value)
	subs := make([]func(), 0, len(s.subs))
	for _, fn := range s.subs {
		subs = append(subs, fn)
	}
	s.mu.Unlock()
	for _, fn := range subs {
		fn()
	}
}

type ulHeldUpload struct {
	file     AttachFile
	ctx      context.Context
	progress func(int64)
	reply    chan AttachResult
}

type ulFakeAttach struct {
	mu      sync.Mutex
	mode    string // "pass", "hold", "fail"
	dir     string
	held    []*ulHeldUpload
	heldCh  chan *ulHeldUpload
	aborted []string
	failWhy string
}

func newULFakeAttach(mode, dir string) *ulFakeAttach {
	return &ulFakeAttach{
		mode:    mode,
		dir:     dir,
		heldCh:  make(chan *ulHeldUpload, 16),
		failWhy: "connection lost",
	}
}

func (a *ulFakeAttach) Upload(ctx context.Context, file AttachFile, progress func(sent int64)) (AttachResult, error) {
	a.mu.Lock()
	mode := a.mode
	failWhy := a.failWhy
	dir := a.dir
	a.mu.Unlock()

	if mode == "fail" {
		return AttachResult{Kind: AttachFailed, Why: failWhy}, nil
	}
	if mode == "hold" {
		progress(file.Size * 4 / 10)
		h := &ulHeldUpload{
			file:     file,
			ctx:      ctx,
			progress: progress,
			reply:    make(chan AttachResult, 1),
		}
		a.mu.Lock()
		a.held = append(a.held, h)
		a.mu.Unlock()
		a.heldCh <- h

		select {
		case res := <-h.reply:
			if res.Kind == AttachLanded && dir != "" {
				if err := os.WriteFile(filepath.Join(dir, file.Name), file.Data, 0o600); err != nil {
					return AttachResult{Kind: AttachFailed, Why: err.Error()}, nil
				}
			}
			return res, nil
		case <-ctx.Done():
			a.mu.Lock()
			a.aborted = append(a.aborted, file.Name)
			a.mu.Unlock()
			return AttachResult{}, ctx.Err()
		}
	}

	if dir != "" {
		if err := os.WriteFile(filepath.Join(dir, file.Name), file.Data, 0o600); err != nil {
			return AttachResult{Kind: AttachFailed, Why: err.Error()}, nil
		}
	}
	return AttachResult{
		Kind: AttachLanded,
		Mention: MentionPart{
			Kind:    "mention",
			Type:    "pi.files.file",
			Subject: map[string]any{"name": file.Name},
			Label:   file.Name,
		},
	}, nil
}

func ulWaitCond(t *testing.T, fn func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out: %s", msg)
}

func TestUploadsAttachProgressAndLandIntoDraft(t *testing.T) {
	dir := t.TempDir()
	store := newULFakeDraftStore()
	uploads := NewDraftUploads(store)
	attach := newULFakeAttach("hold", dir)

	data := []byte("png-bytes")
	chips := uploads.Attach([]AttachFile{{Name: "screen.png", Size: 100, Data: data}}, attach)
	if len(chips) != 1 || chips[0].Kind != ChipUpload || chips[0].Label != "screen.png" {
		t.Fatalf("unexpected chips: %+v", chips)
	}
	store.Edit(ComposerMessage{TextSegment("The crash is in "), ChipSegment(chips[0])})

	held := <-attach.heldCh
	ulWaitCond(t, func() bool {
		st, ok := uploads.State(chips[0].ID)
		return ok && st.Kind == UploadStateUploading && st.Sent == 40 && st.Size == 100
	}, "expected 40% progress")

	held.reply <- AttachResult{
		Kind: AttachLanded,
		Mention: MentionPart{
			Kind:    "mention",
			Type:    "pi.files.file",
			Subject: map[string]any{"name": "screen.png"},
			Label:   "screen.png",
		},
	}

	ulWaitCond(t, func() bool {
		val := store.Read().Value
		return len(val) == 2 && val[1].IsChip && val[1].Chip.Kind == ChipMention && val[1].Chip.Label == "screen.png"
	}, "expected upload chip replaced by mention chip in draft")

	written, err := os.ReadFile(filepath.Join(dir, "screen.png"))
	if err != nil || string(written) != "png-bytes" {
		t.Fatalf("expected file written to tempdir, err=%v data=%q", err, string(written))
	}
}

func TestUploadsOverMaxLeftOutAndDismissed(t *testing.T) {
	dir := t.TempDir()
	store := newULFakeDraftStore()
	uploads := NewDraftUploads(store)
	attach := newULFakeAttach("pass", dir)

	chips := uploads.Attach([]AttachFile{
		{Name: "big.zip", Size: AttachMax + 1},
		{Name: "crash.log", Size: 12, Data: []byte("panic at 0x0")},
	}, attach)

	if len(chips) != 1 || chips[0].Label != "crash.log" {
		t.Fatalf("expected only crash.log chip, got %+v", chips)
	}
	store.Edit(ComposerMessage{ChipSegment(chips[0])})

	notices := uploads.Notices()
	if !slices.Equal(notices.LeftOut, []string{"big.zip"}) {
		t.Fatalf("expected LeftOut=[big.zip], got %+v", notices.LeftOut)
	}
	uploads.DismissLeftOut()
	if len(uploads.Notices().LeftOut) != 0 {
		t.Fatalf("expected LeftOut cleared after dismiss")
	}

	ulWaitCond(t, func() bool {
		val := store.Read().Value
		return len(val) == 1 && val[0].IsChip && val[0].Chip.Kind == ChipMention
	}, "expected crash.log landed")
}

func TestUploadsFailBlocksSendAndRetries(t *testing.T) {
	dir := t.TempDir()
	store := newULFakeDraftStore()
	uploads := NewDraftUploads(store)
	attach := newULFakeAttach("fail", dir)

	chips := uploads.Attach([]AttachFile{{Name: "crash.log", Size: 12, Data: []byte("panic")}}, attach)
	msg := ComposerMessage{TextSegment("The crash is in "), ChipSegment(chips[0])}
	store.Edit(msg)

	ulWaitCond(t, func() bool {
		st, ok := uploads.State(chips[0].ID)
		return ok && st.Kind == UploadStateFailed && st.Why == "connection lost"
	}, "expected failed state")

	notices := uploads.Notices()
	if len(notices.Failed) != 1 || notices.Failed[0].Name != "crash.log" || notices.Failed[0].Why != "connection lost" {
		t.Fatalf("unexpected failed notices: %+v", notices)
	}

	uploads.DismissFailed()
	if len(uploads.Notices().Failed) != 0 {
		t.Fatalf("expected failed notice dismissed")
	}
	if status := uploads.Sending(msg); status.Kind != SendingFailed {
		t.Fatalf("expected SendingFailed, got %v", status.Kind)
	}
	// Sending a message with a failed upload brings the failed notice back.
	if len(uploads.Notices().Failed) != 1 {
		t.Fatalf("expected failed notice restored on blocked send")
	}

	attach.mu.Lock()
	attach.mode = "pass"
	attach.mu.Unlock()
	uploads.Retry()

	ulWaitCond(t, func() bool {
		val := store.Read().Value
		return len(val) == 2 && val[1].IsChip && val[1].Chip.Kind == ChipMention
	}, "expected retry to land mention chip")
	if len(uploads.Notices().Failed) != 0 {
		t.Fatalf("expected no failed notices after retry succeeded")
	}
}

func TestUploadsSendingWhileUploadingWaitsThenResolves(t *testing.T) {
	dir := t.TempDir()
	store := newULFakeDraftStore()
	uploads := NewDraftUploads(store)
	attach := newULFakeAttach("hold", dir)

	chips := uploads.Attach([]AttachFile{{Name: "screen.png", Size: 50, Data: []byte("img")}}, attach)
	msg := ComposerMessage{TextSegment("Look at "), ChipSegment(chips[0])}
	// Simulate draft cleared at send time before upload lands.
	store.Edit(msg)
	status := uploads.Sending(msg)
	if status.Kind != SendingWaiting || status.Future == nil {
		t.Fatalf("expected SendingWaiting, got %+v", status)
	}
	store.Edit(ComposerMessage{})

	held := <-attach.heldCh
	if held.ctx.Err() != nil {
		t.Fatalf("sending upload must not be cancelled when draft clears")
	}
	held.reply <- AttachResult{
		Kind: AttachLanded,
		Mention: MentionPart{
			Kind:    "mention",
			Type:    "pi.files.file",
			Subject: map[string]any{"name": "screen.png"},
			Label:   "screen.png",
		},
	}

	resolved, ok, err := status.Future.Wait(context.Background())
	if err != nil || !ok {
		t.Fatalf("Wait failed: ok=%v err=%v", ok, err)
	}
	if len(resolved) != 2 || !resolved[1].IsChip || resolved[1].Chip.Kind != ChipMention || resolved[1].Chip.Label != "screen.png" {
		t.Fatalf("unexpected resolved message: %+v", resolved)
	}
}

func TestUploadsRemovedChipCancelsUpload(t *testing.T) {
	store := newULFakeDraftStore()
	uploads := NewDraftUploads(store)
	attach := newULFakeAttach("hold", "")

	chips := uploads.Attach([]AttachFile{{Name: "crash.log", Size: 20, Data: []byte("log")}}, attach)
	store.Edit(ComposerMessage{ChipSegment(chips[0])})
	<-attach.heldCh

	// Remove chip from draft -> cancels upload.
	store.Edit(ComposerMessage{})
	ulWaitCond(t, func() bool {
		attach.mu.Lock()
		defer attach.mu.Unlock()
		return slices.Equal(attach.aborted, []string{"crash.log"})
	}, "expected upload cancelled when chip removed")

	if _, ok := uploads.State(chips[0].ID); ok {
		t.Fatalf("expected job removed after cancellation")
	}
	if status := uploads.Sending(ComposerMessage{TextSegment("plain")}); status.Kind != SendingReady {
		t.Fatalf("expected SendingReady for plain message, got %v", status.Kind)
	}
}

func TestUploadsSendingWhileUploadingFailsRestoresNotices(t *testing.T) {
	store := newULFakeDraftStore()
	uploads := NewDraftUploads(store)
	attach := newULFakeAttach("hold", "")

	chips := uploads.Attach([]AttachFile{{Name: "a.png", Size: 20, Data: []byte("img")}}, attach)
	msg := ComposerMessage{ChipSegment(chips[0])}
	store.Edit(msg)
	status := uploads.Sending(msg)
	if status.Kind != SendingWaiting {
		t.Fatalf("expected SendingWaiting, got %v", status.Kind)
	}
	store.Edit(ComposerMessage{})

	held := <-attach.heldCh
	held.reply <- AttachResult{Kind: AttachFailed, Why: "disk full"}

	resolved, ok, err := status.Future.Wait(context.Background())
	if err != nil || ok || resolved != nil {
		t.Fatalf("expected failed wait result, got (%+v, %v, %v)", resolved, ok, err)
	}
	notices := uploads.Notices()
	if len(notices.Failed) != 1 || notices.Failed[0].Name != "a.png" || notices.Failed[0].Why != "disk full" {
		t.Fatalf("expected failed notice restored after sending upload failed, got %+v", notices)
	}
}
