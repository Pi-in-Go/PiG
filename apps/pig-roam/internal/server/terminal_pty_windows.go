//go:build windows

package server

import "errors"

const ptySupported = false

var errPTYUnsupported = errors.New("integrated PTY terminal is unsupported on Windows")

type ptyHandle struct {
	shell string
}

func startPTY(cwd string, env []string, cols, rows int) (*ptyHandle, error) {
	return nil, errPTYUnsupported
}

func (p *ptyHandle) Read(b []byte) (int, error)  { return 0, errPTYUnsupported }
func (p *ptyHandle) Write(b []byte) (int, error) { return 0, errPTYUnsupported }
func (p *ptyHandle) Resize(cols, rows int) error { return errPTYUnsupported }
func (p *ptyHandle) Close() error                { return nil }
func (p *ptyHandle) busy() bool                  { return false }
