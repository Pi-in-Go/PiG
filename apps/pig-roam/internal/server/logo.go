// SPDX-License-Identifier: MIT

package server

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/Pi-in-Go/PiG/coding/piglogin"
)

// logoSquare is how many pixels of the logo each square of the pig takes, as in static/logo.png.
const logoSquare = 3

// handleLogo serves the pig that `/sprite` chose in the terminal. It is read on each request, so a new choice shows on
// the next page load; the entity tag spares the bytes when it is the same. With ?run it is the pig running, for the
// easter egg.
func (s *Server) handleLogo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	draw := logoPNG
	if r.URL.Query().Has("run") {
		draw = logoRunPNG
	}
	data, err := draw(piglogin.LoadVariant(s.pigHome()))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

// pigHome is the directory where pig keeps its state: PIG_HOME, or .pig in the home directory.
func (s *Server) pigHome() string {
	if root := strings.TrimSpace(os.Getenv("PIG_HOME")); root != "" && s.cfg.IsolatedRoot == "" {
		return root
	}
	home := strings.TrimSpace(s.cfg.HomeDir)
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	return filepath.Join(home, ".pig")
}

// logoPNG draws a sprite on a clear square. A pig that leaves the outer columns empty, as most do, is drawn without
// them, so its squares stay whole at 14 and 28 pixels.
func logoPNG(variant piglogin.Variant) ([]byte, error) {
	if piglogin.SameHead(variant, piglogin.Default()) {
		return staticFS.ReadFile("static/logo.png")
	}
	pixels := piglogin.HeadPixels(variant)
	size, left, top := piglogin.HeadWidth-2, 1, 0
	for _, pixel := range pixels {
		if pixel.X == 0 || pixel.X == piglogin.HeadWidth-1 {
			size, left, top = piglogin.HeadWidth, 0, (piglogin.HeadWidth-piglogin.HeadHeight)/2
			break
		}
	}
	img := image.NewNRGBA(image.Rect(0, 0, size*logoSquare, size*logoSquare))
	for _, pixel := range pixels {
		at := image.Pt((pixel.X-left)*logoSquare, (pixel.Y+top)*logoSquare)
		draw.Draw(img, image.Rectangle{Min: at, Max: at.Add(image.Pt(logoSquare, logoSquare))}, image.NewUniform(pixel.Color), image.Point{}, draw.Src)
	}
	var out bytes.Buffer
	err := png.Encode(&out, img)
	return out.Bytes(), err
}
