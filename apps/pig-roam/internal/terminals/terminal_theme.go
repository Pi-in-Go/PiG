package terminals

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Pure CSS computed colour string parser ported from
// apps/p4/plugins/terminals/terminal-theme.ts (`colorNumber`).
//
// The DOM/browser-only helpers from upstream (`pageColorsOf`, `schemeOf`,
// `watchTheme`, `cssColor`) are intentionally omitted here because they depend
// on browser APIs (HTMLElement, getComputedStyle, matchMedia, MutationObserver).

const colorNumberPattern = `(-?[\d.]+(?:e-?\d+)?)(%?)`

var (
	colorRGBRe   = regexp.MustCompile(`^rgba?\(\s*` + colorNumberPattern + `[,\s]+` + colorNumberPattern + `[,\s]+` + colorNumberPattern)
	colorSRGBRe  = regexp.MustCompile(`^color\(srgb\s+` + colorNumberPattern + `\s+` + colorNumberPattern + `\s+` + colorNumberPattern)
	colorOKLCHRe = regexp.MustCompile(`^oklch\(\s*` + colorNumberPattern + `\s+` + colorNumberPattern + `\s+(?:` + colorNumberPattern + `(?:deg)?|none)`)
	colorOKLABRe = regexp.MustCompile(`^oklab\(\s*` + colorNumberPattern + `\s+` + colorNumberPattern + `\s+` + colorNumberPattern)
)

// ColorNumber parses a computed CSS colour string as 0xRRGGBB:
// `rgb(...)` and `rgba(...)` (commas or spaces), `color(srgb ...)`,
// `oklch(...)` and `oklab(...)` (lightness as a fraction or a percentage;
// out-of-gamut colours brought in at their hue); returns 0 (black) for
// anything else.
func ColorNumber(color string) int {
	text := strings.TrimSpace(color)
	if rgb := colorRGBRe.FindStringSubmatch(text); rgb != nil {
		return colorPackRGB(colorRegexPart(rgb, 1, 255), colorRegexPart(rgb, 3, 255), colorRegexPart(rgb, 5, 255))
	}
	if srgb := colorSRGBRe.FindStringSubmatch(text); srgb != nil {
		return colorPackRGB(colorRegexPart(srgb, 1, 1)*255, colorRegexPart(srgb, 3, 1)*255, colorRegexPart(srgb, 5, 1)*255)
	}
	if oklch := colorOKLCHRe.FindStringSubmatch(text); oklch != nil {
		hue := 0.0
		if oklch[5] != "" {
			v, err := strconv.ParseFloat(oklch[5], 64)
			if err != nil {
				hue = math.NaN()
			} else {
				hue = v
			}
		}
		c := oklchToRgb(oklchChannels{
			l: colorRegexPart(oklch, 1, 1),
			c: colorRegexPart(oklch, 3, 0.4),
			h: hue,
		})
		return colorPackRGB(float64(c.r), float64(c.g), float64(c.b))
	}
	if oklab := colorOKLABRe.FindStringSubmatch(text); oklab != nil {
		a := colorRegexPart(oklab, 3, 0.4)
		b := colorRegexPart(oklab, 5, 0.4)
		hue := colorNormalizeDegrees(math.Atan2(b, a) * 180 / math.Pi)
		c := oklchToRgb(oklchChannels{
			l: colorRegexPart(oklab, 1, 1),
			c: math.Hypot(a, b),
			h: hue,
		})
		return colorPackRGB(float64(c.r), float64(c.g), float64(c.b))
	}
	return 0
}

// colorRegexPart parses capture group at of match as a number, treating a
// trailing percentage (group at+1 == "%") as that share of whole.
func colorRegexPart(match []string, at int, whole float64) float64 {
	value, err := strconv.ParseFloat(match[at], 64)
	if err != nil {
		return math.NaN()
	}
	if match[at+1] == "%" {
		return (value / 100) * whole
	}
	return value
}

// colorPackRGB packs red, green and blue from 0 to 255 as 0xRRGGBB.
func colorPackRGB(red, green, blue float64) int {
	byteOf := func(value float64) int {
		if math.IsNaN(value) {
			return 0
		}
		clamped := math.Max(0, math.Min(255, math.Round(value)))
		return int(clamped)
	}
	return (byteOf(red) << 16) | (byteOf(green) << 8) | byteOf(blue)
}
