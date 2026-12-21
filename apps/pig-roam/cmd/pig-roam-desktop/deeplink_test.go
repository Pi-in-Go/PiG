//go:build !ios && !android

package main

import (
	"reflect"
	"testing"
)

func TestParsePigDeepLink(t *testing.T) {
	tests := []struct {
		name   string
		raw    string
		want   pigDeepLink
		wantOK bool
	}{
		{
			name:   "home",
			raw:    "pig://home",
			want:   pigDeepLink{Raw: "pig://home", Route: "home"},
			wantOK: true,
		},
		{
			name:   "home trailing slash and uppercase scheme",
			raw:    "  PIG://Home/  ",
			want:   pigDeepLink{Raw: "pig://home", Route: "home"},
			wantOK: true,
		},
		{
			name:   "coding",
			raw:    "pig://coding",
			want:   pigDeepLink{Raw: "pig://coding", Route: "coding"},
			wantOK: true,
		},
		{
			name:   "admin root",
			raw:    "pig://admin",
			want:   pigDeepLink{Raw: "pig://admin", Route: "admin"},
			wantOK: true,
		},
		{
			name:   "admin tab",
			raw:    "pig://admin/secrets",
			want:   pigDeepLink{Raw: "pig://admin/secrets", Route: "admin", Tab: "secrets"},
			wantOK: true,
		},
		{
			name:   "session with id",
			raw:    "pig://session/sess-123",
			want:   pigDeepLink{Raw: "pig://session/sess-123", Route: "session", ID: "sess-123"},
			wantOK: true,
		},
		{
			name:   "durable with id",
			raw:    "pig://durable/dur_456",
			want:   pigDeepLink{Raw: "pig://durable/dur_456", Route: "durable", ID: "dur_456"},
			wantOK: true,
		},
		{
			name:   "empty string",
			raw:    "",
			wantOK: false,
		},
		{
			name:   "wrong scheme",
			raw:    "https://home",
			wantOK: false,
		},
		{
			name:   "missing host",
			raw:    "pig://",
			wantOK: false,
		},
		{
			name:   "unknown route",
			raw:    "pig://unknown",
			wantOK: false,
		},
		{
			name:   "home extra path",
			raw:    "pig://home/extra",
			wantOK: false,
		},
		{
			name:   "coding extra path",
			raw:    "pig://coding/extra",
			wantOK: false,
		},
		{
			name:   "admin too many segments",
			raw:    "pig://admin/secrets/extra",
			wantOK: false,
		},
		{
			name:   "session missing id",
			raw:    "pig://session",
			wantOK: false,
		},
		{
			name:   "session extra segment",
			raw:    "pig://session/abc/def",
			wantOK: false,
		},
		{
			name:   "durable missing id",
			raw:    "pig://durable/",
			wantOK: false,
		},
		{
			name:   "durable extra segment",
			raw:    "pig://durable/a/b",
			wantOK: false,
		},
		{
			name:   "malformed url",
			raw:    "://bad",
			wantOK: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parsePigDeepLink(tc.raw)
			if ok != tc.wantOK {
				t.Fatalf("parsePigDeepLink(%q) ok = %v, want %v (got %+v)", tc.raw, ok, tc.wantOK, got)
			}
			if ok && got != tc.want {
				t.Fatalf("parsePigDeepLink(%q) = %+v, want %+v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestExtractPigDeepLinks(t *testing.T) {
	args := []string{
		"--devtools",
		"pig://home",
		"https://example.com",
		"pig://admin/secrets",
		"pig://session",
		"pig://durable/run-42",
	}
	want := []string{
		"pig://home",
		"pig://admin/secrets",
		"pig://durable/run-42",
	}
	got := extractPigDeepLinks(args)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("extractPigDeepLinks(%v) = %v, want %v", args, got, want)
	}
}

func TestIsSafeExternalURL(t *testing.T) {
	tests := []struct {
		raw  string
		want bool
	}{
		{"https://github.com/Pi-in-Go/PiG/apps/pig-roam", true},
		{"http://example.com/docs", true},
		{"mailto:support@example.com", true},
		{"javascript:alert(1)", false},
		{"file:///etc/passwd", false},
		{"https://", false},
		{"", false},
	}
	for _, tc := range tests {
		if got := isSafeExternalURL(tc.raw); got != tc.want {
			t.Errorf("isSafeExternalURL(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}
