// SPDX-License-Identifier: MIT

package sdk

// HasCustomFrontend reports whether a Piglet native frontend session (D91) is
// currently drawing the interactive run in place of PiG's terminal ANSI
// renderer. Extensions that install terminal header/footer renderers can check
// this to avoid overriding the frontend's own structured header or footer.
//
// The flag tracks the host's StatePayload.frontend value (true while a
// frontend session is active; false on plain terminal runs, RPC/print/json
// modes, or after a frontend falls back to the ANSI renderer).
// It panics with the stale message after the session was replaced or reloaded.
// pig additive (D91).
func (c Context) HasCustomFrontend() bool {
	c.assertActive()
	if c.replacement != nil {
		return c.replacement.frontend
	}
	return c.ext.frontendAttached()
}
