// SPDX-License-Identifier: MIT

package base

import (
	"bufio"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
)

// Ports apps/roam/src/local-pipe.ts. The channel name is machine-wide; a client waits for the holder's proof before writing its request.
func pipeOf(path string) string {
	digest := sha256.Sum256([]byte(strings.ToLower(path)))
	return `\\.\pipe\pig-roam-` + hex.EncodeToString(digest[:16])
}

func pipeKeyFile(path string) string {
	if ext := filepath.Ext(path); strings.EqualFold(ext, ".sock") {
		path = strings.TrimSuffix(path, ext)
	}
	return path + ".key"
}

func newPipeKey(path string) (string, error) {
	var raw [32]byte
	rand.Read(raw[:])
	key := hex.EncodeToString(raw[:])
	file, err := os.CreateTemp(filepath.Dir(path), ".channel-*.tmp")
	if err != nil {
		return "", err
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	_, writeErr := file.WriteString(key)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, pipeKeyFile(path)); err != nil {
		return "", err
	}
	return key, nil
}

func readPipeKey(path string) (string, error) {
	file, err := os.Open(pipeKeyFile(path))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer file.Close()
	var key [65]byte
	n, err := io.ReadFull(file, key[:])
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", err
	}
	if n != 64 {
		return "", nil
	}
	return string(key[:n]), nil
}

func dropPipeKey(path, key string) error {
	current, err := readPipeKey(path)
	if err != nil || current == "" || current != key {
		return err
	}
	return os.Remove(pipeKeyFile(path))
}

func validNonce(line string) bool {
	if len(line) != 32 {
		return false
	}
	for i := range len(line) {
		b := line[i]
		if (b < '0' || b > '9') && (b < 'a' || b > 'f') {
			return false
		}
	}
	return true
}

func pipeProof(key, nonce string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte("pi-roam-channel-v1\x00" + nonce))
	return hex.EncodeToString(mac.Sum(nil))
}

var errUnproven = errors.New("the pipe holder could not prove it owns this instance")

func provePipe(c net.Conn, reader *bufio.Reader, key string) error {
	line, err := reader.ReadSlice('\n')
	if err != nil {
		return err
	}
	nonce := string(line[:len(line)-1])
	if !validNonce(nonce) {
		return errUnproven
	}
	_, err = io.WriteString(c, pipeProof(key, nonce)+"\n")
	return err
}

func verifyPipe(c net.Conn, key string) error {
	var raw [16]byte
	rand.Read(raw[:])
	nonce := hex.EncodeToString(raw[:])
	if _, err := io.WriteString(c, nonce+"\n"); err != nil {
		return err
	}
	line, err := bufio.NewReaderSize(c, 65).ReadSlice('\n')
	if errors.Is(err, bufio.ErrBufferFull) {
		return errUnproven
	}
	if err != nil {
		return err
	}
	if key == "" || !hmac.Equal(line[:len(line)-1], []byte(pipeProof(key, nonce))) {
		return errUnproven
	}
	return nil
}
