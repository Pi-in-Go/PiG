package terminals

import "testing"

func TestThemeColorNumber(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  int
	}{
		{name: "rgb_commas", input: "rgb(20, 20, 20)", want: 0x141414},
		{name: "rgba_commas", input: "rgba(255, 128, 0, 0.5)", want: 0xff8000},
		{name: "rgb_spaces", input: "rgb(1 2 3)", want: 0x010203},
		{name: "color_srgb", input: "color(srgb 1 0.5 0)", want: 0xff8000},
		{name: "oklch_white", input: "oklch(1 0 0)", want: 0xffffff},
		{name: "oklch_black", input: "oklch(0 0 0)", want: 0x000000},
		{name: "oklch_light_canvas", input: "oklch(0.9785 0 0)", want: 0xf8f8f8},
		{name: "oklch_dark_canvas_none_hue", input: "oklch(0.201 0 none)", want: 0x161616},
		{name: "oklch_pure_red", input: "oklch(0.6279 0.2577 29.23)", want: 0xff0000},
		{name: "oklch_percent_lightness", input: "oklch(97.85% 0 0)", want: ColorNumber("oklch(0.9785 0 0)")},
		{name: "oklch_percent_and_deg", input: "oklch(62.79% 0.2577 29.23deg)", want: 0xff0000},
		{name: "oklab_pure_red", input: "oklab(0.6279 0.2249 0.1258)", want: 0xff0000},
		{name: "transparent_fallback", input: "transparent", want: 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ColorNumber(tc.input)
			if got != tc.want {
				t.Errorf("ColorNumber(%q) = 0x%06x, want 0x%06x", tc.input, got, tc.want)
			}
		})
	}
}
