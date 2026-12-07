// SPDX-License-Identifier: MIT

package extension

import "context"

// ModalDialogRequest describes a host-rendered modal dialog opened by an
// extension (e.g. `/help` keybinding reference or an info sheet). The host
// renders the framed scrollable modal as a capturing overlay and owns its
// keyboard handling (Up/Down/PgUp/PgDn scroll, Esc/Enter/q dismiss) so custom
// frontends do not need to intercept keys or reimplement the dialog.
// pig additive (D91).
type ModalDialogRequest struct {
	// Title is the modal header text.
	Title string `json:"title,omitempty"`
	// Lines are the body rows (plain or ANSI-styled text).
	Lines []string `json:"lines"`
	// FooterHint is an optional bottom hint line (defaults to "↑↓ scroll • esc/enter close").
	FooterHint string `json:"footerHint,omitempty"`
	// Backdrop requests how the background behind the modal is rendered:
	// "" (default), "dim", or "opaque".
	Backdrop string `json:"backdrop,omitempty"`
	// Width is an optional fixed width in cells (0 uses host default up to 80 cols).
	Width int `json:"width,omitempty"`
	// MaxHeight is an optional max height in rows (0 uses host default ~80% of terminal height).
	MaxHeight int `json:"maxHeight,omitempty"`
	// DismissKeys overrides the extra single-character keys that close the modal
	// in addition to Escape, Enter, and Ctrl+C (defaults to ["q"]).
	DismissKeys []string `json:"dismissKeys,omitempty"` //portlint:allow emptydrop PiG-only modal omits dismissKeys when using defaults
}

// ModalDialogResponse is returned when a host-rendered modal dialog closes.
// pig additive (D91).
type ModalDialogResponse struct {
	// Dismissed reports that the user closed the modal (false on headless/no-UI or cancellation).
	Dismissed bool `json:"dismissed"`
}

// ModalDialogUI is an optional interface a [UIContext] may implement to present
// a host-rendered modal dialog. Headless UIs omit it and ShowDialog returns
// Dismissed=false.
// pig additive (D91).
type ModalDialogUI interface {
	ShowDialog(ctx context.Context, req ModalDialogRequest) (ModalDialogResponse, error)
}
