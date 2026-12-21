// Package transcript ports the pure upload-tracking store from apps/p4/plugins/transcript/uploads.ts:
// manages attached file uploads, enforces AttachMax (25 MB), tracks per-chip progress/failure/landed
// mention state, cancels uploads whose chips leave the draft, retries failed uploads, and resolves
// pending sends waiting for in-flight uploads.
package transcript

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"sync"
)

// AttachMax is the largest file that may be attached from the browser (25 MB).
const AttachMax int64 = 25 * 1024 * 1024

// Attach uploads a file and reports byte progress until landed, failed, or cancelled via ctx.
type Attach interface {
	Upload(ctx context.Context, file AttachFile, progress func(sent int64)) (AttachResult, error)
}

// UploadStateKind identifies the current state of an upload chip.
type UploadStateKind string

const (
	UploadStateUploading UploadStateKind = "uploading"
	UploadStateFailed    UploadStateKind = "failed"
	UploadStateLanded    UploadStateKind = "landed"
)

// UploadState describes the progress or outcome of one upload chip.
type UploadState struct {
	Kind    UploadStateKind
	Sent    int64
	Size    int64
	Why     string
	Mention *ComposerChip
}

// FailedUploadNotice describes one failed upload in UploadNotices.
type FailedUploadNotice struct {
	Name string
	Why  string
}

// UploadNotices holds the active upload failure and oversized-file notices for a draft.
type UploadNotices struct {
	Failed  []FailedUploadNotice
	LeftOut []string
}

// SendingKind identifies whether a send's uploads are ready, failed, or waiting.
type SendingKind string

const (
	SendingReady   SendingKind = "ready"
	SendingFailed  SendingKind = "failed"
	SendingWaiting SendingKind = "waiting"
)

// SendingFuture resolves once all uploads a send is waiting on have settled.
type SendingFuture struct {
	done chan struct{}
	msg  ComposerMessage
	ok   bool
}

func (f *SendingFuture) resolve(msg ComposerMessage, ok bool) {
	f.msg = msg
	f.ok = ok
	close(f.done)
}

// Wait blocks until all pending uploads settle or ctx is cancelled.
func (f *SendingFuture) Wait(ctx context.Context) (ComposerMessage, bool, error) {
	select {
	case <-f.done:
		return f.msg, f.ok, nil
	case <-ctx.Done():
		return nil, false, ctx.Err()
	}
}

// SendingStatus is returned by DraftUploads.Sending for an attempted message send.
type SendingStatus struct {
	Kind   SendingKind
	Future *SendingFuture
}

type uploadJob struct {
	chip    ComposerChip
	file    AttachFile
	attach  Attach
	state   UploadState
	ctx     context.Context
	cancel  context.CancelFunc
	settled chan struct{}
	sending bool
}

// DraftUploads manages file uploads associated with one ComposerDraftStore.
type DraftUploads struct {
	store ComposerDraftStore

	mu              sync.Mutex
	jobs            map[string]*uploadJob
	jobOrder        []string
	notices         UploadNotices
	leftOut         []string
	failedDismissed bool
	following       bool

	nextSubID   uint64
	subscribers map[uint64]func()
}

// NewDraftUploads creates a DraftUploads store backed by store.
func NewDraftUploads(store ComposerDraftStore) *DraftUploads {
	return &DraftUploads{
		store:       store,
		jobs:        make(map[string]*uploadJob),
		subscribers: make(map[uint64]func()),
	}
}

// Subscribe registers listener to be invoked when upload state or notices change, returning an unsubscribe func.
func (u *DraftUploads) Subscribe(listener func()) func() {
	u.mu.Lock()
	u.nextSubID++
	id := u.nextSubID
	u.subscribers[id] = listener
	u.mu.Unlock()
	return func() {
		u.mu.Lock()
		delete(u.subscribers, id)
		u.mu.Unlock()
	}
}

// State returns the UploadState for upload chip id, or ok=false if unknown.
func (u *DraftUploads) State(id string) (UploadState, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	job, ok := u.jobs[id]
	if !ok {
		return UploadState{}, false
	}
	return job.state, true
}

// Notices returns a snapshot of the current failed and oversized-file notices.
func (u *DraftUploads) Notices() UploadNotices {
	u.mu.Lock()
	defer u.mu.Unlock()
	return UploadNotices{
		Failed:  slices.Clone(u.notices.Failed),
		LeftOut: slices.Clone(u.notices.LeftOut),
	}
}

// Attach starts uploading files up to AttachMax using attach, returning the UploadChips to insert in order.
// Files larger than AttachMax are left out and recorded in Notices().LeftOut.
func (u *DraftUploads) Attach(files []AttachFile, attach Attach) []ComposerChip {
	var chips []ComposerChip
	var toStart []*uploadJob

	u.mu.Lock()
	for _, file := range files {
		if file.Size > AttachMax {
			u.leftOut = append(u.leftOut, file.Name)
			continue
		}
		chip := ComposerChip{
			Kind:  ChipUpload,
			ID:    ulRandomUUID(),
			Label: file.Name,
		}
		job := &uploadJob{
			chip:   chip,
			file:   file,
			attach: attach,
			state:  UploadState{Kind: UploadStateUploading, Sent: 0, Size: file.Size},
		}
		u.jobs[chip.ID] = job
		u.jobOrder = append(u.jobOrder, chip.ID)
		chips = append(chips, chip)
		toStart = append(toStart, job)
	}
	needFollow := len(chips) > 0 && !u.following
	if needFollow {
		u.following = true
	}
	for _, job := range toStart {
		u.prepareStartLocked(job)
	}
	notify := u.changedLocked()
	u.mu.Unlock()

	if needFollow && u.store != nil {
		u.store.Subscribe(u.follow)
	}
	for _, job := range toStart {
		u.launchJob(job, job.ctx, job.settled)
	}
	for _, fn := range notify {
		fn()
	}
	return chips
}

// Retry restarts every non-sending failed upload in the draft.
func (u *DraftUploads) Retry() {
	type started struct {
		job     *uploadJob
		ctx     context.Context
		settled chan struct{}
	}
	var run []started

	u.mu.Lock()
	for _, id := range u.jobOrder {
		job, ok := u.jobs[id]
		if !ok || job.sending || job.state.Kind != UploadStateFailed {
			continue
		}
		u.prepareStartLocked(job)
		run = append(run, started{job: job, ctx: job.ctx, settled: job.settled})
	}
	notify := u.changedLocked()
	u.mu.Unlock()

	for _, item := range run {
		u.launchJob(item.job, item.ctx, item.settled)
	}
	for _, fn := range notify {
		fn()
	}
}

// DismissFailed hides the failed upload notice without clearing the chips' failed state.
func (u *DraftUploads) DismissFailed() {
	u.mu.Lock()
	u.failedDismissed = true
	notify := u.changedLocked()
	u.mu.Unlock()
	for _, fn := range notify {
		fn()
	}
}

// DismissLeftOut clears the oversized-file notice.
func (u *DraftUploads) DismissLeftOut() {
	u.mu.Lock()
	u.leftOut = nil
	notify := u.changedLocked()
	u.mu.Unlock()
	for _, fn := range notify {
		fn()
	}
}

// Sending inspects message's upload chips: returns SendingReady if none, SendingFailed if any failed,
// or SendingWaiting with a SendingFuture that resolves when all uploading chips settle.
func (u *DraftUploads) Sending(message ComposerMessage) SendingStatus {
	u.mu.Lock()
	var sent []*uploadJob
	for _, seg := range message {
		if !seg.IsChip || seg.Chip.Kind != ChipUpload {
			continue
		}
		if job, ok := u.jobs[seg.Chip.ID]; ok {
			sent = append(sent, job)
		}
	}
	if len(sent) == 0 {
		u.mu.Unlock()
		return SendingStatus{Kind: SendingReady}
	}
	for _, job := range sent {
		if job.state.Kind == UploadStateFailed {
			u.failedDismissed = false
			notify := u.changedLocked()
			u.mu.Unlock()
			for _, fn := range notify {
				fn()
			}
			return SendingStatus{Kind: SendingFailed}
		}
	}
	for _, job := range sent {
		job.sending = true
	}
	u.mu.Unlock()

	future := &SendingFuture{done: make(chan struct{})}
	go u.landedOf(message, sent, future)
	return SendingStatus{Kind: SendingWaiting, Future: future}
}

func (u *DraftUploads) prepareStartLocked(job *uploadJob) {
	ctx, cancel := context.WithCancel(context.Background())
	job.ctx = ctx
	job.cancel = cancel
	job.state = UploadState{Kind: UploadStateUploading, Sent: 0, Size: job.file.Size}
	job.settled = make(chan struct{})
}

func (u *DraftUploads) launchJob(job *uploadJob, ctx context.Context, settled chan struct{}) {
	go func() {
		progress := func(sent int64) {
			u.mu.Lock()
			if ctx.Err() != nil || job.ctx != ctx {
				u.mu.Unlock()
				return
			}
			job.state = UploadState{Kind: UploadStateUploading, Sent: sent, Size: job.file.Size}
			notify := u.subscribersLocked()
			u.mu.Unlock()
			for _, fn := range notify {
				fn()
			}
		}

		res, err := job.attach.Upload(ctx, job.file, progress)

		var replaceMention *ComposerChip
		u.mu.Lock()
		if ctx.Err() != nil || job.ctx != ctx {
			u.mu.Unlock()
			return
		}
		if err != nil {
			res = AttachResult{Kind: AttachFailed, Why: err.Error()}
		}
		var notify []func()
		if res.Kind == AttachFailed {
			job.state = UploadState{Kind: UploadStateFailed, Why: res.Why}
			u.failedDismissed = false
			notify = u.changedLocked()
		} else {
			mention := ComposerChip{
				Kind:    ChipMention,
				ID:      ulRandomUUID(),
				Label:   res.Mention.Label,
				Type:    res.Mention.Type,
				Subject: res.Mention.Subject,
			}
			job.state = UploadState{Kind: UploadStateLanded, Mention: &mention}
			if !job.sending {
				delete(u.jobs, job.chip.ID)
				replaceMention = &mention
				notify = u.changedLocked()
			}
		}
		close(settled)
		u.mu.Unlock()

		if replaceMention != nil && u.store != nil {
			u.replacedInStore(func(chip ComposerChip) (ComposerChip, bool, bool) {
				if chip.ID == job.chip.ID {
					return *replaceMention, true, true
				}
				return chip, true, false
			})
		}
		for _, fn := range notify {
			fn()
		}
	}()
}

func (u *DraftUploads) landedOf(message ComposerMessage, sent []*uploadJob, future *SendingFuture) {
	var tries []chan struct{}
	for {
		u.mu.Lock()
		tries = make([]chan struct{}, len(sent))
		for i, job := range sent {
			tries[i] = job.settled
		}
		u.mu.Unlock()

		for _, ch := range tries {
			<-ch
		}

		u.mu.Lock()
		allSame := true
		for i, job := range sent {
			if job.settled != tries[i] {
				allSame = false
				break
			}
		}
		if allSame {
			break
		}
		u.mu.Unlock()
	}

	mentions := make(map[string]ComposerChip, len(sent))
	for _, job := range sent {
		if job.state.Kind == UploadStateLanded && job.state.Mention != nil {
			mentions[job.chip.ID] = *job.state.Mention
		}
	}
	if len(mentions) < len(sent) {
		for _, job := range sent {
			job.sending = false
		}
		notify := u.changedLocked()
		u.mu.Unlock()
		for _, fn := range notify {
			fn()
		}
		future.resolve(nil, false)
		return
	}

	for _, job := range sent {
		delete(u.jobs, job.chip.ID)
	}
	notify := u.changedLocked()
	u.mu.Unlock()
	for _, fn := range notify {
		fn()
	}

	mapped := make(ComposerMessage, len(message))
	for i, seg := range message {
		if seg.IsChip && seg.Chip.Kind == ChipUpload {
			if mention, ok := mentions[seg.Chip.ID]; ok {
				mapped[i] = ChipSegment(mention)
				continue
			}
		}
		mapped[i] = seg
	}
	future.resolve(mapped, true)
}

func (u *DraftUploads) follow() {
	if u.store == nil {
		return
	}
	value := u.store.Read().Value

	u.mu.Lock()
	if len(u.jobs) == 0 && !slices.ContainsFunc(value, ulIsUploadSeg) {
		u.mu.Unlock()
		return
	}
	shown := make(map[string]struct{})
	stale := false
	for _, seg := range value {
		if !seg.IsChip || seg.Chip.Kind != ChipUpload {
			continue
		}
		shown[seg.Chip.ID] = struct{}{}
		job, ok := u.jobs[seg.Chip.ID]
		if !ok || job.state.Kind == UploadStateLanded {
			stale = true
		}
	}
	gone := false
	for id, job := range maps.Clone(u.jobs) {
		if job.sending {
			continue
		}
		if _, ok := shown[id]; ok {
			continue
		}
		if job.cancel != nil {
			job.cancel()
		}
		delete(u.jobs, id)
		gone = true
	}
	var notify []func()
	if gone {
		notify = u.changedLocked()
	}
	u.mu.Unlock()

	if stale {
		go u.replaceStale()
	}
	for _, fn := range notify {
		fn()
	}
}

func (u *DraftUploads) replaceStale() {
	u.replacedInStore(func(chip ComposerChip) (ComposerChip, bool, bool) {
		u.mu.Lock()
		job, ok := u.jobs[chip.ID]
		if !ok {
			u.mu.Unlock()
			return ComposerChip{}, false, true
		}
		if job.state.Kind != UploadStateLanded || job.state.Mention == nil {
			u.mu.Unlock()
			return chip, true, false
		}
		mention := *job.state.Mention
		delete(u.jobs, chip.ID)
		u.mu.Unlock()
		return mention, true, true
	})
}

func (u *DraftUploads) replacedInStore(replace func(chip ComposerChip) (next ComposerChip, keep bool, changed bool)) {
	if u.store == nil {
		return
	}
	value := u.store.Read().Value
	changes := false
	next := make(ComposerMessage, 0, len(value))
	for _, seg := range value {
		if !seg.IsChip || seg.Chip.Kind != ChipUpload {
			next = append(next, seg)
			continue
		}
		replacement, keep, changed := replace(seg.Chip)
		if !changed {
			next = append(next, seg)
			continue
		}
		changes = true
		if keep {
			next = append(next, ChipSegment(replacement))
		}
	}
	if changes {
		u.store.Edit(next)
	}
}

func (u *DraftUploads) changedLocked() []func() {
	var failed []FailedUploadNotice
	if !u.failedDismissed {
		for _, id := range u.jobOrder {
			job, ok := u.jobs[id]
			if !ok || job.sending || job.state.Kind != UploadStateFailed {
				continue
			}
			failed = append(failed, FailedUploadNotice{Name: job.chip.Label, Why: job.state.Why})
		}
	}
	if len(failed) == 0 && len(u.leftOut) == 0 {
		u.notices = UploadNotices{}
	} else {
		u.notices = UploadNotices{
			Failed:  failed,
			LeftOut: slices.Clone(u.leftOut),
		}
	}
	return u.subscribersLocked()
}

func (u *DraftUploads) subscribersLocked() []func() {
	out := make([]func(), 0, len(u.subscribers))
	for _, fn := range u.subscribers {
		out = append(out, fn)
	}
	return out
}

func ulIsUploadSeg(seg ComposerMessageSegment) bool {
	return seg.IsChip && seg.Chip.Kind == ChipUpload
}

func ulRandomUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("upload-%d", len(b))
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	var out [36]byte
	hex.Encode(out[0:8], b[0:4])
	out[8] = '-'
	hex.Encode(out[9:13], b[4:6])
	out[13] = '-'
	hex.Encode(out[14:18], b[6:8])
	out[18] = '-'
	hex.Encode(out[19:23], b[8:10])
	out[23] = '-'
	hex.Encode(out[24:36], b[10:16])
	return string(out[:])
}
