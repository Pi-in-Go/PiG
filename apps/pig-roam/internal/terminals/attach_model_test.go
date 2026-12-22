// SPDX-License-Identifier: MIT

package terminals

import (
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
)

// The checker drives the shipped RunningTerminal and Viewer through every order in which their operations can
// interleave. Only the engine and the socket are test doubles: the engine's "screen" is the log of what it was
// given, so a page that replays its socket must hold that same log, with no byte missing, repeated or moved past a
// resize. An operation parks before and after each engine call, the points where another goroutine can run between
// two steps of one operation.
//
// An operation that waits for another one's lock is durably blocked inside the bubble, so the controller sees it as
// not runnable until the lock's holder lets it go.
type modelTurns struct {
	mu     sync.Mutex
	parked map[int]chan struct{}
	actors map[string]int // by goroutine: two can run after one turn, when a lock is handed over
	active bool
}

func goroutine() string {
	var buf [64]byte
	return strings.Fields(string(buf[:runtime.Stack(buf[:], false)]))[1]
}

func (m *modelTurns) yield() {
	m.mu.Lock()
	actor, known := m.actors[goroutine()]
	if !m.active || !known {
		m.mu.Unlock()
		return
	}
	gate := make(chan struct{})
	m.parked[actor] = gate
	m.mu.Unlock()
	<-gate
}

type modelEngine struct {
	turns *modelTurns
	bad   *[]string
	made  []*modelVT
}

func (e *modelEngine) NewTerminal(opts TerminalOptions) VtTerminal {
	vt := &modelVT{engine: e, cols: opts.Cols, rows: opts.Rows}
	e.made = append(e.made, vt)
	return vt
}

type modelVT struct {
	VtTerminal // methods the protocol never calls fail loudly
	engine     *modelEngine
	mu         sync.Mutex
	cols, rows int
	log        string
	freed      bool
}

func (v *modelVT) touch(what string) {
	if v.freed {
		*v.engine.bad = append(*v.engine.bad, what+" after free")
	}
}
func (v *modelVT) Cols() int     { v.mu.Lock(); defer v.mu.Unlock(); return v.cols }
func (v *modelVT) Rows() int     { v.mu.Lock(); defer v.mu.Unlock(); return v.rows }
func (v *modelVT) Title() string { return "" }
func (v *modelVT) Write(data []byte) {
	if len(data) == 0 {
		return
	}
	v.engine.turns.yield()
	v.mu.Lock()
	v.touch("write")
	v.log += string(data)
	v.mu.Unlock()
	v.engine.turns.yield()
}
func (v *modelVT) Resize(cols, rows int) {
	v.engine.turns.yield()
	v.mu.Lock()
	v.touch("resize")
	v.cols, v.rows = cols, rows
	v.log += fmt.Sprintf("<%dx%d>", cols, rows)
	v.mu.Unlock()
	v.engine.turns.yield()
}
func (v *modelVT) Snapshot() []byte {
	v.engine.turns.yield()
	v.mu.Lock()
	v.touch("snapshot")
	log := v.log
	v.mu.Unlock()
	v.engine.turns.yield()
	return []byte(log)
}
func (v *modelVT) Free() { v.mu.Lock(); v.freed = true; v.mu.Unlock() }

// modelPage is the browser end of one attach socket.
type modelPage struct {
	log        string
	cols, rows int
	snapshot   bool
	ended      bool
	closed     int
	late       bool
}

func (p *modelPage) IsOpen() bool        { return p.closed == 0 }
func (p *modelPage) BufferedAmount() int { return 0 }
func (p *modelPage) SendText(raw []byte) {
	var m ServerMessage
	if json.Unmarshal(raw, &m) != nil || p.closed != 0 {
		p.late = true
		return
	}
	switch m.Type {
	case "snapshot":
		p.snapshot, p.cols, p.rows = true, m.Cols, m.Rows
	case "size":
		p.cols, p.rows = m.Cols, m.Rows
		p.log += fmt.Sprintf("<%dx%d>", m.Cols, m.Rows)
	case "ended":
		p.ended = true
	}
}
func (p *modelPage) SendBinary(data []byte) {
	if p.closed != 0 {
		p.late = true
		return
	}
	if p.snapshot {
		p.log, p.snapshot = "", false
	}
	p.log += string(data)
}
func (p *modelPage) Close(code int, _ string) {
	if p.closed == 0 {
		p.closed = code
	}
}
func (p *modelPage) Terminate() { p.Close(1006, "") }

type attachModel struct {
	turns   *modelTurns
	engine  *modelEngine
	rt      *RunningTerminal
	pages   []*modelPage
	viewers []*Viewer
	done    []int // operations finished, per actor
	bad     []string
	endLog  string
}

type attachStep func(m *attachModel)

func stepOutput(offset int, text string) attachStep {
	return func(m *attachModel) { m.rt.Output([]byte(text), offset) }
}
func stepStart(i int) attachStep  { return func(m *attachModel) { m.viewers[i].Start() } }
func stepDetach(i int) attachStep { return func(m *attachModel) { m.viewers[i].Stop() } }

// stepBehind puts a viewer past its output window, where only an acknowledgement brings a fresh screen.
func stepBehind(i int) attachStep {
	return func(m *attachModel) {
		v := m.viewers[i]
		v.mu.Lock()
		v.behind = true
		v.mu.Unlock()
	}
}
func stepAck(i int) attachStep {
	return func(m *attachModel) { m.viewers[i].Receive([]byte(`{"type":"ack","bytes":1}`), false) }
}
func stepResize(cols, rows int) attachStep {
	return func(m *attachModel) { m.rt.Resize(cols, rows) }
}
func stepFresh(from int) attachStep {
	return func(m *attachModel) {
		m.rt.Attached(newFakeRemote(), Attach{Kind: "fresh", From: from, LiveFrom: from, Cols: 80, Rows: 24})
	}
}
func stepEnd(m *attachModel) {
	row := viewerTestRow()
	row.Run = TerminalRun{Kind: "ended", At: 2}
	m.rt.End(nil, row)
}
func stepClose(m *attachModel)   { m.rt.Close() }
func stepRelease(m *attachModel) { m.rt.Release() }

type attachScenario struct {
	name    string
	viewers int
	actors  [][]attachStep
}

// run replays schedule (the actor resumed at each turn) and returns the state's key, the actors that can go next
// and any violated invariant.
func (sc attachScenario) run(t *testing.T, schedule []int) (key string, next []int, violation string) {
	synctest.Test(t, func(t *testing.T) {
		m := &attachModel{turns: &modelTurns{parked: map[int]chan struct{}{}, actors: map[string]int{}}, done: make([]int, len(sc.actors))}
		m.engine = &modelEngine{turns: m.turns, bad: &m.bad}
		m.rt = NewRunningTerminal(viewerTestRow(), TerminalSize{Cols: 80, Rows: 24}, m.engine, nil)
		m.rt.Attached(newFakeRemote(), Attach{Kind: "continued", Cols: 80, Rows: 24})
		for range sc.viewers {
			page := &modelPage{}
			m.pages = append(m.pages, page)
			m.viewers = append(m.viewers, NewViewer(page, m.rt))
		}
		m.turns.active = true
		for i, steps := range sc.actors {
			gate := make(chan struct{})
			m.turns.parked[i] = gate
			go func() {
				m.turns.mu.Lock()
				m.turns.actors[goroutine()] = i
				m.turns.mu.Unlock()
				<-gate
				for n, step := range steps {
					step(m)
					m.done[i] = n + 1
					if n+1 < len(steps) {
						m.turns.yield()
					}
				}
			}()
		}
		synctest.Wait()
		resume := func(actor int) {
			gate := m.turns.parked[actor]
			delete(m.turns.parked, actor)
			close(gate)
			synctest.Wait()
		}
		for _, actor := range schedule {
			resume(actor)
		}
		for actor := range sc.actors {
			if m.turns.parked[actor] != nil {
				next = append(next, actor)
			}
		}
		// Waiters take a lock in the order they came: two orders are two states.
		var waiting []int
		for _, actor := range slices.Backward(schedule) {
			if m.turns.parked[actor] == nil && m.done[actor] < len(sc.actors[actor]) && !slices.Contains(waiting, actor) {
				waiting = append(waiting, actor)
			}
		}
		key = m.key() + fmt.Sprint(waiting)
		violation = m.check(sc, len(next) == 0)
		// Let everything finish so that the bubble can end.
		m.turns.mu.Lock()
		m.turns.active = false
		m.turns.mu.Unlock()
		for len(m.turns.parked) > 0 {
			for actor := range sc.actors {
				if m.turns.parked[actor] != nil {
					resume(actor)
					break
				}
			}
		}
		for _, v := range m.viewers {
			v.Stop()
		}
		m.rt.Close()
	})
	return key, next, violation
}

func (m *attachModel) key() string {
	var b strings.Builder
	fmt.Fprint(&b, m.done, m.rt.Next(), m.rt.Closed(), m.rt.Ended(), len(m.engine.made))
	for _, vt := range m.engine.made {
		fmt.Fprint(&b, "|", vt.log, vt.freed)
	}
	for i, p := range m.pages {
		fmt.Fprintf(&b, "|%+v %v %v", *p, m.viewers[i].behind, m.viewers[i].stopped)
	}
	return b.String()
}

func (m *attachModel) check(sc attachScenario, settled bool) string {
	if len(m.bad) > 0 {
		return "engine used after it was freed: " + strings.Join(m.bad, ", ")
	}
	screen := m.engine.made[len(m.engine.made)-1].log
	for i, p := range m.pages {
		if p.late {
			return fmt.Sprintf("page %d was written to after its close", i)
		}
		if !settled {
			continue
		}
		v := m.viewers[i]
		started := p.log != "" || p.cols != 0 || p.closed != 0
		if !started {
			return fmt.Sprintf("page %d never heard from the server", i)
		}
		detached := v.stopped && p.closed == 0 // the page itself left
		switch {
		case p.closed != 0:
			if m.rt.Ended() && p.closed == CloseEnded && !p.ended {
				return fmt.Sprintf("page %d closed without the end", i)
			}
			if p.closed == CloseEnded && p.log != screen {
				return fmt.Sprintf("page %d ended on %q, the program printed %q", i, p.log, screen)
			}
		case detached:
		case m.rt.Closed() || m.rt.Ended():
			return fmt.Sprintf("page %d waits on a terminal that is gone", i)
		case v.behind:
			return fmt.Sprintf("page %d stays behind after its acknowledgement", i)
		case p.log != screen:
			return fmt.Sprintf("page %d shows %q, the program printed %q", i, p.log, screen)
		case p.cols != m.rt.VT().Cols() || p.rows != m.rt.VT().Rows():
			return fmt.Sprintf("page %d is %dx%d, the terminal %dx%d", i, p.cols, p.rows, m.rt.VT().Cols(), m.rt.VT().Rows())
		}
	}
	if m.rt.Closed() && !m.engine.made[len(m.engine.made)-1].freed {
		return "the closed terminal's engine was not freed"
	}
	for _, vt := range m.engine.made[:len(m.engine.made)-1] {
		if !vt.freed {
			return "a replaced engine was not freed"
		}
	}
	return ""
}

func TestAttachProtocolExhaustive(t *testing.T) {
	feed := []attachStep{stepOutput(0, "a"), stepOutput(1, "b")}
	scenarios := []attachScenario{
		{"two pages attach during output", 2, [][]attachStep{feed, {stepStart(0)}, {stepStart(1)}}},
		{"detach during output", 2, [][]attachStep{feed, {stepStart(0), stepDetach(0)}, {stepStart(1)}}},
		{"resizes during attach and output", 1, [][]attachStep{feed, {stepStart(0)}, {stepResize(90, 30)}, {stepResize(70, 20)}}},
		{"the program ends", 2, [][]attachStep{{stepOutput(0, "a"), stepOutput(1, "b"), stepEnd}, {stepStart(0)}, {stepStart(1)}}},
		{"the terminal closes", 2, [][]attachStep{feed, {stepStart(0)}, {stepStart(1)}, {stepClose}}},
		{"the host stops", 1, [][]attachStep{feed, {stepStart(0)}, {stepRelease}, {stepResize(90, 30)}}},
		{"a fresh attachment", 1, [][]attachStep{{stepOutput(0, "a"), stepFresh(0), stepOutput(0, "a"), stepOutput(1, "b")}, {stepStart(0)}, {stepResize(90, 30)}}},
		{"a fresh attachment meets the close", 1, [][]attachStep{{stepOutput(0, "a"), stepFresh(0), stepOutput(0, "a")}, {stepStart(0)}, {stepClose}}},
		{"catching up after the window", 1, [][]attachStep{{stepOutput(0, "a"), stepOutput(1, "b"), stepOutput(2, "c")}, {stepStart(0), stepBehind(0), stepAck(0)}}},
	}
	states, runs := 0, 0
	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			seen := map[string]bool{}
			queue := [][]int{nil}
			for len(queue) > 0 {
				schedule := queue[0]
				queue = queue[1:]
				key, next, violation := sc.run(t, schedule)
				runs++
				if violation != "" {
					t.Fatalf("after schedule %v: %s", schedule, violation)
				}
				key += " parked " + strconv.Itoa(len(next)) + fmt.Sprint(next, progress(schedule, len(sc.actors)))
				if seen[key] {
					continue
				}
				seen[key] = true
				for _, actor := range next {
					queue = append(queue, append(slices.Clone(schedule), actor))
				}
			}
			states += len(seen)
			if len(seen) < 20 {
				t.Fatalf("explored only %d states", len(seen))
			}
		})
	}
	t.Logf("explored %d states in %d schedules", states, runs)
}

// progress counts each actor's turns: two schedules with the same turns and the same observable state have the same
// future.
func progress(schedule []int, actors int) []int {
	turns := make([]int, actors)
	for _, a := range schedule {
		turns[a]++
	}
	return turns
}
