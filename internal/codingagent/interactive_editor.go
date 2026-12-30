package codingagent

// Ports packages/coding-agent/src/modes/interactive/interactive-mode.ts (handleOpenExternalEditor, toggleToolOutputExpansion).

import (
	"context"
	"errors"

	"github.com/Pi-in-Go/PiG/tui"
)

func (m *InteractiveMode) openExternalEditor(ctx context.Context) {
	m.openExternalEditorBuffer(ctx, m.externalEditorCommand(), m.editor.GetExpandedText(), m.editor.SetText, m.showStatus)
}

// openExternalEditorBuffer hands terminal input and output to the child off the UI loop. Completion returns to the owner loop and only a successful edit replaces the caller's buffer.
func (m *InteractiveMode) openExternalEditorBuffer(ctx context.Context, command, initial string, apply func(string), report func(message string)) {
	if m.externalEditorActive {
		return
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
	m.backgroundTasks.Go(func() {
		result, runErr := OpenExternalEditor(ctx, initial, command)
		m.runOnMain(ownerCtx, func() {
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
}

// SuspendExtensionTerminal gives a custom component the same terminal handoff as
// an external editor. The caller returns it on tui.start, overlay teardown, or
// connection loss.
func (u *ExtUIContext) SuspendExtensionTerminal(ctx context.Context) (func() error, error) {
	if u == nil || u.m == nil {
		return nil, errors.New("terminal unavailable for extension handoff")
	}
	m := u.m
	err := m.runOnMainAndWait(ctx, func() error {
		if m.externalEditorActive || m.rawRestore == nil {
			return errors.New("terminal unavailable for extension handoff")
		}
		m.externalEditorActive = true
		m.suspended.Store(true)
		m.stopForChild()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return func() error {
		// The call that stopped the TUI may already have been cancelled.
		runCtx := m.runCtx
		if runCtx == nil {
			runCtx = context.WithoutCancel(ctx)
		}
		return m.runOnMainAndWait(runCtx, func() error {
			m.suspended.Store(false)
			m.externalEditorActive = false
			if err := m.restartAfterChild(); err != nil {
				return err
			}
			m.resumeAfterChild()
			return nil
		})
	}, nil
}

// WriteExtensionTerminal writes raw output to the terminal for an active custom
// component (Pi's tui.terminal.write). While the TUI runs it writes between
// frames on the owner loop; once stopped it writes straight to the terminal.
func (u *ExtUIContext) WriteExtensionTerminal(data string) {
	if u == nil || u.m == nil {
		return
	}
	if !u.m.remoteEditorEvents.post(u.m, func() { u.m.writeTerminal(data) }) {
		u.m.writeDirectOutsideStop(data)
	}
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
		m.stopForChild()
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
func (m *InteractiveMode) stopForChild() {
	endStop := m.holdTerminalStop()
	if m.surface != nil {
		// pig additive (D91): the frontend session keeps its frames while
		// the editor owns the terminal and learns of the handoff.
		m.surface.Suspend()
	} else {
		m.tuiInst.StopWithOptions(tui.StopOptions{ExitTerminal: true})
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
