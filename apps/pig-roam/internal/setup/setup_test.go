// SPDX-License-Identifier: MIT

package setup

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var nodeFiles = map[string]string{"node-v1/bin/node": "the program", "node-v1/LICENSE": "the license", "node-v1/lib/node": "another", "node-v1/bin/npm": "npm"}

func tarball(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for name, body := range nodeFiles {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(body))
	}
	_ = tw.Close()
	_ = gz.Close()
	return b.Bytes()
}

func zipball(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for name, body := range map[string]string{"node-v1/node.exe": "the program", "node-v1/LICENSE": "the license"} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	_ = zw.Close()
	return b.Bytes()
}

func TestFetchNodeKeepsOnlyACheckedProgram(t *testing.T) {
	for _, c := range []struct {
		archive, program string
		content          []byte
	}{{"node.tar.gz", "node", tarball(t)}, {"node.zip", "node.exe", zipball(t)}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(c.content) }))
		defer srv.Close()
		sum := sha256.Sum256(c.content)
		at := filepath.Join(t.TempDir(), "node-v1", c.program)

		err := fetchNode(context.Background(), source{srv.URL + "/" + c.archive, strings.Repeat("0", 64)}, at)
		if err == nil || !strings.Contains(err.Error(), "SHA-256") {
			t.Errorf("%s: a changed archive gives %v", c.archive, err)
		}
		if left, _ := os.ReadDir(filepath.Dir(at)); len(left) != 0 {
			t.Errorf("%s: a changed archive left %v", c.archive, left)
		}

		if err := fetchNode(context.Background(), source{srv.URL + "/" + c.archive, hex.EncodeToString(sum[:])}, at); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(at); string(got) != "the program" {
			t.Errorf("%s: node is %q", c.archive, got)
		}
		if left, _ := os.ReadDir(filepath.Dir(at)); len(left) != 2 {
			t.Errorf("%s: want node and its license, got %v", c.archive, left)
		}
	}
}

func TestUseOwnNodeLeavesAChosenOne(t *testing.T) {
	t.Setenv("PIG_ROAM_HOME", t.TempDir())
	t.Setenv(nodeEnv, "")
	UseOwnNode()
	if got := os.Getenv(nodeEnv); got != "" {
		t.Errorf("without one of its own: %q", got)
	}
	own, err := ownNode()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(own), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(own, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	UseOwnNode()
	if got := os.Getenv(nodeEnv); got != own {
		t.Errorf("its own: %q", got)
	}
	t.Setenv(nodeEnv, "/chosen/node")
	UseOwnNode()
	if got := os.Getenv(nodeEnv); got != "/chosen/node" {
		t.Errorf("a chosen one: %q", got)
	}
}
