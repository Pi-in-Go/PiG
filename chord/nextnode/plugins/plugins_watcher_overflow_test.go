// SPDX-License-Identifier: MIT

package plugins

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

// scriptedNotifier is a notifier a case drives: it holds the watches it is asked for and reports the events and errors the case sends.
type scriptedNotifier struct {
	events    chan fsnotify.Event
	errs      chan error
	closeOnce sync.Once
	mu        sync.Mutex
	watches   map[string]struct{}
}

func newScriptedNotifier() *scriptedNotifier {
	return &scriptedNotifier{events: make(chan fsnotify.Event), errs: make(chan error), watches: map[string]struct{}{}}
}

func (n *scriptedNotifier) Add(name string) error {
	n.mu.Lock()
	n.watches[filepath.Clean(name)] = struct{}{}
	n.mu.Unlock()
	return nil
}

func (n *scriptedNotifier) Remove(name string) error {
	n.mu.Lock()
	delete(n.watches, filepath.Clean(name))
	n.mu.Unlock()
	return nil
}

func (n *scriptedNotifier) WatchList() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Collect(maps.Keys(n.watches))
}

func (n *scriptedNotifier) Close() error {
	n.closeOnce.Do(func() {
		close(n.events)
		close(n.errs)
	})
	return nil
}

func (n *scriptedNotifier) Events() <-chan fsnotify.Event { return n.events }
func (n *scriptedNotifier) Errors() <-chan error          { return n.errs }
func (n *scriptedNotifier) PartialWatches() bool          { return false }

// A lost-event notice (the notifier's change buffer overflowed) is not a failed watch: the watcher keeps watching, reads the
// tracked files again and marks the plugins whose used files changed, as Apply's sweep does for a save whose event had not
// reached it. fsnotify v1.5.4 reports an overflow on Windows as a nameless event followed by this error (or ERROR_NOTIFY_ENUM_DIR,
// see watchBackendOverflow), and stops reading that watch; without the recovery a case that waits on the marks alone, as
// example 38's first edit does, waited out its whole timeout.
func TestALostEventNoticeKeepsWatchingAndMarksWhatChanged(t *testing.T) {
	t.Parallel()
	for _, notice := range []struct {
		name string
		err  error
	}{
		{"queue overflow", fsnotify.ErrEventOverflow},
		{"windows short read", errors.New(windowsWatchOverflowMessage)},
	} {
		t.Run(notice.name, func(t *testing.T) {
			t.Parallel()
			root := realOf(t, tempRoot(t))
			base := realOf(t, tempRoot(t))
			if err := os.WriteFile(filepath.Join(base, "config.ts"), []byte("export const name = \"example\";\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			writePlugin(t, root, "a", "@test/a", map[string]string{"worker.ts": "export const a = 1;\n"}, nil)
			fake := newScriptedNotifier()
			f := watcherOverNotifier(t, []string{root}, base, func() (notifier, error) { return fake, nil })
			discovery, err := model.DiscoverPlugins([]model.PluginRoot{{Path: root}}, model.DiscoveryOptions{Kinds: kinds}, background)
			if err != nil {
				t.Fatal(err)
			}
			f.run(func() { f.watcher.know(discovery, f.watcher.discoverySnapshot()) })
			file := filepath.Join(root, "a", "worker.ts")
			hash, ok := model.HashFile(file)
			if !ok {
				t.Fatalf("hash %s", file)
			}
			facet := model.BuiltFacet{Kind: model.BuiltFacetScript, Plugin: "@test/a", Facet: "worker", Inputs: []model.BuildInput{{File: file, Hash: hash}}, Copied: []string{}, Assets: []model.Asset{}}
			f.run(func() {
				since := f.watcher.building()
				f.watcher.built(&facet, since)
			})
			f.forget()

			// An edit whose event is lost with the overflow: the file changed, the notifier reported the overflow and dropped it.
			if err := os.WriteFile(file, []byte("export const a = 2;\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			baseFile := filepath.Join(base, "config.ts")
			if err := os.WriteFile(baseFile, []byte("export const name = \"example 2\";\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			fake.events <- fsnotify.Event{} // the nameless event fsnotify v1.5.4 sends before the overflow report
			fake.errs <- notice.err
			eventually(t, 5*time.Second, `dirty ["@test/a"] and base [config.ts]`, func() bool {
				marks := f.marks()
				return reflect.DeepEqual(marks.Dirty, list("@test/a")) && slices.Equal(marks.Base, []string{baseFile})
			})
			if got := f.failed(); len(got) != 0 {
				t.Fatalf("failures = %v, want none: a lost-event notice is not a failed watch", got)
			}

			// The watch still watches: a later event marks.
			f.forget()
			if err := os.WriteFile(file, []byte("export const a = 3;\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			fake.events <- fsnotify.Event{Name: file, Op: fsnotify.Write}
			eventually(t, 5*time.Second, `dirty ["@test/a"]`, func() bool { return reflect.DeepEqual(f.marks().Dirty, list("@test/a")) })
			if got := f.failed(); len(got) != 0 {
				t.Fatalf("failures = %v, want none after a later event", got)
			}
		})
	}
}
