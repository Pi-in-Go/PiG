//go:build !pig_strip_node_extensions

package subprocess

import (
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
)

// D20: two real extensions share one Node process and socket. The host reports an extension's error on that extension's receive loop, so an error listener that waits holds up the extension's own frames; the other extension must still get its answer.
func TestNodeCellAnswersWhileASiblingsErrorListenerWaits(t *testing.T) {
	root := t.TempDir()
	h := NewHostWithConfigRoot(root, t.TempDir())
	entered, release := make(chan struct{}), make(chan struct{})
	var once, open sync.Once
	letGo := func() { open.Do(func() { close(release) }) }
	defer letGo()
	runner := inproc.NewRunner(nil, root, h.Runtime())
	runner.AddErrorListener(func(*extension.ExtensionError) {
		once.Do(func() { close(entered) })
		<-release
	})
	loaded := loadSegmentMembers(t, h, root,
		`export default pi => { pi.events.on("boom", () => { throw new Error("boom"); }); pi.registerCommand("flood", {handler: async () => { for (let i = 0; i < 400; i++) pi.events.emit("boom", i); }}); }`,
		`export default pi => pi.registerCommand("ping", {handler: async () => {}});`)
	flood := make(chan error, 1)
	go func() { flood <- loaded[0].Commands["flood"].Handler(t.Context(), "") }()
	select {
	case <-entered:
	case <-time.After(20 * time.Second):
		t.Fatal("the extension's error never reached the listener")
	}
	ping := make(chan error, 1)
	go func() { ping <- loaded[1].Commands["ping"].Handler(t.Context(), "") }()
	select {
	case err := <-ping:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the sibling got no answer while the other extension's error listener waited")
	}
	letGo()
	if err := <-flood; err != nil {
		t.Fatal(err)
	}
}
