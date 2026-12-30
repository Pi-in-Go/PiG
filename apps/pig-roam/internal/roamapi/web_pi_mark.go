package roamapi

import (
	"fmt"
	"strings"
)

// Pi mark SVG cells and renderer (apps/p4/src/api/v1/web/pi-mark.ts).
// Uses SVG presentation attributes only (never inline CSS attributes).

// PiMarkCell describes one crisp pixel rectangle of the 4x4 Pi mark.
type PiMarkCell struct {
	Fill   string
	Width  int
	Height int
	X      int
	Y      int
}

// PiMarkCells holds the 5 cells of the brand pixel π mark.
var PiMarkCells = []PiMarkCell{
	{Fill: "rgb(228 138 122)", Width: 3, Height: 1, X: 0, Y: 0},
	{Fill: "rgb(228 138 122)", Width: 1, Height: 1, X: 2, Y: 1},
	{Fill: "rgb(79 142 179)", Width: 1, Height: 3, X: 0, Y: 1},
	{Fill: "rgb(79 142 179)", Width: 1, Height: 1, X: 1, Y: 2},
	{Fill: "rgb(234 182 93)", Width: 1, Height: 2, X: 3, Y: 2},
}

// PiMarkSVG renders the decorative Pi mark SVG at size px.
func PiMarkSVG(size int) string {
	var b strings.Builder
	fmt.Fprintf(
		&b,
		`<svg aria-hidden="true" height="%d" shape-rendering="crispEdges" viewBox="0 0 4 4" width="%d" xmlns="http://www.w3.org/2000/svg">`,
		size, size,
	)
	for _, c := range PiMarkCells {
		fmt.Fprintf(&b, `<rect fill="%s" height="%d" width="%d" x="%d" y="%d"/>`, c.Fill, c.Height, c.Width, c.X, c.Y)
	}
	b.WriteString(`</svg>`)
	return b.String()
}
