// SPDX-License-Identifier: MIT

package sdk

import (
	"testing"
)

func TestContextHasCustomFrontend(t *testing.T) {
	t.Run("false by default without frontend flag", func(t *testing.T) {
		ch := make(chan bool, 1)
		h := startViewHost(t, `{"hasUI":true}`, func(ext *Extension) {
			ext.Command("check", "check frontend", func(ctx Context, _ string) error {
				ch <- ctx.HasCustomFrontend()
				return nil
			})
		})
		h.request("command", "check", nil)
		if got := <-ch; got {
			t.Fatal("HasCustomFrontend() = true without frontend in ready state, want false")
		}
	})

	t.Run("true when ready state carries frontend:true and updates on state_update", func(t *testing.T) {
		ch := make(chan bool, 4)
		h := startViewHost(t, `{"hasUI":true,"frontend":true}`, func(ext *Extension) {
			ext.Command("check", "check frontend", func(ctx Context, _ string) error {
				ch <- ctx.HasCustomFrontend()
				return nil
			})
		})
		h.request("command", "check", nil)
		first := <-ch
		// Fallback to ANSI renderer clears frontend (omitted in full snapshot).
		h.notify("state_update", map[string]any{"state": map[string]any{"hasUI": true}})
		h.request("command", "check", nil)
		second := <-ch
		// Re-attaching sets it true again.
		h.notify("state_update", map[string]any{"state": map[string]any{"hasUI": true, "frontend": true}})
		h.request("command", "check", nil)
		third := <-ch

		if !first || second || !third {
			t.Fatalf("HasCustomFrontend() sequence = [%v %v %v], want [true false true]", first, second, third)
		}
	})
}
