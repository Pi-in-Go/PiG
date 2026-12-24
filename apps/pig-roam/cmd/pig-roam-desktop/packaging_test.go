//go:build !ios && !android

// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"encoding/json"
	"image/color"
	"image/png"
	"os"
	"slices"
	"testing"
)

// packageConfig is what MyGo reads of the app when it packages it.
type packageConfig struct {
	URLSchemes []string `json:"urlSchemes"`
	Icon       string   `json:"icon"`
}

func readPackageConfig(t *testing.T) packageConfig {
	t.Helper()
	raw, err := os.ReadFile("mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	var c packageConfig
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// The system hands the app only links of the schemes its package declares, so each must be one the app reads.
func TestDeclaredURLSchemesOpenTheApp(t *testing.T) {
	c := readPackageConfig(t)
	if len(c.URLSchemes) == 0 {
		t.Fatal("no URL scheme declared")
	}
	for _, scheme := range c.URLSchemes {
		link, ok := parsePigDeepLink(scheme + "://session/sess-1")
		if !ok || link.Route != "session" || link.ID != "sess-1" {
			t.Errorf("%s://session/sess-1 is not read: %+v, %v", scheme, link, ok)
		}
		if !slices.Contains(deepLinkSchemes, scheme) {
			t.Errorf("%s is declared but not registered", scheme)
		}
	}
}

// MyGo enlarges a small icon with smoothing, which blurs a drawing made of squares: the package's must hold the
// largest size any system asks for, and the one of the windows and the tray the largest of theirs.
func TestIconsAreLargeAndSharp(t *testing.T) {
	for file, size := range map[string]int{readPackageConfig(t).Icon: 1024, "logo.png": 256} {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		if b := img.Bounds(); b.Dx() != size || b.Dy() != size {
			t.Errorf("%s is %dx%d, want %d", file, b.Dx(), b.Dy(), size)
			continue
		}
		// The pig is 14 squares of 3 units across, 11 units into a drawing of 64. Each is one flat colour to its edge.
		unit := size / 64
		colours := map[color.Color]bool{}
		for sy := range 13 {
			for sx := range 14 {
				x0, y0 := (11+3*sx)*unit, (14+3*sy)*unit
				want := img.At(x0, y0)
				colours[want] = true
				for _, d := range [][2]int{{3*unit - 1, 0}, {0, 3*unit - 1}, {3*unit - 1, 3*unit - 1}} {
					if got := img.At(x0+d[0], y0+d[1]); got != want {
						t.Fatalf("%s: square %d,%d is not flat: %v and %v", file, sx, sy, want, got)
					}
				}
			}
		}
		if len(colours) < 5 {
			t.Errorf("%s shows no pig", file)
		}
	}
}
