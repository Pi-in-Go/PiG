package photonimage

import (
	"bytes"
	"image"
	"math/rand/v2"
	"testing"
)

func TestResizeLanczos3PaddedSubimages(t *testing.T) {
	rng := rand.New(rand.NewPCG(41, 17))
	for range 64 {
		w, h := 1+rng.IntN(90), 1+rng.IntN(90)
		parent := image.NewNRGBA(image.Rect(-20, -17, w+12, h+15))
		for i := range parent.Pix {
			parent.Pix[i] = byte(rng.Uint32())
		}
		sub := parent.SubImage(image.Rect(-5, 7, w-5, h+7)).(*image.NRGBA)
		packed := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			copy(packed.Pix[y*packed.Stride:][:w*4], sub.Pix[y*sub.Stride:][:w*4])
		}
		for _, size := range []image.Point{{1, 1}, {1, h + 1}, {w + 1, 1}, {w, h}, {w * 2, h * 2}, {w/2 + 1, h/2 + 1}} {
			got := ResizeLanczos3(sub, size.X, size.Y)
			want := ResizeLanczos3(packed, size.X, size.Y)
			if got.Rect != want.Rect || !bytes.Equal(got.Pix, want.Pix) {
				t.Fatalf("%v stride %d to %v differs from the same packed pixels", sub.Rect, sub.Stride, size)
			}
		}
	}
}

func BenchmarkResizeLanczos3Photo(b *testing.B) {
	src := image.NewNRGBA(image.Rect(0, 0, 1024, 768))
	rng := rand.New(rand.NewPCG(41, 17))
	for i := range src.Pix {
		src.Pix[i] = byte(rng.Uint32())
	}
	b.ReportAllocs()
	for b.Loop() {
		ResizeLanczos3(src, 640, 480)
	}
}
