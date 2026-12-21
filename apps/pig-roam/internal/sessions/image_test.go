package sessions

import (
	"encoding/base64"
	"encoding/binary"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/delta"
)

func b64(b []byte) string {
	return base64.StdEncoding.EncodeToString(b)
}

// Ports apps/p4/plugins/sessions/test/image-size.test.ts.
func TestImageSize(t *testing.T) {
	t.Run("reads PNG, GIF, and WebP (VP8, VP8L, VP8X)", func(t *testing.T) {
		png := make([]byte, 32)
		copy(png, []byte{0x89, 0x50, 0x4e, 0x47})
		binary.BigEndian.PutUint32(png[16:20], 1280)
		binary.BigEndian.PutUint32(png[20:24], 720)
		got, ok := ImageSize(b64(png), "image/png")
		if !ok || got.Width != 1280 || got.Height != 720 {
			t.Fatalf("PNG = (%+v, %v), want (1280x720, true)", got, ok)
		}

		gif := make([]byte, 16)
		copy(gif, "GIF89a")
		binary.LittleEndian.PutUint16(gif[6:8], 300)
		binary.LittleEndian.PutUint16(gif[8:10], 200)
		got, ok = ImageSize(b64(gif), "image/gif")
		if !ok || got.Width != 300 || got.Height != 200 {
			t.Fatalf("GIF = (%+v, %v), want (300x200, true)", got, ok)
		}

		webp := func(chunk string, fill func([]byte)) (ImageDimensions, bool) {
			buf := make([]byte, 40)
			copy(buf[0:4], "RIFF")
			copy(buf[8:12], "WEBP")
			copy(buf[12:16], chunk)
			fill(buf)
			return ImageSize(b64(buf), "image/webp")
		}

		got, ok = webp("VP8 ", func(b []byte) {
			binary.LittleEndian.PutUint16(b[26:28], 640)
			binary.LittleEndian.PutUint16(b[28:30], 480)
		})
		if !ok || got.Width != 640 || got.Height != 480 {
			t.Fatalf("WebP VP8 = (%+v, %v), want (640x480, true)", got, ok)
		}

		got, ok = webp("VP8L", func(b []byte) {
			binary.LittleEndian.PutUint32(b[21:25], uint32((640-1)|((480-1)<<14)))
		})
		if !ok || got.Width != 640 || got.Height != 480 {
			t.Fatalf("WebP VP8L = (%+v, %v), want (640x480, true)", got, ok)
		}

		got, ok = webp("VP8X", func(b []byte) {
			w := uint32(4000 - 1)
			h := uint32(3000 - 1)
			b[24], b[25], b[26] = byte(w), byte(w>>8), byte(w>>16)
			b[27], b[28], b[29] = byte(h), byte(h>>8), byte(h>>16)
		})
		if !ok || got.Width != 4000 || got.Height != 3000 {
			t.Fatalf("WebP VP8X = (%+v, %v), want (4000x3000, true)", got, ok)
		}
	})

	t.Run("swaps JPEG width and height for EXIF orientation 5..8 in both byte orders", func(t *testing.T) {
		makeJPEG := func(orientation uint16, little bool) string {
			exif := make([]byte, 6+8+2+12)
			copy(exif, "Exif\x00\x00")
			tiff := 6
			if little {
				copy(exif[tiff:], "II")
			} else {
				copy(exif[tiff:], "MM")
			}
			putU16 := func(v uint16, at int) {
				if little {
					binary.LittleEndian.PutUint16(exif[at:at+2], v)
				} else {
					binary.BigEndian.PutUint16(exif[at:at+2], v)
				}
			}
			putU32 := func(v uint32, at int) {
				if little {
					binary.LittleEndian.PutUint32(exif[at:at+4], v)
				} else {
					binary.BigEndian.PutUint32(exif[at:at+4], v)
				}
			}
			putU16(42, tiff+2)
			putU32(8, tiff+4)
			putU16(1, tiff+8)
			putU16(0x0112, tiff+10)
			putU16(3, tiff+12)
			putU32(1, tiff+14)
			putU16(orientation, tiff+18)

			app1 := make([]byte, 4)
			binary.BigEndian.PutUint16(app1[0:2], 0xffe1)
			binary.BigEndian.PutUint16(app1[2:4], uint16(len(exif)+2))
			frame := []byte{0xff, 0xc0, 0, 17, 8, 0x02, 0xd0, 0x05, 0x00, 3}
			var out []byte
			out = append(out, 0xff, 0xd8)
			out = append(out, app1...)
			out = append(out, exif...)
			out = append(out, frame...)
			out = append(out, make([]byte, 20)...)
			return b64(out)
		}

		if got, ok := ImageSize(makeJPEG(6, true), "image/jpeg"); !ok || got.Width != 720 || got.Height != 1280 {
			t.Fatalf("EXIF 6 LE = (%+v, %v), want 720x1280", got, ok)
		}
		if got, ok := ImageSize(makeJPEG(8, false), "image/jpeg"); !ok || got.Width != 720 || got.Height != 1280 {
			t.Fatalf("EXIF 8 BE = (%+v, %v), want 720x1280", got, ok)
		}
		if got, ok := ImageSize(makeJPEG(1, true), "image/jpeg"); !ok || got.Width != 1280 || got.Height != 720 {
			t.Fatalf("EXIF 1 LE = (%+v, %v), want 1280x720", got, ok)
		}
	})

	t.Run("skips fill bytes before JPEG marker", func(t *testing.T) {
		frame := []byte{0xff, 0xff, 0xff, 0xc0, 0, 17, 8, 0x02, 0xd0, 0x05, 0x00, 3}
		app0 := []byte{0xff, 0xff, 0xe0, 0, 4, 0, 0}
		var jpeg []byte
		jpeg = append(jpeg, 0xff, 0xd8)
		jpeg = append(jpeg, app0...)
		jpeg = append(jpeg, frame...)
		jpeg = append(jpeg, make([]byte, 20)...)
		if got, ok := ImageSize(b64(jpeg), "image/jpeg"); !ok || got.Width != 1280 || got.Height != 720 {
			t.Fatalf("fill bytes JPEG = (%+v, %v), want 1280x720", got, ok)
		}
	})

	t.Run("finds JPEG frame header after 100 KB of metadata", func(t *testing.T) {
		meta := make([]byte, 100_004)
		binary.BigEndian.PutUint16(meta[0:2], 0xffe1)
		binary.BigEndian.PutUint16(meta[2:4], 60_000)
		binary.BigEndian.PutUint16(meta[60_002:60_004], 0xffe1)
		binary.BigEndian.PutUint16(meta[60_004:60_006], 100_004-60_004)
		frame := []byte{0xff, 0xc0, 0, 17, 8, 0x02, 0xd0, 0x05, 0x00, 3}
		var jpeg []byte
		jpeg = append(jpeg, 0xff, 0xd8)
		jpeg = append(jpeg, meta...)
		jpeg = append(jpeg, frame...)
		jpeg = append(jpeg, make([]byte, 20)...)
		if got, ok := ImageSize(b64(jpeg), "image/jpeg"); !ok || got.Width != 1280 || got.Height != 720 {
			t.Fatalf("large metadata JPEG = (%+v, %v), want 1280x720", got, ok)
		}
	})

	t.Run("returns false for unknown format and cut headers", func(t *testing.T) {
		if _, ok := ImageSize(b64(make([]byte, 64)), "image/svg+xml"); ok {
			t.Fatal("expected svg to return ok=false")
		}
		if _, ok := ImageSize(b64(make([]byte, 10)), "image/png"); ok {
			t.Fatal("expected cut PNG to return ok=false")
		}
		if _, ok := ImageSize(b64([]byte{0xff, 0xd8, 0xff, 0xe1, 0, 4}), "image/jpeg"); ok {
			t.Fatal("expected cut JPEG to return ok=false")
		}
	})
}

// Ports apps/p4/plugins/sessions/test/image-references.test.ts.
func TestImageReferences(t *testing.T) {
	pngBytes := make([]byte, 32)
	copy(pngBytes, []byte{0x89, 0x50, 0x4e, 0x47})
	binary.BigEndian.PutUint32(pngBytes[16:20], 2)
	binary.BigEndian.PutUint32(pngBytes[20:24], 3)
	pngB64 := b64(pngBytes)

	textEntry := delta.JsonObjectOf(
		"id", int64(1),
		"conversationId", int64(1),
		"kind", "pi.user",
		"model", []any{delta.JsonObjectOf("role", "user", "content", "hi", "timestamp", int64(1))},
	)
	textPart := delta.JsonObjectOf("type", "text", "text", "look")
	shotEntry := delta.JsonObjectOf(
		"id", int64(2),
		"conversationId", int64(1),
		"kind", "pi.user",
		"model", []any{delta.JsonObjectOf(
			"role", "user",
			"content", []any{
				textPart,
				delta.JsonObjectOf("type", "image", "data", pngB64, "mimeType", "image/png"),
			},
			"timestamp", int64(2),
		)},
	)
	editedEntry := delta.JsonObjectOf(
		"id", int64(3),
		"conversationId", int64(1),
		"kind", "pi.user",
		"model", textEntry.Value("model"),
		"edits", []any{delta.JsonObjectOf("target", int64(1), "action", "omit")},
	)

	t.Run("keeps entry without images or edits, maps images, strips edits", func(t *testing.T) {
		if ShownEntry(textEntry) != textEntry {
			t.Fatal("expected textEntry to be returned as same pointer")
		}
		shown := ShownEntry(shotEntry)
		model := shown.Value("model").([]any)
		content := model[0].(*delta.JsonObject).Value("content").([]any)
		if content[0] != textPart {
			t.Fatal("expected non-image part to be preserved by identity")
		}
		refObj := content[1].(*delta.JsonObject)
		if jsonStr(refObj, "type") != "image" || jsonStr(refObj, "mimeType") != "image/png" {
			t.Fatalf("unexpected refObj: %v", refObj)
		}
		if jsonInt64(refObj, "width") != 2 || jsonInt64(refObj, "height") != 3 {
			t.Fatalf("unexpected dims: w=%d h=%d", jsonInt64(refObj, "width"), jsonInt64(refObj, "height"))
		}
		innerRef := refObj.Value("ref").(*delta.JsonObject)
		if jsonStr(innerRef, "kind") != "entry" || jsonInt64(innerRef, "entry") != 2 || jsonInt64(innerRef, "message") != 0 || jsonInt64(innerRef, "part") != 1 {
			t.Fatalf("unexpected inner ref: %v", innerRef)
		}

		shownEdited := ShownEntry(editedEntry)
		if _, has := shownEdited.Get("edits"); has {
			t.Fatal("expected edits to be stripped")
		}
	})

	t.Run("ViewMapper caches mapped entries and preserves unchanged docs", func(t *testing.T) {
		mapper := NewViewMapper()
		docs := delta.JsonObjectOf(
			"pi.live", delta.JsonObjectOf(),
			"pi.inbox", delta.JsonObjectOf("items", []any{delta.JsonObjectOf("id", int64(7), "content", "plain")}),
		)
		v1 := delta.JsonObjectOf("conversation", delta.JsonObjectOf("id", int64(1)), "entries", []any{textEntry, shotEntry}, "docs", docs)
		v2 := delta.JsonObjectOf("conversation", delta.JsonObjectOf("id", int64(1)), "entries", []any{textEntry, shotEntry, editedEntry}, "docs", docs)

		first := mapper.Map(v1)
		second := mapper.Map(v2)
		if first.Value("entries").([]any)[1] != second.Value("entries").([]any)[1] {
			t.Fatal("expected mapped shotEntry to be reused across views")
		}
		if first.Value("docs") != docs {
			t.Fatal("expected unchanged docs object to be preserved")
		}

		queuedView := delta.JsonObjectOf(
			"conversation", delta.JsonObjectOf("id", int64(1)),
			"entries", []any{},
			"docs", delta.JsonObjectOf(
				"pi.inbox", delta.JsonObjectOf("items", []any{
					delta.JsonObjectOf("id", int64(9), "mode", "steer", "content", []any{
						delta.JsonObjectOf("type", "image", "data", pngB64, "mimeType", "image/png"),
					}),
				}),
			),
		)
		mappedQueued := mapper.Map(queuedView)
		inbox := mappedQueued.Value("docs").(*delta.JsonObject).Value("pi.inbox").(*delta.JsonObject)
		item := inbox.Value("items").([]any)[0].(*delta.JsonObject)
		qRef := item.Value("content").([]any)[0].(*delta.JsonObject).Value("ref").(*delta.JsonObject)
		if jsonStr(qRef, "kind") != "queued" || jsonInt64(qRef, "item") != 9 || jsonInt64(qRef, "part") != 0 {
			t.Fatalf("unexpected queued ref: %v", qRef)
		}
	})

	t.Run("sends queued write as id and mode only", func(t *testing.T) {
		mapper := NewViewMapper()
		writeItem := delta.JsonObjectOf("id", int64(8), "mode", "write", "entry", delta.JsonObjectOf("kind", "custom.import", "model", shotEntry.Value("model")))
		v := delta.JsonObjectOf(
			"conversation", delta.JsonObjectOf("id", int64(1)),
			"entries", []any{},
			"docs", delta.JsonObjectOf("pi.inbox", delta.JsonObjectOf("items", []any{writeItem})),
		)
		mapped := mapper.Map(v)
		items := mapped.Value("docs").(*delta.JsonObject).Value("pi.inbox").(*delta.JsonObject).Value("items").([]any)
		outItem := items[0].(*delta.JsonObject)
		if jsonInt64(outItem, "id") != 8 || jsonStr(outItem, "mode") != "write" {
			t.Fatalf("unexpected queued write item: %v", outItem)
		}
		if _, hasEntry := outItem.Get("entry"); hasEntry {
			t.Fatal("expected queued write entry payload to be stripped")
		}
	})

	t.Run("ImageBytes decodes image bytes and refuses non-image parts", func(t *testing.T) {
		content := EntryContent(shotEntry, ImageRef{Kind: "entry", Entry: 2, Message: 0, Part: 1})
		raw, err := ImageBytes(content, 1)
		if err != nil {
			t.Fatalf("ImageBytes failed: %v", err)
		}
		if b64(raw) != pngB64 {
			t.Fatalf("decoded bytes mismatch")
		}
		if _, err := ImageBytes(content, 0); err == nil {
			t.Fatal("expected error for non-image text part")
		}
		if _, err := ImageBytes("plain text", 0); err == nil {
			t.Fatal("expected error for string content")
		}
	})
}
