package roamsessions

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// How long ago something happened, as session lists show it: its largest whole
// unit, narrow ("2m", "1h", "3d") in the reader's language, kept current by one
// minute clock every shown time shares (its timer runs only while one is shown);
// nothing for a time never seen (`NoTime`).
// Upstream: apps/p4/plugins/sessions/time-ago.ts.

// MinuteMs is the number of milliseconds in one minute (upstream MINUTE = 60_000).
const MinuteMs int64 = 60_000

// Ago formats a duration in milliseconds as its largest whole unit, narrow
// ("0m", "2m", "1h", "3d") in locale. Negative durations and durations under
// one minute format as 0 minutes.
// Upstream: apps/p4/plugins/sessions/time-ago.ts (`ago`).
func Ago(ms int64, locale string) string {
	var minutes int64
	if ms > 0 {
		minutes = ms / MinuteMs
	}
	var count int64
	var unit string
	switch {
	case minutes < 60:
		count = minutes
		unit = "minute"
	case minutes < 24*60:
		count = minutes / 60
		unit = "hour"
	default:
		count = minutes / (24 * 60)
		unit = "day"
	}
	return formatNarrowUnit(count, unit, locale)
}

func formatNarrowUnit(count int64, unit, locale string) string {
	lang := strings.ToLower(strings.TrimSpace(locale))
	if idx := strings.IndexAny(lang, "-_"); idx > 0 {
		lang = lang[:idx]
	}
	switch lang {
	case "de":
		switch unit {
		case "minute":
			return fmt.Sprintf("%d Min.", count)
		case "hour":
			return fmt.Sprintf("%d Std.", count)
		default:
			return fmt.Sprintf("%d T.", count)
		}
	default:
		switch unit {
		case "minute":
			return fmt.Sprintf("%dm", count)
		case "hour":
			return fmt.Sprintf("%dh", count)
		default:
			return fmt.Sprintf("%dd", count)
		}
	}
}

// FormatTimeAgo formats how long ago `at` was relative to `now` in `locale`.
// Returns ("", false) when `at == NoTime` (matching upstream `TimeAgo` returning null).
// Upstream: apps/p4/plugins/sessions/time-ago.ts (`TimeAgo`).
func FormatTimeAgo(at, now EpochMs, locale string) (string, bool) {
	if at == NoTime {
		return "", false
	}
	return Ago(int64(now)-int64(at), locale), true
}

// MinuteClock is a shared clock whose ticker runs only while it has at least
// one subscriber, updating its cached timestamp once per interval.
// Upstream: apps/p4/plugins/sessions/time-ago.ts (`minuteClock`).
type MinuteClock struct {
	nowFn    func() EpochMs
	interval time.Duration

	mu        sync.Mutex
	now       EpochMs
	nextID    uint64
	listeners map[uint64]func()
	stopCh    chan struct{}
	doneCh    chan struct{}
}

// NewMinuteClock constructs a MinuteClock with optional custom clock function
// and tick interval (defaults: time.Now().UnixMilli() and 1 minute).
func NewMinuteClock(nowFn func() EpochMs, interval time.Duration) *MinuteClock {
	if nowFn == nil {
		nowFn = func() EpochMs { return EpochMs(time.Now().UnixMilli()) }
	}
	if interval <= 0 {
		interval = time.Minute
	}
	return &MinuteClock{
		nowFn:     nowFn,
		interval:  interval,
		now:       nowFn(),
		listeners: make(map[uint64]func()),
	}
}

// Read returns the clock's current cached timestamp.
func (c *MinuteClock) Read() EpochMs {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Active reports whether the clock's background ticker is currently running.
func (c *MinuteClock) Active() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stopCh != nil
}

// Subscribe registers listener to be notified on each tick and returns an
// idempotent unsubscribe function. Starting from zero subscribers refreshes
// Read() immediately and starts the ticker; removing the last subscriber stops
// the ticker cleanly.
func (c *MinuteClock) Subscribe(listener func()) func() {
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	c.listeners[id] = listener
	if c.stopCh == nil {
		c.now = c.nowFn()
		stopCh := make(chan struct{})
		doneCh := make(chan struct{})
		c.stopCh = stopCh
		c.doneCh = doneCh
		go c.run(stopCh, doneCh)
	}
	c.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			c.mu.Lock()
			delete(c.listeners, id)
			var stopCh, doneCh chan struct{}
			if len(c.listeners) == 0 && c.stopCh != nil {
				stopCh = c.stopCh
				doneCh = c.doneCh
				c.stopCh = nil
				c.doneCh = nil
			}
			c.mu.Unlock()
			if stopCh != nil {
				close(stopCh)
				<-doneCh
			}
		})
	}
}

func (c *MinuteClock) run(stopCh, doneCh chan struct{}) {
	defer close(doneCh)
	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()
	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			c.mu.Lock()
			c.now = c.nowFn()
			callbacks := make([]func(), 0, len(c.listeners))
			for _, fn := range c.listeners {
				if fn != nil {
					callbacks = append(callbacks, fn)
				}
			}
			c.mu.Unlock()
			for _, fn := range callbacks {
				fn()
			}
		}
	}
}
