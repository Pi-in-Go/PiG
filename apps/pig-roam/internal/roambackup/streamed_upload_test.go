package roambackup

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	chordsync "github.com/Pi-in-Go/PiG/chord/sync"
)

// Mirrors apps/p4/plugins/backup/test/streamed-upload.test.ts.
func TestStreamedUpload(t *testing.T) {
	ctx := context.Background()

	t.Run("streams chunks in order, each taken before the next push resolves", func(t *testing.T) {
		var mu sync.Mutex
		var read [][]byte
		upload := NewStreamedUpload("s1", func(body chordsync.SyncBody) (chordsync.PutBatchResult, error) {
			for {
				chunk, ok, err := body.Next(ctx)
				if err != nil {
					return chordsync.PutBatchResult{}, err
				}
				if !ok {
					break
				}
				mu.Lock()
				read = append(read, chunk)
				mu.Unlock()
			}
			return chordsync.PutBatchResult{Type: chordsync.PutCreated}, nil
		})

		if err := upload.Ready(ctx); err != nil {
			t.Fatalf("Ready: %v", err)
		}
		if upload.Answered() {
			t.Fatal("expected answered=false while remote asks for body")
		}
		for _, value := range []byte{1, 2, 3} {
			if err := upload.Push(ctx, []byte{value}); err != nil {
				t.Fatalf("Push(%d): %v", value, err)
			}
			mu.Lock()
			gotLen := len(read)
			mu.Unlock()
			if gotLen != int(value) {
				t.Fatalf("read.length = %d after push %d, want %d", gotLen, value, value)
			}
		}
		res, err := upload.End(ctx)
		if err != nil {
			t.Fatalf("End: %v", err)
		}
		if res.Type != chordsync.PutCreated {
			t.Fatalf("res = %+v, want created", res)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(read) != 3 || read[0][0] != 1 || read[1][0] != 2 || read[2][0] != 3 {
			t.Fatalf("read = %v, want [1 2 3]", read)
		}
	})

	t.Run("a remote that answers without the body is ready at once and answered", func(t *testing.T) {
		upload := NewStreamedUpload("s1", func(_ chordsync.SyncBody) (chordsync.PutBatchResult, error) {
			time.Sleep(20 * time.Millisecond)
			return chordsync.PutBatchResult{Type: chordsync.PutExists, To: 7, Device: "other"}, nil
		})
		if err := upload.Ready(ctx); err != nil {
			t.Fatalf("Ready: %v", err)
		}
		if !upload.Answered() {
			t.Fatal("expected answered=true")
		}
		res, err := upload.Result()
		if err != nil {
			t.Fatalf("Result: %v", err)
		}
		if res.Type != chordsync.PutExists || res.To != 7 || res.Device != "other" {
			t.Fatalf("res = %+v, want exists to=7 device=other", res)
		}
	})

	t.Run("an upload whose worker stops sending is dropped and the remote read fails", func(t *testing.T) {
		var mu sync.Mutex
		var read [][]byte
		upload := NewStreamedUpload("s1", func(body chordsync.SyncBody) (chordsync.PutBatchResult, error) {
			for {
				chunk, ok, err := body.Next(ctx)
				if err != nil {
					return chordsync.PutBatchResult{}, err
				}
				if !ok {
					break
				}
				mu.Lock()
				read = append(read, chunk)
				mu.Unlock()
			}
			return chordsync.PutBatchResult{Type: chordsync.PutCreated}, nil
		})
		if err := upload.Ready(ctx); err != nil {
			t.Fatalf("Ready: %v", err)
		}
		var dropped atomic.Bool
		upload.Watch(func() {
			dropped.Store(true)
			upload.Abort()
		}, 30*time.Millisecond)

		if err := upload.Push(ctx, []byte{1}); err != nil {
			t.Fatalf("Push(1): %v", err)
		}
		_, err := upload.Result()
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "aborted") {
			t.Fatalf("Result err = %v, want error containing 'aborted'", err)
		}
		if !dropped.Load() {
			t.Fatal("expected idle watchdog to fire")
		}
		mu.Lock()
		gotLen := len(read)
		mu.Unlock()
		if gotLen != 1 {
			t.Fatalf("read.length = %d, want 1", gotLen)
		}
	})
}
