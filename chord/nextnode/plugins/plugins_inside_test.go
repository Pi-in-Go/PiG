package plugins

import (
	"testing"

	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

// Ports packages/chord/test/node/plugins/discover.test.ts (`inside` / `within`, ERNDL-1588):
// a `..` component leaves a directory, a name starting with `..` (`..generated`, `...`) does not.
func TestInsideIsAPathUnderADirectoryIncludingDotDotNames(t *testing.T) {
	t.Parallel()
	for _, each := range []struct {
		dir, path string
		want      bool
	}{
		{"/a/b", "/a/b/c", true},
		{"/a/b", "/a/b/c/d.ts", true},
		{"/a/b", "/a/b/..x", true},
		{"/r", "/r/a/b.ts", true},
		{"/r", "/r/..generated/page.ts", true},
		{"/r", "/r/...", true},
		{"/a/b", "/a/b", false},
		{"/r", "/r", false},
		{"/r", "/r/", false},
		{"/r", "/", false},
		{"/r", "/r2/a.ts", false},
		{"/r/a", "/r/b/c.ts", false},
		{"/a/b", "/a/c", false},
		{"/a/b", "/a", false},
		{"/a/b", "/a/b/../c", false},
		{"/a/b", "/a/b/..", false},
		{"/a/b", "/a/b/sub/../..gen", true},
	} {
		if got := model.Inside(each.dir, each.path); got != each.want {
			t.Errorf("model.Inside(%q, %q) = %v, want %v", each.dir, each.path, got, each.want)
		}
	}
}
