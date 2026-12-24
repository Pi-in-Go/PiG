// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"time"
)

const portDialTimeout = 5 * time.Second

// portTunnels are the ports open for forwards whose two ports differ. A forward of a port to itself needs none: it only
// names what listens there.
type portTunnels struct {
	own string // the address PiG Roam itself serves

	mu       sync.Mutex
	closed   bool
	open     map[string]*portTunnel
	problems map[string]string // why a saved forward could not be opened
}

type portTunnel struct {
	ln net.Listener

	mu     sync.Mutex
	target string
	closed bool
	conns  map[net.Conn]struct{}
	wg     sync.WaitGroup
}

func forwardAddress(host string, port int) string { return net.JoinHostPort(host, strconv.Itoa(port)) }

func needsTunnel(rec PortForwardRecord) bool { return rec.LocalPort != rec.TargetPort }

// set makes what is open match rec. It opens a new address before it lets the old one go, so a port that is taken
// changes nothing; undo puts back what was, for when the forward cannot be saved, and keep ends what it replaced.
func (p *portTunnels) set(rec PortForwardRecord) (keep, undo func(), err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, nil, errors.New("server is stopping")
	}
	was := p.open[rec.ID]
	target := forwardAddress(rec.LocalHost, rec.TargetPort)
	if was != nil && needsTunnel(rec) && was.ln.Addr().String() == forwardAddress(rec.LocalHost, rec.LocalPort) {
		before := was.aim(target)
		return func() {}, func() { was.aim(before) }, nil
	}
	var now *portTunnel
	if needsTunnel(rec) {
		ln, err := net.Listen("tcp", forwardAddress(rec.LocalHost, rec.LocalPort))
		if err != nil {
			return nil, nil, err
		}
		now = &portTunnel{ln: ln, target: target, conns: map[net.Conn]struct{}{}}
		now.wg.Go(now.accept)
	}
	problem := p.problems[rec.ID]
	put := func(t *portTunnel, problem string) (closed bool) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.closed {
			return true
		}
		p.putLocked(rec.ID, t, problem)
		return false
	}
	p.putLocked(rec.ID, now, "")
	return was.stop, func() {
		if put(was, problem) {
			was.stop()
		}
		now.stop()
	}, nil
}

func (p *portTunnels) putLocked(id string, t *portTunnel, problem string) {
	if p.open == nil {
		p.open, p.problems = map[string]*portTunnel{}, map[string]string{}
	}
	if delete(p.open, id); t != nil {
		p.open[id] = t
	}
	if delete(p.problems, id); problem != "" {
		p.problems[id] = problem
	}
}

// restore opens the saved forwards when the server starts. One that cannot be opened stays in the list and says why.
func (p *portTunnels) restore(forwards []PortForwardRecord) {
	for _, rec := range forwards {
		err := p.refuseLoop(rec, forwards)
		if err == nil {
			_, _, err = p.set(rec)
		}
		if err != nil {
			p.mu.Lock()
			p.putLocked(rec.ID, nil, err.Error())
			p.mu.Unlock()
		}
	}
}

func (p *portTunnels) state(id string) (open bool, problem string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.open[id] != nil, p.problems[id]
}

func (p *portTunnels) remove(id string) {
	p.mu.Lock()
	t := p.open[id]
	p.putLocked(id, nil, "")
	p.mu.Unlock()
	t.stop()
}

func (p *portTunnels) closeAll() {
	p.mu.Lock()
	p.closed = true
	all := p.open
	p.open = nil
	p.mu.Unlock()
	for _, t := range all {
		t.stop()
	}
}

// aim points the connections to come at another address and gives the one before.
func (t *portTunnel) aim(target string) (before string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	before, t.target = t.target, target
	return before
}

func (t *portTunnel) hold(c net.Conn) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.closed {
		t.conns[c] = struct{}{}
	}
	return !t.closed
}

func (t *portTunnel) drop(c net.Conn) {
	t.mu.Lock()
	delete(t.conns, c)
	t.mu.Unlock()
	_ = c.Close()
}

// stop closes the port and every connection through it. A forward without a tunnel has a nil one.
func (t *portTunnel) stop() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.closed = true
	_ = t.ln.Close()
	for c := range t.conns {
		_ = c.Close()
	}
	t.mu.Unlock()
	t.wg.Wait()
}

func (t *portTunnel) accept() {
	wait := time.Duration(0)
	for {
		conn, err := t.ln.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil { // too many open files, or a caller that left: neither closes the port
			wait = min(max(2*wait, 5*time.Millisecond), time.Second)
			time.Sleep(wait)
			continue
		}
		wait = 0
		t.wg.Go(func() { t.carry(conn) })
	}
}

func (t *portTunnel) carry(client net.Conn) {
	defer t.drop(client)
	if !t.hold(client) {
		return
	}
	t.mu.Lock()
	target := t.target
	t.mu.Unlock()
	server, err := net.DialTimeout("tcp", target, portDialTimeout)
	if err != nil {
		return
	}
	defer t.drop(server)
	if !t.hold(server) {
		return
	}
	// Each side may end its own words and still read the other's.
	pass := func(to, from net.Conn) {
		_, _ = io.Copy(to, from)
		if tcp, ok := to.(*net.TCPConn); ok {
			_ = tcp.CloseWrite()
		}
	}
	var sent sync.WaitGroup
	sent.Go(func() { pass(server, client) })
	pass(client, server)
	sent.Wait()
}

// refuseLoop says why rec would send its connections around in PiG Roam: into the port of another forward, or its own.
func (p *portTunnels) refuseLoop(rec PortForwardRecord, forwards []PortForwardRecord) error {
	if !needsTunnel(rec) {
		return nil
	}
	if _, port, err := net.SplitHostPort(p.own); err == nil && port == strconv.Itoa(rec.TargetPort) {
		return errors.New("the target is PiG Roam itself")
	}
	for _, other := range forwards {
		if other.ID == rec.ID || !needsTunnel(other) {
			continue
		}
		if other.LocalPort == rec.TargetPort || other.TargetPort == rec.LocalPort {
			return fmt.Errorf("port %d is another forward's; forward to what it leads to instead", other.LocalPort)
		}
	}
	return nil
}

// openSavedForwards opens the forwards of the run before, once PiG Roam serves own.
func (s *Server) openSavedForwards(own string) {
	b := s.ensureBatchState()
	b.portsMu.Lock()
	defer b.portsMu.Unlock()
	s.tunnels.own = own
	if _, _, forwards, err := s.loadPortForwardsLocked(); err == nil {
		s.tunnels.restore(forwards)
	}
}

// probeForward asks what a forward leads to, not the port PiG Roam itself holds open.
func (s *Server) probeForward(ctx context.Context, rec PortForwardRecord) (bool, int64, string) {
	port := rec.LocalPort
	if needsTunnel(rec) {
		open, problem := s.tunnels.state(rec.ID)
		if !open {
			if problem == "" {
				problem = "the port is not open"
			}
			return false, 0, problem
		}
		port = rec.TargetPort
	}
	return probeLoopbackPort(ctx, rec.LocalHost, port)
}
