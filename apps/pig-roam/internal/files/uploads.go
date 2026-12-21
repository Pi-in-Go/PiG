package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"

	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// Upload state machine and send abstraction ported from:
// - apps/p4/plugins/files/uploads.ts
// - apps/p4/plugins/files/send.ts

// UploadStateKind identifies the state of one upload job.
type UploadStateKind string

const (
	UploadChecking UploadStateKind = "checking"
	UploadAsking   UploadStateKind = "asking"
	UploadSending  UploadStateKind = "sending"
	UploadFailed   UploadStateKind = "failed"
)

// UploadState holds the current status of an upload job (uploads.ts:21).
type UploadState struct {
	Kind  UploadStateKind `json:"kind"`
	Sent  int64           `json:"sent,omitempty"`
	Error string          `json:"error,omitempty"`
}

// UploadRecord is the observable metadata of an active or failed upload (uploads.ts:16).
type UploadRecord struct {
	ID     int64       `json:"id"`
	Folder string      `json:"folder"`
	Name   string      `json:"name"`
	Size   int64       `json:"size"`
	State  UploadState `json:"state"`
}

// UploadInput describes a file queued for upload.
type UploadInput struct {
	Name string
	Size int64
	Open func() (io.ReadCloser, error)
}

// SendFailedError records an HTTP upload failure status (send.ts:20).
type SendFailedError struct {
	Status int
}

func (e *SendFailedError) Error() string {
	return fmt.Sprintf("files: an upload answered %d", e.Status)
}

// UploadTargetClient abstracts the Files methods and byte sender needed by UploadManager.
type UploadTargetClient interface {
	Entry(ctx context.Context, folder, name string) (FoundEntry, error)
	SendFile(ctx context.Context, folder, name string, input UploadInput, onProgress func(sent int64)) error
}

type uploadJob struct {
	input  UploadInput
	folder string
	cancel context.CancelFunc
}

// UploadManager manages per-file upload checks, overwrite confirmations, retries, cancellations,
// and strict size limits (FilesUploadMax) (uploads.ts:45).
type UploadManager struct {
	client   UploadTargetClient
	onLanded func(folder string)

	mu      sync.Mutex
	nextID  int64
	order   []int64
	records map[int64]UploadRecord
	jobs    map[int64]*uploadJob
	wg      sync.WaitGroup
}

// NewUploadManager creates an UploadManager.
func NewUploadManager(client UploadTargetClient, onLanded func(folder string)) *UploadManager {
	return &UploadManager{
		client:   client,
		onLanded: onLanded,
		records:  make(map[int64]UploadRecord),
		jobs:     make(map[int64]*uploadJob),
	}
}

// List returns a snapshot of active/failed uploads in insertion order.
func (m *UploadManager) List() []UploadRecord {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]UploadRecord, 0, len(m.order))
	for _, id := range m.order {
		if rec, ok := m.records[id]; ok {
			out = append(out, rec)
		}
	}
	return out
}

// Start queues inputs for upload into folder (uploads.ts:104).
// Files exceeding FilesUploadMax or with invalid names transition immediately to UploadFailed.
func (m *UploadManager) Start(ctx context.Context, inputs []UploadInput, folder string) []int64 {
	ids := make([]int64, 0, len(inputs))
	for _, inp := range inputs {
		m.mu.Lock()
		m.nextID++
		id := m.nextID
		jobCtx, cancel := context.WithCancel(ctx)
		job := &uploadJob{input: inp, folder: folder, cancel: cancel}
		m.jobs[id] = job
		m.order = append(m.order, id)
		m.records[id] = UploadRecord{
			ID:     id,
			Folder: folder,
			Name:   inp.Name,
			Size:   inp.Size,
			State:  UploadState{Kind: UploadChecking},
		}
		m.mu.Unlock()

		ids = append(ids, id)

		if !IsValidFileName(inp.Name) {
			cancel()
			m.setState(id, UploadState{Kind: UploadFailed, Error: EnglishCatalog[MsgUploadFailed]()})
			continue
		}
		if inp.Size < 0 || inp.Size > FilesUploadMax {
			cancel()
			m.setState(id, UploadState{Kind: UploadFailed, Error: EnglishCatalog[MsgTooLarge]()})
			continue
		}
		m.wg.Add(1)
		go func(jobID int64, jCtx context.Context, j *uploadJob) {
			defer m.wg.Done()
			m.check(jCtx, jobID, j)
		}(id, jobCtx, job)
	}
	return ids
}

// Replace proceeds with sending an upload currently in the UploadAsking state (uploads.ts:117).
func (m *UploadManager) Replace(ctx context.Context, id int64) {
	m.mu.Lock()
	rec, ok := m.records[id]
	job := m.jobs[id]
	if !ok || job == nil || rec.State.Kind != UploadAsking {
		m.mu.Unlock()
		return
	}
	jobCtx, cancel := context.WithCancel(ctx)
	job.cancel = cancel
	m.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.send(jobCtx, id, job)
	}()
}

// Retry restarts a failed upload from the entry existence check (uploads.ts:124).
func (m *UploadManager) Retry(ctx context.Context, id int64) {
	m.mu.Lock()
	job := m.jobs[id]
	if job == nil {
		m.mu.Unlock()
		return
	}
	job.cancel()
	jobCtx, cancel := context.WithCancel(ctx)
	job.cancel = cancel
	m.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.check(jobCtx, id, job)
	}()
}

// Cancel aborts an in-flight upload or dismisses a failed one so nothing lands (uploads.ts:135).
func (m *UploadManager) Cancel(id int64) {
	m.mu.Lock()
	if job, ok := m.jobs[id]; ok {
		job.cancel()
		delete(m.jobs, id)
	}
	delete(m.records, id)
	m.mu.Unlock()
}

// Wait blocks until all background upload goroutines settle.
func (m *UploadManager) Wait() {
	m.wg.Wait()
}

// Close cancels all active uploads and waits for cleanup.
func (m *UploadManager) Close() {
	m.mu.Lock()
	for _, job := range m.jobs {
		job.cancel()
	}
	m.jobs = make(map[int64]*uploadJob)
	m.records = make(map[int64]UploadRecord)
	m.mu.Unlock()
	m.wg.Wait()
}

func (m *UploadManager) setState(id int64, st UploadState) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.records[id]
	if !ok {
		return
	}
	rec.State = st
	m.records[id] = rec
}

func (m *UploadManager) finish(id int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.jobs, id)
	delete(m.records, id)
}

func (m *UploadManager) check(ctx context.Context, id int64, job *uploadJob) {
	m.setState(id, UploadState{Kind: UploadChecking})
	found, err := m.client.Entry(ctx, job.folder, job.input.Name)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		m.setState(id, UploadState{Kind: UploadFailed, Error: err.Error()})
		return
	}
	if found.Kind == "absent" {
		m.send(ctx, id, job)
		return
	}
	m.setState(id, UploadState{Kind: UploadAsking})
}

func (m *UploadManager) send(ctx context.Context, id int64, job *uploadJob) {
	m.setState(id, UploadState{Kind: UploadSending, Sent: 0})
	err := m.client.SendFile(ctx, job.folder, job.input.Name, job.input, func(sent int64) {
		if ctx.Err() == nil {
			m.setState(id, UploadState{Kind: UploadSending, Sent: sent})
		}
	})
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		m.setState(id, UploadState{Kind: UploadFailed, Error: formatSendError(err)})
		return
	}
	m.finish(id)
	if m.onLanded != nil {
		m.onLanded(job.folder)
	}
}

func formatSendError(err error) string {
	var sf *SendFailedError
	if errors.As(err, &sf) {
		if sf.Status == http.StatusForbidden {
			return EnglishCatalog[MsgUploadRefused]()
		}
		return EnglishCatalog[MsgUploadFailed]()
	}
	var ce *data.ChordError
	if errors.As(err, &ce) && ce.Code == data.CodeForbidden {
		return EnglishCatalog[MsgUploadRefused]()
	}
	return err.Error()
}
