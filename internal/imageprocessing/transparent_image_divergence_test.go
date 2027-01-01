// SPDX-License-Identifier: MIT

package imageprocessing

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
)

func shouldPreserveTransparentPixels(in []byte) bool {
	switch DetectSupportedImageMimeType(in) {
	case "image/png", "image/webp", "image/gif":
		return true
	default:
		return false
	}
}

func imageHasHiddenTransparentColors(img image.Image) bool {
	m, ok := img.(*image.NRGBA)
	if !ok {
		return false
	}
	rect := m.Rect
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		row := m.Pix[m.PixOffset(rect.Min.X, y):]
		for x := range rect.Dx() {
			p := row[x*4 : x*4+4]
			if p[3] == 0 && (p[0] != 0 || p[1] != 0 || p[2] != 0) {
				return true
			}
		}
	}
	return false
}

// allowsTransparentJPEGProtectionDivergence is the explicit parity allowance for D666:
// Pi chooses JPEG for a resized source PNG, WebP or GIF with hidden RGB under fully
// transparent pixels, while PiG intentionally keeps PNG so the hidden colors cannot
// become visible.
func allowsTransparentJPEGProtectionDivergence(c processImageCase, raw []byte, got, want processImageOutcome) bool {
	if !c.AutoResize || !got.OK || !want.OK || got.Hints != want.Hints || got.Message != want.Message {
		return false
	}
	if got.MimeType != "image/png" || want.MimeType != "image/jpeg" || got.SHA256 == want.SHA256 {
		return false
	}
	src, err := decodeAutoOriented(raw)
	return err == nil && shouldPreserveTransparentPixels(raw) && imageHasHiddenTransparentColors(src)
}

// transparentPhotoLikePNG creates a noisy RGBA PNG whose PNG encoding is larger
// than JPEG, with hidden RGB values under a fully transparent top region, or an
// opaque image when transparentHeight is zero.
func transparentPhotoLikePNG(t *testing.T, width, height, transparentHeight int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	seed := 1
	for y := range height {
		for x := range width {
			seed = (seed*1103515245 + 12345) & 0x7fffffff
			noise := seed % 6
			i := img.PixOffset(x, y)
			img.Pix[i] = uint8(int(float64(x)/float64(width)*200) + noise)
			img.Pix[i+1] = uint8(int(float64(y)/float64(height)*200) + noise)
			img.Pix[i+2] = uint8(int(128+math.Sin(float64(x)/30)*60) + noise)
			if y < transparentHeight {
				img.Pix[i+3] = 0
			} else {
				img.Pix[i+3] = 255
			}
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func decodedNRGBA(t *testing.T, input []byte) *image.NRGBA {
	t.Helper()
	decoded, _, err := image.Decode(bytes.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	return toNRGBA(decoded)
}

// Issue #655: a transparent image must stay PNG when a JPEG would be smaller,
// because JPEG exposes RGB values stored under transparent pixels.
func TestResizeImageKeepsTransparencyWhenJPEGIsSmaller(t *testing.T) {
	t.Parallel()
	input := transparentPhotoLikePNG(t, 1200, 800, 800/3)
	source := decodedNRGBA(t, input)
	resized := resizeImage(source, 1000, 667)
	pngBytes, err := encodePNG(resized)
	if err != nil {
		t.Fatal(err)
	}
	jpegBytes, err := encodeJPEG(resized, JPEGQuality)
	if err != nil {
		t.Fatal(err)
	}
	if len(jpegBytes) >= len(pngBytes) {
		t.Fatalf("fixture: JPEG %d must be smaller than PNG %d", len(jpegBytes), len(pngBytes))
	}

	result, err := resizeDetected(input, &ai.ModelImageResizeOptions{MaxWidth: 1000, MaxHeight: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if !result.WasResized || result.MimeType != "image/png" || result.Width != 1000 || result.Height != 667 {
		t.Fatalf("result = %s %dx%d resized=%v, want a resized image/png of 1000x667", result.MimeType, result.Width, result.Height, result.WasResized)
	}
	decoded, _, err := image.Decode(bytes.NewReader(result.Bytes()))
	if err != nil {
		t.Fatalf("decode %s: %v", result.MimeType, err)
	}
	if !imageHasAlpha(decoded) || !imageHasHiddenTransparentColors(decoded) {
		t.Fatal("transparent input lost its alpha channel or hidden transparent colors")
	}
	bounds := decoded.Bounds()
	if bounds.Dx() != 1000 || bounds.Dy() != 667 {
		t.Fatalf("decoded bounds = %v, want 1000x667", bounds)
	}
	// The fully transparent top band must stay transparent after the
	// premultiplied-aware decode: JPEG would have made every pixel opaque and
	// exposed the hidden RGB as color blocks.
	for y := bounds.Min.Y; y < bounds.Min.Y+100; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if _, _, _, a := decoded.At(x, y).RGBA(); a != 0 {
				t.Fatalf("resized transparent band at (%d,%d) has alpha %d, want 0", x, y, a)
			}
		}
	}
	if _, _, _, a := decoded.At(bounds.Dx()/2, bounds.Dy()*2/3).RGBA(); a != 0xffff {
		t.Fatalf("resized opaque centre has alpha %d, want 65535", a)
	}
}

// An in-limit transparent PNG stays on the no-resize fast path: it pays no
// transparency scan and returns the caller's bytes under the declared type.
func TestResizeImageTransparentFastPathAndBoundaries(t *testing.T) {
	t.Parallel()
	input := transparentPhotoLikePNG(t, 64, 32, 16)
	base64Size := encodedSizeBase64(input)
	for _, tc := range []struct {
		name    string
		options *ai.ModelImageResizeOptions
	}{
		{"within all limits", &ai.ModelImageResizeOptions{MaxWidth: 64, MaxHeight: 32, MaxBytes: base64Size + 1}},
		{"at the width and height limits", &ai.ModelImageResizeOptions{MaxWidth: 64, MaxHeight: 32, MaxBytes: 1 << 30}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := resizeDetected(input, tc.options)
			if err != nil {
				t.Fatal(err)
			}
			if result.WasResized || result.MimeType != "image/png" || !bytes.Equal(result.Bytes(), input) || result.Width != 64 || result.Height != 32 {
				t.Fatalf("result = %s %dx%d resized=%v bytesEqual=%v, want unchanged image/png", result.MimeType, result.Width, result.Height, result.WasResized, bytes.Equal(result.Bytes(), input))
			}
		})
	}
	for _, tc := range []struct {
		name               string
		options            *ai.ModelImageResizeOptions
		wantWidth, wantHgt int
	}{
		{"one pixel over the width limit", &ai.ModelImageResizeOptions{MaxWidth: 63, MaxHeight: 32, MaxBytes: 1 << 30}, 63, 32},
		{"one pixel over the height limit", &ai.ModelImageResizeOptions{MaxWidth: 64, MaxHeight: 31, MaxBytes: 1 << 30}, 62, 31},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := resizeDetected(input, tc.options)
			if err != nil {
				t.Fatal(err)
			}
			if !result.WasResized || result.MimeType != "image/png" || result.Width != tc.wantWidth || result.Height != tc.wantHgt {
				t.Fatalf("result = %s %dx%d resized=%v, want resized image/png of %dx%d", result.MimeType, result.Width, result.Height, result.WasResized, tc.wantWidth, tc.wantHgt)
			}
		})
	}
	result, err := resizeDetected(input, &ai.ModelImageResizeOptions{MaxWidth: 64, MaxHeight: 32, MaxBytes: base64Size})
	if err != nil || !result.WasResized || result.MimeType != "image/png" {
		t.Fatalf("at the byte limit: %s resized=%v err=%v, want a resized image/png", result.MimeType, result.WasResized, err)
	}
}

// A protected transparent PNG that does not fit at the first rung continues
// the shrink ladder with PNG instead of falling back to JPEG or panicking.
func TestResizeImageTransparentShrinkLadder(t *testing.T) {
	t.Parallel()
	input := transparentPhotoLikePNG(t, 96, 64, 24)
	result, err := resizeDetected(input, &ai.ModelImageResizeOptions{MaxWidth: 96, MaxHeight: 64, MaxBytes: 200})
	if err != nil {
		t.Fatal(err)
	}
	if !result.WasResized || result.MimeType != "image/png" || (result.Width == 96 && result.Height == 64) {
		t.Fatalf("result = %s %dx%d resized=%v, want a shrunk image/png", result.MimeType, result.Width, result.Height, result.WasResized)
	}
}

// Opaque PNG and JPEG inputs keep Pi's existing format choice.
func TestOpaqueImagesKeepPiJPEGChoice(t *testing.T) {
	t.Parallel()
	t.Run("opaque PNG still picks the smaller JPEG", func(t *testing.T) {
		opaque := transparentPhotoLikePNG(t, 1200, 800, 0)
		source := decodedNRGBA(t, opaque)
		resized := resizeImage(source, 1000, 667)
		pngBytes, err := encodePNG(resized)
		if err != nil {
			t.Fatal(err)
		}
		jpegBytes, err := encodeJPEG(resized, JPEGQuality)
		if err != nil {
			t.Fatal(err)
		}
		if len(jpegBytes) >= len(pngBytes) {
			t.Fatalf("fixture: JPEG %d must be smaller than PNG %d", len(jpegBytes), len(pngBytes))
		}
		result, err := resizeDetected(opaque, &ai.ModelImageResizeOptions{MaxWidth: 1000, MaxHeight: 1000})
		if err != nil {
			t.Fatal(err)
		}
		if !result.WasResized || result.MimeType != "image/jpeg" || result.Width != 1000 {
			t.Fatalf("opaque PNG returned %s %dx%d resized=%v, want a resized image/jpeg", result.MimeType, result.Width, result.Height, result.WasResized)
		}
	})
	t.Run("opaque JPEG within limits is unchanged", func(t *testing.T) {
		input := upstreamImageFixture(t, "TINY_JPEG.jpg")
		result, err := resizeDetected(input, &ai.ModelImageResizeOptions{MaxWidth: 100, MaxHeight: 100, MaxBytes: 1 << 20})
		if err != nil {
			t.Fatal(err)
		}
		if result.WasResized || result.MimeType != "image/jpeg" || !bytes.Equal(result.Bytes(), input) {
			t.Fatalf("opaque JPEG returned %s resized=%v bytesEqual=%v, want unchanged image/jpeg", result.MimeType, result.WasResized, bytes.Equal(result.Bytes(), input))
		}
	})
}
