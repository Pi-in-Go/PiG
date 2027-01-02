// Ports packages/chord/src/node/plugins/watcher.ts

// SPDX-License-Identifier: MIT

package plugins

import (
	"errors"

	"github.com/fsnotify/fsnotify"
)

// windowsWatchOverflowMessage is the error fsnotify v1.5.4 sends on Windows when ReadDirectoryChangesW's change buffer overflows. That backend has no sentinel for it, sends a nameless event just before it, and re-arms the watch afterwards.
const windowsWatchOverflowMessage = "short read in readEvents()"

// watchOverflow reports whether err is the notifier's lost-event notice rather than a failed watch: fsnotify's overflow sentinel, or the error fsnotify v1.5.4's Windows backend reports when a directory's change buffer overflowed. Such a report loses events but not the watch's place: what the lost events carried is read again (recoverLostEvents), as a change without a filename makes Pi's watcher reload, and the watcher keeps watching.
func watchOverflow(err error) bool {
	//portlint:allow erroridentity fsnotify v1.5.4's Windows backend returns errors.New("short read in readEvents()") with no sentinel, so the message is its only identity
	return errors.Is(err, fsnotify.ErrEventOverflow) || err != nil && err.Error() == windowsWatchOverflowMessage || watchBackendOverflow(err)
}
