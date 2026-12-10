// SPDX-License-Identifier: MIT

package host

import (
	"slices"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// Ports packages/chord/test/host/member-demand.test.ts (ERNDL-1476).

type testMemberDemander struct {
	log *[]string
}

func (d testMemberDemander) demand(member string, followed bool) {
	prefix := "-"
	if followed {
		prefix = "+"
	}
	*d.log = append(*d.log, prefix+member)
}

type testDemandOwner struct {
	contract  *contracts.Contract
	demanding memberDemander
	onMoved   func()
	queue     []func()
}

func (o *testDemandOwner) demandContract() *contracts.Contract { return o.contract }
func (o *testDemandOwner) demandAttempt() memberDemander       { return o.demanding }
func (o *testDemandOwner) holdersMoved() {
	if o.onMoved != nil {
		o.onMoved()
	}
}
func (o *testDemandOwner) queueMicrotask(job func()) { o.queue = append(o.queue, job) }
func (o *testDemandOwner) drain() {
	for len(o.queue) > 0 {
		jobs := o.queue
		o.queue = nil
		for _, job := range jobs {
			job()
		}
	}
}

type testDemandHolder struct {
	version int
	members []string
}

func (*testDemandHolder) dependent() *chordObject      { return nil }
func (*testDemandHolder) caller() caller               { return caller{} }
func (h *testDemandHolder) contract() contractRef      { return contractRef{version: h.version} }
func (h *testDemandHolder) contractVersion() int       { return h.version }
func (*testDemandHolder) listed() bool                 { return true }
func (*testDemandHolder) retarget()                    {}
func (*testDemandHolder) following() bool              { return false }
func (h *testDemandHolder) followedMembers() []string  { return h.members }
func (*testDemandHolder) moved()                       {}
func (*testDemandHolder) queriesChanged(QueriesChange) {}
func (*testDemandHolder) end(*data.ChordError)         {}
func (*testDemandHolder) removed(removal)              {}

func TestMemberDemandERNDL1476(t *testing.T) {
	t.Parallel()
	v1 := mustContract(contracts.Local("test.demand", contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("n", contracts.Int()),
			contracts.Mem("m", contracts.WhileFollowed(contracts.Int())),
		},
	}))
	v2 := mustContract(contracts.Evolve(v1, func(e *contracts.LocalEditor) *contracts.LocalEditor {
		return e.State("n", contracts.WhileFollowed(contracts.Int()))
	}))

	newInst := func() (demandInstance, *replica, *replica, *state.Batch) {
		batch := state.NewBatch(func(state.BatchError) {}, nil)
		m := newReplica(batch, noSnapshot)
		n := newReplica(batch, noSnapshot)
		members := contracts.NewNamedMap[state.DeriveSource](2)
		members.Set("m", m)
		members.Set("n", n)
		return demandInstance{contract: v2, stateMembers: members}, m, n, batch
	}

	t.Run("tells the running attempt each member once at its first holder and once at its last; implied ones too", func(t *testing.T) {
		var log []string
		owner := &testDemandOwner{contract: v2, demanding: testMemberDemander{log: &log}}
		demand := newMemberDemand(owner)
		a := &testDemandHolder{version: 2, members: []string{"m"}}
		b := &testDemandHolder{version: 2, members: []string{"m"}}
		demand.held(a)
		demand.held(b)
		demand.released(a)
		if !slices.Equal(log, []string{"+m"}) {
			t.Fatalf("log = %v, want [+m]", log)
		}
		demand.released(b)
		older := &testDemandHolder{version: 1}
		demand.held(older)
		demand.released(older)
		if !slices.Equal(log, []string{"+m", "-m", "+n", "-n"}) {
			t.Fatalf("log = %v, want [+m -m +n -n]", log)
		}
	})

	t.Run("waits for a declared member's first outcome and tells the holders once it has one", func(t *testing.T) {
		told := 0
		owner := &testDemandOwner{contract: v2, onMoved: func() { told++ }}
		demand := newMemberDemand(owner)
		declaring := &testDemandHolder{version: 2, members: []string{"m"}}
		demand.held(declaring)
		inst, m, _, batch := newInst()
		if demand.hydratedFor(2, inst, []string{"m"}) {
			t.Fatalf("hydratedFor = true before outcome, want false")
		}
		_ = batch.Commit(func() error {
			m.adopt(float64(1), []delta.Op{{"r", float64(1)}}, false)
			return nil
		}, background)
		owner.drain()
		if told != 1 || !demand.hydratedFor(2, inst, []string{"m"}) {
			t.Fatalf("told=%d hydrated=%v, want 1, true", told, demand.hydratedFor(2, inst, []string{"m"}))
		}
		demand.released(declaring)
	})

	t.Run("ends the waits on a detached instance's members silently, and every wait once nothing is demanded", func(t *testing.T) {
		told := 0
		owner := &testDemandOwner{contract: v2, onMoved: func() { told++ }}
		demand := newMemberDemand(owner)
		declaring := &testDemandHolder{version: 1, members: []string{"m"}}
		demand.held(declaring)
		first, firstM, firstN, _ := newInst()
		second, secondM, secondN, _ := newInst()
		if demand.hydratedFor(1, first, []string{"m"}) {
			t.Fatalf("hydratedFor(first) = true, want false")
		}
		if demand.hydratedFor(1, second, []string{"m"}) {
			t.Fatalf("hydratedFor(second) = true, want false")
		}
		demand.instanceDetached(first)
		if firstM.DependentSet().Len() != 0 || firstN.DependentSet().Len() != 0 || secondM.DependentSet().Len() != 1 {
			t.Fatalf("dependents = (%d, %d, %d), want (0, 0, 1)", firstM.DependentSet().Len(), firstN.DependentSet().Len(), secondM.DependentSet().Len())
		}
		demand.released(declaring)
		if secondM.DependentSet().Len() != 0 || secondN.DependentSet().Len() != 0 {
			t.Fatalf("second dependents after release = (%d, %d), want (0, 0)", secondM.DependentSet().Len(), secondN.DependentSet().Len())
		}
		owner.drain()
		if told != 0 {
			t.Fatalf("told = %d, want 0", told)
		}
	})
}
