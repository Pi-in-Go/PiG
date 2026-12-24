// SPDX-License-Identifier: MIT

package terminals

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// hookVT runs onWrite in the middle of each write.
type hookVT struct {
	VtTerminal
	log     string
	onWrite func(data string)
}

func (v *hookVT) Write(data []byte) {
	if len(data) > 0 {
		v.log += string(data)
		v.onWrite(string(data))
	}
}

type hookGhostty struct{ vt *hookVT }

func (g hookGhostty) NewTerminal(opts TerminalOptions) VtTerminal {
	g.vt.VtTerminal = PureGoGhostty{}.NewTerminal(opts)
	return g.vt
}

// Output that arrives while the output held during an attach is applied must wait its turn: ahead of it, it makes
// RunningTerminal drop the rest of the held output as already seen.
func TestEarlyOutputKeepsItsOrder(t *testing.T) {
	vt := &hookVT{}
	running := NewRunningTerminal(viewerTestRow(), TerminalSize{Cols: 80, Rows: 24}, hookGhostty{vt}, nil)
	defer running.Close()
	early := newEarlyBuffer(running)
	early.onData([]byte("a"), 0)
	early.onData([]byte("b"), 1)
	vt.onWrite = func(data string) {
		if data == "a" {
			delivered := make(chan struct{})
			go func() {
				defer close(delivered)
				early.onData([]byte("c"), 2)
			}()
			<-delivered
		}
	}
	early.flush()
	early.onData([]byte("d"), 3)
	if vt.log != "abcd" {
		t.Fatalf("screen got %q, want %q", vt.log, "abcd")
	}
}

type hookKept struct {
	KeptTerminals
	onList func()
}

func (k hookKept) List(ctx context.Context, scope string) ([]KeptTerminalInfo, error) {
	k.onList()
	return k.KeptTerminals.List(ctx, scope)
}

// Adopting a kept terminal asks its machine; a rename and an end meanwhile must survive it.
func TestAdoptKeepsConcurrentRowChanges(t *testing.T) {
	env := newTerminalsEnv(t)
	running, err := env.host.Open(Opening{
		Session:  env.session,
		Location: harness.Location{Machine: env.machine, Folder: "/work"},
		Name:     "dev", Opener: things.PersonCaller(string(env.owner)), Cols: 80, Rows: 24,
	})
	if err != nil {
		t.Fatal(err)
	}
	code := 3
	kept, err := env.host.adopt(context.Background(), running, hookKept{env.daemon, func() {
		if err := env.host.Rename(context.Background(), running, "server"); err != nil {
			t.Error(err)
		}
		if err := env.host.ended(running, &code); err != nil {
			t.Error(err)
		}
	}}, env.host.Scope())
	if err != nil || kept == "" {
		t.Fatalf("adopt: %q, %v", kept, err)
	}
	if row := running.Row(); row.Name != "server" || row.Run.Kind != "ended" || row.Kept != kept {
		t.Fatalf("row after adoption: %+v", row)
	}
}

// Input typed while held input is being sent must follow it.
func TestHeldInputGoesBeforeNewInput(t *testing.T) {
	running := NewRunningTerminal(viewerTestRow(), TerminalSize{Cols: 80, Rows: 24}, PureGoGhostty{}, nil)
	defer running.Close()
	running.Write([]byte("one "))
	running.Write([]byte("two "))
	remote := &typingRemote{fakeRemote: newFakeRemote(), during: func() {
		typed := make(chan struct{})
		go func() {
			defer close(typed)
			running.Write([]byte("three"))
		}()
		<-typed
	}}
	running.Attached(remote, Attach{Kind: "continued", Cols: 80, Rows: 24})
	if got := strings.Join(remote.written, ""); got != "one two three" {
		t.Fatalf("program read %q", got)
	}
}

type typingRemote struct {
	*fakeRemote
	during func()
}

func (r *typingRemote) Write(data []byte) {
	r.fakeRemote.Write(data)
	if during := r.during; during != nil {
		r.during = nil
		during()
	}
}

// A terminal closed while its machine answered the attachment must let that attachment go.
func TestAttachmentOfAClosedTerminalIsDropped(t *testing.T) {
	running := NewRunningTerminal(viewerTestRow(), TerminalSize{Cols: 80, Rows: 24}, PureGoGhostty{}, nil)
	running.Close()
	remote := newFakeRemote()
	running.Attached(remote, Attach{Kind: "fresh", Cols: 80, Rows: 24})
	if !remote.detached || running.Attachment() != nil {
		t.Fatalf("detached %v, attachment %v", remote.detached, running.Attachment())
	}
}

// Growing the fallback engine's screen takes lines back from its scrollback; later output must not write through
// them into the lines that stay there.
func TestPureScrollbackSurvivesGrowth(t *testing.T) {
	vt := PureGoGhostty{}.NewTerminal(TerminalOptions{Cols: 8, Rows: 3, Scrollback: 100})
	var want []string
	for i := range 50 {
		want = append(want, fmt.Sprintf("line%d", i))
	}
	vt.Write([]byte(strings.Join(want[:40], "\r\n")))
	vt.Resize(8, 6)
	vt.Write([]byte("\r\n" + strings.Join(want[40:], "\r\n")))
	if got := strings.TrimRight(vt.Text(), "\n"); got != strings.Join(want, "\n") {
		t.Fatalf("text %q", got)
	}
}

// A shorter screen drops blank lines below the cursor first: the prompt stays in view.
func TestPureShrinkKeepsThePrompt(t *testing.T) {
	vt := PureGoGhostty{}.NewTerminal(TerminalOptions{Cols: 8, Rows: 6, Scrollback: 100})
	vt.Write([]byte("one\r\n$ "))
	vt.Resize(8, 3)
	frame := vt.Frame(true)
	if text := frameText(frame); !strings.HasPrefix(text, "one") || !strings.Contains(text, "$") {
		t.Fatalf("screen %q", text)
	}
}

// A combining mark after the last column belongs to that column's character, not to a new line.
func TestPureCombiningMarkAtTheLastColumn(t *testing.T) {
	vt := PureGoGhostty{}.NewTerminal(TerminalOptions{Cols: 3, Rows: 2, Scrollback: 10})
	vt.Write([]byte("abe\u0301"))
	cells := vt.Frame(true).Changed[0].Cells
	if cells[2].Text != "e\u0301" {
		t.Fatalf("cells %+v", cells)
	}
	vt.Write([]byte("\x1b[H界\u0301"))
	if cells = vt.Frame(true).Changed[0].Cells; cells[0].Text != "界\u0301" {
		t.Fatalf("wide cells %+v", cells)
	}
}
