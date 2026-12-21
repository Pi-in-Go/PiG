package terminals

import (
	"fmt"
	"testing"
)

func TestOkhslToRgb(t *testing.T) {
	cases := []struct {
		h, s, l float64
		want    rgbColor
	}{
		{h: 20, s: 0.92, l: 0.5, want: rgbColor{213, 40, 65}},
		{h: 158.68, s: 0.76, l: 0.3, want: rgbColor{29, 81, 55}},
		{h: 295, s: 0.6, l: 0.8, want: rgbColor{201, 191, 239}},
		{h: 82.36, s: 1, l: 0.65, want: rgbColor{202, 148, 0}},
		{h: 231.49, s: 0.08, l: 0.1, want: rgbColor{20, 23, 24}},
		{h: 0, s: 0, l: 0.5, want: rgbColor{119, 119, 119}},
	}
	for _, tc := range cases {
		name := fmt.Sprintf("h%.2f_s%.2f_l%.2f", tc.h, tc.s, tc.l)
		t.Run(name, func(t *testing.T) {
			got := okhslToRgb(tc.h, tc.s, tc.l)
			if got != tc.want {
				t.Errorf("okhslToRgb(%v, %v, %v) = %+v, want %+v", tc.h, tc.s, tc.l, got, tc.want)
			}
		})
	}
}

func TestRgbToOkhslAndOklch(t *testing.T) {
	cases := []struct {
		rgb   rgbColor
		okhsl okhslChannels
		oklch oklchChannels
	}{
		{
			rgb:   rgbColor{234, 230, 227},
			okhsl: okhslChannels{h: 59.646982, s: 0.104867, l: 0.915235},
			oklch: oklchChannels{l: 0.927213, c: 0.005945, h: 59.646982},
		},
		{
			rgb:   rgbColor{20, 26, 23},
			okhsl: okhslChannels{h: 163.725217, s: 0.147533, l: 0.108482},
			oklch: oklchChannels{l: 0.210402, c: 0.010757, h: 163.725217},
		},
		{
			rgb:   rgbColor{202, 37, 61},
			okhsl: okhslChannels{h: 19.977842, s: 0.9146, l: 0.474427},
			oklch: oklchChannels{l: 0.546566, c: 0.197706, h: 19.977842},
		},
		{
			rgb:   rgbColor{85, 161, 199},
			okhsl: okhslChannels{h: 232.226791, s: 0.601149, l: 0.622936},
			oklch: oklchChannels{l: 0.675435, c: 0.093972, h: 232.226791},
		},
		{
			rgb:   rgbColor{128, 128, 128},
			okhsl: okhslChannels{h: 0, s: 0, l: 0.535706},
			oklch: oklchChannels{l: 0.599871, c: 0, h: 206.565051},
		},
	}
	for _, tc := range cases {
		name := fmt.Sprintf("rgb_%d_%d_%d", tc.rgb.r, tc.rgb.g, tc.rgb.b)
		t.Run(name, func(t *testing.T) {
			gotHSL := rgbToOkhsl(tc.rgb)
			assertColorClose(t, gotHSL.h, tc.okhsl.h)
			assertColorClose(t, gotHSL.s, tc.okhsl.s)
			assertColorClose(t, gotHSL.l, tc.okhsl.l)

			gotLCH := rgbToOklch(tc.rgb)
			assertColorClose(t, gotLCH.l, tc.oklch.l)
			assertColorClose(t, gotLCH.c, tc.oklch.c)
			if tc.oklch.c > 0 {
				assertColorClose(t, gotLCH.h, tc.oklch.h)
			} else if gotLCH.h < 0 || gotLCH.h >= 360 {
				// For pure gray (c == 0), atan2(b, a) reflects ~1e-16 roundoff
				// noise that varies with 1-ULP differences in math.Pow(x, 2.4).
				t.Errorf("achromatic oklch hue %v out of [0, 360)", gotLCH.h)
			}
		})
	}
}

func TestOklchToRgbGamutMapping(t *testing.T) {
	cases := []struct {
		name string
		in   oklchChannels
		want rgbColor
	}{
		{name: "white_out_of_gamut", in: oklchChannels{l: 1, c: 0.3, h: 150}, want: rgbColor{255, 255, 255}},
		{name: "coral_out_of_gamut", in: oklchChannels{l: 0.7, c: 0.4, h: 30}, want: rgbColor{255, 101, 81}},
		{name: "blue_in_gamut", in: oklchChannels{l: 0.5, c: 0.1, h: 250}, want: rgbColor{50, 102, 154}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := oklchToRgb(tc.in)
			if got != tc.want {
				t.Errorf("oklchToRgb(%+v) = %+v, want %+v", tc.in, got, tc.want)
			}
		})
	}
}
