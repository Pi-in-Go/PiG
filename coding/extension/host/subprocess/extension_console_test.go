package subprocess

import (
	"bytes"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

type consoleTerminal func([]byte) (int, error)

func (write consoleTerminal) Write(p []byte) (int, error) { return write(p) }

// An exit that closes the consoles waits for a copy in progress, which would otherwise land after its restore, but not for a terminal that takes nothing.
// What is printed afterwards reaches the log alone.
func TestCloseExtensionConsolesDoesNotWaitForAStuckTerminal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		copying := consoles.copying
		consoles.copying = make(chan struct{}, 1)
		defer func() {
			consoles.copying = copying
			consoles.closed.Store(false)
		}()
		release := make(chan struct{})
		var terminal, log bytes.Buffer
		console := extensionConsole{log: &log, terminal: consoleTerminal(func(p []byte) (int, error) {
			<-release
			return terminal.Write(p)
		})}
		var copies sync.WaitGroup
		copies.Go(func() { _, _ = console.Write([]byte("before")) })
		synctest.Wait()
		closed := make(chan struct{})
		go func() {
			defer close(closed)
			CloseExtensionConsoles()
		}()
		synctest.Wait()
		select {
		case <-closed:
			t.Fatal("closed with a copy in progress")
		default:
		}
		time.Sleep(processWaitDelay)
		synctest.Wait()
		select {
		case <-closed:
		default:
			t.Error("the exit still waits for a terminal that takes nothing")
		}
		close(release)
		copies.Wait()
		<-closed
		_, _ = console.Write([]byte("after"))
		if terminal.String() != "before" || log.String() != "beforeafter" {
			t.Errorf("terminal %q, log %q", terminal.String(), log.String())
		}
	})
}
