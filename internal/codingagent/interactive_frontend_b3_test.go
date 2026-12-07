package codingagent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/MichaelKinsy/PiG/agent"
	"github.com/MichaelKinsy/PiG/ai"
	"github.com/MichaelKinsy/PiG/coding/extension"
	"github.com/MichaelKinsy/PiG/extensions/sdk/frontend"
	"github.com/MichaelKinsy/PiG/tui"
)

func TestFrontendFooterReportsSessionID(t *testing.T) {
	sess := NewSession("sess-frontend-footer-42", t.TempDir())
	wantID := sess.ID()

	m := &InteractiveMode{
		opts:   InteractiveModeOptions{SessionHandle: &recordingCompactHandle{inner: sess}},
		editor: tui.NewEditor(),
	}
	m.statusLine = m.newFooter()

	footer, ok := m.statusLine.frontendFooter()
	if !ok {
		t.Fatal("frontendFooter returned ok=false")
	}
	if footer.SessionID != wantID {
		t.Fatalf("footer.SessionID = %q, want %q", footer.SessionID, wantID)
	}

	// Verify it flows through TuiSurface into the frame's footer node.
	fsess := &b2FrontendSession{}
	surf := tui.NewTuiSurfaceWithSize(fsess, 80, 24, nil)
	surf.SetLayout(tui.NewContainer(), tui.NewContainer(m.editor, m.statusLine))
	surf.SetHooks(m.frontendSurfaceHooks())
	surf.Start()
	surf.Render()

	fsess.mu.Lock()
	gotNode, exists := fsess.nodes["footer"]
	fsess.mu.Unlock()
	if !exists {
		t.Fatalf("footer node missing from frame: %+v", fsess.nodes)
	}
	gotFooter, ok := gotNode.(frontend.Footer)
	if !ok {
		t.Fatalf("footer node type = %T, want frontend.Footer", gotNode)
	}
	if gotFooter.SessionID != wantID {
		t.Fatalf("frame footer.SessionID = %q, want %q", gotFooter.SessionID, wantID)
	}
}

func TestPermissionDialogMarksActiveToolCardWaiting(t *testing.T) {
	fsess := &b2FrontendSession{}
	surf := tui.NewTuiSurfaceWithSize(fsess, 80, 24, nil)
	chat := tui.NewContainer()
	editor := tui.NewEditor()
	editorSlot := tui.NewContainer(editor)
	dock := tui.NewContainer(editorSlot)
	surf.SetLayout(chat, dock)
	surf.Start()

	card := tui.NewToolExecutionComponent("bash", "call_perm_1", json.RawMessage(`{"command":"ls"}`), tui.ToolExecutionOptions{}, nil, surf, "")
	chat.Add(card)

	m := &InteractiveMode{
		chatContainer:   chat,
		editorContainer: editorSlot,
		editor:          editor,
		layout:          dock,
		surface:         surf,
		tuiInst:         surf,
		toolByID:        map[string]*tui.ToolExecutionComponent{"call_perm_1": card},
		runCtx:          t.Context(),
		uiTaskCh:        make(chan func(), 16),
	}
	stopMain := make(chan struct{})
	defer close(stopMain)
	go func() {
		for {
			select {
			case fn := <-m.uiTaskCh:
				fn()
			case <-stopMain:
				return
			}
		}
	}()

	ui := &ExtUIContext{m: m}
	done := make(chan bool, 1)
	go func() {
		ok, _ := ui.Confirm(t.Context(), "Allow bash?", "Run ls", extension.ExtensionUIDialogOptions{
			Backdrop: string(frontend.OverlayBackdropDim),
		})
		done <- ok
	}()

	// Wait for the permission selector to mount.
	deadline := time.After(5 * time.Second)
	for {
		var sawTool frontend.ToolCard
		var sawSel frontend.Selector
		var hasTool, hasSel bool
		m.runOnMain(t.Context(), func() { surf.Render() })
		fsess.mu.Lock()
		for _, node := range fsess.nodes {
			switch n := node.(type) {
			case frontend.ToolCard:
				sawTool, hasTool = n, true
			case frontend.Selector:
				sawSel, hasSel = n, true
			}
		}
		fsess.mu.Unlock()
		if hasTool && hasSel && sawTool.WaitingForPermission {
			if sawTool.ToolCallID != "call_perm_1" || sawTool.PermissionRequestID != "call_perm_1" {
				t.Fatalf("waiting ToolCard = %+v", sawTool)
			}
			if sawSel.Backdrop != frontend.OverlayBackdropDim {
				t.Fatalf("selector.Backdrop = %q, want %q", sawSel.Backdrop, frontend.OverlayBackdropDim)
			}
			break
		}
		select {
		case <-time.After(10 * time.Millisecond):
		case <-deadline:
			t.Fatalf("timed out waiting for permission ToolCard/Selector; nodes=%+v", fsess.nodes)
		}
	}

	// Dismiss the dialog with Enter (Yes).
	m.runOnMain(t.Context(), func() {
		if top := m.shownExtensionDialog(); top != nil && top.handle != nil {
			top.handle("\r")
		}
		surf.Render()
	})
	if !<-done {
		t.Fatal("expected Confirm to return true on Enter")
	}

	// Permission flag should be cleared after dialog closes.
	m.runOnMain(t.Context(), func() { surf.Render() })
	fsess.mu.Lock()
	defer fsess.mu.Unlock()
	for _, node := range fsess.nodes {
		if tc, ok := node.(frontend.ToolCard); ok {
			if tc.WaitingForPermission || tc.PermissionRequestID != "" {
				t.Fatalf("ToolCard still marked waiting after dialog closed: %+v", tc)
			}
		}
	}
}

func TestFormDialogURLFieldFallbackAndInline(t *testing.T) {
	// 1. Inline FormCard preserves Kind="url" and URL field.
	card := toFrontendFormCard("form-url", extension.FormDialogRequest{
		Title:  "Auth",
		Inline: true,
		Sections: []extension.FormSection{{
			Fields: []extension.FormField{{
				ID:    "docs",
				Kind:  "url",
				Label: "Open docs",
				URL:   "https://example.com/docs",
			}},
		}},
	}, time.Time{})
	f := card.Sections[0].Fields[0]
	if f.Kind != "url" || f.Label != "Open docs" || f.URL != "https://example.com/docs" {
		t.Fatalf("toFrontendFormCard url field = %+v", f)
	}

	// 2. Plain-terminal fallback renders label + OSC 8 hyperlink in the selector.
	fsess := &b2FrontendSession{}
	surf := tui.NewTuiSurfaceWithSize(fsess, 80, 24, nil)
	editor := tui.NewEditor()
	editorSlot := tui.NewContainer(editor)
	surf.SetLayout(tui.NewContainer(), tui.NewContainer(editorSlot))
	surf.Start()

	m := &InteractiveMode{
		chatContainer:   tui.NewContainer(),
		editorContainer: editorSlot,
		editor:          editor,
		layout:          tui.NewContainer(editorSlot),
		surface:         surf,
		tuiInst:         surf,
		runCtx:          t.Context(),
		uiTaskCh:        make(chan func(), 16),
	}
	stopMain := make(chan struct{})
	defer close(stopMain)
	go func() {
		for {
			select {
			case fn := <-m.uiTaskCh:
				fn()
			case <-stopMain:
				return
			}
		}
	}()

	ui := &ExtUIContext{m: m}
	done := make(chan extension.FormDialogResponse, 1)
	go func() {
		resp, err := ui.FormDialog(context.Background(), extension.FormDialogRequest{
			Title: "Links",
			Sections: []extension.FormSection{{
				Fields: []extension.FormField{{
					ID:    "link",
					Kind:  "url",
					Label: "Authorize",
					URL:   "https://example.com/auth",
				}},
			}},
		})
		if err != nil {
			t.Errorf("FormDialog fallback: %v", err)
		}
		done <- resp
	}()

	deadline := time.After(5 * time.Second)
	var rendered string
	for {
		m.runOnMain(t.Context(), func() {
			if top := m.shownExtensionDialog(); top != nil {
				rendered = strings.Join(top.component.Render(80), "\n")
			}
		})
		if rendered != "" {
			break
		}
		select {
		case <-time.After(10 * time.Millisecond):
		case <-deadline:
			t.Fatal("timed out waiting for fallback url selector")
		}
	}

	wantLink := tui.Hyperlink("https://example.com/auth", "https://example.com/auth")
	if !strings.Contains(rendered, "Authorize") || !strings.Contains(rendered, wantLink) {
		t.Fatalf("fallback url render missing label or hyperlink:\ngot:  %q\nwant: %q", rendered, wantLink)
	}

	m.runOnMain(t.Context(), func() {
		if top := m.shownExtensionDialog(); top != nil && top.handle != nil {
			top.handle("\r")
		}
	})
	resp := <-done
	if !resp.Submitted || resp.Values["link"] != "https://example.com/auth" {
		t.Fatalf("fallback FormDialog response = %+v", resp)
	}
}

func TestExtensionThemePaletteExposesExtraColors(t *testing.T) {
	raw := []byte(`{
		"name": "bundled-extra",
		"colors": {
			"accent": "#00d7ff",
			"primary": "#ff5500",
			"pythonMode": "#3572a5",
			"border": "#444444",
			"borderAccent": "#00d7ff",
			"borderMuted": "#333333",
			"success": "#00ff00",
			"error": "#ff0000",
			"warning": "#ffff00",
			"muted": "#888888",
			"dim": "#666666",
			"text": "",
			"thinkingText": "#999999",
			"selectedBg": "#222222",
			"userMessageBg": "#222222",
			"userMessageText": "",
			"customMessageBg": "#222222",
			"customMessageText": "",
			"customMessageLabel": "#00d7ff",
			"toolPendingBg": "#222222",
			"toolSuccessBg": "#222222",
			"toolErrorBg": "#222222",
			"toolTitle": "#ffffff",
			"toolOutput": "#cccccc",
			"mdHeading": "#ffffff",
			"mdLink": "#00d7ff",
			"mdLinkUrl": "#888888",
			"mdCode": "#ff5500",
			"mdCodeBlock": "#cccccc",
			"mdCodeBlockBorder": "#444444",
			"mdQuote": "#888888",
			"mdQuoteBorder": "#444444",
			"mdHr": "#444444",
			"mdListBullet": "#00d7ff",
			"toolDiffAdded": "#00ff00",
			"toolDiffRemoved": "#ff0000",
			"toolDiffContext": "#888888",
			"syntaxComment": "#666666",
			"syntaxKeyword": "#ff00ff",
			"syntaxFunction": "#00d7ff",
			"syntaxVariable": "#ffffff",
			"syntaxString": "#00ff00",
			"syntaxNumber": "#ffff00",
			"syntaxType": "#00d7ff",
			"syntaxOperator": "#ffffff",
			"syntaxPunctuation": "#888888",
			"thinkingOff": "#444444",
			"thinkingMinimal": "#555555",
			"thinkingLow": "#666666",
			"thinkingMedium": "#777777",
			"thinkingHigh": "#888888",
			"thinkingXhigh": "#999999",
			"bashMode": "#00ff00"
		}
	}`)
	th, err := tui.LoadThemeFromBytes(raw, "bundled-extra", tui.TerminalColorModeTrueColor)
	if err != nil {
		t.Fatalf("LoadThemeFromBytes: %v", err)
	}
	pal := ExtensionThemePalette(th).(map[string]any)
	extra, ok := pal["extraColors"].(map[string]any)
	if !ok {
		t.Fatalf("palette extraColors missing or wrong type: %#v", pal["extraColors"])
	}
	if _, ok := extra["pythonMode"]; !ok {
		t.Fatalf("extraColors missing pythonMode: %#v", extra)
	}
	if _, ok := extra["primary"]; !ok {
		t.Fatalf("extraColors missing primary: %#v", extra)
	}
}

// TestFrontendFrameReportsQueuedMessages verifies that queued steering and
// follow-up messages flow from InteractiveMode through TuiSurface into
// frontend.Frame.QueuedMessages, only when changed, and clear when drained.
func TestFrontendFrameReportsQueuedMessages(t *testing.T) {
	m, _, _ := newSendMessageHarness(t, true)
	m.editor = tui.NewEditor()
	m.pendingMessagesContainer = tui.NewContainer()

	var frames []frontend.Frame
	fsess := &queuedFrontendSession{onApply: func(f frontend.Frame) { frames = append(frames, f) }}
	surf := tui.NewTuiSurfaceWithSize(fsess, 80, 24, nil)
	surf.SetLayout(tui.NewContainer(), tui.NewContainer(m.pendingMessagesContainer, m.editor))
	surf.SetHooks(m.frontendSurfaceHooks())
	surf.Start()
	surf.Render()

	if len(frames) == 0 || frames[0].QueuedMessages == nil {
		t.Fatalf("initial frame missing QueuedMessages: %+v", frames)
	}
	if len(frames[0].QueuedMessages.Steering) != 0 || len(frames[0].QueuedMessages.FollowUps) != 0 {
		t.Fatalf("initial QueuedMessages = %+v, want empty", frames[0].QueuedMessages)
	}

	// Queue a steering message and a follow-up message and re-render.
	m.agent.Steer(agent.AgentMessage{User: &agent.UserMessage{Role: agent.RoleUser, Content: ai.UserText("steer-1")}})
	m.agent.FollowUp(agent.AgentMessage{User: &agent.UserMessage{Role: agent.RoleUser, Content: ai.UserText("follow-1")}})
	frames = nil
	surf.Render()

	if len(frames) != 1 || frames[0].QueuedMessages == nil {
		t.Fatalf("expected 1 frame with QueuedMessages after enqueue, got %+v", frames)
	}
	if got := frames[0].QueuedMessages.Steering; len(got) != 1 || got[0] != "steer-1" {
		t.Fatalf("Steering = %q, want [steer-1]", got)
	}
	if got := frames[0].QueuedMessages.FollowUps; len(got) != 1 || got[0] != "follow-1" {
		t.Fatalf("FollowUps = %q, want [follow-1]", got)
	}

	// Re-rendering with unchanged queues does not resend QueuedMessages.
	frames = nil
	surf.Render()
	for _, f := range frames {
		if f.QueuedMessages != nil {
			t.Fatalf("unexpected QueuedMessages resend on unchanged render: %+v", f.QueuedMessages)
		}
	}

	// Clearing queues emits an empty QueuedMessages snapshot.
	m.agent.ClearAllQueues()
	frames = nil
	surf.Render()
	if len(frames) != 1 || frames[0].QueuedMessages == nil {
		t.Fatalf("expected 1 frame with cleared QueuedMessages, got %+v", frames)
	}
	if len(frames[0].QueuedMessages.Steering) != 0 || len(frames[0].QueuedMessages.FollowUps) != 0 {
		t.Fatalf("cleared QueuedMessages = %+v, want empty", frames[0].QueuedMessages)
	}
}

type queuedFrontendSession struct {
	b2FrontendSession
	onApply func(frontend.Frame)
}

func (s *queuedFrontendSession) Apply(f frontend.Frame) error {
	if s.onApply != nil {
		s.onApply(f)
	}
	return s.b2FrontendSession.Apply(f)
}
