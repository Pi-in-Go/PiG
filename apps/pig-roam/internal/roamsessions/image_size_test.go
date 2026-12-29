package roamsessions

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"testing"
)

func b64Bytes(b []byte) string {
	return base64.StdEncoding.EncodeToString(b)
}

// Ports apps/p4/plugins/sessions/test/image-size.test.ts.
func TestImageSize(t *testing.T) {
	t.Run("reads a PNG's, a GIF's, and each WebP's", func(t *testing.T) {
		png := make([]byte, 32)
		copy(png, []byte{0x89, 0x50, 0x4e, 0x47})
		binary.BigEndian.PutUint32(png[16:20], 1280)
		binary.BigEndian.PutUint32(png[20:24], 720)
		got, ok := ImageSize(b64Bytes(png), "image/png")
		if !ok || got != (ImageDimensions{Width: 1280, Height: 720}) {
			t.Fatalf("PNG = (%+v, %v), want (1280x720, true)", got, ok)
		}

		gif := make([]byte, 16)
		copy(gif, "GIF89a")
		binary.LittleEndian.PutUint16(gif[6:8], 300)
		binary.LittleEndian.PutUint16(gif[8:10], 200)
		got, ok = ImageSize(b64Bytes(gif), "image/gif")
		if !ok || got != (ImageDimensions{Width: 300, Height: 200}) {
			t.Fatalf("GIF = (%+v, %v), want (300x200, true)", got, ok)
		}

		makeWebp := func(chunk string, fill func([]byte)) (ImageDimensions, bool) {
			b := make([]byte, 40)
			copy(b[0:4], "RIFF")
			copy(b[8:12], "WEBP")
			copy(b[12:16], chunk)
			fill(b)
			return ImageSize(b64Bytes(b), "image/webp")
		}

		got, ok = makeWebp("VP8 ", func(b []byte) {
			binary.LittleEndian.PutUint16(b[26:28], 640)
			binary.LittleEndian.PutUint16(b[28:30], 480)
		})
		if !ok || got != (ImageDimensions{Width: 640, Height: 480}) {
			t.Fatalf("WebP VP8 = (%+v, %v), want (640x480, true)", got, ok)
		}

		got, ok = makeWebp("VP8L", func(b []byte) {
			bits := uint32(640-1) | (uint32(480-1) << 14)
			binary.LittleEndian.PutUint32(b[21:25], bits)
		})
		if !ok || got != (ImageDimensions{Width: 640, Height: 480}) {
			t.Fatalf("WebP VP8L = (%+v, %v), want (640x480, true)", got, ok)
		}

		got, ok = makeWebp("VP8X", func(b []byte) {
			w := uint32(4000 - 1)
			h := uint32(3000 - 1)
			b[24], b[25], b[26] = byte(w), byte(w>>8), byte(w>>16)
			b[27], b[28], b[29] = byte(h), byte(h>>8), byte(h>>16)
		})
		if !ok || got != (ImageDimensions{Width: 4000, Height: 3000}) {
			t.Fatalf("WebP VP8X = (%+v, %v), want (4000x3000, true)", got, ok)
		}
	})

	t.Run("swaps a JPEG's width and height for an EXIF orientation that turns it, in either byte order", func(t *testing.T) {
		buildJPEG := func(orientation uint16, little bool, addXMP bool) string {
			exif := make([]byte, 6+8+2+12)
			copy(exif, "Exif\x00\x00")
			tiff := 6
			if little {
				copy(exif[tiff:tiff+2], "II")
			} else {
				copy(exif[tiff:tiff+2], "MM")
			}
			put16 := func(v uint16, at int) {
				if little {
					binary.LittleEndian.PutUint16(exif[at:at+2], v)
				} else {
					binary.BigEndian.PutUint16(exif[at:at+2], v)
				}
			}
			put32 := func(v uint32, at int) {
				if little {
					binary.LittleEndian.PutUint32(exif[at:at+4], v)
				} else {
					binary.BigEndian.PutUint32(exif[at:at+4], v)
				}
			}
			put16(42, tiff+2)
			put32(8, tiff+4)
			put16(1, tiff+8)
			put16(0x0112, tiff+10)
			put16(3, tiff+12)
			put32(1, tiff+14)
			put16(orientation, tiff+18)

			app1 := make([]byte, 4)
			binary.BigEndian.PutUint16(app1[0:2], 0xffe1)
			binary.BigEndian.PutUint16(app1[2:4], uint16(len(exif)+2))

			var buf bytes.Buffer
			buf.Write([]byte{0xff, 0xd8})
			buf.Write(app1)
			buf.Write(exif)
			if addXMP {
				xmp := []byte("http://ns.adobe.com/xap/1.0/\x00<xmp/>")
				xmpHdr := make([]byte, 4)
				binary.BigEndian.PutUint16(xmpHdr[0:2], 0xffe1)
				binary.BigEndian.PutUint16(xmpHdr[2:4], uint16(len(xmp)+2))
				buf.Write(xmpHdr)
				buf.Write(xmp)
			}
			frame := []byte{0xff, 0xc0, 0, 17, 8, 0x02, 0xd0, 0x05, 0x00, 3}
			buf.Write(frame)
			buf.Write(make([]byte, 20))
			return b64Bytes(buf.Bytes())
		}

		if got, ok := ImageSize(buildJPEG(6, true, false), "image/jpeg"); !ok || got != (ImageDimensions{Width: 720, Height: 1280}) {
			t.Fatalf("JPEG EXIF(6, II) = (%+v, %v), want 720x1280", got, ok)
		}
		if got, ok := ImageSize(buildJPEG(8, false, false), "image/jpeg"); !ok || got != (ImageDimensions{Width: 720, Height: 1280}) {
			t.Fatalf("JPEG EXIF(8, MM) = (%+v, %v), want 720x1280", got, ok)
		}
		if got, ok := ImageSize(buildJPEG(6, true, true), "image/jpeg"); !ok || got != (ImageDimensions{Width: 720, Height: 1280}) {
			t.Fatalf("JPEG EXIF(6)+XMP = (%+v, %v), want 720x1280", got, ok)
		}
		if got, ok := ImageSize(buildJPEG(1, true, false), "image/jpeg"); !ok || got != (ImageDimensions{Width: 1280, Height: 720}) {
			t.Fatalf("JPEG EXIF(1, II) = (%+v, %v), want 1280x720", got, ok)
		}
	})

	t.Run("skips fill bytes before a JPEG marker", func(t *testing.T) {
		var buf bytes.Buffer
		buf.Write([]byte{0xff, 0xd8})
		buf.Write([]byte{0xff, 0xff, 0xe0, 0, 4, 0, 0})
		buf.Write([]byte{0xff, 0xff, 0xff, 0xc0, 0, 17, 8, 0x02, 0xd0, 0x05, 0x00, 3})
		buf.Write(make([]byte, 20))
		got, ok := ImageSize(b64Bytes(buf.Bytes()), "image/jpeg")
		if !ok || got != (ImageDimensions{Width: 1280, Height: 720}) {
			t.Fatalf("JPEG fill bytes = (%+v, %v), want 1280x720", got, ok)
		}
	})

	t.Run("finds a JPEG's frame header after 100 KB of metadata", func(t *testing.T) {
		metadata := make([]byte, 100_004)
		binary.BigEndian.PutUint16(metadata[0:2], 0xffe1)
		binary.BigEndian.PutUint16(metadata[2:4], 60_000)
		binary.BigEndian.PutUint16(metadata[60_002:60_004], 0xffe1)
		binary.BigEndian.PutUint16(metadata[60_004:60_006], uint16(100_004-60_004))

		var buf bytes.Buffer
		buf.Write([]byte{0xff, 0xd8})
		buf.Write(metadata)
		buf.Write([]byte{0xff, 0xc0, 0, 17, 8, 0x02, 0xd0, 0x05, 0x00, 3})
		buf.Write(make([]byte, 20))
		got, ok := ImageSize(b64Bytes(buf.Bytes()), "image/jpeg")
		if !ok || got != (ImageDimensions{Width: 1280, Height: 720}) {
			t.Fatalf("JPEG 100KB metadata = (%+v, %v), want 1280x720", got, ok)
		}
	})

	t.Run("answers none for an unknown format and a cut header", func(t *testing.T) {
		if _, ok := ImageSize(b64Bytes(make([]byte, 64)), "image/svg+xml"); ok {
			t.Error("expected false for svg+xml")
		}
		if _, ok := ImageSize(b64Bytes(make([]byte, 10)), "image/png"); ok {
			t.Error("expected false for truncated png")
		}
		if _, ok := ImageSize(b64Bytes([]byte{0xff, 0xd8, 0xff, 0xe1, 0, 4}), "image/jpeg"); ok {
			t.Error("expected false for truncated jpeg")
		}
		if _, ok := ImageSize(b64Bytes(make([]byte, 10)), "image/webp"); ok {
			t.Error("expected false for truncated webp")
		}
	})
}
