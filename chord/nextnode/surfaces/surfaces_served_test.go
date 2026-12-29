package surfaces

import (
	"bytes"
	"compress/gzip"
	"io"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/nextnode/http"
)

func headerValue(headers []http.ResponseHeader, name string) (string, bool) {
	for _, h := range headers {
		if strings.EqualFold(h.Name, name) && len(h.Values) > 0 {
			return h.Values[0], true
		}
	}
	return "", false
}

func TestAcceptsBrotliAndGzipParsing(t *testing.T) {
	for _, c := range []struct {
		header string
		br     bool
		gz     bool
	}{
		{"", false, false},
		{"br", true, false},
		{"BR", true, false},
		{"gzip, deflate, br", true, true},
		{"br;q=0", false, false},
		{"br; q=0.0", false, false},
		{"br; q=0.000", false, false},
		{"br;q=0.5, gzip;q=0", true, false},
		{"*", false, false},
		{"identity, gzip;q=1.0", false, true},
	} {
		if got := acceptsBrotli(c.header); got != c.br {
			t.Errorf("acceptsBrotli(%q) = %v, want %v", c.header, got, c.br)
		}
		if got := acceptsGzip(c.header); got != c.gz {
			t.Errorf("acceptsGzip(%q) = %v, want %v", c.header, got, c.gz)
		}
	}
}

func TestServedCompressesLargeTextFilesAndSetsVary(t *testing.T) {
	large := &ServedFile{Mime: JavaScript, Bytes: []byte(strings.Repeat("console.log('hello world');\n", 100))}
	resp := Served(large, "gzip, deflate, br")
	if resp.Kind != http.KindBytes {
		t.Fatalf("Kind = %v, want bytes", resp.Kind)
	}
	if v, ok := headerValue(resp.Headers, "Vary"); !ok || v != "Accept-Encoding" {
		t.Errorf("Vary = %q (%v), want Accept-Encoding", v, ok)
	}
	if ce, ok := headerValue(resp.Headers, "Content-Encoding"); !ok || ce != "gzip" {
		t.Fatalf("Content-Encoding = %q (%v), want gzip", ce, ok)
	}
	raw, err := resp.Read(0, int(*resp.Size), nil)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(plain, large.Bytes) {
		t.Fatal("decompressed bytes differ from original")
	}

	// Without Accept-Encoding: still sets Vary for compressible file, no Content-Encoding.
	uncompressed := Served(large, "")
	if v, ok := headerValue(uncompressed.Headers, "Vary"); !ok || v != "Accept-Encoding" {
		t.Errorf("uncompressed Vary = %q (%v), want Accept-Encoding", v, ok)
	}
	if ce, ok := headerValue(uncompressed.Headers, "Content-Encoding"); ok {
		t.Errorf("unexpected Content-Encoding %q", ce)
	}

	// Small file (< 1024 bytes): no Vary, no Content-Encoding.
	small := &ServedFile{Mime: JavaScript, Bytes: []byte("console.log(1);")}
	smallResp := Served(small, "gzip, br")
	if _, ok := headerValue(smallResp.Headers, "Vary"); ok {
		t.Error("small file should not set Vary")
	}
	if _, ok := headerValue(smallResp.Headers, "Content-Encoding"); ok {
		t.Error("small file should not set Content-Encoding")
	}

	// Already-compressed image MIME: no Vary, no Content-Encoding.
	png := &ServedFile{Mime: "image/png", Bytes: bytes.Repeat([]byte{0x89}, 2048)}
	pngResp := Served(png, "gzip, br")
	if _, ok := headerValue(pngResp.Headers, "Vary"); ok {
		t.Error("png should not set Vary")
	}
	if _, ok := headerValue(pngResp.Headers, "Content-Encoding"); ok {
		t.Error("png should not set Content-Encoding")
	}
}
