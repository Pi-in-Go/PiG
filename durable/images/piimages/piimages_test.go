package piimages_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pi-in-Go/PiG/durable/images/piimages"
	piimagesnode "github.com/Pi-in-Go/PiG/durable/images/piimages/node"
	"github.com/Pi-in-Go/PiG/durable/tools"
)

func tinyPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Ports packages/durable/test/images-pi-images.test.ts "onDropped" (Pi e0f20e32a8, 53fdc1b580, ERNDL-1340).
func TestPiImagesOnDroppedFiresOncePerIdleBurst(t *testing.T) {
	raw := tinyPNG(t)
	synctest.Test(t, func(t *testing.T) {
		var dropped atomic.Int32
		proc := piimages.CreatePiImages(&piimages.PiImagesOptions{IdleMs: new(50), OnDropped: func() { dropped.Add(1) }})
		prepare := func() {
			t.Helper()
			if got, err := proc.Prepare(t.Context(), raw, "image/png", tools.DEFAULT_IMAGE_LIMITS); err != nil || got == nil || got.Data != tools.ToBase64(raw) {
				t.Fatalf("prepared = %+v, %v", got, err)
			}
		}
		check := func(want int32) {
			t.Helper()
			synctest.Wait()
			if got := dropped.Load(); got != want {
				t.Fatalf("dropped = %d, want %d", got, want)
			}
		}
		prepare()
		time.Sleep(10 * time.Millisecond)
		prepare()
		check(0)
		time.Sleep(49 * time.Millisecond)
		check(0)
		time.Sleep(51 * time.Millisecond)
		check(1)
		prepare()
		time.Sleep(100 * time.Millisecond)
		check(2)
	})
}

// Hold the first real encode at its cancellation check until the next image has joined the burst.
type pausedEncode struct {
	context.Context
	entered chan struct{}
	resume  chan struct{}
}

func (p *pausedEncode) Err() error {
	select {
	case <-p.entered:
	default:
		close(p.entered)
		<-p.resume
	}
	return p.Context.Err()
}

// packages/durable/test/images-pi-images.test.ts:274-324: a failure drops only the instance it used. Waiting images complete on a fresh instance that still has its own idle lifetime.
func TestWaitingImageKeepsItsOwnIdleDropAfterFailure(t *testing.T) {
	raw := tinyPNG(t)
	synctest.Test(t, func(t *testing.T) {
		var drops atomic.Int32
		processor, err := piimagesnode.CreateNodePiImages(&piimagesnode.NodePiImagesOptions{
			Worker: new(false), IdleMs: new(50), OnDropped: func() { drops.Add(1) },
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		first := &pausedEncode{ctx, make(chan struct{}), make(chan struct{})}
		failed := make(chan error, 1)
		go func() {
			limits := tools.DEFAULT_IMAGE_LIMITS
			limits.MaxWidth = 1
			_, err := processor.Prepare(first, raw, "image/png", limits)
			failed <- err
		}()
		<-first.entered
		for range 2 {
			go func() {
				image, err := processor.Prepare(t.Context(), raw, "image/png", tools.DEFAULT_IMAGE_LIMITS)
				if err != nil || image == nil || image.Data != tools.ToBase64(raw) || image.MimeType != "image/png" {
					t.Errorf("waiting image: %+v, %v", image, err)
				}
			}()
		}
		synctest.Wait()
		cancel()
		close(first.resume)
		if err := <-failed; !errors.Is(err, context.Canceled) {
			t.Fatalf("first image: %v, want cancellation", err)
		}
		synctest.Wait()
		time.Sleep(49 * time.Millisecond)
		synctest.Wait()
		if n := drops.Load(); n != 1 {
			t.Errorf("before replacement idle: %d drops, want only the failed instance", n)
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if n := drops.Load(); n != 2 {
			t.Errorf("after replacement idle: %d drops, want the failed instance and its replacement", n)
		}
	})
}

func TestNodePiImagesOnDroppedOnCallingGoroutine(t *testing.T) {
	dropCh := make(chan struct{}, 1)
	workerFalse := false
	zero := 0
	proc, err := piimagesnode.CreateNodePiImages(&piimagesnode.NodePiImagesOptions{
		Worker:    &workerFalse,
		IdleMs:    &zero,
		OnDropped: func() { dropCh <- struct{}{} },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proc.Prepare(context.Background(), tinyPNG(t), "image/png", tools.DEFAULT_IMAGE_LIMITS); err != nil {
		t.Fatal(err)
	}
	select {
	case <-dropCh:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for NodePiImages OnDropped")
	}
}
