package imageprocessing

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"image"
	"image/color"
	_ "image/jpeg" // image.DecodeConfig reads the JPEG results; the dimensions are the same for every decoder
	"image/png"
	"math/rand/v2"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/internal/pioracle"
)

type resizeStrategyCase struct {
	Data      string `json:"data"`
	MimeType  string `json:"mimeType"`
	MaxWidth  int    `json:"maxWidth,omitempty"`
	MaxHeight int    `json:"maxHeight,omitempty"`
	MaxBytes  int    `json:"maxBytes,omitempty"`
	Quality   int    `json:"jpegQuality,omitempty"`
}

type resizeStrategyResult struct {
	Null           bool   `json:"null"`
	DataSHA256     string `json:"dataSha256"`
	MimeType       string `json:"mimeType"`
	OriginalWidth  int    `json:"originalWidth"`
	OriginalHeight int    `json:"originalHeight"`
	Width          int    `json:"width"`
	Height         int    `json:"height"`
	WasResized     bool   `json:"wasResized"`
}

func decodeBase64(t *testing.T, s string) []byte {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Error(err)
	}
	return raw
}

// TestResizeImageDimensionStrategyMatchesPi runs image-resize-core.ts resizeImageInProcess (Photon) and PiG's ResizeImage over 200 seeded PNGs and option sets. Dimensions from 1 to
// 2,600 (narrow strips, squares, images just over or under each limit), maxWidth and maxHeight from 1 to 3,000, the default and a very large maxBytes, a one-byte maxBytes that nothing
// satisfies, and an unset or explicit mime type. The original and resulting size, whether the image was resized, whether Pi returns null, and the mime type must match, and the
// returned image must decode to the size it reports. The encoded bytes must match too, so the candidate that wins a tight maxBytes and the 0.75 shrink steps (reached only when every candidate misses maxBytes) are compared as well: PiG's PNG and JPEG encoders and its resize are ports of Photon's.
func TestResizeImageDimensionStrategyMatchesPi(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(20261125, 7))
	pickInt := func(xs ...int) int { return xs[rng.IntN(len(xs))] }
	dim := func() int {
		switch rng.IntN(4) {
		case 0:
			return pickInt(1, 2, 3, 7, 100, 1999, 2000, 2001, 2599)
		case 1:
			return 1 + rng.IntN(2600)
		}
		return 50 + rng.IntN(300)
	}
	type strategySpec struct {
		c      resizeStrategyCase
		width  int
		height int
	}
	specs := make([]strategySpec, 0, 200)
	for range 200 {
		width, height := dim(), dim()
		c := resizeStrategyCase{MimeType: []string{"image/png", "", "image/webp"}[rng.IntN(3)]}
		if rng.IntN(2) == 0 {
			c.MaxWidth = pickInt(1, 2, 7, 50, 99, 100, 640, 1000, 2000, 3000)
		}
		if rng.IntN(2) == 0 {
			c.MaxHeight = pickInt(1, 2, 7, 50, 99, 100, 640, 1000, 2000, 3000)
		}
		switch rng.IntN(5) {
		case 0:
			c.MaxBytes = 1
		case 1:
			c.MaxBytes = 1 << 40
		}
		if rng.IntN(3) == 0 {
			c.Quality = pickInt(1, 40, 85, 100)
		}
		if c.MaxBytes == 1 {
			// Nothing encodes to under one byte, so Pi and PiG both walk the whole shrink ladder and return null whatever the
			// image: only the size of the image changes how long that takes (Photon and x/image scale the full image on every rung).
			width, height = min(width, 100), min(height, 100)
		}
		specs = append(specs, strategySpec{c: c, width: width, height: height})
	}
	cases := make([]resizeStrategyCase, len(specs))
	var nextEnc atomic.Int64
	var encWG sync.WaitGroup
	var encErr atomic.Value
	for range min(runtime.GOMAXPROCS(0), max(1, len(specs))) {
		encWG.Go(func() {
			for {
				i := int(nextEnc.Add(1)) - 1
				if i >= len(specs) {
					return
				}
				sp := specs[i]
				img := image.NewNRGBA(image.Rect(0, 0, sp.width, sp.height))
				for y := 0; y < sp.height; y += 1 + sp.height/40 {
					for x := 0; x < sp.width; x += 1 + sp.width/40 {
						img.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: uint8(x ^ y), A: 255})
					}
				}
				var encoded bytes.Buffer
				if err := png.Encode(&encoded, img); err != nil {
					encErr.CompareAndSwap(nil, err)
					return
				}
				c := sp.c
				c.Data = base64.StdEncoding.EncodeToString(encoded.Bytes())
				cases[i] = c
			}
		})
	}
	encWG.Wait()
	if err, _ := encErr.Load().(error); err != nil {
		t.Fatal(err)
	}

	var want []resizeStrategyResult
	pioracle.RunGolden(t, "testdata/resize_strategy_oracle_golden.json.gz", `
const { resizeImageInProcess } = await load("pi-coding-agent/utils/image-resize-core.js");
const { createHash } = await import("node:crypto");
const out = [];
for (const c of input) {
	const options = {};
	for (const key of ["maxWidth", "maxHeight", "maxBytes", "jpegQuality"]) if (c[key]) options[key] = c[key];
	const result = await resizeImageInProcess(new Uint8Array(Buffer.from(c.data, "base64")), c.mimeType, options);
	if (result === null) {
		out.push({ null: true });
	} else {
		const raw = Buffer.from(result.data, "base64");
		if (raw.length === 0) throw new Error("empty Pi image");
		out.push({ null: false, mimeType: result.mimeType, originalWidth: result.originalWidth, originalHeight: result.originalHeight, width: result.width, height: result.height, wasResized: result.wasResized, dataSha256: createHash("sha256").update(raw).digest("hex") });
	}
}
emit(out);`, cases, &want)

	// The cases are independent and a ResizeImage call is single-threaded, so run them on every CPU and compare in case order.
	type resizeOutcome struct {
		got ResizedImage
		err error
	}
	outcomes := make([]resizeOutcome, len(cases))
	var next atomic.Int64
	var wg sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= len(cases) {
					return
				}
				c := cases[i]
				outcomes[i].got, outcomes[i].err = ResizeImage(decodeBase64(t, c.Data), c.MimeType, &ai.ModelImageResizeOptions{MaxWidth: c.MaxWidth, MaxHeight: c.MaxHeight, MaxBytes: c.MaxBytes, JPEGQuality: c.Quality})
			}
		})
	}
	wg.Wait()
	failures := 0
	for i, c := range cases {
		got, err := outcomes[i].got, outcomes[i].err
		gotResult := resizeStrategyResult{Null: err != nil}
		if err == nil {
			sum := sha256.Sum256(got.Bytes())
			gotResult = resizeStrategyResult{MimeType: got.MimeType, OriginalWidth: got.OriginalWidth, OriginalHeight: got.OriginalHeight, Width: got.Width, Height: got.Height, WasResized: got.WasResized, DataSHA256: hex.EncodeToString(sum[:])}
			if config, _, decodeErr := image.DecodeConfig(bytes.NewReader(got.Bytes())); decodeErr != nil || config.Width != got.Width || config.Height != got.Height {
				t.Errorf("case %d: PiG's image decodes to %+v (%v), not the %dx%d it reports", i, config, decodeErr, got.Width, got.Height)
			}
		}
		expected := want[i]
		if gotResult != expected {
			failures++
			if failures <= 8 {
				t.Errorf("case %d (%+v, %d bytes)\n Go %+v\n Pi %+v", i, resizeStrategyCase{MimeType: c.MimeType, MaxWidth: c.MaxWidth, MaxHeight: c.MaxHeight, MaxBytes: c.MaxBytes, Quality: c.Quality}, len(decodeBase64(t, c.Data)), gotResult, expected)
			}
		}
	}
	t.Logf("%d cases, %d failures", len(cases), failures)
}
