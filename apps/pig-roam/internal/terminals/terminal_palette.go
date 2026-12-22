package terminals

import "math"

// A terminal's colours from the page's: given the text and background colours
// the pane is drawn in, its foreground, background, cursor, selection and 16
// ANSI colours, built as pi's `system` theme builds its tokens (families and
// contrast levels, color_levels.go), so a terminal in p4 and pi's TUI agree in
// hue and contrast.
//
// Ported from apps/p4/plugins/terminals/terminal-palette.ts.

// PageColors holds the colours the page draws a terminal's pane in, as
// 0xRRGGBB: its text and its background.
type PageColors struct {
	Foreground int
	Background int
}

// TerminalPalette holds a terminal's colours, as 0xRRGGBB.
type TerminalPalette struct {
	// Scheme is light or dark, by the background.
	Scheme     Scheme
	Foreground int
	Background int
	Cursor     int
	// Selection sits behind selected text; the text keeps its colours.
	Selection int
	// Ansi holds ANSI colours 0-15: black, red, green, yellow, blue, magenta,
	// cyan, white, then the same bright.
	Ansi []int
}

// NewTerminalPalette computes the terminal's colours from the page's: the same
// colours for the same page colours.
func NewTerminalPalette(page PageColors) TerminalPalette {
	background := colorRGBFromInt(page.Background)
	pageForeground := colorRGBFromInt(page.Foreground)
	scheme := terminalScheme(background, pageForeground)
	colors, relaxation := colorSolveRelaxed(background, scheme)
	foreground := colorIntFromRGB(colorForegroundOf(pageForeground, background, colors, scheme, relaxation))
	ansi := make([]int, len(colors.ansi))
	for i, c := range colors.ansi {
		ansi[i] = colorIntFromRGB(c)
	}
	return TerminalPalette{
		Scheme:     scheme,
		Foreground: foreground,
		Background: page.Background,
		Cursor:     foreground,
		Selection:  colorIntFromRGB(colors.selection),
		Ansi:       ansi,
	}
}

// terminalScheme determines whether a terminal is dark or light from its
// colors: the direction of its own foreground when text can be readable that
// way, otherwise dark when white text has more contrast on the background than
// black text.
func terminalScheme(background, foreground rgbColor) Scheme {
	white := rgbColor{r: 255, g: 255, b: 255}
	black := rgbColor{r: 0, g: 0, b: 0}
	whiteContrast := wcagContrast(white, background)
	blackContrast := wcagContrast(black, background)
	foregroundL := colorOklabLightness(foreground)
	backgroundL := colorOklabLightness(background)
	if math.Abs(foregroundL-backgroundL) > 0.05 {
		scheme := SchemeLight
		if foregroundL > backgroundL {
			scheme = SchemeDark
		}
		best := blackContrast
		if scheme == SchemeDark {
			best = whiteContrast
		}
		if best >= colorTextMinimumWCAGContrast {
			return scheme
		}
	}
	if whiteContrast >= blackContrast {
		return SchemeDark
	}
	return SchemeLight
}

// colorANSIRule specifies an ANSI colour: its family and the level it reaches
// on the background in each scheme.
type colorANSIRule struct {
	family colorFamilyName
	dark   colorLevel
	light  colorLevel
}

func (r colorANSIRule) level(scheme Scheme) colorLevel {
	if scheme == SchemeDark {
		return r.dark
	}
	return r.light
}

func colorBothSchemes(family colorFamilyName, level colorLevel) colorANSIRule {
	return colorANSIRule{family: family, dark: level, light: level}
}

// The 16 ANSI colours. Each hue takes the family pi's TUI reads from its slot
// (colorFamily.slot: magenta is violet, cyan calamine), so a TUI that asks
// this terminal for its palette gets its own hues back; normal at readable,
// bright at emphasis, as pi's tokens of that family are.
//
// Black and white keep their meaning in both schemes, as terminals do
// (programs pair them as named: white on black, black on white), and lightness
// rises black, bright black, white, bright white in both. On dark: black at
// track (near the background, still visible), bright black at subtle (faint
// text, pi's dim), white at emphasis, bright white at text. On light the order
// puts white near the background, where it must stay visible: black at text,
// bright black at readable (pi's muted), white at subtle, bright white at track.
var colorANSIRules = [16]colorANSIRule{
	{family: colorFamilyNeutral, dark: colorLevelTrack, light: colorLevelText},
	colorBothSchemes(colorFamilyRed, colorLevelReadable),
	colorBothSchemes(colorFamilyGreen, colorLevelReadable),
	colorBothSchemes(colorFamilyYellow, colorLevelReadable),
	colorBothSchemes(colorFamilyBlue, colorLevelReadable),
	colorBothSchemes(colorFamilyViolet, colorLevelReadable),
	colorBothSchemes(colorFamilyCalamine, colorLevelReadable),
	{family: colorFamilyNeutral, dark: colorLevelEmphasis, light: colorLevelSubtle},
	{family: colorFamilyNeutral, dark: colorLevelSubtle, light: colorLevelReadable},
	colorBothSchemes(colorFamilyRed, colorLevelEmphasis),
	colorBothSchemes(colorFamilyGreen, colorLevelEmphasis),
	colorBothSchemes(colorFamilyYellow, colorLevelEmphasis),
	colorBothSchemes(colorFamilyBlue, colorLevelEmphasis),
	colorBothSchemes(colorFamilyViolet, colorLevelEmphasis),
	colorBothSchemes(colorFamilyCalamine, colorLevelEmphasis),
	{family: colorFamilyNeutral, dark: colorLevelText, light: colorLevelTrack},
}

// colorSolved holds the colours solved by levels: the selection (pi's
// selectedBg), the text on it and the background (pi's text), and the 16 ANSI
// colours.
type colorSolved struct {
	selection rgbColor
	text      rgbColor
	ansi      [16]rgbColor
}

// colorSolveRelaxed returns the colours at the smallest relaxation that fits,
// and that relaxation: mid-gray backgrounds cannot fit every level, so they
// relax as little as possible. Full relaxation always fits.
func colorSolveRelaxed(background rgbColor, scheme Scheme) (colorSolved, float64) {
	if exact, ok := colorSolveAt(background, scheme, 0); ok {
		return exact, 0
	}
	low, high := 0.0, 2.0
	colors, _ := colorSolveAt(background, scheme, high)
	for range 20 {
		middle := (low + high) / 2
		if attempt, ok := colorSolveAt(background, scheme, middle); ok {
			high = middle
			colors = attempt
		} else {
			low = middle
		}
	}
	// Full relaxation brings every target to the background or between it and black or white: always in range.
	return colors, high
}

// colorSolveAt solves the colours at relaxation t, each surface before what is
// drawn on it, or (_, false) when a level is out of reach: the selection on
// the background, the text on both, the ANSI colours on the background.
func colorSolveAt(background rgbColor, scheme Scheme, t float64) (colorSolved, bool) {
	targetOn := func(level colorLevel, surface rgbColor) (float64, bool) {
		value, ok := colorRelaxedTarget(level, scheme, colorOklabLightness(surface), t)
		if !ok || value < 0 || value > 1 {
			return 0, false
		}
		return value, true
	}
	panel, ok := targetOn(colorLevelPanel, background)
	if !ok {
		return colorSolved{}, false
	}
	selection := colorLimitPanel(colorFamilies[colorFamilyBlue], panel, background, scheme)
	onBackground, ok1 := targetOn(colorLevelText, background)
	onSelection, ok2 := targetOn(colorLevelTextOnPanel, selection)
	if !ok1 || !ok2 {
		return colorSolved{}, false
	}
	var textL float64
	if scheme == SchemeDark {
		textL = math.Max(onBackground, onSelection)
	} else {
		textL = math.Min(onBackground, onSelection)
	}
	var ansi [16]rgbColor
	for i, rule := range colorANSIRules {
		l, ok := targetOn(rule.level(scheme), background)
		if !ok {
			return colorSolved{}, false
		}
		ansi[i] = colorPaintFamily(colorFamilies[rule.family], l)
	}
	return colorSolved{
		selection: selection,
		text:      colorPaintFamily(colorFamilies[colorFamilyNeutral], textL),
		ansi:      ansi,
	}, true
}

// colorPaintFamily returns a family's colour at an OKLab lightness: its hue,
// its saturation curve at that lightness.
func colorPaintFamily(family colorFamily, oklabL float64) rgbColor {
	lightness := oklabToOkhslLightness(oklabL)
	minSat, maxSat := family.saturation.min, family.saturation.max
	return okhslToRgb(family.hue, minSat+(maxSat-minSat)*colorBellWeight(lightness), lightness)
}

// colorForegroundLevel is the level at which the page's own text colour is the
// terminal's foreground.
const colorForegroundLevel = colorLevelEmphasis

// colorForegroundOf chooses the foreground: the page's own where it is clearly
// stronger than muted text (it reaches emphasis on the background and the
// selection), otherwise its hue at just enough lightness; at least 4.5:1 on
// both, also on relaxed mid-gray backgrounds.
func colorForegroundOf(page, background rgbColor, colors colorSolved, scheme Scheme, relaxation float64) rgbColor {
	surfaces := []rgbColor{background, colors.selection}
	t0, ok0 := colorRelaxedTarget(colorForegroundLevel, scheme, colorOklabLightness(surfaces[0]), relaxation)
	t1, ok1 := colorRelaxedTarget(colorForegroundLevel, scheme, colorOklabLightness(surfaces[1]), relaxation)
	text := colors.text
	if ok0 && t0 >= 0 && t0 <= 1 && ok1 && t1 >= 0 && t1 <= 1 {
		var needed float64
		if scheme == SchemeDark {
			needed = math.Max(t0, t1)
		} else {
			needed = math.Min(t0, t1)
		}
		pageL := colorOklabLightness(page)
		if (scheme == SchemeDark && pageL >= needed) || (scheme == SchemeLight && pageL <= needed) {
			return page
		}
		text = colorAnchored(colorSourceOf(page), colorFamilies[colorFamilyNeutral], oklabToOkhslLightness(needed))
	}
	return colorWithTextContrast(text, surfaces, scheme)
}

// colorLimitPanel keeps a panel light enough (or dark enough) that white (or
// black) text still reaches the body text minimum on it. This only matters for
// backgrounds near mid-gray, where it barely does on the background.
func colorLimitPanel(family colorFamily, l float64, background rgbColor, scheme Scheme) rgbColor {
	extremeText := rgbColor{r: 0, g: 0, b: 0}
	if scheme == SchemeDark {
		extremeText = rgbColor{r: 255, g: 255, b: 255}
	}
	readable := func(c rgbColor) bool {
		return wcagContrast(extremeText, c) >= colorTextMinimumWCAGContrast
	}
	c := colorPaintFamily(family, l)
	if readable(c) {
		return c
	}
	low, high := colorOklabLightness(background), l
	for range 20 {
		middle := (low + high) / 2
		if readable(colorPaintFamily(family, middle)) {
			low = middle
		} else {
			high = middle
		}
	}
	return colorPaintFamily(family, low)
}

// colorSource holds a colour's OKHSL channels and its OKLCH chroma.
type colorSource struct {
	h      float64
	s      float64
	l      float64
	chroma float64
}

func colorSourceOf(c rgbColor) colorSource {
	hsl := rgbToOkhsl(c)
	return colorSource{
		h:      hsl.h,
		s:      hsl.s,
		l:      hsl.l,
		chroma: rgbToOklch(c).c,
	}
}

// colorAnchored produces a source color's hue at another OKHSL lightness. Its
// saturation applies at its own lightness and falls off toward black and white
// along the family's saturation curve, never rising above it; chroma is capped
// at the source's too, as the same OKHSL saturation can mean more chroma at
// another lightness.
func colorAnchored(source colorSource, family colorFamily, lightness float64) rgbColor {
	anchor := colorSaturationCurve(family, source.l)
	falloff := 1.0
	if anchor > 0 {
		falloff = math.Min(1, colorSaturationCurve(family, lightness)/anchor)
	}
	c := okhslToRgb(source.h, source.s*falloff, lightness)
	capChroma := source.chroma * falloff
	lch := rgbToOklch(c)
	if lch.c <= capChroma {
		return c
	}
	return oklchToRgb(oklchChannels{l: lch.l, c: capChroma, h: source.h})
}

// colorWithTextContrast moves a text color toward white or black until it
// reaches the WCAG minimum on every surface.
func colorWithTextContrast(c rgbColor, surfaces []rgbColor, scheme Scheme) rgbColor {
	meets := func(candidate rgbColor) bool {
		for _, surface := range surfaces {
			if wcagContrast(candidate, surface) < colorTextMinimumWCAGContrast {
				return false
			}
		}
		return true
	}
	if meets(c) {
		return c
	}
	hsl := rgbToOkhsl(c)
	at := func(lightness float64) rgbColor {
		return okhslToRgb(hsl.h, hsl.s, lightness)
	}
	extreme := 0.0
	if scheme == SchemeDark {
		extreme = 1.0
	}
	if !meets(at(extreme)) {
		return at(extreme)
	}
	low, high := hsl.l, extreme
	for range 20 {
		middle := (low + high) / 2
		if meets(at(middle)) {
			high = middle
		} else {
			low = middle
		}
	}
	return at(high)
}

// colorOklabLightness returns the OKLab lightness of an sRGB color, 0-1.
func colorOklabLightness(c rgbColor) float64 {
	return rgbToOklch(c).l
}

// colorRGBFromInt unpacks 0xRRGGBB into RGB channels.
func colorRGBFromInt(color int) rgbColor {
	return rgbColor{
		r: (color >> 16) & 0xff,
		g: (color >> 8) & 0xff,
		b: color & 0xff,
	}
}

// colorIntFromRGB packs RGB channels into 0xRRGGBB.
func colorIntFromRGB(c rgbColor) int {
	return (c.r << 16) | (c.g << 8) | c.b
}
