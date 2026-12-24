// SPDX-License-Identifier: MIT

package server

import (
	"bytes"
	"fmt"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/piglogin"
)

// The page's logo and the desktop app's icon are the pig that the terminal draws, square for square.
func TestLogosDrawTheTerminalsPig(t *testing.T) {
	variant := piglogin.Variants[0]
	pig := map[[2]int]color.RGBA{}
	for _, pixel := range piglogin.HeadPixels(variant) {
		pig[[2]int{pixel.X, pixel.Y}] = pixel.Color
	}
	near := func(a, b uint8) bool { return max(a, b)-min(a, b) <= 2 }
	for _, logo := range []struct {
		path         string
		left, top    int
		transparent  bool
		square, wide int
	}{
		{path: "static/logo.png", left: -3, top: 0, transparent: true, square: 3, wide: 42},
		{path: "../../cmd/pig-roam-desktop/logo.png", left: 32, top: 44, square: 12, wide: 256},
	} {
		file, err := os.Open(logo.path)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(file)
		_ = file.Close()
		if err != nil {
			t.Fatal(err)
		}
		if got := img.Bounds().Dx(); got != logo.wide {
			t.Fatalf("%s is %d wide, want %d", logo.path, got, logo.wide)
		}
		for y := range piglogin.HeadHeight {
			for x := 1; x < piglogin.HeadWidth-1; x++ {
				got := color.NRGBAModel.Convert(img.At(logo.left+x*logo.square+1, logo.top+y*logo.square+1)).(color.NRGBA)
				want, drawn := pig[[2]int{x, y}]
				if !drawn {
					if logo.transparent && got.A != 0 {
						t.Errorf("%s square %d,%d = %v, want clear", logo.path, x, y, got)
					}
					continue
				}
				if got.A != 255 || !near(got.R, want.R) || !near(got.G, want.G) || !near(got.B, want.B) {
					t.Errorf("%s square %d,%d = %v, want %v", logo.path, x, y, got, want)
				}
			}
		}
	}
}

// Every page's pig is the one chosen with /sprite, from the next request on.
func TestLogoFollowsTheChosenSprite(t *testing.T) {
	t.Setenv("PIG_HOME", "")
	home := t.TempDir()
	s := &Server{cfg: Config{HomeDir: home}}
	get := func(tag string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/logo.png", nil)
		req.Header.Set("If-None-Match", tag)
		rec := httptest.NewRecorder()
		s.wrapStaticPerf(http.HandlerFunc(s.handleLogo)).ServeHTTP(rec, req)
		return rec
	}
	stock, err := staticFS.ReadFile("static/logo.png")
	if err != nil {
		t.Fatal(err)
	}
	first := get("")
	if !bytes.Equal(first.Body.Bytes(), stock) || first.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("with no choice: %d bytes, %v; want the stock logo, checked on each load", first.Body.Len(), first.Header())
	}
	tag := first.Header().Get("ETag")
	if again := get(tag); again.Code != http.StatusNotModified {
		t.Fatalf("the same pig again = %d, want 304", again.Code)
	}
	for _, variant := range piglogin.Variants[1:] {
		if err := piglogin.SaveVariant(filepath.Join(home, ".pig"), variant.ID); err != nil {
			t.Fatal(err)
		}
		rec := get(tag)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s after another pig = %d, want 200", variant.ID, rec.Code)
		}
		tag = rec.Header().Get("ETag")
		img, err := png.Decode(rec.Body)
		if err != nil {
			t.Fatal(err)
		}
		squares, drawn := img.Bounds().Dx()/3, 0
		if img.Bounds().Dx() != img.Bounds().Dy() || squares != 14 && squares != 16 {
			t.Fatalf("%s is %v, want 14 or 16 squares each way", variant.ID, img.Bounds())
		}
		left, top := (16-squares)/2, (squares-14)/2
		for _, pixel := range piglogin.HeadPixels(variant) {
			if got := color.RGBAModel.Convert(img.At((pixel.X-left)*3+1, (pixel.Y+top)*3+1)); got != pixel.Color {
				t.Fatalf("%s square %d,%d = %v, want %v", variant.ID, pixel.X, pixel.Y, got, pixel.Color)
			}
		}
		for y := range squares {
			for x := range squares {
				if _, _, _, alpha := img.At(x*3+1, y*3+1).RGBA(); alpha != 0 {
					drawn++
				}
			}
		}
		if want := len(piglogin.HeadPixels(variant)); drawn != want {
			t.Errorf("%s draws %d squares, want %d", variant.ID, drawn, want)
		}
	}
}

// The easter egg's running pig wears the chosen sprite: its colors, and what it has on.
func TestRunningPigFollowsTheChosenSprite(t *testing.T) {
	t.Setenv("PIG_HOME", "")
	home := t.TempDir()
	s := &Server{cfg: Config{HomeDir: home}}
	looks := map[string]string{}
	for _, variant := range piglogin.Variants {
		if err := piglogin.SaveVariant(filepath.Join(home, ".pig"), variant.ID); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		s.wrapStaticPerf(http.HandlerFunc(s.handleLogo)).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/logo.png?run", nil))
		if other := looks[rec.Body.String()]; other != "" {
			t.Fatalf("%s runs as %s does", variant.ID, other)
		}
		looks[rec.Body.String()] = variant.ID
		img, err := png.Decode(rec.Body)
		if err != nil {
			t.Fatalf("%s: %v", variant.ID, err)
		}
		if got := img.Bounds().Size(); got.X != 4*38 || got.Y != 22 {
			t.Fatalf("%s is %v, want four frames of 38 by 22", variant.ID, got)
		}
		frames := map[string]bool{}
		for frame := range 4 {
			var drawn strings.Builder
			for y := range 22 {
				for x := range 38 {
					fmt.Fprint(&drawn, img.At(frame*38+x, y))
				}
			}
			frames[drawn.String()] = true
		}
		if len(frames) != 4 {
			t.Fatalf("%s has %d different frames, want 4", variant.ID, len(frames))
		}
	}
}
