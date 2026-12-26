package base

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// ApplyRecords persists the last settled ApplyRecord in <dataDir>/server/last-apply.json
// with monotonic sequence numbering across restarts and serialized atomic writes
// (apps/p4/src/apply-records.ts:13).
type ApplyRecords struct {
	file   string
	report func(error)

	// Followed publishes each recorded ApplyRecord synchronously (nil before first).
	Followed *FollowedValue[*ApplyRecord]

	mu      sync.Mutex
	seq     int
	closed  bool
	pending *ApplyRecord
	writing bool
	writeCh chan struct{} // closed when current write loop becomes idle
}

// OpenApplyRecords opens the apply records store for dataDir, loading and validating
// <dataDir>/server/last-apply.json if present. Corrupt/invalid files are reported
// via report and treated as no prior record.
func OpenApplyRecords(dataDir string, report func(error)) (*ApplyRecords, error) {
	file := filepath.Join(dataDir, "server", "last-apply.json")
	last := readApplyRecord(file, report)
	seq := 0
	if last != nil {
		seq = last.Seq
	}
	return &ApplyRecords{
		file:     file,
		report:   report,
		Followed: NewFollowedValue(last),
		seq:      seq,
	}, nil
}

// Next returns the next monotonic apply sequence number (1 on first apply).
func (r *ApplyRecords) Next() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	return r.seq
}

// Record publishes record to observers immediately and schedules its atomic
// write to disk. If a newer record is recorded before an older write starts,
// the older write is skipped so disk never regresses.
func (r *ApplyRecords) Record(rec ApplyRecord) {
	copyRec := rec

	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.pending = &copyRec
	if !r.writing {
		r.writing = true
		r.writeCh = make(chan struct{})
		go r.drainWrites()
	}
	r.mu.Unlock()
	r.Followed.Set(&copyRec)
}

// Written blocks until all records passed to Record so far have finished writing
// (or failed and been reported).
func (r *ApplyRecords) Written() {
	r.mu.Lock()
	ch := r.writeCh
	writing := r.writing
	r.mu.Unlock()
	if writing && ch != nil {
		<-ch
	}
}

// Close stops future disk writes and waits for any in-flight write to finish.
func (r *ApplyRecords) Close() {
	r.mu.Lock()
	r.closed = true
	r.pending = nil
	ch := r.writeCh
	writing := r.writing
	r.mu.Unlock()
	if writing && ch != nil {
		<-ch
	}
}

func (r *ApplyRecords) drainWrites() {
	for {
		r.mu.Lock()
		rec := r.pending
		r.pending = nil
		if rec == nil {
			r.writing = false
			close(r.writeCh)
			r.mu.Unlock()
			return
		}
		r.mu.Unlock()

		// Skip if a newer record superseded this one before we started writing.
		if cur := r.Followed.Value(); cur != nil && cur.Seq > rec.Seq {
			continue
		}
		if err := r.writeOne(rec); err != nil && r.report != nil {
			r.report(err)
		}
	}
}

func (r *ApplyRecords) writeOne(rec *ApplyRecord) error {
	if err := os.MkdirAll(filepath.Dir(r.file), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	tmp := r.file + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, r.file); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func readApplyRecord(file string, report func(error)) *ApplyRecord {
	raw, err := os.ReadFile(file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if report != nil {
			report(err)
		}
		return nil
	}
	// Trust boundary: validate JSON structure strictly (apps/p4/src/apply-records.ts:83).
	var check map[string]any
	if err := json.Unmarshal(raw, &check); err != nil {
		if report != nil {
			report(err)
		}
		return nil
	}
	if err := validateApplyRecordJSON(check); err != nil {
		if report != nil {
			report(fmt.Errorf("pig-roam: %s is no apply record: %w", file, err))
		}
		return nil
	}
	var rec ApplyRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		if report != nil {
			report(err)
		}
		return nil
	}
	return &rec
}

func validateApplyRecordJSON(m map[string]any) error {
	if m == nil {
		return errors.New("expected object")
	}
	seqVal, ok := m["seq"].(float64)
	if !ok || seqVal != float64(int(seqVal)) {
		return errors.New("seq must be an integer")
	}
	atVal, ok := m["appliedAt"].(float64)
	if !ok || atVal != float64(int64(atVal)) {
		return errors.New("appliedAt must be an integer")
	}
	if _, ok := m["steps"].([]any); !ok {
		return errors.New("steps must be an array")
	}
	if stopped, exists := m["stopped"]; exists && stopped != nil {
		sm, ok := stopped.(map[string]any)
		if !ok {
			return errors.New("stopped must be null or object")
		}
		if _, ok := sm["step"].(string); !ok {
			return errors.New("stopped.step must be a string")
		}
		if _, ok := sm["lines"].([]any); !ok {
			return errors.New("stopped.lines must be an array")
		}
	}
	if _, ok := m["restartNeeded"].([]any); !ok {
		return errors.New("restartNeeded must be an array")
	}
	comp, ok := m["comparison"].(map[string]any)
	if !ok {
		return errors.New("comparison must be an object")
	}
	kind, _ := comp["kind"].(string)
	if kind != "compared" && kind != "not_compared" {
		return fmt.Errorf("comparison.kind must be compared or not_compared, got %q", kind)
	}
	return nil
}
