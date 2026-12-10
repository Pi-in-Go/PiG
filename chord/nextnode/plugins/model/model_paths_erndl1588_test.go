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

func TestResolveWin32PreservesDotDotDotAndDrivelessPathsERNDL1588(t *testing.T) {
	cwd := `C:\work\project`
	if !insideWin32(resolveWin32(cwd, "/r"), resolveWin32(cwd, "/r/...")) {
		t.Fatalf("insideWin32(resolveWin32(/r), resolveWin32(/r/...)) = false, want true")
	}
	if !insideWin32(resolveWin32(cwd, "/r"), resolveWin32(cwd, "/r/..generated")) {
		t.Fatalf("insideWin32(resolveWin32(/r), resolveWin32(/r/..generated)) = false, want true")
	}
	if !withinWin32(resolveWin32(cwd, "/r"), resolveWin32(cwd, "/r")) {
		t.Fatalf("withinWin32(resolveWin32(/r), resolveWin32(/r)) = false, want true")
	}
	if insideWin32(resolveWin32(cwd, "/r"), resolveWin32(cwd, "/r")) {
		t.Fatalf("insideWin32(resolveWin32(/r), resolveWin32(/r)) = true, want false")
	}
	if insideWin32(resolveWin32(cwd, "/r"), resolveWin32(cwd, "/r/..")) {
		t.Fatalf("insideWin32(resolveWin32(/r), resolveWin32(/r/..)) = true, want false")
	}
}
