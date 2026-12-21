package terminals

import "math"

// Oklab, OKLCH and OKHSL to and from sRGB: the colour maths the terminal's
// palette (terminal_palette.go) is built in.
//
// Ported from apps/p4/plugins/terminals/color-space.ts, which mirrors
// pi-tui's oklab.ts and colors.ts.
//
// Oklab and OKHSL are Björn Ottosson's color spaces; OKHSL's saturation is
// relative to the sRGB gamut at each hue and lightness. This is a port of his
// reference implementation (https://bottosson.github.io/posts/colorpicker/),
// Copyright (c) 2021 Björn Ottosson, used under the MIT license:
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to
// deal in the Software without restriction, including without limitation the
// rights to use, copy, modify, merge, publish, distribute, sublicense, and/or
// sell copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions: The above copyright
// notice and this permission notice shall be included in all copies or
// substantial portions of the Software. THE SOFTWARE IS PROVIDED "AS IS",
// WITHOUT WARRANTY OF ANY KIND, EXPRESS OR IMPLIED.

// rgbColor is an sRGB color with channels 0-255.
type rgbColor struct {
	r int
	g int
	b int
}

// oklchChannels holds OKLCH channels: Oklab lightness 0-1, chroma, hue in degrees.
type oklchChannels struct {
	l float64
	c float64
	h float64
}

// okhslChannels holds OKHSL channels: hue in degrees, saturation and lightness 0-1.
// Saturation is relative to the most the sRGB gamut allows at that hue and
// lightness, so every value is in gamut.
type okhslChannels struct {
	h float64
	s float64
	l float64
}

type colorVector [3]float64

type colorMatrix [3]colorVector

func colorMatrixMultiply(m colorMatrix, v colorVector) colorVector {
	// Explicit float64 conversions prevent FMA contraction so matrix products
	// match strict IEEE-754 / ECMAScript rounding across architectures.
	row := func(r colorVector) float64 {
		p0 := float64(r[0] * v[0])
		p1 := float64(r[1] * v[1])
		p2 := float64(r[2] * v[2])
		return (p0 + p1) + p2
	}
	return colorVector{row(m[0]), row(m[1]), row(m[2])}
}

func colorNormalizeDegrees(deg float64) float64 {
	return math.Mod(math.Mod(deg, 360)+360, 360)
}

// rgbToOklch returns the OKLCH channels of an sRGB color.
func rgbToOklch(rgb rgbColor) oklchChannels {
	lab := rgbToOklab(rgb)
	return oklchChannels{
		l: lab[0],
		c: math.Hypot(lab[1], lab[2]),
		h: colorNormalizeDegrees(math.Atan2(lab[2], lab[1]) * 180 / math.Pi),
	}
}

// oklchToRgb converts an OKLCH color to sRGB, reducing chroma at a fixed hue
// until it fits the gamut.
func oklchToRgb(ch oklchChannels) rgbColor {
	// Gamut mapping keeps the hue fixed, so its direction is computed once and scaled by chroma.
	radians := ch.h * math.Pi / 180
	cos := math.Cos(radians)
	sin := math.Sin(radians)
	atChroma := func(chroma float64) colorVector {
		return oklabToLinearSrgb(colorVector{ch.l, chroma * cos, chroma * sin})
	}

	direct := atChroma(ch.c)
	if colorIsInSrgbGamut(direct) {
		return linearSrgbToRgb(direct)
	}

	// Reduce chroma until the color fits. The achromatic color is always in gamut, so it is the
	// fallback when no bisection step fits, e.g. `oklch(100% 0.3 150)` must map to white.
	linear := atChroma(0)
	low := 0.0
	high := ch.c
	for range 20 {
		chroma := (low + high) / 2
		candidate := atChroma(chroma)
		if colorIsInSrgbGamut(candidate) {
			low = chroma
			linear = candidate
		} else {
			high = chroma
		}
	}
	return linearSrgbToRgb(linear)
}

func colorIsInSrgbGamut(linear colorVector) bool {
	const epsilon = 1e-7
	return linear[0] >= -epsilon && linear[0] <= 1+epsilon &&
		linear[1] >= -epsilon && linear[1] <= 1+epsilon &&
		linear[2] >= -epsilon && linear[2] <= 1+epsilon
}

var colorLinearSrgbToLMS = colorMatrix{
	{0.4122214694707629, 0.5363325372617349, 0.0514459932675022},
	{0.2119034958178251, 0.6806995506452344, 0.1073969535369405},
	{0.0883024591900564, 0.2817188391361215, 0.6299787016738222},
}

var colorLMSToLab = colorMatrix{
	{0.210454268309314, 0.793617774702305, -0.0040720430116193},
	{1.9779985324311684, -2.42859224204858, 0.450593709617411},
	{0.0259040424655478, 0.7827717124575296, -0.8086757549230774},
}

var colorLabToLMS = colorMatrix{
	{1, 0.3963377773761749, 0.2158037573099136},
	{1, -0.1055613458156586, -0.0638541728258133},
	{1, -0.0894841775298119, -1.2914855480194092},
}

var colorLMSToLinearSrgb = colorMatrix{
	{4.0767416360759583, -3.3077115392580629, 0.2309699031821043},
	{-1.2684379732850315, 2.6097573492876882, -0.341319376002657},
	{-0.0041960761386756, -0.7034186179359362, 1.7076146940746117},
}

type colorSaturationFitEntry struct {
	plane [2]float64
	poly  [5]float64
}

// Per sRGB channel (red, green, blue): the (a, b) half-plane where that channel
// clips first, and the polynomial approximating the maximum saturation there.
var colorSaturationFit = [3]colorSaturationFitEntry{
	{
		plane: [2]float64{-1.8817031, -0.80936501},
		poly:  [5]float64{1.19086277, 1.76576728, 0.59662641, 0.75515197, 0.56771245},
	},
	{
		plane: [2]float64{1.8144408, -1.19445267},
		poly:  [5]float64{0.73956515, -0.45954404, 0.08285427, 0.12541073, -0.14503204},
	},
	{
		plane: [2]float64{0.13110758, 1.81333971},
		poly:  [5]float64{1.35733652, -0.00915799, -1.1513021, -0.50559606, 0.00692167},
	},
}

const (
	colorK1 = 0.206
	colorK2 = 0.03
	colorK3 = (1 + colorK1) / (1 + colorK2)
)

// oklabToOkhslLightness converts Oklab lightness to OKHSL lightness.
func oklabToOkhslLightness(x float64) float64 {
	d := colorK3*x - colorK1
	return 0.5 * (d + math.Sqrt(d*d+4*colorK2*colorK3*x))
}

// okhslToOklabLightness converts OKHSL lightness to Oklab lightness.
func okhslToOklabLightness(x float64) float64 {
	return (x*x + colorK1*x) / (colorK3 * (x + colorK2))
}

// colorLinearToSrgb is the sRGB transfer function: linear to encoded channel, both 0-1.
func colorLinearToSrgb(value float64) float64 {
	if value > 0.0031308 {
		return 1.055*math.Pow(value, 1.0/2.4) - 0.055
	}
	return 12.92 * value
}

// colorSrgbToLinear is the inverse sRGB transfer function: encoded to linear channel, both 0-1.
func colorSrgbToLinear(value float64) float64 {
	if value <= 0.04045 {
		return value / 12.92
	}
	return math.Pow((value+0.055)/1.055, 2.4)
}

// oklabToLinearSrgb converts Oklab [L, a, b] to linear sRGB [r, g, b] (0-1, may leave the gamut).
func oklabToLinearSrgb(lab colorVector) colorVector {
	lms := colorMatrixMultiply(colorLabToLMS, lab)
	return colorMatrixMultiply(colorLMSToLinearSrgb, colorVector{
		lms[0] * lms[0] * lms[0],
		lms[1] * lms[1] * lms[1],
		lms[2] * lms[2] * lms[2],
	})
}

// linearSrgbToOklab converts linear sRGB [r, g, b] (0-1) to Oklab [L, a, b].
func linearSrgbToOklab(rgb colorVector) colorVector {
	lms := colorMatrixMultiply(colorLinearSrgbToLMS, rgb)
	return colorMatrixMultiply(colorLMSToLab, colorVector{
		math.Cbrt(lms[0]),
		math.Cbrt(lms[1]),
		math.Cbrt(lms[2]),
	})
}

// rgbToOklab converts sRGB channels (0-255) to Oklab [L, a, b].
func rgbToOklab(rgb rgbColor) colorVector {
	return linearSrgbToOklab(colorVector{
		colorSrgbToLinear(float64(rgb.r) / 255),
		colorSrgbToLinear(float64(rgb.g) / 255),
		colorSrgbToLinear(float64(rgb.b) / 255),
	})
}

// linearSrgbToRgb converts linear sRGB [r, g, b] to sRGB channels (0-255, rounded),
// clipping out-of-gamut channels.
func linearSrgbToRgb(linear colorVector) rgbColor {
	channel := func(value float64) int {
		encoded := colorLinearToSrgb(value)
		clamped := math.Min(1, math.Max(0, encoded))
		return int(math.Round(clamped * 255))
	}
	return rgbColor{
		r: channel(linear[0]),
		g: channel(linear[1]),
		b: channel(linear[2]),
	}
}

// colorLMSSlopes computes the rate of change of each cube-root LMS component
// along a chroma direction (a, b).
func colorLMSSlopes(a, b float64) colorVector {
	return colorVector{
		colorLabToLMS[0][1]*a + colorLabToLMS[0][2]*b,
		colorLabToLMS[1][1]*a + colorLabToLMS[1][2]*b,
		colorLabToLMS[2][1]*a + colorLabToLMS[2][2]*b,
	}
}

func colorDot(a, b colorVector) float64 {
	return a[0]*b[0] + a[1]*b[1] + a[2]*b[2]
}

// colorMaxSaturation returns the largest saturation (C/L) inside sRGB for hue (a, b):
// polynomial fit plus one Halley step.
func colorMaxSaturation(a, b float64) float64 {
	channel := 2
	for i := range 2 {
		if colorSaturationFit[i].plane[0]*a+colorSaturationFit[i].plane[1]*b > 1 {
			channel = i
			break
		}
	}
	p := colorSaturationFit[channel].poly
	weights := colorLMSToLinearSrgb[channel]
	saturation := p[0] + p[1]*a + p[2]*b + p[3]*a*a + p[4]*a*b

	slopes := colorLMSSlopes(a, b)
	base := colorVector{
		1 + saturation*slopes[0],
		1 + saturation*slopes[1],
		1 + saturation*slopes[2],
	}
	f := colorDot(weights, colorVector{
		base[0] * base[0] * base[0],
		base[1] * base[1] * base[1],
		base[2] * base[2] * base[2],
	})
	f1 := colorDot(weights, colorVector{
		3 * slopes[0] * base[0] * base[0],
		3 * slopes[1] * base[1] * base[1],
		3 * slopes[2] * base[2] * base[2],
	})
	f2 := colorDot(weights, colorVector{
		6 * slopes[0] * slopes[0] * base[0],
		6 * slopes[1] * slopes[1] * base[1],
		6 * slopes[2] * slopes[2] * base[2],
	})
	return saturation - (f*f1)/(f1*f1-0.5*f*f2)
}

// colorCusp returns Oklab lightness and chroma of the most saturated sRGB color of hue (a, b).
func colorCusp(a, b float64) (float64, float64) {
	saturation := colorMaxSaturation(a, b)
	lin := oklabToLinearSrgb(colorVector{1, saturation * a, saturation * b})
	maxComp := math.Max(lin[0], math.Max(lin[1], lin[2]))
	lightness := math.Cbrt(1 / maxComp)
	return lightness, lightness * saturation
}

// colorMaxChroma returns the chroma where the constant-lightness line at lightness leaves the sRGB gamut.
func colorMaxChroma(a, b, lightness, cuspL, cuspC float64) float64 {
	if lightness <= cuspL {
		return (cuspC * lightness) / cuspL
	}
	// Upper half: triangle edge, then one Halley step against each channel reaching 1.
	t := (cuspC * (lightness - 1)) / (cuspL - 1)
	slopes := colorLMSSlopes(a, b)
	lms := colorVector{
		lightness + t*slopes[0],
		lightness + t*slopes[1],
		lightness + t*slopes[2],
	}
	cubes := colorVector{
		lms[0] * lms[0] * lms[0],
		lms[1] * lms[1] * lms[1],
		lms[2] * lms[2] * lms[2],
	}
	first := colorVector{
		3 * slopes[0] * lms[0] * lms[0],
		3 * slopes[1] * lms[1] * lms[1],
		3 * slopes[2] * lms[2] * lms[2],
	}
	second := colorVector{
		6 * slopes[0] * slopes[0] * lms[0],
		6 * slopes[1] * slopes[1] * lms[1],
		6 * slopes[2] * slopes[2] * lms[2],
	}
	minStep := math.MaxFloat64
	for i := range 3 {
		row := colorLMSToLinearSrgb[i]
		f := colorDot(row, cubes) - 1
		f1 := colorDot(row, first)
		f2 := colorDot(row, second)
		u := f1 / (f1*f1 - 0.5*f*f2)
		step := math.MaxFloat64
		if u >= 0 {
			step = -f * u
		}
		if step < minStep {
			minStep = step
		}
	}
	return t + minStep
}

// colorChromaStops returns OKHSL's chroma reference points at lightness L and hue (a, b): (c0, cMid, cMax).
func colorChromaStops(L, a, b float64) (float64, float64, float64) {
	cuspL, cuspC := colorCusp(a, b)
	cMax := colorMaxChroma(a, b, L, cuspL, cuspC)
	k := cMax / math.Min(L*(cuspC/cuspL), (1-L)*(cuspC/(1-cuspL)))
	midS := 0.11516993 +
		1/(7.4477897+
			4.1590124*b+
			a*(-2.19557347+
				1.75198401*b+
				a*(-2.13704948-10.02301043*b+a*(-4.24894561+5.38770819*b+4.69891013*a))))
	midT := 0.11239642 +
		1/(1.6132032-
			0.68124379*b+
			a*(0.40370612+
				0.90148123*b+
				a*(-0.27087943+0.6122399*b+a*(0.00299215-0.45399568*b-0.14661872*a))))
	ls := L * midS
	ls2 := ls * ls
	lt := (1 - L) * midT
	lt2 := lt * lt
	cMid := 0.9 * k * math.Sqrt(math.Sqrt(1/(1/(ls2*ls2)+1/(lt2*lt2))))
	l0 := L * 0.4
	l1 := (1 - L) * 0.8
	c0 := math.Sqrt(1 / (1/(l0*l0) + 1/(l1*l1)))
	return c0, cMid, cMax
}

// okhslToRgb converts OKHSL (hue in degrees, saturation 0-1, lightness 0-1) to
// sRGB channels (0-255, rounded), clipping out-of-gamut channels.
func okhslToRgb(hue, saturation, lightness float64) rgbColor {
	L := okhslToOklabLightness(lightness)
	lab := colorVector{L, 0, 0}
	if L > 0 && L < 1 && saturation > 0 {
		angle := 2 * math.Pi * colorNormalizeDegrees(hue) / 360
		a := math.Cos(angle)
		b := math.Sin(angle)
		c0, cMid, cMax := colorChromaStops(L, a, b)
		// Chroma rises from 0 through cMid at s = 0.8 to cMax at s = 1.
		var chroma float64
		if saturation < 0.8 {
			t := 1.25 * saturation
			k1 := 0.8 * c0
			chroma = (t * k1) / (1 - (1-k1/cMid)*t)
		} else {
			t := 5 * (saturation - 0.8)
			k1 := (0.2 * cMid * cMid * 1.25 * 1.25) / c0
			chroma = cMid + (t*k1)/(1-(1-k1/(cMax-cMid))*t)
		}
		lab = colorVector{L, chroma * a, chroma * b}
	}
	return linearSrgbToRgb(oklabToLinearSrgb(lab))
}

// rgbToOkhsl converts sRGB channels (0-255) to OKHSL: hue h in degrees (0 for grays),
// saturation s and lightness l in 0-1.
func rgbToOkhsl(rgb rgbColor) okhslChannels {
	lab := rgbToOklab(rgb)
	L, labA, labB := lab[0], lab[1], lab[2]
	chroma := math.Hypot(labA, labB)
	lightness := oklabToOkhslLightness(L)
	if chroma < 1e-9 || lightness <= 0 || lightness >= 1 {
		return okhslChannels{h: 0, s: 0, l: lightness}
	}

	hue := colorNormalizeDegrees(math.Atan2(labB, labA) * 180 / math.Pi)
	c0, cMid, cMax := colorChromaStops(L, labA/chroma, labB/chroma)
	var saturation float64
	if chroma < cMid {
		k1 := 0.8 * c0
		saturation = 0.8 * (chroma / (k1 + (1-k1/cMid)*chroma))
	} else {
		k1 := (0.2 * cMid * cMid * 1.25 * 1.25) / c0
		offset := chroma - cMid
		saturation = 0.8 + 0.2*(offset/(k1+(1-k1/(cMax-cMid))*offset))
	}
	return okhslChannels{
		h: hue,
		s: math.Min(1, math.Max(0, saturation)),
		l: lightness,
	}
}
