package terminals

import (
	"fmt"
	"math"
	"slices"
	"testing"
)

// Elanor's canvas and primary text, light (moonstone, black) and dark (night,
// white), as the page computes them.
var (
	testPageLight = PageColors{Background: 0xeae6e3, Foreground: 0x111111}
	testPageDark  = PageColors{Background: 0x141a17, Foreground: 0xf6f6f6}
)

func colorHex(c int) string {
	return fmt.Sprintf("#%06x", c)
}

func TestTerminalPaletteSystemTheme(t *testing.T) {
	t.Run("on_elanor_light_page", func(t *testing.T) {
		palette := NewTerminalPalette(testPageLight)
		if palette.Scheme != SchemeLight {
			t.Fatalf("scheme = %q, want %q", palette.Scheme, SchemeLight)
		}
		got := []string{
			colorHex(palette.Foreground),
			colorHex(palette.Selection),
			colorHex(palette.Ansi[2]),
			colorHex(palette.Ansi[4]),
			colorHex(palette.Ansi[5]),
			colorHex(palette.Ansi[8]),
			colorHex(palette.Ansi[7]),
			colorHex(palette.Ansi[15]),
		}
		want := []string{"#111111", "#c7d9e3", "#34825b", "#307a9b", "#785db8", "#697278", "#889297", "#cfd2d4"}
		if !slices.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})

	t.Run("on_elanor_dark_page", func(t *testing.T) {
		palette := NewTerminalPalette(testPageDark)
		if palette.Scheme != SchemeDark {
			t.Fatalf("scheme = %q, want %q", palette.Scheme, SchemeDark)
		}
		got := []string{
			colorHex(palette.Foreground),
			colorHex(palette.Selection),
			colorHex(palette.Ansi[2]),
			colorHex(palette.Ansi[4]),
			colorHex(palette.Ansi[5]),
			colorHex(palette.Ansi[8]),
			colorHex(palette.Ansi[0]),
		}
		want := []string{"#f6f6f6", "#1e313b", "#55ab7e", "#55a1c7", "#9c89d4", "#707a80", "#42474a"}
		if !slices.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
		// Upstream's libghostty-vt WASM test cannot run in pure Go stdlib, so
		// pin the exact ANSI 1 and foreground colours its OSC 4/10 replies asserted.
		if gotRed := colorHex(palette.Ansi[1]); gotRed != "#ec656b" {
			t.Errorf("ansi[1] = %s, want #ec656b", gotRed)
		}
		if palette.Cursor != palette.Foreground {
			t.Errorf("cursor = %s, want foreground %s", colorHex(palette.Cursor), colorHex(palette.Foreground))
		}
		if palette.Background != testPageDark.Background {
			t.Errorf("background = %s, want %s", colorHex(palette.Background), colorHex(testPageDark.Background))
		}
	})

	t.Run("on_white", func(t *testing.T) {
		palette := NewTerminalPalette(PageColors{Background: 0xffffff, Foreground: 0x333333})
		got := []string{
			colorHex(palette.Selection),
			colorHex(palette.Ansi[2]),
			colorHex(palette.Ansi[4]),
			colorHex(palette.Ansi[5]),
			colorHex(palette.Ansi[8]),
			colorHex(palette.Ansi[7]),
			colorHex(palette.Ansi[15]),
		}
		want := []string{"#edf1f3", "#4ba476", "#4a9ac0", "#9580d1", "#879197", "#a7aeb2", "#eceded"}
		if !slices.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})

	t.Run("weak_page_foreground_strengthened", func(t *testing.T) {
		cases := []struct {
			name string
			page PageColors
			want string
		}{
			{name: "white_bg_gray_fg", page: PageColors{Background: 0xffffff, Foreground: 0x9a9a9a}, want: "#666666"},
			{name: "dark_bg_muted_fg", page: PageColors{Background: 0x141a17, Foreground: 0x707878}, want: "#acb2b2"},
			{name: "light_bg_brown_fg", page: PageColors{Background: 0xeae6e3, Foreground: 0x6a5040}, want: "#4d3c32"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got := colorHex(NewTerminalPalette(tc.page).Foreground)
				if got != tc.want {
					t.Errorf("foreground = %s, want %s", got, tc.want)
				}
			})
		}
	})
}

func TestTerminalPaletteContrast(t *testing.T) {
	type slotSpec struct {
		family colorFamilyName
		dark   colorLevel
		light  colorLevel
	}
	slots := [16]slotSpec{
		{family: colorFamilyNeutral, dark: colorLevelTrack, light: colorLevelText},
		{family: colorFamilyRed, dark: colorLevelReadable, light: colorLevelReadable},
		{family: colorFamilyGreen, dark: colorLevelReadable, light: colorLevelReadable},
		{family: colorFamilyYellow, dark: colorLevelReadable, light: colorLevelReadable},
		{family: colorFamilyBlue, dark: colorLevelReadable, light: colorLevelReadable},
		{family: colorFamilyViolet, dark: colorLevelReadable, light: colorLevelReadable},
		{family: colorFamilyCalamine, dark: colorLevelReadable, light: colorLevelReadable},
		{family: colorFamilyNeutral, dark: colorLevelEmphasis, light: colorLevelSubtle},
		{family: colorFamilyNeutral, dark: colorLevelSubtle, light: colorLevelReadable},
		{family: colorFamilyRed, dark: colorLevelEmphasis, light: colorLevelEmphasis},
		{family: colorFamilyGreen, dark: colorLevelEmphasis, light: colorLevelEmphasis},
		{family: colorFamilyYellow, dark: colorLevelEmphasis, light: colorLevelEmphasis},
		{family: colorFamilyBlue, dark: colorLevelEmphasis, light: colorLevelEmphasis},
		{family: colorFamilyViolet, dark: colorLevelEmphasis, light: colorLevelEmphasis},
		{family: colorFamilyCalamine, dark: colorLevelEmphasis, light: colorLevelEmphasis},
		{family: colorFamilyNeutral, dark: colorLevelText, light: colorLevelTrack},
	}

	themes := []struct {
		scheme Scheme
		page   PageColors
	}{
		{scheme: SchemeLight, page: testPageLight},
		{scheme: SchemeDark, page: testPageDark},
	}

	for _, th := range themes {
		t.Run(string(th.scheme), func(t *testing.T) {
			palette := NewTerminalPalette(th.page)
			if len(palette.Ansi) != 16 {
				t.Fatalf("len(Ansi) = %d, want 16", len(palette.Ansi))
			}
			background := colorRGBFromInt(th.page.Background)
			backgroundL := rgbToOklch(background).l

			t.Run("brings_each_of_16_to_its_level_lightness", func(t *testing.T) {
				for slot, spec := range slots {
					lvl := spec.light
					if th.scheme == SchemeDark {
						lvl = spec.dark
					}
					target, ok := colorLevelTarget(lvl, th.scheme, backgroundL)
					if !ok {
						t.Fatalf("slot %d: %s out of reach", slot, lvl)
					}
					// sRGB's 8-bit channels move OKLab lightness by under 0.005.
					l := rgbToOklch(colorRGBFromInt(palette.Ansi[slot])).l
					if math.Abs(l-target) >= 0.005 {
						t.Errorf("slot %d: lightness %v not close to %v", slot, l, target)
					}
				}
			})

			t.Run("keeps_foreground_at_4.5_on_background_and_selection", func(t *testing.T) {
				fg := colorRGBFromInt(palette.Foreground)
				for _, surface := range []rgbColor{background, colorRGBFromInt(palette.Selection)} {
					if c := wcagContrast(fg, surface); c < 4.5 {
						t.Errorf("contrast %v < 4.5", c)
					}
				}
			})

			t.Run("makes_every_hue_at_least_3_and_bright_stronger", func(t *testing.T) {
				for slot := 1; slot <= 6; slot++ {
					normal := wcagContrast(colorRGBFromInt(palette.Ansi[slot]), background)
					bright := wcagContrast(colorRGBFromInt(palette.Ansi[slot+8]), background)
					if normal < 3 {
						t.Errorf("slot %d: contrast %v < 3", slot, normal)
					}
					if bright <= normal {
						t.Errorf("slot %d: bright contrast %v <= normal %v", slot+8, bright, normal)
					}
				}
			})

			t.Run("rises_black_bright_black_white_bright_white_each_visible", func(t *testing.T) {
				neutralSlots := []int{0, 8, 7, 15}
				var lightness [4]float64
				for i, slot := range neutralSlots {
					lightness[i] = rgbToOklch(colorRGBFromInt(palette.Ansi[slot])).l
				}
				for i := 1; i < len(lightness); i++ {
					if lightness[i] <= lightness[i-1] {
						t.Errorf("lightness[%d]=%v <= lightness[%d]=%v", i, lightness[i], i-1, lightness[i-1])
					}
				}
				for _, slot := range neutralSlots {
					if c := wcagContrast(colorRGBFromInt(palette.Ansi[slot]), background); c <= 1.15 {
						t.Errorf("slot %d: contrast %v <= 1.15", slot, c)
					}
				}
			})

			t.Run("gives_each_colour_its_family_hue", func(t *testing.T) {
				for slot, spec := range slots {
					if spec.family == colorFamilyNeutral {
						continue
					}
					fam := colorFamilies[spec.family]
					if fam.slot != slot%8 {
						t.Errorf("family %s has slot %d, want %d", spec.family, fam.slot, slot%8)
					}
					h := rgbToOkhsl(colorRGBFromInt(palette.Ansi[slot])).h
					off := math.Abs(math.Mod(h-fam.hue+540, 360) - 180)
					if off >= 3 {
						t.Errorf("slot %d: hue %v, family %s %v (off %v)", slot, h, spec.family, fam.hue, off)
					}
				}
			})
		})
	}
}

func TestTerminalPaletteScheme(t *testing.T) {
	cases := []struct {
		name string
		page PageColors
		want Scheme
	}{
		{name: "light_bg_dark_fg", page: PageColors{Background: 0xfafafa, Foreground: 0x202020}, want: SchemeLight},
		{name: "dark_bg_light_fg", page: PageColors{Background: 0x202020, Foreground: 0xfafafa}, want: SchemeDark},
		{name: "dark_bg_same_fg", page: PageColors{Background: 0x202020, Foreground: 0x202020}, want: SchemeDark},
		{name: "light_bg_same_fg", page: PageColors{Background: 0xfafafa, Foreground: 0xfafafa}, want: SchemeLight},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := NewTerminalPalette(tc.page).Scheme
			if got != tc.want {
				t.Errorf("scheme = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTerminalPaletteDeterminism(t *testing.T) {
	first := NewTerminalPalette(testPageLight)
	_ = NewTerminalPalette(testPageDark)
	second := NewTerminalPalette(testPageLight)
	if first.Scheme != second.Scheme ||
		first.Foreground != second.Foreground ||
		first.Background != second.Background ||
		first.Cursor != second.Cursor ||
		first.Selection != second.Selection ||
		!slices.Equal(first.Ansi, second.Ansi) {
		t.Errorf("non-deterministic palette: first=%+v, second=%+v", first, second)
	}
}

func TestTerminalPaletteMidGrayRelaxation(t *testing.T) {
	// Mid-gray backgrounds cannot satisfy unrelaxed contrast levels and exercise
	// the relaxation bisection, panel limiting, and text contrast adjustment paths.
	palette := NewTerminalPalette(PageColors{Background: 0x767676, Foreground: 0x767676})
	if len(palette.Ansi) != 16 {
		t.Fatalf("len(Ansi) = %d, want 16", len(palette.Ansi))
	}
	fg := colorRGBFromInt(palette.Foreground)
	bg := colorRGBFromInt(palette.Background)
	sel := colorRGBFromInt(palette.Selection)
	if c := wcagContrast(fg, bg); c < 4.5 {
		t.Errorf("foreground on mid-gray background contrast = %v < 4.5", c)
	}
	if c := wcagContrast(fg, sel); c < 4.5 {
		t.Errorf("foreground on mid-gray selection contrast = %v < 4.5", c)
	}
}
