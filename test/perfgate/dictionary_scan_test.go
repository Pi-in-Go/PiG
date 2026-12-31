// SPDX-License-Identifier: MIT

//go:build linux

package perfgate

import (
	"bytes"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/Pi-in-Go/PiG/internal/testenv"
)

// The gate reports the first binary offset and, for a tie, the first dictionary offset. Reference each complete window with an independent bytes.Index search.
func TestDictionarySliceInMatchesExhaustiveSearch(t *testing.T) {
	check := func(image, dictionary []byte) {
		t.Helper()
		want, at := -1, -1
		for i := 0; i+dictionarySlice <= len(dictionary); i++ {
			word := dictionary[i : i+dictionarySlice]
			if bytes.Equal(word[1:], word[:len(word)-1]) {
				continue
			}
			if offset := bytes.Index(image, word); offset >= 0 && (want < 0 || offset < want) {
				want, at = offset, i
			}
		}
		if got, index := dictionarySliceIn(image, dictionary); got != want || index != at {
			t.Fatalf("binary %x, dictionary %x: got (%d,%d), want (%d,%d)", image, dictionary, got, index, want, at)
		}
	}
	check(nil, nil)
	check(make([]byte, 2*dictionarySlice), make([]byte, 2*dictionarySlice))
	word := make([]byte, dictionarySlice)
	word[len(word)-1] = 1
	check(word, word)
	check(word[:len(word)-1], word)
	check(word, word[:len(word)-1])
	check(word, bytes.Repeat(word, 3))
	r := rand.New(rand.NewPCG(11, 29))
	for trial := range 512 {
		image := make([]byte, dictionarySlice+r.IntN(160))
		dict := make([]byte, dictionarySlice+r.IntN(140))
		for _, buf := range [][]byte{image, dict} {
			for i := range buf {
				buf[i] = byte(r.IntN(1 << (1 + trial%8)))
			}
		}
		for range trial % 4 {
			start := r.IntN(len(dict) - dictionarySlice + 1)
			offset := r.IntN(len(image) - dictionarySlice + 1)
			copy(image[offset:], dict[start:start+dictionarySlice])
		}
		check(image, dict)
	}
}

func BenchmarkDictionarySliceIn(b *testing.B) {
	prefix := func(path string, size int) []byte {
		b.Helper()
		file, err := os.Open(path)
		if err != nil {
			b.Fatal(err)
		}
		defer func() { _ = file.Close() }()
		data := make([]byte, size)
		if _, err := io.ReadFull(file, data); err != nil {
			b.Fatal(err)
		}
		return data
	}
	path, err := os.Executable()
	if err != nil {
		b.Fatal(err)
	}
	image := prefix(path, 1<<20)
	dict := prefix(filepath.Join(testenv.ModuleRoot(b), "internal", "wordsegmenter", "cjk_dictionary.bin"), 1<<16)
	b.ReportAllocs()
	b.SetBytes(int64(len(image)))
	for b.Loop() {
		if offset, at := dictionarySliceIn(image, dict); at >= 0 {
			b.Fatalf("unexpected dictionary match at %d, %d", offset, at)
		}
	}
}
