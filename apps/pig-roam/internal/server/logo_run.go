// SPDX-License-Identifier: MIT

package server

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"

	"github.com/Pi-in-Go/PiG/coding/piglogin"
)

// The running pig of PiG's logo animation (D87), in the look of the sprite that `/sprite` chose. PiG draws it from
// internal/codingagent/pig_logo_run.go, which Roam cannot import: the art, the colors and the run are its.

type rgb = [3]float64

func mix(a, b rgb, amount float64) rgb {
	return rgb{a[0] + (b[0]-a[0])*amount, a[1] + (b[1]-a[1])*amount, a[2] + (b[2]-a[2])*amount}
}

// pigRunBody is the running pig without legs, facing right, in pixels: outline ('O'), inner ear ('e'), back highlight
// ('p'), body ('P'), belly shade ('D'), eye ('W' and 'K'), cheek ('b') and snout ('s') with nostrils ('K').
var pigRunBody = [...]string{
	"......................OOOO.....OOOO...",
	"......................OeeeOOOOOeeeO...",
	"......................OeeePPPPPeeeO...",
	".OOO..................OpppppppPPPPPO..",
	"OPPPO..OOOOOOOOOOOOOOOPPPPPPPPPPPPPPO.",
	"OPO.O.OPPpppppppppppPPPPPPPPWWPPPPPPO.",
	".OPPOOPpppPPPPPPPPPPPPPPPPPPWKPPPPPPO.",
	"....OPPPPPPPPPPPPPPPPPPPPPPPPPPPssssO.",
	"....OPPPPPPPPPPPPPPPPPPPPPPPPPPssssssO",
	"....OPPPPPPPPPPPPPPPPPPPPPPPPPPssKsKsO",
	"....OPPPPPPPPPPPPPPPPPPPPPPPbbbPsssssO",
	"....OPPPPPPPPPPPPPPPPPPPPPPPPPPPssssO.",
	"....OPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPO..",
	"....OPPPPPPPPPPPPPPPPPPPPPPPPPPPPPO...",
	".....ODDDDDDDDDDDDDDDDDDDDOOOOOOOO....",
	"......ODDDDDDDDDDDDDDDDDDDO...........",
	".......OOOOOOOOOOOOOOOOOOO............",
}

const (
	pigRunWidth = 38
	// pigRunLegRows is the height of a leg below the body's last row; the leg's first row overlaps that row.
	pigRunLegRows = 4
	// pigRunHeight is the pixel height of the running pig: the body, the legs and one pixel of bob.
	pigRunHeight = len(pigRunBody) + pigRunLegRows + 1
)

// pigRunLegColumns are the left columns of the four legs: far hind, near hind, far front, near front.
var pigRunLegColumns = [4]int{6, 10, 20, 24}

// pigRunFrames is the run cycle: each leg's horizontal reach at the hoof, in pixels, and how far the body is lifted.
var pigRunFrames = [4]struct {
	reach [4]int
	lift  int
}{
	{reach: [4]int{-2, -3, 3, 2}, lift: 0},
	{reach: [4]int{0, -1, 1, 0}, lift: 1},
	{reach: [4]int{2, 3, -3, -2}, lift: 0},
	{reach: [4]int{0, 1, -1, 0}, lift: 1},
}

// Accessory overlays keep a character's look on the running pig: '.' keeps the base pixel. Each symbol takes the sprite's
// palette color.
var pigRunAccessories = map[string][]string{
	// The sheriff's hat with its gold star, on the head.
	"sheriff": {
		"........................HHHHHHHH......",
		"........................HhhSShhH......",
		"....................HHHHHHHHHHHHHHHH..",
	},
	// Vader's red chest panel lights.
	"darth-vader": {
		"",
		"",
		"",
		"",
		"",
		"",
		"",
		"",
		"",
		"",
		".....................bbsb.............",
	},
	// Kratos's red tattoo from the back over the head.
	"kratos": {
		"",
		"",
		"",
		"..........................RRR.........",
		"........................RRR...........",
		".........RRRRRRRRRRRRRRRR.............",
		".......RRR............................",
		".......R..............................",
		".......R..............................",
		".......RR.............................",
		"........RRR...........................",
	},
	// Piglet's striped shirt on the body.
	"piglet": {
		"",
		"",
		"",
		"",
		"",
		"",
		"",
		"",
		"......RRRRRRRRRRRRRRRRRRRR............",
		"......rrrrrrrrrrrrrrrrrrrr............",
		"......RRRRRRRRRRRRRRRRRRRR............",
		"......rrrrrrrrrrrrrrrrrrrr............",
		"......RRRRRRRRRRRRRRRRRRRR............",
		"......rrrrrrrrrrrrrrrrrrr.............",
	},
	// Spider-Ham's web lines.
	"spider-ham": {
		"",
		"",
		"",
		"",
		"",
		"..........r.......r.......r...........",
		"..........r.......r.......r...........",
		"......rrrrrrrrrrrrrrrrrrrrrr..........",
		"..........r.......r.......r...........",
		"..........r.......r.......r...........",
		"......rrrrrrrrrrrrrrrrrrrrrr..........",
		"..........r.......r.......r...........",
		"..........r.......r.......r...........",
	},
	// PiGrogu's robe over the body.
	"pigrogu": {
		"",
		"",
		"",
		"",
		"",
		"",
		"",
		"",
		"",
		"",
		"......BBBBBBBBBBBBBBBBBBB.............",
		"......BBBBBBBBBBBBBBBBBBBB............",
		"......BBBBBBBBBBBBBBBBBBBBB...........",
		"......BBBBBBBBBBBBBBBBBBBB............",
		"......bbbbbbbbbbbbbbbbbbb.............",
	},
}

// pigRunHats are the accessory symbols drawn over the outline and outside the body; other accessory pixels color only the
// body's inside.
var pigRunHats = map[byte]bool{'H': true, 'h': true, 'S': true}

// pigRunPalette is the running pig's colors for variant. A symbol the head draws takes the head's color; otherwise the
// body is the head's most common color other than its outline (Kratos's skin, Spider-Ham's suit) and the highlight, shade,
// snout, cheek and inner ear are mixed from it. A body too dark for a dark outline (Vader) is outlined in its highlight.
func pigRunPalette(variant piglogin.Variant) map[byte]rgb {
	palette := piglogin.MascotPalette(variant)
	drawn := map[byte]bool{}
	counts := map[byte]int{}
	var common byte
	for _, pixel := range piglogin.HeadPixels(variant) {
		drawn[pixel.Symbol] = true
		counts[pixel.Symbol]++
		if pixel.Symbol != 'O' && (common == 0 || counts[pixel.Symbol] > counts[common]) {
			common = pixel.Symbol
		}
	}
	toRgb := func(symbol byte) rgb {
		value := palette[symbol]
		return rgb{float64(value.R), float64(value.G), float64(value.B)}
	}
	colors := map[byte]rgb{}
	for symbol := range palette {
		if symbol != '.' {
			colors[symbol] = toRgb(symbol)
		}
	}
	body := toRgb(common)
	if drawn['P'] {
		body = toRgb('P')
	}
	colors['P'] = body
	derive := func(symbol byte, from rgb, amount float64) {
		if !drawn[symbol] {
			colors[symbol] = mix(body, from, amount)
		}
	}
	derive('p', rgb{255, 255, 255}, 0.3)
	derive('s', rgb{0, 0, 0}, 0.2)
	derive('b', rgb{232, 120, 140}, 0.5)
	derive('e', rgb{0, 0, 0}, 0.12)
	colors['D'] = mix(body, rgb{0, 0, 0}, 0.22)
	if 0.299*body[0]+0.587*body[1]+0.114*body[2] < 48 {
		colors['O'] = toRgb('p')
		colors['D'] = toRgb('s')
	}
	if _, ok := colors['W']; !ok {
		colors['W'] = rgb{255, 255, 255}
	}
	if _, ok := colors['K']; !ok {
		colors['K'] = colors['O']
	}
	return colors
}

// pigRunPixels is frame of the running pig as pigRunWidth by pigRunHeight pixels, each a palette symbol or '.'.
func pigRunPixels(variantID string, frame int) [][]byte {
	f := pigRunFrames[frame%len(pigRunFrames)]
	grid := make([][]byte, pigRunHeight)
	for y := range grid {
		grid[y] = []byte(strings.Repeat(".", pigRunWidth))
	}
	top := 1 - f.lift
	legTop := top + len(pigRunBody) - 1
	drawLeg := func(leg int, inner byte) {
		for row := range pigRunLegRows + 1 {
			shift := int(math.Round(float64(f.reach[leg]*row) / float64(pigRunLegRows)))
			x := pigRunLegColumns[leg] + shift
			y := legTop + row
			if y >= pigRunHeight {
				break
			}
			for dx, symbol := range []byte{'O', inner, inner, inner, 'O'} {
				if row == pigRunLegRows {
					symbol = 'O'
				}
				if column := x + dx; column >= 0 && column < pigRunWidth {
					grid[y][column] = symbol
				}
			}
		}
	}
	// The far legs are behind the body and shaded; the near legs are drawn over the body's lower edge.
	drawLeg(0, 'D')
	drawLeg(2, 'D')
	accessory := pigRunAccessories[variantID]
	for y, row := range pigRunBody {
		for x := range len(row) {
			symbol := row[x]
			if y < len(accessory) && x < len(accessory[y]) && accessory[y][x] != '.' && (pigRunHats[accessory[y][x]] || (symbol != '.' && symbol != 'O' && symbol != 'W' && symbol != 'K')) {
				symbol = accessory[y][x]
			}
			if symbol != '.' {
				grid[top+y][x] = symbol
			}
		}
	}
	drawLeg(1, 'P')
	drawLeg(3, 'P')
	return grid
}

// logoRunPNG draws the frames of the run side by side, a pixel for each square.
func logoRunPNG(variant piglogin.Variant) ([]byte, error) {
	colors := pigRunPalette(variant)
	img := image.NewNRGBA(image.Rect(0, 0, pigRunWidth*len(pigRunFrames), pigRunHeight))
	for frame := range pigRunFrames {
		for y, row := range pigRunPixels(variant.ID, frame) {
			for x, symbol := range row {
				if symbol == '.' {
					continue
				}
				c, ok := colors[symbol]
				if !ok {
					c = colors['P']
				}
				img.SetNRGBA(frame*pigRunWidth+x, y, color.NRGBA{uint8(math.Round(c[0])), uint8(math.Round(c[1])), uint8(math.Round(c[2])), 255})
			}
		}
	}
	var out bytes.Buffer
	err := png.Encode(&out, img)
	return out.Bytes(), err
}
