package durable

import "testing"

func TestFormatLimit(t *testing.T) {
	cases := []struct {
		bytes int
		want  string
	}{
		{0, "0B"},
		{512, "512B"},
		{1024, "1KB"},
		{50 * 1024, "50KB"},
		{1024 * 1024, "1024KB"},
		{1536, "1.5KB"},
	}
	for _, tc := range cases {
		if got := FormatLimit(tc.bytes); got != tc.want {
			t.Errorf("FormatLimit(%d) = %q, want %q", tc.bytes, got, tc.want)
		}
	}
}
