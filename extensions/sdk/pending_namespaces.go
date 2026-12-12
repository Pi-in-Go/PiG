// SPDX-License-Identifier: MIT

package sdk

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

// PendingNamespaceReady is the Go equivalent of upstream PendingNamespace.ready
// (Promise<void>): Done() closes when the namespace stops being pending, and
// Err() returns the failure reason (nil on success).
//
// upstream: types.ts (PendingNamespace)
type PendingNamespaceReady struct {
	done chan struct{}
	once sync.Once
	err  error
}

// NewPendingNamespaceReady creates a pending namespace readiness handle and its
// single-use settle function. Passing nil settles the namespace as ready; a
// non-nil error settles it as failed.
func NewPendingNamespaceReady() (*PendingNamespaceReady, func(error)) {
	r := &PendingNamespaceReady{done: make(chan struct{})}
	return r, func(err error) {
		r.once.Do(func() {
			r.err = err
			close(r.done)
		})
	}
}

// Done returns a channel that is closed once the namespace stops being pending.
func (r *PendingNamespaceReady) Done() <-chan struct{} {
	if r == nil {
		closed := make(chan struct{})
		close(closed)
		return closed
	}
	return r.done
}

// Err returns the error with which the namespace settled, or nil once its tools
// are registered.
func (r *PendingNamespaceReady) Err() error {
	if r == nil {
		return nil
	}
	return r.err
}

// PendingNamespace is a namespace whose tools are still coming, declared with
// [Extension.RegisterPendingNamespace] or [Context.RegisterPendingNamespace].
//
// upstream: types.ts (PendingNamespace)
type PendingNamespace struct {
	ID        string        `json:"id"`
	Namespace ToolNamespace `json:"namespace"`
	wait      func(context.Context) error
}

// Wait blocks until the pending namespace settles or ctx is cancelled.
// It returns nil when the namespace settled successfully, or the failure error.
func (p PendingNamespace) Wait(ctx context.Context) error {
	if p.wait == nil {
		return nil
	}
	return p.wait(ctx)
}

type pendingNamespaceDecl struct {
	namespace ToolNamespace
	ready     *PendingNamespaceReady
}

type pendingNamespaceRegisterArgs struct {
	Namespace ToolNamespace `json:"namespace"`
}

type pendingNamespaceRegisterResult struct {
	ID string `json:"id"`
}

type pendingNamespaceSettleArgs struct {
	ID    string `json:"id"`
	Error string `json:"error,omitempty"`
}

type pendingNamespaceEntryWire struct {
	ID        string        `json:"id"`
	Namespace ToolNamespace `json:"namespace"`
}

type pendingNamespacesResultWire struct {
	Namespaces []pendingNamespaceEntryWire `json:"namespaces"`
}

type pendingNamespaceWaitArgs struct {
	ID string `json:"id"`
}

type pendingNamespaceWaitResult struct {
	Error string `json:"error,omitempty"`
}

// RegisterPendingNamespace declares a tool namespace whose tools are still
// coming until ready settles. Declaring the same name again replaces the
// earlier declaration.
//
// upstream: loader.ts (registerPendingNamespace)
func (e *Extension) RegisterPendingNamespace(namespace ToolNamespace, ready *PendingNamespaceReady) error {
	return e.registerPendingNamespace(nil, namespace, ready)
}

// RegisterPendingNamespace declares a pending tool namespace; see
// [Extension.RegisterPendingNamespace].
func (c Context) RegisterPendingNamespace(namespace ToolNamespace, ready *PendingNamespaceReady) error {
	return c.ext.registerPendingNamespace(&c, namespace, ready)
}

// GetPendingNamespaces returns the namespaces declared with
// [Extension.RegisterPendingNamespace] that have not yet settled.
//
// upstream: loader.ts (getPendingNamespaces)
func (e *Extension) GetPendingNamespaces() ([]PendingNamespace, error) {
	return e.getPendingNamespaces(nil)
}

// GetPendingNamespaces returns the currently pending namespaces; see
// [Extension.GetPendingNamespaces].
func (c Context) GetPendingNamespaces() ([]PendingNamespace, error) {
	return c.ext.getPendingNamespaces(&c)
}

func (e *Extension) registerPendingNamespace(c *Context, namespace ToolNamespace, ready *PendingNamespaceReady) error {
	if namespace.Name == "" {
		return errors.New("pending namespace name is required")
	}
	e.toolMu.Lock()
	conn := e.toolConn
	if conn == nil {
		defer e.toolMu.Unlock()
		decl := pendingNamespaceDecl{namespace: namespace, ready: ready}
		for i := range e.pendingNamespaceDecls {
			if e.pendingNamespaceDecls[i].namespace.Name == namespace.Name {
				e.pendingNamespaceDecls[i] = decl
				return nil
			}
		}
		e.pendingNamespaceDecls = append(e.pendingNamespaceDecls, decl)
		return nil
	}
	e.toolMu.Unlock()
	return e.sendPendingNamespace(c, conn, namespace, ready)
}

func (e *Extension) sendPendingNamespace(c *Context, conn *conn, namespace ToolNamespace, ready *PendingNamespaceReady) error {
	if ready != nil {
		select {
		case <-ready.Done():
			return nil
		default:
		}
	}
	result, err := e.hostCallFor(c, conn, "registerPendingNamespace", pendingNamespaceRegisterArgs{Namespace: namespace})
	if err := callResultError(result, err); err != nil {
		return err
	}
	if result == nil {
		return errors.New("host returned no result for registerPendingNamespace")
	}
	var reg pendingNamespaceRegisterResult
	if err := json.Unmarshal(result.Result, &reg); err != nil {
		return fmt.Errorf("decode registerPendingNamespace reply: %w", err)
	}
	if reg.ID == "" {
		return nil
	}
	go func(id string) {
		<-ready.Done()
		args := pendingNamespaceSettleArgs{ID: id}
		if readyErr := ready.Err(); readyErr != nil {
			args.Error = readyErr.Error()
		}
		_, _ = conn.call("settlePendingNamespace", args)
	}(reg.ID)
	return nil
}

func (e *Extension) getPendingNamespaces(c *Context) ([]PendingNamespace, error) {
	e.toolMu.Lock()
	conn := e.toolConn
	e.toolMu.Unlock()
	if conn == nil {
		return []PendingNamespace{}, nil
	}
	result, err := e.hostCallFor(c, conn, "getPendingNamespaces", nil)
	if err := callResultError(result, err); err != nil {
		return nil, err
	}
	if result == nil {
		return []PendingNamespace{}, nil
	}
	var wire pendingNamespacesResultWire
	if err := json.Unmarshal(result.Result, &wire); err != nil {
		return nil, fmt.Errorf("decode getPendingNamespaces reply: %w", err)
	}
	out := make([]PendingNamespace, 0, len(wire.Namespaces))
	for _, entry := range wire.Namespaces {
		id := entry.ID
		out = append(out, PendingNamespace{
			ID:        id,
			Namespace: entry.Namespace,
			wait: func(ctx context.Context) error {
				if ctx == nil {
					ctx = context.Background()
				}
				type waitOutcome struct {
					res *callResultMsg
					err error
				}
				done := make(chan waitOutcome, 1)
				go func() {
					res, callErr := conn.call("waitPendingNamespace", pendingNamespaceWaitArgs{ID: id})
					done <- waitOutcome{res: res, err: callErr}
				}()
				select {
				case <-ctx.Done():
					return ctx.Err()
				case outcome := <-done:
					if err := callResultError(outcome.res, outcome.err); err != nil {
						return err
					}
					if outcome.res == nil || len(outcome.res.Result) == 0 {
						return nil
					}
					var waitRes pendingNamespaceWaitResult
					if err := json.Unmarshal(outcome.res.Result, &waitRes); err != nil {
						return fmt.Errorf("decode waitPendingNamespace reply: %w", err)
					}
					if waitRes.Error != "" {
						return errors.New(waitRes.Error)
					}
					return nil
				}
			},
		})
	}
	return out, nil
}
