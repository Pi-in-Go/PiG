// SPDX-FileCopyrightText: Copyright Hewlett Packard Enterprise Development LP
// SPDX-License-Identifier: MIT

package model

import "testing"

// Ports packages/chord/test/node/plugins/win32-paths.test.ts (ERNDL-1588, Astra round 1):
// Windows path containment rules across drive letters, case insensitivity, UNC shares,
// trailing separators, `..` components, and `..x` folder names — exercised on any OS.
func TestInsideAndWithinWin32PathRulesERNDL1588(t *testing.T) {
	cases := []struct {
		dir, path  string
		wantInside bool
		wantWithin bool
	}{
		{`D:\P`, `d:\p\..g\file`, true, true},
		{`D:\P`, `D:\P\a\..\..g`, true, true},
		{`D:\P`, `D:\P\..\q`, false, false},
		{`C:\P`, `D:\P\..g`, false, false},
		{`\\s1\a\p`, `\\s2\a\p\..g`, false, false},
		{`\\s1\a\p`, `\\S1\A\P\..g`, true, true},
		{`\\s1\a\p`, `\\S1\A\P`, false, true},
		{`D:\P`, `d:\p`, false, true},
		{`D:\P`, `d:\p\`, false, true},
		{`D:\P\`, `d:\p`, false, true},
		{`C:\work\Notes`, `C:\work\notes`, false, true},
		{`C:\work\Notes`, `C:\work\Notes\..notes\a.txt`, true, true},
	}
	for _, tc := range cases {
		if got := insideWin32(tc.dir, tc.path); got != tc.wantInside {
			t.Errorf("insideWin32(%q, %q) = %v, want %v", tc.dir, tc.path, got, tc.wantInside)
		}
		if got := withinWin32(tc.dir, tc.path); got != tc.wantWithin {
			t.Errorf("withinWin32(%q, %q) = %v, want %v", tc.dir, tc.path, got, tc.wantWithin)
		}
	}
}
