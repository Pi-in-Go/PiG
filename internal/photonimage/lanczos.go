package photonimage

import (
	"image"
	"math"
)

// ResizeLanczos3 is Photon's `resize(image, width, height, SamplingFilter.Lanczos3)` (packages/durable/src/images/index.ts:102, and
// image-resize-core.ts tryEncodings in the coding agent): the image crate 0.24.9 `imageops::resize` with its Lanczos3 filter. It scales the
// rows first, into 32-bit floats, then the columns, with the weights, the window and the f32 arithmetic of that code, so the pixels are
// Photon's own. The four channels are filtered as stored, not premultiplied. An image already of the requested size is returned as a copy.
func ResizeLanczos3(src *image.NRGBA, width, height int) *image.NRGBA {
	bounds := src.Bounds()
	srcWidth, srcHeight := bounds.Dx(), bounds.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, width, height))
	if srcWidth == 0 || srcHeight == 0 || width == 0 || height == 0 {
		return dst
	}
	if srcWidth == width && srcHeight == height {
		for y := range height {
			copy(dst.Pix[y*dst.Stride:y*dst.Stride+width*4], src.Pix[y*src.Stride:y*src.Stride+width*4])
		}
		return dst
	}
	// A horizontal pass reads only its own vertically filtered row. Keep the horizontal windows instead of an entire float image.
	columns := make([]sampleColumn, width)
	// Each window spans at most twice the scaled support plus the two rounded endpoints. Clipping to the source can only shorten it.
	pool := make([]float32, 0, 2*lanczosSupport*max(srcWidth, width)+2*width)
	for x := range columns {
		left, weights := filterWindow(x, srcWidth, width, pool)
		columns[x] = sampleColumn{left: left, weights: weights}
		pool = weights[len(weights):]
	}
	row := make([]float32, srcWidth*4)
	var vertical []float32
	for y := range height {
		var top int
		top, vertical = filterWindow(y, srcHeight, height, vertical[:0])
		verticalSample(src, top, vertical, row)
		horizontalSample(row, columns, dst.Pix[y*dst.Stride:])
	}
	return dst
}

const lanczosSupport = 3

type sampleColumn struct {
	left    int
	weights []float32
}

// filterWindow is the part of one axis the output pixel at out is made of: the input pixels left..left+len(weights), with weights that sum
// to one (image 0.24.9 sample.rs, the loop head shared by horizontal_sample and vertical_sample).
func filterWindow(out, inSize, outSize int, scratch []float32) (left int, weights []float32) {
	ratio := float32(inSize) / float32(outSize)
	sratio := ratio
	if ratio < 1 {
		sratio = 1
	}
	srcSupport := float32(lanczosSupport * sratio)
	// The centre of the output pixel in the input.
	input := float32((float32(out) + 0.5) * ratio)
	l := int64(math.Floor(float64(float32(input - srcSupport)))) //portlint:allow numbers the window is finite and within the image plus its support
	l = min(max(l, 0), int64(inSize)-1)
	r := int64(math.Ceil(float64(float32(input + srcSupport)))) //portlint:allow numbers as above
	r = min(max(r, l+1), int64(inSize))
	// Back to the left edge of the pixel: the kernel treats the centre of a pixel as 0.
	input = float32(input - 0.5)
	weights = scratch
	if int64(cap(weights)) < r-l {
		weights = make([]float32, 0, r-l)
	}
	var sum float32
	for i := l; i < r; i++ {
		w := lanczos3(float32(float32(float32(i)-input) / sratio))
		weights = append(weights, w)
		sum = float32(sum + w)
	}
	for i := range weights {
		weights[i] = float32(weights[i] / sum)
	}
	return int(l), weights
}

// verticalSample computes one row of the float intermediate (image 0.24.9 vertical_sample).
func verticalSample(src *image.NRGBA, top int, weights, row []float32) {
	clear(row)
	for i, w := range weights {
		pixels := src.Pix[(top+i)*src.Stride:][:len(row)]
		for j, pixel := range pixels {
			row[j] = float32(row[j] + float32(float32(pixel)*w))
		}
	}
}

// horizontalSample rounds only after the second pass (image 0.24.9 horizontal_sample).
func horizontalSample(row []float32, columns []sampleColumn, dst []byte) {
	for x, column := range columns {
		var t0, t1, t2, t3 float32
		for i, w := range column.weights {
			p := row[(column.left+i)*4:][:4]
			t0 = float32(t0 + float32(p[0]*w))
			t1 = float32(t1 + float32(p[1]*w))
			t2 = float32(t2 + float32(p[2]*w))
			t3 = float32(t3 + float32(p[3]*w))
		}
		o := dst[x*4:][:4]
		o[0], o[1], o[2], o[3] = floatNearest(t0), floatNearest(t1), floatNearest(t2), floatNearest(t3)
	}
}

// floatNearest is `NumCast::from(FloatNearest(clamp(v, 0, 255)))`: the nearest byte, halves away from zero.
func floatNearest(v float32) uint8 {
	switch {
	case !(v > 0): // NaN too
		return 0
	case v >= 255:
		return 255
	}
	return uint8(float32(math.Round(float64(v)))) //portlint:allow numbers v is finite and in (0, 255) here: the switch takes NaN and both ends
}

// lanczos3 is the filter's kernel, `lanczos(3.0, x)`: sinc(x) * sinc(x / 3) inside the support, 0 outside.
func lanczos3(x float32) float32 {
	const t = float32(lanczosSupport)
	if float32(abs32(x)) < t {
		return float32(sinc(x) * sinc(float32(x/t)))
	}
	return 0
}

func sinc(x float32) float32 {
	if x == 0 {
		return 1
	}
	a := float32(x * float32(math.Pi))
	return float32(sinf(a) / a)
}

func abs32(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}
