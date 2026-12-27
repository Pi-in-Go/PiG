package host

import (
	"context"
	"fmt"
	"sync"
	"time"

	chordctx "github.com/Pi-in-Go/PiG/chord/context"
	"github.com/Pi-in-Go/PiG/telemetry"
)

// Ports packages/chord/src/host/creator-context.ts. An object's context (§6, §8): what it keeps of the context it was
// created under. While its first activation runs, the creator's context without the creator's cancellation, so that
// activation is the creator's work (old work during a reload, its opener's gate waits, the route whose admission made
// it); afterwards only the creator's telemetry, so a long-lived object made under a short-lived call keeps neither that
// call, nor the attempt or object that made it, nor their code.

// creatorContext is the context every attempt of an object runs under, and every context derived from it (an attempt's
// opener, its routines, follows and documents): it answers as its creator's, without the creator's signal, until cut,
// and from then on with the creator's telemetry only (its spans' parent, and the metrics its work counts).
type creatorContext struct {
	mu      sync.RWMutex
	inner   context.Context
	cutDone bool
}

var _ context.Context = (*creatorContext)(nil)

func newCreatorContext(creator context.Context) *creatorContext {
	return &creatorContext{inner: chordctx.WithoutAbortSignal(creator)}
}

// Deadline is none: a creator's cancellation never ends the object.
func (*creatorContext) Deadline() (time.Time, bool) { return time.Time{}, false }

// Done is none: a creator's cancellation never ends the object.
func (*creatorContext) Done() <-chan struct{} { return nil }

// Err is nil: a creator's cancellation never ends the object.
func (*creatorContext) Err() error { return nil }

func (c *creatorContext) Value(key any) any {
	c.mu.RLock()
	inner := c.inner
	c.mu.RUnlock()
	return inner.Value(key)
}

func (c *creatorContext) String() string {
	c.mu.RLock()
	inner := c.inner
	c.mu.RUnlock()
	return fmt.Sprint(inner) + ".Creator"
}

// cut: its object's first activation ended, or the object did: it keeps only its telemetry from now on (once).
func (c *creatorContext) cut() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cutDone {
		return
	}
	c.cutDone = true
	tel := chordctx.Telemetry(c.inner)
	if tel == nil || tel == telemetry.TelemetrySpan(telemetry.NoopTelemetryContext) {
		c.inner = chordctx.Background()
	} else {
		c.inner = chordctx.WithTelemetry(chordctx.Background(), tel)
	}
}
