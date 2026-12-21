package files

import (
	"slices"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

func TestFileTypeClassification(t *testing.T) {
	// Pictures by extension, case-insensitive (file-type.test.ts:10).
	if m, ok := MediaOf("shot.png"); !ok || m.Kind != MediaImage || m.Type != "image/png" {
		t.Fatalf("shot.png = (%+v, %v)", m, ok)
	}
	if m, ok := MediaOf("Photo.JPG"); !ok || m.Kind != MediaImage || m.Type != "image/jpeg" {
		t.Fatalf("Photo.JPG = (%+v, %v)", m, ok)
	}
	if m, ok := MediaOf("a.b.jpeg"); !ok || m.Type != "image/jpeg" {
		t.Fatalf("a.b.jpeg = (%+v, %v)", m, ok)
	}
	if m, ok := MediaOf("hero.avif"); !ok || m.Type != "image/avif" {
		t.Fatalf("hero.avif = (%+v, %v)", m, ok)
	}

	// Sounds and videos (file-type.test.ts:17).
	if m, ok := MediaOf("take.mp3"); !ok || m.Kind != MediaAudio || m.Type != "audio/mpeg" {
		t.Fatalf("take.mp3 = (%+v, %v)", m, ok)
	}
	if m, ok := MediaOf("beep.WAV"); !ok || m.Kind != MediaAudio || m.Type != "audio/wav" {
		t.Fatalf("beep.WAV = (%+v, %v)", m, ok)
	}
	if m, ok := MediaOf("call.opus"); !ok || m.Kind != MediaAudio || m.Type != "audio/ogg" {
		t.Fatalf("call.opus = (%+v, %v)", m, ok)
	}
	if m, ok := MediaOf("demo.mp4"); !ok || m.Kind != MediaVideo || m.Type != "video/mp4" {
		t.Fatalf("demo.mp4 = (%+v, %v)", m, ok)
	}
	if m, ok := MediaOf("screen.mov"); !ok || m.Kind != MediaVideo || m.Type != "video/quicktime" {
		t.Fatalf("screen.mov = (%+v, %v)", m, ok)
	}
	if m, ok := MediaOf("clip.webm"); !ok || m.Kind != MediaVideo || m.Type != "video/webm" {
		t.Fatalf("clip.webm = (%+v, %v)", m, ok)
	}

	// SVG, text, no-ext, hidden dotfiles excluded (file-type.test.ts:26, 41).
	for _, name := range []string{"logo.svg", "notes.txt", "Makefile", "png", "shot.png.txt", ".png"} {
		if _, ok := MediaOf(name); ok {
			t.Fatalf("expected MediaOf(%q) = false", name)
		}
	}
	if m, ok := MediaOf(".hidden.png"); !ok || m.Type != "image/png" {
		t.Fatalf(".hidden.png = (%+v, %v)", m, ok)
	}

	// MediaExtensions (file-type.test.ts:34).
	if !slices.Contains(MediaExtensions(MediaImage), "png") || slices.Contains(MediaExtensions(MediaImage), "mp3") {
		t.Fatalf("unexpected image extensions: %v", MediaExtensions(MediaImage))
	}
	if !slices.Contains(MediaExtensions(MediaAudio), "wav") || !slices.Contains(MediaExtensions(MediaVideo), "webm") {
		t.Fatalf("unexpected audio/video extensions")
	}

	// ExtensionOf (file-type.test.ts:47).
	if ext, ok := ExtensionOf("Report.PDF"); !ok || ext != "pdf" {
		t.Fatalf("Report.PDF = (%q, %v)", ext, ok)
	}
	if ext, ok := ExtensionOf("a.b.tar.gz"); !ok || ext != "gz" {
		t.Fatalf("a.b.tar.gz = (%q, %v)", ext, ok)
	}
	if _, ok := ExtensionOf("Makefile"); ok {
		t.Fatalf("Makefile should have no extension")
	}
	if _, ok := ExtensionOf(".env"); ok {
		t.Fatalf(".env should have no extension")
	}
	if ext, ok := ExtensionOf(".hidden.md"); !ok || ext != "md" {
		t.Fatalf(".hidden.md = (%q, %v)", ext, ok)
	}

	// IsPage (file-type.test.ts:57).
	if !IsPage("index.html") || !IsPage("OLD.HTM") || IsPage("page.xhtml") || IsPage("notes.txt") || IsPage("html") {
		t.Fatalf("unexpected IsPage results")
	}

	// InertDownloadMIME & ClassifyFile.
	if got := InertDownloadMIME("vector.svg"); got != "application/octet-stream" {
		t.Fatalf("InertDownloadMIME(vector.svg) = %q", got)
	}
	if got := InertDownloadMIME("pic.png"); got != "image/png" {
		t.Fatalf("InertDownloadMIME(pic.png) = %q", got)
	}
	if c := ClassifyFile("doc.pdf"); c.Kind != "pdf" || c.MIME != "application/pdf" {
		t.Fatalf("ClassifyFile(doc.pdf) = %+v", c)
	}
	if c := ClassifyFile("README.md"); c.Kind != "markdown" {
		t.Fatalf("ClassifyFile(README.md) = %+v", c)
	}
	if c := ClassifyFile("main.go"); c.Kind != "code" {
		t.Fatalf("ClassifyFile(main.go) = %+v", c)
	}
}

func TestViewerPick(t *testing.T) {
	textViewer := FileViewer{Viewer: "p4.files.text", Title: Message(MsgViewerText), Holds: HoldsText}
	reg := NewViewerRegistry()
	reg.Register("files", FileViewer{Viewer: "p4.files.picture", Title: Message(MsgViewerPicture), Extensions: []string{"png", "svg"}, Holds: HoldsBytes})
	reg.Register("files", FileViewer{Viewer: "p4.files.page", Title: Message(MsgViewerPage), Extensions: []string{"html"}, Holds: HoldsText})
	reg.Register("md", FileViewer{Viewer: "p4.md.preview", Title: Message(MsgViewerText), Extensions: []string{"md"}, Holds: HoldsText})
	// Duplicate viewer name is rejected and reported.
	reg.Register("dup", FileViewer{Viewer: "p4.files.page", Title: Message(MsgViewerPage), Extensions: []string{"htm"}, Holds: HoldsText})
	if len(reg.Reports()) != 1 {
		t.Fatalf("expected duplicate viewer report")
	}

	names := func(vs []FileViewer) []string {
		out := make([]string, len(vs))
		for i, v := range vs {
			out[i] = v.Viewer
		}
		return out
	}

	items := reg.Items()
	if got := names(ViewersOf("index.HTML", items, textViewer)); !slices.Equal(got, []string{"p4.files.page", "p4.files.text"}) {
		t.Fatalf("index.HTML viewers = %v", got)
	}
	if got := names(ViewersOf("notes.md", items, textViewer)); !slices.Equal(got, []string{"p4.md.preview", "p4.files.text"}) {
		t.Fatalf("notes.md viewers = %v", got)
	}
	if got := names(ViewersOf("shot.png", items, textViewer)); !slices.Equal(got, []string{"p4.files.picture"}) {
		t.Fatalf("shot.png viewers = %v (bytes viewer omits text)", got)
	}
	if got := names(ViewersOf("a.txt", items, textViewer)); !slices.Equal(got, []string{"p4.files.text"}) {
		t.Fatalf("a.txt viewers = %v", got)
	}
	if got := names(ViewersOf("Makefile", items, textViewer)); !slices.Equal(got, []string{"p4.files.text"}) {
		t.Fatalf("Makefile viewers = %v", got)
	}
	if got := names(ViewersOf("shot.png", nil, textViewer)); !slices.Equal(got, []string{"p4.files.text"}) {
		t.Fatalf("unregistered viewers = %v", got)
	}
	if len(ListedViewers("a.txt", items)) != 0 {
		t.Fatalf("expected no listed viewers for a.txt")
	}
}

func TestDottedSizeAndMessages(t *testing.T) {
	if !Dotted(".env") || !Dotted("src/.config") || Dotted("src/app.ts") {
		t.Fatalf("Dotted checks failed")
	}
	if got := FormatSize(0); got != "0 B" {
		t.Fatalf("FormatSize(0) = %q", got)
	}
	if got := FormatSize(21); got != "21 B" {
		t.Fatalf("FormatSize(21) = %q", got)
	}
	if got := FormatSize(412000); got != "412 KB" {
		t.Fatalf("FormatSize(412000) = %q", got)
	}
	if got := FormatSize(1200000); got != "1.2 MB" {
		t.Fatalf("FormatSize(1200000) = %q", got)
	}

	for key := range EnglishCatalog {
		msg := Message(key, "a", "b")
		if msg.Namespace != PluginName {
			t.Fatalf("namespace = %q", msg.Namespace)
		}
		if got := RenderMessage(msg); got == "" || got == string(key) {
			t.Fatalf("key %q rendered unexpectedly: %q", key, got)
		}
	}
	override := map[MessageKey]func(...any) string{
		MsgTitle: func(...any) string { return "Dateien" },
	}
	if got := RenderMessage(contracts.MessageData{Namespace: PluginName, Key: string(MsgTitle)}, override); got != "Dateien" {
		t.Fatalf("override = %q", got)
	}
}
