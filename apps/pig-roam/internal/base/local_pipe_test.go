// SPDX-License-Identifier: MIT

package base

import (
	"bufio"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPipeOfFormatAndCaseNormalization(t *testing.T) {
	lowerPath := `c:\temp\roam\server.sock`
	upperPath := `C:\Temp\Roam\Server.Sock`

	// apps/roam/src/local-pipe.ts: pipeOf(lowerPath), with the PiG namespace.
	const want = `\\.\pipe\pig-roam-19f25a6ea75666ba8f348a25da351622`
	if got := pipeOf(lowerPath); got != want {
		t.Fatalf("unexpected pipe name %q", got)
	}
	if got := pipeOf(upperPath); got != want {
		t.Fatalf("pipeOf(%q) = %q, want case-insensitive match %q", upperPath, got, want)
	}

	otherChannel := `c:\temp\roam\supervisor.sock`
	if pipeOf(otherChannel) == want {
		t.Fatalf("distinct channel paths collided on %q", want)
	}

	longPath := `C:\` + strings.Repeat(`segment\`, 40) + `server.sock`
	gotLong := pipeOf(longPath)
	if !strings.HasPrefix(gotLong, `\\.\pipe\pig-roam-`) {
		t.Fatalf("long path pipe %q missing pig-roam- prefix", gotLong)
	}
	if len(gotLong) != len(want) {
		t.Fatalf("long path pipe len = %d, want fixed len %d (%q)", len(gotLong), len(want), gotLong)
	}
}

func TestValidNonce(t *testing.T) {
	valid := "0123456789abcdef0123456789abcdef"
	if !validNonce(valid) {
		t.Fatalf("expected %q to be a valid nonce", valid)
	}

	invalid := []string{
		"",
		strings.Repeat("a", 31),
		strings.Repeat("a", 33),
		strings.Repeat("a", 64),
		"0123456789ABCDEF0123456789abcdef",
		"0123456789abcdef0123456789abcdeg",
		"0123456789abcdef0123456789abcde\n",
		`{"kind":"status"}`,
	}
	for _, s := range invalid {
		if validNonce(s) {
			t.Fatalf("expected %q to be rejected by validNonce", s)
		}
	}
}

func TestPipeProof(t *testing.T) {
	key := strings.Repeat("ab", 32)
	nonce := strings.Repeat("0123456789abcdef", 2)

	got := pipeProof(key, nonce)
	// apps/roam/src/local-pipe.ts: proofOf("ab".repeat(32), "0123456789abcdef".repeat(2)).
	if got != "2a10b4bf4a77005dfb121fb292b7ee8df21aa1b4a670ed4b041e8e465d026caf" {
		t.Fatal("channel proof differs from the pinned protocol")
	}
	if pipeProof(strings.Repeat("cd", 32), nonce) == got {
		t.Fatal("pipeProof did not change with key")
	}
	if pipeProof(key, strings.Repeat("fedcba9876543210", 2)) == got {
		t.Fatal("pipeProof did not change with nonce")
	}
}

func TestPipeKeyLifecycleAndOwnership(t *testing.T) {
	dir := t.TempDir()
	serverPath := filepath.Join(dir, "server.sock")
	supPath := filepath.Join(dir, "supervisor.sock")

	missing, err := readPipeKey(serverPath)
	if err != nil || missing != "" {
		t.Fatalf("readPipeKey(missing) = (%q, %v), want (\"\", nil)", missing, err)
	}

	firstKey, err := newPipeKey(serverPath)
	if err != nil {
		t.Fatalf("newPipeKey(first): %v", err)
	}
	if len(firstKey) != 64 {
		t.Fatalf("firstKey len = %d, want 64", len(firstKey))
	}
	got, err := readPipeKey(serverPath)
	if err != nil || got != firstKey {
		t.Fatalf("readPipeKey = (%q, %v), want (%q, nil)", got, err, firstKey)
	}

	// Sibling channel uses its own key file.
	supMissing, err := readPipeKey(supPath)
	if err != nil || supMissing != "" {
		t.Fatalf("supervisor key should still be missing, got (%q, %v)", supMissing, err)
	}

	secondKey, err := newPipeKey(serverPath)
	if err != nil {
		t.Fatalf("newPipeKey(second): %v", err)
	}
	if secondKey == firstKey {
		t.Fatal("second newPipeKey returned identical key")
	}

	// Dropping the superseded first key must leave the second holder's key intact.
	if err := dropPipeKey(serverPath, firstKey); err != nil {
		t.Fatalf("dropPipeKey(first): %v", err)
	}
	got, err = readPipeKey(serverPath)
	if err != nil || got != secondKey {
		t.Fatalf("readPipeKey after dropping old key = (%q, %v), want (%q, nil)", got, err, secondKey)
	}

	// Dropping the active key removes the file; a repeat drop is a no-op.
	if err := dropPipeKey(serverPath, secondKey); err != nil {
		t.Fatalf("dropPipeKey(second): %v", err)
	}
	got, err = readPipeKey(serverPath)
	if err != nil || got != "" {
		t.Fatalf("readPipeKey after drop = (%q, %v), want (\"\", nil)", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "server.key")); !os.IsNotExist(err) {
		t.Fatalf("expected server.key removed, stat err = %v", err)
	}
	if err := dropPipeKey(serverPath, secondKey); err != nil {
		t.Fatalf("dropPipeKey(missing): %v", err)
	}
}

func TestProveAndVerifyPipeValidOverNetPipe(t *testing.T) {
	key := strings.Repeat("12", 32)
	serverConn, clientConn := net.Pipe()
	defer serverConn.Close()
	defer clientConn.Close()

	deadline := time.Now().Add(2 * time.Second)
	_ = serverConn.SetDeadline(deadline)
	_ = clientConn.SetDeadline(deadline)

	serverErrCh := make(chan error, 1)
	go func() {
		r := bufio.NewReader(serverConn)
		if err := provePipe(serverConn, r, key); err != nil {
			serverErrCh <- err
			return
		}
		line, err := r.ReadString('\n')
		if err != nil {
			serverErrCh <- err
			return
		}
		if line != "{\"kind\":\"status\"}\n" {
			serverErrCh <- io.ErrUnexpectedEOF
			return
		}
		_, err = serverConn.Write([]byte("{\"kind\":\"ok\"}\n"))
		serverErrCh <- err
	}()

	if err := verifyPipe(clientConn, key); err != nil {
		t.Fatalf("verifyPipe valid: %v", err)
	}
	if _, err := clientConn.Write([]byte("{\"kind\":\"status\"}\n")); err != nil {
		t.Fatalf("client write after verify: %v", err)
	}
	reply, err := bufio.NewReader(clientConn).ReadString('\n')
	if err != nil {
		t.Fatalf("client read after verify: %v", err)
	}
	if reply != "{\"kind\":\"ok\"}\n" {
		t.Fatalf("unexpected reply %q", reply)
	}
	if err := <-serverErrCh; err != nil {
		t.Fatalf("server side failed: %v", err)
	}
}

func TestVerifyPipeRejectsMismatchAndInvalidLengths(t *testing.T) {
	keyA := strings.Repeat("aa", 32)
	keyB := strings.Repeat("bb", 32)

	t.Run("wrong key", func(t *testing.T) {
		serverConn, clientConn := net.Pipe()
		defer serverConn.Close()
		defer clientConn.Close()
		deadline := time.Now().Add(2 * time.Second)
		_ = serverConn.SetDeadline(deadline)
		_ = clientConn.SetDeadline(deadline)

		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = provePipe(serverConn, bufio.NewReader(serverConn), keyA)
		}()

		err := verifyPipe(clientConn, keyB)
		_ = clientConn.Close()
		<-done
		if !errors.Is(err, errUnproven) {
			t.Fatalf("wrong key: %v, want unproven", err)
		}
	})

	t.Run("empty client key", func(t *testing.T) {
		serverConn, clientConn := net.Pipe()
		defer serverConn.Close()
		defer clientConn.Close()
		deadline := time.Now().Add(2 * time.Second)
		_ = serverConn.SetDeadline(deadline)
		_ = clientConn.SetDeadline(deadline)

		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = provePipe(serverConn, bufio.NewReader(serverConn), keyA)
		}()

		err := verifyPipe(clientConn, "")
		_ = clientConn.Close()
		<-done
		if !errors.Is(err, errUnproven) {
			t.Fatalf("missing key: %v, want unproven", err)
		}
	})

	badProofs := []struct {
		name  string
		reply string
		eof   bool
	}{
		{name: "short proof", reply: strings.Repeat("0", 32) + "\n"},
		{name: "long proof", reply: strings.Repeat("0", 65) + "\n"},
		{name: "non-hex proof", reply: strings.Repeat("z", 64) + "\n"},
		{name: "immediate EOF", eof: true},
	}

	for _, tc := range badProofs {
		t.Run(tc.name, func(t *testing.T) {
			serverConn, clientConn := net.Pipe()
			defer clientConn.Close()
			deadline := time.Now().Add(2 * time.Second)
			_ = serverConn.SetDeadline(deadline)
			_ = clientConn.SetDeadline(deadline)

			nonceCh := make(chan string, 1)
			go func() {
				defer serverConn.Close()
				line, err := bufio.NewReader(serverConn).ReadString('\n')
				if err == nil {
					nonceCh <- strings.TrimSuffix(line, "\n")
				} else {
					nonceCh <- ""
				}
				if !tc.eof {
					_, _ = serverConn.Write([]byte(tc.reply))
				}
			}()

			if err := verifyPipe(clientConn, keyA); err == nil {
				t.Fatalf("expected verifyPipe to reject %s", tc.name)
			}
			if nonce := <-nonceCh; !validNonce(nonce) {
				t.Fatalf("client sent invalid nonce %q", nonce)
			}
		})
	}
}

func TestProvePipeRejectsInvalidNonceWithoutWriting(t *testing.T) {
	key := strings.Repeat("ef", 32)

	cases := []struct {
		name string
		line string
		eof  bool
	}{
		{name: "short nonce", line: strings.Repeat("a", 31) + "\n"},
		{name: "long nonce", line: strings.Repeat("a", 33) + "\n"},
		{name: "uppercase nonce", line: strings.Repeat("A", 32) + "\n"},
		{name: "json instead of nonce", line: "{\"kind\":\"status\"}\n"},
		{name: "immediate EOF", eof: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			serverConn, clientConn := net.Pipe()
			deadline := time.Now().Add(2 * time.Second)
			_ = serverConn.SetDeadline(deadline)
			_ = clientConn.SetDeadline(deadline)

			errCh := make(chan error, 1)
			go func() {
				defer serverConn.Close()
				errCh <- provePipe(serverConn, bufio.NewReader(serverConn), key)
			}()

			if tc.eof {
				_ = clientConn.Close()
			} else {
				_, _ = clientConn.Write([]byte(tc.line))
				out, _ := io.ReadAll(clientConn)
				_ = clientConn.Close()
				if len(out) != 0 {
					t.Fatalf("provePipe wrote %q for %s, want nothing", string(out), tc.name)
				}
			}

			if err := <-errCh; err == nil {
				t.Fatalf("expected provePipe to reject %s", tc.name)
			}
		})
	}
}
