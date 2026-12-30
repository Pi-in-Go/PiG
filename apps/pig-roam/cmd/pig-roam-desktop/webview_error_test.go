//go:build !ios && !android

package main

import (
	"strings"
	"testing"
)

func TestIsBenignLoadError(t *testing.T) {
	tests := []struct {
		name string
		goos string
		code int
		want bool
	}{
		{
			name: "windows unknown error from interrupted client-side redirect",
			goos: "windows",
			code: 0,
			want: true,
		},
		{
			name: "windows operation canceled",
			goos: "windows",
			code: 14,
			want: true,
		},
		{
			name: "darwin NSURLErrorCancelled",
			goos: "darwin",
			code: -999,
			want: true,
		},
		{
			name: "windows ignores NSURLErrorCancelled code too",
			goos: "windows",
			code: -999,
			want: true,
		},
		{
			name: "linux ignores NSURLErrorCancelled code too",
			goos: "linux",
			code: -999,
			want: true,
		},
		{
			name: "windows real connection aborted error",
			goos: "windows",
			code: 12,
			want: false,
		},
		{
			name: "darwin real cannot connect error",
			goos: "darwin",
			code: -1004,
			want: false,
		},
		{
			name: "darwin does not ignore code 0",
			goos: "darwin",
			code: 0,
			want: false,
		},
		{
			name: "darwin does not ignore code 14",
			goos: "darwin",
			code: 14,
			want: false,
		},
		{
			name: "linux does not ignore code 0",
			goos: "linux",
			code: 0,
			want: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isBenignLoadError(tc.goos, tc.code); got != tc.want {
				t.Fatalf("isBenignLoadError(%q, %d) = %v, want %v", tc.goos, tc.code, got, tc.want)
			}
		})
	}
}

func TestHostBridgePreloadQueuesDocumentStartTitleBarValues(t *testing.T) {
	script := hostBridgePreloadScript("http://127.0.0.1:41234")
	if !strings.Contains(script, "pendingHostValues") || !strings.Contains(script, "DOMContentLoaded") {
		t.Fatalf("expected preload script to defer CSS variable writes when document.documentElement is null at document start")
	}
}
