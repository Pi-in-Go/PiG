// SPDX-License-Identifier: MIT

package runtime

import "testing"

func TestAccountNameLeavesOutTheWindowsDomain(t *testing.T) {
	for in, want := range map[string]string{`OFFICE\alex`: "alex", "alex": "alex", "": ""} {
		if got := accountName(in); got != want {
			t.Errorf("accountName(%q) = %q, want %q", in, got, want)
		}
	}
}
