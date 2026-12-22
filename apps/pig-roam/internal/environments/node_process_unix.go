//go:build !windows

package environments

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// watchdogScript is the POSIX sh script run by the watchdog process:
// ignores INT/HUP/TERM, tracks +<pgid> and -<pgid> lines on stdin, and on stdin EOF
// SIGKILLs every process group still listed.
// Upstream: apps/p4/plugins/environments/node-process.ts (`WATCHDOG`).
const watchdogScript = `trap '' INT HUP TERM
groups=' '
while IFS= read -r line; do
	case $line in
		+*) groups="$groups${line#+} " ;;
		-*)
			id=${line#-}
			case $groups in *" $id "*) groups="${groups%%" $id "*} ${groups#*" $id "}" ;; esac
			;;
	esac
done
for id in $groups; do kill -9 "-$id" 2>/dev/null; done`

// NodeProcesses manages programs started directly on This device without a pi-env daemon.
// Each program runs in its own process group, watched by a POSIX watchdog shell so a hard-killed
// worker still cleans up its child groups, and all running programs are killed on Close.
// Upstream: apps/p4/plugins/environments/node-process.ts (`NodeProcesses`).
type NodeProcesses struct {
	mu          sync.Mutex
	running     map[*nodeProc]func(processEnding)
	watchdog    *processWatchdog
	closed      bool
	killGroupFn func(pgid int)
}

// NewNodeProcesses creates a NodeProcesses manager.
func NewNodeProcesses() *NodeProcesses {
	return &NodeProcesses{
		running:     make(map[*nodeProc]func(processEnding)),
		watchdog:    newProcessWatchdog(),
		killGroupFn: defaultKillGroup,
	}
}

// Start spawns options.Argv directly (no shell) in cwd with options.Env overlaid on os.Environ().
// Upstream: apps/p4/plugins/environments/node-process.ts (`NodeProcesses.start`).
func (p *NodeProcesses) Start(_ context.Context, cwd string, options MachineProcessOptions) (MachineProcess, error) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, errProcessesClosed
	}
	p.mu.Unlock()

	if len(options.Argv) == 0 {
		return nil, errEmptyArgv
	}

	// No program runs unwatched: if the watchdog cannot start, do not start the program.
	if err := p.watchdog.ensureStarted(); err != nil {
		return nil, err
	}

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, errProcessesClosed
	}
	p.mu.Unlock()

	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		return nil, err
	}
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		return nil, err
	}

	cmd := exec.Command(options.Argv[0], options.Argv[1:]...)
	cmd.Dir = cwd
	cmd.Env = mergeProcessEnv(options.Env)
	cmd.Stdin = stdinR
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	if err := cmd.Start(); err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		_ = stderrR.Close()
		_ = stderrW.Close()
		return nil, err
	}

	// Close the child ends in the parent immediately.
	_ = stdinR.Close()
	_ = stdoutW.Close()
	_ = stderrW.Close()

	pid := cmd.Process.Pid
	p.watchdog.watch(pid)

	p.mu.Lock()
	if p.closed {
		killFn := p.killGroupFn
		p.mu.Unlock()
		killFn(pid)
		p.watchdog.release(pid)
		_ = stdinW.Close()
		_ = stdoutR.Close()
		_ = stderrR.Close()
		_ = cmd.Wait()
		return nil, errProcessesClosed
	}
	proc := p.trackLocked(cmd, pid, stdinW, stdoutR, stderrR, options)
	p.mu.Unlock()

	return proc, nil
}

// Close kills every running program (their Exited returns a lost error), refuses new starts,
// and shuts down the watchdog cleanly.
// Upstream: apps/p4/plugins/environments/node-process.ts (`NodeProcesses.close`).
func (p *NodeProcesses) Close() {
	p.mu.Lock()
	p.closed = true
	enders := make([]func(processEnding), 0, len(p.running))
	for _, end := range p.running {
		enders = append(enders, end)
	}
	p.mu.Unlock()

	for _, end := range enders {
		end(endingLost)
	}
	p.watchdog.close()
}

func (p *NodeProcesses) trackLocked(
	cmd *exec.Cmd,
	pid int,
	stdinW *os.File,
	stdoutR *os.File,
	stderrR *os.File,
	options MachineProcessOptions,
) *nodeProc {
	np := &nodeProc{
		parent:  p,
		cmd:     cmd,
		group:   pid,
		stdinW:  stdinW,
		stdoutR: stdoutR,
		stderrR: stderrR,
		done:    make(chan struct{}),
	}
	p.running[np] = np.end

	var pipesWG sync.WaitGroup
	pipesWG.Add(2)

	go func() {
		defer pipesWG.Done()
		np.readStream(stdoutR, options.OnStdout)
	}()
	go func() {
		defer pipesWG.Done()
		np.readStream(stderrR, options.OnStderr)
	}()

	go func() {
		waitErr := cmd.Wait()
		code := extractExitCode(waitErr, cmd.ProcessState)

		np.mu.Lock()
		np.exited = true
		np.mu.Unlock()

		p.mu.Lock()
		delete(p.running, np)
		p.mu.Unlock()

		// Kill any remaining descendants in its process group; never signal this group again.
		np.killLast()
		np.scheduleDrain()

		pipesWG.Wait()

		np.mu.Lock()
		if np.drainTimer != nil {
			np.drainTimer.Stop()
			np.drainTimer = nil
		}
		why := np.ending
		np.mu.Unlock()

		// Close stdin pipe if still open so no fd leaks.
		np.closeStdinPipe()

		switch why {
		case endingClosed:
			np.exitErr = errProgramClosed
		case endingLost:
			np.exitErr = errProgramLost
		default:
			np.exitCode = code
		}
		close(np.done)
	}()

	return np
}

type nodeProc struct {
	parent *NodeProcesses
	cmd    *exec.Cmd

	mu         sync.Mutex
	group      int
	ending     processEnding
	exited     bool
	drainTimer *time.Timer
	pipesLetGo bool

	stdinMu     sync.Mutex
	stdinClosed bool
	stdinW      *os.File

	stdoutR *os.File
	stderrR *os.File

	done     chan struct{}
	exitCode int
	exitErr  error
}

func (np *nodeProc) readStream(r *os.File, cb func([]byte)) {
	buf := make([]byte, 32*1024)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if cb != nil {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				cb(chunk)
			}
			np.mu.Lock()
			if np.exited && !np.pipesLetGo {
				np.resetDrainLocked()
			}
			np.mu.Unlock()
		}
		if err != nil {
			if err != io.EOF {
				// Expected when letGo closes the pipe or process closes its end.
			}
			return
		}
	}
}

func (np *nodeProc) killLast() {
	np.mu.Lock()
	g := np.group
	np.group = 0
	np.mu.Unlock()

	if g == 0 {
		return
	}
	np.parent.mu.Lock()
	killFn := np.parent.killGroupFn
	np.parent.mu.Unlock()

	killFn(g)
	np.parent.watchdog.release(g)
}

func (np *nodeProc) letGo() {
	np.mu.Lock()
	if np.drainTimer != nil {
		np.drainTimer.Stop()
		np.drainTimer = nil
	}
	if np.pipesLetGo {
		np.mu.Unlock()
		return
	}
	np.pipesLetGo = true
	np.mu.Unlock()

	_ = np.stdoutR.Close()
	_ = np.stderrR.Close()
}

func (np *nodeProc) scheduleDrain() {
	np.mu.Lock()
	if !np.pipesLetGo {
		np.resetDrainLocked()
	}
	np.mu.Unlock()
}

func (np *nodeProc) resetDrainLocked() {
	if np.drainTimer != nil {
		np.drainTimer.Stop()
	}
	np.drainTimer = time.AfterFunc(nodeProcessDrainDelay, np.letGo)
}

func (np *nodeProc) closeStdinPipe() {
	np.stdinMu.Lock()
	if !np.stdinClosed {
		np.stdinClosed = true
		_ = np.stdinW.Close()
	}
	np.stdinMu.Unlock()
}

func (np *nodeProc) end(why processEnding) {
	np.mu.Lock()
	if np.ending == endingNone {
		np.ending = why
	}
	np.mu.Unlock()

	np.killLast()

	np.parent.mu.Lock()
	delete(np.parent.running, np)
	np.parent.mu.Unlock()

	np.closeStdinPipe()
	np.letGo()
}

func (np *nodeProc) Write(data []byte) {
	if len(data) == 0 {
		return
	}
	np.stdinMu.Lock()
	defer np.stdinMu.Unlock()
	if np.stdinClosed {
		return
	}
	_, _ = np.stdinW.Write(data)
}

func (np *nodeProc) WriteString(data string) {
	np.Write([]byte(data))
}

func (np *nodeProc) CloseStdin() {
	np.closeStdinPipe()
}

func (np *nodeProc) Close() {
	np.end(endingClosed)
}

func (np *nodeProc) Exited() (int, error) {
	<-np.done
	return np.exitCode, np.exitErr
}

func extractExitCode(waitErr error, state *os.ProcessState) int {
	if state != nil {
		if ws, ok := state.Sys().(syscall.WaitStatus); ok {
			if ws.Signaled() {
				return 128 + int(ws.Signal())
			}
			return ws.ExitStatus()
		}
		return state.ExitCode()
	}
	if waitErr == nil {
		return 0
	}
	return 1
}

func defaultKillGroup(pgid int) {
	if pgid <= 0 {
		return
	}
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
}

// processWatchdog manages the POSIX sh watchdog child process.
// Upstream: apps/p4/plugins/environments/node-process.ts (`Watchdog`).
type processWatchdog struct {
	mu     sync.Mutex
	cmd    *exec.Cmd
	stdinW *os.File
	done   chan struct{}
	groups map[int]struct{}
	closed bool
}

func newProcessWatchdog() *processWatchdog {
	return &processWatchdog{
		groups: make(map[int]struct{}),
	}
}

func (w *processWatchdog) ensureStarted() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return errProcessesClosed
	}
	if w.cmd != nil {
		return nil
	}
	return w.startLocked()
}

func (w *processWatchdog) startLocked() error {
	r, pipeW, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd := exec.Command("sh", "-c", watchdogScript)
	cmd.Stdin = r
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	if err := cmd.Start(); err != nil {
		_ = r.Close()
		_ = pipeW.Close()
		return err
	}
	_ = r.Close()

	done := make(chan struct{})
	w.cmd = cmd
	w.stdinW = pipeW
	w.done = done

	for g := range w.groups {
		_, _ = fmt.Fprintf(pipeW, "+%d\n", g)
	}

	go func() {
		_ = cmd.Wait()
		close(done)

		w.mu.Lock()
		if w.cmd != cmd {
			w.mu.Unlock()
			return
		}
		_ = pipeW.Close()
		w.cmd = nil
		w.stdinW = nil
		w.done = nil
		if !w.closed && len(w.groups) > 0 {
			_ = w.startLocked()
		}
		w.mu.Unlock()
	}()

	return nil
}

func (w *processWatchdog) watch(group int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.groups[group] = struct{}{}
	if w.stdinW != nil {
		_, _ = fmt.Fprintf(w.stdinW, "+%d\n", group)
	}
}

func (w *processWatchdog) release(group int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.groups[group]; ok {
		delete(w.groups, group)
		if w.stdinW != nil {
			_, _ = fmt.Fprintf(w.stdinW, "-%d\n", group)
		}
	}
}

func (w *processWatchdog) close() {
	w.mu.Lock()
	w.closed = true
	pipeW := w.stdinW
	done := w.done
	w.stdinW = nil
	w.mu.Unlock()

	if pipeW != nil {
		_ = pipeW.Close()
	}
	if done != nil {
		<-done
	}
}
