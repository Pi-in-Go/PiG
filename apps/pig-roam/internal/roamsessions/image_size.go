package roamsessions

import (
	"encoding/base64"
	"encoding/binary"
)

// An image's size in pixels from the header of its base64 data (PNG, GIF, WebP,
// JPEG), decoding base64 incrementally a chunk at a time and stopping at the
// size. JPEG width and height are swapped when EXIF orientation 5..8 turns it.
// Upstream: apps/p4/plugins/sessions/image-size.ts.

// imageSizeChunk is the initial number of bytes decoded from base64 (upstream CHUNK = 16_384).
const imageSizeChunk = 16_384

// ImageDimensions is an image's width and height in pixels.
type ImageDimensions struct {
	Width  int
	Height int
}

// ImageSize extracts the pixel dimensions from the header of base64-encoded
// image data for PNG, GIF, WebP (VP8, VP8L, VP8X), and JPEG (with EXIF
// orientation 5..8 rotation). Returns (zero, false) for unknown formats or
// truncated/malformed headers.
// Upstream: apps/p4/plugins/sessions/image-size.ts (`imageSize`).
func ImageSize(data, mimeType string) (ImageDimensions, bool) {
	p := &b64Prefix{data: data}
	switch mimeType {
	case "image/png":
		if _, ok := p.at(23); !ok {
			return ImageDimensions{}, false
		}
		return ImageDimensions{Width: int(p.u32(16)), Height: int(p.u32(20))}, true
	case "image/gif":
		if _, ok := p.at(9); !ok {
			return ImageDimensions{}, false
		}
		return ImageDimensions{Width: int(p.u16le(6)), Height: int(p.u16le(8))}, true
	case "image/webp":
		return webpSize(p)
	case "image/jpeg":
		return jpegSize(p)
	default:
		return ImageDimensions{}, false
	}
}

func webpSize(p *b64Prefix) (ImageDimensions, bool) {
	if _, ok := p.at(29); !ok {
		return ImageDimensions{}, false
	}
	b12, _ := p.at(12)
	b13, _ := p.at(13)
	b14, _ := p.at(14)
	b15, _ := p.at(15)
	chunk := string([]byte{b12, b13, b14, b15})
	switch chunk {
	case "VP8 ":
		return ImageDimensions{
			Width:  int(p.u16le(26) & 0x3fff),
			Height: int(p.u16le(28) & 0x3fff),
		}, true
	case "VP8L":
		b21, _ := p.at(21)
		b22, _ := p.at(22)
		b23, _ := p.at(23)
		b24, _ := p.at(24)
		bits := uint32(b21) | (uint32(b22) << 8) | (uint32(b23) << 16) | (uint32(b24) << 24)
		return ImageDimensions{
			Width:  int(bits&0x3fff) + 1,
			Height: int((bits>>14)&0x3fff) + 1,
		}, true
	case "VP8X":
		return ImageDimensions{
			Width:  int(p.u24le(24)) + 1,
			Height: int(p.u24le(27)) + 1,
		}, true
	default:
		return ImageDimensions{}, false
	}
}

func jpegSize(p *b64Prefix) (ImageDimensions, bool) {
	b0, ok0 := p.at(0)
	b1, ok1 := p.at(1)
	if !ok0 || !ok1 || b0 != 0xff || b1 != 0xd8 {
		return ImageDimensions{}, false
	}
	offset := 2
	turned := false
	for {
		b, ok := p.at(offset)
		if !ok || b != 0xff {
			return ImageDimensions{}, false
		}
		// Skip fill bytes (0xFF) before a marker.
		for {
			next, ok := p.at(offset + 1)
			if !ok || next != 0xff {
				break
			}
			offset++
		}
		if _, ok := p.at(offset + 8); !ok {
			return ImageDimensions{}, false
		}
		marker, _ := p.at(offset + 1)
		length := int(p.u16(offset + 2))
		// APP1 is EXIF or XMP, often both with EXIF first: !turned keeps a later XMP from resetting.
		if marker == 0xe1 && !turned {
			turned = exifTurned(p, offset+4, offset+2+length)
		}
		// SOF0 to SOF15, excluding DHT (C4), JPG (C8), and DAC (CC).
		if marker >= 0xc0 && marker <= 0xcf && marker != 0xc4 && marker != 0xc8 && marker != 0xcc {
			width := int(p.u16(offset + 7))
			height := int(p.u16(offset + 5))
			if turned {
				return ImageDimensions{Width: height, Height: width}, true
			}
			return ImageDimensions{Width: width, Height: height}, true
		}
		if length < 2 {
			return ImageDimensions{}, false
		}
		offset += 2 + length
	}
}

func exifTurned(p *b64Prefix, start, end int) bool {
	if end-start < 14 {
		return false
	}
	if _, ok := p.at(start + 13); !ok {
		return false
	}
	if p.u32(start) != 0x45786966 { // "Exif"
		return false
	}
	tiff := start + 6
	little := p.u16(tiff) == 0x4949
	u16 := func(idx int) uint16 {
		if little {
			return p.u16le(idx)
		}
		return p.u16(idx)
	}
	u32 := func(idx int) uint32 {
		if little {
			return p.u32le(idx)
		}
		return p.u32(idx)
	}
	directory := tiff + int(u32(tiff+4))
	if directory < tiff || directory+2 > end {
		return false
	}
	if _, ok := p.at(directory + 1); !ok {
		return false
	}
	count := int(u16(directory))
	for i := 0; i < count; i++ {
		entry := directory + 2 + i*12
		if entry+12 > end {
			return false
		}
		if _, ok := p.at(entry + 11); !ok {
			return false
		}
		if u16(entry) == 0x0112 {
			orientation := u16(entry + 8)
			return orientation >= 5 && orientation <= 8
		}
	}
	return false
}

type b64Prefix struct {
	data  string
	bytes []byte
	chars int
}

func (p *b64Prefix) at(index int) (byte, bool) {
	if index < 0 {
		return 0, false
	}
	for index >= len(p.bytes) {
		if p.chars >= len(p.data) {
			return 0, false
		}
		target := index + 1
		if len(p.bytes)*2 > target {
			target = len(p.bytes) * 2
		}
		if imageSizeChunk > target {
			target = imageSizeChunk
		}
		end := ((target + 2) / 3) * 4
		if end > len(p.data) {
			end = len(p.data)
		}
		if end <= p.chars {
			return 0, false
		}
		chunk := p.data[p.chars:end]
		decoded, err := base64.StdEncoding.DecodeString(chunk)
		if err != nil {
			decoded, err = base64.RawStdEncoding.DecodeString(chunk)
			if err != nil {
				return 0, false
			}
		}
		p.chars = end
		if len(decoded) == 0 {
			return 0, false
		}
		p.bytes = append(p.bytes, decoded...)
	}
	return p.bytes[index], true
}

func (p *b64Prefix) u16(index int) uint16 {
	return binary.BigEndian.Uint16(p.bytes[index : index+2])
}

func (p *b64Prefix) u16le(index int) uint16 {
	return binary.LittleEndian.Uint16(p.bytes[index : index+2])
}

func (p *b64Prefix) u24le(index int) uint32 {
	return uint32(p.bytes[index]) | (uint32(p.bytes[index+1]) << 8) | (uint32(p.bytes[index+2]) << 16)
}

func (p *b64Prefix) u32le(index int) uint32 {
	return binary.LittleEndian.Uint32(p.bytes[index : index+4])
}

func (p *b64Prefix) u32(index int) uint32 {
	return binary.BigEndian.Uint32(p.bytes[index : index+4])
}
