package codingagent

// Ports packages/coding-agent/src/modes/interactive/interactive-mode.ts (handleOpenExternalEditor, toggleToolOutputExpansion).

import (
	"context"
	"errors"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/tui"
)

func (m *InteractiveMode) openExternalEditor(ctx context.Context) {
	m.openExternalEditorBuffer(ctx, m.externalEditorCommand(), m.editor.GetExpandedText(), m.editor.SetText, m.showStatus)
}

// openExternalEditorBuffer hands terminal input and output to the child off the UI loop. Completion returns to the owner loop and only a successful edit replaces the caller's buffer.
// The returned channel closes when that completion has run; it is nil when another child or an extension has the terminal and nothing was started.
func (m *InteractiveMode) openExternalEditorBuffer(ctx context.Context, command, initial string, apply func(string), report func(message string)) <-chan struct{} {
	if m.externalEditorActive {
		return nil
	}
	m.externalEditorActive = true
	// The fullscreen transcript dump replaces the main screen saved when switching modes.
	if m.altScreen != nil {
		m.mainScreenRenderState = nil
	}
	m.stopForExternalEditor()
	ownerCtx := m.runCtx
	if ownerCtx == nil {
		ownerCtx = ctx
	}
	done := make(chan struct{})
	m.backgroundTasks.Go(func() {
		result, runErr := OpenExternalEditor(ctx, initial, command)
		m.runOnMain(ownerCtx, func() {
			defer close(done)
			m.externalEditorActive = false
			if ownerCtx.Err() != nil {
				return
			}
			if err := m.restartAfterChild(); err != nil {
				return
			}
			if runErr == nil && ctx.Err() == nil {
				apply(result)
			}
			var failure *ExternalEditorFailure
			if errors.As(runErr, &failure) && ctx.Err() == nil && report != nil {
				report(failure.Message)
			}
			m.resumeAfterChild()
		})
	})
	return done
}

// RunExternalEditor is Pi's handleOpenExternalEditor for an ExtensionEditorComponent that a Node extension shows: its process has no terminal for the editor
// (D19), so the host hands its own to it. It returns once the TUI has the terminal again. edited is nil unless the editor completed, and failure is the status
// text to show. The end of ctx ends the call, not an editor that has started.
func (u *ExtUIContext) RunExternalEditor(ctx context.Context, command, content string) (edited *string, failure string, err error) {
	if u == nil || u.m == nil {
		return nil, "", errors.New("terminal unavailable for the external editor")
	}
	m := u.m
	// The completion writes these; they are read only after done closed.
	var result *string
	var status string
	var done <-chan struct{}
	if err := m.runOnMainAndWait(ctx, func() error {
		// The editor has the user's terminal and unsaved text, so it runs under the mode's context as PiG's own does. ctx ends with the extension's connection,
		// and an editor killed then leaves its modes on the terminal.
		editorCtx := m.runCtx
		if editorCtx == nil {
			editorCtx = context.WithoutCancel(ctx)
		}
		done = m.openExternalEditorBuffer(editorCtx, command, content,
			func(text string) { result = &text },
			func(message string) { status = message })
		return nil
	}); err != nil {
		return nil, "", err
	}
	if done == nil {
		return nil, "External editor unavailable while the terminal is in use; prompt unchanged", nil
	}
	// An owner loop that ends or leaves for the quit never runs the completion, and the call, detached from any request, would wait for its connection.
	var quit <-chan struct{}
	if !m.servingOwnerLoop.Load() {
		quit = m.quitEnteredChan()
	}
	select {
	case <-done:
		return result, status, nil
	case <-ctx.Done():
		return nil, "", ctx.Err()
	case <-quit:
	case <-m.runEnded.endedCh():
	}
	return nil, "", errOwnerLoopUnavailable
}

// SuspendExtensionTerminal gives a custom component the same terminal handoff as
// an external editor. The caller returns it on tui.start, overlay teardown, or
// connection loss. preserveScreen is tui.stop()'s option of that name. The returned
// tui.start() reads what untaken reports, typed for the owner and never taken, before
// anything still on the terminal, and reports the terminal's size. It asks untaken once
// nothing more goes to the owner. Keys PiG kept during the handoff are handled once the
// call of reply has been answered, ahead of anything read later.
func (u *ExtUIContext) SuspendExtensionTerminal(ctx context.Context, preserveScreen bool) (func(reply context.Context, untaken func() []string) (columns, rows int, err error), error) {
	if u == nil || u.m == nil {
		return nil, errors.New("terminal unavailable for extension handoff")
	}
	m := u.m
	err := m.runOnMainAndWait(ctx, func() error {
		// What extensions wrote before this call goes out before the TUI stops. An event may open a modal, so it runs ahead of the lock and the checks.
		m.remoteEditorEvents.drain()
		unlock, ok := m.extensionTerminal.lockStart()
		if !ok {
			return errors.New("terminal unavailable for extension handoff: PiG is exiting")
		}
		defer unlock()
		// pig additive (D91): a frontend session draws the screen and speaks its own protocol on the input, so there is no terminal to give.
		if m.surface != nil {
			return errors.New("terminal unavailable for extension handoff: a frontend draws the screen")
		}
		if m.externalEditorActive || m.rawRestore == nil {
			return errors.New("terminal unavailable for extension handoff")
		}
		m.externalEditorActive = true
		// Not m.suspended: with the owner's terminal stopped the tty is cooked, and its Ctrl+C ends the process as in Pi, which ignores SIGINT only during Ctrl+Z.
		m.stopForChild(tui.StopOptions{PreserveScreen: preserveScreen, ExitTerminal: true})
		m.extensionTerminal.held.Store(true)
		// A crash while the owner draws skips the take-back.
		tui.SetExitRestoreResets(func(keyboardReset func() string) string {
			if !m.extensionTerminal.pushedAlt.Load() {
				keyboardReset = nil
			}
			return m.extensionTerminal.modes.takeBack(keyboardReset)
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return func(reply context.Context, untaken func() []string) (columns, rows int, err error) {
		// The call that stopped the TUI may already have been cancelled.
		runCtx := m.runCtx
		if runCtx == nil {
			runCtx = context.WithoutCancel(ctx)
		}
		var kept []func()
		err = m.runOnMainAndWait(runCtx, func() error {
			// The exit's stop took the terminal back; nothing starts it again.
			if m.tuiTornDown {
				return nil
			}
			unlock, ok := m.extensionTerminal.lockStart()
			if !ok {
				return nil
			}
			defer unlock()
			keys := m.extensionTerminal.keys
			m.extensionTerminal.keys = nil
			if key := m.externalEditorInput; key != nil {
				keys, m.externalEditorInput = append(keys, key), nil
			}
			if len(keys) > 0 {
				// The reader hands the loop nothing newer until they have been handled (replayKeptKeys).
				m.extensionTerminal.replaying.Add(1)
			}
			m.reclaimExtensionTerminal(untaken)
			m.externalEditorActive = false
			if err := m.restartAfterChild(); err != nil {
				return err
			}
			m.resumeAfterChild()
			terminal := m.tuiInst.Terminal()
			columns, rows = terminal.Columns(), terminal.Rows()
			kept = keys
			return nil
		})
		if err == nil && len(kept) > 0 {
			// Not before the answer: tui.start() blocks the extension's process, which a key may need (session_shutdown of a /reload), and a key may open
			// a modal that lasts as long as the user likes.
			extension.AfterCallerSettles(reply, func() {
				_ = m.postToMain(runCtx, func() { m.replayKeptKeys(kept) })
			})
		}
		// A quit took the terminal back: however the owner loop refused, there is nothing left to give.
		if err != nil && !m.extensionTerminal.held.Load() && m.tuiStopped.Load() {
			err = nil
		}
		return columns, rows, err
	}, nil
}

// WriteExtensionTerminal writes raw output to the terminal for an active custom
// component (Pi's tui.terminal.write). While the TUI runs it writes between
// frames on the owner loop; once stopped it writes straight to the terminal.
func (u *ExtUIContext) WriteExtensionTerminal(data string) {
	if u == nil || u.m == nil {
		return
	}
	u.m.writeForExtension(data)
}

// GetShowHardwareCursor reports whether the host TUI currently shows the
// hardware cursor (Pi's tui.getShowHardwareCursor).
func (u *ExtUIContext) GetShowHardwareCursor() bool {
	if u == nil || u.m == nil {
		return false
	}
	u.m.rendererMu.RLock()
	defer u.m.rendererMu.RUnlock()
	if u.m.tuiInst == nil {
		return false
	}
	return u.m.tuiInst.GetShowHardwareCursor()
}

// SetShowHardwareCursor updates the host TUI's hardware cursor visibility for
// an active custom component (Pi's tui.setShowHardwareCursor).
func (u *ExtUIContext) SetShowHardwareCursor(enabled bool) {
	if u == nil || u.m == nil {
		return
	}
	u.m.postUITask(func() {
		if cursor, ok := u.m.tuiInst.(interface{ SetShowHardwareCursor(bool) }); ok {
			cursor.SetShowHardwareCursor(enabled)
		}
	})
}

// stopForExternalEditor leaves the transcript in terminal scrollback while the external editor
// owns the terminal (upstream modes/interactive/external-editor.ts stopForExternalEditor).
func (m *InteractiveMode) stopForExternalEditor() {
	if m.altScreen == nil || m.surface != nil {
		m.stopForChild(tui.StopOptions{ExitTerminal: true})
		return
	}
	endStop := m.holdTerminalStop()
	// Without a viewport height the fullscreen layout gives the transcript just one row.
	// Render the same children directly, clearing the previous dump on repeated launches.
	m.tuiInst.StopWithOptions(tui.StopOptions{PreserveScreen: true, ExitTerminal: true})
	if term := m.tuiInst.Terminal(); term != nil {
		transcript := tui.NewTuiMainScreen(term, nil, m.opts.AgentDir)
		transcript.SetShowHardwareCursor(m.tuiInst.GetShowHardwareCursor())
		if m.layout != nil {
			for _, child := range m.layout.Children() {
				transcript.Add(child)
			}
		}
		transcript.RenderNow(true)
		transcript.Stop()
	}
	if m.inputReader != nil {
		m.inputReader.pause()
	}
	if m.rawRestore != nil {
		m.rawRestore()
		m.rawRestore = nil
		m.rawDrain = nil
	}
	endStop()
}

// stopForChild transfers both the input reader and the screen on the owner loop.
func (m *InteractiveMode) stopForChild(options tui.StopOptions) {
	endStop := m.holdTerminalStop()
	if m.surface != nil {
		// pig additive (D91): the frontend session keeps its frames while
		// the editor owns the terminal and learns of the handoff.
		m.surface.Suspend()
	} else {
		m.tuiInst.StopWithOptions(options)
	}
	if m.inputReader != nil {
		m.inputReader.pause()
	}
	if m.rawRestore != nil {
		m.rawRestore()
		m.rawRestore = nil
		m.rawDrain = nil
	}
	endStop()
}

func (m *InteractiveMode) restartAfterChild() error {
	restore, drain, err := m.startTerminal(m.altScreen != nil)
	if err != nil {
		m.exitIfDeadTerminal(err)
		m.failInputLoop(err)
		return err
	}
	m.rawRestore = restore
	m.rawDrain = drain
	return nil
}

// resumeAfterChild paints after the caller has applied any edits to the buffer.
func (m *InteractiveMode) resumeAfterChild() {
	if m.surface != nil {
		// pig additive (D91): the frame after the handoff carries
		// only what changed, such as the edited text.
		m.surface.Resume()
	} else {
		m.tuiInst.Start()
		m.tuiInst.RepaintAll()
	}
	if m.inputReader != nil {
		m.inputReader.resume()
	}
	if resume := m.externalEditorInput; resume != nil {
		m.externalEditorInput = nil
		resume()
	}
}

// toggleAllTools flips the global tool expansion state for the whole
// transcript. Mirrors upstream toggleToolOutputExpansion().
func (m *InteractiveMode) toggleAllTools() {
	m.toolMu.Lock()
	expanded := !m.toolsExpanded
	m.toolMu.Unlock()
	m.setAllToolsExpanded(expanded)
}

// setAllToolsExpanded applies changed expansion state to the startup header and every mounted expandable child, not detached tracking-list entries. Extension UI calls share this owner-loop path with the default editor.
// upstream: packages/coding-agent/src/modes/interactive/interactive-mode.ts:setToolsExpanded
func (m *InteractiveMode) setAllToolsExpanded(expanded bool) {
	m.toolMu.Lock()
	if m.toolsExpanded == expanded {
		m.toolMu.Unlock()
		return
	}
	m.toolsExpanded = expanded
	m.builtInHeaderExpanded = expanded
	notify := m.toolsExpandedChanged
	m.toolMu.Unlock()
	// ctx.ui.getToolsExpanded() is replicated state: every extension runtime learns the toggle when it happens.
	if notify != nil {
		notify()
	}
	for _, container := range []*tui.Container{m.loadedResourcesContainer, m.chatContainer, m.pendingMessagesContainer} {
		if container == nil {
			continue
		}
		for _, child := range container.Children() {
			if expandable, ok := child.(interface{ SetExpanded(bool) }); ok {
				expandable.SetExpanded(expanded)
			}
		}
	}
	m.showStatus("Tool output: " + map[bool]string{true: "expanded", false: "collapsed"}[expanded])
}

// rebuildChatFromSession rebuilds the visible conversation from the active
// path-to-leaf messages.

// externalEditorCommand is the settings' externalEditor command (settings-manager.ts getExternalEditorCommand), "" when no settings are loaded.
func (m *InteractiveMode) externalEditorCommand() string {
	if m.opts.SettingsManager == nil {
		return ""
	}
	return m.opts.SettingsManager.GetExternalEditorCommand()
}
