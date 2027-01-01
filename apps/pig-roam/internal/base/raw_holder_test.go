// SPDX-License-Identifier: MIT

package base

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"testing"
)

// A Windows pipe need not buffer writes. Read the complete request before sending even a deliberately malformed or partial reply, as the real holder does.
func answerRawRequest(t *testing.T, path string, reply func(net.Conn) error) {
	t.Helper()
	ln, err := listenRawHolder(path)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			done <- err
			return
		}
		line, err := bufio.NewReader(c).ReadString('\n')
		if err == nil && line != "{}\n" {
			err = fmt.Errorf("unexpected request: %q", line)
		}
		if err == nil {
			err = reply(c)
		}
		done <- errors.Join(err, c.Close())
	}()
	t.Cleanup(func() {
		if err := errors.Join(ln.Close(), <-done); err != nil {
			t.Errorf("raw socket holder %s: %v", path, err)
		}
	})
}
