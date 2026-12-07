// SPDX-License-Identifier: MIT

package sdk

// ModalDialogRequest describes a host-rendered modal dialog opened by an
// extension (e.g. `/help`). The host renders the framed scrollable modal as a
// capturing overlay and owns its keys (Up/Down/PgUp/PgDn scroll, Esc/Enter/q
// dismiss), so custom frontends display it without intercepting keys.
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
	DismissKeys []string `json:"dismissKeys,omitempty"`
}

// ModalDialogResponse is returned when a host-rendered modal dialog closes.
// pig additive (D91).
type ModalDialogResponse struct {
	// Dismissed reports that the user closed the modal (false on headless/no-UI or cancellation).
	Dismissed bool `json:"dismissed"`
}

// ShowDialog opens a host-rendered scrollable modal dialog and blocks until the
// user dismisses it (Escape, Enter, Ctrl+C, or a key in DismissKeys) or the
// request is cancelled. On headless/no-UI hosts it returns Dismissed=false.
// pig additive (D91).
func (c Context) ShowDialog(req ModalDialogRequest) (ModalDialogResponse, error) {
	return hostDecoded[ModalDialogResponse](c, "ui.showDialog", req)
}
