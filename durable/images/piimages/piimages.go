// Package piimages is `@earendil-works/pi-durable/images/pi-images`: an ImageProcessor sharing the exact policy of
// durable/images (encode.go) for tools.CreateCodingTools and durable/images/fit.
//
// Ports packages/durable/src/images/pi-images/index.ts and processor.ts (Pi ERNDL-1340).
package piimages

import (
	"context"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/durable/images"
	"github.com/Pi-in-Go/PiG/durable/tools"
)

// DefaultIdleMs is how long an idle lifetime keeps an instance after the last image unless told otherwise (1 s).
const DefaultIdleMs = 1000

// PiImagesOptions configures CreatePiImages.
type PiImagesOptions struct {
	// IdleMs is how long a burst stays active after its last image before OnDropped fires (default DefaultIdleMs = 1000 ms).
	IdleMs *int
	// OnDropped is called once each time a burst instance is dropped (after IdleMs with no in-flight Prepare,
	// or asynchronously after an error), matching upstream PiImagesOptions.onDropped (Pi ERNDL-1340).
	OnDropped func()
}

// CreatePiImages returns an ImageProcessor following durable/images' shared encode policy.
// Go executes natively without requiring a compiled WebAssembly.Module.
func CreatePiImages(options *PiImagesOptions) tools.ImageProcessor {
	inner := images.CreatePhotonImages()
	if options == nil || options.OnDropped == nil {
		return inner
	}
	idleMs := DefaultIdleMs
	if options.IdleMs != nil {
		idleMs = max(0, *options.IdleMs)
	}
	return &piImagesProcessor{
		inner:     inner,
		idle:      time.Duration(idleMs) * time.Millisecond,
		onDropped: options.OnDropped,
	}
}

type piImagesProcessor struct {
	inner     tools.ImageProcessor
	idle      time.Duration
	onDropped func()

	mu     sync.Mutex
	active int
	latest uint64
	loaded bool
	drop   *time.Timer
}

func (p *piImagesProcessor) Prepare(ctx context.Context, data []byte, mimeType string, limits tools.ImageLimits) (*tools.PreparedImage, error) {
	p.mu.Lock()
	p.active++
	p.latest++
	request := p.latest
	if p.drop != nil {
		p.drop.Stop()
		p.drop = nil
	}
	p.mu.Unlock()

	prepared, err := p.inner.Prepare(ctx, data, mimeType, limits)

	p.mu.Lock()
	p.active--
	// An earlier failure drops its own instance, not the one a waiting image uses next. The callers can resume in a different order from the preparations.
	if request == p.latest {
		p.loaded = err == nil
	}
	if p.active == 0 && p.loaded {
		p.scheduleDropLocked()
	}
	p.mu.Unlock()
	if err != nil {
		// upstream: packages/durable/src/images/pi-images/processor.ts:prepare notifies in a separate task after a failure.
		time.AfterFunc(0, p.onDropped)
	}
	return prepared, err
}

func (p *piImagesProcessor) scheduleDropLocked() {
	request := p.latest
	p.drop = time.AfterFunc(p.idle, func() {
		p.mu.Lock()
		// Stop cannot retract a callback that already began waiting for the lock.
		if request != p.latest {
			p.mu.Unlock()
			return
		}
		p.loaded = false
		p.drop = nil
		p.mu.Unlock()
		p.onDropped()
	})
}
