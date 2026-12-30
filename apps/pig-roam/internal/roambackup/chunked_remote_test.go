package roambackup

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/next/data"
	chordsync "github.com/Pi-in-Go/PiG/chord/sync"
)

type recordingRelay struct {
	begun     []BeginArgs
	appends   []int
	aborted   []UploadID
	finished  []UploadID
	beginResp *Begun
	appendErr error
}

func (r *recordingRelay) Begin(_ context.Context, args BeginArgs) (Begun, error) {
	r.begun = append(r.begun, args)
	if r.beginResp != nil {
		return *r.beginResp, nil
	}
	return Begun{Kind: "upload", Upload: "u1"}, nil
}

func (r *recordingRelay) Append(_ context.Context, _ UploadID, bytes []byte) error {
	r.appends = append(r.appends, len(bytes))
	return r.appendErr
}

func (r *recordingRelay) Finish(_ context.Context, upload UploadID) (PutResult, error) {
	r.finished = append(r.finished, upload)
	return PutResult{Type: "created"}, nil
}

func (r *recordingRelay) Abort(_ context.Context, upload UploadID) error {
	r.aborted = append(r.aborted, upload)
	return nil
}

type chunkedTestBody struct {
	size  int
	sent  int
	piece int
	errAt int
}

func newChunkedTestBody(size int) *chunkedTestBody {
	return &chunkedTestBody{size: size, piece: ChunkBytes / 3, errAt: -1}
}

func (b *chunkedTestBody) Next(context.Context) ([]byte, bool, error) {
	if b.errAt >= 0 && b.sent >= b.errAt {
		return nil, false, errors.New("read failed")
	}
	if b.sent >= b.size {
		return nil, false, nil
	}
	take := min(b.piece, b.size-b.sent)
	b.sent += take
	return make([]byte, take), true, nil
}

func (b *chunkedTestBody) Close() error { return nil }

func newTestChunkedRemote() (*ChunkedRemote, *recordingRelay) {
	relay := &recordingRelay{}
	remote := NewChunkedRemote("s1", func(ctx context.Context, fn func(SessionBackupRemote, context.Context) error) error {
		return fn(relay, ctx)
	})
	return remote, relay
}

// Mirrors apps/p4/plugins/backup/test/chunked-remote.test.ts.
func TestChunkedRemote(t *testing.T) {
	ctx := context.Background()

	t.Run("sends the body in chunks of at most ChunkBytes", func(t *testing.T) {
		remote, asked := newTestChunkedRemote()
		size := 2*ChunkBytes + 5
		res, err := remote.PutBatch(ctx, "s1", 0, 3, "d", newChunkedTestBody(size), chordsync.PutBatchOptions{})
		if err != nil {
			t.Fatalf("PutBatch: %v", err)
		}
		if res.Type != chordsync.PutCreated {
			t.Fatalf("result = %+v, want created", res)
		}
		wantBegun := []BeginArgs{{After: 0, To: 3}}
		if !reflect.DeepEqual(asked.begun, wantBegun) {
			t.Fatalf("begun = %+v, want %+v", asked.begun, wantBegun)
		}
		wantAppends := []int{ChunkBytes, ChunkBytes, 5}
		if !reflect.DeepEqual(asked.appends, wantAppends) {
			t.Fatalf("appends = %v, want %v", asked.appends, wantAppends)
		}
	})

	t.Run("begins a copy slot with its copy id and refuses another session's name", func(t *testing.T) {
		remote, asked := newTestChunkedRemote()
		_, err := remote.PutBatch(ctx, "s1.7f3a2c1e", 0, 3, "d", newChunkedTestBody(1), chordsync.PutBatchOptions{Archive: true})
		if err != nil {
			t.Fatalf("PutBatch copy: %v", err)
		}
		wantBegun := []BeginArgs{{After: 0, To: 3, Archive: true, Copy: "7f3a2c1e"}}
		if !reflect.DeepEqual(asked.begun, wantBegun) {
			t.Fatalf("begun = %+v, want %+v", asked.begun, wantBegun)
		}
		for _, other := range []string{"s2", "s10.7f3a2c1e"} {
			_, err := remote.PutBatch(ctx, other, 0, 3, "d", newChunkedTestBody(1), chordsync.PutBatchOptions{})
			if _, ok := data.IsChordErrorCode(err, data.CodeInvalid); !ok {
				t.Fatalf("PutBatch(%q) err = %v, want invalid ChordError", other, err)
			}
		}
		if len(asked.begun) != 1 {
			t.Fatalf("begun calls = %d, want 1", len(asked.begun))
		}
	})

	t.Run("returns immediate result without reading body when begin answers result", func(t *testing.T) {
		remote, asked := newTestChunkedRemote()
		asked.beginResp = &Begun{Kind: "result", Result: &PutResult{Type: "exists", To: 7, Device: "other"}}
		res, err := remote.PutBatch(ctx, "s1", 0, 3, "d", newChunkedTestBody(10), chordsync.PutBatchOptions{})
		if err != nil {
			t.Fatalf("PutBatch: %v", err)
		}
		if res.Type != chordsync.PutExists || res.To != 7 || res.Device != "other" {
			t.Fatalf("res = %+v, want exists to=7 device=other", res)
		}
		if len(asked.appends) != 0 || len(asked.finished) != 0 {
			t.Fatalf("unexpected appends=%v finished=%v", asked.appends, asked.finished)
		}
	})

	t.Run("aborts the upload when reading or appending fails", func(t *testing.T) {
		remote, asked := newTestChunkedRemote()
		asked.appendErr = errors.New("broken pipe")
		_, err := remote.PutBatch(ctx, "s1", 0, 3, "d", newChunkedTestBody(10), chordsync.PutBatchOptions{})
		if err == nil {
			t.Fatal("expected error from failing append")
		}
		if !reflect.DeepEqual(asked.aborted, []UploadID{"u1"}) {
			t.Fatalf("aborted = %v, want [u1]", asked.aborted)
		}
		if len(asked.finished) != 0 {
			t.Fatalf("finish should not be called after abort: %v", asked.finished)
		}
	})
}
