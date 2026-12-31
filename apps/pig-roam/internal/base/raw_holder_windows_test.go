// SPDX-License-Identifier: MIT

package base

import (
	"bufio"
	"net"
	"time"
)

type provenTestListener struct{ *windowsHeldSocket }

func listenRawHolder(path string) (net.Listener, error) {
	l, err := listenLocalPipe(path)
	if err != nil {
		return nil, err
	}
	return provenTestListener{l}, nil
}

func (l provenTestListener) Close() error   { return l.Release() }
func (l provenTestListener) Addr() net.Addr { return l.ln.Addr() }
func (l provenTestListener) Accept() (net.Conn, error) {
	c, err := l.ln.Accept()
	if err != nil {
		return nil, err
	}
	if err := c.SetDeadline(time.Now().Add(AskTimeout)); err != nil {
		_ = c.Close()
		return nil, err
	}
	if err := l.prove(c, bufio.NewReader(c)); err != nil {
		_ = c.Close()
		return nil, err
	}
	return c, nil
}
