// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestChunkedScanProducesIdenticalFindingsToUnchunked(t *testing.T) {
	binDir := t.TempDir()
	headDir := t.TempDir()
	// Fake reuse-like scanner: flags every 7th file with a deterministic finding on stdout.
	fakeScanner := filepath.Join(binDir, "fake-reuse")
	script := "#!/bin/sh\nfound=0\nfor f in \"$@\"; do\n  case \"$f\" in\n    *bad-*.go) echo \"$f: missing SPDX license header\"; found=1 ;;\n  esac\ndone\nexit $found\n"
	if err := os.WriteFile(fakeScanner, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	var files []prFile
	for i := range 90 {
		name := fmt.Sprintf("pkg/file-%03d.go", i)
		if i%7 == 0 {
			name = fmt.Sprintf("pkg/bad-%03d.go", i)
		}
		files = append(files, prFile{Filename: name, Status: "modified"})
	}

	c := checkFromConfig(t, "reuse")
	spec := *c.Scan
	spec.Run = []string{"fake-reuse", "{files}"}
	c.Scan = &spec
	ws := workspace{dir: t.TempDir(), head: headDir, bin: binDir}

	// 1. Unchunked baseline (1 worker)
	unchunked, unchunkedFound, _, _, _, err := runChunkedScan(t.Context(), c, c.Scan, files, ws, headDir, 1, io.Discard)
	if err != nil {
		t.Fatalf("unchunked scan: %v", err)
	}
	// 2. Chunked (4 workers)
	chunked, chunkedFound, _, _, _, err := runChunkedScan(t.Context(), c, c.Scan, files, ws, headDir, 4, io.Discard)
	if err != nil {
		t.Fatalf("chunked scan: %v", err)
	}
	if !unchunkedFound || !chunkedFound {
		t.Fatalf("expected findings in both runs: unchunked=%v chunked=%v", unchunkedFound, chunkedFound)
	}
	if !reflect.DeepEqual(unchunked, chunked) {
		t.Fatalf("chunked findings differ from unchunked:\nunchunked=%+v\nchunked=%+v", unchunked, chunked)
	}
	if len(chunked) != 13 {
		t.Fatalf("got %d findings, want 13", len(chunked))
	}
}
