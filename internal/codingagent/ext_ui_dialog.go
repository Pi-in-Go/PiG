// SPDX-License-Identifier: MIT

package codingagent

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/MichaelKinsy/PiG/coding/extension"
	"github.com/MichaelKinsy/PiG/tui"
	"github.com/MichaelKinsy/PiG/tui/widthx"
)

var _ extension.ModalDialogUI = (*ExtUIContext)(nil)

// ShowDialog mounts a host-rendered framed scrollable modal overlay and blocks
// until the user dismisses it (Escape, Enter, Ctrl+C, or a configured dismiss
// key) or ctx is cancelled. While mounted, the host owns keyboard routing so
// custom frontends do not need to intercept keys or reimplement the modal.
// pig additive (D91).
func (u *ExtUIContext) ShowDialog(ctx context.Context, req extension.ModalDialogRequest) (extension.ModalDialogResponse, error) {
	if ctx == nil {
		ctx = context.Background() //portlint:allow ctxmapping nil defensive fallback for direct Go callers without an active context
	}
	if u.m == nil || u.m.tuiInst == nil {
		return extension.ModalDialogResponse{Dismissed: false}, nil
	}

	dismissedCh := make(chan struct{}, 1)
	comp := newHostModalDialogComponent(req, func() {
		select {
		case dismissedCh <- struct{}{}:
		default:
		}
	})

	opts := tui.OverlayOptions{
		Title:          req.Title,
		WidthFraction:  0.75,
		HeightFraction: 0.8,
		Backdrop:       req.Backdrop,
	}
	if req.Width > 0 || req.MaxHeight > 0 {
		spec := tui.OverlaySpec{
			Anchor:   "center",
			Backdrop: req.Backdrop,
		}
		if req.Width > 0 {
			spec.Width = &tui.OverlayValue{Value: float64(req.Width)}
		}
		if req.MaxHeight > 0 {
			spec.MaxHeight = &tui.OverlayValue{Value: float64(req.MaxHeight)}
		}
		opts = spec.Options()
		opts.Title = req.Title
		if req.Width <= 0 {
			opts.WidthFraction = 0.75
		}
		if req.MaxHeight <= 0 {
			opts.HeightFraction = 0.8
		}
	}

	setupCh := make(chan func(), 1)
	u.m.runOnMain(ctx, func() {
		if ctx.Err() != nil {
			return
		}
		handle := u.m.tuiInst.ShowOverlay(comp, opts)
		remove := func() {
			if !u.m.deleteExtensionOverlay(handle) {
				return
			}
			if u.m.activeHostModal == comp {
				u.m.activeHostModal = nil
			}
			handle.Hide()
			u.m.tuiInst.RequestRender()
		}
		u.m.activeHostModal = comp
		u.m.addExtensionOverlay(handle, remove)
		u.m.tuiInst.Render()
		setupCh <- sync.OnceFunc(remove)
	})
	var cleanup func()
	select {
	case cleanup = <-setupCh:
	case <-ctx.Done():
		return extension.ModalDialogResponse{Dismissed: false}, ctx.Err()
	}
	extension.CallInitiated(ctx)

	defer func() {
		cleanupCtx := u.m.runCtx
		if cleanupCtx == nil {
			cleanupCtx = context.WithoutCancel(ctx)
		}
		u.m.runOnMain(cleanupCtx, func() {
			cleanup()
		})
	}()

	select {
	case <-dismissedCh:
		return extension.ModalDialogResponse{Dismissed: true}, nil
	case <-ctx.Done():
		return extension.ModalDialogResponse{Dismissed: false}, ctx.Err()
	}
}

// hostModalDialogComponent is a lightweight scrollable body component for
// ExtUIContext.ShowDialog. It owns its own scroll offset and dismiss keys.
type hostModalDialogComponent struct {
	lines       []string
	footerHint  string
	dismissKeys []string
	scroll      int
	lastHeight  int
	onDismiss   func()
}

func newHostModalDialogComponent(req extension.ModalDialogRequest, onDismiss func()) *hostModalDialogComponent {
	hint := req.FooterHint
	if hint == "" {
		hint = "↑↓ scroll • esc/enter close"
	}
	dismiss := req.DismissKeys
	if len(dismiss) == 0 {
		dismiss = []string{"q"}
	}
	return &hostModalDialogComponent{
		lines:       slices.Clone(req.Lines),
		footerHint:  hint,
		dismissKeys: slices.Clone(dismiss),
		onDismiss:   onDismiss,
	}
}

func (c *hostModalDialogComponent) Invalidate() {}

func (c *hostModalDialogComponent) Render(width int) []string {
	if width < 1 {
		width = 1
	}
	body := c.lines
	if len(body) == 0 {
		body = []string{""}
	}
	if c.scroll >= len(body) {
		c.scroll = max(0, len(body)-1)
	}
	if c.scroll < 0 {
		c.scroll = 0
	}
	visible := body[c.scroll:]
	c.lastHeight = len(visible)
	out := make([]string, 0, len(visible)+2)
	for _, line := range visible {
		if widthx.VisibleWidth(line) > width {
			line = widthx.TruncateToWidth(line, width, "…", false)
		}
		out = append(out, line)
	}
	if c.footerHint != "" {
		theme := tui.ActiveTheme()
		hint := c.footerHint
		if widthx.VisibleWidth(hint) > width {
			hint = widthx.TruncateToWidth(hint, width, "…", false)
		}
		out = append(out, "", theme.Dim+hint+tui.FgClose(theme.Dim))
	}
	return out
}

func (c *hostModalDialogComponent) HandleInput(data string) {
	if tui.MatchesKeyID(data, "escape") || tui.MatchesKeyID(data, "enter") || tui.MatchesKeyID(data, "ctrl+c") || data == "\n" || data == "\r" {
		if c.onDismiss != nil {
			c.onDismiss()
		}
		return
	}
	for _, k := range c.dismissKeys {
		if k != "" && (strings.EqualFold(data, k) || tui.MatchesKeyID(data, k)) {
			if c.onDismiss != nil {
				c.onDismiss()
			}
			return
		}
	}
	maxScroll := max(0, len(c.lines)-1)
	switch {
	case tui.MatchesKeyID(data, "up") || data == "k":
		if c.scroll > 0 {
			c.scroll--
		}
	case tui.MatchesKeyID(data, "down") || data == "j":
		if c.scroll < maxScroll {
			c.scroll++
		}
	case tui.MatchesKeyID(data, "pageup"):
		c.scroll = max(0, c.scroll-10)
	case tui.MatchesKeyID(data, "pagedown"):
		c.scroll = min(maxScroll, c.scroll+10)
	case tui.MatchesKeyID(data, "home") || data == "g":
		c.scroll = 0
	case tui.MatchesKeyID(data, "end") || data == "G":
		c.scroll = maxScroll
	}
}

var (
	_ tui.Component    = (*hostModalDialogComponent)(nil)
	_ tui.InputHandler = (*hostModalDialogComponent)(nil)
)
