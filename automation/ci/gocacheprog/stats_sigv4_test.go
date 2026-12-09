// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestSignS3RequestAWSSigV4ReferenceVector verifies signS3Request against the
// canonical AWS S3 Signature Version 4 GET Object signing derivation.
func TestSignS3RequestAWSSigV4ReferenceVector(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "https://examplebucket.s3.amazonaws.com/test.txt", nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC)
	signS3Request(req, emptySHA256Hex, "AKIAIOSFODNN7EXAMPLE", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", "", "us-east-1", now)

	wantSig := "df548e2ce037944d03f3e68682813b093763996d597cf890ca3d9037fd231eb4"
	wantAuth := "AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/20130524/us-east-1/s3/aws4_request, SignedHeaders=host;x-amz-content-sha256;x-amz-date, Signature=" + wantSig
	if got := req.Header.Get("Authorization"); got != wantAuth {
		t.Fatalf("Authorization =\n  %s\nwant:\n  %s", got, wantAuth)
	}
}

// TestStatsFileWrittenOnClose verifies --stats-file / StatsFile writes valid
// JSON counters when the GOCACHEPROG session closes.
func TestStatsFileWrittenOnClose(t *testing.T) {
	statsPath := filepath.Join(t.TempDir(), "nested", "gocache-stats.json")
	srv, err := NewServer(ServerConfig{
		DiskDir:   t.TempDir(),
		StatsFile: statsPath,
		Workers:   1,
	})
	if err != nil {
		t.Fatal(err)
	}

	reqR, reqW := io.Pipe()
	respR, respW := io.Pipe()
	serveErr := make(chan error, 1)
	go func() {
		err := srv.Serve(context.Background(), reqR, respW)
		_ = respW.Close()
		serveErr <- err
	}()

	enc := json.NewEncoder(reqW)
	dec := json.NewDecoder(respR)

	readResp := func(wantID int64) Response {
		t.Helper()
		var r Response
		if err := dec.Decode(&r); err != nil {
			t.Fatalf("decode response %d: %v", wantID, err)
		}
		if r.ID != wantID {
			t.Fatalf("got response ID %d, want %d (%+v)", r.ID, wantID, r)
		}
		return r
	}

	// Startup capabilities response (ID 0).
	readResp(0)

	actionID := sha256.Sum256([]byte("stats-action"))
	payload := []byte("stats-payload")
	outputID := sha256.Sum256(payload)

	// 1. Cold get -> miss.
	if err := enc.Encode(Request{ID: 1, Command: CmdGet, ActionID: actionID[:]}); err != nil {
		t.Fatal(err)
	}
	if r := readResp(1); !r.Miss {
		t.Fatalf("ID 1 expected miss, got %+v", r)
	}

	// 2. Put -> stores locally.
	if err := enc.Encode(Request{ID: 2, Command: CmdPut, ActionID: actionID[:], OutputID: outputID[:], BodySize: int64(len(payload))}); err != nil {
		t.Fatal(err)
	}
	if err := enc.Encode(payload); err != nil {
		t.Fatal(err)
	}
	if r := readResp(2); r.Err != "" || r.DiskPath == "" {
		t.Fatalf("ID 2 put failed: %+v", r)
	}

	// 3. Warm get -> local hit.
	if err := enc.Encode(Request{ID: 3, Command: CmdGet, ActionID: actionID[:]}); err != nil {
		t.Fatal(err)
	}
	if r := readResp(3); r.Miss {
		t.Fatalf("ID 3 expected local hit, got %+v", r)
	}

	// 4. Close -> flushes stats file.
	if err := enc.Encode(Request{ID: 4, Command: CmdClose}); err != nil {
		t.Fatal(err)
	}
	readResp(4)
	_ = reqW.Close()

	if err := <-serveErr; err != nil {
		t.Fatalf("Serve: %v", err)
	}

	raw, err := os.ReadFile(statsPath)
	if err != nil {
		t.Fatalf("read stats file: %v", err)
	}
	var got Stats
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal stats: %v (%q)", err, raw)
	}
	if got.Misses != 1 || got.Puts != 1 || got.LocalHits != 1 {
		t.Fatalf("stats = %+v, want Misses=1 Puts=1 LocalHits=1", got)
	}
}
