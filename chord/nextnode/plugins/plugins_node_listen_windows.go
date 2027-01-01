//go:build windows

package plugins

import (
	"crypto/rand"
	"net"

	"github.com/Pi-in-Go/PiG/internal/chord/winpipe"
)

// RemoveSocketDirsOf has nothing to remove on Windows: a named pipe leaves no directory behind.
func RemoveSocketDirsOf(string, string) {}

// listenNode listens for the connections of a Node subprocess (the channel's, and later the one of its worker thread, when the
// host needs synchronous callbacks) and returns the address it connects to. Node's net module treats every path on Windows as a
// named pipe and cannot reach an AF_UNIX socket, so the address is a named pipe with an unguessable name that only the current
// user can open; the listener accepts each connection on a pipe instance of its own.
func listenNode() (listener net.Listener, address string, cleanup func(), err error) {
	address = `\\.\pipe\chord-plugins-` + rand.Text()
	listener, err = winpipe.Listen(address)
	if err != nil {
		return nil, "", nil, err
	}
	return listener, address, func() {}, nil
}
