package plugins

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
)

// windowsLikeNotifier models fsnotify v1.5.4 on Windows: Add/Remove/Close wait synchronously
// on a single backend goroutine that also sends synchronously on unbuffered Events and Errors.
// If the consumer blocks on host.(*Loop)'s mutex while Add runs inside Batch.Section,
// the 3 goroutines deadlock unless Events/Errors are drained independently of Batch.Section.
type windowsLikeNotifier struct {
	events chan fsnotify.Event
	errors chan error
	input  chan func()
	done   chan struct{}

	mu         sync.Mutex
	watched    map[string]struct{}
	closed     bool
	onBeforeOp func(op string, name string, sendEvent func(fsnotify.Event), sendErr func(error))
}

func newWindowsLikeNotifier(onBeforeOp func(op string, name string, sendEvent func(fsnotify.Event), sendErr func(error))) *windowsLikeNotifier {
	n := &windowsLikeNotifier{
		events:     make(chan fsnotify.Event),
		errors:     make(chan error),
		input:      make(chan func()),
		done:       make(chan struct{}),
		watched:    map[string]struct{}{},
		onBeforeOp: onBeforeOp,
	}
	go n.backend()
	return n
}

func (n *windowsLikeNotifier) backend() {
	defer func() {
		close(n.events)
		close(n.errors)
		close(n.done)
	}()
	for fn := range n.input {
		if fn == nil {
			return
		}
		fn()
	}
}

func (n *windowsLikeNotifier) runOp(op, name string, body func()) {
	ack := make(chan struct{})
	n.input <- func() {
		defer close(ack)
		if n.onBeforeOp != nil {
			n.onBeforeOp(
				op,
				name,
				func(ev fsnotify.Event) { n.events <- ev },
				func(err error) { n.errors <- err },
			)
		}
		if body != nil {
			body()
		}
	}
	<-ack
}

func (n *windowsLikeNotifier) Add(name string) error {
	name = filepath.Clean(name)
	n.runOp("add", name, func() {
		n.mu.Lock()
		n.watched[name] = struct{}{}
		n.mu.Unlock()
	})
	return nil
}

func (n *windowsLikeNotifier) Remove(name string) error {
	name = filepath.Clean(name)
	n.runOp("remove", name, func() {
		n.mu.Lock()
		delete(n.watched, name)
		n.mu.Unlock()
	})
	return nil
}

func (n *windowsLikeNotifier) WatchList() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := make([]string, 0, len(n.watched))
	for dir := range n.watched {
		out = append(out, dir)
	}
	return out
}

func (n *windowsLikeNotifier) Close() error {
	n.mu.Lock()
	if n.closed {
		n.mu.Unlock()
		<-n.done
		return nil
	}
	n.closed = true
	n.mu.Unlock()
	n.input <- nil
	<-n.done
	return nil
}

func (n *windowsLikeNotifier) Events() <-chan fsnotify.Event { return n.events }
func (n *windowsLikeNotifier) Errors() <-chan error          { return n.errors }
func (n *windowsLikeNotifier) PartialWatches() bool          { return false }

func TestPluginWatcherAddDoesNotDeadlockOnUnbufferedEvents(t *testing.T) {
	t.Parallel()
	root := realOf(t, tempRoot(t))
	base := realOf(t, tempRoot(t))
	eventFile := filepath.Join(root, "trigger.ts")
	if err := os.WriteFile(eventFile, []byte("export const x = 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	secondDir := filepath.Join(root, "sub")
	if err := os.MkdirAll(secondDir, 0o700); err != nil {
		t.Fatal(err)
	}

	var sendOnce sync.Once
	var fake *windowsLikeNotifier
	makeNotifier := func() (notifier, error) {
		fake = newWindowsLikeNotifier(func(op, name string, sendEvent func(fsnotify.Event), sendErr func(error)) {
			if op != "add" {
				return
			}
			// Deliver an unbuffered event and a benign error while Add waits inside Batch.Section.
			sendOnce.Do(func() {
				sendEvent(fsnotify.Event{Name: eventFile, Op: fsnotify.Write})
				sendErr(fs.ErrNotExist)
			})
		})
		return fake, nil
	}

	done := make(chan *watcherFixture, 1)
	go func() {
		done <- watcherOverNotifier(t, []string{root}, base, makeNotifier)
	}()

	var f *watcherFixture
	select {
	case f = <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("newPluginWatcher deadlocked while Add waited on unbuffered Events/Errors")
	}

	// Now trigger the exact 3-goroutine AB-BA pattern again after startup:
	// hold host.(*Loop) mutex via f.run, push an unbuffered event from the backend while
	// f.watcher.alsoWatch calls Add synchronously.
	liveFile := filepath.Join(secondDir, "live.ts")
	if err := os.WriteFile(liveFile, []byte("export const y = 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	secondDone := make(chan struct{})
	go func() {
		defer close(secondDone)
		f.run(func() {
			// Push an event that readEvents will try to deliver via Batch.Section (blocked on f.run).
			fake.runOp("event", liveFile, func() {
				fake.events <- fsnotify.Event{Name: eventFile, Op: fsnotify.Write}
				fake.errors <- fs.ErrPermission
			})
			// While readEvents is blocked entering Batch.Section, call Add synchronously.
			time.Sleep(10 * time.Millisecond)
			fake.runOp("event", liveFile, func() {
				fake.events <- fsnotify.Event{Name: liveFile, Op: fsnotify.Create}
			})
			_, _ = f.watcher.alsoWatch(filepath.Join(root, "extra"))
		})
	}()

	select {
	case <-secondDone:
	case <-time.After(3 * time.Second):
		t.Fatal("alsoWatch/Add inside Batch.Section deadlocked with unbuffered Events/Errors")
	}

	eventually(t, 3*time.Second, "queued events processed after section released", func() bool {
		return f.marks().Set
	})
}
