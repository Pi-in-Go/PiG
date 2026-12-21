package terminals

import (
	"math"
	"testing"
)

func assertColorClose(t *testing.T, actual, expected float64) {
	t.Helper()
	if math.Abs(actual-expected) >= 1e-5 {
		t.Errorf("got %v, want %v (diff %v >= 1e-5)", actual, expected, math.Abs(actual-expected))
	}
}

func TestColorLevelsFamilies(t *testing.T) {
	want := map[colorFamilyName]colorFamily{
		colorFamilyNeutral:  {hue: 231.49, saturation: colorSaturationRange{min: 0.02, max: 0.08}, slot: 8},
		colorFamilyBlue:     {hue: 231.49, saturation: colorSaturationRange{min: 0.1, max: 0.68}, slot: 4},
		colorFamilyGreen:    {hue: 158.68, saturation: colorSaturationRange{min: 0.1, max: 0.76}, slot: 2},
		colorFamilyRed:      {hue: 20, saturation: colorSaturationRange{min: 0.1, max: 0.92}, slot: 1},
		colorFamilyYellow:   {hue: 82.36, saturation: colorSaturationRange{min: 0.5, max: 1}, slot: 3},
		colorFamilyViolet:   {hue: 295, saturation: colorSaturationRange{min: 0.2, max: 0.6}, slot: 5},
		colorFamilyCalamine: {hue: 202.43, saturation: colorSaturationRange{min: 0.1, max: 0.74}, slot: 6},
	}
	if len(colorFamilies) != len(want) {
		t.Fatalf("got %d families, want %d", len(colorFamilies), len(want))
	}
	for name, expected := range want {
		got, ok := colorFamilies[name]
		if !ok {
			t.Errorf("missing family %q", name)
			continue
		}
		if got != expected {
			t.Errorf("family %q: got %+v, want %+v", name, got, expected)
		}
	}
}

func TestColorLevelsTarget(t *testing.T) {
	pins := []struct {
		level colorLevel
		dark  [2]float64
		light [2]float64
	}{
		{level: colorLevelPanel, dark: [2]float64{0.280725, 0.351162}, light: [2]float64{0.86686, 0.9546}},
		{level: colorLevelTrack, dark: [2]float64{0.380725, 0.431681}, light: [2]float64{0.855844, 0.94507}},
		{level: colorLevelSubtle, dark: [2]float64{0.565739, 0.600283}, light: [2]float64{0.643925, 0.74678}},
		{level: colorLevelReadable, dark: [2]float64{0.669907, 0.698942}, light: [2]float64{0.536097, 0.65119}},
		{level: colorLevelEmphasis, dark: [2]float64{0.731658, 0.758267}, light: [2]float64{0.451271, 0.57935}},
		{level: colorLevelTextOnPanel, dark: [2]float64{0.86835, 0.891028}, light: [2]float64{0.355335, 0.49867}},
		{level: colorLevelText, dark: [2]float64{0.893473, 0.915366}, light: [2]float64{0.2929, 0.45616}},
	}

	for _, pin := range pins {
		t.Run(string(pin.level), func(t *testing.T) {
			cases := []struct {
				name     string
				scheme   Scheme
				surfaceL float64
				want     float64
			}{
				{name: "dark_0.15", scheme: SchemeDark, surfaceL: 0.15, want: pin.dark[0]},
				{name: "dark_0.30", scheme: SchemeDark, surfaceL: 0.3, want: pin.dark[1]},
				{name: "light_0.92", scheme: SchemeLight, surfaceL: 0.92, want: pin.light[0]},
				{name: "light_1.00", scheme: SchemeLight, surfaceL: 1, want: pin.light[1]},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					got, ok := colorLevelTarget(pin.level, tc.scheme, tc.surfaceL)
					if !ok {
						t.Fatalf("colorLevelTarget(%q, %q, %v) returned !ok, want %v", pin.level, tc.scheme, tc.surfaceL, tc.want)
					}
					assertColorClose(t, got, tc.want)
				})
			}
		})
	}
}

func TestColorLevelsReach(t *testing.T) {
	cases := []struct {
		name     string
		level    colorLevel
		scheme   Scheme
		surfaceL float64
		wantOK   bool
	}{
		{name: "text_dark_0.51", level: colorLevelText, scheme: SchemeDark, surfaceL: 0.51, wantOK: false},
		{name: "text_light_0.89", level: colorLevelText, scheme: SchemeLight, surfaceL: 0.89, wantOK: false},
		{name: "readable_light_0.75", level: colorLevelReadable, scheme: SchemeLight, surfaceL: 0.75, wantOK: false},
		{name: "readable_light_0.751", level: colorLevelReadable, scheme: SchemeLight, surfaceL: 0.751, wantOK: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, ok := colorLevelTarget(tc.level, tc.scheme, tc.surfaceL)
			if ok != tc.wantOK {
				t.Errorf("colorLevelTarget(%q, %q, %v) ok = %v, want %v", tc.level, tc.scheme, tc.surfaceL, ok, tc.wantOK)
			}
		})
	}
}

func TestColorLevelsRelaxedTarget(t *testing.T) {
	cases := []struct {
		name     string
		level    colorLevel
		scheme   Scheme
		surfaceL float64
		tVal     float64
		wantOK   bool
		want     float64
	}{
		{name: "t=0", level: colorLevelText, scheme: SchemeDark, surfaceL: 0.3, tVal: 0, wantOK: true, want: 0.915366},
		{name: "t=1", level: colorLevelText, scheme: SchemeDark, surfaceL: 0.3, tVal: 1, wantOK: true, want: 0.698942},
		{name: "t=2", level: colorLevelText, scheme: SchemeDark, surfaceL: 0.3, tVal: 2, wantOK: true, want: 0.3},
		{name: "unreachable_unrelaxed", level: colorLevelText, scheme: SchemeDark, surfaceL: 0.6, tVal: 0, wantOK: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := colorRelaxedTarget(tc.level, tc.scheme, tc.surfaceL, tc.tVal)
			if ok != tc.wantOK {
				t.Fatalf("colorRelaxedTarget ok = %v, want %v", ok, tc.wantOK)
			}
			if tc.wantOK {
				assertColorClose(t, got, tc.want)
			}
		})
	}
}

func TestWcagContrast(t *testing.T) {
	cases := []struct {
		name   string
		first  rgbColor
		second rgbColor
		want   float64
	}{
		{name: "black_on_white", first: rgbColor{0, 0, 0}, second: rgbColor{255, 255, 255}, want: 21},
		{name: "color_on_itself", first: rgbColor{18, 52, 86}, second: rgbColor{18, 52, 86}, want: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertColorClose(t, wcagContrast(tc.first, tc.second), tc.want)
		})
	}
}
