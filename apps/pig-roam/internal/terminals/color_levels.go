package terminals

import "math"

// Colour families and contrast levels: which hue a terminal colour has, and
// how light it must be on the surface below it to reach a level (readable,
// emphasis, ...), so the terminal's palette (terminal_palette.go) and pi's TUI
// theme agree in hue and contrast.
//
// Ported from apps/p4/plugins/terminals/color-levels.ts, which mirrors
// pi-coding-agent's system-theme.ts.

// Scheme is light or dark: which way a surface's colours go to stand out from it.
type Scheme string

const (
	SchemeLight Scheme = "light"
	SchemeDark  Scheme = "dark"
)

type colorSaturationRange struct {
	min float64
	max float64
}

// colorFamily is a family's OKHSL hue and saturation: max at mid lightness,
// falling toward min at black and white.
type colorFamily struct {
	hue        float64
	saturation colorSaturationRange
	// slot is the ANSI palette slot pi's TUI takes the family's hue and saturation from.
	slot int
}

// colorFamilyName identifies a colour family.
type colorFamilyName string

const (
	colorFamilyNeutral  colorFamilyName = "neutral"
	colorFamilyBlue     colorFamilyName = "blue"
	colorFamilyGreen    colorFamilyName = "green"
	colorFamilyRed      colorFamilyName = "red"
	colorFamilyYellow   colorFamilyName = "yellow"
	colorFamilyViolet   colorFamilyName = "violet"
	colorFamilyCalamine colorFamilyName = "calamine"
)

var colorFamilies = map[colorFamilyName]colorFamily{
	colorFamilyNeutral:  {hue: 231.49, saturation: colorSaturationRange{min: 0.02, max: 0.08}, slot: 8},
	colorFamilyBlue:     {hue: 231.49, saturation: colorSaturationRange{min: 0.1, max: 0.68}, slot: 4},
	colorFamilyGreen:    {hue: 158.68, saturation: colorSaturationRange{min: 0.1, max: 0.76}, slot: 2},
	colorFamilyRed:      {hue: 20, saturation: colorSaturationRange{min: 0.1, max: 0.92}, slot: 1},
	colorFamilyYellow:   {hue: 82.36, saturation: colorSaturationRange{min: 0.5, max: 1}, slot: 3},
	colorFamilyViolet:   {hue: 295, saturation: colorSaturationRange{min: 0.2, max: 0.6}, slot: 5},
	colorFamilyCalamine: {hue: 202.43, saturation: colorSaturationRange{min: 0.1, max: 0.74}, slot: 6},
}

// colorLevelCurve is a target-lightness polynomial in the surface's OKLab
// lightness giving the OKLab lightness a colour needs on it. reachable is the
// range of surface lightness where the level can be reached; beyond it the
// level is relaxed.
type colorLevelCurve struct {
	coefficients [6]float64
	reachable    [2]float64
}

// colorLevel is a contrast level, from the weakest (panel, a surface on a
// surface) to the strongest (text, body text).
type colorLevel string

const (
	colorLevelPanel       colorLevel = "panel"
	colorLevelTrack       colorLevel = "track"
	colorLevelSubtle      colorLevel = "subtle"
	colorLevelReadable    colorLevel = "readable"
	colorLevelEmphasis    colorLevel = "emphasis"
	colorLevelTextOnPanel colorLevel = "textOnPanel"
	colorLevelText        colorLevel = "text"
)

var colorLevels = map[colorLevel]map[Scheme]colorLevelCurve{
	colorLevelPanel: {
		SchemeDark: {
			coefficients: [6]float64{0.29131, -0.39746, 2.33185, -0.85524, -1.2076, 0.86276},
			reachable:    [2]float64{0, 0.979},
		},
		SchemeLight: {
			coefficients: [6]float64{-3.74073, 27.94549, -78.44258, 112.6798, -79.60015, 22.11277},
			reachable:    [2]float64{0.348, 1},
		},
	},
	colorLevelTrack: {
		SchemeDark: {
			coefficients: [6]float64{0.39028, -0.23015, 0.83573, 2.43829, -4.38292, 2.01582},
			reachable:    [2]float64{0, 0.946},
		},
		SchemeLight: {
			coefficients: [6]float64{-5.24921, 38.37322, -107.28833, 152.10005, -106.17127, 29.18061},
			reachable:    [2]float64{0.368, 1},
		},
	},
	colorLevelSubtle: {
		SchemeDark: {
			coefficients: [6]float64{0.56762, -0.02475, -0.5383, 5.12628, -7.10931, 3.17324},
			reachable:    [2]float64{0, 0.848},
		},
		SchemeLight: {
			coefficients: [6]float64{-232.85459, 1376.54473, -3249.11801, 3827.91186, -2248.29472, 526.55751},
			reachable:    [2]float64{0.657, 1},
		},
	},
	colorLevelReadable: {
		SchemeDark: {
			coefficients: [6]float64{0.66937, 0.04704, -1.06871, 6.43941, -8.9332, 4.17229},
			reachable:    [2]float64{0, 0.77},
		},
		SchemeLight: {
			coefficients: [6]float64{-1554.52576, 8733.56817, -19604.93507, 21977.72696, -12300.99599, 2749.81288},
			reachable:    [2]float64{0.751, 1},
		},
	},
	colorLevelEmphasis: {
		SchemeDark: {
			coefficients: [6]float64{0.7303, 0.07695, -1.31626, 7.1681, -10.14436, 4.92846},
			reachable:    [2]float64{0, 0.712},
		},
		SchemeLight: {
			coefficients: [6]float64{-4948.31942, 26870.91986, -58334.48399, 63280.17197, -34298.01053, 7430.30146},
			reachable:    [2]float64{0.811, 1},
		},
	},
	colorLevelTextOnPanel: {
		SchemeDark: {
			coefficients: [6]float64{0.86713, 0.05232, -0.89428, 4.79014, -5.5432, 1.75023},
			reachable:    [2]float64{0, 0.542},
		},
		SchemeLight: {
			coefficients: [6]float64{-8570.89457, 43954.60805, -90084.00702, 92220.6791, -47152.15802, 9632.27113},
			reachable:    [2]float64{0.867, 1},
		},
	},
	colorLevelText: {
		SchemeDark: {
			coefficients: [6]float64{0.89242, 0.02311, -0.44862, 2.34417, -0.06084, -2.63844},
			reachable:    [2]float64{0, 0.5},
		},
		SchemeLight: {
			coefficients: [6]float64{-2004.67048, 6664.47299, -6060.70202, -1792.61209, 5133.82359, -1939.85583},
			reachable:    [2]float64{0.894, 1},
		},
	},
}

// colorReadableFloor is the level toward which relaxation compresses stronger
// levels before weakening all levels.
var colorReadableFloor = map[Scheme]colorLevel{
	SchemeDark:  colorLevelReadable,
	SchemeLight: colorLevelSubtle,
}

// colorRelaxedTarget returns the lightness a level needs on a surface, relaxed
// by t: from 0 to 1, levels stronger than the readable floor move toward it;
// from 1 to 2, all levels move toward the surface itself. Returns (_, false),
// unrelaxed, where the level cannot be reached.
func colorRelaxedTarget(level colorLevel, scheme Scheme, surfaceL, t float64) (float64, bool) {
	extreme := 0.0
	if scheme == SchemeDark {
		extreme = 1.0
	}
	reached, ok := colorLevelTarget(level, scheme, surfaceL)
	if !ok && t == 0 {
		return 0, false
	}
	if !ok {
		reached = extreme
	}
	distance := reached - surfaceL
	floorTarget, floorOK := colorLevelTarget(colorReadableFloor[scheme], scheme, surfaceL)
	if !floorOK {
		floorTarget = extreme
	}
	floor := floorTarget - surfaceL
	compressed := distance
	if math.Abs(distance) > math.Abs(floor) {
		compressed = distance - (distance-floor)*math.Min(t, 1)
	}
	return surfaceL + compressed*(1-math.Max(0, t-1)), true
}

// colorLevelTarget returns the target lightness for a level on a surface, or
// (_, false) where the level cannot be reached.
func colorLevelTarget(level colorLevel, scheme Scheme, surfaceL float64) (float64, bool) {
	curve := colorLevels[level][scheme]
	if surfaceL < curve.reachable[0] || surfaceL > curve.reachable[1] {
		return 0, false
	}
	sum := 0.0
	for power, coeff := range curve.coefficients {
		sum += coeff * math.Pow(surfaceL, float64(power))
	}
	return sum, true
}

// colorBellWeight returns the saturation weight at a lightness: a Gaussian
// (center 0.5, sigma 0.25), 0 at black and white, 1 in the middle.
func colorBellWeight(lightness float64) float64 {
	gaussian := func(x float64) float64 {
		d := x - 0.5
		return math.Exp(-(d * d) / (2 * 0.25 * 0.25))
	}
	g0 := gaussian(0)
	return (gaussian(lightness) - g0) / (1 - g0)
}

// colorSaturationCurve returns a family's saturation curve relative to its
// maximum: 1 at mid lightness, min/max at black and white.
func colorSaturationCurve(family colorFamily, lightness float64) float64 {
	floor := 1.0
	if family.saturation.max > 0 {
		floor = family.saturation.min / family.saturation.max
	}
	return floor + (1-floor)*colorBellWeight(lightness)
}

// colorTextMinimumWCAGContrast is the WCAG 2 contrast ratio that body text
// must reach on the surfaces it is drawn on.
const colorTextMinimumWCAGContrast = 4.5

// wcagContrast returns the WCAG 2 contrast ratio, 1-21.
func wcagContrast(first, second rgbColor) float64 {
	a := colorRelativeLuminance(first)
	b := colorRelativeLuminance(second)
	return (math.Max(a, b) + 0.05) / (math.Min(a, b) + 0.05)
}

// colorRelativeLuminance computes WCAG 2 relative luminance.
func colorRelativeLuminance(c rgbColor) float64 {
	linear := func(channel int) float64 {
		value := float64(channel) / 255
		if value <= 0.04045 {
			return value / 12.92
		}
		return math.Pow((value+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(c.r) + 0.7152*linear(c.g) + 0.0722*linear(c.b)
}
